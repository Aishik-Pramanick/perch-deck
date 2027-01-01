package local.pcdeck.tablet;

import android.app.Activity;
import android.graphics.ImageFormat;
import android.graphics.Rect;
import android.graphics.SurfaceTexture;
import android.graphics.YuvImage;
import android.hardware.Camera;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import java.io.ByteArrayOutputStream;
import java.util.List;

/**
 * Makes the tablet's camera one of the PC. It takes pictures as fast as the camera gives them, up to 30 in a second,
 * and drops what the cable or the processor can't follow, so that nobody sees the past.
 */
@SuppressWarnings("deprecation") // the older way to the camera is the one that works the same on every tablet
final class Lens implements Camera.PreviewCallback {
    private static final int WIDTH = 1280, HEIGHT = 720, QUALITY = 82, WORKERS = 2;

    private final Activity on;
    private final int port;
    private final boolean front;
    private final HandlerThread thread = new HandlerThread("camera");
    private final Handler hand;
    private final Runnable start = new Runnable() { @Override public void run() { if (runs) begin(); } };
    private volatile boolean runs = true;
    private volatile Line line;
    private Camera camera;
    private SurfaceTexture nowhere;
    private Camera.CameraInfo about;
    private int width, height, turn, fails;

    // One place for the newest picture. A worker takes it from there.
    private final Object room = new Object();
    private byte[] waiting;
    private long number, sent;

    Lens(Activity on, int port, boolean front) {
        this.on = on;
        this.port = port;
        this.front = front;
        thread.start();
        hand = new Handler(thread.getLooper());
        hand.post(start);
        for (int i = 0; i < WORKERS; i++) new Thread(new Runnable() { @Override public void run() { work(); } }, "camera " + i).start();
    }

    boolean is(boolean front) { return this.front == front; }

    void stop() {
        runs = false;
        Line l = line;
        if (l != null) l.close();
        synchronized (room) { room.notifyAll(); }
        hand.post(new Runnable() { @Override public void run() { end(); thread.quit(); } });
    }

    private void again(long ms) {
        hand.removeCallbacks(start);
        if (runs) hand.postDelayed(start, ms);
    }

    private void begin() {
        end();
        if (!runs) return;
        Line l;
        try {
            l = Line.open(port, "/camera/line");
        } catch (Exception e) {
            again(400);
            return;
        }
        line = l;
        try {
            open(l);
        } catch (Exception e) {
            String why = String.valueOf(e.getMessage());
            boolean allowed = Ear.allowed(on, android.Manifest.permission.CAMERA);
            l.say('E', allowed ? "The camera didn\u2019t start: " + why : "no permission for the camera");
            l.close();
            if (!allowed && ++fails == 2) Ear.ask(on); // the PC couldn't allow it
            again(1200);
        }
    }

    private void open(Line l) throws Exception {
        int id = -1;
        Camera.CameraInfo info = new Camera.CameraInfo();
        for (int pass = 0; pass < 2 && id < 0; pass++) // the other one is better than none
            for (int i = 0; i < Camera.getNumberOfCameras() && id < 0; i++) {
                Camera.getCameraInfo(i, info);
                if (pass == 1 || (info.facing == Camera.CameraInfo.CAMERA_FACING_FRONT) == front) id = i;
            }
        if (id < 0) throw new Exception("this tablet has none");
        camera = Camera.open(id);
        Camera.Parameters p = camera.getParameters();
        Camera.Size best = null;
        for (Camera.Size s : p.getSupportedPreviewSizes()) if (best == null || misfit(s) < misfit(best)) best = s;
        width = best.width;
        height = best.height;
        p.setPreviewSize(width, height);
        p.setPreviewFormat(ImageFormat.NV21);
        int[] speed = null;
        for (int[] r : p.getSupportedPreviewFpsRange()) if (speed == null || slow(r) < slow(speed)) speed = r;
        if (speed != null) p.setPreviewFpsRange(speed[0], speed[1]);
        List<String> focus = p.getSupportedFocusModes();
        if (focus != null && focus.contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_VIDEO)) p.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_VIDEO);
        List<String> flicker = p.getSupportedAntibanding();
        if (flicker != null && flicker.contains(Camera.Parameters.ANTIBANDING_AUTO)) p.setAntibanding(Camera.Parameters.ANTIBANDING_AUTO);
        camera.setParameters(p);
        camera.setErrorCallback(new Camera.ErrorCallback() {
            @Override public void onError(int error, Camera c) {
                Line at = line;
                if (at != null) { at.say('E', "The camera stopped. (" + error + ")"); at.close(); }
                again(800);
            }
        });
        about = info;
        turn = upright();
        nowhere = new SurfaceTexture(0);
        camera.setPreviewTexture(nowhere);
        int size = width * height * 3 / 2;
        for (int i = 0; i < 4; i++) camera.addCallbackBuffer(new byte[size]);
        camera.setPreviewCallbackWithBuffer(this);
        camera.startPreview();
        fails = 0;
        l.say('L', (front ? "front" : "back") + " camera " + id + ", " + width + " x " + height + ", " + (speed == null ? "?" : speed[0] / 1000 + " to " + speed[1] / 1000) + " a second, turned by " + turn);
    }

    /** How the picture has to be turned to stand upright. It isn't mirrored: the apps on the PC do that for you. */
    private int upright() {
        int held = 90 * (on.getWindowManager().getDefaultDisplay().getRotation() & 3);
        return about.facing == Camera.CameraInfo.CAMERA_FACING_FRONT ? (about.orientation + held) % 360 : (about.orientation - held + 360) % 360;
    }

    private static int misfit(Camera.Size s) {
        int far = Math.abs(s.width - WIDTH) + Math.abs(s.height - HEIGHT);
        return s.width < WIDTH || s.height < HEIGHT ? far * 2 + 100 : far;
    }

    /** 30 in a second, but in a dark room the camera may take longer for each. */
    private static int slow(int[] range) { return Math.abs(range[1] - 30000) * 10 + Math.abs(range[0] - 15000); }

    private void end() {
        Camera c = camera;
        camera = null;
        if (c != null) {
            try { c.setPreviewCallbackWithBuffer(null); c.stopPreview(); } catch (RuntimeException e) { }
            c.release();
        }
        if (nowhere != null) { nowhere.release(); nowhere = null; }
        synchronized (room) { waiting = null; }
        Line l = line;
        line = null;
        if (l != null) l.close();
    }

    @Override
    public void onPreviewFrame(byte[] data, Camera c) {
        if (data == null || c != camera) return;
        byte[] late;
        int now = number % 10 == 0 ? upright() : turn; // somebody may have turned the tablet round
        synchronized (room) {
            turn = now;
            late = waiting;
            waiting = data;
            number++;
            room.notify();
        }
        if (late != null) c.addCallbackBuffer(late);
        Line l = line;
        if (l != null && l.socket.isClosed()) again(50); // the PC hung up, perhaps to start anew
    }

    private void work() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_DISPLAY);
        ByteArrayOutputStream jpg = new ByteArrayOutputStream(1 << 18);
        while (runs) {
            byte[] data;
            long mine;
            int w, h, t;
            synchronized (room) {
                while (runs && waiting == null) try { room.wait(); } catch (InterruptedException e) { return; }
                if (!runs) return;
                data = waiting;
                waiting = null;
                mine = number;
                w = width;
                h = height;
                t = turn;
            }
            Line l = line;
            try {
                jpg.reset();
                new YuvImage(data, ImageFormat.NV21, w, h, null).compressToJpeg(new Rect(0, 0, w, h), QUALITY, jpg);
            } catch (RuntimeException e) { jpg.reset(); }
            final byte[] back = data;
            hand.post(new Runnable() { @Override public void run() { if (camera != null && back.length == width * height * 3 / 2) camera.addCallbackBuffer(back); } });
            if (l == null || jpg.size() == 0) continue;
            byte[] b = jpg.toByteArray();
            synchronized (l) {
                if (mine <= sent) continue; // the other worker was quicker with a newer one
                sent = mine;
                try { l.send('J', t, b, b.length); } catch (Exception e) { l.close(); }
            }
        }
    }
}

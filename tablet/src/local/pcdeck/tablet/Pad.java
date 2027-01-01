package local.pcdeck.tablet;

import android.content.Context;
import android.content.res.Resources;
import android.os.Build;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.SystemClock;
import android.os.Vibrator;
import android.view.HapticFeedbackConstants;
import android.view.MotionEvent;
import android.view.View;
import android.widget.FrameLayout;
import java.nio.ByteBuffer;
import java.util.Arrays;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * Lies over the touchpad of the page and can't be seen. It takes the touches there and tells the PC about them right
 * away. While the PC doesn't listen, they fall through to the page, which knows a slower way.
 */
final class Pad extends View implements Cable.Ears {
    private static final int KEY_RELEASE = 8; // newer than the Android that this is built with
    private final int port;
    private final Vibrator motor;
    private final Handler shaker; // asking the motor takes a moment, and nobody should wait for it
    private Boolean tick;
    private Cable cable;
    private byte[] shape;
    private float scale = 1; // from this screen's pixels to the page's
    private boolean mine;

    Pad(Context c, int port) {
        super(c);
        this.port = port;
        motor = (Vibrator) c.getSystemService(Context.VIBRATOR_SERVICE);
        HandlerThread t = new HandlerThread("vibration", android.os.Process.THREAD_PRIORITY_URGENT_DISPLAY);
        t.start();
        shaker = new Handler(t.getLooper());
        setVisibility(GONE);
    }

    boolean shakes() { return motor != null && motor.hasVibrator(); }

    /** Vibrates for so many ms. From 210 on Android does it as for its own keys: 210 and a number of HapticFeedbackConstants. */
    @Override
    public void buzz(final int n) {
        if (n <= 0 || !shakes()) return;
        shaker.post(new Runnable() {
            @Override public void run() {
                try {
                    if (n < 210) { motor.vibrate(Math.min(n, 200)); return; }
                    int what = n - 210;
                    if (what == HapticFeedbackConstants.CLOCK_TICK && !ticks()) what = HapticFeedbackConstants.VIRTUAL_KEY;
                    // Someone chose it in Perch, so it doesn't depend on Android's switch for touches.
                    boolean done = performHapticFeedback(what, HapticFeedbackConstants.FLAG_IGNORE_VIEW_SETTING | HapticFeedbackConstants.FLAG_IGNORE_GLOBAL_SETTING);
                    if (!done && what != KEY_RELEASE) motor.vibrate(what == HapticFeedbackConstants.LONG_PRESS ? 50 : 35);
                } catch (Exception e) { }
            }
        });
    }

    /** Whether the motor has a tick. Android calls a tick done and stays quiet where it hasn't. */
    private boolean ticks() {
        if (tick == null) {
            boolean tuned = false;
            try { tuned = (Integer) Vibrator.class.getMethod("areAllEffectsSupported", int[].class).invoke(motor, new int[] { 2 }) == 1; } catch (Exception e) { }
            tick = tuned;
        }
        return tick;
    }

    /** One of the patterns that the maker of the tablet has set: ms off, on, off, on. */
    private static int[] pattern(String name) {
        Resources r = Resources.getSystem();
        int id = r.getIdentifier(name, "array", "android");
        return id == 0 ? new int[0] : r.getIntArray(id);
    }

    /** What the motor can do, for the PC's log. */
    String motor() {
        String fine = "unknown", tuned = "unknown";
        try { fine = String.valueOf(Vibrator.class.getMethod("hasAmplitudeControl").invoke(motor)); } catch (Exception e) { }
        try { tuned = new String[] { "unknown", "true", "false" }[(Integer) Vibrator.class.getMethod("areAllEffectsSupported", int[].class).invoke(motor, new int[] { 0, 2, 5 })]; } catch (Exception e) { }
        String own = "";
        try { for (String k : new String[] { "virtualKey", "longPress", "clockTick" }) own += ", " + k + " " + Arrays.toString(pattern("config_" + k + "VibePattern")).replace(" ", ""); } catch (Exception e) { }
        return Build.MODEL + ", Android " + Build.VERSION.RELEASE + ", motor " + shakes() + ", strength " + fine + ", tuned " + tuned + own;
    }

    /** Puts it over a part of the page. An empty text takes it away. */
    void place(String text, View page) {
        try {
            if (text == null || text.isEmpty()) { leave(); return; }
            JSONObject o = new JSONObject(text), s = o.getJSONObject("shape");
            int w = (int) Math.round(o.getDouble("w") * page.getWidth()), h = (int) Math.round(o.getDouble("h") * page.getHeight());
            if (w < 50 || h < 50) { leave(); return; }
            FrameLayout.LayoutParams p = new FrameLayout.LayoutParams(w, h);
            p.leftMargin = (int) Math.round(o.getDouble("x") * page.getWidth());
            p.topMargin = (int) Math.round(o.getDouble("y") * page.getHeight());
            scale = (float) (s.getDouble("w") / w);
            byte[] words = s.toString().getBytes("UTF-8");
            float dots = getResources().getDisplayMetrics().xdpi;
            shape = ByteBuffer.allocate(7 + words.length).put((byte) 'S').putFloat(dots > 0 ? w / dots * 25.4f : 0).putShort((short) words.length).put(words).array();
            setLayoutParams(p);
            setVisibility(VISIBLE);
            go(true);
        } catch (JSONException | java.io.UnsupportedEncodingException e) {
            leave();
        }
    }

    private void leave() {
        setVisibility(GONE);
        shape = null;
        go(false);
    }

    /** Connects while it is in use and the app can be seen. */
    void go(boolean on) {
        on = on && shape != null;
        if (!on && cable != null) { cable.stop(); cable = null; }
        if (!on) { mine = false; return; }
        if (cable == null) cable = new Cable(port, this);
        cable.shape(shape);
    }

    @Override
    public boolean onTouchEvent(MotionEvent e) {
        int what = e.getActionMasked();
        if (what == MotionEvent.ACTION_DOWN) {
            mine = cable != null && cable.up;
            if (mine) requestUnbufferedDispatch(e); // Android would hand over the moves once for each picture
        }
        if (!mine || cable == null) return false;
        boolean gone = what == MotionEvent.ACTION_CANCEL, ends = gone || what == MotionEvent.ACTION_UP;
        int n = e.getPointerCount(), leaves = what == MotionEvent.ACTION_POINTER_UP ? e.getActionIndex() : -1, past = ends ? 0 : e.getHistorySize();
        int stay = ends ? 0 : leaves >= 0 ? n - 1 : n;
        ByteBuffer b = ByteBuffer.allocate((past + 1) * (9 + 17 * n));
        for (int i = 0; i <= past; i++) {
            boolean now = i == past;
            long at = now ? e.getEventTime() : e.getHistoricalEventTime(i);
            b.put((byte) 'T').put((byte) (now ? stay : n)).put((byte) (gone ? 1 : 0));
            b.putShort((short) Math.max(0, Math.min(30000, SystemClock.uptimeMillis() - at))).putInt((int) (at & 0x7fffffff));
            for (int k = 0; k < n && !ends; k++) {
                if (now && k == leaves) continue;
                b.put((byte) e.getPointerId(k));
                b.putFloat((now ? e.getX(k) : e.getHistoricalX(k, i)) * scale).putFloat((now ? e.getY(k) : e.getHistoricalY(k, i)) * scale);
                b.putFloat(now ? e.getPressure(k) : e.getHistoricalPressure(k, i)).putFloat((now ? e.getTouchMajor(k) : e.getHistoricalTouchMajor(k, i)) * scale);
            }
        }
        byte[] packet = new byte[b.position()];
        System.arraycopy(b.array(), 0, packet, 0, packet.length);
        cable.send(packet);
        return true;
    }
}

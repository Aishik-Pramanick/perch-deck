package local.pcdeck.tablet;

import android.app.Activity;
import android.content.Context;
import android.content.pm.PackageManager;
import android.media.AudioFormat;
import android.media.AudioRecord;
import android.media.MediaRecorder;
import android.os.Build;
import android.os.Process;

/** Makes the tablet's microphone one of the PC: 48000 samples in a second, 16 bits, one channel. */
final class Ear {
    private static final int RATE = 48000, BLOCK = RATE / 100 * 2;

    private final Activity on;
    private final int port;
    private volatile boolean runs = true;
    private volatile Line line;
    private int fails;

    Ear(Activity on, int port) {
        this.on = on;
        this.port = port;
        new Thread(new Runnable() { @Override public void run() { listen(); } }, "microphone").start();
    }

    void stop() {
        runs = false;
        Line l = line;
        if (l != null) l.close();
    }

    static boolean allowed(Context c, String what) {
        return c.checkPermission(what, Process.myPid(), Process.myUid()) == PackageManager.PERMISSION_GRANTED;
    }

    /** Lets Android ask. Perch on the PC allows it over the cable, so this is only for tablets where that fails. */
    static void ask(final Activity on) {
        if (Build.VERSION.SDK_INT < 23) return;
        on.runOnUiThread(new Runnable() {
            @Override public void run() {
                on.requestPermissions(new String[] { android.Manifest.permission.CAMERA, android.Manifest.permission.RECORD_AUDIO }, 1);
            }
        });
    }

    private void listen() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_URGENT_AUDIO);
        while (runs) {
            try { once(); } catch (Exception e) { }
            if (runs) try { Thread.sleep(500); } catch (InterruptedException e) { return; }
        }
    }

    private void once() throws Exception {
        Line l = Line.open(port, "/mic/line");
        line = l;
        AudioRecord r = null;
        try {
            if (!runs) return;
            if (!allowed(on, android.Manifest.permission.RECORD_AUDIO)) {
                trouble("no permission for the microphone");
                if (++fails == 2) ask(on);
                return;
            }
            int room = Math.max(AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT), 4 * BLOCK);
            // For calls: Android then takes out what the tablet itself plays, and noise.
            r = new AudioRecord(MediaRecorder.AudioSource.VOICE_COMMUNICATION, RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, room);
            if (r.getState() != AudioRecord.STATE_INITIALIZED) { trouble("The microphone didn\u2019t start."); return; }
            r.startRecording();
            byte[] b = new byte[BLOCK];
            while (runs) {
                int n = 0;
                while (n < BLOCK) {
                    int k = r.read(b, n, BLOCK - n);
                    if (k <= 0) { trouble("The microphone stopped. (" + k + ")"); return; }
                    n += k;
                }
                l.out.write(b, 0, BLOCK);
            }
        } finally {
            if (r != null) { try { r.stop(); } catch (RuntimeException e) { } r.release(); }
            l.close();
            line = null;
        }
    }

    private void trouble(String what) {
        Line l = null;
        try {
            l = Line.open(port, "/mic/trouble");
            l.say('E', what);
        } catch (Exception e) {
        } finally { if (l != null) l.close(); }
    }
}

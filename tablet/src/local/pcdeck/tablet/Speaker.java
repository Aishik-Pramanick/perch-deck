package local.pcdeck.tablet;

import android.content.Context;
import android.media.AudioAttributes;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioTimestamp;
import android.media.AudioTrack;
import android.os.Process;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.net.Socket;

/** Makes the tablet a speaker of the PC: fetches its sound over the cable and plays it with as little delay as possible. */
final class Speaker {
    private static final int PORT = 8777, IDLE_MS = 4000;

    private final AudioManager audio;
    private final int rate, burst;
    private final Flow flow;
    private final Leveller leveller;
    private volatile boolean on = true;
    private volatile Socket line;
    private int before = -1;
    private AudioTrack track;
    private int roomFrames;
    private long written;
    private volatile double power; // of what is played, for the log

    Speaker(Context c) {
        audio = (AudioManager) c.getSystemService(Context.AUDIO_SERVICE);
        rate = number(AudioManager.PROPERTY_OUTPUT_SAMPLE_RATE, 48000) == 44100 ? 44100 : 48000;
        burst = Math.max(96, Math.min(rate / 25, number(AudioManager.PROPERTY_OUTPUT_FRAMES_PER_BUFFER, rate / 50)));
        flow = new Flow(rate);
        leveller = new Leveller(c.getSharedPreferences("sound", Context.MODE_PRIVATE));
        try { // the PC's volume decides, and the tablet's own comes back afterwards
            before = audio.getStreamVolume(AudioManager.STREAM_MUSIC);
            audio.setStreamVolume(AudioManager.STREAM_MUSIC, audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC), 0);
        } catch (RuntimeException e) { }
        start("listen", new Runnable() { @Override public void run() { listen(); } });
        start("play", new Runnable() { @Override public void run() { play(); } });
    }

    private static void start(String name, Runnable r) { new Thread(r, "speaker " + name).start(); }

    private int number(String property, int otherwise) {
        try { return Integer.parseInt(audio.getProperty(property)); } catch (RuntimeException e) { return otherwise; }
    }

    void stop() {
        on = false;
        Socket s = line;
        if (s != null) try { s.close(); } catch (Exception e) { }
        flow.put(new byte[0], 0); // wakes the player
        leveller.on();
        try { if (before >= 0) audio.setStreamVolume(AudioManager.STREAM_MUSIC, before, 0); } catch (RuntimeException e) { }
    }

    // ---- the cable ----

    private void listen() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO);
        while (on) {
            try { fetch(); } catch (Exception e) { }
            if (on) try { Thread.sleep(300); } catch (InterruptedException e) { return; }
        }
    }

    private static Socket call() throws Exception {
        Socket s = new Socket();
        s.setTcpNoDelay(true);
        s.connect(new InetSocketAddress("127.0.0.1", PORT), 1500);
        return s;
    }

    private void fetch() throws Exception {
        Socket s = call();
        line = s;
        try {
            if (!on) return;
            s.setSoTimeout(3000);
            s.getOutputStream().write(("GET /audio?rate=" + rate + " HTTP/1.0\r\nHost: localhost:" + PORT + "\r\nX-PC-Deck: 1\r\n\r\n").getBytes("US-ASCII"));
            InputStream in = s.getInputStream();
            if (!header(in)) return;
            s.setSoTimeout(0); // the PC says nothing while it plays nothing
            byte[] b = new byte[8192];
            int kept = 0;
            for (int n; on && (n = in.read(b, kept, b.length - kept)) > 0; ) {
                n += kept;
                kept = n & 3;
                flow.put(b, n - kept);
                for (int i = 0; i < kept; i++) b[i] = b[n - kept + i];
            }
        } finally {
            s.close();
            line = null;
        }
    }

    /** Reads up to the empty line and says whether the PC agreed. */
    private static boolean header(InputStream in) throws Exception {
        StringBuilder h = new StringBuilder();
        for (int c; h.length() < 4000 && (c = in.read()) >= 0; ) {
            h.append((char) c);
            if (c == '\n' && h.length() > 3 && h.charAt(h.length() - 3) == '\n') return h.indexOf(" 200 ") > 0 && h.indexOf(" 200 ") < 12;
        }
        return false;
    }

    private void tell(String text) {
        try {
            byte[] body = ("{\"text\":\"" + text + "\"}").getBytes("UTF-8");
            Socket s = call();
            try {
                s.setSoTimeout(2000);
                OutputStream o = s.getOutputStream();
                o.write(("POST /audio/told HTTP/1.0\r\nHost: localhost:" + PORT + "\r\nX-PC-Deck: 1\r\nContent-Type: application/json\r\nContent-Length: " + body.length + "\r\n\r\n").getBytes("US-ASCII"));
                o.write(body);
                s.getInputStream().read();
            } finally { s.close(); }
        } catch (Exception e) { }
    }

    // ---- the speakers ----

    private void play() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_URGENT_AUDIO);
        try {
            level(false);
            open();
            track.play();
            short[] b = new short[burst * 2];
            long quiet = 0, sounded = 0, next = 10L * rate;
            int skipped = 0;
            while (on) {
                boolean sound = flow.take(b, burst);
                if (track.write(b, 0, b.length) < 0) { // the output went away
                    track.release();
                    open();
                    track.play();
                    continue;
                }
                written += burst;
                if (sound) weigh(b);
                quiet = sound ? 0 : quiet + burst;
                if (sound && sounded == 0) level(true);
                if (sound) sounded += burst;
                int now = skips();
                if (now > skipped && roomFrames < burst * 6) room(roomFrames + burst / 2); // Android ran out: keep a little more ready
                if (sounded >= next) {
                    next = sounded + (sounded < 100L * rate ? 50L : 600L) * rate;
                    report(now);
                }
                skipped = now;
                if (quiet > IDLE_MS * (long) rate / 1000) { // let the amplifier rest
                    track.pause();
                    track.flush();
                    written = 0;
                    while (on && !flow.await(1000)) { }
                    quiet = 0;
                    if (on) track.play();
                    level(false);
                }
            }
        } catch (final Exception e) {
            tell("couldn't play: " + e.getClass().getSimpleName() + " " + String.valueOf(e.getMessage()).replaceAll("[\"\\\\\\n]", " "));
        } finally {
            if (track != null) track.release();
        }
    }

    /** Keeps Dolby from turning up what is quiet on purpose. Beside the player, which can't wait for it. */
    private void level(final boolean measure) {
        start("level", new Runnable() { @Override public void run() {
            String s;
            synchronized (leveller) { s = on ? leveller.off() : null; } // not after stop() has put it back
            if (s != null) tell(s);
            if (measure && Leveller.there()) tell(Leveller.measure(new Leveller.In() { @Override public float now() { return (float) (10 * Math.log10(power + 1e-10)); } }));
        } });
    }

    private void weigh(short[] b) {
        double sum = 0;
        for (short v : b) sum += v * v;
        power += (sum / b.length / 1073741824.0 - power) * Math.min(1, burst * 4.0 / rate);
    }

    private void open() {
        AudioAttributes how = new AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_MUSIC).build();
        AudioFormat form = new AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_16BIT).setSampleRate(rate).setChannelMask(AudioFormat.CHANNEL_OUT_STEREO).build();
        int least = AudioTrack.getMinBufferSize(rate, AudioFormat.CHANNEL_OUT_STEREO, AudioFormat.ENCODING_PCM_16BIT);
        int bytes = Math.max(least, burst * 4 * 6);
        try { // since Android 8: the quick way to the speakers
            AudioTrack.Builder b = new AudioTrack.Builder().setAudioAttributes(how).setAudioFormat(form).setBufferSizeInBytes(bytes);
            AudioTrack.Builder.class.getMethod("setPerformanceMode", int.class).invoke(b, 1);
            track = b.build();
        } catch (Exception | NoSuchMethodError | NoClassDefFoundError e) {
            track = new AudioTrack(how, form, bytes, AudioTrack.MODE_STREAM, AudioManager.AUDIO_SESSION_ID_GENERATE);
        }
        written = 0;
        roomFrames = bytes / 4;
        room(burst * 2);
    }

    /** How much Android keeps ready. Less means less delay. */
    private void room(int frames) {
        try { roomFrames = (Integer) AudioTrack.class.getMethod("setBufferSizeInFrames", int.class).invoke(track, frames); } catch (Exception e) { }
    }

    private int skips() {
        try { return (Integer) AudioTrack.class.getMethod("getUnderrunCount").invoke(track); } catch (Exception e) { return 0; }
    }

    private void report(int skips) {
        AudioTimestamp t = new AudioTimestamp();
        String late = "unknown";
        if (track.getTimestamp(t) && t.framePosition > 0)
            late = (written - t.framePosition) * 1000 / rate - (System.nanoTime() - t.nanoTime) / 1000000 + flow.stock() + " ms";
        final String text = rate + " Hz, delay on the tablet " + late + " (stock " + flow.stock() + " of " + flow.wanted() + " ms, Android " + roomFrames * 1000 / rate + " ms, burst " + burst
                + "), ran out " + flow.dry + " times, jumped " + flow.jumps + ", Android skipped " + skips;
        start("report", new Runnable() { @Override public void run() { tell(text); } });
    }
}

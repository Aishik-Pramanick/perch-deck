package local.pcdeck.tablet;

import android.content.SharedPreferences;
import android.media.audiofx.AudioEffect;
import android.media.audiofx.Visualizer;
import java.lang.reflect.Constructor;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.util.UUID;

/**
 * Many tablets have Dolby sound. Its volume leveller makes quiet sound louder little by little, so whatever the PC
 * plays would fade in after each silence. Here the PC's volume decides, so the leveller is off while the PC's sound
 * plays. The rest of Dolby, which is tuned for the tablet's speakers, stays as it is.
 */
final class Leveller {
    private static final UUID NONE = UUID.fromString("ec7178ec-e5e1-4432-a3f4-4657e6795210");
    private static final UUID DOLBY = UUID.fromString("9d4921da-8225-4f29-aefa-39537a04bcaa");
    private static final int VALUES = 5, PROFILE = 0xA000000, SET = 0x1000000, GET = 0x1000005, LEVELLER = 103;

    private AudioEffect dolby;
    private Method set, get;
    private int profile, was = -1; // what the leveller was set to
    private boolean whole;         // all of Dolby is off, because the leveller alone can't be
    private boolean said;
    private final SharedPreferences kept; // what to put back, also when the app ends without a goodbye

    Leveller(SharedPreferences kept) { this.kept = kept; }

    /** Turns it off, or makes sure that it still is. Says what happened the first time. */
    synchronized String off() {
        boolean first = !said;
        said = true;
        try {
            if (dolby == null) {
                if (!there()) return first ? "no Dolby among " + names() : null;
                open();
            }
            if (whole) { if (dolby.getEnabled()) dolby.setEnabled(false); return null; }
            boolean on = dolby.getEnabled();
            try {
                int now = number(PROFILE);
                if (now != profile || was < 0) {
                    back();
                    profile = now;
                    was = Math.max(leveller(), kept.getInt("leveller" + profile, 0));
                    kept.edit().putInt("leveller" + profile, was).apply();
                }
                if (leveller() != 0) leveller(0);
                if (leveller() != 0) throw new IllegalStateException("it stays on");
                return first ? "Dolby " + (on ? "on" : "off") + ", profile " + profile + ", leveller was " + was + ", now off" : null;
            } catch (Exception e) {
                was = -1;
                kept.edit().clear().apply();
                if (!on) return first ? "Dolby is off, " + why(e) : null;
                whole = true;
                int r = dolby.setEnabled(false);
                return "Dolby off as a whole (" + r + "), its leveller didn't answer: " + why(e);
            }
        } catch (Exception e) {
            return first ? "Dolby didn't answer: " + why(e) : null;
        }
    }

    /** Puts everything back. */
    synchronized void on() {
        if (dolby == null) return;
        try {
            if (whole) dolby.setEnabled(true); else back();
        } catch (Exception e) { }
        try { dolby.release(); } catch (RuntimeException e) { }
        dolby = null;
        whole = false;
        was = -1;
    }

    private void back() throws Exception {
        if (was > 0) leveller(was);
        kept.edit().remove("leveller" + profile).apply();
    }

    static boolean there() {
        for (AudioEffect.Descriptor d : AudioEffect.queryEffects()) if (DOLBY.equals(d.uuid)) return true;
        return false;
    }

    private static String names() {
        StringBuilder s = new StringBuilder();
        for (AudioEffect.Descriptor d : AudioEffect.queryEffects()) s.append(s.length() > 0 ? ", " : "").append(d.name);
        return s.toString();
    }

    /** Android knows these methods, but leaves them out of its manual. Asked this way, it hands them over. */
    private void open() throws Exception {
        Method find = Class.class.getMethod("getDeclaredMethod", String.class, Class[].class);
        Method make = Class.class.getMethod("getDeclaredConstructor", Class[].class);
        Class<?>[] bytes = {byte[].class, byte[].class};
        set = (Method) find.invoke(AudioEffect.class, "setParameter", bytes);
        get = (Method) find.invoke(AudioEffect.class, "getParameter", bytes);
        Constructor<?> c = (Constructor<?>) make.invoke(AudioEffect.class, (Object) new Class<?>[]{UUID.class, UUID.class, int.class, int.class});
        set.setAccessible(true);
        get.setAccessible(true);
        c.setAccessible(true);
        dolby = (AudioEffect) c.newInstance(NONE, DOLBY, 1000, 0); // the one that all sound goes through
    }

    private int number(int what) throws Exception { return ask(VALUES + what, 3); }
    private int leveller() throws Exception { return ask((LEVELLER << 16) + (profile << 8) + GET, 3); }
    private void leveller(int v) throws Exception { check((Integer) set.invoke(dolby, pack(VALUES), pack(SET, 2, profile, LEVELLER, v))); }

    private int ask(int what, int room) throws Exception {
        byte[] b = new byte[room * 4];
        if (what == VALUES + PROFILE) System.arraycopy(pack(PROFILE), 0, b, 0, 4);
        check((Integer) get.invoke(dolby, pack(what), b));
        return b[0] & 255 | (b[1] & 255) << 8 | (b[2] & 255) << 16 | b[3] << 24;
    }

    private static void check(int r) { if (r < 0) throw new IllegalStateException("error " + r); }

    private static byte[] pack(int... v) {
        byte[] b = new byte[v.length * 4];
        for (int i = 0; i < b.length; i++) b[i] = (byte) (v[i / 4] >> i % 4 * 8);
        return b;
    }

    private static String why(Throwable e) {
        if (e instanceof InvocationTargetException && e.getCause() != null) e = e.getCause();
        return (e.getClass().getSimpleName() + " " + e.getMessage()).replaceAll("[\"\\\\\\n]", " ");
    }

    /** What goes in, in dB, while sound plays. */
    interface In { float now(); }

    /** Compares for six seconds what goes in with what comes out. If something still fades in, the log shows it. */
    static String measure(In in) {
        Visualizer v = null;
        try {
            v = new Visualizer(0);
            v.setMeasurementMode(Visualizer.MEASUREMENT_MODE_PEAK_RMS);
            v.setEnabled(true);
            Visualizer.MeasurementPeakRms m = new Visualizer.MeasurementPeakRms();
            StringBuilder a = new StringBuilder(), b = new StringBuilder();
            for (int i = 0; i < 12; i++) {
                Thread.sleep(500);
                v.getMeasurementPeakRms(m);
                a.append(' ').append(Math.round(in.now()));
                b.append(' ').append(Math.round(m.mRms / 100f));
            }
            return "first 6 s in dB, in" + a + ", out" + b;
        } catch (Exception e) {
            return "not measured: " + why(e);
        } finally {
            if (v != null) v.release();
        }
    }
}

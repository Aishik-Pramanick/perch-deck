package local.pcdeck.tablet;

/**
 * Turns packets that come over the cable, sometimes early and sometimes late, into sound without gaps. There is
 * no Android in here, so it can be tested anywhere.
 *
 * It keeps a small stock of sound. The clocks of the PC and the tablet never run equally fast, so the stock would
 * slowly grow or run out. It is played a tiny bit faster or slower instead, far less than anyone can hear.
 */
final class Flow {
    static final int TAPS = 16, STEPS = 256;
    private static final float[] SINC = table();

    private final int rate;
    private final short[] ring;     // left and right in turn
    private final int size;         // in frames, a power of two
    private long in, out;           // frames that came and went, counted from the beginning
    private double part;            // how far the next sample lies between two of them
    private double smooth;          // the stock, averaged
    private boolean going;
    private float fade;             // 0 to 1, so that nothing begins or ends with a click
    private int target;
    private final int least, most;
    private long dryAt = -1, played, steady; // in frames given out
    int dry, jumps;                 // for the report

    Flow(int rate) {
        this.rate = rate;
        size = 1 << 16;
        ring = new short[size * 2];
        target = least = rate * 30 / 1000;
        most = rate * 160 / 1000;
    }

    /** Takes 16-bit samples as they came. n is a whole number of frames, 4 bytes each. */
    synchronized void put(byte[] b, int n) {
        int frames = n / 4;
        for (int i = 0; i < frames; i++) {
            int at = (int) (in + i & size - 1) * 2, p = i * 4;
            ring[at] = (short) (b[p] & 255 | b[p + 1] << 8);
            ring[at + 1] = (short) (b[p + 2] & 255 | b[p + 3] << 8);
        }
        in += frames;
        if (in - out > size - TAPS * 2) { // nobody plays: keep the newest
            out = in - target;
            part = 0;
        }
        notifyAll();
    }

    /** Waits until there is something to play. */
    synchronized boolean await(long ms) throws InterruptedException {
        if (in - out < target) wait(ms);
        return in - out >= target;
    }

    synchronized void clear() { out = in; part = 0; going = false; fade = 0; }

    /** The stock in milliseconds. */
    synchronized int stock() { return (int) ((in - out) * 1000 / rate); }
    synchronized int wanted() { return target * 1000 / rate; }

    /** Fills to with the next frames. It is false when there was only silence. */
    synchronized boolean take(short[] to, int frames) {
        long have = in - out;
        if (!going) {
            if (have < target + frames) {
                java.util.Arrays.fill(to, 0, frames * 2, (short) 0);
                played += frames;
                return false;
            }
            if (dryAt >= 0 && played - dryAt < rate / 2) { // it went on right away, so the stock was too small
                dry++;
                target = Math.min(most, target + rate / 100);
            }
            going = true;
            fade = 0;
            smooth = have;
        }
        boolean cut = have > target + frames + rate * 12 / 100; // a lot came at once after a pause of the cable
        smooth += (have - smooth) * frames / rate; // over about a second
        double off = Math.max(-.003, Math.min(.003, (smooth - target - frames) / rate * .15)), step = 1 + off;
        boolean dries = have < (long) (frames * step) + TAPS + 1, ends = dries || cut;
        int most = cut ? Math.min(frames, 240) : dries ? (int) Math.max(0, have - TAPS - 1) : frames, i = 0;
        float fall = ends && most > 0 ? 1f / Math.min(most, 240) : 0, rise = 1f / 240;
        for (; i < most; i++) {
            float left = 0, right = 0;
            float where = (float) part * STEPS;
            int k = Math.min(STEPS - 1, (int) where);
            float f = where - k;
            for (int t = 0; t < TAPS; t++) {
                float c = SINC[k * TAPS + t];
                c += (SINC[(k + 1) * TAPS + t] - c) * f;
                int at = (int) (out + t & size - 1) * 2;
                left += ring[at] * c;
                right += ring[at + 1] * c;
            }
            float g = fade;
            if (ends && most - i <= 240) g *= (most - i) * fall;
            to[i * 2] = clip(left * g);
            to[i * 2 + 1] = clip(right * g);
            if (fade < 1) fade = Math.min(1, fade + rise);
            part += step;
            while (part >= 1) { part--; out++; }
        }
        played += frames;
        if (ends) java.util.Arrays.fill(to, i * 2, frames * 2, (short) 0);
        if (cut) { // on with the newest
            out = in - target - frames;
            part = fade = 0;
            smooth = target + frames;
            jumps++;
        } else if (dries) {
            going = false;
            dryAt = played;
            steady = 0;
        } else if ((steady += frames) > 120L * rate && target > least) { // two good minutes: try with less
            target -= rate / 200;
            steady = 0;
        }
        return true;
    }

    private static short clip(float v) { return (short) Math.max(-32768, Math.min(32767, Math.round(v))); }

    /** A windowed sinc: the curve that brings back what lies between two samples. */
    private static float[] table() {
        float[] s = new float[(STEPS + 1) * TAPS];
        for (int k = 0; k <= STEPS; k++) {
            double sum = 0;
            for (int t = 0; t < TAPS; t++) {
                double x = t - (TAPS / 2 - 1) - (double) k / STEPS;
                double w = Math.abs(x) >= TAPS / 2 ? 0 : .5 + .5 * Math.cos(Math.PI * x / (TAPS / 2));
                double v = Math.abs(x) < 1e-9 ? 1 : Math.sin(Math.PI * x) / (Math.PI * x);
                s[k * TAPS + t] = (float) (v * w);
                sum += v * w;
            }
            for (int t = 0; t < TAPS; t++) s[k * TAPS + t] /= sum;
        }
        return s;
    }
}

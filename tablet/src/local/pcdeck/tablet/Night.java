package local.pcdeck.tablet;

/**
 * Decides what the screen does while the PC is off. There is no Android in here, so it can be tested anywhere.
 *
 * Android switches the screen on whenever USB power comes or goes, which happens when a PC shuts down and
 * again when it starts. Such a wake ends at once unless the PC answers. When a person presses the tablet's
 * power button, they get a word about what is going on.
 */
final class Night {
    static final int NOTHING = 0, COME_BACK = 1, SLEEP = 2, SPEAK = 3;
    static final int POWER_MS = 1200, QUIET_MS = 2200, SPEAK_MS = 10000;

    boolean on;            // the PC is off, or on its way there
    private boolean armed; // an answer from the PC counts again. Right after the order it is still shutting down.
    private boolean woken, byPower, spoken;
    private int plug;
    private long woke, touch;

    /** The screen goes dark. gone says that the PC has already stopped answering. */
    void begin(int plugged, boolean gone) {
        on = true;
        armed = gone;
        woken = byPower = spoken = false;
        plug = plugged;
    }

    /** The screen came on again. */
    void woke(long now, int plugged) {
        if (!on || woken && now - woke < 2000) return; // Android tells it twice
        armed = woken = true;
        spoken = false;
        byPower = plugged != plug;
        plug = plugged;
        woke = touch = now;
    }

    void touched(long now) { touch = now; }

    /** Call this after each look for the PC. */
    int tick(long now, int plugged, boolean pc) {
        if (!on) return NOTHING;
        if (pc && armed) {
            on = false;
            return COME_BACK;
        }
        if (!pc) armed = true;
        if (!woken) return NOTHING;
        if (plugged != plug) { // the news about the power can come a little after the screen
            plug = plugged;
            byPower = now - woke < 4000;
        }
        if (byPower) return now - woke >= POWER_MS ? SLEEP : NOTHING;
        if (now - touch >= SPEAK_MS) return SLEEP;
        if (!spoken && now - woke >= QUIET_MS) {
            spoken = true;
            return SPEAK;
        }
        return NOTHING;
    }
}

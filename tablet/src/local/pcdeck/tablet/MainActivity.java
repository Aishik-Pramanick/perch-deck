package local.pcdeck.tablet;

import android.app.Activity;
import android.app.admin.DevicePolicyManager;
import android.content.BroadcastReceiver;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.graphics.Color;
import android.os.BatteryManager;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.WindowManager;
import android.webkit.JavascriptInterface;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.TextView;
import java.net.HttpURLConnection;
import java.net.Proxy;
import java.net.URL;

/** Shows the deck full screen. The PC does the work; this only draws the page it serves over USB. */
public class MainActivity extends Activity {
    private static final int PORT = 8777;
    private static final String DECK = "http://localhost:" + PORT + "/";
    private static final int CHECK_MS = 4000;
    private static final int WAITING_MS = 700; // look often while waiting for the PC
    private static final int NIGHT_MS = 250;   // and more often after the screen came on
    private static final int GIVE_UP_MS = 20000; // then the screen goes off
    private static final int REVEAL_MS = 4000;

    private final Handler ui = new Handler(Looper.getMainLooper());
    private final Night night = new Night();
    private WebView web;
    private Pad pad;
    private TextView wait;
    private boolean loaded;
    private int misses;
    private long lostAt;
    private volatile boolean active, dark;
    private volatile boolean quick; // the page itself takes the touches of its touchpad
    private Thread checker;
    private Speaker speaker; // while the tablet plays the PC's sound
    private Lens lens;       // while an app on the PC looks through the tablet's camera
    private Ear ear;         // while one listens to its microphone
    private String see = ""; // which camera the PC wants, and whether it wants to listen
    private boolean hear;

    private final BroadcastReceiver screenOn = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent i) { night.woke(SystemClock.elapsedRealtime(), plugged()); }
    };
    private final Runnable reveal = new Runnable() {
        @Override public void run() {
            if (!loaded || night.on) return;
            wait.setVisibility(View.GONE);
            shine(-1);
        }
    };

    /** What the page may ask for. Only the PC's own pages are ever loaded here. */
    private final class Bridge {
        @JavascriptInterface public void off() {
            ui.post(new Runnable() {
                @Override public void run() { if (!night.on) sleep(false); }
            });
        }
        @JavascriptInterface public void quick(boolean on) { quick = on; }
        /** Where the touchpad lies on the page, or nothing when it is closed. */
        @JavascriptInterface public void pad(final String place) {
            ui.post(new Runnable() {
                @Override public void run() { pad.place(night.on ? "" : place, web); }
            });
        }
        @JavascriptInterface public boolean shakes() { return pad.shakes(); }
        @JavascriptInterface public void buzz(int n) { pad.buzz(n); }
        @JavascriptInterface public String motor() { return pad.motor(); }
        @JavascriptInterface public void sound(final boolean on) {
            ui.post(new Runnable() {
                @Override public void run() { speak(on && !night.on); }
            });
        }
        /** The camera and the microphone for the PC. side is front, back or nothing. */
        @JavascriptInterface public void eye(final String side, final boolean mic) {
            ui.post(new Runnable() {
                @Override public void run() { see = side; hear = mic; watch(true); }
            });
        }
    }

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SHOW_WHEN_LOCKED
                | WindowManager.LayoutParams.FLAG_DISMISS_KEYGUARD);

        web = new WebView(this);
        web.setBackgroundColor(Color.BLACK);
        web.setOverScrollMode(View.OVER_SCROLL_NEVER);
        web.setLongClickable(false);
        web.setHapticFeedbackEnabled(false);
        web.setOnLongClickListener(new View.OnLongClickListener() {
            @Override public boolean onLongClick(View v) { return true; }
        });
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setTextZoom(100);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setUserAgentString(s.getUserAgentString() + " PCDeck/2");
        pad = new Pad(this, PORT);
        web.addJavascriptInterface(new Bridge(), "DeckApp");
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, String url) {
                return !url.startsWith(DECK); // stay on the deck
            }
            @Override public void onPageFinished(WebView v, String url) {
                if (url.startsWith(DECK)) ui.postDelayed(reveal, 60);
            }
        });

        wait = new TextView(this);
        wait.setTextColor(Color.rgb(0xE8, 0xEE, 0xF6));
        wait.setBackgroundColor(Color.BLACK);
        wait.setTextSize(22);
        wait.setGravity(Gravity.CENTER);
        wait.setPadding(80, 80, 80, 80);

        FrameLayout root = new FrameLayout(this);
        root.addView(web, new FrameLayout.LayoutParams(-1, -1));
        root.addView(pad, new FrameLayout.LayoutParams(0, 0));
        root.addView(wait, new FrameLayout.LayoutParams(-1, -1));
        setContentView(root);
        root.setOnSystemUiVisibilityChangeListener(new View.OnSystemUiVisibilityChangeListener() {
            @Override public void onSystemUiVisibilityChange(int v) { fullScreen(); }
        });
        registerReceiver(screenOn, new IntentFilter(Intent.ACTION_SCREEN_ON));
        orders(getIntent());
    }

    @Override
    protected void onNewIntent(Intent i) {
        super.onNewIntent(i);
        night.woke(SystemClock.elapsedRealtime(), plugged()); // the PC opens the deck
        orders(i);
    }

    /** The PC takes the deck off this tablet. Android refuses that while the app may switch the screen off. */
    private void orders(Intent i) {
        if (i != null && i.getBooleanExtra("leave", false)) policy().removeActiveAdmin(admin());
    }

    @Override
    protected void onStart() {
        super.onStart();
        web.onResume();
        pad.go(true);
        active = true;
        watch(true);
        misses = 0;
        night.woke(SystemClock.elapsedRealtime(), plugged());
        checker = new Thread(new Runnable() {
            @Override public void run() {
                while (active && Thread.currentThread() == checker) {
                    final boolean ok = reachable();
                    ui.post(new Runnable() {
                        @Override public void run() { if (active) show(ok); }
                    });
                    try { Thread.sleep(dark ? NIGHT_MS : ok ? CHECK_MS : WAITING_MS); } catch (InterruptedException e) { return; }
                }
            }
        });
        checker.start();
    }

    @Override
    protected void onStop() {
        active = false;
        watch(false);
        if (checker != null) checker.interrupt();
        pad.go(false);
        web.onPause();
        super.onStop();
    }

    @Override
    protected void onDestroy() {
        unregisterReceiver(screenOn);
        speak(false);
        watch(false);
        pad.place("", web);
        web.destroy();
        super.onDestroy();
    }

    @Override
    public void onBackPressed() { } // the deck is the home screen, so there is nowhere to go back to

    @Override
    public boolean dispatchTouchEvent(MotionEvent e) {
        night.touched(SystemClock.elapsedRealtime());
        // Android collects moves and hands them over once for each picture. The touchpad wants them right away.
        if (quick && e.getActionMasked() == MotionEvent.ACTION_DOWN) getWindow().getDecorView().requestUnbufferedDispatch(e);
        return super.dispatchTouchEvent(e);
    }

    @Override
    public void onWindowFocusChanged(boolean focused) {
        super.onWindowFocusChanged(focused);
        if (focused) fullScreen();
    }

    private void fullScreen() {
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                | View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                | View.SYSTEM_UI_FLAG_LAYOUT_STABLE | View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                | View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION);
    }

    /** Runs after each look for the PC. The screen stays on while the PC answers and goes off without it. */
    private void show(boolean ok) {
        if (night.on) {
            switch (night.tick(SystemClock.elapsedRealtime(), plugged(), ok)) {
                case Night.COME_BACK: dark = false; break; // and on to loading the page
                case Night.SLEEP: sleep(true); return;
                case Night.SPEAK:
                    wait.setText("Your PC is off\n\nThe deck comes on together with it.");
                    shine(-1);
                    return;
                default: return;
            }
        }
        if (ok) {
            misses = 0;
            getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
            if (!loaded) {
                loaded = true;
                wait.setText("");
                pad.place("", web);
                web.loadUrl(DECK);
                ui.postDelayed(reveal, REVEAL_MS); // if the page takes this long, show how far it got
            }
            return;
        }
        if (misses++ == 0) lostAt = SystemClock.elapsedRealtime();
        if (misses < 3) return;
        loaded = false; // load a fresh page when the PC is back
        wait.setText("Waiting for your PC\n\nConnect the USB cable and make sure Perch is running on the computer.");
        wait.setVisibility(View.VISIBLE);
        shine(-1);
        if (SystemClock.elapsedRealtime() - lostAt > GIVE_UP_MS) sleep(true);
    }

    private void speak(boolean on) {
        if (on == (speaker != null)) return;
        if (on) speaker = new Speaker(this);
        else { speaker.stop(); speaker = null; }
    }

    /** Starts and stops the camera and the microphone, as the PC wants. Android only allows them while the app is in front. */
    private void watch(boolean may) {
        may = may && active && !night.on;
        boolean front = !"back".equals(see), look = may && ("front".equals(see) || !front), listen = may && hear;
        if (lens != null && (!look || !lens.is(front))) { lens.stop(); lens = null; }
        if (look && lens == null) lens = new Lens(this, PORT, front);
        if (ear != null && !listen) { ear.stop(); ear = null; }
        if (listen && ear == null) ear = new Ear(this, PORT);
    }

    /** Switches the screen off: first black and without light, then really off. */
    private void sleep(boolean gone) {
        night.begin(plugged(), gone);
        speak(false);
        see = "";
        hear = false;
        watch(false);
        pad.place("", web);
        dark = true;
        loaded = false;
        ui.removeCallbacks(reveal);
        wait.setText("");
        wait.setVisibility(View.VISIBLE);
        shine(0);
        getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        web.loadUrl("about:blank");
        try {
            if (policy().isAdminActive(admin())) policy().lockNow();
        } catch (SecurityException e) { } // then Android's own timeout switches it off
    }

    /** The backlight for this window: 0 is as dark as it gets, -1 is what the tablet is set to. */
    private void shine(float level) {
        WindowManager.LayoutParams p = getWindow().getAttributes();
        if (p.screenBrightness == level) return;
        p.screenBrightness = level;
        getWindow().setAttributes(p);
    }

    private int plugged() {
        Intent i = registerReceiver(null, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));
        return i == null ? 0 : i.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0);
    }

    private DevicePolicyManager policy() { return (DevicePolicyManager) getSystemService(Context.DEVICE_POLICY_SERVICE); }
    private ComponentName admin() { return new ComponentName(this, Admin.class); }

    private static boolean reachable() {
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(DECK + "ping").openConnection(Proxy.NO_PROXY);
            c.setConnectTimeout(1500);
            c.setReadTimeout(1500);
            return c.getResponseCode() == 200 && c.getHeaderField("X-PC-Deck") != null;
        } catch (Exception e) {
            return false;
        } finally {
            if (c != null) c.disconnect();
        }
    }
}

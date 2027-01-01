package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed tablet.apk
var tabletAPK []byte

const (
	tabletPkg   = "local.pcdeck.tablet"
	tabletMain  = tabletPkg + "/.MainActivity"
	tabletAdmin = tabletPkg + "/.Admin"
	apkVersion  = 15 // versionCode in tablet/AndroidManifest.xml
)

// Device is an Android device on a USB cable. Network devices (a TV, for example) are ignored.
type Device struct {
	Serial string `json:"serial"`
	State  string `json:"state"` // device, unauthorized, offline
	Model  string `json:"model"`
}

type LinkStatus struct {
	ADB     bool     `json:"adb"`     // adb.exe was found
	Devices []Device `json:"devices"` // USB devices only
	Chosen  string   `json:"chosen"`
	Ready   bool     `json:"ready"` // the chosen tablet can reach the deck
	Busy    string   `json:"busy"`
	Error   string   `json:"error"`
}

// Link keeps the USB connection to the chosen tablet working.
type Link struct {
	lightMu sync.Mutex // the tablet's own brightness, read now and then
	light   int
	lightAt time.Time

	cfg  *Store
	addr string // adb server
	op   sync.Mutex

	watching func() int  // screens on the tablet that are showing the deck
	idle     func() bool // the other Perch is looking after the tablet
	bare     bool        // in the service: link only, never install or change anything
	helped   func() bool // the service runs the USB server, so it survives signing out

	tools toolSetup

	prepared bool // the tablet's settings have been looked after since Perch started

	linkedAfter atomic.Int64 // milliseconds from start to the first time the deck was opened

	mu      sync.Mutex
	st      LinkStatus
	battery *Battery
}

// Battery is the tablet's own battery.
type Battery struct {
	Level int    `json:"level"`
	State string `json:"state"` // charging, full, draining
}

func newLink(cfg *Store) *Link {
	return &Link{cfg: cfg, addr: "127.0.0.1:5037", watching: func() int { return 0 }, idle: func() bool { return false }, helped: func() bool { return false }}
}

func (l *Link) tabletBattery() *Battery {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.battery
}

func (l *Link) status() LinkStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.st
	st.Chosen = l.cfg.get().Tablet
	st.Devices = append([]Device{}, l.st.Devices...)
	return st
}

func (l *Link) set(f func(*LinkStatus)) {
	l.mu.Lock()
	f(&l.st)
	l.mu.Unlock()
}

func (l *Link) run() {
	started, beat, born, missing := time.Time{}, 0, time.Now(), time.Time{}
	var kept, down, opened time.Time
	tries := 0
	if l.bare {
		l.own()
	}
	pause := func() time.Duration { // look often until the first link after starting, then calm down
		if l.bare || l.linkedAfter.Load() == 0 && time.Since(born) < 2*time.Minute {
			return 300 * time.Millisecond
		}
		return 2 * time.Second
	}
	for ; ; time.Sleep(pause()) {
		if l.idle() {
			l.set(func(s *LinkStatus) { s.Ready = false })
			if l.bare && time.Since(kept) > 3*time.Second {
				kept = time.Now()
				l.keep()
			}
			continue
		}
		adb := findADB()
		l.set(func(s *LinkStatus) { s.ADB = adb != "" })
		if adb == "" {
			l.set(func(s *LinkStatus) { s.Devices, s.Ready = nil, false })
			time.Sleep(3 * time.Second)
			continue
		}
		out, err := l.query("host:devices-l")
		if err != nil {
			l.set(func(s *LinkStatus) { s.Devices, s.Ready = nil, false })
			if down.IsZero() {
				down = time.Now()
			}
			if l.helped() && time.Since(down) < 10*time.Second {
				continue // the service is about to start it
			}
			if time.Since(started) > 30*time.Second {
				started = time.Now()
				if _, err := runADB(20*time.Second, "start-server"); err != nil {
					log.Printf("adb start-server: %v", err)
				}
			}
			continue
		}
		down = time.Time{}
		devs := parseDevices(out)
		chosen := l.cfg.get().Tablet
		present := false
		for _, d := range devs {
			present = present || d.Serial == chosen && d.State == "device"
		}
		was := l.status().Ready
		l.set(func(s *LinkStatus) {
			s.Devices = devs
			if !present {
				s.Ready = false
			}
		})
		if !present {
			l.mu.Lock()
			l.battery = nil
			l.mu.Unlock()
			if l.bare && !missing.IsZero() && time.Since(missing) > 12*time.Second {
				l.refresh() // after sleep or a fast start the old server can miss the tablet
				missing = time.Now().Add(time.Minute)
			} else if missing.IsZero() {
				missing = time.Now()
			}
			continue
		}
		missing = time.Time{}
		if !was && l.op.TryLock() {
			err := l.connect(chosen)
			l.set(func(s *LinkStatus) {
				s.Ready, s.Error = err == nil, ""
				if err != nil {
					s.Error = err.Error()
				}
			})
			if err != nil {
				log.Printf("connect: %v", err)
			} else if l.bare {
				log.Printf("lock screen opened on the tablet, %d s after Windows", upSeconds())
			} else if l.linkedAfter.CompareAndSwap(0, time.Since(born).Milliseconds()) {
				log.Printf("deck opened on the tablet %.1f s after starting", time.Since(born).Seconds())
			}
			l.op.Unlock()
			beat, opened, tries = 0, time.Now(), 0
			continue
		}
		if !opened.IsZero() && time.Since(opened) > 7*time.Second {
			opened = time.Time{}
			if l.watching() == 0 && tries < 3 && l.op.TryLock() { // the screen stayed dark or the page didn't load
				tries++
				log.Printf("nothing shows on the tablet yet, opening it again (%d)", tries)
				_ = l.reverse(chosen)
				if tries > 1 { // it may hold on to a page that stopped working
					_, _ = shell(chosen, "am", "force-stop", tabletPkg)
				}
				_ = openDeck(chosen)
				l.op.Unlock()
				opened = time.Now()
			}
		}
		if l.bare {
			continue
		}
		if beat == 2 && !l.prepared && l.op.TryLock() {
			l.prepared = true
			l.prepare(chosen)
			l.op.Unlock()
		}
		if beat%30 == 0 { // about once a minute
			l.readBattery(chosen)
		}
		if beat%10 == 9 && l.watching() == 0 && l.op.TryLock() {
			// Another program can restart adb, which drops the link without a word. Renewing it is free.
			_ = l.reverse(chosen)
			l.op.Unlock()
		}
		beat++
	}
}

// own replaces a USB server that belongs to the signed-in person with one of the service's. Theirs
// closes when they sign out, and the tablet would go dark until a new one is up.
func (l *Link) own() {
	if _, err := l.query("host:version"); err == nil {
		log.Print("taking over the USB link")
		_, _ = runADB(8*time.Second, "kill-server")
	}
	l.keep()
}

// keep starts the USB server if there is none.
func (l *Link) keep() {
	if _, err := l.query("host:version"); err == nil || findADB() == "" {
		return
	}
	if _, err := runADB(20*time.Second, "start-server"); err != nil {
		log.Printf("adb start-server: %v", err)
	}
}

// refresh restarts the USB server.
func (l *Link) refresh() {
	if l.idle() {
		return
	}
	log.Print("restarting the USB link")
	_, _ = runADB(8*time.Second, "kill-server")
	_, _ = runADB(20*time.Second, "start-server")
}

func (l *Link) reverse(serial string) error {
	_, err := runADB(15*time.Second, "-s", serial, "reverse", "tcp:8777", "tcp:8777")
	return err
}

// connect links the tablet to the PC and opens the deck, then updates the tablet app if a newer one is built in.
func (l *Link) connect(serial string) error {
	if err := l.reverse(serial); err != nil {
		return fmt.Errorf("The tablet is plugged in but the link failed. Unplug the cable, wait a few seconds and plug it back in. (%w)", err)
	}
	opened := openDeck(serial)
	if l.bare {
		return opened
	}
	v := installedVersion(serial)
	if v >= apkVersion {
		return opened
	}
	l.set(func(s *LinkStatus) { s.Busy = "Updating the deck on the tablet" })
	err := installAPK(serial)
	l.set(func(s *LinkStatus) { s.Busy = "" })
	if err != nil {
		log.Printf("tablet app stays at version %d: %v", v, err)
		if v == 0 {
			return err
		}
		return opened
	}
	log.Printf("tablet app updated from version %d to %d", v, apkVersion)
	return openDeck(serial)
}

// prepare lets the tablet app switch the screen off by itself, which Android only allows a "device admin",
// and makes sure that no setting keeps the screen on.
func (l *Link) prepare(serial string) {
	out, err := shell(serial, "dpm", "set-active-admin", tabletAdmin)
	if err != nil || !strings.Contains(out, "Success") {
		log.Printf("the tablet app may not switch the screen off: %v %s", err, lastLine(out))
	}
	was, _ := shell(serial, "settings", "get", "global", "stay_on_while_plugged_in")
	if was = strings.TrimSpace(was); was != "0" && was != "null" {
		_, _ = shell(serial, "settings", "put", "global", "stay_on_while_plugged_in", "0")
		log.Printf("the tablet's screen no longer stays on by itself (it was set to %s)", was)
	}
}

// openDeck wakes the screen and shows the deck. Both run at once because each takes the tablet about a second.
func openDeck(serial string) error {
	out, err := shell(serial, "input keyevent 224 & am start -n "+tabletMain+"; wait; wm dismiss-keyguard")
	if err == nil && strings.Contains(out, "Error") {
		err = errors.New(lastLine(out))
	}
	return must(err, "The deck couldn't open on the tablet")
}

func shell(serial string, args ...string) (string, error) {
	return runADB(12*time.Second, append([]string{"-s", serial, "shell"}, args...)...)
}

var versionRe = regexp.MustCompile(`versionCode=(\d+)`)

// installedVersion is 0 when the tablet app isn't there.
func installedVersion(serial string) int {
	out, _ := shell(serial, "dumpsys", "package", tabletPkg)
	if m := versionRe.FindStringSubmatch(out); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

func installAPK(serial string) error {
	f := filepath.Join(os.TempDir(), "pcdeck-tablet.apk")
	if err := os.WriteFile(f, tabletAPK, 0o644); err != nil {
		return err
	}
	defer os.Remove(f)
	out, err := runADB(90*time.Second, "-s", serial, "install", "-r", f)
	if err != nil || !strings.Contains(out, "Success") {
		log.Printf("install: %v %s", err, out)
		return fmt.Errorf("The tablet refused the app. Unlock the tablet, accept any message on it, and try again. (%s)", lastLine(out))
	}
	return nil
}

// choose makes this device the deck. It runs once; later changes arrive over the cable by themselves.
func (l *Link) choose(serial string) error {
	if err := l.mustBeHere(serial); err != nil {
		return err
	}
	l.op.Lock()
	defer l.op.Unlock()
	l.set(func(s *LinkStatus) { s.Busy, s.Error = "Setting up the tablet", "" })
	defer l.set(func(s *LinkStatus) { s.Busy = "" })

	if err := installAPK(serial); err != nil {
		return err
	}
	old := l.cfg.get().OldHome
	if home := currentHome(serial); home != "" {
		old = home
	}
	if err := l.cfg.update(func(c *Config) { c.Tablet, c.OldHome = serial, old }); err != nil {
		return err
	}
	// Each of these only makes the tablet nicer to use, so a refusal is not a failure.
	for _, c := range [][]string{
		{"cmd", "package", "set-home-activity", tabletMain}, // the tablet starts straight into the deck
		{"locksettings", "set-disabled", "true"},            // no lock screen in the way
		{"settings", "put", "global", "window_animation_scale", "0"},
		{"settings", "put", "global", "transition_animation_scale", "0"},
		{"settings", "put", "global", "animator_duration_scale", "0"},
	} {
		if out, err := shell(serial, c...); err != nil {
			log.Printf("%s: %v %s", strings.Join(c, " "), err, lastLine(out))
		}
	}
	if err := l.connect(serial); err != nil {
		return err
	}
	l.set(func(s *LinkStatus) { s.Ready = true })
	return nil
}

func (l *Link) mustBeHere(serial string) error {
	for _, d := range l.status().Devices {
		if d.Serial == serial && d.State == "device" && serial != "" {
			return nil
		}
	}
	return errors.New("The tablet isn't connected. Plug it in and try again.")
}

// withTablet runs f on the chosen tablet, one job at a time.
func (l *Link) withTablet(f func(serial string) error) error {
	serial := l.cfg.get().Tablet
	if err := l.mustBeHere(serial); err != nil {
		return err
	}
	l.op.Lock()
	defer l.op.Unlock()
	return f(serial)
}

// currentHome is the tablet's home screen, unless that is already the deck.
func currentHome(serial string) string {
	out, _ := shell(serial, "cmd", "package", "resolve-activity", "--brief", "-a", "android.intent.action.MAIN", "-c", "android.intent.category.HOME")
	h := lastLine(out)
	if strings.Count(h, "/") != 1 || strings.ContainsAny(h, " ;&|") || strings.HasPrefix(h, tabletPkg) || strings.HasPrefix(h, "android/") {
		return ""
	}
	return h
}

func (l *Link) setBrightness(percent int) error {
	percent = min(100, max(5, percent))
	if err := l.cfg.update(func(c *Config) { c.Brightness = percent }); err != nil {
		return err
	}
	return l.withTablet(func(serial string) error {
		_, err := shell(serial, fmt.Sprintf("settings put system screen_brightness_mode 0; settings put system screen_brightness %d", percent*255/100))
		return err
	})
}

// brightness is the tablet's own level, while it is connected.
func (l *Link) brightness() (percent int, ok bool) {
	if v := l.cfg.get().Brightness; v > 0 {
		return v, l.status().Ready
	}
	if !l.status().Ready {
		return 0, false
	}
	l.lightMu.Lock()
	defer l.lightMu.Unlock()
	if time.Since(l.lightAt) < time.Minute {
		return l.light, true
	}
	percent = 50
	defer func() { l.light, l.lightAt = percent, time.Now() }()
	_ = l.withTablet(func(serial string) error {
		s, err := shell(serial, "settings", "get", "system", "screen_brightness")
		if n, e := strconv.Atoi(strings.TrimSpace(s)); err == nil && e == nil {
			percent = min(100, (n*100+127)/255)
		}
		return err
	})
	return percent, true
}

// extras are apps a deck doesn't need. Only ones that are really on the tablet are ever touched.
var extras = map[string]string{
	"com.google.android.youtube":                  "YouTube",
	"com.google.android.apps.youtube.music":       "YouTube Music",
	"com.google.android.apps.youtube.kids":        "YouTube Kids",
	"com.google.android.videos":                   "Google TV",
	"com.google.android.apps.photos":              "Photos",
	"com.google.android.apps.maps":                "Maps",
	"com.google.android.gm":                       "Gmail",
	"com.google.android.apps.tachyon":             "Meet",
	"com.google.android.apps.docs":                "Drive",
	"com.google.android.apps.docs.editors.docs":   "Docs",
	"com.google.android.apps.docs.editors.sheets": "Sheets",
	"com.google.android.apps.docs.editors.slides": "Slides",
	"com.google.android.keep":                     "Keep",
	"com.google.android.calendar":                 "Calendar",
	"com.google.android.googlequicksearchbox":     "Google and Assistant",
	"com.google.android.apps.googleassistant":     "Assistant",
	"com.google.android.apps.wellbeing":           "Digital Wellbeing",
	"com.google.android.apps.podcasts":            "Podcasts",
	"com.google.android.apps.books":               "Play Books",
	"com.google.android.apps.magazines":           "News",
	"com.google.android.play.games":               "Play Games",
	"com.google.android.music":                    "Play Music",
	"com.google.android.apps.subscriptions.red":   "Google One",
	"com.google.android.apps.kids.home":           "Kids Space",
	"com.netflix.mediaclient":                     "Netflix",
	"com.netflix.partner.activation":              "Netflix setup",
	"com.facebook.katana":                         "Facebook",
	"com.facebook.appmanager":                     "Facebook updater",
	"com.facebook.services":                       "Facebook services",
	"com.facebook.system":                         "Facebook installer",
	"com.microsoft.office.officehubrow":           "Microsoft 365",
	"com.microsoft.skydrive":                      "OneDrive",
	"com.microsoft.office.outlook":                "Outlook",
	"com.spotify.music":                           "Spotify",
}

func parsePackages(out string) []string {
	var found []string
	for _, line := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "package:"); ok && extras[p] != "" {
			found = append(found, p)
		}
	}
	return found
}

// lighten switches off the extra apps. Nothing is deleted, and putBack undoes it.
func (l *Link) lighten() (names []string, err error) {
	err = l.withTablet(func(serial string) error {
		out, err := shell(serial, "pm", "list", "packages", "-e")
		if err != nil {
			return err
		}
		off := l.cfg.get().TurnedOff
		for _, p := range parsePackages(out) {
			if o, err := shell(serial, "pm", "disable-user", "--user", "0", p); err == nil && strings.Contains(o, "disabled") {
				off = append(off, p)
				names = append(names, extras[p])
			} else {
				log.Printf("disable %s: %v %s", p, err, lastLine(o))
			}
		}
		return l.cfg.update(func(c *Config) { c.TurnedOff = off })
	})
	return
}

func (l *Link) putBack() error {
	return l.withTablet(func(serial string) error { return l.enableAll(serial) })
}

func (l *Link) enableAll(serial string) error {
	var left []string
	for _, p := range l.cfg.get().TurnedOff {
		if o, err := shell(serial, "pm", "enable", p); err != nil || !strings.Contains(o, "enabled") {
			log.Printf("enable %s: %v %s", p, err, lastLine(o))
			left = append(left, p)
		}
	}
	if err := l.cfg.update(func(c *Config) { c.TurnedOff = left }); err != nil {
		return err
	}
	if len(left) > 0 {
		return fmt.Errorf("%d apps couldn't be put back. Keep the tablet unlocked and try again.", len(left))
	}
	return nil
}

// forget gives the tablet back: its home screen, animations and apps return and the deck is removed.
func (l *Link) forget() error {
	err := l.withTablet(func(serial string) error {
		if err := l.enableAll(serial); err != nil {
			return err
		}
		if h := l.cfg.get().OldHome; h != "" {
			_, _ = shell(serial, "cmd", "package", "set-home-activity", h)
		}
		for _, k := range []string{"window_animation_scale", "transition_animation_scale", "animator_duration_scale"} {
			_, _ = shell(serial, "settings", "put", "global", k, "1")
		}
		_, _ = shell(serial, "locksettings", "set-disabled", "false")
		_, _ = runADB(15*time.Second, "-s", serial, "reverse", "--remove", "tcp:8777")
		_, _ = shell(serial, "am", "start", "-n", tabletMain, "--ez", "leave", "true") // it gives up the right to switch the screen off
		time.Sleep(2 * time.Second)
		if out, err := runADB(30*time.Second, "-s", serial, "uninstall", tabletPkg); err != nil {
			return fmt.Errorf("The deck couldn't be removed from the tablet. (%s)", lastLine(out))
		}
		return l.cfg.update(func(c *Config) { c.Tablet, c.OldHome, c.Brightness = "", "", 0 })
	})
	if err == nil {
		l.set(func(s *LinkStatus) { s.Ready, s.Error = false, "" })
	}
	return err
}

func (l *Link) screenshot() (png []byte, err error) {
	err = l.withTablet(func(serial string) error {
		out, err := runADB(20*time.Second, "-s", serial, "exec-out", "screencap", "-p")
		if err == nil && !strings.HasPrefix(out, "\x89PNG") {
			err = errors.New("The tablet didn't send a picture.")
		}
		png = []byte(out)
		return err
	})
	return
}

// screen turns the tablet's screen on or off along with the PC.
func (l *Link) screen(on bool) {
	if serial := l.cfg.get().Tablet; serial != "" && (!on || l.status().Ready) {
		key := "223"
		if on {
			key = "224"
		}
		_, _ = runADB(3*time.Second, "-s", serial, "shell", "input", "keyevent", key)
	}
}

// again opens the deck once more, after the PC slept.
func (l *Link) again() {
	l.screen(true)
	l.set(func(s *LinkStatus) { s.Ready = false })
}

func (l *Link) readBattery(serial string) {
	out, err := shell(serial, "dumpsys", "battery")
	if err != nil {
		return
	}
	b := parseBattery(out)
	l.mu.Lock()
	l.battery = b
	l.mu.Unlock()
}

func parseBattery(out string) *Battery {
	v := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, x, ok := strings.Cut(line, ":"); ok {
			v[strings.TrimSpace(k)] = strings.TrimSpace(x)
		}
	}
	n, err := strconv.Atoi(v["level"])
	if err != nil {
		return nil
	}
	b := &Battery{Level: n, State: "draining"}
	switch v["status"] {
	case "2":
		b.State = "charging"
	case "5":
		b.State = "full"
	}
	return b
}

func lastLine(s string) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(ls[len(ls)-1])
}

// query sends one request to the adb server and returns its reply.
func (l *Link) query(req string) (string, error) {
	c, err := net.DialTimeout("tcp", l.addr, time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := fmt.Fprintf(c, "%04x%s", len(req), req); err != nil {
		return "", err
	}
	head := make([]byte, 8)
	if _, err := io.ReadFull(c, head); err != nil {
		return "", err
	}
	n, err := strconv.ParseUint(string(head[4:]), 16, 16)
	if err != nil {
		return "", err
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c, body); err != nil {
		return "", err
	}
	if string(head[:4]) != "OKAY" {
		return "", errors.New(string(body))
	}
	return string(body), nil
}

var modelRe = regexp.MustCompile(`\bmodel:(\S+)`)

func parseDevices(out string) []Device {
	devs := []Device{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || strings.Contains(f[0], ":") || strings.Contains(f[0], "._adb") || strings.HasPrefix(f[0], "emulator-") {
			continue
		}
		d := Device{Serial: f[0], State: f[1]}
		if m := modelRe.FindStringSubmatch(line); m != nil {
			d.Model = strings.ReplaceAll(m[1], "_", " ")
		}
		devs = append(devs, d)
	}
	return devs
}

var adbOnly string

var adbCache struct {
	sync.Mutex
	path string
}

// findADB looks beside Perch, in Android Studio's folder, in winget's folder and on PATH.
func findADB() string {
	if adbOnly != "" { // the service only runs its own copy
		if _, err := os.Stat(adbOnly); err != nil {
			return ""
		}
		return adbOnly
	}
	adbCache.Lock()
	defer adbCache.Unlock()
	if adbCache.path != "" {
		if _, err := os.Stat(adbCache.path); err == nil {
			return adbCache.path
		}
	}
	adbCache.path = ""
	var try []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		try = append(try, filepath.Join(d, "adb.exe"), filepath.Join(d, "platform-tools", "adb.exe"))
	}
	for _, v := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if d := os.Getenv(v); d != "" {
			try = append(try, filepath.Join(d, "platform-tools", "adb.exe"))
		}
	}
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		try = append(try, filepath.Join(d, "Android", "Sdk", "platform-tools", "adb.exe"))
		m, _ := filepath.Glob(filepath.Join(d, "Microsoft", "WinGet", "Packages", "Google.PlatformTools*", "platform-tools", "adb.exe"))
		try = append(try, m...)
	}
	for _, p := range try {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			adbCache.path = p
			return p
		}
	}
	if p, err := exec.LookPath("adb"); err == nil {
		adbCache.path = p
	}
	return adbCache.path
}

func runADB(limit time.Duration, args ...string) (string, error) {
	p := findADB()
	if p == "" {
		return "", errors.New("adb not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, args...)
	cmd.WaitDelay = time.Second // adb's background server can keep the pipe open
	hideWindow(cmd)
	b, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err != nil {
		return string(b), fmt.Errorf("%s", lastLine(string(b)+"\n"+err.Error()))
	}
	return string(b), nil
}

// allowEye gives the tablet's app the permission for the camera and the microphone, which Android would ask for.
func (l *Link) allowEye() error {
	return l.withTablet(func(serial string) error {
		for _, p := range []string{"CAMERA", "RECORD_AUDIO"} {
			if out, err := shell(serial, "pm", "grant", tabletPkg, "android.permission."+p); err != nil || strings.Contains(out, "Exception") {
				return fmt.Errorf("the tablet didn't allow %s: %v %s", p, err, lastLine(out))
			}
		}
		return nil
	})
}

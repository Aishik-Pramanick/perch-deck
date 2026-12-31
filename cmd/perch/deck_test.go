package main

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHotkeys(t *testing.T) {
	ok := map[string][]uint16{"Ctrl+Shift+M": {0x11, 0x10, 'M'}, "win + d": {0x5B, 'D'}, "F13": {0x7C}, "Alt+Tab": {0x12, 9}, "Ctrl+,": {0x11, 0xBC}}
	for s, want := range ok {
		got, err := parseHotkey(s)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%s: %v %v", s, got, err)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: %v want %v", s, got, want)
			}
		}
	}
	for _, s := range []string{"", "Ctrl", "Ctrl+", "Ctrl+A+B", "Ctrl+Foo", "F99", "é"} {
		if _, err := parseHotkey(s); err == nil {
			t.Fatalf("%q accepted", s)
		}
	}
}

func TestDevicesSkipNetworkOnes(t *testing.T) {
	d := parseDevices("HA1ABCDE               device product:LenovoTB-X306X model:Lenovo_TB_X306X device:X306X transport_id:3\n" +
		"192.168.1.20:5555      device product:tv model:EcoTV\nadb-X._adb-tls-connect._tcp. device model:Phone\nemulator-5554 device\nPHONE1 unauthorized usb:1-2 transport_id:4\n")
	if len(d) != 2 || d[0].Model != "Lenovo TB X306X" || d[1].State != "unauthorized" {
		t.Fatalf("%+v", d)
	}
}

func TestTemps(t *testing.T) {
	var n lhmNode
	_ = json.Unmarshal([]byte(`{"Text":"Sensor","Children":[{"Text":"i5","Children":[
	 {"Text":"Core Max","Value":"61.0 °C","SensorId":"/intelcpu/0/temperature/9"},
	 {"Text":"CPU Package","Value":"58,5 °C","SensorId":"/intelcpu/0/temperature/8"},
	 {"Text":"P-Core #1 Distance to TjMax","Value":"40 °C","SensorId":"/intelcpu/0/temperature/1"},
	 {"Text":"GPU Core","Value":"47.0 °C","SensorId":"/gpu-nvidia/0/temperature/0"},
	 {"Text":"CPU Total","Value":"12 %","SensorId":"/intelcpu/0/load/0"}]}]}`), &n)
	c, g := pickTemps(n)
	if c == nil || *c != 58.5 || g == nil || *g != 47 {
		t.Fatal(c, g)
	}
}

func TestGuardAndTargetsStayPrivate(t *testing.T) {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	h := a.deckHandler()
	do := func(method, path, host string, hdr map[string]string) int {
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r.Host = host
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := do("GET", "/ping", "localhost:8777", nil); c != 200 {
		t.Fatal(c)
	}
	if c := do("GET", "/ping", "evil.example:8777", nil); c != 403 {
		t.Fatal("rebinding", c)
	}
	if c := do("POST", "/key/99", "localhost:8777", nil); c != 403 {
		t.Fatal("no header", c)
	}
	if c := do("POST", "/key/99", "localhost:8777", map[string]string{"X-PC-Deck": "1", "Origin": "https://evil.example"}); c != 403 {
		t.Fatal("origin", c)
	}
	if c := do("POST", "/key/99", "localhost:8777", map[string]string{"X-PC-Deck": "1", "Origin": "http://localhost:8777"}); c != 404 {
		t.Fatal("own page", c)
	}
	if c := do("PUT", "/keys", "localhost:8777", map[string]string{"X-PC-Deck": "1"}); c != http.StatusMethodNotAllowed && c != 404 {
		t.Fatal("settings reachable from the tablet", c)
	}
	if strings.Contains(string(a.keysMessage()), "explorer.exe") {
		t.Fatal("target sent to tablet")
	}
}

func TestGPUChip(t *testing.T) {
	a := gpuChip("pid_42_luid_0x00000000_0x0000C8F5_phys_0_eng_0_engtype_3D")
	b := gpuChip("pid_9_luid_0x00000000_0x0000C8F5_phys_0_eng_0_engtype_3D")
	c := gpuChip("pid_9_luid_0x00000000_0x0000D111_phys_0_eng_0_engtype_3D")
	if a == "" || a != b || a == c {
		t.Fatal(a, b, c)
	}
}

func TestTabletReplies(t *testing.T) {
	b := parseBattery("Current Battery Service state:\n  AC powered: false\n  USB powered: true\n  status: 2\n  health: 2\n  level: 84\n  scale: 100\n")
	if b == nil || b.Level != 84 || b.State != "charging" {
		t.Fatalf("%+v", b)
	}
	if b = parseBattery("status: 3\nlevel: 18"); b.State != "draining" {
		t.Fatalf("%+v", b)
	}
	if parseBattery("error") != nil {
		t.Fatal("made up a battery")
	}
	p := parsePackages("package:com.google.android.youtube\r\npackage:com.android.systemui\npackage:com.google.android.gms\npackage:com.android.chrome\n")
	if len(p) != 1 || p[0] != "com.google.android.youtube" {
		t.Fatal("would switch off", p)
	}
	if m := versionRe.FindStringSubmatch("    versionCode=2 minSdk=21 targetSdk=26"); m == nil || m[1] != "2" {
		t.Fatal(m)
	}
}

func TestTaskXML(t *testing.T) {
	x := taskXML("S-1-5-21-1-2-3-1001", `C:\A & B\Perch.exe`)
	var v struct {
		Trigger string `xml:"Triggers>LogonTrigger>UserId"`
		Command string `xml:"Actions>Exec>Command"`
	}
	if err := xml.Unmarshal([]byte(strings.Replace(x, "UTF-16", "UTF-8", 1)), &v); err != nil {
		t.Fatal(err)
	}
	if v.Trigger != "S-1-5-21-1-2-3-1001" || v.Command != `C:\A & B\Perch.exe` {
		t.Fatalf("%+v", v)
	}
}

func TestRecorder(t *testing.T) {
	f := filepath.Join(t.TempDir(), "cpu.txt")
	r := newRecorder(f)
	r.about = func(p Proc) string { return "about " + p.Name }
	at := time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC)
	step := func(n int, total float64, all ...Proc) {
		for i := 0; i < n; i++ {
			at = at.Add(time.Second)
			r.add(at, total, 60, all)
		}
	}
	step(20, 2, Proc{4, 0, "System", 1})
	if _, err := os.Stat(f); err == nil {
		t.Fatal("wrote while calm")
	}
	step(20, 27, Proc{4, 0, "System", 1}, Proc{77, 1, "odd.exe", 25})
	step(50, 2, Proc{4, 0, "System", 1}, Proc{9, 1, "Taskmgr.exe", 0.5})
	b, _ := os.ReadFile(f)
	for _, want := range []string{"about odd.exe", "odd.exe(77) 25.0", "taskmgr open", "taskmgr closed", "cpu   2%"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("missing %q in\n%s", want, b)
		}
	}
	if n, c := busiest([]Proc{{1, 0, "a.exe", 5}, {2, 0, "b.exe", 4}, {3, 0, "b.exe", 4}}); n != "b.exe" || c != 8 {
		t.Fatal(n, c)
	}
}

func TestSigningOutShowsTheLockScreenAtOnce(t *testing.T) {
	var session atomic.Value
	session.Store("open")
	f := newFront()
	f.back = "127.0.0.1:1"
	f.session = func() string { return session.Load().(string) }
	f.clock = func() (string, string, string) { return "11:52", "AM", "Wed 30 Dec" }
	f.enter = func(string) error { t.Fatal("typed while signing out"); return nil }
	h := f.handler()
	go f.watch()
	is := func(want string) {
		t.Helper()
		for i := 0; i < 40 && f.state().State != want; i++ {
			time.Sleep(25 * time.Millisecond)
		}
		if got := f.state().State; got != want {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	is("open")
	r := httptest.NewRequest("POST", "http://127.0.0.1:8777/lock/leaving", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal("a plain page may not do this", w.Code)
	}
	r.Header.Set("X-PC-Deck", "1")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	is("leaving")
	if f.unlock("1234") == nil {
		t.Fatal("accepted a PIN while signing out")
	}
	session.Store("signin")
	is("signin")
	session.Store("open") // signing in again must not look like leaving
	is("open")
}

func TestUpdateTakesThePlaceOfTheProgram(t *testing.T) {
	d := t.TempDir()
	up, home := filepath.Join(d, "Update Perch.exe"), filepath.Join(d, mainName)
	_ = os.WriteFile(home, []byte("old"), 0o755)
	_ = os.WriteFile(up, []byte("new"), 0o755)
	if next, err := takePlace(up); err != nil || next != home {
		t.Fatal(next, err)
	}
	if b, _ := os.ReadFile(home); string(b) != "new" {
		t.Fatalf("%s", b)
	}
	if next, err := takePlace(home); err != nil || next != "" {
		t.Fatal(next, err)
	}
	for i := 0; i < 40 && exists(up); i++ {
		time.Sleep(25 * time.Millisecond)
	}
	if exists(up) {
		t.Fatal("the update file is still there")
	}
}

// fakePC behaves like Windows: a volume key works a moment later, unless an administrator's window is in front.
type fakePC struct {
	mu      sync.Mutex
	level   int
	muted   bool
	blocked bool
	keys    []uint16
}

func (p *fakePC) knob() *Knob {
	return &Knob{
		level: func() (int, bool, error) { p.mu.Lock(); defer p.mu.Unlock(); return p.level, p.muted, nil },
		setLevel: func(v int) error {
			p.mu.Lock()
			p.level = v
			p.mu.Unlock()
			return nil
		},
		setMute: func(m bool) error { p.mu.Lock(); p.muted = m; p.mu.Unlock(); return nil },
		press: func(vk uint16) error {
			go func() {
				time.Sleep(25 * time.Millisecond)
				p.mu.Lock()
				defer p.mu.Unlock()
				if p.blocked {
					return
				}
				p.keys = append(p.keys, vk)
				switch vk {
				case keyUp:
					p.level, p.muted = min(100, p.level+2), false
				case keyDown:
					p.level = max(0, p.level-2)
				case keyMute:
					p.muted = !p.muted
				}
			}()
			return nil
		},
	}
}

func (p *fakePC) now() (level int, muted bool, keys int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.level, p.muted, len(p.keys)
}

func TestVolumeShowsOnThePC(t *testing.T) {
	no := false
	for _, want := range []int{0, 1, 2, 47, 99, 100} {
		p := &fakePC{level: 30, muted: true}
		if err := p.knob().set(&want, &no); err != nil {
			t.Fatal(err)
		}
		time.Sleep(60 * time.Millisecond)
		if l, m, n := p.now(); l != want || m || n != 1 {
			t.Fatalf("want %d: %d %v, %d keys", want, l, m, n)
		}
	}
	// A drag shows the display at once, doesn't press a key for every step, and ends on the last level.
	p := &fakePC{level: 30}
	k := p.knob()
	for v := 31; v <= 60; v++ {
		if err := k.set(&v, &no); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(settle + 150*time.Millisecond)
	if l, _, n := p.now(); l != 60 || n != 2 {
		t.Fatalf("%d, %d keys", l, n)
	}
	// Mute goes both ways, and still works when Windows ignores the key.
	for _, blocked := range []bool{false, true} {
		p := &fakePC{level: 30, blocked: blocked}
		k := p.knob()
		for _, m := range []bool{true, true, false} {
			err := k.set(nil, &m)
			if l, now, _ := p.now(); err != nil || now != m || l != 30 {
				t.Fatalf("mute %v blocked %v: %v %d %v", m, blocked, err, l, now)
			}
		}
		want := 50
		_ = k.set(&want, &no)
		if l, _, _ := p.now(); l != 50 {
			t.Fatal(l)
		}
	}
}

func TestSettingsWindow(t *testing.T) {
	for s, want := range map[string]bool{"http://127.0.0.1:8778/": true, "http://localhost:8778": true, "http://localhost:8777/": false, "https://claude.ai": false, "http://127.0.0.1:8778/tablet/screen.png": false, "notepad.exe": false} {
		if isSettings(s) != want {
			t.Fatal(s)
		}
	}
	for s, want := range map[string]bool{`C:\Program Files\Google\Chrome\Application\chrome.exe`: true, `C:\x\Brave.exe`: true, `C:\Program Files\Mozilla Firefox\firefox.exe`: false, "": false} {
		if windowBrowser(s) != want {
			t.Fatal(s)
		}
	}
	if b, _ := webFS.ReadFile("web/settings.html"); !strings.Contains(string(b), "<title>"+settingsTitle+"</title>") {
		t.Fatal("the window can't be found by its title")
	}
}

func TestWebsitesUseIconsFromThisPC(t *testing.T) {
	apps := []AppEntry{{Name: "Claude", ID: "app-claude"}, {Name: "Google Chrome", ID: "app-chrome"}}
	browser := func() string { return "chrome.exe" }
	for target, want := range map[string]string{
		"https://claude.ai": "app-claude", "https://www.google.com": "chrome.exe", "https://www.google.com/maps": "",
		"https://example.com": "", "https://": "", "http://192.168.1.1": "",
	} {
		if got := webIcon(target, apps, browser); got != want {
			t.Errorf("%s: %q, want %q", target, got, want)
		}
	}
}

func TestGettingPastTheLockPicture(t *testing.T) {
	try := func(first string, locked bool, closesOn int) (ok bool, keys []uint16) {
		name, change := first, time.Time{}
		ok = reachSignIn(func() string {
			if !change.IsZero() && time.Now().After(change) {
				name = "Winlogon"
			}
			return name
		}, func() bool { return locked }, func(vk uint16) error {
			keys = append(keys, vk)
			if len(keys) == closesOn {
				change = time.Now().Add(200 * time.Millisecond)
			}
			return nil
		}, 1500*time.Millisecond)
		return
	}
	if ok, keys := try("Winlogon", false, 0); !ok || len(keys) != 0 {
		t.Fatal("before sign-in", ok, keys)
	}
	if ok, keys := try("Default", true, 1); !ok || len(keys) != 1 {
		t.Fatal("locked", ok, keys)
	}
	if ok, keys := try("Default", true, 2); !ok || len(keys) != 2 {
		t.Fatal("picture that ignores the first key", ok, keys)
	}
	if ok, keys := try("Default", false, 1); ok || len(keys) != 0 {
		t.Fatal("sent keys to an unlocked desktop", ok, keys)
	}
	if ok, _ := try("Screen-saver", true, 1); ok {
		t.Fatal("another screen")
	}
}

func TestOldNameGoesAway(t *testing.T) {
	dir := t.TempDir()
	old, now := filepath.Join(dir, oldName+".exe"), filepath.Join(dir, mainName)
	for _, f := range []string{old, now} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	leaveOldName(filepath.Join(dir, "Update Perch.exe")) // only the program in its place may do it
	if !exists(old) {
		t.Fatal("removed too early")
	}
	if next, err := takePlace(filepath.Join(dir, "Update Perch.exe")); err == nil || next != now {
		t.Fatal(next, err)
	}
	leaveOldName(now)
	if exists(old) || !exists(now) {
		t.Fatal("the old program is still there")
	}
}

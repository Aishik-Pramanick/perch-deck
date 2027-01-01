//go:build !windows

package main

import (
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadyMadePagesAreWhole(t *testing.T) {
	for _, k := range kits {
		if len(k.Keys) != appSlots {
			t.Errorf("%s has %d keys", k.ID, len(k.Keys))
		}
		seen := map[string]bool{}
		for _, key := range k.Keys {
			if checkKey(&key) != nil || seen[key.Target] || len([]rune(key.Label)) > 16 {
				t.Errorf("%s: %+v", k.ID, key)
			}
			seen[key.Target] = true
		}
		if kitOf(k.Match) != findKit(k.ID) {
			t.Errorf("%s doesn't know its own program", k.ID)
		}
	}
	for match, want := range map[string]string{"exe:Photoshop.exe": "photoshop", "exe:Adobe Premiere Pro.exe": "premiere", "exe:adobe premiere pro (beta).exe": "premiere", "exe:EXCEL.EXE": "excel",
		"exe:adobe premiere elements.exe": "", "exe:adobe premiere rush.exe": "", "exe:photoshopelementseditor.exe": "", "id:Excel": "", "": ""} {
		if k := kitOf(match); k == nil && want != "" || k != nil && k.ID != want {
			t.Errorf("%s: %v", match, k)
		}
	}
	for name, want := range map[string]bool{"excel": true, "microsoft excel 2019": true, "excellence": false, "wps excel": false} {
		if findKit("excel").called(name) != want {
			t.Error(name)
		}
	}
}

func TestReadyMadePagesShow(t *testing.T) {
	c := Config{}
	if p, k := c.front("exe:photoshop.exe"); p != -1 || k != "photoshop" {
		t.Fatal(p, k)
	}
	c.NoKits = []string{"photoshop"}
	if _, k := c.front("exe:photoshop.exe"); k != "" || !c.wantsFront() {
		t.Fatal("switched off, and still there")
	}
	c = Config{Follow: []Rule{{Page: 2, Program: Program{"exe:Photoshop.exe", "Mine", ""}}}}
	if p, k := c.front("exe:photoshop.exe"); p != 2 || k != "" {
		t.Fatal("a page of one's own comes first", p, k)
	}
	if (Config{NoKits: []string{"photoshop", "premiere", "excel"}}).wantsFront() {
		t.Fatal("nothing to look for")
	}

	apps, log, front := filepath.Join(t.TempDir(), "apps"), filepath.Join(t.TempDir(), "log"), filepath.Join(t.TempDir(), "front")
	_ = os.WriteFile(apps, []byte("Adobe Photoshop 2026\nAdobe Photoshop 2027\nAdobe Photoshop Express\nNotepad"), 0o600)
	t.Setenv("DEMO_APPS", apps)
	t.Setenv("DEMO_PEN", log)
	t.Setenv("DEMO_FRONT", front)
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "config.json")))
	if e, ok := a.kitApp(findKit("photoshop")); !ok || e.Name != "Adobe Photoshop 2027" {
		t.Fatal(e)
	}
	if _, ok := a.kitApp(findKit("excel")); ok {
		t.Fatal("there is no Excel here")
	}
	h := a.deckHandler()
	if code, s := ask(h, "POST", "/kit/photoshop/1", "8777", ""); code != 200 {
		t.Fatal(code, s)
	}
	if b, _ := os.ReadFile(log); strings.TrimSpace(string(b)) != "keys [66]" {
		t.Fatalf("%s", b)
	}
	for _, bad := range []string{"/kit/photoshop/18", "/kit/photoshop/-1", "/kit/paint/0", "/kit/photoshop/x"} {
		if code, _ := ask(h, "POST", bad, "8777", ""); code != 404 {
			t.Error(bad, code)
		}
	}
	var m struct{ Kits map[string]kitView }
	if err := json.Unmarshal(a.keysMessage(), &m); err != nil || len(m.Kits["excel"].Keys) != appSlots || m.Kits["excel"].Keys[0].Action != "sumcells" {
		t.Fatal(err, m.Kits["excel"])
	}

	s := a.settingsHandler()
	if code, _ := ask(s, "POST", "/kits", "8778", `{"id":"photoshop","on":false}`); code != 200 || !slices.Equal(a.cfg.get().NoKits, []string{"photoshop"}) {
		t.Fatal(a.cfg.get().NoKits)
	}
	if code, _ := ask(s, "POST", "/kits", "8778", `{"id":"nothing","on":false}`); code != 400 {
		t.Fatal(code)
	}
	b := a.backup()
	_ = a.setKit("photoshop", true)
	if len(a.cfg.get().NoKits) != 0 || a.restore(b) != nil || len(a.cfg.get().NoKits) != 1 {
		t.Fatal("a copy forgets it")
	}
	_ = a.setKit("photoshop", true)

	stats := a.stats.subscribe()
	defer a.stats.unsubscribe(stats)
	sub := a.front.subscribe()
	_ = os.WriteFile(front, []byte("exe:excel.exe"), 0o600)
	go a.followFront()
	for want, end := `{"page":-1,"kit":"excel"}`, time.After(3*time.Second); ; {
		select {
		case b := <-sub:
			if string(b) == want {
				return
			}
		case <-end:
			t.Fatal("the tablet heard nothing")
		}
	}
}

func TestWindowsOfAnApp(t *testing.T) {
	chrome, tube, claude := appWindow{1, "exe:chrome.exe", "Chrome"}, appWindow{2, "exe:chrome.exe", "Chrome._crx_agimn"}, appWindow{3, "id:Claude_x!Claude", "Claude_x!Claude"}
	second, shop, edge := appWindow{4, "exe:chrome.exe", "Chrome"}, appWindow{5, "exe:photoshop.exe", ""}, appWindow{6, "exe:msedge.exe", "www.youtube.com-54E21B02_pd8mbgmqs65xy!App"}
	for i, c := range []struct {
		t    aim
		w    appWindow
		want bool
	}{
		{aim{"exe:chrome.exe", "Chrome"}, chrome, true}, {aim{"exe:chrome.exe", "Chrome"}, tube, false}, {aim{"exe:chrome.exe", ""}, tube, false}, {aim{"exe:chrome_proxy.exe", "Chrome._crx_agimn"}, tube, true},
		{aim{"exe:chrome_proxy.exe", "Chrome._crx_agimn"}, chrome, false}, {aim{"id:Claude_x!Claude", ""}, claude, true}, {aim{"exe:photoshop.exe", `{6D8}\Photoshop.exe`}, shop, true},
		{aim{"exe:explorer.exe", ""}, appWindow{7, "exe:explorer.exe", "Microsoft.Windows.Explorer"}, true}, {aim{"exe:explorer.exe", ""}, appWindow{8, "exe:explorer.exe", "Microsoft.Windows.ControlPanel"}, false}, {aim{"", "Microsoft.Windows.ControlPanel"}, appWindow{8, "exe:explorer.exe", "Microsoft.Windows.ControlPanel"}, true},
		{aim{"exe:msedge.exe", "MSEdge"}, edge, false}, {aim{"", "www.youtube.com-54E21B02_pd8mbgmqs65xy!App"}, edge, true}, {aim{}, shop, false},
	} {
		if c.t.hits(c.w) != c.want {
			t.Errorf("%d: %+v and %+v", i, c.t, c.w)
		}
	}
	all, t1 := []appWindow{chrome, tube, second, shop}, aim{"exe:chrome.exe", "Chrome"}
	for front, want := range map[uintptr][2]any{1: {uintptr(4), true}, 4: {uintptr(1), true}, 5: {uintptr(1), false}, 2: {uintptr(1), false}} {
		if h, in := nextWindow(all, front, t1); h != want[0] || in != want[1] {
			t.Error("in front", front, "goes to", h, in)
		}
	}
	if h, in := nextWindow(all, 5, aim{match: "exe:photoshop.exe"}); h != 0 || !in {
		t.Error("one window, in front already", h, in)
	}
	if h, in := nextWindow(all, 5, aim{match: "exe:gone.exe"}); h != 0 || in {
		t.Error(h, in)
	}
	for target, want := range map[string]aim{"calc.exe": {match: "id:Microsoft.WindowsCalculator_8wekyb3d8bbwe!App"}, "https://claude.ai": {}, "shell:Downloads": {}, `C:\Tools\App One.EXE`: {match: "exe:app one.exe"}, "explorer.exe": {match: "exe:explorer.exe"}, `C:\Photos`: {}, "setup.exe -x": {}} {
		if got := readAim(target); got != want {
			t.Errorf("%s: %+v", target, got)
		}
	}
}

func TestKeysOfOpenApps(t *testing.T) {
	log, wins := filepath.Join(t.TempDir(), "log"), filepath.Join(t.TempDir(), "wins")
	t.Setenv("DEMO_PEN", log)
	t.Setenv("DEMO_WINDOWS", wins)
	_ = os.WriteFile(wins, []byte("exe:taskmgr.exe exe:explorer.exe"), 0o600)
	a := newApp(loadConfig("")) // Files is key 0 and Tasks key 6
	if s := string(a.openMessage()); s != `{"rev":1,"keys":[0,6]}` {
		t.Fatal(s)
	}
	if code, s := ask(a.deckHandler(), "POST", "/key/0", "8777", ""); code != 200 {
		t.Fatal(s)
	}
	if b, _ := os.ReadFile(log); strings.TrimSpace(string(b)) != "raise 2" {
		t.Fatalf("%s", b)
	}
}

func TestKeysForTheTablet(t *testing.T) {
	a := newApp(loadConfig(""))
	_ = a.cfg.update(func(c *Config) { c.Keys[3] = Key{"action", "showclips", "Copied"} })
	if code, s := ask(a.deckHandler(), "POST", "/key/3", "8777", ""); code != 200 || strings.TrimSpace(s) != `{"show":"showclips"}` {
		t.Fatal(code, s)
	}
	if _, err := checkSteps(steps(Key{"action", "showpad", ""})); err == nil {
		t.Fatal("a step can't open something on the tablet")
	}
	for id := range tabletActions {
		if _, ok := findAction(id); !ok {
			t.Error(id)
		}
	}
}

func TestPadPresses(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("DEMO_PEN", log)
	did := func() string {
		b, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", " | ")
	}
	was := madeUp
	defer func() { madeUp = was }()
	madeUp = image.Pt(960, 540)
	s := &padSession{buttons: map[string]bool{}, keys: map[string]heldKey{}}
	s.touch.out, s.touch.feel = s, feel{speed: 50, tap: true}
	do := func(js string) {
		t.Helper()
		var m fromPad
		if err := json.Unmarshal([]byte(js), &m); err != nil {
			t.Fatal(err)
		}
		if err := s.handle(m); err != nil {
			t.Fatal(js, err)
		}
	}
	for _, c := range []struct{ in, want string }{
		{`{"ask":5}`, ""}, {`{"still":true}`, ""}, {`{"shape":{"w":1248,"h":696,"mm":211,"left":[0,592,624,104],"right":[624,592,624,104]}}`, ""},
		{`{"f":[[0,100,600,0.3,50]],"t":1000}`, "button 0x2"}, {`{"f":[[0,100,600,0.3,50],[1,700,600,0.3,50]],"t":1100}`, "button 0x8"}, {`{"f":[[1,700,600,0.3,50]],"t":1200}`, "button 0x4"}, {`{"f":[],"t":1300}`, "button 0x10"},
		{`{"f":[[0,300,300,0.3,50]],"t":2000}`, ""}, {`{"f":[[0,310,300,0.3,50]],"t":2014}`, "mouse 15 0"}, {`{"f":[[0,310,1e9,0.3,50]],"t":2028}`, ""}, {`{"f":[],"t":2400}`, ""},
		{`{"k":"a","on":true}`, "hold [65] true"}, {`{"k":"a","on":true}`, "hold [65] true"}, {`{"k":"a"}`, "hold [65] false"}, {`{"k":"a"}`, ""},
		{`{"k":"A","on":true}`, `type "A"`}, {`{"k":"A"}`, ""}, {`{"k":"é","on":true}`, `type "é"`}, {`{"k":"é"}`, ""},
		{`{"k":"shift","on":true}`, "hold [16] true"}, {`{"k":"A","on":true}`, "hold [65] true"}, {`{"k":"A"}`, "hold [65] false"}, {`{"k":"a","on":true}`, `type "a"`}, {`{"k":"a"}`, ""}, {`{"k":"shift"}`, "hold [16] false"},
		{`{"k":"ctrl","on":true}`, "hold [17] true"}, {`{"k":"C","on":true}`, "hold [67] true"},
	} {
		do(c.in)
		if d := did(); d != c.want {
			t.Fatalf("%s did %q, wanted %q", c.in, d, c.want)
		}
	}
	do(`{"f":[[3,700,600,0.3,50]],"t":9000}`)
	did()
	s.letGo()
	if d := did(); d != "button 0x10 | hold [67] false | hold [17] false" {
		t.Fatal(d)
	}
	if err := s.handle(fromPad{Key: "Format", On: true}); err == nil || len(s.keys) != 0 {
		t.Fatal("an unknown key")
	}
}

func TestCopiedTexts(t *testing.T) {
	file, lock := filepath.Join(t.TempDir(), "clip"), filepath.Join(t.TempDir(), "lock")
	t.Setenv("DEMO_CLIP", file)
	t.Setenv("DEMO_LOCK", lock)
	a := newApp(loadConfig(""))
	h := a.deckHandler()
	read := func() (on bool, texts []string) {
		var v struct {
			On   bool
			List []struct{ Text string }
		}
		code, s := ask(h, "GET", "/clips", "8777", "")
		if code != 200 || json.Unmarshal([]byte(s), &v) != nil {
			t.Fatal(code, s)
		}
		for _, c := range v.List {
			texts = append(texts, c.Text)
		}
		return v.On, texts
	}
	go a.watchClips()
	_ = os.WriteFile(file, []byte("before"), 0o600)
	time.Sleep(700 * time.Millisecond)
	if on, list := read(); on || len(list) != 0 {
		t.Fatal("nobody has switched it on", list)
	}
	if code, _ := ask(h, "POST", "/clips", "8777", `{"on":true}`); code != 200 {
		t.Fatal(code)
	}
	time.Sleep(time.Second)
	_ = os.WriteFile(file, []byte("after"), 0o600)
	time.Sleep(time.Second)
	if on, list := read(); !on || !slices.Equal(list, []string{"after", "before"}) {
		t.Fatal(on, list)
	}
	_ = os.WriteFile(lock, []byte("locked"), 0o600)
	for _, r := range [][2]string{{"GET", "/clips"}, {"POST", "/clips/1/paste"}, {"POST", "/clips"}} {
		if code, _ := ask(h, r[0], r[1], "8777", "{}"); code != http.StatusLocked {
			t.Error("while locked", r, code)
		}
	}
	_ = os.WriteFile(lock, []byte("open"), 0o600)
	_ = a.setClips(false)
	if on, list := read(); on || len(list) != 0 {
		t.Fatal("switched off, and still there", list)
	}
	for i := range 30 {
		a.clips.add(fmt.Sprint("text ", i%25))
	}
	a.clips.add("  \n")
	a.clips.add(strings.Repeat("x", longestClip+1))
	if l := a.clips.list; len(l) != maxClips || l[0].Text != "text 4" {
		t.Fatal(len(l), l[0])
	}
}

func TestPadStaysOutWhileLocked(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "lock")
	t.Setenv("DEMO_LOCK", lock)
	_ = os.WriteFile(lock, []byte("locked"), 0o600)
	h := newApp(loadConfig("")).deckHandler()
	r := httptest.NewRequest("GET", "http://localhost:8777/pad", nil)
	r.Header.Set("Origin", "http://localhost:8777")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusLocked {
		t.Error(w.Code)
	}
	r.Header.Set("Origin", "http://evil.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Error("another website", w.Code)
	}
}

func TestNewVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"2.17.0", "2.17.1", true}, {"2.17.0", "v2.18.0", true}, {"2.9.9", "2.10.0", true}, {"2.17.0", "2.17.0", false}, {"2.17.0", "2.16.9", false}, {"2.17.0", "3", false}, {"2.17.0", "3.0.0-beta", false}} {
		if newer(c.a, c.b) != c.want {
			t.Error(c)
		}
	}
	answer, code := `{"tag_name":"v9.1.2"}`, 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code); fmt.Fprint(w, answer) }))
	defer s.Close()
	a := newApp(loadConfig(""))
	a.newestURL = s.URL
	if c, b := ask(a.settingsHandler(), "POST", "/newest", "8778", ""); c != 200 || strings.TrimSpace(b) != `{"newer":true,"version":"9.1.2"}` {
		t.Fatal(c, b)
	}
	for _, bad := range []struct {
		s string
		c int
	}{{`{"tag_name":"javascript:x"}`, 200}, {`nothing`, 200}, {`{}`, 403}} {
		answer, code = bad.s, bad.c
		if c, _ := ask(a.settingsHandler(), "POST", "/newest", "8778", ""); c != 502 {
			t.Error(bad, c)
		}
	}
	if c, _ := ask(a.settingsHandler(), "POST", "/page/other", "8778", ""); c != 404 {
		t.Error(c)
	}
	if c, _ := ask(a.deckHandler(), "POST", "/newest", "8777", ""); c == 200 {
		t.Error("the tablet can ask, too")
	}
}

func TestReportKeepsNamesOut(t *testing.T) {
	t.Setenv("HOME", "/home/priya.sharma")
	t.Setenv("USERNAME", "priya.sharma")
	st := LinkStatus{Chosen: "HA1ABCDE", Devices: []Device{{Serial: "ZX99"}}}
	got := private(`opened /home/Priya.Sharma/notes and C:\Users\priya.sharma\x on HA1ABCDE and ZX99`, st)
	if got != `opened %USERPROFILE%/notes and C:\Users\(user)\x on (tablet) and (tablet)` {
		t.Fatal(got)
	}
	a := newApp(loadConfig(""))
	if r := a.report(); !strings.Contains(r, "Perch "+version) || !strings.Contains(r, "Windows 11") {
		t.Fatal(r)
	}
}

func TestStartingAgainAfterACrash(t *testing.T) {
	for code, want := range map[uint32]bool{0: false, 1: false, 2: true, 0xC0000005: true, 0x40010004: false, 0xC000013A: false} {
		if crashed(code) != want {
			t.Errorf("%#x", code)
		}
	}
	dir, now := t.TempDir(), time.Now()
	for i, want := range []bool{true, true, true, false, false} {
		if got := mayStart(dir, now.Add(time.Duration(i)*time.Second)); got != want {
			t.Error(i, got)
		}
	}
	if !mayStart(dir, now.Add(11*time.Minute)) {
		t.Error("much later it may")
	}
}

func TestACrashIsWrittenDown(t *testing.T) {
	if dir := os.Getenv("CRASH_HERE"); dir != "" {
		noteCrashes(dir)
		done := make(chan bool)
		go func() { panic("a fault on purpose") }()
		<-done
	}
	dir := t.TempDir()
	c := exec.Command(os.Args[0], "-test.run", "TestACrashIsWrittenDown")
	c.Env = append(os.Environ(), "CRASH_HERE="+dir)
	if err := c.Run(); err == nil {
		t.Fatal("it didn't crash")
	} else if e, ok := err.(*exec.ExitError); !ok || !crashed(uint32(e.ExitCode())) {
		t.Fatal(err)
	}
	noteCrashes(dir)
	b, _ := os.ReadFile(filepath.Join(dir, crashKept))
	if !strings.Contains(string(b), "a fault on purpose") {
		t.Fatalf("%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, crashFile)); len(b) != 0 {
		t.Fatal("the new run begins with an empty note")
	}
}

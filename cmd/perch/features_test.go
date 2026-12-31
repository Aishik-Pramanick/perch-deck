//go:build !windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func steps(k ...Key) string { b, _ := json.Marshal(k); return string(b) }

func TestTextAndStepsAreChecked(t *testing.T) {
	good := []Key{{"text", "  Dear sir, ", ""}, {"sound", "spk", "Speakers"}, {"steps", steps(Key{"open", "notepad.exe", "Notepad"}, Key{"wait", "500", ""}, Key{"text", "Hi\nthere", ""}), "Letter"}}
	for _, k := range good {
		if err := checkKey(&k); err != nil {
			t.Fatal(k, err)
		}
	}
	if k := good[0]; checkKey(&k) != nil || k.Target != "  Dear sir, " || k.Label != "Dear sir," {
		t.Fatalf("%+v", k)
	}
	many := make([]Key, maxSteps+1)
	for i := range many {
		many[i] = Key{"action", "copy", ""}
	}
	for _, k := range []Key{{"text", " \n ", ""}, {"text", strings.Repeat("x", maxText+1), ""}, {"sound", "", ""}, {"steps", "", ""}, {"steps", "[]", ""}, {"steps", steps(many...), ""}, {"steps", steps(Key{"steps", "[]", ""}), ""},
		{"steps", steps(Key{"wait", "0", ""}), ""}, {"steps", steps(Key{"wait", "999999", ""}), ""}, {"steps", steps(Key{"action", "format", ""}), ""}, {"steps", steps(Key{"", "", ""}), ""}, {"wait", "500", ""}} {
		if err := checkKey(&k); err == nil {
			t.Fatalf("accepted %.80v", k)
		}
	}
	if !needsAsking(Key{"steps", steps(Key{"action", "copy", ""}, Key{"action", "shutdown", ""}), ""}) || needsAsking(Key{"steps", steps(Key{"action", "copy", ""}), ""}) {
		t.Fatal("asking before a shutdown")
	}
}

func TestStepsRunInOrderAndStop(t *testing.T) {
	a := newApp(loadConfig(""))
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("DEMO_PEN", log)
	did := func() string {
		b, _ := os.ReadFile(log)
		return strings.Join(strings.Split(strings.TrimSpace(string(b)), "\n"), " | ")
	}
	k := Key{"steps", steps(Key{"hotkey", "Ctrl+N", ""}, Key{"wait", "200", ""}, Key{"text", "Hello", ""}, Key{"action", "output", ""}), "Go"}
	at := time.Now()
	say, sign, err := a.runSteps(k)
	if err != nil || say != "Headphones" || sign != "headphones" || time.Since(at) < 200*time.Millisecond {
		t.Fatal(say, sign, err, time.Since(at))
	}
	if d := did(); d != `keys [17 78] | text "Hello" | output hp` {
		t.Fatal(d)
	}
	_ = useOutput("spk")

	long := Key{"steps", steps(Key{"wait", "20000", ""}, Key{"text", "too late", ""}), "Long"}
	done := make(chan error, 1)
	go func() { _, _, err := a.runSteps(long); done <- err }()
	time.Sleep(100 * time.Millisecond)
	if _, _, err := a.runSteps(k); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatal("two at once", err)
	}
	if say, _, err := a.runSteps(long); say != "Stopped" || err != nil {
		t.Fatal(say, err)
	}
	if err := <-done; err != errStopped {
		t.Fatal(err)
	}
	if strings.Contains(did(), "too late") {
		t.Fatal("it went on")
	}
	if _, _, err := a.runSteps(Key{"steps", steps(Key{"action", "lock", ""}), ""}); err == nil || !strings.Contains(err.Error(), "Step 1") {
		t.Fatal(err)
	}
}

func TestStepsWaitForTheApp(t *testing.T) {
	a := newApp(loadConfig(""))
	front := filepath.Join(t.TempDir(), "front")
	t.Setenv("DEMO_FRONT", front)
	time.AfterFunc(700*time.Millisecond, func() { _ = os.WriteFile(front, []byte("exe:notepad.exe"), 0o600) })
	at := time.Now()
	if _, _, err := a.runSteps(Key{"steps", steps(Key{"open", "notepad.exe", ""}, Key{"text", "Hi", ""}), ""}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(at); d < 1100*time.Millisecond || d > 3*time.Second {
		t.Fatal("typed after", d)
	}
}

func TestPagesFollowApps(t *testing.T) {
	a := pagedApp(t)
	front := filepath.Join(t.TempDir(), "front")
	t.Setenv("DEMO_FRONT", front)
	put := func(what any) (int, string) {
		b, _ := json.Marshal(what)
		return ask(a.settingsHandler(), "PUT", "/keys", "8778", string(b))
	}
	keys := a.cfg.get().Keys
	shop := map[string]any{"page": 1, "match": "exe:Photoshop.exe", "name": "Photoshop", "icon": "x"}
	if c, s := put(map[string]any{"keys": keys, "follow": []any{shop, map[string]any{"page": 0, "match": "exe:photoshop.EXE", "name": "Twice", "icon": ""}, map[string]any{"page": 5, "match": "exe:other.exe", "name": "No such page", "icon": ""}}}); c != 200 {
		t.Fatal(c, s)
	}
	if r := a.cfg.rules(); len(r) != 1 || r[0].Page != 1 || r[0].Name != "Photoshop" {
		t.Fatalf("%+v", r)
	}
	for _, bad := range []string{"", "photoshop.exe", "file:x", "exe:"} {
		if c, _ := put(map[string]any{"keys": keys, "follow": []any{map[string]any{"page": 1, "match": bad, "name": "x"}}}); c != 400 {
			t.Fatal(bad, "accepted")
		}
	}
	if c, _ := put(map[string]any{"keys": keys}); c != 200 || len(a.cfg.rules()) != 1 { // keys alone leave the apps as they are
		t.Fatal(c, a.cfg.rules())
	}

	sub := a.front.subscribe()
	st := a.stats.subscribe()
	defer a.stats.unsubscribe(st)
	go a.followFront()
	next := func(want string) {
		t.Helper()
		select {
		case b := <-sub:
			if string(b) != want {
				t.Fatalf("%s, not %s", b, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("nothing came, but", want)
		}
	}
	next(`{"page":-1}`)
	_ = os.WriteFile(front, []byte("exe:photoshop.exe"), 0o600)
	next(`{"page":1}`)
	_ = os.WriteFile(front, []byte("exe:chrome.exe"), 0o600)
	next(`{"page":-1}`)

	if c, _ := put(map[string]any{"keys": keys[:30]}); c != 200 || len(a.cfg.rules()) != 0 {
		t.Fatal("the page is gone, its app isn't", a.cfg.rules())
	}
}

func TestSoundPanel(t *testing.T) {
	a := newApp(loadConfig(""))
	h := a.deckHandler()
	c, s := ask(h, "GET", "/sound", "8777", "")
	var in struct {
		Outputs []Output
		Apps    []struct {
			Code, Name string
			Level      int
			Muted      bool
		}
	}
	if c != 200 || json.Unmarshal([]byte(s), &in) != nil || len(in.Outputs) != 6 || len(in.Apps) != 5 || in.Outputs[0].ID != onTablet || in.Outputs[1].ID != onBoth || in.Apps[0].Name != "Claude" || strings.Contains(s, "chrome.exe") {
		t.Fatal(c, s)
	}
	code := in.Apps[1].Code
	if c, s := ask(h, "POST", "/sound", "8777", `{"levels":{"`+code+`":130},"muted":{"`+code+`":true}}`); c != 200 {
		t.Fatal(c, s)
	}
	if demoApps[0].Level != 100 || !demoApps[0].Muted || demoApps[1].Muted {
		t.Fatalf("%+v", demoApps)
	}
	if c, _ := ask(h, "POST", "/sound", "8777", `{"output":"nothing"}`); c != 409 {
		t.Fatal(c)
	}
	if c, _ := ask(h, "POST", "/sound", "8777", `{"output":"hp"}`); c != 200 || outputName() != "Headphones" {
		t.Fatal(c, outputName())
	}
	_ = useOutput("spk")
	t.Setenv("DEMO_OUTS", "1")
	if say, _, err := a.nextOutput(); err != nil || say != "Only Speakers is connected" {
		t.Fatal(say, err)
	}
}

func TestCopies(t *testing.T) {
	a := pagedApp(t)
	a.copyDir = t.TempDir()
	h := a.settingsHandler()
	_ = a.cfg.update(func(c *Config) {
		c.Keys[3] = Key{"text", "Hello", "Hello"}
		c.Follow = []Rule{{1, Program{"exe:a.exe", "A", "a"}}}
		c.Mode, c.Tablet, c.Island.NoText = "dark", "HA1", true
	})
	_, file := ask(h, "GET", "/backup", "8778", "")
	if strings.Contains(file, "HA1") {
		t.Fatal("the tablet belongs to this PC alone")
	}
	for _, day := range []string{"2026-12-30", "2026-12-31"} { // nothing changed on the second day
		if err := a.keepCopy(day); err != nil {
			t.Fatal(err)
		}
	}
	if l := a.copies(); len(l) != 1 || l[0] != "2026-12-30" {
		t.Fatal(l)
	}
	_ = a.cfg.update(func(c *Config) { c.Keys = defaultKeys(); c.Follow = nil; c.Mode = ""; c.Island.NoText = false })
	for i := 1; i <= keepCopies+3; i++ {
		_ = a.cfg.update(func(c *Config) { c.Keys[0].Label = strings.Repeat("x", i) })
		_ = a.keepCopy(time.Date(2027, 1, i, 0, 0, 0, 0, time.UTC).Format("2006-01-02"))
	}
	if l := a.copies(); len(l) != keepCopies || l[0] != "2027-01-17" {
		t.Fatal(l)
	}
	if c, s := ask(h, "POST", "/restore", "8778", file); c != 200 {
		t.Fatal(c, s)
	}
	if c := a.cfg.get(); len(c.Keys) != 48 || c.Keys[3].Target != "Hello" || len(c.Follow) != 1 || c.Mode != "dark" || c.Tablet != "HA1" || !c.Island.NoText {
		t.Fatalf("%+v", c)
	}
	if c, s := ask(h, "POST", "/restore/2027-01-17", "8778", ""); c != 200 || len(a.cfg.get().Keys) != 30 {
		t.Fatal(c, s)
	}
	for _, bad := range []string{`{}`, `x`, `{"perch":"1","keys":[]}`} {
		if c, _ := ask(h, "POST", "/restore", "8778", bad); c != 400 {
			t.Fatal(bad, c)
		}
	}
	if c, _ := ask(h, "POST", "/restore/..%5Cconfig", "8778", ""); c != 404 {
		t.Fatal(c)
	}
	// A key that this version doesn't know stays empty, and the rest comes back.
	odd := strings.Replace(file, `"kind": "text"`, `"kind": "hologram"`, 1)
	if c, _ := ask(h, "POST", "/restore", "8778", odd); c != 200 || a.cfg.get().Keys[3].Kind != "" || a.cfg.get().Keys[0].Kind == "" {
		t.Fatal(c)
	}
}

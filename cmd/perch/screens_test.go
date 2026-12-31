package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTwelveKeysBecomeThirty(t *testing.T) {
	old := []Key{{"open", "explorer.exe", "Files"}, {"app", "x!Edge", "My browser"}, {}, {"open", "https://claude.ai", "Claude"}, {}, {}, {}, {"open", "ms-settings:", "Settings"},
		{"action", "sleep", "Nap"}, {"action", "lock", "Lock"}, {}, {"hotkey", "Ctrl+Shift+M", "Meet"}}
	path := filepath.Join(t.TempDir(), "c.json")
	b, _ := json.Marshal(Config{Keys: old, Tablet: "HA1"})
	_ = os.WriteFile(path, b, 0o600)
	a := newApp(loadConfig(path))
	a.apps = []AppEntry{{"Clock", "c"}, {"Microsoft Edge", "x!Edge"}, {"Paint", "p"}, {"Settings", "s"}, {"Terminal", "t"}}
	a.addApps()
	k := a.cfg.get().Keys
	if len(k) != slotCount+appSlots || k[0] != old[0] || k[1] != old[1] || k[3] != old[3] || k[7] != old[7] {
		t.Fatalf("the large keys moved: %+v", k[:8])
	}
	if k[2] != (Key{"app", "t", "Terminal"}) || k[4] != (Key{"app", "p", "Paint"}) || k[5] != (Key{"app", "c", "Clock"}) || k[6].Kind != "" {
		t.Fatalf("suggested apps: %+v", k[:18])
	}
	if k[18] != old[8] || k[19] != old[9] || k[20] != old[11] {
		t.Fatalf("the own small keys: %+v", k[18:21])
	}
	seen := map[string]int{}
	for _, x := range k[18:30] {
		if x.Kind == "action" {
			seen[x.Target]++
		}
	}
	if seen["sleep"] != 1 || seen["lock"] != 1 || seen["desktop"] != 1 || seen["undo"] != 1 {
		t.Fatalf("%v", seen)
	}
	// It happens once: an emptied key stays empty after the next start.
	_ = a.cfg.update(func(c *Config) { c.Keys[2] = Key{} })
	c := loadConfig(path)
	if g := c.get(); g.Suggest || g.Keys[2].Kind != "" || len(g.Keys) != slotCount+appSlots || g.Tablet != "HA1" {
		t.Fatalf("%+v", g)
	}
	// A new user gets apps too.
	d := loadConfig(filepath.Join(t.TempDir(), "none.json")).get()
	if len(d.Keys) != slotCount || !d.Suggest || d.Keys[18].Target != "lock" || d.Keys[29].Target != "shutdown" || d.Keys[8].Kind != "" {
		t.Fatalf("%+v", d.Keys)
	}
}

func TestEveryActionCanRunAndHasAnIcon(t *testing.T) {
	g, _ := os.ReadFile("web/glyphs.js")
	more, _ := os.ReadFile("web/signs.js")
	g = append(g, more...)
	seen := map[string]bool{}
	for _, a := range actionList {
		if seen[a.id] || a.name == "" || len([]rune(a.name)) > 24 {
			t.Errorf("%s twice, or without a good name", a.id)
		}
		seen[a.id] = true
		if !strings.Contains(string(g), "\n  "+a.id+": '") {
			t.Errorf("no icon for %s", a.id)
		}
		if a.keys != "" {
			if _, err := parseHotkey(a.keys); err != nil {
				t.Errorf("%s: %v", a.id, err)
			}
		}
	}
	for _, x := range actionGroups {
		if !strings.Contains(string(g), "\n  "+x.sign+": '") {
			t.Errorf("no picture for %s", x.name)
		}
	}
	for id := range confirmActions {
		if !seen[id] {
			t.Errorf("asks about %s, which is gone", id)
		}
	}
	for _, k := range append(defaultKeys(), defaultActions...) {
		if err := checkKey(&k); err != nil {
			t.Errorf("%+v: %v", k, err)
		}
	}
}

func TestMonitorNames(t *testing.T) {
	s := []Screen{{ID: "a", Name: "Main screen"}, {ID: "b", Name: "Screen 2"}, {ID: "c", Name: "Screen 3"}, {ID: "d", Name: "Screen 4"}}
	tidyNames(s, map[string]string{"a": "LG ULTRAGEAR", "b": " HP 24mh ", "d": "HP 24mh"})
	if got := fmt.Sprint(s[0].Name, "|", s[1].Name, "|", s[2].Name, "|", s[3].Name); got != "LG ULTRAGEAR|HP 24mh (1)|Screen 3|HP 24mh (2)" {
		t.Fatal(got)
	}
}

type fakeLights struct {
	mu    sync.Mutex
	level map[string]int
	sent  []string
	all   []Screen
	pad   bool
}

func (f *fakeLights) note(s string) { f.mu.Lock(); f.sent = append(f.sent, s); f.mu.Unlock() }
func (f *fakeLights) last(p string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- {
		if strings.HasPrefix(f.sent[i], p) {
			return f.sent[i]
		}
	}
	return ""
}

func testLights() (*Lights, *fakeLights) {
	f := &fakeLights{level: map[string]int{"a": 70}, all: []Screen{{ID: "a", Name: "LG"}, {ID: "b", Name: "HP"}}, pad: true}
	return &Lights{screens: func() []Screen { f.mu.Lock(); defer f.mu.Unlock(); return append([]Screen(nil), f.all...) },
		read: func(id string) (int, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if v, ok := f.level[id]; ok {
				return v, nil
			}
			return 0, errors.New("no DDC/CI")
		},
		write: func(id string, p int) error {
			time.Sleep(5 * time.Millisecond)
			f.mu.Lock()
			f.level[id] = p
			f.mu.Unlock()
			f.note(fmt.Sprintf("cable %s %d", id, p))
			return nil
		},
		dim:      func(s Screen, p int) { f.note(fmt.Sprintf("dim %s %d", s.ID, p)) },
		tablet:   func() (int, bool) { f.mu.Lock(); defer f.mu.Unlock(); return 45, f.pad },
		toTablet: func(p int) error { f.note(fmt.Sprintf("tablet %d", p)); return nil },
	}, f
}

func TestBrightness(t *testing.T) {
	l, f := testLights()
	feed := l.feed.subscribe()
	l.look(false)
	n := l.now()
	if len(n) != 3 || n[0] != (Light{"a", "LG", 70, "cable"}) || n[1] != (Light{"b", "HP", 100, "dim"}) || n[2] != (Light{"tablet", "Tablet", 45, "tablet"}) {
		t.Fatalf("%+v", n)
	}
	var sent []Light
	if _ = json.Unmarshal(<-feed, &sent); len(sent) != 3 {
		t.Fatal("the screens weren't told")
	}
	for v := 69; v >= 0; v-- {
		if err := l.set(map[string]int{"a": v, "b": v, "tablet": v}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if f.last("cable") != "cable a 0" || f.last("dim") != "dim b 10" || f.last("tablet") != "tablet 5" {
		t.Fatal("a screen didn't get the last value: ", f.last("cable"), f.last("dim"), f.last("tablet"))
	}
	f.mu.Lock()
	c := 0
	for _, s := range f.sent {
		if strings.HasPrefix(s, "cable") {
			c++
		}
	}
	f.mu.Unlock()
	if c > 25 {
		t.Fatalf("%d orders for one drag; a monitor can't follow that", c)
	}
	if err := l.set(map[string]int{"gone": 5}); err == nil {
		t.Fatal("a screen that isn't there was accepted")
	}
	// Another monitor arrives, and the tablet is unplugged. What was dimmed stays dimmed.
	f.mu.Lock()
	f.all, f.pad = append(f.all, Screen{ID: "c", Name: "Dell"}), false
	f.level["c"] = 33
	f.mu.Unlock()
	l.look(false)
	n = l.now()
	if len(n) != 3 || n[0].Level != 0 || n[1].Level != 10 || n[2] != (Light{"c", "Dell", 33, "cable"}) {
		t.Fatalf("%+v", n)
	}
}

func TestColoursFollowWindowsUnlessChosen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the made-up Windows theme is only for other systems")
	}
	look := filepath.Join(t.TempDir(), "look")
	t.Setenv("DEMO_LOOK", look)
	_ = os.WriteFile(look, []byte("#ca5010 light"), 0o600)
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	if l := a.currentLook(); l != (Look{"#ca5010", true}) {
		t.Fatal(l)
	}
	post := func(body string) int {
		r := httptest.NewRequest("POST", "/look", strings.NewReader(body))
		r.Host = "localhost:8778"
		r.Header.Set("X-PC-Deck", "1")
		w := httptest.NewRecorder()
		a.settingsHandler().ServeHTTP(w, r)
		return w.Code
	}
	if c := post(`{"color":"blue","mode":"dark"}`); c != 200 || a.currentLook() != (Look{lookColors["blue"], false}) {
		t.Fatal(c, a.currentLook())
	}
	if c := post(`{"color":"red; }"}`); c != 400 {
		t.Fatal(c)
	}
	_ = os.WriteFile(look, []byte("rubbish'>"), 0o600)
	_ = post(`{}`)
	if a.currentLook().Accent != defaultLook.Accent {
		t.Fatal(a.currentLook())
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "localhost:8777"
	w := httptest.NewRecorder()
	a.deckHandler().ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `<html data-look="{&#34;accent&#34;:&#34;#0078d4&#34;,&#34;light&#34;:false}" data-memo="null" lang="en">`) {
		t.Fatal("the page doesn't start with the right colours")
	}
}

func TestTheLockScreenKeepsTheColours(t *testing.T) {
	keep := filepath.Join(t.TempDir(), "look.json")
	f := newFront()
	f.keep = keep
	send := func(body string) int {
		r := httptest.NewRequest("POST", "/lock/look", strings.NewReader(body))
		r.Host = "127.0.0.1:8777"
		r.Header.Set("X-PC-Deck", "1")
		w := httptest.NewRecorder()
		f.handler().ServeHTTP(w, r)
		return w.Code
	}
	if send(`{"accent":"#e3008c","light":true}`) != 200 || send(`{"accent":"x"}`) != 400 {
		t.Fatal("wrong answer")
	}
	b, _ := os.ReadFile(keep)
	if string(b) != `{"accent":"#e3008c","light":true}` {
		t.Fatalf("%s", b)
	}
	r := httptest.NewRequest("GET", "/lock/", nil)
	r.Host = "127.0.0.1:8777"
	w := httptest.NewRecorder()
	f.handler().ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `&#34;#e3008c&#34;`) {
		t.Fatal("not on the page")
	}
}

func ask(h http.Handler, method, path, port, body string) (int, string) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "localhost:" + port
	r.Header.Set("X-PC-Deck", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func pagedApp(t *testing.T) *App {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	a.apps = []AppEntry{{"Clock", "c:\\secret\\clock"}, {"Microsoft Edge", "x!Edge"}, {"PowerToys (Preview)", "pt"}, {"Uninteresting", "u"}}
	a.appsAt = time.Now()
	a.addApps()
	return a
}

func TestTheSecondPageComesOnce(t *testing.T) {
	a := pagedApp(t)
	k := a.cfg.get().Keys
	if len(k) != 48 || k[30].Label != "Documents" || k[31].Label != "Pictures" || k[32].Label != "PowerToys" || k[33].Kind != "" || k[9].Label != "Clock" {
		t.Fatalf("%+v", k)
	}
	// Removed on the settings page, it stays away.
	b, _ := json.Marshal(map[string]any{"keys": k[:30]})
	if c, s := ask(a.settingsHandler(), "PUT", "/keys", "8778", string(b)); c != 200 {
		t.Fatal(c, s)
	}
	n := newApp(loadConfig(a.cfg.path))
	n.apps, n.appsAt = a.apps, time.Now()
	n.addApps()
	if len(n.cfg.get().Keys) != 30 {
		t.Fatal("the page came back")
	}
	for _, bad := range []int{0, 12, 18, 29, 31, 47, 49, 30 + 18*9} {
		b, _ := json.Marshal(map[string]any{"keys": make([]Key, bad)})
		if c, _ := ask(a.settingsHandler(), "PUT", "/keys", "8778", string(b)); c != 400 {
			t.Fatal(bad, "keys accepted")
		}
	}
}

func TestTheDrawerKeepsAddressesOnThePC(t *testing.T) {
	a := pagedApp(t)
	h := a.deckHandler()
	c, s := ask(h, "GET", "/apps", "8777", "")
	if c != 200 || strings.Contains(s, "secret") || strings.Contains(s, "x!Edge") {
		t.Fatal(c, s)
	}
	var l []struct{ Name, Label, Code string }
	if json.Unmarshal([]byte(s), &l) != nil || len(l) != 4 || l[1].Label != "Edge" || l[2].Label != "PowerToys" || l[0].Code != appCode("c:\\secret\\clock") {
		t.Fatal(s)
	}
	if c, _ := ask(h, "POST", "/apps/"+l[0].Code, "8777", ""); c != 200 && runtime.GOOS != "windows" { // there is no such app there
		t.Fatal(c)
	}
	if c, _ := ask(h, "POST", "/apps/c:%5Csecret%5Cclock", "8777", ""); c != 404 {
		t.Fatal("an address opened something", c)
	}
}

func TestArranging(t *testing.T) {
	a := pagedApp(t)
	h, old := a.deckHandler(), a.cfg.get().Keys
	top := make([]any, 36)
	for i := range 18 {
		top[i] = map[string]int{"key": i}
	}
	top[0], top[1] = top[1], map[string]int{"key": 31}
	top[35] = map[string]string{"app": appCode("x!Edge")}
	send := func(rev int, top any) (int, string) {
		b, _ := json.Marshal(map[string]any{"rev": rev, "top": top})
		return ask(h, "POST", "/arrange", "8777", string(b))
	}
	if c, _ := send(a.rev()-1, top); c != 409 {
		t.Fatal("an old order was accepted", c)
	}
	for _, bad := range []any{top[:20], []any{}, append([]any{map[string]int{"key": 18}}, top[1:18]...), append([]any{map[string]int{"key": 99}}, top[1:18]...), append([]any{map[string]int{"key": -1}}, top[1:18]...)} {
		if c, _ := send(a.rev(), bad); c != 400 {
			t.Fatal("accepted", bad)
		}
	}
	if c, _ := send(a.rev(), append([]any{map[string]string{"app": "nothing"}}, top[1:18]...)); c != 404 {
		t.Fatal(c)
	}
	c, s := send(a.rev(), top)
	k := a.cfg.get().Keys
	if c != 200 || len(k) != 48 || k[0] != old[1] || k[1] != old[31] || k[2] != old[2] || k[18] != old[18] || k[29] != old[29] || k[30].Kind != "" || k[47] != (Key{"app", "x!Edge", "Edge"}) {
		t.Fatalf("%d %s %+v", c, s, k)
	}
	if !strings.Contains(s, fmt.Sprint(a.rev())) {
		t.Fatal(s)
	}
	if c, _ := send(a.rev(), top[:18]); c != 200 || len(a.cfg.get().Keys) != 30 {
		t.Fatal("back to one page", c)
	}
}

func TestMemo(t *testing.T) {
	a := pagedApp(t)
	h := a.deckHandler()
	if c, _ := ask(h, "POST", "/memo", "8777", `{"name":"tip","value":"{\"k\":0,\"lo\":0.05}'>"}`); c != 200 {
		t.Fatal(c)
	}
	if c, _ := ask(h, "POST", "/memo", "8777", `{"name":"keys","value":"1"}`); c != 400 {
		t.Fatal(c)
	}
	_, s := ask(h, "GET", "/", "8777", "")
	if !strings.Contains(s, `data-memo="{&#34;tip&#34;:&#34;{\&#34;k\&#34;:0,`) || strings.Contains(s, "'>") {
		t.Fatal(s[:400])
	}
}

func TestFingers(t *testing.T) {
	var mu sync.Mutex
	var got []string
	fail := false
	f := &Fingers{out: func(all []finger) error {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			return errors.New("refused")
		}
		s := ""
		for _, x := range all {
			s += fmt.Sprintf("%d%s%v@%d,%d ", x.slot, [...]string{"d", "m", "u"}[x.step], x.main, x.x, x.y)
		}
		got = append(got, strings.TrimSpace(s))
		return nil
	}}
	held := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.on) }
	take := func() []string { mu.Lock(); defer mu.Unlock(); g := got; got = nil; return g }
	_ = f.down(71, 10, 10)
	_ = f.down(72, 50, 50)
	_ = f.move([]spot{{71, 11, 11}, {72, 51, 51}, {99, 0, 0}})
	_ = f.up(71)
	_ = f.down(73, 90, 90) // takes the free number, but the second finger doesn't become the first
	g := take()
	want := []string{"0dtrue@10,10", "0mtrue@10,10 1dfalse@50,50", "0mtrue@11,11 1mfalse@51,51", "0utrue@11,11 1mfalse@51,51", "1mfalse@51,51 0dfalse@90,90"}
	n := 0
	for _, s := range g { // repeats may come between them
		if n < len(want) && s == want[n] {
			n++
		}
	}
	if n != len(want) {
		t.Fatal(strings.Join(g, " | "))
	}
	time.Sleep(quietDown + 200*time.Millisecond) // the tablet is gone
	g = take()
	if held() != 0 || len(g) < 10 || !strings.HasSuffix(g[len(g)-1], "ufalse@51,51") {
		t.Fatal("left pressed: ", g[max(0, len(g)-3):])
	}
	fail = true
	if f.down(1, 0, 0) == nil || held() != 0 {
		t.Fatal("a refused finger was kept")
	}
	fail = false
	for i := range 12 {
		_ = f.down(i, i, i)
	}
	if held() != maxFingers {
		t.Fatal(held())
	}
	f.lift()
	if held() != 0 {
		t.Fatal("not lifted")
	}
	// Without touch in Windows, the first finger is the mouse and the others do nothing.
	var m mouseFinger
	var e []penEvent
	put := func(all ...finger) { _ = m.out(all, func(x penEvent) error { e = append(e, x); return nil }) }
	put(finger{slot: 0, step: fingerDown, x: 5})
	put(finger{slot: 0, step: fingerMove, x: 6}, finger{slot: 1, step: fingerDown, x: 50})
	put(finger{slot: 0, step: fingerUp, x: 6}, finger{slot: 1, step: fingerMove, x: 51})
	put(finger{slot: 1, step: fingerMove, x: 52})
	if len(e) != 3 || e[0].step != penDown || e[1].step != penMove || e[1].x != 6 || e[2].step != penUp || m.on {
		t.Fatalf("%+v", e)
	}
}

func TestChangedBox(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 725))
	last := append([]byte(nil), img.Pix...)
	if !changedBox(img, last).Empty() {
		t.Fatal("something changed?")
	}
	img.Pix[img.PixOffset(40, 100)] = 1
	img.Pix[img.PixOffset(700, 722)+2] = 1
	if b := changedBox(img, last); b != image.Rect(32, 96, 704, 725) {
		t.Fatal(b)
	}
	img.Pix[img.PixOffset(1279, 0)] = 1
	if b := changedBox(img, last); b != image.Rect(32, 0, 1280, 725) {
		t.Fatal(b)
	}
}

func TestNoScreenForAnybodyWhileLocked(t *testing.T) {
	f := newFront()
	f.now = LockState{State: "locked", App: true}
	for _, p := range []string{"/screen", "/draw"} {
		if c, _ := ask(f.handler(), "GET", p, "8777", ""); c != http.StatusLocked {
			t.Fatal(p, c)
		}
	}
	a := pagedApp(t) // and never for another website
	r := httptest.NewRequest("GET", "/screen", nil)
	r.Host = "localhost:8777"
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	a.deckHandler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

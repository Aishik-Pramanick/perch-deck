//go:build !windows

package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type penNotes struct {
	mu  sync.Mutex
	all []string
}

func (n *penNotes) add(e penEvent) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !e.again {
		s := [...]string{"hover", "down", "move", "up", "leave"}[e.step]
		if e.right {
			s += "R"
		}
		n.all = append(n.all, s)
	}
	return nil
}

func (n *penNotes) take() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := strings.Join(n.all, " ")
	n.all = nil
	return s
}

func TestPenAlwaysArrivesAndLeavesProperly(t *testing.T) {
	var n penNotes
	p := Pen{out: n.add}
	want := func(name, s string) {
		t.Helper()
		if got := n.take(); got != s {
			t.Errorf("%s: %q, want %q", name, got, s)
		}
	}
	_ = p.to(stateDown, 1, 1, .5, false)
	_ = p.to(stateDown, 2, 1, .5, false)
	_ = p.to(stateHover, 2, 1, 0, false)
	want("stroke", "hover down move up hover")
	_ = p.to(stateDown, 5, 5, .5, true)
	_ = p.to(stateDown, 6, 5, .5, false) // the side button stays as it was
	_ = p.to(stateHover, 6, 5, 0, false)
	want("right click", "downR moveR upR hover")
	_ = p.away()
	want("away", "leave")
	_ = p.away()
	want("away twice", "")
	_ = p.to(stateDown, 1, 1, .5, false)
	time.Sleep(quietDown + 200*time.Millisecond)
	want("the tablet went quiet", "hover down up leave")
}

func TestPenKeys(t *testing.T) {
	for in, want := range map[string]string{"Ctrl+Z": "[17 90]", "Space": "[32]", "Alt": "[18]", "ctrl + shift": "[17 16]", "": "[]"} {
		if vk, err := parsePenKey(in); err != nil || fmt.Sprint(vk) != want {
			t.Errorf("%q: %v %v", in, vk, err)
		}
	}
	d := defaultDraw()
	if err := d.check(); err != nil {
		t.Fatal(err)
	}
	d.Keys[3] = PenKey{Keys: "right-click"}
	if err := d.check(); err != nil || d.Keys[3].Keys != keyRight || d.Keys[3].Label != keyRight {
		t.Fatal(err, d.Keys[3])
	}
	d.Keys[3].Keys = "Ctrl+Banana"
	if d.check() == nil {
		t.Fatal("nonsense accepted")
	}
}

// The tablet reaches the pen through the lock screen service, and a website can't.
func TestDrawingThroughTheService(t *testing.T) {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	back := httptest.NewServer(a.deckHandler())
	defer back.Close()
	f := newFront()
	f.back = strings.TrimPrefix(back.URL, "http://")
	f.session = func() string { return "open" }
	f.clock = func() (string, string, string) { return "", "", "" }
	go f.watch()
	front := httptest.NewServer(f.handler())
	defer front.Close()
	for i := 0; !f.state().App && i < 50; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	dial := func(origin string) (*websocket.Conn, error) {
		o := &websocket.DialOptions{Host: "localhost:8777", HTTPHeader: map[string][]string{}}
		if origin != "" {
			o.HTTPHeader.Set("Origin", origin)
		}
		c, _, err := websocket.Dial(ctx, strings.Replace(front.URL, "http", "ws", 1)+"/draw", o)
		return c, err
	}
	for _, o := range []string{"", "https://evil.example", "http://localhost:8778"} {
		if _, err := dial(o); err == nil {
			t.Fatalf("origin %q was let in", o)
		}
	}
	c, err := dial("http://localhost:8777")
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(1 << 20)
	if _, b, err := c.Read(ctx); err != nil || !strings.Contains(string(b), `"settings"`) {
		t.Fatal(string(b), err)
	}
	take := func() string {
		penLogMu.Lock()
		defer penLogMu.Unlock()
		s := strings.Join(penLog, "\n")
		penLog = nil
		return s
	}
	take()
	send := func(s string) { _ = c.Write(ctx, websocket.MessageText, []byte(s)) }
	send(`{"key":6,"on":true}`)
	send(`{"s":2,"p":[[0,0,0.5],[1,1,0.75],[5,-3,9]]}`)
	send(`{"set":{"view":true,"ring":"zoom","keys":[]}}`)
	send(`{"view":[64,36]}`)
	pictures := 0
	for pictures == 0 {
		k, b, err := c.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if k == websocket.MessageBinary && len(b) > 100 && b[0] == 0xFF && b[1] == 0xD8 {
			pictures++
		}
	}
	got := take()
	for _, s := range []string{"hold [16] true", "down 0 0 0.50", "move 1919 1079 0.75", "move 1919 0 1.00"} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %q in\n%s", s, got)
		}
	}
	if d := a.cfg.draw(); d.Ring != "zoom" || len(d.Keys) != penKeyCount {
		t.Error("settings", d)
	}
	send(`{"s":2,"p":[[0.5,0.5,0.5]]}`)
	time.Sleep(100 * time.Millisecond)
	take()
	_ = c.CloseNow() // the cable is pulled while drawing
	time.Sleep(300 * time.Millisecond)
	if got := take(); !strings.Contains(got, "up ") || !strings.Contains(got, "hold [16] false") {
		t.Errorf("left pressed: %q", got)
	}
}

// fakeWindows follows the rules that were seen on a real PC: a step in the same tenth of a millisecond as
// the one before is refused, and so is a step that doesn't fit the pen's state.
type fakeWindows struct {
	t                 int64 // microseconds
	window            int64
	near, touching    bool
	strokes, moves    int
	refuseNext        int
	loseContactBefore int
}

func (w *fakeWindows) now() int64 { w.t += 3; return w.t }

func (w *fakeWindows) step(e penEvent) error {
	if w.loseContactBefore > 0 {
		if w.loseContactBefore--; w.loseContactBefore == 0 {
			w.near, w.touching = false, false
		}
	}
	if w.t/100 == w.window {
		return errRefused
	}
	if w.refuseNext > 0 {
		w.refuseNext--
		return errRefused
	}
	bad := false
	switch e.step {
	case penHover:
		bad = w.touching
		w.near = w.near || !bad
	case penDown:
		if bad = w.touching; !bad {
			w.near, w.touching = true, true
			w.strokes++
		}
	case penMove:
		if bad = !w.touching; !bad {
			w.moves++
		}
	case penUp:
		bad = !w.touching
		w.touching = false
	case penLeave:
		bad = w.touching || !w.near
		w.near = false
	}
	if bad {
		return errRefused
	}
	w.window = w.t / 100
	return nil
}

func TestWindowsGetsEveryPenStep(t *testing.T) {
	w := &fakeWindows{window: -1}
	l := &penLine{step: w.step, now: w.now}
	p := Pen{out: l.send, alive: true} // without the repeating goroutine
	stroke := func(n int) {
		t.Helper()
		for i := 0; i < n; i++ {
			if err := p.to(stateDown, i, i, .5, false); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.to(stateHover, n, n, 0, false); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 50; i++ {
		stroke(20)
	}
	if w.strokes != 50 || w.moves != 50*19 || l.lost != 0 || l.retried != 0 {
		t.Fatalf("%+v, %d lost, %d retried", w, l.lost, l.retried)
	}
	w.refuseNext = 3 // a busy moment
	stroke(20)
	if w.strokes != 51 || l.lost != 0 || l.retried != 3 {
		t.Fatalf("%+v, %d lost, %d retried", w, l.lost, l.retried)
	}
	w.loseContactBefore = 8 // Windows drops the pen halfway: the stroke goes on
	stroke(20)
	if w.strokes != 53 || w.touching {
		t.Fatalf("%+v", w)
	}
	if err := p.away(); err != nil || w.near {
		t.Fatal(err, w)
	}
	// The old way, with no gap, is what failed.
	bare := &fakeWindows{window: -1}
	q := Pen{out: bare.step, alive: true}
	missed := 0
	for i := 0; i < 20; i++ {
		bare.t += 3
		if q.to(stateDown, i, i, .5, false) != nil {
			missed++
		}
	}
	if missed == 0 {
		t.Fatal("the test doesn't show the fault")
	}
}

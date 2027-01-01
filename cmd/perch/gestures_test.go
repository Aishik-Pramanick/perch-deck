package main

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

// notes writes down what the touchpad does.
type notes struct {
	did  []string
	x, y float64
	roll [2]float64
}

func (n *notes) flush() {
	if n.x != 0 || n.y != 0 {
		n.did = append(n.did, fmt.Sprintf("move %.0f %.0f", n.x+0, n.y+0))
	}
	if n.roll != [2]float64{} {
		n.did = append(n.did, fmt.Sprintf("roll %.1f %.1f", n.roll[0]+0, n.roll[1]+0))
	}
	n.x, n.y, n.roll = 0, 0, [2]float64{}
}
func (n *notes) slide(dx, dy float64) { n.x += dx; n.y += dy }
func (n *notes) settle()              {}
func (n *notes) leave()               {}
func (n *notes) button(b string, on bool) {
	n.flush()
	n.did = append(n.did, map[bool]string{true: "+", false: "-"}[on]+b)
}
func (n *notes) wheel(x, y float64) { n.roll[0] += x; n.roll[1] += y }
func (n *notes) zoom(s float64)     { n.did = append(n.did, fmt.Sprintf("zoom %.1f", s)) }
func (n *notes) chord(k ...string)  { n.flush(); n.did = append(n.did, strings.Join(k, "+")) }
func (n *notes) buzz(kind int) {
	n.flush()
	n.did = append(n.did, map[int]string{buzzTick: "tick", buzzClick: "CLICK", buzzUp: "up"}[kind])
}

// hand plays fingers on a tablet of 1280 by 800, which reports them every 14 ms.
type hand struct {
	t   *touchpad
	n   *notes
	ms  float64
	on  map[int]*contact
	rnd *rand.Rand
}

const px = 1248 / 211. // in a millimetre

func newHand(f feel) *hand {
	n := &notes{}
	h := &hand{n: n, ms: 1000, on: map[int]*contact{}, rnd: rand.New(rand.NewPCG(1, 2))}
	h.t = &touchpad{out: n, feel: f, shape: padShape{W: 1248, H: 696, MM: 211, Left: [4]float64{0, 592, 624, 104}, Right: [4]float64{624, 592, 624, 104}}}
	return h
}

func (h *hand) tell() {
	var all []contact
	for id := range 5 {
		if c := h.on[id]; c != nil {
			all = append(all, *c)
		}
	}
	h.t.frame(h.ms, all, false)
}

func (h *hand) down(id int, x, y, force float64) {
	h.on[id] = &contact{id: id, x: x * px, y: y * px, force: force}
	h.tell()
}
func (h *hand) up(ids ...int) {
	h.wait(8)
	for _, id := range ids {
		delete(h.on, id)
	}
	h.tell()
}
func (h *hand) wait(ms float64) {
	for ; ms > 0; ms -= 4 {
		h.ms += min(4, ms)
		h.t.tick(h.ms)
	}
}

// pull moves fingers by mm within ms, and brings the first one to that force.
func (h *hand) pull(ids []int, dx, dy, ms, force float64) {
	n := math.Max(1, math.Round(ms/14))
	was := h.on[ids[0]].force
	for i := range int(n) {
		h.wait(14)
		for _, id := range ids {
			h.on[id].x += dx * px / n
			h.on[id].y += dy * px / n
		}
		h.on[ids[0]].force = was + (force-was)*float64(i+1)/n
		h.tell()
	}
}
func (h *hand) did() string {
	h.n.flush()
	s := strings.Join(h.n.did, ", ")
	h.n.did = nil
	return s
}

func TestGestures(t *testing.T) {
	set := feel{speed: 50, tap: true, tapShakes: true}
	one, two := []int{0}, []int{0, 1}
	tap := func(h *hand, ms float64) { h.down(0, 60, 40, .3); h.pull(one, .5, .4, ms, .3); h.up(0) }
	for _, c := range []struct {
		name string
		do   func(*hand)
		want string
	}{
		{"tap", func(h *hand) { tap(h, 80); h.wait(300) }, "+left, tick, -left"},
		{"tap that rolls", func(h *hand) { h.down(0, 60, 40, .3); h.pull(one, 1, .6, 90, .3); h.up(0); h.wait(300) }, "+left, tick, -left"},
		{"slow tap", func(h *hand) { tap(h, 225); h.wait(300) }, "+left, tick, -left"},
		{"too slow", func(h *hand) { h.down(0, 60, 40, .3); h.pull(one, .2, 0, 330, .3); h.up(0); h.wait(300) }, ""},
		{"double tap", func(h *hand) { tap(h, 70); h.wait(80); tap(h, 70); h.wait(300) }, "+left, tick, -left, +left, tick, -left"},
		{"slower double tap", func(h *hand) { tap(h, 70); h.wait(150); tap(h, 70); h.wait(300) }, "+left, tick, -left, +left, tick, -left"},
		{"tap and drag", func(h *hand) {
			tap(h, 70)
			h.wait(70)
			h.down(0, 60, 40, .3)
			h.pull(one, 30, 0, 300, .3)
			h.wait(600)
			h.pull(one, 0, 10, 200, .3)
			h.up(0)
			h.wait(200)
		}, "+left, tick, move 394 90, -left"},
		{"tap and drag, later", func(h *hand) { tap(h, 70); h.wait(150); h.down(0, 60, 40, .3); h.pull(one, 30, 0, 300, .3); h.up(0) }, "+left, tick, -left, move 11 0, tick, +left, move 383 0, -left"},
		{"a move, soon after a tap", func(h *hand) { tap(h, 70); h.wait(260); h.down(0, 60, 40, .3); h.pull(one, 30, 0, 300, .3); h.up(0) }, "+left, tick, -left, move 394 0"},
		{"two-finger tap, one after the other", func(h *hand) {
			h.down(0, 60, 40, .3)
			h.pull(one, .7, .2, 28, .3)
			h.down(1, 75, 38, .3)
			h.pull(two, .2, .2, 60, .3)
			h.up(1)
			h.up(0)
			h.wait(200)
		}, "+right, -right, tick"},
		{"three-finger tap", func(h *hand) {
			h.down(0, 60, 40, .3)
			h.down(1, 75, 38, .3)
			h.down(2, 90, 40, .3)
			h.wait(60)
			h.up(0, 1, 2)
		}, "+middle, -middle, tick"},
		{"left button", func(h *hand) { h.down(0, 50, 110, .3); h.wait(100); h.up(0) }, "+left, CLICK, -left"},
		{"left button, held", func(h *hand) { h.down(0, 50, 110, .3); h.wait(400); h.up(0) }, "+left, CLICK, -left, up"},
		{"left button while another moves", func(h *hand) {
			h.down(0, 50, 110, .3)
			h.down(1, 60, 40, .3)
			h.pull([]int{1}, 20, 0, 280, .3)
			h.up(1)
			h.up(0)
		}, "+left, CLICK, move 210 0, -left, up"},
		{"a heavy finger that moves", func(h *hand) { h.down(0, 60, 40, .3); h.pull(one, 40, 0, 280, .55); h.up(0) }, "move 663 0"},
		{"a thumb rests", func(h *hand) {
			h.down(0, 60, 95, .4)
			h.pull(one, 0, 0, 300, .4)
			h.down(1, 90, 40, .3)
			h.pull([]int{1}, 20, 0, 280, .3)
			h.up(1)
			h.up(0)
		}, "move 178 0"},
		{"three up", func(h *hand) {
			h.down(0, 60, 60, .3)
			h.down(1, 75, 58, .3)
			h.down(2, 90, 60, .3)
			h.pull([]int{0, 1, 2}, 0, -25, 200, .3)
			h.up(0, 1, 2)
			h.wait(300)
		}, "tick, win+Tab"},
	} {
		h := newHand(set)
		c.do(h)
		got := h.did()
		if got != c.want {
			t.Errorf("%s:\n  did    %s\n  wanted %s", c.name, got, c.want)
		}
		if h.t.drags || h.t.letUp > 0 {
			t.Errorf("%s: something is still held", c.name)
		}
	}
}

// Nobody feels a vibration after the finger has left, so a tap is quiet unless someone wants it.
func TestQuietTaps(t *testing.T) {
	h := newHand(feel{speed: 50, tap: true})
	h.down(0, 60, 40, .3)
	h.up(0)
	h.wait(60)
	h.down(0, 60, 40, .3)
	h.pull([]int{0}, 30, 0, 300, .3)
	h.up(0)
	if d := h.did(); d != "+left, tick, move 394 0, -left" {
		t.Error(d)
	}
}

// Without tapping, only the two buttons click.
func TestNoTaps(t *testing.T) {
	h := newHand(feel{speed: 50})
	h.down(0, 60, 40, .3)
	h.up(0)
	h.wait(300)
	h.down(0, 60, 40, .3)
	h.down(1, 75, 40, .3)
	h.up(0, 1)
	h.wait(300)
	h.down(0, 50, 110, .3)
	h.up(0)
	if d := h.did(); d != "+left, CLICK, -left" {
		t.Error(d)
	}
}

func TestScrolling(t *testing.T) {
	h := newHand(feel{speed: 50, tap: true})
	two := []int{0, 1}
	h.down(0, 60, 80, .3)
	h.down(1, 75, 78, .3)
	h.pull(two, 2, -30, 300, .3)
	slow := h.did()
	h.up(1)
	h.up(0)
	h.wait(2500)
	after := h.did()
	var x, y, more float64
	if n, _ := fmt.Sscanf(slow, "roll %f %f", &x, &y); n != 2 || x != 0 || y < 2.5 || y > 6 {
		t.Error("two fingers up:", slow)
	}
	if n, _ := fmt.Sscanf(after, "roll %f %f", &x, &more); n != 2 || more < y/2 || more > y*2 {
		t.Error("and it ran on:", after)
	}
	if h.t.busy() {
		t.Error("it still runs")
	}
	h.down(0, 60, 80, .3)
	h.down(1, 75, 78, .3)
	h.pull(two, 0, -20, 200, .3)
	h.wait(200) // it stood still
	h.up(0, 1)
	h.did()
	h.wait(500)
	if d := h.did(); d != "" {
		t.Error("ran on from a standstill:", d)
	}
	h.down(0, 60, 80, .3)
	h.down(1, 75, 78, .3)
	h.pull(two, 0, -30, 150, .3)
	h.up(0, 1)
	h.wait(100)
	h.did()
	h.down(0, 60, 40, .3) // a finger stops it
	h.wait(60)
	h.up(0)
	if d := h.did(); d != "+left" && d != "" {
		t.Error("after the stop:", d)
	}
	h.wait(200)

	h = newHand(feel{speed: 50, tap: true})
	h.down(0, 60, 40, .3)
	h.down(1, 75, 40, .3)
	for range 20 {
		h.wait(14)
		h.on[0].x -= px
		h.on[1].x += px
		h.tell()
	}
	h.up(0, 1)
	var sum float64
	for _, d := range strings.Split(h.did(), ", ") {
		var v float64
		_, _ = fmt.Sscanf(d, "zoom %f", &v)
		sum += v
	}
	if sum < 3 || sum > 5.5 {
		t.Error("spread by 40 mm:", sum)
	}
}

// A resting finger trembles, and lifts in its own way. The pointer has to stay where it was.
func TestStillness(t *testing.T) {
	h := newHand(feel{speed: 50, tap: true})
	h.down(0, 60, 40, .2)
	for i := range 200 {
		h.wait(14)
		c := h.on[0]
		c.x, c.y = 60*px+h.rnd.Float64()*1.6-.8, 40*px+h.rnd.Float64()*1.6-.8
		c.force = .3 + h.rnd.Float64()*.05 - .025
		if i < 4 {
			c.force = .22 + float64(i)*.02
		}
		h.tell()
	}
	if d := h.did(); d != "" {
		t.Error("a resting finger did", d)
	}
	h.pull([]int{0}, 20, 0, 300, .3)
	h.did()
	for i := range 3 { // it rolls off the glass
		h.wait(14)
		h.on[0].force = .16 - float64(i)*.05
		h.on[0].y += .6 * px
		h.tell()
	}
	h.up(0)
	if d := h.did(); d != "" {
		t.Error("lifting did", d)
	}
}

func TestGain(t *testing.T) {
	h := newHand(feel{speed: 50, tap: true})
	was := 0.
	for _, v := range []float64{5, 20, 50, 100, 200, 400} {
		far := 60.
		h.down(0, 20, 40, .3)
		h.pull([]int{0}, far, 0, far/v*1000, .3)
		h.up(0)
		g := (h.n.x) / far
		t.Logf("%3.0f mm/s: %.1f px for a millimetre", v, g)
		if g < was {
			t.Error("slower than before")
		}
		was = g
		h.did()
		h.wait(500)
		h.did()
	}
	if s := (padShape{W: 1248, MM: 9000}).scale(); math.Abs(s-211./1248) > 1e-9 {
		t.Error(s)
	}
}

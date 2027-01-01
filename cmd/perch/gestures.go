package main

import (
	"math"
	"slices"
)

// What the fingers on the touchpad mean. The tablet only tells where they are and how wide; all of this is
// worked out here, in millimetres and milliseconds, so it is the same on every tablet.

// hands is what the touchpad can do on the PC.
type hands interface {
	slide(dx, dy float64) // pixels
	settle()              // a click comes, so the pointer has to be under the finger
	leave()               // the finger left
	button(name string, on bool)
	wheel(x, y float64) // in steps of a wheel
	zoom(steps float64)
	chord(names ...string)
	buzz(kind int)
}

const (
	buzzTick  = iota + 1 // a tap, a finger that begins to drag, or a swipe with three
	buzzClick            // a button
	buzzUp               // a button that was held for a while and comes up
)

// feel is what people choose.
type feel struct {
	speed float64 // 0 to 100
	tap   bool    // a tap clicks

	tapShakes bool // and vibrates, although the finger has left by then
}

// padShape is the touchpad on the tablet's screen. Everything is in the pixels of the page.
type padShape struct {
	W, H        float64
	MM          float64 `json:"mm"` // how wide it is
	Left, Right [4]float64
}

// scale is how many millimetres a pixel has. Some tablets don't know their own size.
func (p padShape) scale() float64 {
	if p.W <= 0 {
		return .17
	}
	if p.MM < 90 || p.MM > 420 {
		return 211 / p.W
	}
	return p.MM / p.W
}

func (p padShape) zone(x, y float64) string {
	in := func(r [4]float64) bool { return x >= r[0] && y >= r[1] && x < r[0]+r[2] && y < r[1]+r[3] }
	switch {
	case in(p.Left):
		return "left"
	case in(p.Right):
		return "right"
	}
	return ""
}

type contact struct {
	id          int
	x, y        float64 // in the pixels of the page
	force, size float64
}

type padFinger struct {
	id     int
	zone   string  // left or right when it is on one of the buttons
	x, y   float64 // mm
	x0, y0 float64 // since the last change of the hand
	from   float64 // when it landed
	force  float64
	base   float64 // the same while it rests
	rests  bool    // a thumb that only lies there
	fresh  bool
	dx, dy float64 // since the last report
}

type mode int

const (
	undecided mode = iota
	moving
	scrolling
	zooming
	spent // nothing more until the hand is gone
)

const (
	nearMM   = .25 // the first bit of a movement, which may be none
	tapMM    = 1.6
	tapMS    = 260
	holdMS   = 85 // a tap holds the button, so that a finger that comes right back can drag. Links wait for its end.
	againMS  = 190
	thumbMM  = .6
	scrollMM = 1.2
	zoomMM   = 5
	swipeMM  = 9
	flickMM  = 80 // mm a second: a quick finger may lift as it likes
)

type touchpad struct {
	out   hands
	feel  feel
	shape padShape

	now     float64 // the time of this report
	prev    float64 // and of the one before
	ticked  float64
	list    []*padFinger
	mode    mode
	most    int
	began   float64
	changed float64 // when a finger came or went
	far     float64
	pace    float64
	gone    [2]float64 // pixels since the finger landed
	lifted  float64    // the last tap
	letUp   float64    // when the button of a tap goes up, or 0
	late    bool
	drags   bool // the button is held by a tap
	axis    byte
	rolled  [][3]float64 // when, x, y
	coast   [2]float64   // mm in a second
	apart   float64
}

func (t *touchpad) pad() (l []*padFinger) {
	for _, f := range t.list {
		if f.zone == "" {
			l = append(l, f)
		}
	}
	return l
}

func active(l []*padFinger) (a []*padFinger) {
	for _, f := range l {
		if !f.rests {
			a = append(a, f)
		}
	}
	return a
}

// frame takes the whole hand as it is now. gone means that Android took the touch away.
func (t *touchpad) frame(ms float64, all []contact, gone bool) {
	t.tick(ms)
	t.prev, t.now = t.now, ms
	scale := t.shape.scale()
	for _, f := range slices.Clone(t.list) {
		if !slices.ContainsFunc(all, func(c contact) bool { return c.id == f.id }) {
			t.up(f, gone)
		}
	}
	for _, c := range all {
		force := c.force
		i := slices.IndexFunc(t.list, func(f *padFinger) bool { return f.id == c.id })
		if i < 0 {
			f := &padFinger{id: c.id, zone: t.shape.zone(c.x, c.y), x: c.x * scale, y: c.y * scale, from: ms, force: force, base: force, fresh: true}
			f.x0, f.y0 = f.x, f.y
			t.list = append(t.list, f)
			t.down(f)
			continue
		}
		f := t.list[i]
		f.dx, f.dy = c.x*scale-f.x, c.y*scale-f.y
		f.x, f.y, f.force = c.x*scale, c.y*scale, force
	}
	if len(all) > 0 && !gone {
		t.move()
	}
	for _, f := range t.list {
		f.fresh, f.dx, f.dy = false, 0, 0
	}
}

// anchor starts measuring afresh, because the hand has changed.
func (t *touchpad) anchor() {
	t.changed = t.now
	for _, f := range t.list {
		f.x0, f.y0 = f.x, f.y
	}
	if l := t.pad(); len(l) > 1 {
		t.apart = math.Hypot(l[0].x-l[1].x, l[0].y-l[1].y)
	}
}

func (t *touchpad) down(f *padFinger) {
	t.coast = [2]float64{}
	if f.zone != "" {
		for _, o := range t.list {
			if o != f && o.zone == f.zone {
				return
			}
		}
		t.unTap()
		t.out.settle()
		t.out.button(f.zone, true)
		t.out.buzz(buzzClick)
		return
	}
	l := t.pad()
	if len(l) == 1 {
		t.mode, t.most, t.began, t.far, t.pace, t.gone, t.axis = undecided, 1, t.now, 0, 0, [2]float64{}, 0
		t.late = false
		if t.letUp > 0 { // right after a tap: this one drags
			t.letUp, t.drags = 0, true
			if !t.feel.tapShakes { // otherwise the tap has just done it
				t.out.buzz(buzzTick)
			}
		} else if t.now-t.lifted < againMS {
			t.late = true
		}
	} else {
		t.most, t.late = max(t.most, len(l)), false
		if !t.drags {
			if t.mode == moving && len(l) == 2 {
				if t.far < tapMM && t.now-t.began < 160 {
					t.takeBack()
				} else {
					t.began = math.Inf(-1) // the hand came down late, so it is no tap
				}
			}
			if t.mode != spent || t.most < 3 {
				t.mode = undecided
			}
		}
	}
	t.anchor()
}

// takeBack brings the pointer back to where the finger landed: it was a tap after all.
func (t *touchpad) takeBack() {
	if t.gone != [2]float64{} {
		t.out.slide(-t.gone[0], -t.gone[1])
		t.gone = [2]float64{}
	}
}

func (t *touchpad) unTap() {
	if t.letUp > 0 {
		t.letUp = 0
		t.out.button("left", false)
	}
}

func (t *touchpad) up(f *padFinger, gone bool) {
	t.list = slices.DeleteFunc(t.list, func(o *padFinger) bool { return o == f })
	if f.zone != "" {
		if !slices.ContainsFunc(t.list, func(o *padFinger) bool { return o.zone == f.zone }) {
			t.out.settle()
			t.out.button(f.zone, false)
			if !gone && t.now-f.from > 150 { // as Android's own keys do
				t.out.buzz(buzzUp)
			}
		}
		return
	}
	left := t.pad()
	if len(left) > 0 {
		switch t.mode {
		case scrolling: // the first finger that leaves ends it
			t.roll()
			t.mode = spent
		case moving:
			if !f.rests {
				t.mode = undecided
			}
		}
		for _, o := range left {
			o.rests = false
		}
		t.anchor()
		return
	}
	limit := float64(tapMS)
	if t.most > 1 {
		limit += 40
	}
	short := !gone && t.now-t.began < limit && (t.mode == undecided || t.mode == moving && t.most == 1 && t.far < tapMM)
	switch {
	case t.drags:
		if short && t.most == 1 {
			t.takeBack()
		}
		t.out.settle()
		t.out.button("left", false)
		t.drags = false
		if short && t.most == 1 {
			t.tap() // two taps are a double click
		}
	case short && t.most == 1 && t.feel.tap:
		t.takeBack()
		t.tap()
	case short && t.most == 2 && t.feel.tap:
		t.click("right")
	case short && t.most == 3 && t.feel.tap:
		t.click("middle")
	case t.mode == scrolling && !gone:
		t.roll()
	}
	t.out.leave()
	t.mode, t.late = undecided, false
}

func (t *touchpad) tap() {
	t.out.settle()
	t.out.button("left", true)
	t.felt()
	t.lifted, t.letUp = t.now, t.now+holdMS
}

func (t *touchpad) click(b string) {
	t.out.settle()
	t.out.button(b, true)
	t.out.button(b, false)
	t.felt()
}

func (t *touchpad) felt() {
	if t.feel.tapShakes {
		t.out.buzz(buzzTick)
	}
}

// lifts says that a finger is about to leave. It gets narrower then, and its place on the glass shifts, but
// the pointer should stay.
func (t *touchpad) lifts(f *padFinger) bool {
	age := t.now - f.from
	switch {
	case f.fresh:
		return false
	case age < 70: // it is still landing
		f.base = max(f.base, f.force)
	case f.force < f.base:
		f.base += (f.force - f.base) * .12
	default:
		f.base += (f.force - f.base) * .05
	}
	return age > 60 && f.force < f.base*.68
}

// ---- moving ----

// gain is how many pixels the pointer goes for a millimetre: exact when the finger is slow, across the
// screens when it is quick.
func (t *touchpad) gain(speed float64) float64 {
	return min(44, 4.6+.088*speed) * math.Pow(5, (t.feel.speed-50)/100)
}

func (t *touchpad) move() {
	l := t.pad()
	if len(l) == 0 {
		return
	}
	hold := false
	for _, f := range l {
		hold = t.lifts(f) || hold
	}
	a := active(l)
	if len(a) == 0 {
		return
	}
	var gx, gy, dx, dy float64
	for _, f := range a {
		gx += (f.x - f.x0) / float64(len(a))
		gy += (f.y - f.y0) / float64(len(a))
		dx += f.dx / float64(len(a))
		dy += f.dy / float64(len(a))
	}
	d := math.Hypot(gx, gy)

	if t.drags || len(a) == 1 && (t.mode == undecided || t.mode == moving) {
		if len(a) > 1 { // one rests and the other pulls
			for _, f := range a {
				if math.Hypot(f.dx, f.dy) > math.Hypot(dx, dy) {
					dx, dy = f.dx, f.dy
				}
			}
		}
		t.point(dx, dy, gx, gy, d, hold)
		return
	}
	switch t.mode {
	case undecided:
		switch len(a) {
		case 2:
			p, q := a[0], a[1]
			mp, mq := math.Hypot(p.x-p.x0, p.y-p.y0), math.Hypot(q.x-q.x0, q.y-q.y0)
			apart := math.Hypot(p.x-q.x, p.y-q.y) - t.apart
			alone := t.now-t.changed > 120 || math.Abs(p.from-q.from) > 150
			if alone && min(mp, mq) < thumbMM && max(mp, mq) > 1.8*scrollMM { // a thumb that rests while a finger moves
				if mp < mq {
					p.rests = true
				} else {
					q.rests = true
				}
				t.began = math.Inf(-1)
				t.anchor()
				return
			}
			if math.Abs(apart) > zoomMM && math.Abs(apart) > d*1.4 {
				t.mode = zooming
				t.apart += apart
				return
			}
			if d < scrollMM || math.Abs(apart) > d*2 {
				return
			}
			t.mode = scrolling
			t.rolled = t.rolled[:0]
			switch {
			case math.Abs(gx) < math.Abs(gy)/2:
				t.axis = 'y'
			case math.Abs(gy) < math.Abs(gx)/2:
				t.axis = 'x'
			}
			part := 1 - scrollMM/d
			t.scroll(gx*part, gy*part)
		case 3:
			if d < swipeMM {
				return
			}
			t.mode = spent
			t.out.buzz(buzzTick)
			switch {
			case math.Abs(gx) > math.Abs(gy):
				t.out.chord("alt", "Tab")
			case gy < 0:
				t.out.chord("win", "Tab")
			default:
				t.out.chord("win", "d")
			}
		}
	case scrolling:
		t.scroll(dx, dy)
	case zooming:
		if len(a) < 2 {
			return
		}
		now := math.Hypot(a[0].x-a[1].x, a[0].y-a[1].y)
		if by := now - t.apart; math.Abs(by) > .6 {
			t.out.zoom(by / 7.6)
			t.apart = now
		}
	case spent: // a finger that stays after the others may point again
		if len(a) == 1 && t.most == 2 && t.now-t.changed > 150 && d > 1 {
			t.mode = undecided
			t.coast = [2]float64{}
			t.began = math.Inf(-1)
			t.anchor()
		}
	}
}

// point moves the pointer.
func (t *touchpad) point(dx, dy, gx, gy, d float64, hold bool) {
	speed := t.speed(dx, dy)
	if t.mode == undecided {
		if t.most == 1 {
			t.far = max(t.far, d)
		}
		if d < nearMM {
			return
		}
		if hold {
			t.anchor()
			return
		}
		t.mode = moving
		dx, dy = gx*(1-nearMM/d), gy*(1-nearMM/d)
	} else if t.most == 1 {
		t.far = max(t.far, d)
	}
	if hold && speed < flickMM {
		return
	}
	slow := 35. // ms. Uneven acceleration would be felt as much as uneven steps.
	if speed > t.pace {
		slow = 18
	}
	t.pace += (speed - t.pace) * (1 - math.Exp(-t.step()/slow))
	k := t.gain(t.pace)
	x, y := dx*k, dy*k
	t.gone[0] += x
	t.gone[1] += y
	t.out.slide(x, y)
	if t.late && math.Hypot(t.gone[0], t.gone[1]) > 5 { // it came back a little late to drag
		t.late, t.drags = false, true
		t.out.buzz(buzzTick)
		t.out.settle()
		t.out.button("left", true)
	}
}

// ---- scrolling ----

func (t *touchpad) scroll(x, y float64) {
	switch t.axis {
	case 'y':
		x = 0
	case 'x':
		y = 0
	}
	t.rolled = append(t.rolled, [3]float64{t.now, x, y})
	if len(t.rolled) > 40 {
		t.rolled = t.rolled[20:]
	}
	t.wheel(x, y, t.speed(x, y))
}

// wheel turns millimetres into steps of a wheel. The page follows the fingers, a little quicker than they are.
func (t *touchpad) wheel(x, y, speed float64) {
	k := min(30, 11+.055*speed) / 120
	if x != 0 || y != 0 {
		t.out.wheel(-x*k, -y*k)
	}
}

// roll lets the page run on after a flick.
func (t *touchpad) roll() {
	n := len(t.rolled)
	if n < 2 || t.now-t.rolled[n-1][0] > 45 {
		return // it stood still before it left
	}
	var x, y float64
	first := t.now
	for _, r := range t.rolled[1:] {
		if t.now-r[0] < 90 {
			first = min(first, r[0])
			x += r[1]
			y += r[2]
		}
	}
	ms := t.rolled[n-1][0] - first + t.gap()
	x, y = x/ms*1000, y/ms*1000
	if math.Hypot(x, y) > 35 {
		t.coast = [2]float64{x, y}
	}
}

// gap is the time between two reports while the fingers rolled.
func (t *touchpad) gap() float64 {
	n := len(t.rolled)
	return max(4, min(34, (t.rolled[n-1][0]-t.rolled[0][0])/float64(n-1)))
}

func (t *touchpad) step() float64                { return max(4, min(40, t.now-t.prev)) }
func (t *touchpad) speed(dx, dy float64) float64 { return math.Hypot(dx, dy) / t.step() * 1000 }

const coastMS = 325 // as long as on a phone

// tick does what has to happen without a finger.
func (t *touchpad) tick(ms float64) {
	by := ms - t.ticked
	t.ticked = max(t.ticked, ms)
	if by <= 0 || by > 500 {
		by = 0
	}
	if t.letUp > 0 && ms >= t.letUp {
		t.unTap()
	}
	if t.coast != [2]float64{} && by > 0 {
		x, y := t.coast[0], t.coast[1]
		keep := math.Exp(-by / coastMS)
		way := (1 - keep) * coastMS / 1000
		t.wheel(x*way, y*way, math.Hypot(x, y))
		t.coast = [2]float64{x * keep, y * keep}
		if math.Hypot(x, y)*keep < 6 {
			t.coast = [2]float64{}
		}
	}
}

func (t *touchpad) busy() bool { return t.letUp > 0 || t.coast != [2]float64{} }

// end lets go of everything.
func (t *touchpad) end() {
	t.unTap()
	if t.drags {
		t.out.button("left", false)
	}
	for _, f := range t.list {
		if f.zone != "" {
			t.out.button(f.zone, false)
		}
	}
	t.list, t.drags, t.coast, t.mode = nil, false, [2]float64{}, undecided
}

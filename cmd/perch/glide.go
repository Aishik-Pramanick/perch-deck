package main

import "math"

// glider turns the reports about a finger into an even movement. The tablet tells where the finger is some
// seventy to a hundred and twenty times a second, and every report takes a little shorter or longer to get here.
// So the pointer doesn't follow the reports as they arrive. It follows the path of the finger by the tablet's own
// clock, a few milliseconds later, and runs a little ahead of it to make up for that. All times are in ms.
type glider struct {
	path  []knot  // where the finger sent the pointer, by the tablet's clock
	base  float64 // from the tablet's clock to ours, for the quickest report
	late  float64 // how much longer the others take
	every float64 // between two reports
	delay float64 // how far behind the finger the path is walked
	known bool

	pull, turn [2]float64 // the finger's speed in pixels per ms: an even one, and the newest
	mid, out   [2]float64 // two steps of smoothing; out is where the pointer is
	seen       float64    // the last report
	clock      float64    // the last step
	ahead      [2]float64
	still      bool // the finger doesn't move any more
	left       bool // it was lifted
	on         bool // there is some way to go
}

type knot struct{ t, x, y float64 }

const (
	glideEvery = 1   // ms between two steps. With fewer, some pictures of a quick screen would get a step more than others.
	glideAhead = 10  // ms
	glideMost  = 26  // pixels ahead
	glideSpan  = 45  // ms, for the even speed
	glideNear  = 18  // ms, for the newest speed
	glideWait  = 45  // ms without a report: the finger lies still
	glideOn    = 12  // ms to go on when a report is late
	glideFast  = 3.  // ms of smoothing for a quick finger,
	glideSlow  = 14. // and for a slow one, where the grid of the touchscreen would show
)

// report takes how far the pointer has to go, when the finger was there, and when the PC heard of it.
func (g *glider) report(t, now, dx, dy float64) {
	o := now - t
	if !g.known || math.Abs(o-g.base) > 500 {
		g.base, g.late, g.known = o, 2, true
		if g.every == 0 {
			g.every = 12
		}
	}
	if !g.on {
		g.clock = now
	}
	if g.left { // what came before is done; go on from where it ends
		n := len(g.path) - 1
		g.path = []knot{{g.path[n].t, g.path[n].x + g.ahead[0], g.path[n].y + g.ahead[1]}}
		g.left, g.ahead = false, [2]float64{}
	}
	n := len(g.path)
	if n > 0 {
		if gap := t - g.path[n-1].t; gap > 1 && gap < 40 {
			g.every += (gap - g.every) * .08
		}
	}
	if o < g.base {
		g.base = o
	} else {
		g.base += (o - g.base) * .004 // the clocks run apart
	}
	if l := min(20, o-g.base); l > g.late {
		g.late += (l - g.late) * .15
	} else {
		g.late += (l - g.late) * .03
	}
	want := min(30, g.every*.6+g.late)
	last := knot{t, g.out[0], g.out[1]}
	if n > 0 {
		last = g.path[n-1]
	}
	if n == 0 || t-last.t > 2.5*g.every+4 { // it lay still until now
		g.path = append(g.path[:0], knot{t - g.every, last.x, last.y})
		if g.delay == 0 || now-g.seen > 120 {
			g.delay = want
		}
		g.pull = [2]float64{}
	}
	g.delay += max(-.3, min(.3, want-g.delay)) // too little to be seen
	if k := &g.path[len(g.path)-1]; t < k.t+.5 {
		k.x, k.y = k.x+dx, k.y+dy
	} else {
		g.path = append(g.path, knot{t, last.x + dx, last.y + dy})
	}
	if len(g.path) > 32 {
		g.path = append(g.path[:0], g.path[len(g.path)-24:]...)
	}
	g.seen, g.still, g.on = now, false, true
	g.pull, g.turn = g.speed(glideSpan), g.speed(glideNear)
	if a, b := math.Hypot(g.turn[0], g.turn[1]), math.Hypot(g.pull[0], g.pull[1]); a < b { // it brakes
		g.pull[0] *= a / b
		g.pull[1] *= a / b
	}
}

// speed is the slope of the line that fits the newest part of the path best.
func (g *glider) speed(span float64) (v [2]float64) {
	end := g.path[len(g.path)-1].t
	var n, t, x, y, a float64
	for _, k := range g.path {
		if end-k.t <= span {
			n, t, x, y = n+1, t+k.t, x+k.x, y+k.y
		}
	}
	t, x, y = t/n, x/n, y/n
	for _, k := range g.path {
		if end-k.t <= span {
			a += (k.t - t) * (k.t - t)
			v[0] += (k.t - t) * (k.x - x)
			v[1] += (k.t - t) * (k.y - y)
		}
	}
	if a == 0 {
		return [2]float64{}
	}
	return [2]float64{v[0] / a, v[1] / a}
}

// at is the place on the path at a moment of the tablet's clock.
func (g *glider) at(t float64) (x, y float64) {
	for i := len(g.path) - 1; i >= 0; i-- {
		a := g.path[i]
		if t < a.t && i > 0 {
			continue
		}
		if i == len(g.path)-1 || t <= a.t {
			return a.x, a.y
		}
		b := g.path[i+1]
		f := (t - a.t) / (b.t - a.t)
		return a.x + (b.x-a.x)*f, a.y + (b.y-a.y)*f
	}
	return g.out[0], g.out[1]
}

// step says how far to move the pointer now.
func (g *glider) step(now float64) (dx, dy float64) {
	if !g.on {
		return 0, 0
	}
	dt := max(.1, min(20, now-g.clock))
	g.clock = now
	end := g.path[len(g.path)-1]
	when := now - g.base - g.delay
	x, y := g.at(when)
	done := when >= end.t
	if !g.left {
		if !g.still && now-g.seen > glideWait {
			g.still, g.pull, g.ahead = true, [2]float64{}, [2]float64{}
			// People stop where they see the pointer, so it doesn't go back to where the finger would have it.
			if g.turn[0]*(end.x-g.out[0])+g.turn[1]*(end.y-g.out[1]) < 0 {
				end = knot{end.t, g.out[0], g.out[1]}
				g.path, g.mid = append(g.path[:0], end), g.out
				x, y = end.x, end.y
			}
		}
		if !g.still {
			g.ahead = [2]float64{g.pull[0] * glideAhead, g.pull[1] * glideAhead}
			if far := math.Hypot(g.ahead[0], g.ahead[1]); far > glideMost {
				g.ahead[0] *= glideMost / far
				g.ahead[1] *= glideMost / far
			}
			if over := min(glideOn, when-end.t); over > 0 {
				x += g.pull[0] * over
				y += g.pull[1] * over
			}
		}
	}
	x += g.ahead[0]
	y += g.ahead[1]
	if done && (g.still || g.left) && math.Hypot(x-g.out[0], y-g.out[1]) < .1 {
		return g.to(x, y)
	}
	smooth := glideFast + (glideSlow-glideFast)*math.Exp(-math.Hypot(g.pull[0], g.pull[1])/.4)
	if g.still || g.left {
		smooth = 5
	}
	part := 1 - math.Exp(-dt/smooth)
	g.mid[0] += (x - g.mid[0]) * part
	g.mid[1] += (y - g.mid[1]) * part
	dx, dy = (g.mid[0]-g.out[0])*part, (g.mid[1]-g.out[1])*part
	if w := g.turn[0]*g.turn[0] + g.turn[1]*g.turn[1]; w > 0 && !g.still { // it may wait for the finger, but never runs towards it
		if f := (dx*g.turn[0] + dy*g.turn[1]) / w; f < 0 {
			if g.left && done { // nobody will catch up with it
				return g.to(g.out[0], g.out[1])
			}
			dx -= f * g.turn[0]
			dy -= f * g.turn[1]
		}
	}
	g.out[0] += dx
	g.out[1] += dy
	return dx, dy
}

// to ends the movement at this place.
func (g *glider) to(x, y float64) (dx, dy float64) {
	dx, dy = x-g.out[0], y-g.out[1]
	// Small numbers stay exact, and the next movement begins at zero.
	*g = glider{base: g.base, late: g.late, every: g.every, delay: g.delay, known: g.known, seen: g.seen, clock: g.clock}
	return dx, dy
}

// settle goes to the finger at once.
func (g *glider) settle() (dx, dy float64) {
	if !g.on {
		return 0, 0
	}
	end := g.path[len(g.path)-1]
	if g.left {
		end.x, end.y = end.x+g.ahead[0], end.y+g.ahead[1]
	}
	return g.to(end.x, end.y)
}

// leave lets the pointer arrive where it is going. The finger is gone.
func (g *glider) leave() {
	if g.on {
		g.left = true
	}
}

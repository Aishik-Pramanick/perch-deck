package main

import (
	"math"
	"math/rand"
	"testing"
)

// A finger on a real touchscreen: a little noise, whole pixels, and reports that are late now and then. What counts
// is what a screen with 144 pictures a second shows of it.
func TestThePointerMovesEvenly(t *testing.T) {
	jerk := func(s float64) float64 { s = max(0, min(1, s)); return s * s * s * (10 + s*(-15+6*s)) }
	circle := func(r, ms float64) func(float64) (float64, float64) {
		return func(t float64) (float64, float64) {
			a := t / ms * 2 * math.Pi
			return 80 + r*math.Cos(a), 50 + r*math.Sin(a)
		}
	}
	for name, at := range map[string]func(ms float64) (x, y float64){
		"slow circle":  circle(8, 1200),
		"quick circle": circle(20, 600),
		"line":         func(t float64) (float64, float64) { return 20 + .09*t, 30 + .02*t },
		"aim":          func(t float64) (float64, float64) { s := jerk((t - 60) / 350); return 40 + 30*s, 30 + 12*s },
		"fling":        func(t float64) (float64, float64) { s := jerk((t - 60) / 260); return 30 + 70*s, 40 + 10*s },
	} {
		var wrong, pictures, back float64
		for seed := range int64(16) {
			r := rand.New(rand.NewSource(seed))
			var g glider
			out := &onlyMoves{}
			pad := &touchpad{out: out, feel: feel{speed: 85, tap: true}, shape: padShape{W: 1248, H: 696, MM: 211}}
			scale := pad.shape.scale()
			every := []float64{8.6, 14.5}[seed%2]
			type report struct{ t, here, x, y float64 }
			var all []report
			for ms, last := 0., 0.; ms < 1100; ms += every {
				x, y := at(min(ms, 900))
				late := 3 + 2*r.ExpFloat64()
				if r.Float64() < .04 {
					late += 10 + 15*r.Float64()
				}
				last = max(last, ms+late)
				all = append(all, report{math.Round(ms) + 5e6, last, math.Round((x + r.NormFloat64()*.02) / scale), math.Round((y + r.NormFloat64()*.02) / scale)})
			}
			var way [][2]float64
			var p [2]float64
			for now, next := 0., 0.; now < 1300; now += .5 {
				for len(all) > 0 && all[0].here <= now {
					*out = onlyMoves{}
					pad.frame(all[0].t, []contact{{1, all[0].x, all[0].y, .3, 50}}, false)
					if out.x != 0 || out.y != 0 {
						g.report(all[0].t, now, out.x, out.y)
					}
					all = all[1:]
				}
				if now >= next {
					dx, dy := g.step(now)
					p[0], p[1], next = p[0]+dx, p[1]+dy, now+glideEvery+.5*math.Round(r.Float64()*.7)
				}
				way = append(way, p)
			}
			if g.on {
				t.Errorf("%s: it never comes to rest", name)
			}
			const picture = 14 // 7 ms
			step := func(i int) (x, y float64) { return way[i+picture][0] - way[i][0], way[i+picture][1] - way[i][1] }
			for i := 280; i+2*picture < 1800; i += picture { // until the finger stops
				ax, ay := step(i - picture)
				bx, by := step(i)
				cx, cy := step(i + picture)
				a, b, c := math.Hypot(ax, ay), math.Hypot(bx, by), math.Hypot(cx, cy)
				if want := (a + c) / 2; want > 4 { // between its neighbours, or it is a hitch
					if pictures++; b < want*.6 || b > want*1.5 {
						wrong++
					}
				}
				if a > 4 && name != "slow circle" && name != "quick circle" {
					back = max(back, -(ax*bx+ay*by)/a)
				}
			}
		}
		if most := map[string]float64{"aim": .08, "fling": .12}[name]; wrong/pictures > max(.04, most) { // quick changes of speed look like some
			t.Errorf("%s: %.1f %% of the pictures show a hitch", name, wrong/pictures*100)
		}
		if back > 1.5 {
			t.Errorf("%s: it goes back by %.1f pixels", name, back)
		}
		t.Logf("%s: hitches %.1f %%, back %.1f", name, wrong/pictures*100, back)
	}
}

type onlyMoves struct{ x, y float64 }

func (m *onlyMoves) slide(dx, dy float64) { m.x += dx; m.y += dy }
func (m *onlyMoves) settle()              {}
func (m *onlyMoves) leave()               {}
func (m *onlyMoves) button(string, bool)  {}
func (m *onlyMoves) wheel(x, y float64)   {}
func (m *onlyMoves) zoom(float64)         {}
func (m *onlyMoves) chord(...string)      {}
func (m *onlyMoves) buzz(int)             {}

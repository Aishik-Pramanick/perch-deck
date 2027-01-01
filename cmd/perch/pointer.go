package main

import (
	"image"
	"math"
	"time"
)

// pointer moves the PC's pointer exactly as far as the tablet asks. A plain movement would go through the speed
// and the acceleration that Windows has for a mouse, which hold small movements back.
type pointer struct {
	x, y   float64 // where it should be, with parts of a pixel
	went   []sent  // where it should have been lately. Windows can be a few steps behind.
	desks  []image.Rectangle
	last   time.Time
	lost   int  // the same since the tablet connected, for the log
	pushed int  // how often something else moved it during this movement
	plain  bool // leave the rest of this movement to Windows
	rest   [2]float64
}

type sent struct {
	to image.Point
	at time.Time
}

const (
	newMovement = 150 * time.Millisecond
	behind      = 60 * time.Millisecond // Windows usually needs less than one, but not when it is busy
)

func (p *pointer) by(dx, dy float64, now time.Time) error {
	at, shown, ok := cursorAt()
	fresh := now.Sub(p.last) > newMovement
	p.last = now
	if fresh {
		p.pushed, p.plain, p.desks = 0, false, desks()
	}
	if fresh || !p.knows(at, now) {
		if !fresh {
			p.lost++
			if p.pushed++; p.pushed > 2 { // a program holds it or takes it back
				p.plain = true
			}
		}
		if at != p.spot() {
			p.x, p.y = float64(at.X)+.5, float64(at.Y)+.5
		}
		p.went = []sent{{at, now}}
	}
	if !ok || !shown || p.plain || len(p.desks) == 0 { // games and 3D views hide it, and want to know how far it goes
		x, y := whole(&p.rest[0], dx, 4000), whole(&p.rest[1], dy, 4000)
		if x == 0 && y == 0 {
			return nil
		}
		return moveMouse(x, y)
	}
	before := p.spot()
	p.x, p.y = p.keep(p.x+dx, p.y+dy)
	to := p.spot()
	if to == before {
		return nil
	}
	p.went = append(p.went, sent{to, now})
	return placeMouse(to.X, to.Y)
}

func (p *pointer) spot() image.Point { return pixel(p.x, p.y) }

func pixel(x, y float64) image.Point {
	const hair = 1e-6 // sums of small parts end up a hair short
	return image.Pt(int(math.Floor(x+hair)), int(math.Floor(y+hair)))
}

// knows says whether Windows has it where it was sent, or is on the way there.
func (p *pointer) knows(at image.Point, now time.Time) bool {
	for len(p.went) > 1 && now.Sub(p.went[0].at) > 4*behind {
		p.went = p.went[1:]
	}
	for i := len(p.went) - 1; i >= 0; i-- {
		if d := p.went[i].to.Sub(at); d.X >= -1 && d.X <= 1 && d.Y >= -1 && d.Y <= 1 {
			return i == len(p.went)-1 || now.Sub(p.went[i+1].at) < behind
		}
	}
	return false
}

// keep stops at the edge of the screen it is on, unless another screen begins there.
func (p *pointer) keep(x, y float64) (float64, float64) {
	to, here := pixel(x, y), p.desks[0]
	for _, d := range p.desks {
		if to.In(d) {
			return x, y
		}
		if p.spot().In(d) {
			here = d
		}
	}
	return max(float64(here.Min.X), min(float64(here.Max.X)-.01, x)), max(float64(here.Min.Y), min(float64(here.Max.Y)-.01, y))
}

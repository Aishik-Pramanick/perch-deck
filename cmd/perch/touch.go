package main

import (
	"errors"
	"sync"
	"time"
)

// Fingers turns touches on the tablet into touches on the PC. Windows wants every finger that is down in
// every step, wants them repeated while they lie still, and must never be left with one pressed.
type Fingers struct {
	out func([]finger) error

	mu    sync.Mutex
	on    []heldFinger // in the order they came down
	heard time.Time
	alive bool
}

type fingerStep int

const (
	fingerDown fingerStep = iota
	fingerMove
	fingerUp
)

type finger struct {
	slot int // 0 to 9
	step fingerStep
	x, y int  // desktop pixels
	main bool // the one that touched first
}

type heldFinger struct {
	id, slot, x, y int
	began          time.Time
	main           bool
}

const maxFingers = 10

// frame sends all fingers as they are, except one that comes or goes.
func (f *Fingers) frame(id int, step fingerStep) error {
	all := make([]finger, 0, len(f.on))
	for _, h := range f.on {
		s := fingerMove
		if h.id == id {
			s = step
		}
		all = append(all, finger{h.slot, s, h.x, h.y, h.main})
	}
	if len(all) == 0 {
		return nil
	}
	return f.out(all)
}

func (f *Fingers) find(id int) int {
	for i := range f.on {
		if f.on[i].id == id {
			return i
		}
	}
	return -1
}

func (f *Fingers) down(id, x, y int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heard = time.Now()
	if i := f.find(id); i >= 0 { // the end of the one before got lost
		_ = f.drop(i)
	}
	slot := 0
	for used := true; used; {
		used = false
		for _, h := range f.on {
			if h.slot == slot {
				used = true
				slot++
				break
			}
		}
	}
	if slot >= maxFingers {
		return nil
	}
	f.on = append(f.on, heldFinger{id, slot, x, y, time.Now(), len(f.on) == 0})
	if err := f.frame(id, fingerDown); err != nil {
		f.on = f.on[:len(f.on)-1]
		return err
	}
	if !f.alive {
		f.alive = true
		go f.keep()
	}
	return nil
}

// spot is where a finger is now.
type spot struct{ id, x, y int }

func (f *Fingers) move(to []spot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heard = time.Now()
	moved := false
	for _, s := range to {
		if i := f.find(s.id); i >= 0 && (f.on[i].x != s.x || f.on[i].y != s.y) {
			f.on[i].x, f.on[i].y, moved = s.x, s.y, true
		}
	}
	if !moved {
		return nil
	}
	return f.frame(-1, fingerMove)
}

func (f *Fingers) up(id int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heard = time.Now()
	if i := f.find(id); i >= 0 {
		return f.drop(i)
	}
	return nil
}

const shortTouch = 30 * time.Millisecond // a shorter one could be missed

func (f *Fingers) drop(i int) error {
	if d := shortTouch - time.Since(f.on[i].began); d > 0 {
		time.Sleep(d)
	}
	err := f.frame(f.on[i].id, fingerUp)
	f.on = append(f.on[:i], f.on[i+1:]...)
	return err
}

func (f *Fingers) lift() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.on) > 0 {
		_ = f.drop(len(f.on) - 1)
	}
}

func (f *Fingers) keep() {
	for {
		time.Sleep(penRepeat)
		f.mu.Lock()
		if time.Since(f.heard) > quietDown { // the tablet repeats fingers that lie still, so it is gone
			for len(f.on) > 0 {
				_ = f.drop(len(f.on) - 1)
			}
		}
		if len(f.on) == 0 {
			f.alive = false
			f.mu.Unlock()
			return
		}
		_ = f.frame(-1, fingerMove)
		f.mu.Unlock()
	}
}

var errNoTouch = errors.New("this Windows takes no touch input")

// mouseFinger stands in where Windows takes no touch input: the first finger is the mouse.
type mouseFinger struct {
	slot int
	on   bool
}

func (m *mouseFinger) out(all []finger, inject func(penEvent) error) error {
	for _, t := range all {
		if m.on && t.slot != m.slot || !m.on && t.step != fingerDown {
			continue
		}
		e := penEvent{x: t.x, y: t.y}
		switch t.step {
		case fingerDown:
			m.on, m.slot, e.step = true, t.slot, penDown
		case fingerMove:
			e.step = penMove
		case fingerUp:
			m.on, e.step = false, penUp
		}
		return inject(e)
	}
	return nil
}

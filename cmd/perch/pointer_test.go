//go:build !windows

package main

import (
	"context"
	"image"
	"math"
	"testing"
	"time"
)

func TestPointer(t *testing.T) {
	was := madeUp
	defer func() { madeUp, madeUpHidden = was, false }()
	now := time.Now()
	var p pointer
	go10 := func(n int, dx, dy float64) {
		t.Helper()
		for range n {
			now = now.Add(4 * time.Millisecond)
			if err := p.by(dx, dy, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	at := func(what string, x, y int) {
		t.Helper()
		if madeUp != image.Pt(x, y) {
			t.Fatalf("%s: at %v, not at %d, %d", what, madeUp, x, y)
		}
	}

	madeUp = image.Pt(500, 400)
	go10(100, .37, -.21) // slow steps add up
	at("slow", 537, 379)
	go10(100, -.37, .21)
	at("and back", 500, 400)
	now = now.Add(time.Second)
	go10(1, .3, 0)
	now = now.Add(time.Second) // a rest keeps the part of a pixel
	go10(1, .3, 0)
	at("after a rest", 501, 400)

	madeUp = image.Pt(2000, 1000) // someone used the mouse in between
	now = now.Add(time.Second)
	go10(1, 5, 5)
	at("after the mouse", 2005, 1005)
	madeUp = image.Pt(300, 300) // a program moves it during the movement
	go10(1, 5, 5)
	at("after a jump", 305, 305)
	go10(3, 5, 5)
	at("and on", 320, 320)

	now = now.Add(time.Second)
	madeUp = image.Pt(2500, 100) // the second screen begins lower, at 180
	go10(20, 10, 0)
	at("at the edge", 2559, 100)
	go10(9, 0, 10)
	at("down along it", 2559, 190)
	go10(1, 10, 0)
	at("onto the other screen", 2569, 190)
	go10(1, 0, -500)
	at("its upper edge", 2569, 180)
	go10(1, -100000, 100000)
	at("into the corner", 2560, 1259)

	// A program that always takes it back gets plain movements, as a mouse would send them.
	now = now.Add(time.Second)
	for range 80 {
		madeUp = image.Pt(1000, 500)
		go10(1, 20, 0)
	}
	if !p.plain {
		t.Fatal("it still pulls at the pointer")
	}
	now = now.Add(time.Second)
	go10(1, 20, 0)
	if p.plain {
		t.Fatal("a new movement starts afresh")
	}
	madeUpHidden = true
	at("before it was hidden", 1020, 500)
	go10(3, 20, 0)
	at("hidden, so only the distance is told", 1020, 500)
}

// The pointer ends where the finger sent it or a bit ahead, never comes back, and a click waits for it.
func TestGlide(t *testing.T) {
	was := madeUp
	defer func() { madeUp = was }()
	madeUp = image.Pt(500, 400)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &padSession{ctx: ctx, buttons: map[string]bool{}, keys: map[string]heldKey{}, wake: make(chan struct{}, 1), began: time.Now()}
	go s.glide()
	place := func() image.Point { s.mu.Lock(); defer s.mu.Unlock(); return madeUp }
	slide := func(dx, dy float64) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.touch.now = 1e6 + s.ms(time.Now())
		s.slide(dx, dy)
	}
	most, far := 0., 0
	before := place()
	watch := func(ms int) {
		for range ms / 2 {
			time.Sleep(2 * time.Millisecond)
			now := place()
			most = max(most, math.Hypot(float64(now.X-before.X), float64(now.Y-before.Y)))
			if now.X < far {
				t.Errorf("it came back from %d to %d", far, now.X)
			}
			before, far = now, now.X
		}
	}
	for range 12 {
		slide(14.25, 7)
		watch(14)
	}
	if most > 14 {
		t.Errorf("it jumped by %.0f", most)
	}
	watch(150)
	if at := place(); at.X < 671 || at.X > 671+glideAhead+glideOn+4 || at.Y < 484 || at.Y > 484+glideAhead+glideOn/2 {
		t.Fatal("ended at", at)
	}
	s.mu.Lock()
	if s.glider.on {
		t.Fatal("it doesn't come to rest")
	}
	s.mu.Unlock()
	at := place()
	slide(-100, 0)
	s.mu.Lock()
	s.settle()
	s.mu.Unlock()
	if now := place(); now != at.Sub(image.Pt(100, 0)) {
		t.Fatal("clicked at", now, "after", at)
	}
}

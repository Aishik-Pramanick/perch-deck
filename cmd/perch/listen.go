package main

import (
	"log"
	"time"
)

// adapter brings samples into the form the tablet wants, when Windows doesn't.
type adapter struct {
	at     float64 // where the next sample lies, counted from the last one of the packet before
	last   [2]float32
	primed bool
}

func (a *adapter) stereo(in []float32, channels, have, want int) []float32 {
	if channels == 2 && have == want {
		return in
	}
	n := len(in) / channels
	pick := func(i, side int) float32 {
		if i < 0 {
			return a.last[side]
		}
		return in[i*channels+min(side, channels-1)]
	}
	var out []float32
	if n == 0 {
		return out
	}
	if !a.primed {
		a.primed, a.last = true, [2]float32{pick(0, 0), pick(0, 1)}
	}
	step := float64(have) / float64(want)
	for ; a.at < float64(n); a.at += step { // position 0 is the last sample of the packet before
		i := int(a.at)
		f := float32(a.at - float64(i))
		for side := range 2 {
			x, y := pick(i-1, side), pick(i, side)
			out = append(out, x+(y-x)*f)
		}
	}
	a.at -= float64(n)
	a.last = [2]float32{pick(n-1, 0), pick(n-1, 1)}
	return out
}

// turnedDown finds out whether the samples come before or after the PC's volume. That depends on the sound
// device. It compares how loud the apps are with what was heard, while the volume is well below full.
type turnedDown struct {
	already bool
	heard   float64 // the loudest since the last look
	apps    float64
	since   time.Time
	votes   int
	done    bool
}

const votesNeeded = 3

func (t *turnedDown) unsure() bool { return !t.done }

func (t *turnedDown) hear(peak float32) { t.heard = max(t.heard, float64(peak)) }

// compare takes the loudness of the apps and the factor of the PC's volume, some times a second.
func (t *turnedDown) compare(apps, factor float64) { t.compareAt(time.Now(), apps, factor) }

func (t *turnedDown) compareAt(now time.Time, apps, factor float64) {
	t.apps = max(t.apps, apps)
	if t.since.IsZero() {
		t.since = now
	}
	if now.Sub(t.since) < time.Second {
		return
	}
	heard, loudest := t.heard, t.apps
	t.heard, t.apps, t.since = 0, 0, now
	if factor > .3 || loudest < .03 { // too close, or too quiet to tell
		return
	}
	already := heard*heard < loudest*loudest*factor // nearer to the one than to the other
	if already == t.already {
		t.votes++
	} else {
		t.votes--
	}
	switch {
	case t.votes >= votesNeeded:
		t.done = true
	case t.votes <= -votesNeeded:
		t.already, t.done = already, true
	default:
		return
	}
	log.Printf("tablet speaker: the PC's volume is in the samples already: %v (apps %.3f, heard %.3f, factor %.3f)", t.already, loudest, heard, factor)
}

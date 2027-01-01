package main

import "testing"

func TestShakes(t *testing.T) {
	// Each strength is stronger than the one before, a tick is never stronger than a click, and all can be felt.
	for level := 1; level <= 10; level++ {
		tick, click := shakeFor(buzzTick, level), shakeFor(buzzClick, level)
		if tick < 25 || click < tick || click <= shakeFor(buzzClick, level-1) || click > 200 {
			t.Error("strength", level, "is", tick, click)
		}
	}
	if shakeFor(buzzClick, 0) != 0 || shakeFor(buzzClick, ownShake) != 211 {
		t.Error("off or the tablet's own")
	}
}

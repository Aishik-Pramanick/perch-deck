package main

import (
	"sync"
	"time"
)

// Knob sets the PC's volume so that Windows shows its own volume display. Windows only does that for
// the volume keys, not when a program changes the level. So Perch sets the level itself and lets
// one press of a volume key finish the change.
type Knob struct {
	level    func() (level int, muted bool, err error)
	setLevel func(int) error
	setMute  func(bool) error
	press    func(vk uint16) error

	mu    sync.Mutex
	want  int
	shown time.Time
	later *time.Timer
}

const (
	keyMute, keyDown, keyUp = 0xAD, 0xAE, 0xAF

	keyStep   = 2                      // how far one key press moves the level
	keepShown = time.Second            // the display fades by itself, so renew it during a long drag
	settle    = 150 * time.Millisecond // after the last change, show the final level
)

func (k *Knob) set(level *int, muted *bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if level == nil {
		if muted == nil {
			return nil
		}
		return k.mute(*muted)
	}
	k.want = min(100, max(0, *level))
	if err := k.setLevel(k.want); err != nil {
		return err
	}
	if muted != nil {
		if err := k.setMute(*muted); err != nil {
			return err
		}
	}
	if k.later != nil {
		k.later.Stop()
	}
	if time.Since(k.shown) > keepShown {
		k.show()
		return nil
	}
	k.later = time.AfterFunc(settle, func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.show()
	})
	return nil
}

// show steps just below the wanted level and lets the volume key take the last step.
func (k *Knob) show() {
	k.shown = time.Now()
	from, key := k.want-keyStep, uint16(keyUp)
	if from < 0 {
		from, key = k.want+keyStep, keyDown
	}
	defer func() { _ = k.setLevel(k.want) }()
	if k.setLevel(from) != nil {
		return
	}
	before, _, err := k.level() // some sound devices round the level
	if err != nil || k.press(key) != nil {
		return
	}
	waitFor(200*time.Millisecond, func() bool {
		now, _, err := k.level()
		return err != nil || now != before
	})
}

func (k *Knob) mute(on bool) error {
	_, now, err := k.level()
	if err != nil {
		return err
	}
	if now == on {
		return nil
	}
	if k.press(keyMute) == nil && waitFor(250*time.Millisecond, func() bool {
		_, now, err := k.level()
		return err == nil && now == on
	}) {
		return nil
	}
	return k.setMute(on) // Windows ignores key presses while an administrator's window is in front
}

func waitFor(limit time.Duration, ok func() bool) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(8 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return false
}

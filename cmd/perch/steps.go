package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A key of the kind "steps" does several things one after the other. Its target holds them as JSON, so a
// key stays three plain words that can be compared, moved and kept.

const (
	maxSteps = 12
	maxText  = 5000 // characters in a saved text
	maxWait  = 60 * time.Second
)

func stepsOf(target string) ([]Key, error) {
	var steps []Key
	if err := json.Unmarshal([]byte(target), &steps); err != nil {
		return nil, errors.New("The steps couldn't be read.")
	}
	return steps, nil
}

// checkSteps puts the steps into order and says what is wrong with them.
func checkSteps(target string) (string, error) {
	steps, err := stepsOf(target)
	if err != nil {
		return "", err
	}
	if len(steps) == 0 {
		return "", errors.New("Add at least one step.")
	}
	if len(steps) > maxSteps {
		return "", fmt.Errorf("A key can have %d steps.", maxSteps)
	}
	for i := range steps {
		s := &steps[i]
		if s.Kind == "wait" {
			if ms, err := strconv.Atoi(s.Target); err != nil || ms <= 0 || time.Duration(ms)*time.Millisecond > maxWait {
				return "", errors.New("Choose how long to wait.")
			}
			s.Label = ""
			continue
		}
		if s.Kind == "" || s.Kind == "steps" {
			return "", errors.New("Unknown kind of step.")
		}
		if err := checkKey(s); err != nil {
			return "", err
		}
		if s.Kind == "action" && tabletActions[s.Target] {
			return "", errors.New("That happens on the tablet, so it needs a key of its own.")
		}
	}
	b, _ := json.Marshal(steps)
	return string(b), nil
}

// needsAsking says whether a key turns the PC off or puts it to sleep, now or in one of its steps.
func needsAsking(k Key) bool {
	switch k.Kind {
	case "action":
		return confirmActions[k.Target]
	case "steps":
		steps, _ := stepsOf(k.Target)
		for _, s := range steps {
			if s.Kind == "action" && confirmActions[s.Target] {
				return true
			}
		}
	}
	return false
}

// perform does what one key or step says. The words it returns are shown on the tablet.
func (a *App) perform(k Key) (say, sign string, err error) {
	switch k.Kind {
	case "app", "open":
		_, err = a.open(k.Target, false)
	case "action":
		say, sign, err = a.doAction(k.Target)
		a.stats.poke()
	case "hotkey":
		var vk []uint16
		if vk, err = parseHotkey(k.Target); err == nil {
			err = sendKeys(vk)
		}
	case "text":
		err = pasteText(k.Target)
	case "sound":
		return a.playThrough(k.Target)
	default:
		err = errors.New("This key is empty.")
	}
	return
}

// runner does the steps of one key at a time. Pressing that key again stops it.
type runner struct {
	mu   sync.Mutex
	key  string
	stop context.CancelFunc
}

var errStopped = errors.New("stopped")

func (a *App) runSteps(k Key) (say, sign string, err error) {
	steps, err := stepsOf(k.Target)
	if err != nil {
		return "", "", err
	}
	r := &a.steps
	r.mu.Lock()
	if r.stop != nil {
		same := r.key == k.Target
		if same {
			r.stop()
		}
		r.mu.Unlock()
		if same {
			return "Stopped", "x", nil
		}
		return "", "", errors.New("Another key is still busy with its steps.")
	}
	ctx, stop := context.WithCancel(context.Background())
	r.key, r.stop = k.Target, stop
	r.mu.Unlock()
	defer func() { stop(); r.mu.Lock(); r.stop = nil; r.mu.Unlock() }()

	var before uintptr // the window that was in front before an app was opened
	opened := false
	for i, s := range steps {
		if s.Kind == "wait" {
			ms, _ := strconv.Atoi(s.Target)
			if !pause(ctx, time.Duration(ms)*time.Millisecond) {
				return "", "", errStopped
			}
			opened = false
			continue
		}
		if i > 0 && !pause(ctx, stepGap) {
			return "", "", errStopped
		}
		types := s.Kind == "hotkey" || s.Kind == "text" || s.Kind == "action"
		if opened && types { // keys and text are meant for the app that was just opened
			if !appeared(ctx, before) {
				return "", "", errStopped
			}
			opened = false
		}
		if s.Kind == "app" || s.Kind == "open" {
			if !opened {
				before = frontWindow()
			}
			var stayed bool
			if stayed, err = a.open(s.Target, true); err == nil {
				say, sign, opened = "", "", !stayed || opened
				continue
			}
		} else {
			say, sign, err = a.perform(s)
		}
		if err != nil {
			log.Printf("step %d of %s: %v", i+1, k.Label, err)
			return "", "", fmt.Errorf("Step %d didn't work. %w", i+1, err)
		}
	}
	return say, sign, nil
}

const stepGap = 120 * time.Millisecond

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// appeared waits until another window than before is in front and stays there for a moment. An app that was
// in front already, or that opens nothing, doesn't hold things up for long.
func appeared(ctx context.Context, before uintptr) bool {
	const patience, calm, beat = 6 * time.Second, 450 * time.Millisecond, 50 * time.Millisecond
	var last uintptr
	var since time.Time
	for end := time.Now().Add(patience); time.Now().Before(end); {
		now := frontWindow()
		if now != last {
			last, since = now, time.Now()
		}
		if now != 0 && now != before && time.Since(since) >= calm {
			return true
		}
		if !pause(ctx, beat) {
			return false
		}
	}
	return true
}

// textLabel makes a name for a key out of the text it pastes.
func textLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 24 {
		s = strings.TrimSpace(string(r[:23])) + "…"
	}
	return s
}

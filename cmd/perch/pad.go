package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

// The touchpad and the keyboard on the tablet. The tablet says how far a finger went and which keys are
// down, and Windows gets a mouse and a keyboard. Nothing stays pressed when the tablet goes quiet.

type padHub struct {
	mu    sync.Mutex
	stop  context.CancelFunc
	owner *context.CancelFunc
}

type fromPad struct {
	Move   *[2]float64 `json:"m"` // how far the pointer goes
	Wheel  *[2]float64 `json:"w"` // sideways and down, in lines
	Zoom   float64     `json:"z"` // lines of Ctrl and the wheel; positive makes larger
	Button string      `json:"b"` // left, right or middle
	Click  string      `json:"c"` // the same, down and up at once
	Key    string      `json:"k"` // a named key, or the character on it
	On     bool        `json:"on"`
	Still  bool        `json:"still"` // the tablet is still there
}

var mouseButtons = map[string][2]uint32{"left": {0x2, 0x4}, "right": {0x8, 0x10}, "middle": {0x20, 0x40}}

const padQuiet = 2500 * time.Millisecond // the tablet says something every 700 ms while anything is down

// heldKey is a key that is down: with a code of its own, or as a character that Windows was only told once.
type heldKey struct {
	vk   uint16
	char string
}

type padSession struct {
	conn *websocket.Conn
	ctx  context.Context

	mu      sync.Mutex
	rest    [2]float64 // parts of a pixel
	turned  [3]float64 // parts of a wheel step: sideways, down, zoom
	buttons map[string]bool
	keys    map[string]heldKey
	heard   time.Time
	warned  time.Time
	count   [3]int // moves, clicks and keys, for the log
}

var errPadLocked = errors.New("The PC is locked.")

func (a *App) padSocket(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "http://"+r.Host { // browsers allow any website to try this address
		http.Error(w, "refused", http.StatusForbidden)
		return
	}
	if pcLocked() {
		http.Error(w, "locked", http.StatusLocked)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &padSession{conn: c, ctx: ctx, buttons: map[string]bool{}, keys: map[string]heldKey{}, heard: time.Now()}
	mine := &cancel
	a.pad.mu.Lock()
	if a.pad.stop != nil {
		a.pad.stop()
	}
	a.pad.stop, a.pad.owner = cancel, mine
	a.pad.mu.Unlock()
	began := time.Now()
	defer func() {
		s.letGo()
		a.pad.mu.Lock()
		if a.pad.owner == mine {
			a.pad.stop, a.pad.owner = nil, nil
		}
		a.pad.mu.Unlock()
		log.Printf("touchpad: %.0f s, %d moves, %d clicks, %d keys", time.Since(began).Seconds(), s.count[0], s.count[1], s.count[2])
	}()
	go s.guard(cancel)
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var m fromPad
		if json.Unmarshal(b, &m) == nil {
			s.warn(s.handle(m))
		}
	}
}

func (a *App) padRoutes(mux *http.ServeMux) { mux.HandleFunc("GET /pad", a.padSocket) }

// guard lets everything go when the tablet has gone quiet, and ends when the PC is locked.
func (s *padSession) guard(end func()) {
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		if pcLocked() {
			end()
			return
		}
		s.mu.Lock()
		quiet := time.Since(s.heard) > padQuiet && len(s.buttons)+len(s.keys) > 0
		s.mu.Unlock()
		if quiet {
			log.Print("touchpad: the tablet went quiet with something pressed")
			s.letGo()
		}
	}
}

func (s *padSession) warn(err error) {
	if err == nil || time.Since(s.warned) < 4*time.Second {
		return
	}
	s.warned = time.Now()
	log.Printf("touchpad: %v", err)
	b, _ := json.Marshal(map[string]string{"error": err.Error()})
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	_ = s.conn.Write(ctx, websocket.MessageText, b)
}

// whole takes the whole steps out of a sum and leaves the rest for the next time.
func whole(sum *float64, by, most float64) int {
	if math.IsNaN(by) || math.IsInf(by, 0) {
		return 0
	}
	*sum += max(-most, min(most, by))
	n := math.Trunc(*sum)
	*sum -= n
	return int(n)
}

func (s *padSession) handle(m fromPad) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heard = time.Now()
	switch {
	case m.Move != nil:
		s.count[0]++
		if x, y := whole(&s.rest[0], m.Move[0], 4000), whole(&s.rest[1], m.Move[1], 4000); x != 0 || y != 0 {
			return moveMouse(x, y)
		}
	case m.Wheel != nil: // 120 is one step of a wheel, and most programs take parts of it
		x, y := whole(&s.turned[0], m.Wheel[0]*120, 2400), whole(&s.turned[1], m.Wheel[1]*120, 2400)
		return rollMouse(x, -y)
	case m.Zoom != 0:
		if n := whole(&s.turned[2], m.Zoom, 10); n != 0 {
			if err := holdKeys([]uint16{vkCtrl}, true); err != nil {
				return err
			}
			err := rollMouse(0, n*120)
			_ = holdKeys([]uint16{vkCtrl}, false)
			return err
		}
	case m.Click != "":
		if b, ok := mouseButtons[m.Click]; ok && !s.buttons[m.Click] {
			s.count[1]++
			if err := pressMouse(b[0]); err != nil {
				return err
			}
			return pressMouse(b[1])
		}
	case m.Button != "":
		b, ok := mouseButtons[m.Button]
		if !ok || s.buttons[m.Button] == m.On {
			return nil
		}
		if m.On {
			s.count[1]++
			s.buttons[m.Button] = true
			return pressMouse(b[0])
		}
		delete(s.buttons, m.Button)
		return pressMouse(b[1])
	case m.Key != "":
		return s.key(m.Key, m.On)
	}
	return nil
}

var heldNames = map[string]uint16{"shift": vkShift, "ctrl": vkCtrl, "alt": vkAlt, "win": vkWin}

// key presses a key or lets it go. Pressing one that is down already repeats it, as a real keyboard does.
func (s *padSession) key(name string, on bool) error {
	if !on {
		k, ok := s.keys[name]
		delete(s.keys, name)
		if !ok || k.vk == 0 {
			return nil
		}
		if k.vk == vkWin { // alone it opens the Start menu, as it should
			return plainUp(vkWin)
		}
		return holdKeys([]uint16{k.vk}, false)
	}
	k, again := s.keys[name]
	if !again {
		if len(s.keys) > 12 {
			return nil
		}
		var err error
		if k, err = s.find(name); err != nil {
			return err
		}
		s.keys[name] = k
		s.count[2]++
	}
	if k.vk == 0 {
		return typeText(k.char)
	}
	return holdKeys([]uint16{k.vk}, true)
}

// find says how to press a key. A letter is pressed as the key that has it on this PC's keyboard, so
// shortcuts work. Where that key would give something else, the character itself is sent.
func (s *padSession) find(name string) (heldKey, error) {
	low := strings.ToLower(name)
	if vk, ok := heldNames[low]; ok {
		return heldKey{vk: vk}, nil
	}
	if r, n := utf8.DecodeRuneInString(name); n == len(name) && r != utf8.RuneError {
		if r < ' ' {
			return heldKey{}, errors.New("Unknown key.")
		}
		held := func(n string) bool { _, ok := s.keys[n]; return ok }
		vk, shift, ok := keyWith(r)
		switch {
		case held("ctrl") || held("alt") || held("win"):
			if ok {
				return heldKey{vk: vk}, nil
			}
		case ok && shift == held("shift") && !capsTurns(r):
			return heldKey{vk: vk}, nil
		}
		return heldKey{char: name}, nil
	}
	if vk, err := parseHotkey(name); err == nil && len(vk) == 1 {
		return heldKey{vk: vk[0]}, nil
	}
	return heldKey{}, errors.New("Unknown key.")
}

// letGo leaves nothing pressed behind. Ctrl, Alt and the like come last.
func (s *padSession) letGo() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for b := range s.buttons {
		_ = pressMouse(mouseButtons[b][1])
		delete(s.buttons, b)
	}
	var names []string
	for n := range s.keys {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return heldNames[names[i]] == 0 && heldNames[names[j]] != 0 })
	for _, n := range names {
		if k := s.keys[n]; k.vk != 0 {
			_ = holdKeys([]uint16{k.vk}, false)
		}
		delete(s.keys, n)
	}
}

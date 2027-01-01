package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"runtime"
	"slices"
	"sort"
	"strconv"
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
	owner *padSession
}

// take makes this the one that counts and sends the one before it away.
func (h *padHub) take(s *padSession, cancel context.CancelFunc) (done func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stop != nil {
		h.stop()
	}
	h.stop, h.owner = cancel, s
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.owner == s {
			h.stop, h.owner = nil, nil
		}
	}
}

func (h *padHub) now() *padSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.owner
}

type fromPad struct {
	Key   string        `json:"k"` // a named key, or the character on it
	On    bool          `json:"on"`
	Still bool          `json:"still"` // the tablet is still there
	Touch *[][5]float64 `json:"f"`     // every finger: number, place, force and size
	Time  float64       `json:"t"`     // of the touch, in ms
	Age   float64       `json:"a"`     // how late it is, in ms
	Gone  bool          `json:"x"`     // the system took the touch away
	Shape *padShape     `json:"shape"`
}

var mouseButtons = map[string][2]uint32{"left": {0x2, 0x4}, "right": {0x8, 0x10}, "middle": {0x20, 0x40}}

const padQuiet = 2500 * time.Millisecond // the tablet says something every 700 ms while anything is down

// heldKey is a key that is down: with a code of its own, or as a character that Windows was only told once.
type heldKey struct {
	vk   uint16
	char string
}

type padSession struct {
	conn   *websocket.Conn // to the page, or
	raw    func(b ...byte) // straight to the app on the tablet
	ctx    context.Context
	howFar func() feel
	shakes func(kind int)
	page   func() *padSession // the one that has the line to the page

	mu      sync.Mutex
	touch   touchpad
	touched time.Time // when the last report came
	pointer pointer
	glider  glider
	wake    chan struct{} // nil: without gliding
	began   time.Time
	fault   error
	turned  [3]float64 // parts of a wheel step: sideways, down, zoom
	buttons map[string]bool
	keys    map[string]heldKey
	heard   time.Time
	warned  time.Time
	count   [3]int // reports, clicks and keys, for the log
	steps   pace
	orders  pace
	delayed float64 // the longest that a report came late
	age     float64
	cable   float64
	asked   time.Time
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
	s, end := a.newPad(&a.pad, func(s *padSession) { s.conn = c })
	defer end()
	for {
		_, b, err := c.Read(s.ctx)
		if err != nil {
			return
		}
		var m fromPad
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		s.warn(s.handle(m))
	}
}

// newPad starts to move the mouse and to press keys for a tablet. The end leaves nothing pressed.
func (a *App) newPad(hub *padHub, set func(*padSession)) (s *padSession, end func()) {
	ctx, cancel := context.WithCancel(context.Background())
	s = &padSession{ctx: ctx, howFar: a.padFeel, shakes: a.shake, page: a.pad.now, buttons: map[string]bool{}, keys: map[string]heldKey{}, heard: time.Now(), wake: make(chan struct{}, 1), began: time.Now()}
	s.touch.out, s.touch.feel = s, a.padFeel()
	set(s)
	done := hub.take(s, cancel)
	go s.guard(cancel)
	go s.glide()
	return s, func() {
		cancel()
		s.letGo()
		done()
		if s.count != [3]int{} {
			log.Printf("touchpad: %.0f s, %s", time.Since(s.began).Seconds(), s.report())
		}
	}
}

// report is for the log: how quick the touches were.
func (s *padSession) report() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.count[0] == 0 {
		return fmt.Sprintf("%d keys", s.count[2])
	}
	way := "through the page"
	if s.raw != nil {
		way = "directly"
	}
	return fmt.Sprintf("%d reports %s every %.1f ms, %.1f ms old, cable %.1f ms; %d clicks, %d keys",
		s.count[0], way, s.glider.every, s.age, s.cable, s.count[1], s.count[2]) +
		fmt.Sprintf("; pointer: steps %v; orders %v; reports up to %.0f ms late; moved by something else %d times", s.steps, s.orders, s.delayed, s.pointer.lost)
}

// padFeel is what was chosen on the tablet.
func (a *App) padFeel() feel {
	m := a.cfg.get().Memo
	speed, err := strconv.ParseFloat(m["padspeed"], 64)
	if err != nil {
		speed = 50
	}
	return feel{speed: max(0, min(100, speed)), tap: m["padtap"] != "0", tapShakes: m["padtap"] == "2"}
}

const ownShake = -1 // as the maker of the tablet has tuned its Home key

// shakeLevel is how strongly the tablet vibrates: 1 to 10, 0 for not at all, or ownShake.
func (a *App) shakeLevel() int {
	if v, err := strconv.Atoi(a.cfg.get().Memo["padbuzz"]); err == nil && v >= 0 && v <= 10 {
		return v
	}
	return ownShake
}

// shake lets the tablet vibrate, if it takes its touches here directly. util.js says what the numbers mean.
func (a *App) shake(kind int) {
	s := a.touches.now()
	if s == nil {
		return
	}
	if ms := shakeFor(kind, a.shakeLevel()); ms > 0 {
		s.raw('B', ms)
	}
}

func shakeFor(kind, level int) byte {
	switch {
	case level == ownShake:
		return [4]byte{0, 211, 211, 218}[kind]
	case level < 1 || kind == buzzUp:
		return 0
	case kind == buzzTick:
		return byte(max(25, (20+8*level)*6/10))
	}
	return byte(20 + 8*level)
}

func (a *App) padRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /pad", a.padSocket)
	mux.HandleFunc("GET /touches", a.touchLine)
	mux.HandleFunc("POST /motor", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in)
		if t := strings.Join(strings.Fields(in.Text), " "); t != "" {
			if was := a.motor.Swap(&t); was == nil || *was != t {
				log.Printf("tablet: %.300s", t)
			}
		}
		reply(w, map[string]bool{"ok": true})
	})
}

// touchLine takes the touches straight from the app on the tablet. That is a good deal quicker than the way
// through its browser. After the greeting both sides send small packets:
//
//	S  how wide the touchpad is in mm (float32), then the length (uint16) and the text of a padShape
//	T  fingers (uint8), 1 if the touch was taken away (uint8), its age in ms (uint16), its time in ms (uint32),
//	   and for each finger its number (uint8), place, force and size (4 float32)
//	H  still there
//	P  comes back as it went (uint8)
//	B  to the tablet: vibrate for so many ms (uint8), or from 200 on with an effect of its own
func (a *App) touchLine(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-PC-Deck") == "" { // no website can send this
		http.Error(w, "refused", http.StatusForbidden)
		return
	}
	if pcLocked() {
		http.Error(w, "locked", http.StatusLocked)
		return
	}
	c, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "refused", http.StatusInternalServerError)
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Time{})
	if _, err := io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: perch\r\n\r\n"); err != nil {
		return
	}
	var one sync.Mutex
	s, end := a.newPad(&a.touches, func(s *padSession) {
		s.raw = func(b ...byte) {
			one.Lock()
			defer one.Unlock()
			_ = c.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = c.Write(b)
		}
	})
	defer end()
	go func() { <-s.ctx.Done(); c.Close() }()
	s.listen(rw.Reader)
}

func (s *padSession) listen(in io.Reader) {
	next := func(v any) bool { return binary.Read(in, binary.BigEndian, v) == nil }
	for {
		var kind uint8
		if !next(&kind) {
			return
		}
		switch kind {
		case 'S':
			var mm float32
			var n uint16
			if !next(&mm) || !next(&n) {
				return
			}
			b := make([]byte, n)
			if _, err := io.ReadFull(in, b); err != nil {
				return
			}
			var p padShape
			if json.Unmarshal(b, &p) == nil {
				p.MM = float64(mm)
				_ = s.handle(fromPad{Shape: &p})
			}
		case 'T':
			var h struct {
				N, Gone uint8
				Age     uint16
				Time    uint32
			}
			if !next(&h) {
				return
			}
			all := make([][5]float64, 0, 10)
			for range h.N {
				var f struct {
					ID                uint8
					X, Y, Force, Size float32
				}
				if !next(&f) {
					return
				}
				all = append(all, [5]float64{float64(f.ID), float64(f.X), float64(f.Y), float64(f.Force), float64(f.Size)})
			}
			s.mu.Lock()
			ask := time.Since(s.asked) > time.Second
			if ask {
				s.asked = time.Now()
			}
			s.mu.Unlock()
			if ask {
				s.raw('P', 1)
			}
			s.warn(s.handle(fromPad{Touch: &all, Time: float64(h.Time), Age: float64(h.Age), Gone: h.Gone != 0}))
		case 'P':
			var n uint8
			if !next(&n) {
				return
			}
			s.mu.Lock()
			way := time.Since(s.asked).Seconds() * 1000
			if s.cable == 0 {
				s.cable = way
			}
			s.cable += (way - s.cable) * .2
			s.mu.Unlock()
		case 'H':
			_ = s.handle(fromPad{Still: true})
		default:
			return
		}
	}
}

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
	s.say(map[string]string{"error": err.Error()})
}

func (s *padSession) say(what any) {
	if s.conn == nil { // the page has a line of its own
		if s.page != nil {
			if o := s.page(); o != nil && o.conn != nil {
				o.say(what)
			}
		}
		return
	}
	b, _ := json.Marshal(what)
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	_ = s.conn.Write(ctx, websocket.MessageText, b)
}

// glide moves the pointer in small even steps for as long as there is some way to go. It has a thread of its own,
// so that a busy PC doesn't make the steps uneven.
func (s *padSession) glide() {
	runtime.LockOSThread() // and never lets go of it, so the thread ends here too
	wait, end := steadySteps(glideEvery * time.Millisecond)
	defer end()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		}
		last := time.Now()
		for s.glideOn(time.Now()) && s.ctx.Err() == nil {
			wait()
			now := time.Now()
			s.mu.Lock()
			s.steps.took(now.Sub(last))
			heavy := s.orders.lately > 400*time.Microsecond // other programs look at every movement first
			s.mu.Unlock()
			if last = now; heavy {
				wait()
			}
		}
	}
}

func (s *padSession) glideOn(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.touch.busy() {
		s.touch.tick(s.touch.now + float64(now.Sub(s.touched))/1e6)
	}
	s.push(s.glider.step(s.ms(now)))
	return s.glider.on || s.touch.busy()
}

func (s *padSession) ms(t time.Time) float64 { return float64(t.Sub(s.began)) / 1e6 }

func (s *padSession) awake() {
	if s.wake == nil {
		return
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *padSession) push(dx, dy float64) {
	if dx == 0 && dy == 0 {
		return
	}
	now := time.Now()
	s.fail(s.pointer.by(dx, dy, now))
	s.orders.took(time.Since(now))
}

// pace counts how long something took, for the log.
type pace struct {
	n         int
	sum, most time.Duration
	lately    time.Duration
	slow      int // longer than a picture on a quick screen
}

func (p *pace) took(d time.Duration) {
	p.n++
	p.sum += d
	p.most = max(p.most, d)
	p.lately += (d - p.lately) / 32
	if d > 8*time.Millisecond {
		p.slow++
	}
}

func (p pace) String() string {
	return fmt.Sprintf("%.2f ms, longest %.1f, %d of %d slow", float64(p.sum)/1e6/float64(max(1, p.n)), float64(p.most)/1e6, p.slow, p.n)
}

func (s *padSession) fail(err error) {
	if err != nil {
		s.fault = err
	}
}

// ---- what the touchpad does ----

func (s *padSession) slide(dx, dy float64) {
	if s.wake == nil {
		s.push(dx, dy)
		return
	}
	s.glider.report(s.touch.now, s.ms(time.Now()), dx, dy)
	s.awake()
}

// settle brings the pointer to the place of the finger, so that a click lands there.
func (s *padSession) settle() { s.push(s.glider.settle()) }

func (s *padSession) leave() { s.glider.leave() }

func (s *padSession) button(name string, on bool) {
	b, ok := mouseButtons[name]
	if !ok || s.buttons[name] == on {
		return
	}
	if on {
		s.count[1]++
		s.buttons[name] = true
		s.fail(pressMouse(b[0]))
		return
	}
	delete(s.buttons, name)
	s.fail(pressMouse(b[1]))
}

func (s *padSession) wheel(x, y float64) { // 120 is one step of a wheel, and most programs take parts of it
	s.fail(rollMouse(whole(&s.turned[0], x*120, 2400), -whole(&s.turned[1], y*120, 2400)))
}

func (s *padSession) zoom(steps float64) {
	if n := whole(&s.turned[2], steps, 10); n != 0 {
		s.fail(holdKeys([]uint16{vkCtrl}, true))
		s.fail(rollMouse(0, n*120))
		s.fail(holdKeys([]uint16{vkCtrl}, false))
	}
}

func (s *padSession) chord(names ...string) {
	for _, n := range names {
		s.fail(s.key(n, true))
	}
	for _, n := range slices.Backward(names) {
		s.fail(s.key(n, false))
	}
}

func (s *padSession) buzz(kind int) {
	if s.shakes != nil {
		s.shakes(kind)
	}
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
	now := time.Now()
	s.heard = now
	switch {
	case m.Shape != nil:
		s.touch.end()
		s.touch.shape = *m.Shape
	case m.Touch != nil:
		if len(s.touch.list) == 0 && s.howFar != nil {
			s.touch.feel = s.howFar()
		}
		all := make([]contact, 0, len(*m.Touch))
		for _, f := range *m.Touch {
			if len(all) < 10 && !slices.ContainsFunc(f[:], func(v float64) bool { return math.IsNaN(v) || math.Abs(v) > 1e5 }) {
				all = append(all, contact{int(f[0]), f[1], f[2], f[3], f[4]})
			}
		}
		s.count[0]++
		s.age += (max(0, min(200, m.Age)) - s.age) * .05
		s.touched = now
		s.touch.frame(m.Time, all, m.Gone)
		if s.glider.on {
			s.delayed = max(s.delayed, min(1000, s.ms(now)-m.Time-s.glider.base))
		}
		if s.touch.busy() {
			s.awake()
		}
	case m.Key != "":
		s.fail(s.key(m.Key, m.On))
	}
	err := s.fault
	s.fault = nil
	return err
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
	s.touch.end()
	s.leave()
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

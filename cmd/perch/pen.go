package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Draw mode. The tablet sends where its screen is touched, and Windows is given a pen at that place.

// PenKey is one key beside the drawing area. It stays pressed for as long as a finger is on it.
type PenKey struct {
	Label string `json:"label"`
	Keys  string `json:"keys"` // "Ctrl+Z", "Space", "Alt", or one of the two words below
}

const (
	keyAim   = "Aim"         // the pen moves without drawing
	keyRight = "Right click" // the pen's side button
)

type DrawSettings struct {
	Keys   []PenKey `json:"keys"`
	Press  string   `json:"press"`  // where the thickness comes from: speed, touch or full
	Steady int      `json:"steady"` // 0 off, 1 light, 2 strong
	Rest   bool     `json:"rest"`   // leave out a hand that rests on the glass
	Mouse  bool     `json:"mouse"`  // for programs that don't know pens
	Screen string   `json:"screen"` // the screen to draw on; empty is the main one
	Left   bool     `json:"left"`   // for left-handed people: keys on the right
	View   bool     `json:"view"`   // show the PC's screen under the pen
	Wide   bool     `json:"wide"`   // hide the keys for a larger area
	Ring   string   `json:"ring"`   // brush, zoom or scroll
}

const penKeyCount = 12

func defaultDraw() DrawSettings {
	return DrawSettings{Press: "speed", Steady: 1, Rest: true, View: true, Ring: "brush", Keys: []PenKey{
		{"Undo", "Ctrl+Z"}, {"Redo", "Ctrl+Shift+Z"},
		{"Brush", "B"}, {"Eraser", "E"},
		{"Move", "Space"}, {"Color", "Alt"},
		{"Shift", "Shift"}, {"Ctrl", "Ctrl"},
		{"Aim", keyAim}, {"Right click", keyRight},
		{"Fit", "Ctrl+0"}, {"Save", "Ctrl+S"},
	}}
}

// parsePenKey is like parseHotkey, but a held Ctrl, Shift, Alt or Win can also stand alone.
func parsePenKey(s string) ([]uint16, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var mods []uint16
	for _, p := range strings.Split(s, "+") {
		vk, ok := map[string]uint16{"ctrl": vkCtrl, "control": vkCtrl, "shift": vkShift, "alt": vkAlt, "win": vkWin, "windows": vkWin}[strings.ToLower(strings.TrimSpace(p))]
		if !ok {
			return parseHotkey(s)
		}
		mods = append(mods, vk)
	}
	return mods, nil
}

func (d *DrawSettings) check() error {
	def := defaultDraw()
	if len(d.Keys) == 0 {
		d.Keys = def.Keys
	}
	if len(d.Keys) != penKeyCount {
		return errors.New("The drawing keys couldn't be read.")
	}
	for i := range d.Keys {
		k := &d.Keys[i]
		k.Label, k.Keys = strings.TrimSpace(k.Label), strings.TrimSpace(k.Keys)
		if r := []rune(k.Label); len(r) > 14 {
			k.Label = string(r[:14])
		}
		switch strings.ToLower(k.Keys) {
		case "aim":
			k.Keys = keyAim
		case "right click", "right-click":
			k.Keys = keyRight
		default:
			if _, err := parsePenKey(k.Keys); err != nil {
				return err
			}
		}
		if k.Label == "" {
			k.Label = k.Keys
		}
	}
	if d.Press != "touch" && d.Press != "full" {
		d.Press = "speed"
	}
	if d.Ring != "zoom" && d.Ring != "scroll" {
		d.Ring = "brush"
	}
	d.Steady = min(2, max(0, d.Steady))
	return nil
}

// draw returns the saved settings, or the built-in ones.
func (s *Store) draw() DrawSettings {
	if d := s.get().Draw; d != nil {
		out := *d
		out.Keys = append([]PenKey(nil), d.Keys...)
		if out.check() == nil {
			return out
		}
	}
	return defaultDraw()
}

// Screen is one monitor, in Windows desktop pixels.
type Screen struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	X    int    `json:"-"`
	Y    int    `json:"-"`
	W    int    `json:"w"`
	H    int    `json:"h"`
	Main bool   `json:"-"`
}

func pickScreen(all []Screen, id string) Screen {
	best := Screen{W: 1920, H: 1080}
	for i, s := range all {
		if s.ID == id {
			return s
		}
		if i == 0 || s.Main {
			best = s
		}
	}
	return best
}

// ---- the pen ----

type penStep int

const (
	penHover penStep = iota // near the screen
	penDown
	penMove // while down
	penUp
	penLeave
)

type penEvent struct {
	step     penStep
	x, y     int     // desktop pixels
	pressure float64 // 0 to 1
	right    bool    // side button
	again    bool    // a repeat that only keeps Windows from letting go
}

const (
	stateAway = iota
	stateHover
	stateDown
)

// errRefused is Windows turning one step away. Two steps inside the same tenth of a millisecond are
// enough for that, and points of a curve are ready much faster.
var errRefused = errors.New("Windows missed the pen. Lift it and draw again.")

// penLine hands steps to Windows one after another, never too close together, and tries a refused one again.
type penLine struct {
	step    func(penEvent) error
	now     func() int64 // microseconds
	last    int64
	retried int
	lost    int
}

const penGap = 250 // microseconds

func (l *penLine) send(e penEvent) error {
	var err error
	for try := int64(0); try < 5; try++ {
		for l.now() < l.last+penGap*(1+try) { // too short for a sleep
		}
		err = l.step(e)
		l.last = l.now()
		if !errors.Is(err, errRefused) {
			return err
		}
		l.retried++
	}
	l.lost++
	return err
}

// Pen turns "it is here now" into the exact steps Windows expects, and never leaves a pen pressed:
// if the tablet goes quiet, the pen is lifted.
type Pen struct {
	out func(penEvent) error

	mu    sync.Mutex
	state int
	last  penEvent
	heard time.Time
	began time.Time // when the tip touched
	alive bool      // the repeating goroutine runs
}

const (
	penRepeat    = 50 * time.Millisecond // Windows drops a pen that isn't refreshed
	shortest     = 25 * time.Millisecond
	quietDown    = time.Second
	quietHover   = 1200 * time.Millisecond
	penHeartbeat = 200 // ms; the tablet repeats a still pen this often
)

func (p *Pen) to(state, x, y int, pressure float64, right bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.heard = time.Now()
	e := penEvent{x: x, y: y, pressure: math.Max(0, math.Min(1, pressure)), right: right}
	err := p.step(state, e)
	if p.state != stateAway && !p.alive {
		p.alive = true
		go p.keep()
	}
	return err
}

func (p *Pen) step(state int, e penEvent) error {
	send := func(s penStep, e penEvent) error {
		e.step = s
		switch s {
		case penDown:
			p.began = time.Now()
		case penUp: // a tap that takes no time at all could be missed
			if d := shortest - time.Since(p.began); d > 0 {
				time.Sleep(d)
			}
		}
		if s == penHover || s == penUp || s == penLeave {
			e.pressure = 0
		}
		p.last = e
		return p.out(e)
	}
	var err error
	switch state {
	case stateDown:
		if p.state != stateDown {
			if p.state == stateAway { // a real pen is always near before it touches
				_ = send(penHover, e)
			}
			p.state = stateDown
			if err = send(penDown, e); errors.Is(err, errRefused) {
				err = p.again(send, e)
			}
		} else {
			e.right = p.last.right // the button can't change halfway
			if err = send(penMove, e); errors.Is(err, errRefused) {
				err = p.again(send, e)
			}
		}
	case stateHover:
		if p.state == stateDown {
			_ = send(penUp, p.last) // still near afterwards
		}
		p.state = stateHover
		err = send(penHover, e)
	default:
		if p.state == stateDown {
			err = send(penUp, p.last)
		}
		if p.state != stateAway {
			err = first(err, send(penLeave, p.last))
		}
		p.state = stateAway
	}
	if errors.Is(err, errRefused) && state != stateDown {
		return nil // nothing was drawn, so nobody has to know
	}
	return err
}

// again starts over when Windows and this program disagree about where the pen is.
func (p *Pen) again(send func(penStep, penEvent) error, e penEvent) error {
	_ = send(penLeave, e)
	_ = send(penHover, e)
	return send(penDown, e)
}

func first(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func (p *Pen) away() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.step(stateAway, penEvent{})
}

func (p *Pen) keep() {
	for {
		time.Sleep(penRepeat)
		p.mu.Lock()
		quiet := time.Since(p.heard)
		if p.state == stateDown && quiet > quietDown || p.state == stateHover && quiet > quietHover {
			_ = p.step(stateAway, penEvent{})
		}
		if p.state == stateAway {
			p.alive = false
			p.mu.Unlock()
			return
		}
		e := p.last
		e.again = true
		if p.state == stateDown {
			e.step = penMove
		}
		_ = p.out(e)
		p.mu.Unlock()
	}
}

// ---- the tablet's connection ----

type fromTablet struct {
	Points [][3]float64    `json:"p"` // x and y from 0 to 1 across the screen, and pressure
	State  int             `json:"s"`
	Right  bool            `json:"r"`
	Key    *int            `json:"key"`
	On     bool            `json:"on"`
	Ring   int             `json:"ring"` // steps turned; clockwise is positive
	Set    json.RawMessage `json:"set"`
	View   *[2]int         `json:"view"` // size of the pictures it wants, or zeros for none
	Got    bool            `json:"got"`  // the last picture is on the glass
	About  json.RawMessage `json:"about"`
}

type drawHub struct {
	mu     sync.Mutex
	stop   context.CancelFunc // ends the session before this one
	owner  *context.CancelFunc
	change chan struct{}   // closed when the settings change
	about  json.RawMessage // what the touchscreen can measure, for the settings page and the log
	count  int
	fault  string
}

func (a *App) drawChanged() {
	a.draw.mu.Lock()
	if a.draw.change != nil {
		close(a.draw.change)
	}
	a.draw.change = make(chan struct{})
	a.draw.mu.Unlock()
}

func (a *App) saveDraw(d DrawSettings) error {
	if err := d.check(); err != nil {
		return err
	}
	if err := a.cfg.update(func(c *Config) { c.Draw = &d }); err != nil {
		return fmt.Errorf("The drawing settings couldn't be saved: %w", err)
	}
	a.drawChanged()
	return nil
}

func (a *App) drawStatus() map[string]any {
	a.draw.mu.Lock()
	defer a.draw.mu.Unlock()
	retried, lost := penCounts()
	return map[string]any{"retried": retried, "lost": lost, "open": a.draw.stop != nil, "strokes": a.draw.count, "fault": a.draw.fault, "touch": a.draw.about}
}

func (a *App) drawFault(err error) {
	a.draw.mu.Lock()
	first := a.draw.fault != err.Error()
	a.draw.fault = err.Error()
	a.draw.mu.Unlock()
	if first {
		log.Printf("drawing: %v", err)
	}
}

func (a *App) drawSocket(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "http://"+r.Host { // browsers allow any website to try this address
		http.Error(w, "refused", http.StatusForbidden)
		return
	}
	c, err := websocket.Accept(w, r, nil) // checks the origin once more
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s := &drawSession{app: a, conn: c, ctx: ctx, held: map[int][]uint16{}}
	s.pen.out = func(e penEvent) error { return injectPen(e, s.now().Mouse) }
	a.draw.mu.Lock()
	if a.draw.stop != nil {
		a.draw.stop()
	}
	mine := &cancel
	a.draw.stop, a.draw.owner = cancel, mine
	if a.draw.change == nil {
		a.draw.change = make(chan struct{})
	}
	a.draw.mu.Unlock()
	log.Print("drawing: open on the tablet")
	defer func() {
		s.letGo()
		a.draw.mu.Lock()
		if a.draw.owner == mine {
			a.draw.stop, a.draw.owner = nil, nil
		}
		retried, lost := penCounts()
		log.Printf("drawing: closed, %d strokes, %d steps sent again, %d lost, touch %s", s.strokes, retried, lost, a.draw.about)
		a.draw.mu.Unlock()
	}()

	s.load()
	go s.tellSettings()
	go s.pictures()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var m fromTablet
		if json.Unmarshal(b, &m) == nil {
			s.handle(m)
		}
	}
}

type drawSession struct {
	app     *App
	conn    *websocket.Conn
	ctx     context.Context
	pen     Pen
	held    map[int][]uint16 // keys that are down; used by the reading goroutine only
	strokes int

	mu     sync.Mutex
	set    DrawSettings
	all    []Screen
	screen Screen
	view   [2]int
	got    bool
	warned time.Time
}

func (s *drawSession) now() DrawSettings { s.mu.Lock(); defer s.mu.Unlock(); return s.set }

func (s *drawSession) load() {
	d, all := s.app.cfg.draw(), screens()
	s.mu.Lock()
	s.set, s.all, s.screen = d, all, pickScreen(all, d.Screen)
	s.mu.Unlock()
}

func (s *drawSession) write(v any) {
	b, _ := json.Marshal(v)
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	_ = s.conn.Write(ctx, websocket.MessageText, b)
}

func (s *drawSession) warn(err error) {
	if err == nil {
		return
	}
	s.app.drawFault(err)
	s.mu.Lock()
	soon := time.Since(s.warned) < 4*time.Second
	if !soon {
		s.warned = time.Now()
	}
	s.mu.Unlock()
	if !soon {
		s.write(map[string]string{"error": err.Error()})
	}
}

// tellSettings sends the settings now and after every change, also when a monitor is added or removed.
func (s *drawSession) tellSettings() {
	last, tick := "", time.NewTicker(2*time.Second)
	defer tick.Stop()
	for {
		s.app.draw.mu.Lock()
		change := s.app.draw.change
		s.app.draw.mu.Unlock()
		s.load()
		s.mu.Lock()
		msg := map[string]any{"settings": s.set, "screens": s.all, "screen": s.screen}
		s.mu.Unlock()
		if b, _ := json.Marshal(msg); string(b) != last {
			last = string(b)
			s.write(msg)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-change:
		case <-tick.C:
		}
	}
}

func (s *drawSession) handle(m fromTablet) {
	switch {
	case m.Points != nil:
		s.mu.Lock()
		sc := s.screen
		s.mu.Unlock()
		for _, p := range m.Points {
			at := func(v float64, from, size int) int {
				return from + int(math.Round(math.Max(0, math.Min(1, v))*float64(size-1)))
			}
			if err := s.pen.to(m.State, at(p[0], sc.X, sc.W), at(p[1], sc.Y, sc.H), p[2], m.Right); err != nil {
				s.warn(err)
				break
			}
		}
	case m.Key != nil:
		s.key(*m.Key, m.On)
	case m.Ring != 0:
		s.warn(s.turn(max(-10, min(10, m.Ring))))
	case m.Set != nil:
		d := s.app.cfg.draw()
		keys := d.Keys
		if json.Unmarshal(m.Set, &d) == nil {
			d.Keys = keys // changed on the PC only
			_ = s.pen.away()
			if err := s.app.saveDraw(d); err != nil {
				s.warn(err)
			}
		}
	case m.View != nil:
		s.mu.Lock()
		s.view, s.got = [2]int{min(1920, max(0, m.View[0])), min(1200, max(0, m.View[1]))}, true
		s.mu.Unlock()
	case m.Got:
		s.mu.Lock()
		s.got = true
		s.mu.Unlock()
	case m.About != nil && len(m.About) < 600:
		s.strokes++
		s.app.draw.mu.Lock()
		s.app.draw.count++
		s.app.draw.about = m.About
		s.app.draw.mu.Unlock()
	}
}

func (s *drawSession) key(n int, on bool) {
	keys := s.now().Keys
	if n < 0 || n >= len(keys) {
		return
	}
	if !on {
		if vk := s.held[n]; vk != nil {
			delete(s.held, n)
			s.warn(holdKeys(vk, false))
		}
		return
	}
	if s.held[n] != nil {
		return
	}
	vk, err := parsePenKey(keys[n].Keys)
	if err != nil || len(vk) == 0 {
		return
	}
	s.held[n] = vk
	s.warn(holdKeys(vk, true))
}

func (s *drawSession) turn(n int) error {
	mode := s.now().Ring
	if mode == "scroll" {
		return turnWheel(-n)
	}
	up, down := []uint16{namedKeys["]"]}, []uint16{namedKeys["["]}
	if mode == "zoom" {
		up, down = []uint16{vkCtrl, namedKeys["="]}, []uint16{vkCtrl, namedKeys["-"]}
	}
	vk := up
	if n < 0 {
		vk, n = down, -n
	}
	for ; n > 0; n-- {
		if err := sendKeys(vk); err != nil {
			return err
		}
	}
	return nil
}

// letGo leaves nothing pressed behind.
func (s *drawSession) letGo() {
	_ = s.pen.away()
	for n, vk := range s.held {
		_ = holdKeys(vk, false)
		delete(s.held, n)
	}
}

// pictures shows the PC's screen under the pen. A new one is sent only when the last has arrived and
// something has changed, so a slow tablet never falls behind.
func (s *drawSession) pictures() {
	var last []byte
	var shot *image.RGBA
	var from Screen
	pause := 100 * time.Millisecond
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(pause):
		}
		s.mu.Lock()
		view, got, sc, on := s.view, s.got, s.screen, s.set.View
		s.mu.Unlock()
		if !on || view[0] < 16 || view[1] < 16 {
			last = nil
			continue
		}
		if !got {
			continue
		}
		start := time.Now()
		img, err := screenShot(sc, view[0], view[1], shot)
		if err != nil {
			s.app.drawFault(err)
			pause = time.Second
			continue
		}
		shot = img
		if sc != from || !bytes.Equal(img.Pix, last) {
			from = sc
			last = append(last[:0], img.Pix...)
			var b bytes.Buffer
			if jpeg.Encode(&b, img, &jpeg.Options{Quality: 72}) == nil {
				s.mu.Lock()
				s.got = false
				s.mu.Unlock()
				ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
				_ = s.conn.Write(ctx, websocket.MessageBinary, b.Bytes())
				cancel()
			}
		}
		// Never use more than about a fifth of one processor core.
		pause = max(80*time.Millisecond, 4*time.Since(start))
	}
}

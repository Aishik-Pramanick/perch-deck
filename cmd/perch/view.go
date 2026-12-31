package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/jpeg"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The PC's screen on the tablet, with touch. The tablet says which monitor and which part of it, gets
// pictures of what changed, and sends its touches back.

type viewHub struct {
	mu     sync.Mutex
	stop   context.CancelFunc
	owner  *context.CancelFunc
	screen string // the monitor shown last
}

type fromView struct {
	Screen *string      `json:"screen"`
	Size   *[2]int      `json:"size"` // of the picture
	Area   *[4]float64  `json:"area"` // the part of the monitor in it, from 0 to 1
	Gen    int          `json:"gen"`  // counts the size and area changes
	Got    bool         `json:"got"`
	Touch  [][4]float64 `json:"t"` // finger, 0 down 1 move 2 up, x and y from 0 to 1 across the monitor
}

type viewSession struct {
	app     *App
	conn    *websocket.Conn
	ctx     context.Context
	fingers Fingers
	wake    chan struct{}

	mu      sync.Mutex
	all     []Screen
	screen  Screen
	size    [2]int
	area    [4]float64
	gen     int
	flying  int // pictures on their way
	touched time.Time
	warned  time.Time

	// for the log
	began                  time.Time
	sent, bytes            int
	shotTime, packTime     time.Duration
	shots                  int
	downs                  int
	slowest, wait, waitMax time.Duration
	flownAt                []time.Time
}

func (a *App) viewSocket(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "http://"+r.Host { // browsers allow any website to try this address
		http.Error(w, "refused", http.StatusForbidden)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &viewSession{app: a, conn: c, ctx: ctx, wake: make(chan struct{}, 1), area: [4]float64{0, 0, 1, 1}, began: time.Now()}
	s.fingers.out = injectTouch
	mine := &cancel
	a.view.mu.Lock()
	if a.view.stop != nil {
		a.view.stop()
	}
	a.view.stop, a.view.owner = cancel, mine
	a.view.mu.Unlock()
	defer func() {
		s.fingers.lift()
		a.view.mu.Lock()
		if a.view.owner == mine {
			a.view.stop, a.view.owner = nil, nil
		}
		a.view.mu.Unlock()
		s.report()
	}()
	s.find()
	go s.watchScreens()
	go s.pictures()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var m fromView
		if json.Unmarshal(b, &m) == nil {
			s.handle(m)
		}
	}
}

func (s *viewSession) report() {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, k := time.Duration(max(1, s.shots)), time.Duration(max(1, s.sent))
	log.Printf("screen view: %s for %.0f s, %d touches, %d pictures sent, %d kB each, %d looks of %d ms, packing %d ms, on the tablet after %d ms (longest %d ms)",
		s.screen.Name, time.Since(s.began).Seconds(), s.downs, s.sent, s.bytes/max(1, s.sent)/1000, s.shots,
		(s.shotTime / n).Milliseconds(), (s.packTime / k).Milliseconds(), (s.wait / k).Milliseconds(), s.waitMax.Milliseconds())
}

func (s *viewSession) find() {
	all := screens()
	s.app.view.mu.Lock()
	id := s.app.view.screen
	s.app.view.mu.Unlock()
	s.mu.Lock()
	s.all, s.screen = all, pickScreen(all, id)
	s.mu.Unlock()
}

func (s *viewSession) nudge() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// watchScreens tells the tablet about the monitors, now and when one is added or removed.
func (s *viewSession) watchScreens() {
	last := ""
	for {
		s.find()
		s.mu.Lock()
		b, _ := json.Marshal(map[string]any{"screens": s.all, "screen": s.screen})
		s.mu.Unlock()
		if string(b) != last {
			last = string(b)
			s.write(websocket.MessageText, b)
			s.nudge()
		}
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *viewSession) write(kind websocket.MessageType, b []byte) {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()
	_ = s.conn.Write(ctx, kind, b)
}

func (s *viewSession) warn(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	soon := time.Since(s.warned) < 4*time.Second
	if !soon {
		s.warned = time.Now()
	}
	s.mu.Unlock()
	if !soon {
		log.Printf("screen view: %v", err)
		b, _ := json.Marshal(map[string]string{"error": err.Error()})
		s.write(websocket.MessageText, b)
	}
}

func unit(v float64) float64 {
	if !(v >= 0) { // also what isn't a number
		return 0
	}
	return math.Min(1, v)
}

func (s *viewSession) handle(m fromView) {
	switch {
	case m.Touch != nil:
		s.mu.Lock()
		sc := s.screen
		s.touched = time.Now()
		s.mu.Unlock()
		var moves []spot
		for _, t := range m.Touch[:min(len(m.Touch), 20)] {
			at := spot{int(t[0]), sc.X + int(math.Round(unit(t[2])*float64(sc.W-1))), sc.Y + int(math.Round(unit(t[3])*float64(sc.H-1)))}
			switch t[1] {
			case 0:
				s.mu.Lock()
				s.downs++
				s.mu.Unlock()
				s.warn(s.fingers.down(at.id, at.x, at.y))
			case 1:
				moves = append(moves, at)
			case 2:
				_ = s.fingers.move([]spot{at})
				s.warn(s.fingers.up(at.id))
			}
		}
		if moves != nil {
			s.warn(s.fingers.move(moves))
		}
		s.nudge()
	case m.Screen != nil:
		s.fingers.lift()
		s.app.view.mu.Lock()
		s.app.view.screen = *m.Screen
		s.app.view.mu.Unlock()
		s.find()
		s.mu.Lock()
		s.touched = time.Now()
		b, _ := json.Marshal(map[string]any{"screens": s.all, "screen": s.screen})
		s.mu.Unlock()
		s.write(websocket.MessageText, b)
		s.nudge()
	case m.Size != nil && m.Area != nil:
		s.mu.Lock()
		s.size = [2]int{min(1920, max(0, m.Size[0])), min(1200, max(0, m.Size[1]))}
		a := *m.Area
		w, h := math.Max(.1, unit(a[2])), math.Max(.1, unit(a[3]))
		s.area = [4]float64{math.Min(unit(a[0]), 1-w), math.Min(unit(a[1]), 1-h), w, h}
		s.gen, s.touched = m.Gen, time.Now()
		s.mu.Unlock()
		s.nudge()
	case m.Got:
		s.mu.Lock()
		if s.flying > 0 {
			s.flying--
			d := time.Since(s.flownAt[0])
			s.flownAt = s.flownAt[1:]
			s.wait += d
			s.waitMax = max(s.waitMax, d)
		}
		s.mu.Unlock()
		s.nudge()
	}
}

const (
	liveGap   = 33 * time.Millisecond  // between looks while something happens
	restGap   = 120 * time.Millisecond // and while nothing does
	liveFor   = 1500 * time.Millisecond
	clearAt   = 260 * time.Millisecond // quiet for this long: send it once more, sharper
	maxFlying = 2
)

// pictures looks at the monitor and sends the part that changed. At most two pictures are on their way, so
// a slow tablet never falls behind.
func (s *viewSession) pictures() {
	var shot *image.RGBA
	var last []byte
	var from Screen
	var gen int
	var changed, looked time.Time
	rough := false
	for {
		gap := restGap
		s.mu.Lock()
		if time.Since(changed) < liveFor || time.Since(s.touched) < liveFor {
			gap = liveGap
		}
		s.mu.Unlock()
		for wait := gap - time.Since(looked); wait > 0; wait = gap - time.Since(looked) {
			select {
			case <-s.ctx.Done():
				return
			case <-time.After(wait):
			case <-s.wake:
				gap = liveGap
			}
		}
		s.mu.Lock()
		size, area, now, sc, flying := s.size, s.area, s.gen, s.screen, s.flying
		s.mu.Unlock()
		looked = time.Now()
		if size[0] < 16 || size[1] < 16 {
			continue
		}
		if flying >= maxFlying {
			select {
			case <-s.ctx.Done():
				return
			case <-s.wake:
			case <-time.After(time.Second):
			}
			continue
		}
		part := Screen{X: sc.X + int(area[0]*float64(sc.W)+.5), Y: sc.Y + int(area[1]*float64(sc.H)+.5), W: int(area[2]*float64(sc.W) + .5), H: int(area[3]*float64(sc.H) + .5)}
		img, err := screenShot(part, size[0], size[1], shot)
		if err != nil {
			s.warn(err)
			looked = time.Now().Add(time.Second)
			continue
		}
		s.mu.Lock()
		s.shots++
		s.shotTime += time.Since(looked)
		s.mu.Unlock()
		shot = img
		box := img.Rect
		if part == from && now == gen && len(last) == len(img.Pix) {
			box = changedBox(img, last)
		}
		from, gen = part, now
		quality := 68
		if box.Empty() {
			if !rough || time.Since(changed) < clearAt {
				continue
			}
			box, quality, rough = img.Rect, 90, false
		} else {
			changed, rough = time.Now(), true
		}
		last = append(last[:0], img.Pix...)
		start := time.Now()
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, [5]uint16{uint16(now), uint16(box.Min.X), uint16(box.Min.Y), uint16(box.Dx()), uint16(box.Dy())})
		if jpeg.Encode(&b, img.SubImage(box), &jpeg.Options{Quality: quality}) != nil {
			continue
		}
		s.mu.Lock()
		s.packTime += time.Since(start)
		s.sent++
		s.bytes += b.Len()
		s.flying++
		s.flownAt = append(s.flownAt, time.Now())
		s.mu.Unlock()
		s.write(websocket.MessageBinary, b.Bytes())
	}
}

// changedBox is the smallest rectangle around all differences, on the 16-pixel grid that JPEG works with.
func changedBox(img *image.RGBA, last []byte) image.Rectangle {
	w, h, row := img.Rect.Dx(), img.Rect.Dy(), img.Stride
	top, bottom, left, right := -1, 0, w, 0
	for y := 0; y < h; y++ {
		a, b := img.Pix[y*row:y*row+w*4], last[y*row:y*row+w*4]
		if bytes.Equal(a, b) {
			continue
		}
		if top < 0 {
			top = y
		}
		bottom = y + 1
		const step = 16 * 4
		for x := 0; x < left*4; x += step {
			if e := min(x+step, len(a)); !bytes.Equal(a[x:e], b[x:e]) {
				left = x / 4
				break
			}
		}
		for x := (len(a) - 1) / step * step; x >= right*4; x -= step {
			if e := min(x+step, len(a)); !bytes.Equal(a[x:e], b[x:e]) {
				right = e / 4
				break
			}
		}
	}
	if top < 0 {
		return image.Rectangle{}
	}
	return image.Rect(left, top/16*16, right, min(h, (bottom+15)/16*16))
}

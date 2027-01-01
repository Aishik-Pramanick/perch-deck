package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The tablet's camera and microphone as those of this PC. They run while an app here uses them, and no longer.
//
// Windows loads camera/perchcam.c when an app opens "Perch Camera". That asks for pictures through a named pipe,
// Perch tells the tablet, and the tablet's app sends them over GET /camera/line. The microphone goes the same way:
// when an app records from the virtual cable, the tablet sends its sound over GET /mic/line.

const (
	camW, camH = 1280, 720
	camBytes   = camW * camH * 3 / 2 // NV12
	camLinger  = 1200 * time.Millisecond
	micRate    = 48000
	micBlock   = micRate / 100 // samples in 10 ms
)

type Eye struct {
	feed Feed

	mu               sync.Mutex
	users            map[int]string // who looks, by the number of the open camera
	hears            string         // who listens
	next             int
	stopCam, stopMic bool     // stopped on the tablet, until nobody wants it any more
	line             net.Conn // the tablet's camera
	ear              net.Conn // and microphone
	pic              camPicture
	news             chan struct{} // closed at each picture
	flat             []byte        // the newest picture as NV12
	flatOf           uint64        // which one that is
	sound            chan []int16
	bad              string // what the tablet says is wrong
	told             time.Time
	camErr           string // why Windows has no Perch Camera
	loud             float64
}

type camPicture struct {
	jpg  []byte
	turn int // in degrees, clockwise
	n    uint64
}

type eyeNews struct {
	Cam string `json:"cam"` // front, back or nothing
	Mic bool   `json:"mic"`
	Who string `json:"who,omitempty"` // the app that looks or listens
	Off bool   `json:"off,omitempty"` // stopped here on the tablet
}

func side(s string) string {
	if s == "back" {
		return s
	}
	return "front"
}

// tellEye lets the tablet know what has to run.
func (a *App) tellEye() {
	e, c := &a.eye, a.cfg.get()
	shut := pcLocked()
	e.mu.Lock()
	var m eyeNews
	for _, who := range e.users {
		if m.Who == "" || who != ownPreview {
			m.Who = who
		}
	}
	if len(e.users) == 0 {
		e.stopCam = false
	}
	if e.hears == "" {
		e.stopMic = false
	}
	if len(e.users) > 0 && !e.stopCam && !shut {
		m.Cam = side(c.CameraSide)
	}
	if m.Mic = e.hears != "" && !e.stopMic && !shut; m.Mic || m.Who == "" {
		m.Who = or(e.hears, m.Who)
	}
	m.Off = e.stopCam || e.stopMic
	if m.Cam == "" && e.line != nil {
		e.line.Close()
	}
	if !m.Mic && e.ear != nil {
		e.ear.Close()
	}
	e.mu.Unlock()
	b, _ := json.Marshal(m)
	e.feed.send(b)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

const ownPreview = "Perch"

// look starts the camera for somebody until end is called.
func (a *App) lookThrough(who string) (end func()) {
	e := &a.eye
	e.mu.Lock()
	if e.users == nil {
		e.users = map[int]string{}
	}
	e.next++
	n := e.next
	e.users[n] = who
	e.mu.Unlock()
	log.Printf("camera: %s looks", who)
	a.tellEye()
	return func() {
		log.Printf("camera: %s has closed it", who)
		time.AfterFunc(camLinger, func() { // apps often open it again at once, in another form
			e.mu.Lock()
			delete(e.users, n)
			e.mu.Unlock()
			a.tellEye()
		})
	}
}

// after waits for a picture that is newer than n.
func (e *Eye) after(ctx context.Context, n uint64) (camPicture, bool) {
	for {
		e.mu.Lock()
		p := e.pic
		if e.news == nil {
			e.news = make(chan struct{})
		}
		news := e.news
		e.mu.Unlock()
		if p.n > n && p.jpg != nil {
			return p, true
		}
		select {
		case <-ctx.Done():
			return camPicture{}, false
		case <-news:
		}
	}
}

func (e *Eye) show(jpg []byte, turn int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pic = camPicture{jpg, turn, e.pic.n + 1}
	if e.news != nil {
		close(e.news)
		e.news = nil
	}
}

// flatten makes the picture ready for Windows. Several apps share one.
func (e *Eye) flatten(p camPicture) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.flatOf == p.n && e.flat != nil {
		return e.flat, nil
	}
	img, err := jpeg.Decode(bytes.NewReader(p.jpg))
	if err != nil {
		return nil, err
	}
	y, ok := img.(*image.YCbCr)
	if !ok {
		return nil, fmt.Errorf("a picture of the kind %T", img)
	}
	e.flat, e.flatOf = make([]byte, camBytes), p.n // a new one: somebody may still be sending the last
	nv12(e.flat, y, p.turn)
	return e.flat, nil
}

// nv12 brings a picture into the size and the form that Windows gets, upright and with black beside it if it is
// too narrow.
func nv12(out []byte, in *image.YCbCr, turn int) {
	b := in.Bounds()
	w, h := b.Dx(), b.Dy()
	uv := out[camW*camH:]
	if turn == 0 && w == camW && h == camH && in.SubsampleRatio == image.YCbCrSubsampleRatio420 {
		for y := range camH {
			copy(out[y*camW:(y+1)*camW], in.Y[y*in.YStride:])
		}
		for y := range camH / 2 {
			cb, cr, to := in.Cb[y*in.CStride:][:camW/2], in.Cr[y*in.CStride:][:camW/2], uv[y*camW:][:camW]
			for x := range cb {
				to[2*x], to[2*x+1] = cb[x], cr[x]
			}
		}
		return
	}
	for i := range out {
		if out[i] = 16; i >= camW*camH {
			out[i] = 128
		}
	}
	tw, th := w, h // as it is seen
	if turn%180 != 0 {
		tw, th = h, w
	}
	scale := min(float64(camW)/float64(tw), float64(camH)/float64(th))
	pw, ph := min(camW, int(float64(tw)*scale+.5))&^1, min(camH, int(float64(th)*scale+.5))&^1
	x0, y0 := (camW-pw)/2&^1, (camH-ph)/2&^1
	at := func(x, y int) (int, int) { // where a point of the window is in the picture
		u, v := min(tw-1, (2*x+1)*tw/(2*pw)), min(th-1, (2*y+1)*th/(2*ph))
		switch turn {
		case 90:
			return v, h - 1 - u
		case 180:
			return w - 1 - u, h - 1 - v
		case 270:
			return w - 1 - v, u
		}
		return u, v
	}
	for y := range ph {
		row := out[(y0+y)*camW+x0:]
		for x := range pw {
			u, v := at(x, y)
			row[x] = in.Y[v*in.YStride+u]
		}
	}
	for y := 0; y < ph; y += 2 {
		row := uv[(y0+y)/2*camW+x0:]
		for x := 0; x < pw; x += 2 {
			u, v := at(x, y)
			i := in.COffset(b.Min.X+u, b.Min.Y+v)
			row[x], row[x+1] = in.Cb[i], in.Cr[i]
		}
	}
}

// ---- what the tablet sends ----

// takeLine turns a request of the tablet's app into a plain line.
func takeLine(w http.ResponseWriter, r *http.Request) (net.Conn, *bufio.Reader) {
	if r.Header.Get("X-PC-Deck") == "" { // no website can send this
		http.Error(w, "refused", http.StatusForbidden)
		return nil, nil
	}
	c, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "refused", http.StatusInternalServerError)
		return nil, nil
	}
	_ = c.SetDeadline(time.Time{})
	if _, err := io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: perch\r\n\r\n"); err != nil {
		c.Close()
		return nil, nil
	}
	return c, rw.Reader
}

// The camera's packets: a kind, two bytes for how it has to be turned, four for the length, and what it says.
// J is a picture, E is an error, L is for the log.
func (a *App) cameraLine(w http.ResponseWriter, r *http.Request) {
	c, in := takeLine(w, r)
	if c == nil {
		return
	}
	defer c.Close()
	e := &a.eye
	e.mu.Lock()
	if e.line != nil {
		e.line.Close()
	}
	e.line, e.bad = c, ""
	e.mu.Unlock()
	a.tellEye() // it may have come too late
	began, n, size := time.Now(), 0, 0
	defer func() {
		e.mu.Lock()
		if e.line == c {
			e.line = nil
		}
		e.mu.Unlock()
		if s := time.Since(began).Seconds(); n > 0 {
			log.Printf("camera: %.0f s, %.1f pictures a second of %d KB", s, float64(n)/s, size/n/1000)
		}
	}()
	for {
		_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
		var h struct {
			Kind uint8
			Turn uint16
			Size uint32
		}
		if binary.Read(in, binary.BigEndian, &h) != nil || h.Size > 4<<20 {
			return
		}
		b := make([]byte, h.Size)
		if _, err := io.ReadFull(in, b); err != nil {
			return
		}
		switch h.Kind {
		case 'J':
			if n++; n == 1 {
				log.Printf("camera: the first picture after %d ms", time.Since(began).Milliseconds())
			}
			size += len(b)
			e.show(b, int(h.Turn)%360/90*90)
		case 'E':
			a.eyeTrouble(string(b))
		case 'L':
			log.Printf("camera: %.200s", oneLine(string(b)))
		}
	}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// eyeTrouble hears from the tablet why it can't.
func (a *App) eyeTrouble(s string) {
	s = oneLine(s)
	log.Printf("camera or microphone on the tablet: %.200s", s)
	if strings.Contains(s, "permission") {
		if err := a.link.allowEye(); err != nil {
			log.Printf("camera: %v", err)
		}
	}
	a.eye.mu.Lock()
	a.eye.bad, a.eye.told = s, time.Now()
	a.eye.mu.Unlock()
}

// The microphone sends nothing but samples: 48000 in a second, 16 bits, one channel, low byte first.
func (a *App) micLine(w http.ResponseWriter, r *http.Request) {
	c, in := takeLine(w, r)
	if c == nil {
		return
	}
	defer c.Close()
	e := &a.eye
	e.mu.Lock()
	if e.ear != nil {
		e.ear.Close()
	}
	e.ear = c
	e.mu.Unlock()
	a.tellEye()
	log.Print("microphone: the tablet listens")
	defer func() {
		e.mu.Lock()
		if e.ear == c {
			e.ear, e.loud = nil, 0
		}
		e.mu.Unlock()
		log.Print("microphone: the tablet has stopped listening")
	}()
	b := make([]byte, 2*micBlock)
	for {
		_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
		if _, err := io.ReadFull(in, b); err != nil {
			return
		}
		s := make([]int16, micBlock)
		peak := 0
		for i := range s {
			s[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
			peak = max(peak, int(s[i]), -int(s[i]))
		}
		e.mu.Lock()
		e.loud = max(float64(peak)/32768, e.loud*.93)
		out := e.sound
		e.mu.Unlock()
		if out == nil {
			continue
		}
		select {
		case out <- s:
		default: // the newest counts
			select {
			case <-out:
			default:
			}
			select {
			case out <- s:
			default:
			}
		}
	}
}

// ---- for the settings and the tablet's screen ----

type eyeView struct {
	On     bool    `json:"on"`
	Side   string  `json:"side"`
	Can    string  `json:"can"` // why the camera can't, or nothing
	Bad    string  `json:"bad"`
	Who    string  `json:"who"`
	Mic    bool    `json:"mic"`
	Cable  string  `json:"cable"` // what to choose in an app, or nothing without a virtual cable
	Hears  string  `json:"hears"`
	Loud   float64 `json:"loud"`
	Runs   bool    `json:"runs"`
	Listen bool    `json:"listens"`
}

func (a *App) eyeView() eyeView {
	c, e := a.cfg.get(), &a.eye
	v := eyeView{On: c.Camera, Side: side(c.CameraSide), Mic: c.Mic, Cable: micCable()}
	e.mu.Lock()
	defer e.mu.Unlock()
	v.Can, v.Hears, v.Loud, v.Runs, v.Listen = e.camErr, e.hears, e.loud, e.line != nil && e.pic.n > 0, e.ear != nil
	for _, who := range e.users {
		if who != ownPreview {
			v.Who = who
		}
	}
	if time.Since(e.told) < 20*time.Second {
		v.Bad = e.bad
	}
	return v
}

func (a *App) eyeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /camera/line", a.cameraLine)
	mux.HandleFunc("GET /mic/line", a.micLine)
	mux.HandleFunc("GET /mic/trouble", func(w http.ResponseWriter, r *http.Request) {
		if c, in := takeLine(w, r); c != nil {
			defer c.Close()
			_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
			b := make([]byte, 400)
			if n, _ := io.ReadAtLeast(in, b, 8); n > 7 { // a packet as from the camera
				a.eyeTrouble(string(b[7:n]))
			}
		}
	})
	mux.HandleFunc("POST /camera/{do}", func(w http.ResponseWriter, r *http.Request) { // from the island
		e := &a.eye
		switch r.PathValue("do") {
		case "stop":
			e.mu.Lock()
			e.stopCam, e.stopMic = len(e.users) > 0, e.hears != ""
			e.mu.Unlock()
		case "go":
			e.mu.Lock()
			e.stopCam, e.stopMic = false, false
			e.mu.Unlock()
		case "flip":
			to := map[string]string{"front": "back", "back": "front"}[side(a.cfg.get().CameraSide)]
			if err := a.cfg.update(func(c *Config) { c.CameraSide = to }); err != nil {
				fail(w, 500, err)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		a.tellEye()
		reply(w, map[string]bool{"ok": true})
	})
}

func (a *App) eyeSettings(mux *http.ServeMux) {
	mux.HandleFunc("GET /camera", func(w http.ResponseWriter, r *http.Request) { reply(w, a.eyeView()) })
	mux.HandleFunc("POST /camera", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On, Mic *bool
			Side    *string
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in) != nil {
			fail(w, 400, errors.New("That can’t be chosen."))
			return
		}
		if in.On != nil && *in.On {
			if err := a.addCamera(); err != nil {
				fail(w, 409, err)
				return
			}
		}
		if in.On != nil && *in.On || in.Mic != nil && *in.Mic {
			if err := a.link.allowEye(); err != nil {
				log.Printf("camera: %v", err) // the tablet asks by itself then
			}
		}
		if err := a.cfg.update(func(c *Config) {
			if in.On != nil {
				c.Camera = *in.On
			}
			if in.Mic != nil {
				c.Mic = *in.Mic
			}
			if in.Side != nil {
				c.CameraSide = side(*in.Side)
			}
		}); err != nil {
			fail(w, 500, err)
			return
		}
		if in.On != nil && !*in.On {
			a.dropCamera()
		}
		a.tellEye()
		reply(w, a.eyeView())
	})
	mux.HandleFunc("GET /camera/live", func(w http.ResponseWriter, r *http.Request) { // the picture in the settings
		defer a.lookThrough(ownPreview)()
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=perch")
		w.Header().Set("Cache-Control", "no-store")
		c := http.NewResponseController(w)
		a.eye.mu.Lock()
		n := a.eye.pic.n
		a.eye.mu.Unlock()
		for {
			p, ok := a.eye.after(r.Context(), n)
			if !ok {
				return
			}
			n = p.n
			b := p.jpg
			if p.turn != 0 {
				if b = upright(p); b == nil {
					continue
				}
			}
			_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := fmt.Fprintf(w, "--perch\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n%s\r\n", len(b), b); err != nil || c.Flush() != nil {
				return
			}
		}
	})
}

// upright turns a picture for the settings window.
func upright(p camPicture) []byte {
	img, err := jpeg.Decode(bytes.NewReader(p.jpg))
	in, ok := img.(*image.YCbCr)
	if err != nil || !ok {
		return nil
	}
	flat := make([]byte, camBytes)
	nv12(flat, in, p.turn)
	out := image.NewYCbCr(image.Rect(0, 0, camW, camH), image.YCbCrSubsampleRatio420)
	copy(out.Y, flat[:camW*camH])
	for i := range out.Cb {
		out.Cb[i], out.Cr[i] = flat[camW*camH+2*i], flat[camW*camH+2*i+1]
	}
	var b bytes.Buffer
	if jpeg.Encode(&b, out, &jpeg.Options{Quality: 80}) != nil {
		return nil
	}
	return b.Bytes()
}

// startEye brings back what was on the last time.
func (a *App) startEye() {
	if a.cfg.get().Camera {
		if cameraReady() {
			_ = a.startCamera()
		} else {
			a.eye.mu.Lock()
			a.eye.camErr = "The camera has an update. Press Update at the top."
			a.eye.mu.Unlock()
		}
	}
	go a.watchMic()
	a.tellEye()
}

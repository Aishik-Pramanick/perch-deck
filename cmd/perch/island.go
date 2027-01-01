package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

func hypot(x, y float64) float64 { return math.Sqrt(x*x + y*y) }

// The island at the top of the tablet: what is playing, notifications and a timer.

type islandNote struct {
	ID    uint32 `json:"id"`
	App   string `json:"app"`
	Icon  string `json:"icon"` // the code of its icon
	Title string `json:"title"`
	Text  string `json:"text"`
	At    int64  `json:"at"`
	Seq   int    `json:"seq"` // new ones count up; 0 was there before
}

type islandTimer struct {
	Total int64 `json:"total"` // milliseconds
	Left  int64 `json:"left"`  // as of now
	Runs  bool  `json:"runs"`
	Done  bool  `json:"done"`
}

type Island struct {
	mu     sync.Mutex
	feed   Feed
	media  *peekMedia
	notes  []islandNote // newest first
	seq    int
	access string
	ids    map[string]string // what Windows starts an app by, by its code
	arts   map[string]artwork
	order  []string // covers, oldest first
	orders io.WriteCloser
	saidOf map[string]bool
	own    string      // the title of the notification Perch showed last
	locked func() bool // while it says yes, nothing private leaves the PC

	total time.Duration
	ends  time.Time     // while the timer runs
	left  time.Duration // while it is paused
	done  bool
	alarm *time.Timer
}

type artwork struct {
	jpg   []byte
	color string
}

type IslandSettings struct {
	NoMedia bool `json:"noMedia,omitempty"`
	NoNotes bool `json:"noNotes,omitempty"`
	NoText  bool `json:"noText,omitempty"` // only say which app it was
}

func (i *Island) shut() bool { return i.locked != nil && i.locked() }

func (i *Island) tell(hide IslandSettings) {
	shut := i.shut()
	if shut {
		hide.NoMedia, hide.NoNotes = true, true
	}
	i.mu.Lock()
	type media struct {
		peekMedia
		Icon  string `json:"icon"`
		Color string `json:"color"`
	}
	msg := struct {
		Media *media       `json:"media"`
		Notes []islandNote `json:"notes"`
		Timer *islandTimer `json:"timer"`
		Now   int64        `json:"now"`
		Shut  bool         `json:"shut,omitempty"`
	}{Notes: []islandNote{}, Now: time.Now().UnixMilli(), Shut: shut}
	if i.media != nil && !hide.NoMedia {
		msg.Media = &media{*i.media, i.code(i.media.App), i.arts[i.media.Art].color}
		if _, ok := i.arts[i.media.Art]; !ok {
			msg.Media.Art = ""
		}
		msg.Media.App = ""
	}
	if !hide.NoNotes {
		for _, n := range i.notes[:min(len(i.notes), 6)] {
			if hide.NoText {
				n.Title, n.Text = "New notification", ""
			}
			msg.Notes = append(msg.Notes, n)
		}
	}
	if i.total > 0 {
		t := &islandTimer{Total: i.total.Milliseconds(), Left: i.left.Milliseconds(), Done: i.done}
		if !i.ends.IsZero() {
			t.Runs, t.Left = true, max(0, time.Until(i.ends).Milliseconds())
		}
		msg.Timer = t
	}
	i.mu.Unlock()
	b, _ := json.Marshal(msg)
	i.feed.send(b)
}

// code gives an app a short name for the tablet. Call it with the lock held.
func (i *Island) code(id string) string {
	if id == "" {
		return ""
	}
	if i.ids == nil {
		i.ids = map[string]string{}
	}
	c := appCode("shell:AppsFolder\\" + id)
	i.ids[c] = "shell:AppsFolder\\" + id
	return c
}

func (i *Island) send(o peekOrder) error {
	i.mu.Lock()
	w := i.orders
	i.mu.Unlock()
	if w == nil {
		return fmt.Errorf("Windows isn’t telling Perch what plays right now.")
	}
	_, err := w.Write(o.line())
	return err
}

// hear takes in one line from the helper, and reports whether the tablet has to know.
func (i *Island) hear(l peekLine) bool {
	shut := l.Note != nil && i.shut()
	i.mu.Lock()
	defer i.mu.Unlock()
	switch {
	case l.Media != nil:
		m := *l.Media
		i.media = &m
	case l.Quiet:
		i.media = nil
	case l.Art != "":
		if i.arts == nil {
			i.arts = map[string]artwork{}
		}
		if _, ok := i.arts[l.Art]; ok {
			return true
		}
		a, err := makeArt(l.Data)
		if err != nil {
			log.Printf("cover picture: %v", err)
			return false
		}
		i.arts[l.Art] = a
		if i.order = append(i.order, l.Art); len(i.order) > 24 {
			delete(i.arts, i.order[0])
			i.order = i.order[1:]
		}
	case l.Note != nil:
		n := islandNote{ID: l.Note.ID, App: l.Note.App, Icon: i.code(l.Note.AppID), Title: l.Note.Title, Text: l.Note.Text, At: l.Note.At}
		if l.Note.AppID == ownApp || l.Note.AppID == "" && i.own != "" && n.Title == i.own { // Perch's own
			n.App, n.Icon = "Perch", "/static/perch.png"
			i.ids[n.Icon] = "http://" + settingsAddr + "/"
		}
		if n.App == "" {
			n.App = "Windows"
		}
		if !l.Note.Old && !shut { // what came while the PC was locked waits in the list, without popping up
			i.seq++
			n.Seq = i.seq
		}
		at := 0
		for at < len(i.notes) && i.notes[at].At > n.At {
			at++
		}
		i.notes = append(i.notes[:at], append([]islandNote{n}, i.notes[at:]...)...)
		if len(i.notes) > 30 {
			i.notes = i.notes[:30]
		}
	case l.Gone != nil:
		for _, id := range l.Gone {
			i.forget(id)
		}
	case l.Access != "":
		if i.access != l.Access {
			log.Printf("notifications: %s", l.Access)
		}
		i.access = l.Access
	case l.Log != "":
		if i.saidOf == nil {
			i.saidOf = map[string]bool{}
		}
		if !i.saidOf[l.Log] && len(i.saidOf) < 40 {
			i.saidOf[l.Log] = true
			log.Printf("helper: %s", l.Log)
		}
		return false
	}
	return true
}

// notify shows a Windows notification from Perch, and so also one on the tablet.
func (a *App) notify(title, text string) error {
	i := &a.island
	i.mu.Lock()
	i.own = title
	if i.ids == nil {
		i.ids = map[string]string{}
	}
	i.mu.Unlock()
	if err := i.send(peekOrder{Do: "toast", Title: title, Text: text}); err != nil {
		return fmt.Errorf("That works while the tablet is connected and shows the deck.")
	}
	log.Print("own notification: handed to Windows")
	return nil
}

func (i *Island) forget(id uint32) {
	for k := range i.notes {
		if i.notes[k].ID == id {
			i.notes = append(i.notes[:k], i.notes[k+1:]...)
			return
		}
	}
}

// makeArt cuts a cover to a small square and finds a colour that stands for it.
func makeArt(b []byte) (artwork, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return artwork{}, err
	}
	r := img.Bounds()
	if n := min(r.Dx(), r.Dy()); r.Dx() != r.Dy() {
		x, y := r.Min.X+(r.Dx()-n)/2, r.Min.Y+(r.Dy()-n)/2
		if s, ok := img.(interface {
			SubImage(image.Rectangle) image.Image
		}); ok {
			img = s.SubImage(image.Rect(x, y, x+n, y+n))
		}
	}
	sq := resize(img, 112, 112)
	// The strongest colour, not the average, which is grey for most pictures.
	var sum [12][3]float64
	var weight [12]float64
	for p := 0; p < len(sq.Pix); p += 16 {
		R, G, B := float64(sq.Pix[p])/255, float64(sq.Pix[p+1])/255, float64(sq.Pix[p+2])/255
		hi, lo := max(R, G, B), min(R, G, B)
		if hi < .15 || hi-lo < .08 {
			continue
		}
		var h float64
		switch hi {
		case R:
			h = math.Mod((G-B)/(hi-lo)+6, 6)
		case G:
			h = (B-R)/(hi-lo) + 2
		default:
			h = (R-G)/(hi-lo) + 4
		}
		k, w := int(h*2)%12, (hi-lo)*hi
		weight[k] += w
		sum[k][0], sum[k][1], sum[k][2] = sum[k][0]+R*w, sum[k][1]+G*w, sum[k][2]+B*w
	}
	c, top := [3]float64{.85, .87, .9}, 0
	for k := range weight {
		if weight[k] > weight[top] {
			top = k
		}
	}
	if w := weight[top]; w > 4 {
		c = [3]float64{sum[top][0] / w, sum[top][1] / w, sum[top][2] / w}
		k := .95 / max(c[0], c[1], c[2]) // on black it has to be bright
		for n := range c {
			c[n] = min(1, c[n]*k*.8+.2)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, sq, &jpeg.Options{Quality: 86}); err != nil {
		return artwork{}, err
	}
	return artwork{out.Bytes(), fmt.Sprintf("#%02x%02x%02x", int(c[0]*255), int(c[1]*255), int(c[2]*255))}, nil
}

// sharing says whether Windows lets Perch see notifications.
func (i *Island) sharing() string { i.mu.Lock(); defer i.mu.Unlock(); return i.access }

// followIsland keeps the helper running while a tablet is watching.
func (a *App) followIsland() {
	go a.watchLock()
	fails := 0
	for {
		for a.stats.watchers() == 0 || fails > 5 {
			time.Sleep(time.Second)
		}
		began := time.Now()
		in, out, stop, err := startPeek()
		if err != nil {
			log.Printf("island: %v", err)
			fails++
			time.Sleep(20 * time.Second)
			continue
		}
		a.island.mu.Lock()
		a.island.orders = in
		a.island.mu.Unlock()
		a.islandWants()
		gone := make(chan struct{})
		go func() { // nobody watching for a while: no need to ask Windows anything
			empty := time.Now()
			for {
				select {
				case <-gone:
					return
				case <-time.After(time.Second):
				}
				if a.stats.watchers() > 0 {
					empty = time.Now()
				} else if time.Since(empty) > 30*time.Second {
					stop()
					return
				}
			}
		}()
		r := bufio.NewReaderSize(out, 1<<20)
		for {
			b, err := r.ReadBytes('\n')
			if err != nil {
				break
			}
			var l peekLine
			if json.Unmarshal(b, &l) == nil && a.island.hear(l) {
				a.island.tell(a.cfg.get().Island)
			}
		}
		close(gone)
		stop()
		a.island.mu.Lock()
		a.island.orders, a.island.media, a.island.notes = nil, nil, nil
		a.island.mu.Unlock()
		a.island.tell(a.cfg.get().Island)
		if time.Since(began) < 20*time.Second {
			fails++
			if fails == 6 {
				log.Print("island: the helper keeps stopping, so media and notifications stay off until Perch starts again")
			}
			time.Sleep(3 * time.Second)
		} else {
			fails = 0
		}
	}
}

// watchLock takes everything private off the tablet the moment the PC is locked, and gives it back afterwards.
func (a *App) watchLock() {
	was := false
	for {
		time.Sleep(250 * time.Millisecond)
		if now := a.island.shut(); now != was {
			was = now
			a.island.tell(a.cfg.get().Island)
			a.tellEye()
		}
	}
}

func (a *App) islandWants() {
	s := a.cfg.get().Island
	_ = a.island.send(peekOrder{Do: "media", On: !s.NoMedia})
	_ = a.island.send(peekOrder{Do: "notes", On: !s.NoNotes})
}

// ---- the timer ----

func (a *App) setTimer(d time.Duration) {
	i := &a.island
	i.mu.Lock()
	if i.alarm != nil {
		i.alarm.Stop()
		i.alarm = nil
	}
	i.total, i.left, i.ends, i.done = d, d, time.Time{}, false
	i.mu.Unlock()
	if d > 0 {
		a.runTimer(true)
		return
	}
	i.tell(a.cfg.get().Island)
}

func (a *App) runTimer(on bool) {
	i := &a.island
	i.mu.Lock()
	switch {
	case i.total == 0 || i.done || on == !i.ends.IsZero():
	case on:
		i.ends = time.Now().Add(i.left)
		i.alarm = time.AfterFunc(i.left, func() {
			i.mu.Lock()
			i.done, i.left, i.ends = true, 0, time.Time{}
			i.mu.Unlock()
			i.tell(a.cfg.get().Island)
			for range 3 {
				i.mu.Lock()
				rings := i.done
				i.mu.Unlock()
				if !rings {
					return
				}
				chime()
				time.Sleep(1600 * time.Millisecond)
			}
		})
	default:
		i.alarm.Stop()
		i.left, i.ends = max(0, time.Until(i.ends)), time.Time{}
	}
	i.mu.Unlock()
	i.tell(a.cfg.get().Island)
}

func (a *App) islandRoutes(mux *http.ServeMux) {
	ok := map[string]bool{"ok": true}
	mux.HandleFunc("GET /icon/art/{name}", func(w http.ResponseWriter, r *http.Request) {
		a.island.mu.Lock()
		art, found := a.island.arts[r.PathValue("name")]
		a.island.mu.Unlock()
		if !found {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(art.jpg)
	})
	mux.HandleFunc("GET /icon/of/{code}", func(w http.ResponseWriter, r *http.Request) {
		a.island.mu.Lock()
		id := a.island.ids[r.PathValue("code")]
		a.island.mu.Unlock()
		if id == "" {
			http.NotFound(w, r)
			return
		}
		a.serveIcon(w, r, id)
	})
	mux.HandleFunc("POST /island/media", func(w http.ResponseWriter, r *http.Request) {
		var o peekOrder
		if json.NewDecoder(r.Body).Decode(&o) != nil || (o.Do != "toggle" && o.Do != "next" && o.Do != "prev" && o.Do != "seek") || o.Ms < 0 {
			fail(w, 400, fmt.Errorf("No such control."))
			return
		}
		if err := a.island.send(peekOrder{Do: o.Do, Ms: o.Ms}); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, ok)
	})
	mux.HandleFunc("POST /island/note/{id}/{what}", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.ParseUint(r.PathValue("id"), 10, 32)
		i := &a.island
		i.mu.Lock()
		app := ""
		for _, x := range i.notes {
			if x.ID == uint32(n) {
				app = i.ids[x.Icon]
			}
		}
		i.forget(uint32(n))
		i.mu.Unlock()
		i.tell(a.cfg.get().Island)
		_ = i.send(peekOrder{Do: "dismiss", ID: uint32(n)})
		if r.PathValue("what") == "open" {
			if app == "" {
				fail(w, 404, fmt.Errorf("Windows doesn’t say which app that was."))
				return
			}
			if err := openTarget(app); err != nil {
				fail(w, 500, err)
				return
			}
		}
		reply(w, ok)
	})
	mux.HandleFunc("POST /timer", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Seconds *int  `json:"seconds"` // starts one, or ends it with 0
			Run     *bool `json:"run"`     // pauses it or goes on
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || (in.Seconds != nil && (*in.Seconds < 0 || *in.Seconds > 24*3600)) {
			fail(w, 400, fmt.Errorf("Choose a time up to a day."))
			return
		}
		if in.Seconds != nil {
			a.setTimer(time.Duration(*in.Seconds) * time.Second)
		} else if in.Run != nil {
			a.runTimer(*in.Run)
		}
		reply(w, ok)
	})
}

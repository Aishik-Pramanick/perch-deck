package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// Light is one screen whose brightness can be changed: a monitor, or the tablet itself.
type Light struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Level int    `json:"level"`
	How   string `json:"how"` // cable (the monitor's own brightness), dim (a dark layer over the picture) or tablet
}

const tabletLight = "tablet"

var tabletLevel = func(l *Link) (int, bool) { return l.brightness() }

// Lights sets brightness. Monitors take a moment for each change, so every screen has its own worker that
// always goes straight to the newest value.
type Lights struct {
	screens  func() []Screen
	read     func(id string) (percent int, err error)
	write    func(id string, percent int) error
	dim      func(s Screen, percent int)
	tablet   func() (percent int, ok bool)
	toTablet func(percent int) error
	partner  *Partner // another program for the same monitors
	feed     Feed

	mu    sync.Mutex
	list  []Light
	seen  string
	at    time.Time
	jobs  map[string]chan int
	where map[string]Screen
	dims  map[string]int       // so a dimmed picture stays that way when a monitor is added
	own   map[string]time.Time // when a screen was last changed from here
	said  map[string]string    // what the log knows
	moved time.Time            // the last change from a screen; readings wait until it has settled
}

func (l *Lights) tell() {
	b, _ := json.Marshal(append([]Light{}, l.list...))
	l.feed.send(b)
}

const lightSettle = 3 * time.Second

// look finds the screens again when they changed, when asked to, or now and then.
func (l *Lights) look(again bool) {
	all := l.screens()
	sig := fmt.Sprint(all)
	l.mu.Lock()
	same := sig == l.seen && (!again || time.Since(l.moved) < lightSettle) && len(l.list) > 0
	l.mu.Unlock()
	if same {
		l.tabletRow()
		return
	}
	var list []Light
	where := map[string]Screen{}
	for _, s := range all {
		where[s.ID] = s
		v, err := 0, error(nil)
		for try := 0; try < 3; try++ { // a monitor can be busy with the picture
			if v, err = l.read(s.ID); err == nil {
				break
			}
			time.Sleep(120 * time.Millisecond)
		}
		row := Light{ID: s.ID, Name: s.Name, Level: v, How: "cable"}
		if err != nil {
			row.How, row.Level = "dim", 100
			l.mu.Lock()
			if d, ok := l.dims[s.ID]; ok {
				row.Level = d
			}
			l.mu.Unlock()
		}
		now := fmt.Sprintf("brightness: %s (%dx%d) by %s, %d%%, %v", s.Name, s.W, s.H, row.How, row.Level, err)
		l.mu.Lock()
		if l.said == nil {
			l.said = map[string]string{}
		}
		if l.said[s.ID] != now {
			l.said[s.ID] = now
			log.Print(now)
		}
		l.mu.Unlock()
		list = append(list, row)
	}
	l.mu.Lock()
	if time.Since(l.moved) < lightSettle { // changed while the monitors were being read
		for i := range list {
			for _, r := range l.list {
				if r.ID == list[i].ID {
					list[i].Level = r.Level
				}
			}
		}
	}
	l.list, l.seen, l.where, l.at = list, sig, where, time.Now()
	l.mu.Unlock()
	for _, r := range list {
		if r.How == "dim" {
			l.dim(where[r.ID], r.Level)
		}
	}
	l.tabletRow()
}

// tabletRow keeps the tablet at the end of the list for as long as it is connected.
func (l *Lights) tabletRow() {
	v, ok := l.tablet()
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(l.list)
	has := n > 0 && l.list[n-1].ID == tabletLight
	switch {
	case ok && !has:
		l.list = append(l.list, Light{ID: tabletLight, Name: "Tablet", Level: v, How: tabletLight})
	case ok && time.Since(l.moved) > lightSettle:
		l.list[n-1].Level = v
	case !ok && has:
		l.list = l.list[:n-1]
	}
	l.tell()
}

func (l *Lights) run(watched func() bool) {
	l.look(true)
	for {
		time.Sleep(3 * time.Second)
		if !watched() {
			continue
		}
		l.mu.Lock()
		old := time.Since(l.at) > 5*time.Minute // somebody may have used the monitor's own buttons
		l.mu.Unlock()
		l.look(old)
	}
}

func (l *Lights) set(want map[string]int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.jobs == nil {
		l.jobs, l.dims, l.own = map[string]chan int{}, map[string]int{}, map[string]time.Time{}
	}
	found := 0
	l.moved = time.Now()
	for i := range l.list {
		r := &l.list[i]
		v, ok := want[r.ID]
		if !ok {
			continue
		}
		found++
		l.own[r.ID] = time.Now()
		r.Level = min(100, max(map[string]int{"cable": 0, "dim": 10, tabletLight: 5}[r.How], v))
		if r.How == "dim" {
			l.dims[r.ID] = r.Level
		}
		ch := l.jobs[r.ID+r.How]
		if ch == nil {
			ch = make(chan int, 1)
			l.jobs[r.ID+r.How] = ch
			go l.work(*r, ch)
		}
		select {
		case <-ch: // an older value that wasn't sent yet
		default:
		}
		ch <- r.Level
	}
	if found == 0 {
		return fmt.Errorf("That screen isn't connected.")
	}
	l.tell()
	return nil
}

func (l *Lights) work(r Light, ch chan int) {
	said, checked := false, false
	for v := <-ch; ; {
		var err error
		switch r.How {
		case tabletLight:
			err = l.toTablet(v)
		case "dim":
			l.mu.Lock()
			s := l.where[r.ID]
			l.mu.Unlock()
			l.dim(s, v)
		default:
			if err = l.write(r.ID, v); err != nil {
				time.Sleep(60 * time.Millisecond)
				err = l.write(r.ID, v)
			}
			time.Sleep(40 * time.Millisecond) // monitors ask for a pause between orders
		}
		if err != nil && !said {
			log.Printf("brightness of %s: %v", r.Name, err)
		}
		said = err != nil
		if r.How == "cable" && err == nil {
			select { // once the hand has let go, tell the other program
			case v = <-ch:
				continue
			case <-time.After(250 * time.Millisecond):
			}
			l.partner.tell(r.ID, v)
			select { // and ask the monitor whether it really changed
			case v = <-ch:
				continue
			case <-time.After(450 * time.Millisecond):
			}
			if is, err := l.read(r.ID); err != nil || is < v-3 || is > v+3 || !checked {
				log.Printf("brightness of %s: asked for %d%%, the monitor says %d%%, %v", r.Name, v, is, err)
				checked = true
			}
		}
		v = <-ch
	}
}

func (l *Lights) now() []Light {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Light{}, l.list...)
}

// tidyNames gives every monitor a name a person knows it by, and tells twins apart.
func tidyNames(all []Screen, names map[string]string) {
	count := map[string]int{}
	for i := range all {
		n := strings.TrimSpace(names[all[i].ID])
		if n == "" {
			n = all[i].Name
		}
		count[n]++
		all[i].Name = n
	}
	turn := map[string]int{}
	for i := range all {
		if n := all[i].Name; count[n] > 1 {
			turn[n]++
			all[i].Name = fmt.Sprintf("%s (%d)", n, turn[n])
		}
	}
}

package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Copied texts for the tablet. They are kept in memory only, once somebody has switched this on, and are
// gone when Perch closes. What a password manager marks as private never gets here.

const (
	maxClips    = 20
	longestClip = 100_000 // characters; longer ones stay on the PC's clipboard alone
	clipPreview = 400
)

type clipText struct {
	ID   int
	Text string
	At   time.Time
}

type clipStore struct {
	mu   sync.Mutex
	n    int
	list []clipText // the newest first
}

func (c *clipStore) add(s string) {
	if strings.TrimSpace(s) == "" || len([]rune(s)) > longestClip {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	next := []clipText{{c.n, s, time.Now()}}
	for _, o := range c.list { // one that is copied again moves to the top
		if o.Text != s && len(next) < maxClips {
			next = append(next, o)
		}
	}
	c.list = next
}

func (c *clipStore) find(id int) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range c.list {
		if o.ID == id {
			return o.Text, true
		}
	}
	return "", false
}

func (c *clipStore) drop(id int) { // 0 is all of them
	c.mu.Lock()
	defer c.mu.Unlock()
	var next []clipText
	for _, o := range c.list {
		if id != 0 && o.ID != id {
			next = append(next, o)
		}
	}
	c.list = next
}

// watchClips looks at a number that Windows counts up with every copy, which costs next to nothing.
func (a *App) watchClips() {
	was, on := clipNumber(), false
	for ; ; time.Sleep(400 * time.Millisecond) {
		if !a.cfg.clipsOn() {
			if on {
				a.clips.drop(0)
			}
			on = false
			continue
		}
		now := clipNumber()
		if on && now == was {
			continue
		}
		time.Sleep(120 * time.Millisecond) // the program that copies can still be busy with it
		if s, ok := copiedText(); ok {
			a.clips.add(s)
		}
		was, on = now, true
	}
}

func (s *Store) clipsOn() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.c.Clips }

func (a *App) setClips(on bool) error {
	log.Printf("copied texts on the tablet: %v", on)
	if !on {
		a.clips.drop(0)
	}
	return a.cfg.update(func(c *Config) { c.Clips = on })
}

func (a *App) clipRoutes(mux *http.ServeMux) {
	locked := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if pcLocked() {
				fail(w, http.StatusLocked, errPadLocked)
				return
			}
			f(w, r)
		}
	}
	mux.HandleFunc("GET /clips", locked(func(w http.ResponseWriter, r *http.Request) {
		type view struct {
			ID   int    `json:"id"`
			Text string `json:"text"`
			More int    `json:"more"` // characters that aren't shown
		}
		out := []view{}
		a.clips.mu.Lock()
		for _, c := range a.clips.list {
			v := view{ID: c.ID, Text: strings.TrimSpace(c.Text)}
			if t := []rune(v.Text); len(t) > clipPreview {
				v.Text, v.More = string(t[:clipPreview]), len(t)-clipPreview
			}
			out = append(out, v)
		}
		a.clips.mu.Unlock()
		reply(w, map[string]any{"on": a.cfg.clipsOn(), "list": out})
	}))
	mux.HandleFunc("POST /clips", locked(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if err := a.setClips(in.On); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("POST /clips/{id}/{what}", locked(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		switch r.PathValue("what") {
		case "paste":
			s, ok := a.clips.find(id)
			if !ok {
				fail(w, 404, errors.New("That text isn’t there any more."))
				return
			}
			if err := pasteText(s); err != nil {
				fail(w, 500, err)
				return
			}
		case "drop":
			a.clips.drop(id)
		default:
			fail(w, 404, errors.New("No such control."))
			return
		}
		reply(w, map[string]bool{"ok": true})
	}))
}

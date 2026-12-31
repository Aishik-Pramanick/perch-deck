package main

import (
	"embed"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

// UI serves the screens. They are built into the program, but a folder named "ui" beside it wins,
// and every change in that folder reaches the tablet within a second or two.
type UI struct {
	dir string

	mu    sync.Mutex
	build string
	subs  map[chan string]struct{}
}

func newUI() *UI {
	u := &UI{subs: map[chan string]struct{}{}}
	if exe, err := os.Executable(); err == nil {
		u.dir = filepath.Join(filepath.Dir(exe), "ui")
	}
	u.build = u.stamp()
	return u
}

func (u *UI) custom() bool {
	_, err := os.Stat(filepath.Join(u.dir, "deck.html"))
	return err == nil
}

func (u *UI) files() fs.FS {
	if u.custom() {
		return os.DirFS(u.dir)
	}
	sub, _ := fs.Sub(webFS, "web")
	return sub
}

// stamp changes whenever any screen file does.
func (u *UI) stamp() string {
	h, custom := fnv.New64a(), u.custom()
	_ = fs.WalkDir(u.files(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		fmt.Fprint(h, p)
		if custom {
			if i, err := d.Info(); err == nil {
				fmt.Fprint(h, i.Size(), i.ModTime().UnixNano())
			}
		} else if b, err := fs.ReadFile(u.files(), p); err == nil {
			_, _ = h.Write(b)
		}
		return nil
	})
	return fmt.Sprintf("%s-%x", version, h.Sum64())
}

func (u *UI) current() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.build
}

func (u *UI) subscribe() chan string {
	ch := make(chan string, 1)
	u.mu.Lock()
	u.subs[ch] = struct{}{}
	u.mu.Unlock()
	return ch
}

func (u *UI) unsubscribe(ch chan string) { u.mu.Lock(); delete(u.subs, ch); u.mu.Unlock() }

func (u *UI) watch() {
	was, pending := u.custom(), ""
	for range time.Tick(time.Second) {
		if is := u.custom(); !is && !was && pending == "" {
			continue // the built-in screens can't change while running
		} else {
			was = is
		}
		now := u.stamp()
		if now == u.current() {
			pending = ""
			continue
		}
		if now != pending { // wait until files stop changing
			pending = now
			continue
		}
		log.Printf("screen files changed: %s", now)
		u.mu.Lock()
		u.build = now
		for ch := range u.subs {
			select {
			case <-ch:
			default:
			}
			ch <- now
		}
		u.mu.Unlock()
	}
}

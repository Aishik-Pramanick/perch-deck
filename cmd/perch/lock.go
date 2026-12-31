package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// The lock screen. A Windows service owns the tablet's address from boot, shows this screen until
// somebody signs in, and passes everything else on to the Perch running on the desktop.

const (
	backAddr       = "127.0.0.1:8779" // the desktop Perch, behind the service
	serviceVersion = 7                // raise it when the installed service has to be replaced
	maxTries       = 5
	leaveFor       = 45 * time.Second
	offFor         = 2 * time.Minute // longer than Windows needs to close down
)

type LockState struct {
	State string `json:"state"` // signin (nobody signed in), locked, open, leaving (signing out), off (the PC is turning off)
	App   bool   `json:"app"`   // the desktop Perch is running
	Time  string `json:"time"`
	Half  string `json:"half"` // AM or PM
	Date  string `json:"date"`
	Wait  int    `json:"wait"` // seconds before another try is accepted
	Look  Look   `json:"look"`
}

type Front struct {
	session func() string             // signin, locked or open
	enter   func(secret string) error // types into the Windows sign-in screen
	power   func(what string) error
	clock   func() (now, half, date string)
	back    string
	logFile string
	keep    string // where the colours stay for the next start of the PC

	mu    sync.Mutex
	now   LockState
	subs  map[chan LockState]struct{}
	gone  chan struct{} // closed when the desktop Perch appears or disappears
	fails int
	until time.Time
	busy  bool
	left  time.Time // the person began to sign out
	dark  time.Time // the PC is turning off or going to sleep; until then the tablet's screen stays off
	look  Look
}

func newFront() *Front {
	return &Front{subs: map[chan LockState]struct{}{}, gone: make(chan struct{}), back: backAddr, look: defaultLook}
}

// setLook takes the colours from the desktop Perch, because a service can't see a person's Windows theme.
func (f *Front) setLook(l Look, save bool) {
	if !l.ok() {
		return
	}
	f.mu.Lock()
	f.look = l
	f.mu.Unlock()
	if save && f.keep != "" {
		b, _ := json.Marshal(l)
		if err := os.WriteFile(f.keep, b, 0o644); err != nil {
			log.Printf("colours: %v", err)
		}
	}
}

func (f *Front) state() LockState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// watch follows the session and tells the tablet about every change.
func (f *Front) watch() {
	for ; ; time.Sleep(250 * time.Millisecond) {
		f.step()
	}
}

// goDark switches the tablet's screen off through its page, and keeps the USB link from waking it again
// while Windows closes down. If the PC stays on after all, the lock screen comes back after that time.
func (f *Front) goDark(d time.Duration, why string) {
	log.Printf("tablet off: %s", why)
	f.mu.Lock()
	f.dark = time.Now().Add(d)
	f.mu.Unlock()
	f.step()
}

func (f *Front) goBright() { f.mu.Lock(); f.dark = time.Time{}; f.mu.Unlock(); f.step() }

func (f *Front) watchers() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.subs) }

// step looks at the session once and tells the tablet about a change.
func (f *Front) step() {
	s := LockState{State: f.session(), App: f.appRunning()}
	s.Time, s.Half, s.Date = f.clock()
	f.mu.Lock()
	s.Look = f.look
	if s.State == "open" {
		f.fails, f.until = 0, time.Time{}
		if time.Since(f.left) < leaveFor { // Windows takes a few seconds to close everything
			s.State = "leaving"
		}
	} else {
		f.left = time.Time{}
	}
	if w := time.Until(f.until); w > 0 {
		s.Wait = int(w.Seconds()) + 1
	}
	if time.Now().Before(f.dark) {
		s.State = "off"
	}
	if s != f.now {
		if s.State != f.now.State || s.App != f.now.App {
			log.Printf("session %s, desktop Perch running: %v", s.State, s.App)
		}
		if s.App != f.now.App {
			close(f.gone)
			f.gone = make(chan struct{})
		}
		f.now = s
		for ch := range f.subs {
			select {
			case <-ch:
			default:
			}
			ch <- s
		}
	}
	f.mu.Unlock()
}

func (f *Front) appRunning() bool {
	c, err := net.DialTimeout("tcp", f.back, 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

const signInName = "Winlogon"

// reachSignIn gets past the lock picture. Before anybody signs in, the picture is part of the sign-in
// screen. On a locked PC it is an app on the person's own desktop, and a key closes it. Nothing but
// these plain keys is sent there, and only while Windows says that the PC is locked.
func reachSignIn(front func() string, locked func() bool, tap func(uint16) error, limit time.Duration) bool {
	start, seen := time.Now(), "none"
	var next time.Time
	keys := []uint16{0x20, 0x0D, 0x1B} // space, enter, escape
	for sent := 0; time.Since(start) < limit; time.Sleep(50 * time.Millisecond) {
		name := front()
		if name != seen {
			log.Printf("in front of the person: %q after %d ms, %d keys", name, time.Since(start).Milliseconds(), sent)
			seen = name
		}
		if strings.EqualFold(name, signInName) {
			return true
		}
		if !locked() {
			return false
		}
		if strings.EqualFold(name, "Default") && time.Now().After(next) {
			if err := tap(keys[sent%len(keys)]); err != nil {
				log.Printf("closing the lock picture: %v", err)
			}
			sent++
			next = time.Now().Add(900 * time.Millisecond)
		}
	}
	return false
}

var errPin = errors.New("Windows didn’t accept that. Check it and try again.")

// unlock tries once. The secret is only ever held in memory, and never logged.
func (f *Front) unlock(secret string) error {
	if secret == "" || len(secret) > 127 {
		return errors.New("Enter your Windows PIN.")
	}
	f.mu.Lock()
	switch {
	case f.now.State == "open":
		f.mu.Unlock()
		return nil
	case f.now.State == "off":
		f.mu.Unlock()
		return errors.New("The PC is turning off.")
	case f.now.State == "leaving":
		f.mu.Unlock()
		return errors.New("Windows is still signing out.")
	case time.Now().Before(f.until):
		f.mu.Unlock()
		return errors.New("Too many tries. Sign in on the PC, or wait.")
	case f.busy:
		f.mu.Unlock()
		return errors.New("Still checking the last one.")
	}
	f.busy = true
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.busy = false; f.mu.Unlock() }()

	if err := f.enter(secret); err != nil {
		log.Printf("sign-in screen: %v", err)
		return errors.New("The PC’s sign-in screen isn’t ready. Try again, or sign in on the PC.")
	}
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if f.session() == "open" {
			log.Print("unlocked from the tablet")
			return nil
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails++
	log.Printf("not accepted, try %d", f.fails)
	if f.fails >= maxTries {
		f.fails, f.until = 0, time.Now().Add(5*time.Minute)
	}
	return errPin
}

func (f *Front) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	ch := make(chan LockState, 1)
	f.mu.Lock()
	ch <- f.now
	f.subs[ch] = struct{}{}
	f.mu.Unlock()
	defer func() { f.mu.Lock(); delete(f.subs, ch); f.mu.Unlock() }()
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, "retry: 500\n\n")
	for {
		select {
		case <-r.Context().Done():
			return
		case s := <-ch:
			b, _ := json.Marshal(s)
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
	}
}

func (f *Front) handler() http.Handler {
	files, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /lock/ping", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]int{"service": serviceVersion})
	})
	mux.HandleFunc("GET /lock/{$}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := fs.ReadFile(files, "lock.html")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN") // the deck keeps this screen loaded, ready to show
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		f.mu.Lock()
		l := f.look
		f.mu.Unlock()
		_, _ = w.Write(paintPage(b, l, nil))
	})
	mux.HandleFunc("POST /lock/look", func(w http.ResponseWriter, r *http.Request) {
		var l Look
		if json.NewDecoder(r.Body).Decode(&l) != nil || !l.ok() {
			fail(w, 400, errors.New("Not a colour."))
			return
		}
		f.setLook(l, true)
		reply(w, map[string]bool{"ok": true})
	})
	mux.Handle("GET /lock/static/", http.StripPrefix("/lock/static/", http.FileServerFS(files)))
	mux.HandleFunc("GET /lock/events", f.events)
	mux.HandleFunc("GET /lock/log", func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile(f.logFile)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(b[max(0, len(b)-20000):])
	})
	mux.HandleFunc("POST /lock/leaving", func(w http.ResponseWriter, r *http.Request) {
		log.Print("signing out")
		f.mu.Lock()
		f.left = time.Now()
		f.mu.Unlock()
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /lock/off", func(w http.ResponseWriter, r *http.Request) {
		f.goDark(offFor, "Windows is shutting down")
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /lock/unlock", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Secret string `json:"secret"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			fail(w, 400, errPin)
			return
		}
		if err := f.unlock(in.Secret); err != nil {
			fail(w, 403, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /lock/power/{what}", func(w http.ResponseWriter, r *http.Request) {
		what := r.PathValue("what")
		if what != "sleep" && what != "restart" && what != "shutdown" {
			fail(w, 404, errors.New("No such control."))
			return
		}
		log.Printf("%s from the lock screen", what)
		if err := f.power(what); err != nil {
			fail(w, 500, err)
			return
		}
		if what != "sleep" { // that one brings its own news
			f.goDark(offFor, what)
		}
		reply(w, map[string]bool{"ok": true})
	})

	target, _ := url.Parse("http://" + f.back)
	proxy := &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.Host = p.In.Host
		},
		ModifyResponse: func(r *http.Response) error {
			for _, h := range []string{"X-PC-Deck", "X-Content-Type-Options", "X-Frame-Options", "Cache-Control"} {
				if h != "Cache-Control" || !strings.Contains(r.Header.Get(h), "max-age") {
					r.Header.Del(h) // guard has set these already
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) { w.WriteHeader(http.StatusBadGateway) },
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s := f.state()
		switch {
		case r.URL.Path == "/ping":
			_, _ = w.Write([]byte("ok"))
		case s.App && s.State != "open" && (r.Method != "GET" || r.URL.Path == "/screen" || r.URL.Path == "/draw" || r.URL.Path == "/pad" || r.URL.Path == "/clips"):
			fail(w, http.StatusLocked, errors.New("The PC is locked."))
		case s.App:
			if strings.Contains(r.URL.Path, "/icon/") {
				w.Header().Del("Cache-Control")
			}
			proxy.ServeHTTP(w, r)
		case r.URL.Path == "/":
			http.Redirect(w, r, "/lock/", http.StatusFound)
		case r.URL.Path == "/events":
			// Hold the deck's line until the desktop Perch is back, then let it reconnect at once.
			f.mu.Lock()
			gone := f.gone
			f.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "retry: 300\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-gone:
			case <-r.Context().Done():
			}
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	})
	return guard("8777", mux)
}

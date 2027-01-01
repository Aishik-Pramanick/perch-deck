package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type App struct {
	cfg   *Store
	stats *Stats
	loud  Loud // the volume, the moment it changes
	link  *Link
	ui    *UI
	quit  func()

	boot      string // how and when this run began
	autostart atomic.Value

	onTablet atomic.Int32 // deck screens open on an Android device
	draw     drawHub
	view     viewHub
	island   Island
	troubles atomic.Int32
	off      Feed // the tablet's screen has to go off now
	front    Feed // the page that belongs to the app in front
	stage    Stage
	steps    runner
	known    map[string]string // icons by their code
	openNow  Feed              // the keys whose apps are open
	memos    Feed              // something the tablet keeps was changed on the PC
	aims     map[string]aim    // which windows belong to a key
	clips    clipStore
	eye      Eye                    // the tablet's camera and microphone
	pad      padHub                 // the keyboard, and touches that come through the page
	touches  padHub                 // touches straight from the app on the tablet
	motor    atomic.Pointer[string] // what the tablet said about its vibration
	agent    atomic.Value           // what the tablet's browser calls itself

	newestURL string      // where to ask for the newest version
	copyDir   string      // where the daily copies of the settings are
	speed     chan string // what the tablet measured
	measure   Feed

	sheetMu   sync.Mutex
	sheets    map[string]*iconSheet
	iconDir   string // where logos of websites are kept
	iconRev   int    // goes up when one arrived
	siteTried map[string]time.Time
	look      Feed
	lights    *Lights

	mu       sync.Mutex
	keysRev  int
	revSubs  map[chan struct{}]struct{}
	apps     []AppEntry
	icons    map[string][]byte
	appsOnce sync.Mutex
	appsAt   time.Time
	appsBusy atomic.Bool
	appsFeed Feed // says that apps were installed or removed
}

type AppEntry struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

func newApp(cfg *Store) *App {
	a := &App{cfg: cfg, stats: newStats(), link: newLink(cfg), ui: newUI(), quit: func() { os.Exit(0) },
		revSubs: map[chan struct{}]struct{}{}, icons: map[string][]byte{}, keysRev: 1, speed: make(chan string, 4), newestURL: newestURL}
	a.stats.battery = a.link.tabletBattery
	a.stats.correct = a.correct
	a.loud.ring = make(chan struct{}, 1)
	a.stats.changes = a.loud.count
	a.quit = func() { a.leave(); os.Exit(0) }
	a.link.watching = func() int { return int(a.onTablet.Load()) }
	a.link.helped = func() bool { return serviceState() == "running" }
	a.lights = &Lights{screens: screens, read: readCable, write: writeCable, dim: dimScreen, tablet: func() (int, bool) { return tabletLevel(a.link) }, toTablet: a.link.setBrightness, partner: newPartner()}
	return a
}

func (a *App) setAutostart(on bool) error {
	by, err := applyAutostart(on)
	if err != nil {
		return err
	}
	a.autostart.Store(by)
	return a.cfg.update(func(c *Config) { c.Autostart = on })
}

// keepAutostart renews the startup entry, so it follows the program when it is updated or moved.
func (a *App) keepAutostart() {
	if a.cfg.get().Autostart || hasRunEntry() {
		if err := a.setAutostart(true); err != nil {
			log.Printf("startup: %v", err)
		} else {
			log.Printf("starts with Windows by %s", a.autostart.Load())
		}
	}
}

// serveDeck answers the tablet. With the lock screen service installed, the service has the tablet's
// address and passes requests on to backAddr. Without it, this program takes the address itself.
func (a *App) serveDeck() {
	h := a.deckHandler()
	go func() {
		for ; ; time.Sleep(time.Second) {
			if l, err := net.Listen("tcp", backAddr); err == nil {
				log.Print(newHTTP(h).Serve(l))
			}
		}
	}()
	var direct *http.Server
	for ; ; time.Sleep(300 * time.Millisecond) {
		want := serviceState() != "running"
		if want && direct == nil {
			if l, err := net.Listen("tcp", deckAddr); err == nil {
				direct = newHTTP(h)
				go func(s *http.Server) { _ = s.Serve(l) }(direct)
			}
		} else if !want && direct != nil {
			_ = direct.Close()
			direct = nil
		}
	}
}

// lockScreen installs or removes the service and waits until Windows has done it.
func (a *App) lockScreen(on bool) error {
	args, goal := "-remove-service", ""
	if on {
		serial := a.cfg.get().Tablet
		if serial == "" {
			return fmt.Errorf("Connect the tablet first.")
		}
		args, goal = fmt.Sprintf(`-install-service -serial "%s" -adb "%s" -adbkey "%s"`, serial, findADB(), userADBKey()), "running"
	}
	if err := askAdmin(args); err != nil {
		return err
	}
	for end := time.Now().Add(45 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if serviceState() == goal && (!on || installedService() == serviceVersion) {
			return nil
		}
	}
	return fmt.Errorf("Windows didn’t finish the setup. Try once more.")
}

// tellLeaving lets the service show its screen at once when somebody signs out. It is false without the service.
func tellLeaving() bool { return tellService("/lock/leaving") }

func tellService(path string) bool {
	if serviceState() != "running" {
		return false
	}
	c := http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	req, _ := http.NewRequest("POST", "http://"+deckAddr+path, nil)
	req.Header.Set("X-PC-Deck", "1")
	res, err := c.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// tabletOff switches the tablet's screen off: through its page, which takes no time, and then with a key
// press over the cable, in case the page isn't there. shutdown keeps the lock screen from waking it again.
func (a *App) tabletOff(shutdown bool) {
	if shutdown {
		tellService("/lock/off")
	}
	a.off.flash([]byte("1"))
	time.Sleep(150 * time.Millisecond)
	a.link.screen(false)
}

// installedService is the version of the running service, or 0.
func installedService() int {
	c := http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := c.Get("http://" + deckAddr + "/lock/ping")
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	var v struct {
		Service int `json:"service"`
	}
	_ = json.NewDecoder(res.Body).Decode(&v)
	return v.Service
}

// guard refuses requests that come from another website or another host name.
func guard(port string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "127.0.0.1:"+port && r.Host != "localhost:"+port {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			o := r.Header.Get("Origin")
			if r.Header.Get("X-PC-Deck") != "1" || (o != "" && o != "http://"+r.Host) {
				http.Error(w, "refused", http.StatusForbidden)
				return
			}
			most := int64(64 << 10)
			if port == "8778" { // saved texts and copies of the settings
				most = 4 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, most)
		}
		w.Header().Set("X-PC-Deck", version)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (a *App) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := fs.ReadFile(a.ui.files(), name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(paintPage(b, a.currentLook(), a.cfg.get().Memo))
	}
}

func (a *App) brightness(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Levels map[string]int `json:"levels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, 400, err)
		return
	}
	if err := a.lights.set(in.Levels); err != nil {
		fail(w, 404, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

func (a *App) static(mux *http.ServeMux) {
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		http.StripPrefix("/static/", http.FileServerFS(a.ui.files())).ServeHTTP(w, r)
	})
}

func isWeb(target string) bool {
	t := strings.ToLower(target)
	return strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://")
}

const settingsTitle = "Perch settings" // as in settings.html

func isSettings(t string) bool {
	u, err := url.Parse(t)
	return err == nil && u.Scheme == "http" && (u.Host == settingsAddr || u.Host == "localhost:8778") && strings.Trim(u.Path, "/") == ""
}

// windowBrowser reports whether a browser can show a page in a window of its own.
func windowBrowser(exe string) bool {
	exe = strings.ToLower(exe[strings.LastIndexAny(exe, `\/`)+1:])
	return slices.Contains([]string{"chrome.exe", "msedge.exe", "brave.exe", "vivaldi.exe", "chromium.exe"}, exe)
}

// webIcon picks a program on this PC whose icon stands for a website: the site's own app when it is
// installed, or the browser for a search page. Other sites show their own logo, see siteicon.go.
func webIcon(target string, apps []AppEntry, browser func() string) string {
	u, err := url.Parse(target)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	name, _, _ := strings.Cut(host, ".")
	for _, e := range apps {
		if name != "" && strings.EqualFold(strings.ReplaceAll(e.Name, " ", ""), name) {
			return e.ID
		}
	}
	if strings.Trim(u.Path, "/") == "" && (name == "google" || name == "bing" || name == "duckduckgo") {
		return browser()
	}
	return ""
}

// keyView is what screens see; the tablet never receives the target itself.
type keyView struct {
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	Action  string `json:"action,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
	Web     bool   `json:"web,omitempty"`
}

func (a *App) keysMessage() []byte {
	out := struct {
		Rev  int                `json:"rev"`
		Keys []keyView          `json:"keys"`
		Kits map[string]kitView `json:"kits"`
	}{Kits: kitViews()}
	a.mu.Lock()
	out.Rev = a.keysRev
	a.mu.Unlock()
	for _, k := range a.cfg.get().Keys {
		out.Keys = append(out.Keys, viewOf(k))
	}
	b, _ := json.Marshal(out)
	return b
}

func viewOf(k Key) keyView {
	v := keyView{Kind: k.Kind, Label: k.Label, Web: k.Kind == "open" && isWeb(k.Target), Confirm: needsAsking(k)}
	if k.Kind == "action" {
		v.Action = k.Target
	}
	return v
}

// addApps fills the empty top keys once with apps that this PC has, and offers a second page once.
func (a *App) addApps() {
	if c := a.cfg.get(); !c.Suggest && c.Paged {
		return
	}
	apps := a.appList()
	if len(apps) == 0 {
		return
	}
	err := a.cfg.update(func(c *Config) {
		keys := append([]Key(nil), c.Keys...)
		if c.Suggest {
			keys = suggestApps(keys, apps, suggestedApps, 0, appSlots)
		}
		if !c.Paged && len(keys) == slotCount {
			keys = addPage(keys, apps)
		}
		c.Keys, c.Suggest, c.Paged = keys, false, true
	})
	log.Printf("added apps to the empty keys, %v", err)
	a.keysChanged()
}

func (a *App) keysChanged() {
	a.mu.Lock()
	a.keysRev++
	for ch := range a.revSubs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	a.mu.Unlock()
}

func (a *App) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	stats := a.stats.subscribe()
	defer a.stats.unsubscribe(stats)
	rev := make(chan struct{}, 1)
	a.mu.Lock()
	a.revSubs[rev] = struct{}{}
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.revSubs, rev); a.mu.Unlock() }()

	build := a.ui.subscribe()
	defer a.ui.unsubscribe(build)
	measure := a.measure.subscribe()
	defer a.measure.unsubscribe(measure)
	sound := a.stage.feed.subscribe()
	defer a.stage.feed.unsubscribe(sound)
	front := a.front.subscribe()
	defer a.front.unsubscribe(front)
	openNow := a.openNow.subscribe()
	defer a.openNow.unsubscribe(openNow)
	memos := a.memos.subscribe()
	defer a.memos.unsubscribe(memos)
	off := a.off.subscribe()
	defer a.off.unsubscribe(off)
	loud := a.loud.feed.subscribe()
	defer a.loud.feed.unsubscribe(loud)
	eye := a.eye.feed.subscribe()
	defer a.eye.feed.unsubscribe(eye)
	island := a.island.feed.subscribe()
	defer a.island.feed.unsubscribe(island)
	look, lights, apps := a.look.subscribe(), a.lights.feed.subscribe(), a.appsFeed.subscribe()
	defer a.appsFeed.unsubscribe(apps)
	defer a.look.unsubscribe(look)
	defer a.lights.feed.unsubscribe(lights)
	if strings.Contains(r.UserAgent(), "Android") {
		a.agent.Store(r.UserAgent())
		a.onTablet.Add(1)
		defer a.onTablet.Add(-1)
	}

	fmt.Fprintf(w, "retry: 1500\nevent: build\ndata: %s\n\nevent: keys\ndata: %s\n\n", a.ui.current(), a.keysMessage())
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-build:
			fmt.Fprintf(w, "event: build\ndata: %s\n\n", b)
		case <-rev:
			fmt.Fprintf(w, "event: keys\ndata: %s\n\n", a.keysMessage())
		case b := <-look:
			fmt.Fprintf(w, "event: look\ndata: %s\n\n", b)
		case b := <-measure:
			fmt.Fprintf(w, "event: measure\ndata: %s\n\n", b)
		case b := <-sound:
			fmt.Fprintf(w, "event: sound\ndata: %s\n\n", b)
		case b := <-front:
			fmt.Fprintf(w, "event: front\ndata: %s\n\n", b)
		case b := <-openNow:
			fmt.Fprintf(w, "event: running\ndata: %s\n\n", b)
		case b := <-memos:
			fmt.Fprintf(w, "event: memo\ndata: %s\n\n", b)
		case b := <-off:
			fmt.Fprintf(w, "event: off\ndata: %s\n\n", b)
		case b := <-loud:
			fmt.Fprintf(w, "event: volume\ndata: %s\n\n", b)
		case b := <-eye:
			fmt.Fprintf(w, "event: eye\ndata: %s\n\n", b)
		case b := <-island:
			fmt.Fprintf(w, "event: island\ndata: %s\n\n", b)
		case b := <-apps:
			fmt.Fprintf(w, "event: apps\ndata: %s\n\n", b)
		case b := <-lights:
			fmt.Fprintf(w, "event: lights\ndata: %s\n\n", b)
		case b := <-stats:
			fmt.Fprintf(w, "event: stats\ndata: %s\n\n", b)
		}
		fl.Flush()
	}
}

// keyAt is the key in the request's address.
func (a *App) keyAt(r *http.Request) (int, Key, error) {
	n, err := strconv.Atoi(r.PathValue("slot"))
	keys := a.cfg.get().Keys
	if err != nil || n < 0 || n >= len(keys) {
		return 0, Key{}, fmt.Errorf("No such key.")
	}
	return n, keys[n], nil
}

func (a *App) icon(w http.ResponseWriter, r *http.Request) {
	_, k, err := a.keyAt(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch k.Kind {
	case "app", "open":
		a.serveIcon(w, r, k.Target)
	case "steps":
		a.serveIcon(w, r, stepsMark+k.Target)
	default:
		http.NotFound(w, r)
	}
}

func (a *App) serveIcon(w http.ResponseWriter, r *http.Request, target string) {
	b := a.iconOf(target)
	if len(b) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=3600")
	_, _ = w.Write(b)
}

func (a *App) iconOf(target string) []byte {
	if steps, ok := strings.CutPrefix(target, stepsMark); ok {
		return a.stepsIcon(steps)
	}
	a.mu.Lock()
	b, ok := a.icons[target]
	a.mu.Unlock()
	if !ok {
		if from := target; !isWeb(target) {
			b = iconPNG(from)
		} else if from = webIcon(target, a.appList(), defaultBrowser); from != "" {
			b = iconPNG(from)
		} else if b = a.siteIcon(target); b == nil {
			return nil // not kept, so it is looked for again when it has arrived
		}
		a.mu.Lock()
		if len(a.icons) > 400 {
			a.icons = map[string][]byte{}
		}
		a.icons[target] = b
		a.mu.Unlock()
	}
	return b
}

func (a *App) press(w http.ResponseWriter, r *http.Request) {
	n, k, err := a.keyAt(r)
	if err != nil {
		fail(w, 404, err)
		return
	}
	a.pressKey(w, strconv.Itoa(n), k)
}

func (a *App) pressKey(w http.ResponseWriter, name string, k Key) {
	if k.Kind == "action" && tabletActions[k.Target] { // the tablet does this one by itself
		reply(w, map[string]string{"show": k.Target})
		return
	}
	var say, sign string
	var err error
	if k.Kind == "steps" {
		say, sign, err = a.runSteps(k)
	} else {
		say, sign, err = a.perform(k)
	}
	if err == errStopped {
		err = nil
	}
	if err != nil {
		log.Printf("key %s (%s): %v", name, k.Label, err)
		fail(w, 500, err)
		return
	}
	reply(w, map[string]string{"say": say, "sign": sign})
}

func (a *App) deckHandler() http.Handler {
	mux := http.NewServeMux()
	a.static(mux)
	mux.HandleFunc("GET /{$}", a.page("deck.html"))
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /events", a.events)
	mux.HandleFunc("GET /icon/{slot}", a.icon)
	mux.HandleFunc("GET /draw", a.drawSocket)
	mux.HandleFunc("GET /screen", a.viewSocket)
	mux.HandleFunc("POST /brightness", a.brightness)
	mux.HandleFunc("POST /key/{slot}", a.press)
	mux.HandleFunc("GET /apps", a.drawer)
	mux.HandleFunc("GET /icon/app/{app}", func(w http.ResponseWriter, r *http.Request) {
		if e, ok := a.findApp(r.PathValue("app")); ok {
			a.serveIcon(w, r, e.ID)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("POST /apps/{app}", func(w http.ResponseWriter, r *http.Request) {
		e, ok := a.findApp(r.PathValue("app"))
		if !ok {
			fail(w, 404, fmt.Errorf("That app isn’t on the PC any more."))
			return
		}
		if _, err := a.open(e.ID, false); err != nil {
			log.Printf("open %s: %v", e.Name, err)
			fail(w, 500, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /arrange", a.arrange)
	mux.HandleFunc("POST /memo", a.memo)
	mux.HandleFunc("POST /speed", a.speedHeard)
	mux.HandleFunc("POST /trouble", func(w http.ResponseWriter, r *http.Request) { // the page on the tablet says what went wrong
		var in struct{ Text string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in)
		if a.troubles.Add(1) < 40 && in.Text != "" {
			log.Printf("trouble on the tablet's page: %.900s", strings.Join(strings.Fields(in.Text), " "))
		}
		reply(w, map[string]bool{"ok": true})
	})
	a.kitRoutes(mux)
	a.padRoutes(mux)
	a.clipRoutes(mux)
	a.sheetRoutes(mux)
	a.islandRoutes(mux)
	a.soundRoutes(mux)
	a.stageRoutes(mux)
	a.eyeRoutes(mux)
	a.loudRoutes(mux)
	mux.HandleFunc("POST /volume", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Level *int  `json:"level"`
			Muted *bool `json:"muted"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, 400, err)
			return
		}
		if err := a.changeVolume(in.Level, in.Muted); err != nil {
			fail(w, 500, err)
			return
		}
		a.stats.poke()
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /media/{cmd}", func(w http.ResponseWriter, r *http.Request) {
		vk := map[string]uint16{"next": 0xB0, "prev": 0xB1, "play": 0xB3}[r.PathValue("cmd")]
		if vk == 0 {
			fail(w, 404, fmt.Errorf("No such control."))
			return
		}
		if err := sendKeys([]uint16{vk}); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	return guard("8777", mux)
}

func (a *App) settingsHandler() http.Handler {
	mux := http.NewServeMux()
	a.static(mux)
	mux.HandleFunc("GET /{$}", a.page("settings.html"))
	a.eyeSettings(mux)
	a.soundRoutes(mux)
	a.followRoutes(mux)
	a.helpRoutes(mux)
	a.backupRoutes(mux)
	mux.HandleFunc("GET /icon/{slot}", a.icon)
	mux.HandleFunc("GET /icon", func(w http.ResponseWriter, r *http.Request) {
		if of := r.URL.Query().Get("of"); of != "" { // a folder on offer, or what a step opens once it is part of a key
			if slices.ContainsFunc(folderList, func(f Key) bool { return f.Target == of }) {
				a.serveIcon(w, r, of)
				return
			}
			for _, k := range a.cfg.get().Keys {
				if k.Kind == "steps" {
					steps, _ := stepsOf(k.Target)
					if slices.ContainsFunc(steps, func(s Key) bool { return s.Target == of && (s.Kind == "app" || s.Kind == "open") }) {
						a.serveIcon(w, r, of)
						return
					}
				} else if k.Target == of && (k.Kind == "app" || k.Kind == "open") {
					a.serveIcon(w, r, of)
					return
				}
			}
			http.NotFound(w, r)
			return
		}
		id := r.URL.Query().Get("id")
		for _, e := range a.appList() {
			if e.ID == id {
				a.serveIcon(w, r, id)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) {
		type act struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		type group struct {
			Sign    string `json:"sign"`
			Name    string `json:"name"`
			InFront bool   `json:"inFront"`
			Tablet  bool   `json:"tablet"` // not for steps
			List    []act  `json:"list"`
		}
		var acts []group
		for _, g := range actionGroups {
			one := group{Sign: g.sign, Name: g.name, InFront: g.inFront, Tablet: tabletActions[g.list[0].id]}
			for _, x := range g.list {
				one.List = append(one.List, act{x.id, x.name})
			}
			acts = append(acts, one)
		}
		reply(w, map[string]any{
			"keys": a.cfg.get().Keys, "follow": a.ruleViews(), "rev": a.rev(), "link": a.link.status(), "actions": acts, "folders": folderList,
			"autostart": a.cfg.get().Autostart, "autostartBy": a.autostart.Load(), "boot": a.boot, "lockScreen": serviceState(), "lockOld": serviceState() == "running" && installedService() != 0 && installedService() < serviceVersion, "linkedAfter": a.link.linkedAfter.Load(), "cpuTemp": a.stats.cpuTempFound(), "watching": a.onTablet.Load(), "version": version,
			"lights": a.lights.now(), "look": a.currentLook(), "island": a.cfg.get().Island, "notes": a.island.sharing(), "color": a.cfg.get().Color, "mode": a.cfg.get().Mode, "turnedOff": len(a.cfg.get().TurnedOff), "battery": a.link.tabletBattery(), "customUI": a.ui.custom(),
			"draw": a.cfg.draw(), "drawing": a.drawStatus(), "kits": a.kitState(), "clips": a.cfg.get().Clips, "shakes": a.shakeLevel(), "camOld": a.cfg.get().Camera && !cameraReady(), "tools": a.link.toolsState(),
		})
	})
	mux.HandleFunc("GET /apps", func(w http.ResponseWriter, r *http.Request) { reply(w, a.appList()); a.freshenApps() })
	mux.HandleFunc("PUT /keys", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Keys   []Key
			Follow *[]Rule
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !rightLength(len(in.Keys)) {
			fail(w, 400, fmt.Errorf("The keys couldn't be read."))
			return
		}
		keys, rules := in.Keys, a.cfg.rules()
		if in.Follow != nil {
			rules = *in.Follow
		}
		rules, err := checkRules(rules, len(keys))
		if err != nil {
			fail(w, 400, err)
			return
		}
		for i := range keys {
			if err := checkKey(&keys[i]); err != nil {
				fail(w, 400, err)
				return
			}
		}
		if err := a.cfg.update(func(c *Config) { c.Keys, c.Follow = keys, rules }); err != nil {
			fail(w, 500, fmt.Errorf("Your keys couldn't be saved: %w", err))
			return
		}
		a.keysChanged()
		reply(w, map[string]int{"rev": a.rev()})
	})
	mux.HandleFunc("PUT /draw/keys", func(w http.ResponseWriter, r *http.Request) {
		d := a.cfg.draw()
		d.Keys = nil
		if err := json.NewDecoder(r.Body).Decode(&d.Keys); err != nil {
			fail(w, 400, fmt.Errorf("The drawing keys couldn't be read."))
			return
		}
		if err := a.saveDraw(d); err != nil {
			fail(w, 400, err)
			return
		}
		reply(w, a.cfg.draw())
	})
	mux.HandleFunc("POST /draw/tried", func(w http.ResponseWriter, r *http.Request) { // the test box saw the pen
		var in struct {
			N         int
			Low, High float64
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		log.Printf("drawing: the test box saw a pen, %d points, pressure %.2f to %.2f", in.N, in.Low, in.High)
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /tablet", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Serial string `json:"serial"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if err := a.link.choose(in.Serial); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	do := func(path string, f func() (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			v, err := f()
			if err != nil {
				log.Printf("%s: %v", path, err)
				fail(w, 500, err)
				return
			}
			reply(w, v)
		})
	}
	ok := map[string]bool{"ok": true}
	do("/tablet/open", func() (any, error) {
		return ok, a.link.withTablet(func(s string) error { return a.link.connect(s) })
	})
	do("/tablet/lighten", func() (any, error) {
		n, err := a.link.lighten()
		return map[string]any{"names": n}, err
	})
	do("/tablet/restore", func() (any, error) { return ok, a.link.putBack() })
	do("/tablet/forget", func() (any, error) { return ok, a.link.forget() })
	do("/tablet/settings", func() (any, error) {
		return ok, a.link.withTablet(func(s string) error {
			_, err := shell(s, "am", "start", "-a", "android.settings.SETTINGS")
			return err
		})
	})
	mux.HandleFunc("POST /lockscreen", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if err := a.lockScreen(in.On); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, ok)
	})
	do("/quit", func() (any, error) {
		time.AfterFunc(200*time.Millisecond, a.quit)
		return ok, nil
	})
	mux.HandleFunc("POST /brightness", a.brightness)
	mux.HandleFunc("POST /look", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Color string `json:"color"`
			Mode  string `json:"mode"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if (in.Color != "" && lookColors[in.Color] == "") || (in.Mode != "" && in.Mode != "light" && in.Mode != "dark") {
			fail(w, 400, fmt.Errorf("Choose one of the colours."))
			return
		}
		if err := a.cfg.update(func(c *Config) { c.Color, c.Mode = in.Color, in.Mode }); err != nil {
			fail(w, 500, err)
			return
		}
		b, _ := json.Marshal(a.currentLook())
		a.look.send(b)
		reply(w, a.currentLook())
	})
	mux.HandleFunc("POST /island", func(w http.ResponseWriter, r *http.Request) {
		var in IslandSettings
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, 400, err)
			return
		}
		if err := a.cfg.update(func(c *Config) { c.Island = in }); err != nil {
			fail(w, 500, err)
			return
		}
		a.islandWants()
		a.island.tell(in)
		reply(w, ok)
	})
	mux.HandleFunc("POST /notify", func(w http.ResponseWriter, r *http.Request) {
		in := struct{ Title, Text string }{"It works", "This is a test notification from Perch."}
		_ = json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in)
		if in.Title == "" || len(in.Title) > 200 || len(in.Text) > 1000 {
			fail(w, 400, fmt.Errorf("Give it a short title and text."))
			return
		}
		if err := a.notify(in.Title, in.Text); err != nil {
			fail(w, 409, err)
			return
		}
		reply(w, ok)
	})
	do("/tablet/speed", func() (any, error) { return a.speedTest() })
	mux.HandleFunc("GET /tablet/screen.png", func(w http.ResponseWriter, r *http.Request) {
		b, err := a.link.screenshot()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("POST /autostart", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if err := a.setAutostart(in.On); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	return guard("8778", mux)
}

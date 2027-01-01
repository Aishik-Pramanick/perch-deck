//go:build !windows

// Stand-ins so the screens can be worked on without Windows. Values are made up.
package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type sampler struct{ rec *Recorder }

var demoVol, demoMute, demoMic = 42, false, true
var demoMu sync.Mutex // for everything the stand-ins remember

func ptr[T any](v T) *T { return &v }

func newSampler() *sampler { return &sampler{} }
func (sampler) sample(o *Snapshot, n int) {
	t := float64(time.Now().UnixMilli()) / 1000
	o.Time, o.Half, o.Date = "10:05", "AM", "Wednesday 30 December"
	o.CPU, o.GPU, o.Mem = ptr(34+18*math.Sin(t/5)), ptr(12+6*math.Sin(t/3)), ptr(71.0)
	if os.Getenv("DEMO") == "hot" {
		o.CPU, o.GPU, o.Mem, o.CPUTemp = ptr(97.0), nil, ptr(89.0), ptr(91.0)
	}
	o.MemTotal, o.MemUsed = 16<<30, uint64(12197000000)
	if os.Getenv("DEMO") != "hot" {
		o.GPUTemp, o.CPUTemp = ptr(47.0), ptr(48.0)
	}
	if *o.CPU > 40 {
		o.Busy = "Code"
	} else {
		o.Busy = ""
	}
	o.Down, o.Up = ptr(2.4e6), ptr(84e3)
	o.Disks = []Disk{{"C:", 214e9, 512e9}, {"D:", 1.1e12, 2e12}}
}
func audioState() (*int, bool, *bool) {
	demoMu.Lock()
	defer demoMu.Unlock()
	return ptr(demoVol), demoMute, ptr(demoMic)
}
func setVolume(l *int, m *bool) error {
	demoMu.Lock()
	defer demoMu.Unlock()
	if l != nil {
		demoVol = *l
	}
	if m != nil {
		demoMute = *m
	}
	return nil
}
func runAction(id string) (say, sign string, err error) {
	switch id {
	case "micmute":
		demoMu.Lock()
		demoMic = !demoMic
		demoMu.Unlock()
	case "lock":
		err = errors.New("Windows couldn't lock the PC.")
	case "awake":
		say, sign = "The PC stays awake", "awake"
	}
	return
}
func openTarget(t string) error { fmt.Println("open", t); return nil }
func sendKeys(v []uint16) error { fmt.Println("keys", v); penNote("keys %v", v); return nil }
func iconPNG(t string) []byte { // DEMO_ICONS names a file with "target=picture" on each line
	b, _ := os.ReadFile(os.Getenv("DEMO_ICONS"))
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, _ := strings.Cut(l, "="); k == t {
			p, _ := os.ReadFile(v)
			return p
		}
	}
	return nil
}
func defaultBrowser() string { return "" }
func installedApps() []AppEntry {
	if b, err := os.ReadFile(os.Getenv("DEMO_APPS")); err == nil { // one name on each line
		var out []AppEntry
		for _, n := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			out = append(out, AppEntry{n, "id:" + n})
		}
		return out
	}
	return []AppEntry{{"Arduino IDE", "a"}, {"Google Chrome", "b"}, {"Media Player", "m"}, {"Microsoft Edge", "e"}, {"Microsoft Store", "s"}, {"NVIDIA App", "n"},
		{"Outlook", "o"}, {"Paint", "p"}, {"Phone Link", "l"}, {"Snipping Tool", "t"}, {"Sticky Notes", "y"}, {"Terminal", "w"}, {"Visual Studio Code", "d"}}
}
func hasRunEntry() bool { return false }

func dropOldName() {}

// Sound, windows and the clipboard for design work.
var demoOuts = []Output{{"spk", "Speakers", "Realtek(R) Audio", "speaker", true, false}, {"hp", "Headphones", "Arctis Nova 5", "headphones", false, false}, {"mon", "LG ULTRAGEAR", "NVIDIA High Definition Audio", "screen", false, false}, {"spdif", "Digital Output", "High Definition Audio Device", "speaker", false, true}}
var demoApps = []AppSound{{Program{"exe:chrome.exe", "Google Chrome", "id:Google Chrome"}, 80, false, true}, {Program{"id:claude", "Claude", "https://claude.ai"}, 100, false, false},
	{Program{"exe:media.exe", "Media Player", "id:Media Player"}, 55, false, true}, {Program{"exe:phone.exe", "Phone Link", "id:Phone Link"}, 70, true, false}, {Program{"system", "Windows sounds", ""}, 35, false, false}}

func demoOutputs() []Output {
	if v := os.Getenv("DEMO_OUTS"); v != "" {
		n, _ := strconv.Atoi(v)
		return demoOuts[:n]
	}
	return demoOuts
}
func soundOutputs() ([]Output, error) {
	demoMu.Lock()
	defer demoMu.Unlock()
	return append([]Output(nil), demoOutputs()...), nil
}
func useOutput(id string) error {
	penNote("output %s", id)
	demoMu.Lock()
	defer demoMu.Unlock()
	for i := range demoOuts {
		demoOuts[i].On = demoOuts[i].ID == id
	}
	return nil
}
func outputName() string {
	demoMu.Lock()
	defer demoMu.Unlock()
	for _, o := range demoOutputs() {
		if o.On {
			return o.Name
		}
	}
	return ""
}
func soundApps() []AppSound {
	if os.Getenv("DEMO_SOUND") == "none" {
		return nil
	}
	return demoApps
}
func setAppSounds(want func(string) (*int, *bool)) error {
	for i, s := range demoApps {
		l, m := want(s.Match)
		if l != nil {
			demoApps[i].Level = *l
			penNote("level %s %d", s.Match, *l)
		}
		if m != nil {
			demoApps[i].Muted = *m
			penNote("muted %s %v", s.Match, *m)
		}
	}
	return nil
}

var demoHeld bool

func holdMute(on bool) error {
	demoMu.Lock()
	defer demoMu.Unlock()
	demoHeld = on
	penNote("hold mute %v", on)
	return nil
}
func levelNow(level int, muted bool) error {
	demoMu.Lock()
	defer demoMu.Unlock()
	demoVol, demoMute = level, muted
	return nil
}

// captureSound plays a tune for the tablet: two tones that never pause, so every gap can be found. The PC's
// clock is a little fast here (DEMO_DRIFT, in millionths), and DEMO_TUNE=off stands for a PC that plays nothing.
func captureSound(ctx context.Context, rate int, put func([]float32, float64)) {
	drift, _ := strconv.ParseFloat(os.Getenv("DEMO_DRIFT"), 64)
	start, sent := time.Now(), 0
	for ctx.Err() == nil {
		if b, _ := os.ReadFile(os.Getenv("DEMO_TUNE")); string(b) == "off" {
			time.Sleep(5 * time.Millisecond)
			start, sent = time.Now(), 0
			continue
		}
		for due := int(time.Since(start).Seconds() * float64(rate) * (1 + drift/1e6)); sent+rate/100 <= due; sent += rate / 100 {
			in := make([]float32, rate/100*2)
			for i := range rate / 100 {
				at := float64(sent+i) / float64(rate)
				in[i*2], in[i*2+1] = float32(.5*math.Sin(2*math.Pi*440*at)), float32(.5*math.Sin(2*math.Pi*1000*at))
			}
			vol, muted, _ := audioState()
			level := float64(*vol)
			if muted {
				level = 0
			}
			put(in, level)
		}
		time.Sleep(4 * time.Millisecond)
	}
}

// The app in front stands in a file, like "exe:photoshop.exe"; an empty file is the bare desktop.
func demoFront() string {
	b, _ := os.ReadFile(os.Getenv("DEMO_FRONT"))
	return strings.TrimSpace(string(b))
}
func frontApp() (string, bool) { return demoFront(), true }
func frontWindow() uintptr {
	n := uintptr(1)
	for _, c := range demoFront() {
		n = n*31 + uintptr(c)
	}
	return n
}
func openApps() []Program {
	return []Program{{"exe:chrome.exe", "Google Chrome", "id:Google Chrome"}, {"id:claude", "Claude", "https://claude.ai"}, {"exe:explorer.exe", "File Explorer", "explorer.exe"}, {"exe:photoshop.exe", "Adobe Photoshop 2026", "photoshop.exe"}}
}
func matchOf(id string) (string, error) {
	if strings.HasSuffix(id, "Terminal") {
		return "", errors.New("a launcher")
	}
	return "id:" + id, nil
}
func pasteText(s string) error { penNote("text %q", s); return nil }
func applyAutostart(on bool) (string, error) {
	if on {
		return "task", nil
	}
	return "", nil
}
func hideWindow(*exec.Cmd) {}
func showError(m string)   { fmt.Println(m) }
func runTray(*App, string) { select {} }

func upSeconds() int { return 0 }
func killOther()     {}

type svcConfig struct {
	Serial, ADBKey string
	Hour24         bool
}

func pcLocked() bool { b, _ := os.ReadFile(os.Getenv("DEMO_LOCK")); return string(b) == "locked" }
func serviceState() string {
	if os.Getenv("DEMO_LOCK") != "" {
		return "running"
	}
	return ""
}
func askAdmin(string) error                      { return errors.New("Only on Windows.") }
func userADBKey() string                         { return "" }
func hour24() bool                               { return false }
func enterOnSignIn() int                         { return 1 }
func installService(c svcConfig, a string) error { return nil }
func removeService() error                       { return nil }

// runService shows the lock screen for design work. The PIN is 2468.
func runService() {
	file := os.Getenv("DEMO_LOCK")
	f := newFront()
	f.session = func() string { b, _ := os.ReadFile(file); return string(b) }
	f.enter = func(s string) error {
		if s == "2468" {
			return os.WriteFile(file, []byte("open"), 0o600)
		}
		return nil
	}
	f.power = func(string) error { return nil }
	f.clock = func() (string, string, string) { return "10:05", "AM", "Wednesday 30 December" }
	go f.watch()
	fmt.Println(http.ListenAndServe(deckAddr, f.handler()))
}

func aboutProc(Proc) string { return "" }

// Drawing for design work: the pen and keys are written down, and the "screen" is a pattern.
var penLog []string
var penLogMu sync.Mutex

func penNote(f string, v ...any) {
	penLogMu.Lock()
	defer penLogMu.Unlock()
	penLog = append(penLog, fmt.Sprintf(f, v...))
	if p := os.Getenv("DEMO_PEN"); p != "" {
		if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			fmt.Fprintln(f, penLog[len(penLog)-1])
			f.Close()
		}
	}
}
func injectPen(e penEvent, mouse bool) error {
	if !e.again {
		penNote("%s %d %d %.2f right=%v mouse=%v", [...]string{"hover", "down", "move", "up", "leave"}[e.step], e.x, e.y, e.pressure, e.right, mouse)
	}
	return nil
}
func penCounts() (int, int) { return 0, 0 }
func windowsLook() (Look, bool) {
	b, _ := os.ReadFile(os.Getenv("DEMO_LOOK")) // like "#0078d4 light"
	p := strings.Fields(string(b))
	if len(p) == 0 {
		return defaultLook, true
	}
	return Look{Accent: p[0], Light: len(p) > 1 && p[1] == "light"}, true
}
func monitorNames() map[string]string { return map[string]string{"1": "LG ULTRAGEAR", "2": "HP 24mh"} }

var demoLight sync.Map

func init() {
	if v, err := strconv.Atoi(os.Getenv("DEMO_TABLET")); err == nil {
		tabletLevel = func(l *Link) (int, bool) {
			if b := l.cfg.get().Brightness; b > 0 {
				return b, true
			}
			return v, true
		}
	}
}

func readCable(id string) (int, error) {
	if id == "2" && os.Getenv("DEMO") == "hot" {
		return 0, errors.New("the monitor doesn't take brightness orders (DDC/CI)")
	}
	v, _ := demoLight.LoadOrStore(id, map[string]int{"1": 72, "2": 60}[id])
	return v.(int), nil
}
func writeCable(id string, percent int) error {
	time.Sleep(60 * time.Millisecond)
	demoLight.Store(id, percent)
	penNote("light %s %d", id, percent)
	return nil
}
func dimScreen(s Screen, percent int) { penNote("dim %s %d", s.ID, percent) }
func injectTouch(all []finger) error {
	s := ""
	for _, f := range all {
		s += fmt.Sprintf(" %d:%s %d %d", f.slot, [...]string{"down", "move", "up"}[f.step], f.x, f.y)
	}
	penNote("touch%s", s)
	return nil
}
func chime() { penNote("chime") }

// startPeek plays back what a file says, line by line, as if the helper had said it.
func startPeek() (io.WriteCloser, io.Reader, func(), error) {
	r, w := io.Pipe()
	stop := make(chan struct{})
	go func() {
		at := 0
		for {
			b, _ := os.ReadFile(os.Getenv("DEMO_ISLAND"))
			if len(b) > at {
				_, _ = w.Write(b[at:])
				at = len(b)
			}
			select {
			case <-stop:
				_ = w.Close()
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}()
	return demoOrders{}, r, sync.OnceFunc(func() { close(stop) }), nil
}

type demoOrders struct{}

func (demoOrders) Write(b []byte) (int, error) {
	penNote("order %s", strings.TrimSpace(string(b)))
	return len(b), nil
}
func (demoOrders) Close() error              { return nil }
func runPeek()                               {}
func holdKeys(vks []uint16, down bool) error { penNote("hold %v %v", vks, down); return nil }
func turnWheel(n int) error                  { penNote("wheel %d", n); return nil }
func screens() []Screen {
	all := []Screen{{ID: "1", Name: "Main screen", W: 1920, H: 1080, Main: true}, {ID: "2", Name: "Screen 2", X: 1920, W: 2560, H: 1440}}
	tidyNames(all, monitorNames())
	return all
}
func screenShot(sc Screen, w, h int, img *image.RGBA) (*image.RGBA, error) {
	if img == nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	t := int(time.Now().UnixMilli()/2000) % 5
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{243, 243, 243, 255}
			if y > h-h/22 || y < h/28 {
				c = color.RGBA{225, 229, 236, 255}
			} else if x > w/8 && x < w*7/8 && y > h/8 && y < h*7/8 {
				c = color.RGBA{255, 255, 255, 255}
			}
			if x/20 == 10+t && y/20 == 14 {
				c = color.RGBA{200, 60, 60, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img, nil
}

func listInStart(string) {}

// The touchpad, copied texts and open apps for design work.
var (
	madeUp       = image.Pt(960, 540)
	madeUpHidden bool
)

func cursorAt() (image.Point, bool, bool) { return madeUp, !madeUpHidden, true }
func desks() []image.Rectangle {
	return []image.Rectangle{image.Rect(0, 0, 2560, 1440), image.Rect(2560, 180, 4480, 1260)}
}
func placeMouse(x, y int) error {
	penNote("mouse %d %d", x-madeUp.X, y-madeUp.Y)
	madeUp = image.Pt(x, y)
	return nil
}
func moveMouse(x, y int) error      { penNote("mouse %d %d", x, y); return nil }
func pressMouse(flags uint32) error { penNote("button %#x", flags); return nil }
func rollMouse(x, y int) error      { penNote("roll %d %d", x, y); return nil }
func plainUp(vk uint16) error       { penNote("up %d", vk); return nil }
func typeText(s string) error       { penNote("type %q", s); return nil }
func capsTurns(rune) bool           { return false }
func keyWith(r rune) (vk uint16, shift, ok bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return uint16(r - 32), false, true
	case r >= 'A' && r <= 'Z':
		return uint16(r), true, true
	case r >= '0' && r <= '9':
		return uint16(r), false, true
	case r == '!':
		return '1', true, true
	case r == ' ':
		return 0x20, false, true
	}
	return 0, false, false
}

// clipboard text comes from a file that DEMO_CLIP names.
func clipNumber() uint32 {
	st, err := os.Stat(os.Getenv("DEMO_CLIP"))
	if err != nil {
		return 0
	}
	return uint32(st.ModTime().UnixNano() / 1e6)
}
func copiedText() (string, bool) {
	b, err := os.ReadFile(os.Getenv("DEMO_CLIP"))
	return string(b), err == nil
}

// appWindows are the lines of the file that DEMO_WINDOWS names, like "exe:chrome.exe", the one on top first.
func appWindows() (out []appWindow) {
	b, _ := os.ReadFile(os.Getenv("DEMO_WINDOWS"))
	for i, l := range strings.Fields(string(b)) {
		out = append(out, appWindow{h: uintptr(i + 1), match: l})
	}
	return
}
func rootWindow(h uintptr) uintptr      { return h }
func raiseWindow(h uintptr) bool        { penNote("raise %d", h); return true }
func startWatcher()                     {}
func runWatcher(pid uint32, dir string) {}
func windowsName() string               { return "Windows 11 Pro 25H2 (26200.1)" }

func installCamera() error        { return nil }
func cameraReady() bool           { return true }
func (a *App) addCamera() error   { return a.startCamera() }
func (a *App) startCamera() error { return nil }
func (a *App) dropCamera()        {}
func (a *App) watchMic() { // DEMO_EYE is a file that says who looks and who listens
	var end func()
	for was := ""; ; time.Sleep(200 * time.Millisecond) {
		b, _ := os.ReadFile(os.Getenv("DEMO_EYE"))
		if string(b) == was {
			continue
		}
		was = string(b)
		looks, hears, _ := strings.Cut(was, "|")
		if end != nil {
			end()
			end = nil
		}
		if looks != "" {
			end = a.lookThrough(looks)
		}
		a.eye.mu.Lock()
		a.eye.hears = hears
		a.eye.mu.Unlock()
		a.tellEye()
	}
}
func micCable() string { return demoCable }

var demoCable = os.Getenv("DEMO_CABLE")

// DEMO_VOLUME is a file with "level muted", as if somebody pressed the volume keys.
func hearVolume(came func(level int, muted bool), _ func() bool) {
	for was := ""; os.Getenv("DEMO_VOLUME") != ""; time.Sleep(5 * time.Millisecond) {
		b, _ := os.ReadFile(os.Getenv("DEMO_VOLUME"))
		if string(b) == was {
			continue
		}
		was = string(b)
		var level int
		var muted bool
		if n, _ := fmt.Sscan(was, &level, &muted); n == 2 {
			_ = setVolume(&level, &muted)
			came(level, muted)
		}
	}
}
func volumeSettled() {}

func askPowerDisplay(string) (string, error) { return "", errNoPartner }
func powerDisplayIDs() map[string]string     { return nil }
func renewPowerDisplay() error               { return nil }
func powerDisplaySaved() string              { return "" }
func powerDisplayOpen() bool                 { return false }

func steadySteps(every time.Duration) (wait, end func()) {
	t := time.NewTicker(every)
	return func() { <-t.C }, t.Stop
}

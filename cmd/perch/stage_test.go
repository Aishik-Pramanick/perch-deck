//go:build !windows

package main

import (
	"bytes"
	"context"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// listen is the tablet's app: it fetches the sound and drops it.
func listen(t *testing.T, h http.Handler) (stop func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { r.Host = "localhost:8777"; h.ServeHTTP(w, r) }))
	ctx, cancel := context.WithCancel(context.Background())
	r, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/audio?rate=48000", nil)
	r.Header.Set("X-PC-Deck", "1")
	res, err := http.DefaultClient.Do(r)
	if err != nil || res.StatusCode != 200 {
		t.Fatal(err, res)
	}
	go func() { _, _ = io.Copy(io.Discard, res.Body) }()
	return func() { cancel(); srv.CloseClientConnections(); srv.Close() }
}

func held() bool { demoMu.Lock(); defer demoMu.Unlock(); return demoHeld }

func volumeIs(level int, muted bool) bool { l, m, _ := audioState(); return *l == level && m == muted }

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("waited in vain:", what)
}

func TestTabletSpeaker(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("DEMO_PEN", log)
	did := func() string { b, _ := os.ReadFile(log); return string(b) }
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	defer useOutput("spk")
	h := a.deckHandler()
	a.startStage()
	if c, s := ask(h, "POST", "/sound", "8777", `{"output":"tablet"}`); c != 409 || !strings.Contains(s, "connected") {
		t.Fatal(c, s)
	}
	if c, _ := ask(h, "GET", "/audio", "8777", ""); c != 409 { // nobody asked for it
		t.Fatal(c)
	}
	r := httptest.NewRequest("GET", "/audio", nil) // a website in a browser can't send the header
	r.Host = "localhost:8777"
	w := httptest.NewRecorder()
	if h.ServeHTTP(w, r); w.Code != 403 {
		t.Fatal(w.Code)
	}

	a.setStage(onTablet)
	stop := listen(t, h)
	until(t, "silence on the PC", func() bool { return strings.Contains(did(), "output spdif") && a.cfg.get().SoundBack == "spk" })
	var o Snapshot
	if a.correct(&o); o.Output != "Tablet" {
		t.Fatal(o.Output)
	}
	// Somebody chooses the headphones in Windows: that ends it, and nothing is put back.
	_ = useOutput("hp")
	until(t, "the end of it", func() bool { m, _ := a.stage.now(); return m == "" })
	if c := a.cfg.get(); c.SoundBack != "" || c.Sound != "" || strings.Count(did(), "output spk") != 0 {
		t.Fatalf("%+v %s", c.SoundBack, did())
	}
	stop()

	// Without a spare output, the speaker itself is muted, and its volume still counts.
	_ = useOutput("spk")
	t.Setenv("DEMO_OUTS", "2")
	a.setStage(onTablet)
	stop = listen(t, h)
	until(t, "a muted speaker", func() bool { return held() })
	o.Muted = true
	if a.correct(&o); o.Muted {
		t.Fatal("the volume card shows our own mute")
	}
	if a.changeVolume(ptr(33), nil) != nil || !volumeIs(33, true) {
		t.Fatal("the volume")
	}
	if a.changeVolume(nil, ptr(true)); true {
		if _, off := a.trim(); !off {
			t.Fatal("the mute button does nothing")
		}
	}
	_ = levelNow(42, false)
	stop()
	until(t, "sound without the tablet", func() bool { return !held() && a.cfg.get().SoundBack == "" })
	if a.cfg.get().Sound != onTablet {
		t.Fatal("the choice is gone")
	}
	a.setStage("")
}

func TestSpeakerComesBackAfterACrash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	_ = loadConfig(path).update(func(c *Config) { c.SoundBack = "spk" })
	defer useOutput("spk")
	_ = useOutput("spdif") // as the program that crashed left it
	a := newApp(loadConfig(path))
	defer func() { a.cfg.mu.Lock(); a.cfg.path = ""; a.cfg.mu.Unlock() }() // it keeps looking for the speaker after the test
	a.startStage()
	if outputName() != "Speakers" || a.cfg.get().SoundBack != "" {
		t.Fatal(outputName(), a.cfg.get().SoundBack)
	}
	// A speaker that isn't plugged in now is chosen as soon as it is.
	_ = useOutput("spdif")
	_ = a.cfg.update(func(c *Config) { c.SoundBack = "usb" })
	a.speakerBack()
	if a.cfg.get().SoundBack != "usb" || outputName() != "Digital Output" {
		t.Fatal("given up", a.cfg.get().SoundBack, outputName())
	}
}

func TestSamples(t *testing.T) {
	if b := packSound([]float32{1, -1, 2, 0}, 1, 1); !bytes.Equal(b, []byte{0xff, 0x7f, 0x01, 0x80, 0xff, 0x7f, 0, 0}) {
		t.Fatal(b)
	}
	if loudness(100) != 1 || loudness(0) != 0 || loudness(50) < .29 || loudness(50) > .32 {
		t.Fatal(loudness(50))
	}
	// 44.1 kHz with six channels becomes 48 kHz stereo, whatever the size of the packets.
	var fit adapter
	var out []float32
	sent := 0
	for _, n := range []int{441, 100, 7, 1, 892, 441, 441, 2000} {
		in := make([]float32, n*6)
		for i := range n {
			in[i*6], in[i*6+1] = float32(math.Sin(2*math.Pi*440*float64(sent)/44100)), .25
			sent++
		}
		out = append(out, fit.stereo(in, 6, 44100, 48000)...)
	}
	if n := len(out) / 2; math.Abs(float64(n)-float64(sent)*48000/44100) > 2 {
		t.Fatal(n, sent)
	}
	w := 2 * math.Pi * 440 / 48000
	for i := 4; i+2 < len(out)/2; i++ {
		if r := math.Abs(float64(out[i*2+2]) - 2*math.Cos(w)*float64(out[i*2]) + float64(out[i*2-2])); r > .003 || out[i*2+1] != .25 {
			t.Fatal("a jump at", i, r)
		}
	}
}

func TestBeforeOrAfterTheVolume(t *testing.T) {
	at := time.Now()
	for _, x := range []struct{ guess, truth bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		d := turnedDown{already: x.guess}
		for i := range 400 {
			loud, factor := .2+.1*math.Sin(float64(i)), .1
			heard := loud * 1.3 // two apps together
			if x.truth {
				heard *= factor
			}
			d.hear(float32(heard))
			d.compareAt(at.Add(time.Duration(i)*40*time.Millisecond), loud, factor)
		}
		if !d.done || d.already != x.truth {
			t.Fatalf("%+v: %+v", x, d)
		}
	}
	d := turnedDown{}
	for i := range 400 {
		d.hear(.5)
		d.compareAt(at.Add(time.Duration(i)*40*time.Millisecond), .5, .9)
	}
	if d.done {
		t.Fatal("decided although the volume is nearly full")
	}
}

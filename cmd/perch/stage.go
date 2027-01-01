package main

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The tablet as a speaker. Its app fetches GET /audio and gets the PC's sound as plain samples for as long as
// it listens. "both" plays through the PC's speaker as well. With "tablet" the PC itself has to be silent:
// Windows then plays into an output that nothing is connected to, or into the muted speaker without one.

const (
	onTablet = "tablet"
	onBoth   = "both"

	packets  = 60              // of 10 ms, kept for a tablet that is slow for a moment
	patience = 3 * time.Second // without the tablet, before the PC's own speaker comes back
)

// Stage is where the sound goes.
type Stage struct {
	feed Feed // tells the page on the tablet whether to listen

	mu       sync.Mutex
	mode     string // "", onTablet or onBoth
	listener *listener
	left     time.Time // when the last one went
	carrier  string    // the silent output in use
	strange  int       // looks in a row that found another output in use
	hushed   bool      // the mute button, while the PC's own mute is taken
	kick     chan struct{}
}

type listener struct {
	out  chan []byte
	stop context.CancelFunc
	lost int
}

// send keeps the newest sound when the tablet can't follow.
func (l *listener) send(b []byte) {
	for {
		select {
		case l.out <- b:
			return
		default:
		}
		select {
		case <-l.out:
			l.lost++
		default:
		}
	}
}

func (s *Stage) now() (mode string, listening bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode, s.listener != nil
}

func (a *App) startStage() {
	a.stage.kick = make(chan struct{}, 1)
	a.speakerBack() // from a run that ended while the PC was silent
	if m := a.cfg.get().Sound; m == onTablet || m == onBoth {
		a.setStage(m)
	} else {
		a.setStage("")
	}
	go func() {
		for {
			select {
			case <-a.stage.kick:
			case <-time.After(400 * time.Millisecond):
			}
			a.lookAfterSound()
		}
	}()
}

func (a *App) setStage(mode string) {
	s := &a.stage
	s.mu.Lock()
	s.mode, s.strange = mode, 0
	s.left = time.Now()
	s.mu.Unlock()
	if a.cfg.get().Sound != mode {
		_ = a.cfg.update(func(c *Config) { c.Sound = mode })
	}
	s.feed.send([]byte(fmt.Sprintf(`{"on":%v}`, mode != "")))
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// lookAfterSound makes the PC silent while only the tablet plays, and lets it speak again when the tablet is gone.
func (a *App) lookAfterSound() {
	s := &a.stage
	s.mu.Lock()
	mode, there, silent := s.mode, s.listener != nil, s.carrier != ""
	waited := time.Since(s.left)
	s.mu.Unlock()
	switch {
	case mode == onTablet && there && !silent:
		if err := a.silencePC(); err != nil {
			log.Printf("tablet speaker: %v", err)
			a.setStage("")
		}
	case silent && (mode != onTablet || !there && waited > patience):
		a.speakerBack()
	case !silent && a.cfg.get().SoundBack != "" && !(mode == onTablet && there):
		a.speakerBack() // it wasn't plugged in the last time
	case silent && !a.stillSilent():
		log.Print("tablet speaker: another output was chosen in Windows")
		s.mu.Lock()
		s.carrier = ""
		s.mu.Unlock()
		_ = a.cfg.update(func(c *Config) { c.SoundBack, c.SoundMuted = "", false })
		a.setStage("")
	}
}

const mutedSpeaker = "muted" // the carrier when no spare output exists

func (a *App) silencePC() error {
	all, err := soundOutputs()
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(o Output) bool { return o.On })
	if at < 0 {
		return errNoOutput
	}
	if all[at].Spare && a.cfg.get().SoundBack != "" { // still silent from before
		a.stage.mu.Lock()
		a.stage.carrier, a.stage.strange = all[at].ID, 0
		a.stage.mu.Unlock()
		return nil
	}
	was, spare := all[at], slices.IndexFunc(all, func(o Output) bool { return o.Spare && !o.On })
	how := mutedSpeaker
	if spare >= 0 {
		how = all[spare].ID
	}
	// Written down first: whatever happens from here on, the next start brings the speaker back.
	if err := a.cfg.update(func(c *Config) { c.SoundBack, c.SoundMuted = was.ID, spare < 0 }); err != nil {
		return err
	}
	if spare >= 0 {
		level, muted, _ := audioState()
		if err := useOutput(how); err != nil {
			_ = a.cfg.update(func(c *Config) { c.SoundBack = "" })
			return err
		}
		if level != nil { // the volume stays as it was
			_ = levelNow(*level, muted)
		}
	} else if err := holdMute(true); err != nil {
		return err
	}
	a.stage.mu.Lock()
	a.stage.carrier, a.stage.strange, a.stage.hushed = how, 0, false
	a.stage.mu.Unlock()
	log.Printf("tablet speaker: the PC is silent, %s (%s) waits", was.Name, was.Of)
	a.stats.poke()
	return nil
}

// speakerBack undoes silencePC, also for an earlier run of the program.
func (a *App) speakerBack() {
	s := &a.stage
	s.mu.Lock()
	s.carrier = ""
	s.mu.Unlock()
	c := a.cfg.get()
	if c.SoundBack == "" {
		return
	}
	if c.SoundMuted {
		if err := holdMute(false); err != nil {
			log.Printf("tablet speaker: %v", err)
		}
	} else if all, err := soundOutputs(); err == nil {
		spare := slices.ContainsFunc(all, func(o Output) bool { return o.On && o.Spare })
		there := slices.ContainsFunc(all, func(o Output) bool { return o.ID == c.SoundBack })
		if !there {
			if spare { // a USB speaker that isn't plugged in yet: look again later
				return
			}
		} else if spare {
			level, muted, _ := audioState()
			if err := useOutput(c.SoundBack); err != nil {
				log.Printf("tablet speaker: %v", err)
				return
			}
			if level != nil {
				_ = levelNow(*level, muted)
			}
		}
	}
	_ = a.cfg.update(func(c *Config) { c.SoundBack, c.SoundMuted = "", false })
	log.Print("tablet speaker: the PC's own speaker is back")
	a.stats.poke()
}

// stillSilent is false when somebody chose another output in Windows. One look can fall into a change.
func (a *App) stillSilent() bool {
	s := &a.stage
	s.mu.Lock()
	carrier := s.carrier
	s.mu.Unlock()
	if carrier == mutedSpeaker {
		return true
	}
	all, err := soundOutputs()
	ok := err != nil || slices.ContainsFunc(all, func(o Output) bool { return o.On && o.ID == carrier })
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok {
		s.strange = 0
		return true
	}
	s.strange++
	return s.strange < 3
}

// outputs is Windows' list with the tablet in front.
func (a *App) outputs() ([]Output, error) {
	all, err := soundOutputs()
	if err != nil {
		return nil, err
	}
	mode, _ := a.stage.now()
	back, beside := a.cfg.get().SoundBack, "With the PC’s speaker"
	for i, o := range all {
		if (o.On && !o.Spare || o.ID == back) && o.Of+o.Name != "" {
			beside = "With " + cmp.Or(o.Of, o.Name)
		}
		if mode != "" {
			all[i].On = false
		}
	}
	return append([]Output{{ID: onTablet, Name: "Tablet", Of: "Its own speakers", Kind: "tablet", On: mode == onTablet},
		{ID: onBoth, Name: "Both", Of: beside, Kind: "both", On: mode == onBoth}}, all...), nil
}

// playOnTablet waits a moment for the tablet, so a tap says at once whether it worked.
func (a *App) playOnTablet(mode string) (say, sign string, err error) {
	before, _ := a.stage.now()
	if a.onTablet.Load() == 0 {
		return "", "", errors.New("The tablet isn’t connected.")
	}
	a.setStage(mode)
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if _, there := a.stage.now(); there {
			log.Printf("sound: playing on %s", mode)
			if mode == onBoth {
				return "PC and tablet", "both", nil
			}
			return "Tablet", "tablet", nil
		}
	}
	a.setStage(before)
	return "", "", errors.New("The tablet’s app didn’t answer. Unplug the cable, plug it in again and try once more.")
}

// correct puts into the readings what Windows can't know: that the tablet is the speaker.
func (a *App) correct(o *Snapshot) {
	s := &a.stage
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.mode {
	case onTablet:
		o.Output = "Tablet"
	case onBoth:
		o.Output = "Both"
	}
	if s.carrier == mutedSpeaker {
		o.Muted = s.hushed
	}
}

// changeVolume is what the volume card does. While the PC is silent because it is muted, the mute button
// counts for the tablet, and the level is set without pressing keys, which would end Windows' mute.
func (a *App) changeVolume(level *int, muted *bool) error {
	s := &a.stage
	s.mu.Lock()
	own := s.carrier == mutedSpeaker
	if own && muted != nil {
		s.hushed = *muted
	}
	s.mu.Unlock()
	if !own {
		return setVolume(level, muted)
	}
	if level == nil {
		return nil
	}
	return levelNow(min(100, max(0, *level)), true)
}

// leave gives the PC its speaker back before the program ends. The choice stays for the next start.
func (a *App) leave() {
	a.dropCamera()
	a.stage.mu.Lock()
	a.stage.mode = ""
	a.stage.mu.Unlock()
	a.speakerBack()
}

// loudness turns a slider into a factor the way ears expect it.
func loudness(percent float64) float32 {
	return float32(math.Pow(math.Max(0, math.Min(100, percent))/100, 1.7))
}

func (s *Store) tabletPart() (sound string, less int, muted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c.Sound, s.c.TabletLess, s.c.TabletMuted
}

// trim is the tablet's part when both play.
func (a *App) trim() (level int, muted bool) {
	sound, less, off := a.cfg.tabletPart()
	if sound != onBoth {
		a.stage.mu.Lock()
		defer a.stage.mu.Unlock()
		return 100, a.stage.hushed && a.stage.carrier == mutedSpeaker
	}
	return 100 - less, off
}

// packSound writes stereo samples as 16-bit numbers. The factor glides, so a volume change makes no noise.
func packSound(in []float32, from, to float32) []byte {
	out := make([]byte, len(in)*2)
	n := float32(max(1, len(in)/2))
	for i, v := range in {
		g := from + (to-from)*float32(i/2)/n
		x := math.Round(float64(v*g) * 32767)
		binary.LittleEndian.PutUint16(out[i*2:], uint16(int16(math.Max(-32768, math.Min(32767, x)))))
	}
	return out
}

func (a *App) audio(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-PC-Deck") != "1" { // no website may listen, or become the PC's speaker
		http.Error(w, "refused", http.StatusForbidden)
		return
	}
	rate, _ := strconv.Atoi(r.URL.Query().Get("rate"))
	if rate != 44100 {
		rate = 48000
	}
	s := &a.stage
	ctx, stop := context.WithCancel(r.Context())
	defer stop()
	l := &listener{out: make(chan []byte, packets), stop: stop}
	s.mu.Lock()
	if s.mode == "" {
		s.mu.Unlock()
		http.Error(w, "not now", http.StatusConflict)
		return
	}
	if s.listener != nil {
		s.listener.stop() // the app started anew and its old line isn't closed yet
	}
	s.listener = l
	s.mu.Unlock()
	log.Printf("tablet speaker: listening at %d Hz", rate)
	select {
	case s.kick <- struct{}{}:
	default:
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		gain := float32(0)
		captureSound(ctx, rate, func(in []float32, level float64) {
			t, off := a.trim()
			want := loudness(float64(t))
			if level >= 0 { // below zero, Windows has turned it down already
				want *= loudness(level)
			}
			if off {
				want = 0
			}
			l.send(packSound(in, gain, want))
			gain = want
		})
	}()
	defer func() {
		stop()
		<-ended
		s.mu.Lock()
		if s.listener == l {
			s.listener, s.left = nil, time.Now()
		}
		s.mu.Unlock()
		log.Printf("tablet speaker: stopped listening, %d packets were too late", l.lost)
	}()

	w.Header().Set("Content-Type", "application/octet-stream")
	c := http.NewResponseController(w)
	_ = c.Flush()
	look := time.NewTicker(300 * time.Millisecond)
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
			if m, _ := s.now(); m == "" {
				return
			}
		case b := <-l.out:
			_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := w.Write(b); err != nil {
				return
			}
			_ = c.Flush()
		}
	}
}

func (a *App) stageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /audio", a.audio)
	mux.HandleFunc("POST /audio/told", func(w http.ResponseWriter, r *http.Request) { // how it goes, from the tablet's app
		b, _ := io.ReadAll(io.LimitReader(r.Body, 600))
		var in struct{ Text string }
		if json.Unmarshal(b, &in) == nil {
			log.Printf("tablet speaker: %.400s", strings.Join(strings.Fields(in.Text), " "))
		}
		reply(w, map[string]bool{"ok": true})
	})
}

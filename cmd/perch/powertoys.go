package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Partner is Power Display, the brightness tool of Microsoft PowerToys. Both programs send orders to the same
// monitors, so each has to hear what the other one did. Power Display answers the questions of its own command
// line tool on a pipe, and that is what Perch uses.
type Partner struct {
	ask   func(line string) (answer string, err error)
	ids   func() map[string]string // its name for each monitor, in small letters, and our ID for the same one
	renew func() error             // its sliders only move to a new value after this signal
	saved func() string            // changes when it has saved something
	open  func() bool              // its window is on the screen

	talk sync.Mutex // one question at a time; also guards the rest
	has  map[string]int
	name map[string][]string // its names by our ID
	said map[string]bool
	no   map[string]int // levels that it refused

	timerMu sync.Mutex
	timer   *time.Timer
}

func newPartner() *Partner {
	return &Partner{ask: askPowerDisplay, ids: powerDisplayIDs, renew: renewPowerDisplay, saved: powerDisplaySaved, open: powerDisplayOpen}
}

var errNoPartner = errors.New("Power Display isn't running")

type partnerAnswer struct {
	IsError bool
	Error   struct{ Code, Detail, Value string }

	Monitors []struct {
		Monitor  struct{ ID, Name string }
		Settings []struct {
			Setting, Display string
			Supported        bool
		}
	}
}

func (p *Partner) question(q any) (a partnerAnswer, err error) {
	b, _ := json.Marshal(q)
	s, err := p.ask(string(b))
	if err != nil {
		return a, err
	}
	if err = json.Unmarshal([]byte(s), &a); err == nil && a.IsError {
		err = fmt.Errorf("it answered %s %s %s", a.Error.Code, a.Error.Value, a.Error.Detail)
	}
	return a, err
}

func (p *Partner) once(what string, args ...any) {
	s := fmt.Sprintf(what, args...)
	if p.said == nil {
		p.said = map[string]bool{}
	}
	if !p.said[s] && len(p.said) < 40 {
		p.said[s] = true
		log.Print("Power Display: ", s)
	}
}

// read returns what its sliders are set to, by our IDs.
func (p *Partner) read() (map[string]int, error) {
	a, err := p.question(map[string]any{"version": "1.0", "command": "get", "get": map[string]string{"settingFilter": "brightness"}})
	if err != nil {
		if !errors.Is(err, errNoPartner) {
			p.once("no answer: %v", err)
		}
		return nil, err
	}
	out, ids := map[string]int{}, p.ids()
	p.name = map[string][]string{}
	for _, m := range a.Monitors {
		id, ok := ids[strings.ToLower(m.Monitor.ID)]
		for _, s := range m.Settings {
			if v, err := strconv.Atoi(strings.TrimSuffix(s.Display, "%")); ok && err == nil && s.Supported && s.Setting == "brightness" {
				out[id] = min(100, max(0, v))
				p.name[id] = append(p.name[id], m.Monitor.ID)
			}
		}
	}
	p.once("found, with %d of its %d monitors", len(out), len(a.Monitors))
	return out, nil
}

// write passes a level on. The caller holds talk.
func (p *Partner) write(id string, v int) {
	for _, name := range p.name[id] {
		if _, err := p.question(map[string]any{"version": "1.0", "command": "set", "set": map[string]any{"monitorId": name, "setting": "brightness", "rawValue": strconv.Itoa(v)}}); err != nil {
			p.once("didn't take a level: %v", err)
			if p.no[id] = v; errors.Is(err, errNoPartner) {
				p.has = nil // it was closed; when it comes back, it starts anew
			}
			return
		}
		p.has[id] = v
		p.renewSoon()
	}
}

// tell is for a change that was made here. Without Power Display it does nothing.
func (p *Partner) tell(id string, v int) {
	if p == nil {
		return
	}
	p.talk.Lock()
	defer p.talk.Unlock()
	if was, ok := p.has[id]; ok && was != v {
		p.write(id, v)
	}
}

// renewSoon waits for the other monitors, because the signal makes it build all of its sliders again.
func (p *Partner) renewSoon() {
	p.timerMu.Lock()
	defer p.timerMu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(150*time.Millisecond, func() {
		if err := p.renew(); err != nil {
			p.talk.Lock()
			p.once("its sliders can't be told: %v", err)
			p.talk.Unlock()
		}
	})
}

const ownChange = 1500 * time.Millisecond // a change from here takes that long to get there

// meet compares both programs. What was moved over there is taken over. Where they differ for another reason, for
// example after somebody used the buttons of the monitor, the monitor itself knows. It says whether all is settled.
func (l *Lights) meet() (settled bool) {
	p := l.partner
	p.talk.Lock()
	defer p.talk.Unlock()
	now, err := p.read()
	if err != nil {
		p.has = nil // it starts anew
		return !errors.Is(err, errNoPartner)
	}
	if p.has == nil {
		p.has, p.no = map[string]int{}, map[string]int{}
	}
	settled = true
	var ask []Light
	l.mu.Lock()
	moved := false
	for i := range l.list {
		r := &l.list[i]
		v, ok := now[r.ID]
		if !ok || r.How != "cable" {
			continue
		}
		if time.Since(l.own[r.ID]) < ownChange {
			settled = false
			if _, known := p.has[r.ID]; !known {
				p.has[r.ID] = v
			}
			continue
		}
		was, known := p.has[r.ID]
		p.has[r.ID] = v
		switch {
		case v == r.Level:
		case known && v != was:
			p.once("%s moved there to %d%%", r.Name, v)
			r.Level, l.moved, moved = v, time.Now(), true
		default:
			if no, ok := p.no[r.ID]; !ok || no != r.Level {
				ask = append(ask, *r)
			}
		}
	}
	if moved {
		l.tell()
	}
	l.mu.Unlock()
	for _, r := range ask {
		is, err := l.read(r.ID)
		if err != nil {
			continue
		}
		v := now[r.ID]
		if is >= v-1 && is <= v+1 { // rounded differently at most
			is = v
		}
		l.mu.Lock()
		if time.Since(l.own[r.ID]) < ownChange {
			settled = false
			l.mu.Unlock()
			continue
		}
		for i := range l.list {
			if l.list[i].ID == r.ID && l.list[i].Level != is {
				l.list[i].Level = is
				l.tell()
			}
		}
		l.mu.Unlock()
		if is != v {
			p.once("%s showed %d%% there, the monitor says %d%%", r.Name, v, is)
			p.write(r.ID, is)
		}
	}
	return settled
}

// withPartner watches Power Display for as long as somebody looks at the deck.
func (l *Lights) withPartner(watched func() bool) {
	stamp, again := "", true
	var seen, tried time.Time
	for {
		time.Sleep(300 * time.Millisecond)
		if !watched() {
			again = true
			continue
		}
		l.mu.Lock()
		looked := l.at
		l.mu.Unlock()
		if l.partner.open() {
			seen = time.Now()
		}
		now := l.partner.saved()
		l.partner.talk.Lock()
		there := l.partner.has != nil
		l.partner.talk.Unlock()
		switch {
		case looked.IsZero(): // our own monitors first
			continue
		case !there && time.Since(tried) > 5*time.Second, there && (again || now != stamp || looked.After(tried) || time.Since(seen) < 2*time.Second):
		default:
			continue
		}
		stamp, tried = now, time.Now()
		again = !l.meet()
	}
}

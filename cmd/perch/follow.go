package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Program is an app as its windows show it. Match tells it apart from others: "exe:photoshop.exe", or
// "id:…" for an app from the Microsoft Store. Icon is the thing whose icon stands for it.
type Program struct {
	Match string `json:"match"`
	Name  string `json:"name"`
	Icon  string `json:"icon"`
}

// Rule opens a page of keys while an app is in front. The first page is number 0.
type Rule struct {
	Page int `json:"page"`
	Program
}

const maxRules = 40

func checkRules(rules []Rule, keys int) ([]Rule, error) {
	pages := 1 + (keys-slotCount)/appSlots
	out := []Rule{}
	for _, r := range rules {
		r.Name = strings.TrimSpace(r.Name)
		if n := []rune(r.Name); len(n) > 60 {
			r.Name = string(n[:60])
		}
		kind, rest, _ := strings.Cut(r.Match, ":")
		if (kind != "exe" && kind != "id") || rest == "" || len(r.Match) > 400 || len(r.Icon) > 1000 || r.Name == "" {
			return nil, errors.New("That app couldn't be read.")
		}
		if r.Page < 0 || r.Page >= pages || slices.ContainsFunc(out, func(o Rule) bool { return strings.EqualFold(o.Match, r.Match) }) {
			continue // its page is gone, or it opens another page already
		}
		out = append(out, r)
	}
	if len(out) > maxRules {
		return nil, fmt.Errorf("%d apps can open pages.", maxRules)
	}
	return out, nil
}

func pageFor(rules []Rule, match string) int {
	for _, r := range rules {
		if match != "" && strings.EqualFold(r.Match, match) {
			return r.Page
		}
	}
	return -1
}

func (s *Store) rules() []Rule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c.Follow // replaced as a whole, never changed in place
}

// follows is only what followFront needs, since it asks several times a second.
func (s *Store) follows() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Config{Follow: s.c.Follow, NoKits: s.c.NoKits} // both are replaced as a whole
}

// followFront tells the tablet which page belongs to the app in front. It is -1 for none, or for a ready-made one.
func (a *App) followFront() {
	match := ""
	for {
		c := a.cfg.follows()
		if a.stats.watchers() == 0 || !c.wantsFront() {
			a.sendPage(-1, "")
			time.Sleep(700 * time.Millisecond)
			continue
		}
		if m, ok := frontApp(); ok {
			match = m
		}
		a.sendPage(c.front(match))
		time.Sleep(180 * time.Millisecond)
	}
}

func (a *App) sendPage(p int, kit string) {
	if kit != "" {
		a.front.send([]byte(fmt.Sprintf(`{"page":%d,"kit":%q}`, p, kit)))
		return
	}
	a.front.send([]byte(fmt.Sprintf(`{"page":%d}`, p)))
}

// named takes the name from the Start menu, where an app is in it.
func (a *App) named(p Program) Program {
	for _, e := range a.appList() {
		if strings.EqualFold(e.ID, p.Icon) {
			p.Name = e.Name
		}
	}
	return p
}

// know keeps what a code on the page stands for, so icons can be asked for without naming files.
func (a *App) know(icon string) string {
	if icon == "" {
		return ""
	}
	c := appCode(icon)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.known == nil || len(a.known) > 500 {
		a.known = map[string]string{}
	}
	a.known[c] = icon
	return c
}

func (a *App) knownIcon(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	icon := a.known[r.PathValue("code")]
	a.mu.Unlock()
	if icon == "" {
		http.NotFound(w, r)
		return
	}
	a.serveIcon(w, r, icon)
}

type ruleView struct {
	Rule
	Code string `json:"code"`
}

func (a *App) ruleViews() []ruleView {
	out := []ruleView{}
	for _, r := range a.cfg.rules() {
		out = append(out, ruleView{r, a.know(r.Icon)})
	}
	return out
}

func (a *App) followRoutes(mux *http.ServeMux) {
	type view struct {
		Program
		Code string `json:"code"`
	}
	mux.HandleFunc("GET /fronts", func(w http.ResponseWriter, r *http.Request) { // apps with a window right now
		out := []view{}
		for _, f := range openApps() {
			f = a.named(f)
			out = append(out, view{f, a.know(f.Icon)})
		}
		reply(w, out)
	})
	mux.HandleFunc("POST /front", func(w http.ResponseWriter, r *http.Request) { // an app from the Start menu
		var in struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		for _, e := range a.appList() {
			if e.ID == in.ID {
				m, err := matchOf(e.ID)
				log.Printf("%q has windows of %q, %v", e.ID, m, err)
				if err != nil {
					fail(w, 409, fmt.Errorf("Windows doesn’t say which program “%s” is. Open it, then choose it here under “Open now”.", e.Name))
					return
				}
				reply(w, view{Program{m, e.Name, e.ID}, a.know(e.ID)})
				return
			}
		}
		fail(w, 404, errors.New("That app isn’t on the PC any more."))
	})
}

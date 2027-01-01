package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The tablet knows apps by a short code. Where an app is on the PC stays on the PC.
func appCode(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:6])
}

func readApps() []AppEntry {
	t := time.Now()
	var out []AppEntry
	for _, e := range installedApps() {
		if n := strings.ToLower(e.Name); !strings.Contains(n, "uninstall") {
			out = append(out, e)
		}
	}
	log.Printf("found %d apps in %s", len(out), time.Since(t).Round(time.Millisecond))
	return out
}

// appList is what the Start menu lists. It is read once and refreshed by freshenApps.
func (a *App) appList() []AppEntry {
	a.appsOnce.Lock()
	defer a.appsOnce.Unlock()
	if len(a.apps) == 0 {
		a.apps, a.appsAt = readApps(), time.Now()
	}
	return a.apps
}

const appsStale = 2 * time.Minute

// freshenApps looks for installed and removed apps in the background, and tells the tablet about them.
func (a *App) freshenApps() {
	a.appsOnce.Lock()
	old := time.Since(a.appsAt) > appsStale
	a.appsOnce.Unlock()
	if !old || !a.appsBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer a.appsBusy.Store(false)
		now := readApps()
		a.appsOnce.Lock()
		a.appsAt = time.Now()
		changed := len(now) > 0 && !slices.Equal(now, a.apps)
		if changed {
			a.apps = now
		}
		a.appsOnce.Unlock()
		if changed {
			a.appsFeed.send([]byte(fmt.Sprintf(`{"at":%d}`, time.Now().UnixMilli())))
		}
	}()
}

func (a *App) findApp(code string) (AppEntry, bool) {
	for _, e := range a.appList() {
		if appCode(e.ID) == code {
			return e, true
		}
	}
	return AppEntry{}, false
}

// drawer lists every app for the tablet.
func (a *App) drawer(w http.ResponseWriter, r *http.Request) {
	type app struct {
		Name  string `json:"name"`
		Label string `json:"label"`
		Code  string `json:"code"`
	}
	out := []app{}
	for _, e := range a.appList() {
		out = append(out, app{e.Name, appLabel(e.Name), appCode(e.ID)})
	}
	reply(w, out)
	a.freshenApps()
}

// warmIcons fetches the icons ahead of time, a few a second, so the drawer opens with all of them.
func (a *App) warmIcons() {
	time.Sleep(4 * time.Second)
	for _, e := range a.appList() {
		a.iconOf(e.ID)
		time.Sleep(25 * time.Millisecond)
	}
	a.sheetFor("apps")
}

func (a *App) rev() int { a.mu.Lock(); defer a.mu.Unlock(); return a.keysRev }

// arrange takes the top keys in a new order from the tablet: each is one of the present keys by its
// number, an app by its code, or nothing. The small keys stay as they are.
func (a *App) arrange(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Rev int `json:"rev"`
		Top []*struct {
			Key *int   `json:"key"`
			App string `json:"app"`
		} `json:"top"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Top) == 0 || !rightLength(len(in.Top)-appSlots+slotCount) {
		fail(w, 400, fmt.Errorf("The keys couldn't be read."))
		return
	}
	if in.Rev != a.rev() {
		fail(w, 409, fmt.Errorf("The keys were changed on the PC in the meantime. Try again."))
		return
	}
	old := a.cfg.get().Keys
	top := make([]Key, len(in.Top))
	for i, t := range in.Top {
		switch {
		case t == nil:
		case t.Key != nil:
			if n := *t.Key; n < 0 || n >= len(old) || (n >= appSlots && n < slotCount) {
				fail(w, 400, fmt.Errorf("No such key."))
				return
			}
			top[i] = old[*t.Key]
		default:
			e, ok := a.findApp(t.App)
			if !ok {
				fail(w, 404, fmt.Errorf("That app isn’t on the PC any more."))
				return
			}
			top[i] = Key{"app", e.ID, appLabel(e.Name)}
		}
	}
	keys := append(append(append([]Key(nil), top[:appSlots]...), old[appSlots:slotCount]...), top[appSlots:]...)
	if err := a.cfg.update(func(c *Config) {
		c.Keys = keys
		if rules, err := checkRules(c.Follow, len(keys)); err == nil {
			c.Follow = rules
		}
	}); err != nil {
		fail(w, 500, fmt.Errorf("Your keys couldn't be saved: %w", err))
		return
	}
	log.Printf("keys arranged on the tablet, %d pages", len(top)/appSlots)
	a.keysChanged()
	reply(w, map[string]int{"rev": a.rev()})
}

var memoNames = []string{"together", "tip", "padspeed", "padkeys", "padtap", "padbuzz", "kittip"}

// memo keeps small things for the tablet, whose own browser storage is off.
func (a *App) memo(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Value string }
	if json.NewDecoder(r.Body).Decode(&in) != nil || !slices.Contains(memoNames, in.Name) || len(in.Value) > 200 {
		fail(w, 400, fmt.Errorf("That can't be kept."))
		return
	}
	if err := a.keep(in.Name, in.Value); err != nil {
		fail(w, 500, err)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

func (a *App) keep(name, value string) error {
	return a.cfg.update(func(c *Config) {
		m := map[string]string{name: value}
		for k, v := range c.Memo {
			if k != name && slices.Contains(memoNames, k) {
				m[k] = v
			}
		}
		c.Memo = m
	})
}

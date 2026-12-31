package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Backup is everything a person has arranged, and nothing that belongs to this PC or this tablet alone.
type Backup struct {
	Perch  string            `json:"perch"` // the version that wrote it
	Saved  string            `json:"saved"`
	Keys   []Key             `json:"keys"`
	Follow []Rule            `json:"follow"`
	NoKits []string          `json:"noKits,omitempty"`
	Draw   *DrawSettings     `json:"draw,omitempty"`
	Island IslandSettings    `json:"island"`
	Color  string            `json:"color"`
	Mode   string            `json:"mode"`
	Memo   map[string]string `json:"memo,omitempty"`
}

const keepCopies = 14 // one for each day something changed

func (a *App) backup() Backup {
	c := a.cfg.get()
	return Backup{version, time.Now().Format("2006-01-02 15:04"), c.Keys, append([]Rule{}, c.Follow...), c.NoKits, c.Draw, c.Island, c.Color, c.Mode, c.Memo}
}

func (b Backup) check() (Backup, error) {
	if b.Perch == "" || !rightLength(len(b.Keys)) {
		return b, errors.New("This isn't a copy that Perch has saved.")
	}
	for i := range b.Keys {
		if err := checkKey(&b.Keys[i]); err != nil {
			b.Keys[i] = Key{} // one that this version doesn't know stays empty, and the rest comes back
		}
	}
	rules, err := checkRules(b.Follow, len(b.Keys))
	if err != nil {
		rules = []Rule{}
	}
	b.Follow = rules
	if b.Draw != nil && b.Draw.check() != nil {
		b.Draw = nil
	}
	if b.Color != "" && lookColors[b.Color] == "" {
		b.Color = ""
	}
	if b.Mode != "light" && b.Mode != "dark" {
		b.Mode = ""
	}
	return b, nil
}

func (a *App) restore(b Backup) error {
	b, err := b.check()
	if err != nil {
		return err
	}
	err = a.cfg.update(func(c *Config) {
		c.Keys, c.Follow, c.Draw, c.Island, c.Color, c.Mode = b.Keys, b.Follow, b.Draw, b.Island, b.Color, b.Mode
		c.Suggest, c.Paged, c.NoKits = false, true, b.NoKits
		if b.Memo != nil {
			c.Memo = b.Memo
		}
	})
	if err != nil {
		return fmt.Errorf("It couldn't be saved: %w", err)
	}
	log.Printf("a copy from %s was brought back, %d keys", b.Saved, len(b.Keys))
	a.keysChanged()
	a.drawChanged()
	look, _ := json.Marshal(a.currentLook())
	a.look.send(look)
	a.islandWants()
	a.island.tell(b.Island)
	return nil
}

var copyName = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func (a *App) copies() []string {
	out := []string{}
	all, _ := os.ReadDir(a.copyDir)
	for _, e := range all {
		if n, ok := strings.CutSuffix(e.Name(), ".json"); ok && copyName.MatchString(n) {
			out = append(out, n)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// keepCopy writes today's copy when something differs from the newest one. So each day keeps how it ended.
func (a *App) keepCopy(day string) error {
	now := a.backup()
	same := func(b Backup) string { b.Perch, b.Saved = "", ""; s, _ := json.Marshal(b); return string(s) }
	all := a.copies()
	if len(all) > 0 {
		var last Backup
		if b, err := os.ReadFile(filepath.Join(a.copyDir, all[0]+".json")); err == nil && json.Unmarshal(b, &last) == nil && same(last) == same(now) {
			return nil
		}
	}
	if err := os.MkdirAll(a.copyDir, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(now, "", "  ")
	file := filepath.Join(a.copyDir, day+".json")
	if err := os.WriteFile(file+".tmp", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(file+".tmp", file); err != nil {
		return err
	}
	for i, n := range a.copies() {
		if i >= keepCopies {
			_ = os.Remove(filepath.Join(a.copyDir, n+".json"))
		}
	}
	return nil
}

func (a *App) keepCopies() {
	if a.copyDir == "" {
		return
	}
	time.Sleep(20 * time.Second) // not while Windows is starting
	for ; ; time.Sleep(10 * time.Minute) {
		if err := a.keepCopy(time.Now().Format("2006-01-02")); err != nil {
			log.Printf("copy of the settings: %v", err)
		}
	}
}

func (a *App) backupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /backup", func(w http.ResponseWriter, r *http.Request) {
		b, _ := json.MarshalIndent(a.backup(), "", "  ")
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Has("save") {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="Perch %s.json"`, time.Now().Format("2006-01-02")))
		}
		_, _ = w.Write(b)
	})
	mux.HandleFunc("GET /copies", func(w http.ResponseWriter, r *http.Request) { reply(w, a.copies()) })
	mux.HandleFunc("POST /restore", func(w http.ResponseWriter, r *http.Request) {
		var b Backup
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			fail(w, 400, errors.New("This isn't a copy that Perch has saved."))
			return
		}
		if err := a.restore(b); err != nil {
			fail(w, 400, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /restore/{day}", func(w http.ResponseWriter, r *http.Request) {
		day := r.PathValue("day")
		var b Backup
		raw, err := os.ReadFile(filepath.Join(a.copyDir, day+".json"))
		if !copyName.MatchString(day) || err != nil || json.Unmarshal(raw, &b) != nil {
			fail(w, 404, errors.New("That copy isn't there any more."))
			return
		}
		if err := a.restore(b); err != nil {
			fail(w, 400, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
}

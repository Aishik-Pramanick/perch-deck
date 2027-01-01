package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// New versions, reports and crashes.

const (
	projectPage = "https://github.com/Aishik-Pramanick/perch-deck"
	newestURL   = "https://api.github.com/repos/Aishik-Pramanick/perch-deck/releases/latest"
	newestPage  = projectPage + "/releases/latest"
	reportPage  = projectPage + "/issues/new?template=bug.yml"
)

var versionTag = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

// newer compares versions like 2.17.0. It is false for anything that isn't one.
func newer(than, v string) bool {
	a, b := versionTag.FindStringSubmatch(than), versionTag.FindStringSubmatch(v)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return y > x
		}
	}
	return false
}

// newestVersion asks GitHub. Perch only does this when somebody presses the button.
func newestVersion(c *http.Client, address string) (string, error) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Perch/"+version)
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := c.Do(req)
	if err != nil {
		return "", errors.New("GitHub couldn’t be reached. Check the internet connection and try again.")
	}
	defer res.Body.Close()
	var v struct {
		Tag string `json:"tag_name"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&v) != nil || !versionTag.MatchString(v.Tag) {
		return "", fmt.Errorf("GitHub didn’t answer as expected (%d). Try again later.", res.StatusCode)
	}
	return strings.TrimPrefix(v.Tag, "v"), nil
}

// report puts together what helps with finding a fault. Names of the person, the PC and the tablet's number are left out.
func (a *App) report() string {
	var b strings.Builder
	line := func(f string, v ...any) { fmt.Fprintf(&b, f+"\n", v...) }
	c, st := a.cfg.get(), a.link.status()
	line("Perch %s, started %s", version, a.boot)
	line("%s, %s", windowsName(), runtime.GOARCH)
	tablet := "no tablet chosen"
	for _, d := range st.Devices {
		if d.Serial == st.Chosen && st.Chosen != "" {
			tablet = fmt.Sprintf("%s, %s", d.Model, d.State)
		}
	}
	if tablet == "no tablet chosen" && st.Chosen != "" {
		tablet = "not connected"
	}
	line("Tablet: %s, ready %v, deck on screen %v, USB tool found %v", tablet, st.Ready, a.onTablet.Load() > 0, st.ADB)
	if v, _ := a.agent.Load().(string); v != "" {
		line("Tablet's browser: %s", v)
	}
	if st.Error != "" {
		line("Link says: %s", st.Error)
	}
	var screens []string
	for _, s := range a.lights.now() {
		screens = append(screens, s.How)
	}
	by, _ := a.autostart.Load().(string)
	line("Screens: %s", strings.Join(screens, ", "))
	line("Lock screen: %q, starts with Windows: %q, own screen files: %v", serviceState(), by, a.ui.custom())
	line("Pages: %d, apps with a page: %d, notifications: %s, sound: %q", 1+(len(c.Keys)-slotCount)/appSlots, len(c.Follow), a.island.sharing(), c.Sound)
	if s := lastCrash(); s != "" {
		line("\nLast crash:\n%s", s)
	}
	line("\nLog:")
	b.WriteString(tail(filepath.Join(dataDir(), "log.txt"), 60))
	return private(b.String(), st)
}

// tail is the last lines of a file.
func tail(path string, lines int) string {
	b, _ := os.ReadFile(path)
	if len(b) > 64<<10 {
		b = b[len(b)-64<<10:]
	}
	all := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n") + "\n"
}

// private takes names out of a text that may end up in public.
func private(s string, st LinkStatus) string {
	hide := func(what, by string) {
		if len(what) > 2 {
			s = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(what)).ReplaceAllString(s, by)
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		hide(home, "%USERPROFILE%")
		hide(strings.ReplaceAll(home, `\`, `\\`), "%USERPROFILE%")
		hide(filepath.Base(home), "(user)")
	}
	hide(os.Getenv("USERNAME"), "(user)")
	if n, err := os.Hostname(); err == nil {
		hide(n, "(pc)")
	}
	hide(st.Chosen, "(tablet)")
	for _, d := range st.Devices {
		hide(d.Serial, "(tablet)")
	}
	return s
}

func (a *App) helpRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /newest", func(w http.ResponseWriter, r *http.Request) {
		v, err := newestVersion(&http.Client{Timeout: 12 * time.Second}, a.newestURL)
		if err != nil {
			log.Printf("looking for a new version: %v", err)
			fail(w, 502, err)
			return
		}
		log.Printf("newest version: %s", v)
		reply(w, map[string]any{"version": v, "newer": newer(version, v)})
	})
	mux.HandleFunc("GET /report", func(w http.ResponseWriter, r *http.Request) { reply(w, map[string]string{"text": a.report()}) })
	mux.HandleFunc("POST /page/{which}", func(w http.ResponseWriter, r *http.Request) { // in the person's own browser
		u := map[string]string{"newest": newestPage, "report": reportPage}[r.PathValue("which")]
		if _, err := url.Parse(u); u == "" || err != nil {
			fail(w, 404, errors.New("No such page."))
			return
		}
		if err := openTarget(u); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /kits", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string
			On bool
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if err := a.setKit(in.ID, in.On); err != nil {
			fail(w, 400, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /clips", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if err := a.setClips(in.On); err != nil {
			fail(w, 500, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /shakes", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Level int }
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Level < ownShake || in.Level > 10 {
			fail(w, 400, errors.New("That can’t be chosen."))
			return
		}
		level := strconv.Itoa(in.Level)
		if in.Level == ownShake {
			level = "own"
		}
		if err := a.keep("padbuzz", level); err != nil {
			fail(w, 500, err)
			return
		}
		b, _ := json.Marshal(map[string]string{"padbuzz": level})
		a.memos.send(b)
		reply(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /tools", func(w http.ResponseWriter, r *http.Request) {
		if err := a.link.getTools(); err != nil {
			fail(w, 409, err)
			return
		}
		reply(w, map[string]bool{"ok": true})
	})
}

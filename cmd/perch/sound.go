package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
)

// Output is something the PC can play through.
type Output struct {
	ID   string `json:"id"`
	Name string `json:"name"` // "Speakers"
	Of   string `json:"of"`   // "Realtek(R) Audio"
	Kind string `json:"kind"` // speaker, headphones or screen; tablet or both
	On   bool   `json:"on"`

	Spare bool `json:"-"` // a digital output, to which seldom anything is connected
}

// AppSound is a program in Windows' volume mixer.
type AppSound struct {
	Program
	Level   int
	Muted   bool
	Playing bool
}

var errNoOutput = errors.New("Windows has no sound device right now.")

func (a *App) playThrough(id string) (say, sign string, err error) {
	if id == onTablet || id == onBoth {
		return a.playOnTablet(id)
	}
	if m, _ := a.stage.now(); m != "" {
		a.setStage("")
		a.speakerBack()
	}
	all, err := soundOutputs()
	if err != nil {
		return "", "", err
	}
	i := slices.IndexFunc(all, func(o Output) bool { return o.ID == id })
	if i < 0 {
		return "", "", errors.New("That speaker or headphone isn't connected.")
	}
	if err := useOutput(id); err != nil {
		return "", "", err
	}
	log.Printf("sound: playing through %s (%s)", all[i].Name, all[i].Of)
	a.stats.poke()
	return all[i].Name, all[i].Kind, nil
}

// nextOutput goes to the next speaker or headphone in the order of the sound panel. "Both" isn't one of them.
func (a *App) nextOutput() (say, sign string, err error) {
	all, err := a.outputs()
	if err != nil {
		return "", "", err
	}
	if m, _ := a.stage.now(); m == onBoth {
		return a.playThrough(onTablet)
	}
	tablet := a.onTablet.Load() > 0
	all = slices.DeleteFunc(all, func(o Output) bool { return o.Kind == "both" || o.Kind == "tablet" && !tablet || o.Spare })
	if len(all) == 0 {
		return "", "", errNoOutput
	}
	if len(all) == 1 {
		return "Only " + all[0].Name + " is connected", all[0].Kind, nil
	}
	at := slices.IndexFunc(all, func(o Output) bool { return o.On })
	return a.playThrough(all[(at+1)%len(all)].ID)
}

func (a *App) soundRoutes(mux *http.ServeMux) {
	type app struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Icon    string `json:"icon"`
		Level   int    `json:"level"`
		Muted   bool   `json:"muted"`
		Playing bool   `json:"playing"`
	}
	mux.HandleFunc("GET /icon/known/{code}", a.knownIcon)
	mux.HandleFunc("GET /sound", func(w http.ResponseWriter, r *http.Request) {
		outs, err := a.outputs()
		if err != nil {
			fail(w, 500, err)
			return
		}
		list := []app{}
		for _, s := range soundApps() {
			s.Program = a.named(s.Program)
			list = append(list, app{appCode(s.Match), s.Name, a.know(s.Icon), s.Level, s.Muted, s.Playing})
		}
		slices.SortStableFunc(list, func(x, y app) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
		if m, _ := a.stage.now(); m == onBoth {
			t, off := a.trim()
			list = slices.Insert(list, 0, app{onTablet, "Tablet", "", t, off, false})
		}
		reply(w, map[string]any{"outputs": outs, "apps": list})
	})
	mux.HandleFunc("POST /sound", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Output string          `json:"output"`
			Levels map[string]int  `json:"levels"`
			Muted  map[string]bool `json:"muted"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, 400, err)
			return
		}
		if in.Output != "" {
			if _, _, err := a.playThrough(in.Output); err != nil {
				fail(w, 409, err)
				return
			}
		}
		if v, ok := in.Levels[onTablet]; ok {
			delete(in.Levels, onTablet)
			_ = a.cfg.update(func(c *Config) { c.TabletLess = 100 - min(100, max(0, v)) })
		}
		if v, ok := in.Muted[onTablet]; ok {
			delete(in.Muted, onTablet)
			_ = a.cfg.update(func(c *Config) { c.TabletMuted = v })
		}
		if len(in.Levels)+len(in.Muted) > 0 {
			err := setAppSounds(func(match string) (level *int, muted *bool) {
				c := appCode(match)
				if v, ok := in.Levels[c]; ok {
					level = ptr(min(100, max(0, v)))
				}
				if v, ok := in.Muted[c]; ok {
					muted = &v
				}
				return
			})
			if err != nil {
				fail(w, 500, err)
				return
			}
		}
		reply(w, map[string]bool{"ok": true})
	})
}

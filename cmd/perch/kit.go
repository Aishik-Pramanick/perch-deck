package main

import (
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Kit is a ready-made page for an app. Nobody has to set it up: it shows by itself while that app is in front.
// A page of one's own for the same app always comes before it.
type Kit struct {
	ID, Name string
	Match    string                // what a page of one's own gets as its rule, see Program
	is       func(exe string) bool // whether windows of this program belong to it
	called   func(name string) bool
	Keys     []Key // as many as there are places on a page
}

func does(id, label string) Key { return Key{"action", id, label} }

var kits = []Kit{
	{"photoshop", "Photoshop", "exe:photoshop.exe",
		func(exe string) bool { return exe == "photoshop.exe" },
		func(n string) bool {
			return strings.Contains(n, "photoshop") && !strings.Contains(n, "elements") && !strings.Contains(n, "express")
		},
		[]Key{
			does("movetool", "Move"), does("brushtool", "Brush"), does("erasertool", "Eraser"), does("croptool", "Crop"), does("brushless", "Smaller brush"), does("brushmore", "Bigger brush"),
			does("newlayer", "New layer"), does("copylayer", "Copy layer"), does("mergelayer", "Merge down"), does("transform", "Transform"), does("deselect", "Deselect"), does("invertsel", "Invert selection"),
			does("swapcolors", "Swap colors"), does("hidepanels", "Hide panels"), does("fitpicture", "Fit on screen"), does("psredo", "Redo"), does("save", "Save"), does("exportas", "Export as"),
		}},
	{"premiere", "Premiere Pro", "exe:adobe premiere pro.exe", // since 2026 it is called Premiere, and the program still has the old name
		func(exe string) bool {
			return strings.HasPrefix(exe, "adobe premiere") && !strings.Contains(exe, "elements") && !strings.Contains(exe, "rush")
		},
		func(n string) bool {
			return strings.Contains(n, "adobe premiere") && !strings.Contains(n, "elements") && !strings.Contains(n, "rush")
		},
		[]Key{
			does("playvideo", "Play"), does("addcut", "Cut here"), does("razor", "Razor"), does("selectclip", "Selection"), does("markin", "Mark in"), does("markout", "Mark out"),
			does("trimprev", "Trim start"), does("trimnext", "Trim end"), does("rippledel", "Ripple delete"), does("snapclips", "Snap"), does("prevcut", "Previous cut"), does("nextcut", "Next cut"),
			does("addmarker", "Marker"), does("rendervideo", "Render"), does("prredo", "Redo"), does("importmedia", "Import"), does("save", "Save"), does("exportmedia", "Export"),
		}},
	{"excel", "Excel", "exe:excel.exe",
		func(exe string) bool { return exe == "excel.exe" },
		func(n string) bool {
			return n == "excel" || strings.HasPrefix(n, "excel ") || strings.HasPrefix(n, "microsoft excel")
		},
		[]Key{
			does("sumcells", "Sum"), does("filterrows", "Filter"), does("maketable", "Table"), does("makechart", "Chart"), does("filldown", "Fill down"), does("flashfill", "Flash fill"),
			does("addrow", "Insert cells"), does("delrow", "Delete cells"), does("editcell", "Edit cell"), does("pasteplain", "Paste values"), does("cellformat", "Format cells"), does("celldate", "Date in cell"),
			does("currency", "Currency"), does("percent", "Percent"), does("prevsheet", "Previous sheet"), does("nextsheet", "Next sheet"), does("findtext", "Find"), does("save", "Save"),
		}},
}

func findKit(id string) *Kit {
	for i := range kits {
		if kits[i].ID == id {
			return &kits[i]
		}
	}
	return nil
}

func kitOf(match string) *Kit {
	exe, ok := strings.CutPrefix(strings.ToLower(match), "exe:")
	for i := range kits {
		if ok && kits[i].is(exe) {
			return &kits[i]
		}
	}
	return nil
}

// front is what the tablet should turn to while this app is in front: a page, a ready-made one, or neither.
func (c Config) front(match string) (page int, kit string) {
	if p := pageFor(c.Follow, match); p >= 0 {
		return p, ""
	}
	if k := kitOf(match); k != nil && !slices.Contains(c.NoKits, k.ID) {
		return -1, k.ID
	}
	return -1, ""
}

// wantsFront says whether anybody cares which app is in front.
func (c Config) wantsFront() bool { return len(c.Follow) > 0 || len(c.NoKits) < len(kits) }

// kitApp is the app on this PC that a ready-made page is for.
func (a *App) kitApp(k *Kit) (AppEntry, bool) {
	var best AppEntry
	for _, e := range a.appList() {
		if k.called(strings.ToLower(e.Name)) && e.Name > best.Name { // of two years, the newer one
			best = e
		}
	}
	return best, best.ID != ""
}

type kitView struct {
	Name string    `json:"name"`
	Keys []keyView `json:"keys"`
}

func kitViews() map[string]kitView {
	out := map[string]kitView{}
	for _, k := range kits {
		v := kitView{Name: k.Name}
		for _, key := range k.Keys {
			v.Keys = append(v.Keys, viewOf(key))
		}
		out[k.ID] = v
	}
	return out
}

// kitState is what the settings page knows about them.
func (a *App) kitState() []map[string]any {
	c := a.cfg.get()
	out := []map[string]any{}
	for i := range kits {
		k := &kits[i]
		app, have := a.kitApp(k)
		own := slices.ContainsFunc(c.Follow, func(r Rule) bool { return kitOf(r.Match) == k })
		out = append(out, map[string]any{"id": k.ID, "name": k.Name, "match": k.Match, "keys": k.Keys, "have": have, "own": own, "on": !slices.Contains(c.NoKits, k.ID),
			"app": app.Name, "icon": app.ID, "code": a.know(app.ID)})
	}
	return out
}

func (a *App) kitRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /icon/kit/{kit}", func(w http.ResponseWriter, r *http.Request) {
		if k := findKit(r.PathValue("kit")); k != nil {
			if e, ok := a.kitApp(k); ok {
				a.serveIcon(w, r, e.ID)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("POST /kit/{kit}/{n}", func(w http.ResponseWriter, r *http.Request) {
		k := findKit(r.PathValue("kit"))
		n, err := strconv.Atoi(r.PathValue("n"))
		if k == nil || err != nil || n < 0 || n >= len(k.Keys) {
			fail(w, 404, fmt.Errorf("No such key."))
			return
		}
		a.pressKey(w, k.ID+" "+strconv.Itoa(n), k.Keys[n])
	})
}

// setKit switches a ready-made page on or off.
func (a *App) setKit(id string, on bool) error {
	if findKit(id) == nil {
		return fmt.Errorf("There is no such page.")
	}
	err := a.cfg.update(func(c *Config) {
		off := []string{}
		for _, k := range c.NoKits {
			if k != id {
				off = append(off, k)
			}
		}
		if !on {
			off = append(off, id)
		}
		c.NoKits = off
	})
	log.Printf("ready-made page %s: %v", id, on)
	return err
}

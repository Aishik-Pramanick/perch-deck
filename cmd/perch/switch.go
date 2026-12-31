package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A key for an app that is open already brings it to the front, as the taskbar does, and doesn't open it
// once more. The tablet marks the keys of such apps.

// appWindow is a window on the taskbar. Match is as in Program, and id is the name that Windows gives the
// button on the taskbar, which tells websites that were installed as apps from their browser.
type appWindow struct {
	h         uintptr
	match, id string
}

// aim says which windows belong to what a key opens. Both are empty when nobody can know.
type aim struct{ match, id string }

func (t aim) hits(w appWindow) bool {
	if t.id != "" && w.id != "" {
		if strings.EqualFold(t.id, w.id) {
			return true
		}
		if webApp(w.id) || webApp(t.id) {
			return false
		}
	}
	if t.match == filesProgram && w.id != "" && w.id != filesName {
		return false // the Control Panel and others are windows of Explorer, too
	}
	return t.match != "" && strings.EqualFold(t.match, w.match) && !webApp(w.id)
}

const filesProgram, filesName = "exe:explorer.exe", "Microsoft.Windows.Explorer"

// webApp knows the names of websites installed as apps: "Chrome._crx_…", and "…-5E21B1E3_pd8mbgmqs65xy!App" from Edge.
func webApp(id string) bool {
	return strings.Contains(id, "._crx_") || strings.HasSuffix(id, "_pd8mbgmqs65xy!App")
}

// shortNames are programs that open under another name than the one they are started by.
var shortNames = map[string]string{
	"calc.exe": "id:Microsoft.WindowsCalculator_8wekyb3d8bbwe!App", "notepad.exe": "id:Microsoft.WindowsNotepad_8wekyb3d8bbwe!App",
	"mspaint.exe": "id:Microsoft.Paint_8wekyb3d8bbwe!App", "wt.exe": "id:Microsoft.WindowsTerminal_8wekyb3d8bbwe!App",
	"ms-settings:": "id:windows.immersivecontrolpanel_cw5n1h2txyewy!microsoft.windows.immersivecontrolpanel",
}

// aimOf finds that out once for each target and keeps it.
func (a *App) aimOf(target string) aim {
	a.mu.Lock()
	t, ok := a.aims[target]
	a.mu.Unlock()
	if ok {
		return t
	}
	t = readAim(target)
	a.mu.Lock()
	if a.aims == nil || len(a.aims) > 500 {
		a.aims = map[string]aim{}
	}
	a.aims[target] = t
	a.mu.Unlock()
	return t
}

func readAim(target string) aim {
	l := strings.ToLower(strings.TrimSpace(target))
	if m := shortNames[l]; m != "" {
		return aim{match: m}
	}
	if isWeb(target) {
		return aim{}
	}
	if rest, ok := strings.CutPrefix(target, `shell:AppsFolder\`); ok || strings.HasPrefix(target, "id:") {
		m, _ := matchOf(target) // a launcher doesn't say what it starts, but its button on the taskbar can
		return aim{match: m, id: strings.TrimPrefix(rest, "id:")}
	}
	if exe := l[strings.LastIndexAny(l, `\/`)+1:]; strings.HasSuffix(exe, ".exe") && !strings.Contains(exe, " -") {
		return aim{match: "exe:" + exe}
	}
	return aim{}
}

// nextWindow picks the window to show, from a list that begins with the one on top. When the app is in front
// already, its other windows take turns. It is 0 when there is none to go to, and front says whether the app is there.
func nextWindow(all []appWindow, front uintptr, t aim) (h uintptr, inFront bool) {
	var mine []uintptr
	for _, w := range all {
		if t.hits(w) {
			mine = append(mine, w.h)
		}
	}
	if len(mine) == 0 {
		return 0, false
	}
	if !slices.Contains(mine, front) {
		return mine[0], false
	}
	if len(mine) == 1 {
		return 0, true
	}
	for i := len(mine) - 1; ; i-- { // the one that was in front the longest time ago
		if mine[i] != front {
			return mine[i], true
		}
	}
}

// open shows an app that is open, or opens it. An app that is in front with its only window is opened once
// more, which gives a second window where the app allows that. With calm it is left alone then.
func (a *App) open(target string, calm bool) (stayed bool, err error) {
	if t := a.aimOf(target); t != (aim{}) {
		h, front := nextWindow(appWindows(), rootWindow(frontWindow()), t)
		if calm && front {
			return true, nil
		}
		if h != 0 && raiseWindow(h) {
			return false, nil
		}
	}
	return false, openTarget(target)
}

// watchOpen tells the tablet which keys belong to apps that are open now.
func (a *App) watchOpen() {
	for ; ; time.Sleep(1200 * time.Millisecond) {
		if a.stats.watchers() == 0 {
			continue
		}
		a.openNow.send(a.openMessage())
	}
}

func (a *App) openMessage() []byte {
	all, on := appWindows(), []int{}
	for i, k := range a.cfg.get().Keys {
		if k.Kind != "app" && k.Kind != "open" {
			continue
		}
		if t := a.aimOf(k.Target); t != (aim{}) && slices.ContainsFunc(all, t.hits) {
			on = append(on, i)
		}
	}
	b, _ := json.Marshal(on)
	return []byte(fmt.Sprintf(`{"rev":%d,"keys":%s}`, a.rev(), b))
}

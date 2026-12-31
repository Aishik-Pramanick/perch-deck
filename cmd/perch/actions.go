package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// action is one thing a key can do on the PC. With keys it is a shortcut, with open it opens something,
// and without either it has code of its own, in perform or runAction.
type action struct {
	id, name string
	keys     string
	open     string
}

// actionGroup is a heading in the settings page. The sign is its picture beside the list. With inFront its
// shortcuts only mean something while that app is in front.
type actionGroup struct {
	sign, name string
	inFront    bool
	list       []action
}

var actionGroups = []actionGroup{
	{"screenoff", "This PC", false, []action{
		{id: "lock", name: "Lock PC"}, {id: "screenoff", name: "Screens off"}, {id: "sleep", name: "Sleep PC"}, {id: "hibernate", name: "Hibernate"},
		{id: "signout", name: "Sign out"}, {id: "restart", name: "Restart"}, {id: "shutdown", name: "Shut down"}, {id: "awake", name: "Keep awake"},
		{id: "darklight", name: "Dark or light"}, {id: "desktopicons", name: "Desktop icons"}, {id: "emptybin", name: "Empty bin"}, {id: "taskmgr", name: "Task Manager"},
	}},
	{"sound", "Sound and media", false, []action{
		{id: "playpause", name: "Play or pause", keys: "PlayPause"}, {id: "prevtrack", name: "Previous track", keys: "PrevTrack"}, {id: "nexttrack", name: "Next track", keys: "NextTrack"}, {id: "stoptrack", name: "Stop", keys: "MediaStop"},
		{id: "volup", name: "Volume up"}, {id: "voldown", name: "Volume down"}, {id: "volmute", name: "Mute", keys: "VolumeMute"}, {id: "micmute", name: "Microphone"},
		{id: "output", name: "Next speaker"},
	}},
	{"screenshot", "Screen and pictures", false, []action{
		{id: "screenshot", name: "Screenshot", keys: "Win+Shift+S"}, {id: "savescreen", name: "Save screenshot", keys: "Win+PrintScreen"}, {id: "shotwindow", name: "Copy window", keys: "Alt+PrintScreen"}, {id: "recordpart", name: "Record screen", keys: "Win+Shift+R"},
		{id: "recordapp", name: "Record app", keys: "Win+Alt+R"}, {id: "brighter", name: "Brighter"}, {id: "dimmer", name: "Dimmer"}, {id: "project", name: "Choose screens", keys: "Win+P"},
		{id: "cast", name: "Cast", keys: "Win+K"}, {id: "magnify", name: "Magnifier", keys: "Win+="}, {id: "magnifyoff", name: "Magnifier off", keys: "Win+Esc"}, {id: "fixscreen", name: "Restart graphics", keys: "Win+Ctrl+Shift+B"},
	}},
	{"allwindows", "Windows and desktops", false, []action{
		{id: "desktop", name: "Show desktop", keys: "Win+D"}, {id: "switchapp", name: "Switch app", keys: "Alt+Tab"}, {id: "allwindows", name: "All windows", keys: "Win+Tab"}, {id: "closeapp", name: "Close app"},
		{id: "minimize", name: "Minimize"}, {id: "maximize", name: "Maximize", keys: "Win+Up"}, {id: "snapleft", name: "Snap left", keys: "Win+Left"}, {id: "snapright", name: "Snap right", keys: "Win+Right"},
		{id: "moveapp", name: "Move window", keys: "Win+Shift+Right"}, {id: "ontop", name: "Keep on top"}, {id: "fullscreen", name: "Full screen", keys: "F11"}, {id: "snaplayout", name: "Snap layouts", keys: "Win+Z"},
		{id: "newdesktop", name: "New desktop", keys: "Win+Ctrl+D"}, {id: "prevdesktop", name: "Desktop left", keys: "Win+Ctrl+Left"}, {id: "nextdesktop", name: "Desktop right", keys: "Win+Ctrl+Right"}, {id: "closedesktop", name: "Close desktop", keys: "Win+Ctrl+F4"},
	}},
	{"startmenu", "Start and panels", false, []action{
		{id: "startmenu", name: "Start menu", keys: "Ctrl+Esc"}, {id: "searchpc", name: "Search", keys: "Win+S"}, {id: "quickset", name: "Quick settings", keys: "Win+A"}, {id: "notices", name: "Notifications", keys: "Win+N"},
		{id: "filesapp", name: "File Explorer", keys: "Win+E"}, {id: "settingsapp", name: "Settings", keys: "Win+I"}, {id: "runbox", name: "Run", keys: "Win+R"}, {id: "powermenu", name: "Power menu", keys: "Win+X"},
		{id: "clipboard", name: "Clipboard", keys: "Win+V"}, {id: "emoji", name: "Emoji", keys: "Win+."}, {id: "dictate", name: "Voice typing", keys: "Win+H"}, {id: "screenkeys", name: "Screen keyboard", keys: "Win+Ctrl+O"},
		{id: "widgets", name: "Widgets", keys: "Win+W"}, {id: "gamebar", name: "Game Bar", keys: "Win+G"}, {id: "captions", name: "Live captions", keys: "Win+Ctrl+L"}, {id: "access", name: "Accessibility", keys: "Win+U"},
	}},
	{"copy", "Editing", false, []action{
		{id: "copy", name: "Copy", keys: "Ctrl+C"}, {id: "paste", name: "Paste", keys: "Ctrl+V"}, {id: "cut", name: "Cut", keys: "Ctrl+X"}, {id: "pasteplain", name: "Paste as text", keys: "Ctrl+Shift+V"},
		{id: "undo", name: "Undo", keys: "Ctrl+Z"}, {id: "redo", name: "Redo", keys: "Ctrl+Y"}, {id: "selectall", name: "Select all", keys: "Ctrl+A"}, {id: "erasekey", name: "Delete", keys: "Delete"},
		{id: "findtext", name: "Find", keys: "Ctrl+F"}, {id: "replacetext", name: "Replace", keys: "Ctrl+H"}, {id: "pastedate", name: "Today’s date"}, {id: "pastetime", name: "Time now"},
		{id: "save", name: "Save", keys: "Ctrl+S"}, {id: "saveas", name: "Save as", keys: "Ctrl+Shift+S"}, {id: "newdoc", name: "New", keys: "Ctrl+N"}, {id: "opendoc", name: "Open", keys: "Ctrl+O"},
		{id: "printdoc", name: "Print", keys: "Ctrl+P"}, {id: "bold", name: "Bold", keys: "Ctrl+B"}, {id: "italic", name: "Italic", keys: "Ctrl+I"}, {id: "underline", name: "Underline", keys: "Ctrl+U"},
	}},
	{"web", "Browser", true, []action{
		{id: "newtab", name: "New tab", keys: "Ctrl+T"}, {id: "closetab", name: "Close tab", keys: "Ctrl+W"}, {id: "reopentab", name: "Reopen tab", keys: "Ctrl+Shift+T"}, {id: "refresh", name: "Refresh", keys: "F5"},
		{id: "prevtab", name: "Previous tab", keys: "Ctrl+Shift+Tab"}, {id: "nexttab", name: "Next tab", keys: "Ctrl+Tab"}, {id: "goback", name: "Back", keys: "Alt+Left"}, {id: "goforward", name: "Forward", keys: "Alt+Right"},
		{id: "addressbar", name: "Address bar", keys: "Ctrl+L"}, {id: "private", name: "Private window", keys: "Ctrl+Shift+N"}, {id: "webdownloads", name: "Downloads", keys: "Ctrl+J"}, {id: "webhistory", name: "History", keys: "Ctrl+H"},
		{id: "bookmark", name: "Bookmark", keys: "Ctrl+D"}, {id: "zoomin", name: "Zoom in", keys: "Ctrl+="}, {id: "zoomout", name: "Zoom out", keys: "Ctrl+-"}, {id: "zoomreset", name: "Normal size", keys: "Ctrl+0"},
	}},
	{"filesapp", "File Explorer", true, []action{
		{id: "newfolder", name: "New folder", keys: "Ctrl+Shift+N"}, {id: "renamefile", name: "Rename", keys: "F2"}, {id: "copypath", name: "Copy path", keys: "Ctrl+Shift+C"}, {id: "fileinfo", name: "Properties", keys: "Alt+Enter"},
		{id: "upfolder", name: "Folder up", keys: "Alt+Up"}, {id: "previewpane", name: "Preview pane", keys: "Alt+P"}, {id: "bigicons", name: "Big icons", keys: "Ctrl+Shift+1"}, {id: "listview", name: "Details", keys: "Ctrl+Shift+6"},
	}},
	{"slideshow", "PowerPoint", true, []action{
		{id: "slideshow", name: "Start show", keys: "F5"}, {id: "thisslide", name: "From this slide", keys: "Shift+F5"}, {id: "prevslide", name: "Previous slide", keys: "PageUp"}, {id: "nextslide", name: "Next slide", keys: "PageDown"},
		{id: "blackslide", name: "Black screen", keys: "B"}, {id: "laser", name: "Laser pointer", keys: "Ctrl+L"}, {id: "slidepen", name: "Pen", keys: "Ctrl+P"}, {id: "endshow", name: "End show", keys: "Esc"},
	}},
	{"video", "Calls", true, []action{
		{id: "meetmic", name: "Meet: mic", keys: "Ctrl+D"}, {id: "meetcam", name: "Meet: camera", keys: "Ctrl+E"}, {id: "zoommic", name: "Zoom: mic", keys: "Alt+A"}, {id: "zoomcam", name: "Zoom: camera", keys: "Alt+V"},
		{id: "zoomshare", name: "Zoom: share", keys: "Alt+S"}, {id: "zoomhand", name: "Zoom: hand", keys: "Alt+Y"}, {id: "teamsmic", name: "Teams: mic", keys: "Ctrl+Shift+M"}, {id: "teamscam", name: "Teams: camera", keys: "Ctrl+Shift+O"},
	}},
	{"brushtool", "Photoshop", true, []action{
		{id: "movetool", name: "Move", keys: "V"}, {id: "brushtool", name: "Brush", keys: "B"}, {id: "erasertool", name: "Eraser", keys: "E"}, {id: "croptool", name: "Crop", keys: "C"},
		{id: "brushless", name: "Smaller brush", keys: "["}, {id: "brushmore", name: "Bigger brush", keys: "]"}, {id: "swapcolors", name: "Swap colors", keys: "X"}, {id: "hidepanels", name: "Hide panels", keys: "Tab"},
		{id: "newlayer", name: "New layer", keys: "Ctrl+Shift+N"}, {id: "copylayer", name: "Copy layer", keys: "Ctrl+J"}, {id: "mergelayer", name: "Merge down", keys: "Ctrl+E"}, {id: "transform", name: "Transform", keys: "Ctrl+T"},
		{id: "psredo", name: "Redo", keys: "Ctrl+Shift+Z"}, {id: "deselect", name: "Deselect", keys: "Ctrl+D"}, {id: "invertsel", name: "Invert selection", keys: "Ctrl+Shift+I"}, {id: "fitpicture", name: "Fit on screen", keys: "Ctrl+0"}, {id: "exportas", name: "Export as", keys: "Ctrl+Alt+Shift+W"},
	}},
	{"razor", "Premiere Pro", true, []action{
		{id: "playvideo", name: "Play", keys: "Space"}, {id: "addcut", name: "Cut here", keys: "Ctrl+K"}, {id: "razor", name: "Razor", keys: "C"}, {id: "selectclip", name: "Selection", keys: "V"},
		{id: "markin", name: "Mark in", keys: "I"}, {id: "markout", name: "Mark out", keys: "O"}, {id: "trimprev", name: "Trim start", keys: "Q"}, {id: "trimnext", name: "Trim end", keys: "W"},
		{id: "rippledel", name: "Ripple delete", keys: "Shift+Delete"}, {id: "snapclips", name: "Snap", keys: "S"}, {id: "importmedia", name: "Import", keys: "Ctrl+I"}, {id: "exportmedia", name: "Export", keys: "Ctrl+M"},
		{id: "prevcut", name: "Previous cut", keys: "Up"}, {id: "nextcut", name: "Next cut", keys: "Down"}, {id: "addmarker", name: "Marker", keys: "M"}, {id: "rendervideo", name: "Render", keys: "Enter"},
		{id: "prredo", name: "Redo", keys: "Ctrl+Shift+Z"},
	}},
	{"sumcells", "Excel", true, []action{
		{id: "sumcells", name: "Sum", keys: "Alt+="}, {id: "filterrows", name: "Filter", keys: "Ctrl+Shift+L"}, {id: "maketable", name: "Table", keys: "Ctrl+T"}, {id: "filldown", name: "Fill down", keys: "Ctrl+D"},
		{id: "addrow", name: "Insert cells", keys: "Ctrl+Shift+="}, {id: "delrow", name: "Delete cells", keys: "Ctrl+-"}, {id: "editcell", name: "Edit cell", keys: "F2"}, {id: "newsheet", name: "New sheet", keys: "Shift+F11"},
		{id: "celldate", name: "Date in cell", keys: "Ctrl+;"}, {id: "currency", name: "Currency", keys: "Ctrl+Shift+4"}, {id: "percent", name: "Percent", keys: "Ctrl+Shift+5"}, {id: "gotocell", name: "Go to", keys: "Ctrl+G"},
		{id: "makechart", name: "Chart", keys: "Alt+F1"}, {id: "flashfill", name: "Flash fill", keys: "Ctrl+E"}, {id: "cellformat", name: "Format cells", keys: "Ctrl+1"}, {id: "prevsheet", name: "Previous sheet", keys: "Ctrl+PageUp"},
		{id: "nextsheet", name: "Next sheet", keys: "Ctrl+PageDown"},
	}},
	{"tablet", "On the tablet", false, []action{
		{id: "showpad", name: "Touchpad"}, {id: "showclips", name: "Copied texts"}, {id: "showapps", name: "All apps"}, {id: "showdraw", name: "Draw"}, {id: "showscreen", name: "PC screen"},
	}},
	{"settingsapp", "Windows settings", false, []action{
		{id: "setwifi", name: "Wi-Fi", open: "ms-settings:network-wifi"}, {id: "setbluetooth", name: "Bluetooth", open: "ms-settings:bluetooth"}, {id: "setdisplay", name: "Display", open: "ms-settings:display"}, {id: "setnight", name: "Night light", open: "ms-settings:nightlight"},
		{id: "setsound", name: "Sound", open: "ms-settings:sound"}, {id: "setmouse", name: "Mouse", open: "ms-settings:mousetouchpad"}, {id: "setprinter", name: "Printers", open: "ms-settings:printers"}, {id: "setpower", name: "Power", open: "ms-settings:powersleep"},
		{id: "setupdate", name: "Windows Update", open: "ms-settings:windowsupdate"}, {id: "setapps", name: "Installed apps", open: "ms-settings:appsfeatures"}, {id: "setstartup", name: "Startup apps", open: "ms-settings:startupapps"}, {id: "setstorage", name: "Storage", open: "ms-settings:storagesense"},
		{id: "setlook", name: "Personalize", open: "ms-settings:personalization"}, {id: "setrecovery", name: "Recovery", open: "ms-settings:recovery"}, {id: "setdevices", name: "Device Manager", open: "devmgmt.msc"}, {id: "setcontrol", name: "Control Panel", open: "control.exe"},
	}},
}

// actionList is every action, in the order of the settings page.
var actionList = func() (all []action) {
	for _, g := range actionGroups {
		all = append(all, g.list...)
	}
	return
}()

func findAction(id string) (action, bool) {
	for _, a := range actionList {
		if a.id == id {
			return a, true
		}
	}
	return action{}, false
}

// tabletActions open something on the tablet, and nothing happens on the PC.
var tabletActions = map[string]bool{"showpad": true, "showclips": true, "showapps": true, "showdraw": true, "showscreen": true}

// These ask for a second tap on the tablet.
var confirmActions = map[string]bool{"sleep": true, "hibernate": true, "signout": true, "restart": true, "shutdown": true}

// doAction runs a PC action from the deck. The words it returns are shown on the tablet.
func (a *App) doAction(id string) (say, sign string, err error) {
	x, ok := findAction(id)
	switch {
	case !ok:
		return "", "", errors.New("Unknown action.")
	case x.keys != "":
		vk, err := parseHotkey(x.keys)
		if err != nil {
			return "", "", err
		}
		return "", "", sendKeys(vk)
	case x.open != "":
		return "", "", openTarget(x.open)
	}
	switch id {
	case "output":
		return a.nextOutput()
	case "volup", "voldown": // the volume keys, so that Windows shows its own display
		key := map[string]uint16{"volup": keyUp, "voldown": keyDown}[id]
		for i := 0; i < 3 && err == nil; i++ {
			err = sendKeys([]uint16{key})
		}
		return "", "", err
	case "brighter":
		return a.stepLights(10)
	case "dimmer":
		return a.stepLights(-10)
	case "pastedate":
		return "", "", pasteText(time.Now().Format("2 January 2006"))
	case "pastetime":
		f := "3:04 PM"
		if hour24() {
			f = "15:04"
		}
		return "", "", pasteText(time.Now().Format(f))
	}
	return runAction(id)
}

// stepLights changes the brightness of all monitors at once. The tablet keeps its own.
func (a *App) stepLights(by int) (say, sign string, err error) {
	want, said := map[string]int{}, []string{}
	for _, l := range a.lights.now() {
		if l.How != tabletLight {
			want[l.ID] = min(100, max(0, l.Level+by))
			said = append(said, fmt.Sprintf("%d%%", want[l.ID]))
		}
	}
	if len(want) == 0 {
		return "", "", errors.New("Perch hasn't found your monitors yet. Try again in a moment.")
	}
	if len(said) > 1 && strings.Count(strings.Join(said, " "), said[0]) == len(said) {
		said = said[:1]
	}
	return "Brightness " + strings.Join(said, ", "), "bright", a.lights.set(want)
}

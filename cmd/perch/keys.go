package main

import (
	"fmt"
	"strings"
)

// Windows virtual-key codes.
const (
	vkShift, vkCtrl, vkAlt, vkWin = 0x10, 0x11, 0x12, 0x5B
)

// folderList holds the folders the settings page offers. Windows finds them wherever they are, also in OneDrive.
var folderList = []Key{
	{"open", "shell:Downloads", "Downloads"}, {"open", "shell:Personal", "Documents"}, {"open", "shell:Desktop", "Desktop"}, {"open", "shell:My Pictures", "Pictures"},
	{"open", "shell:My Video", "Videos"}, {"open", "shell:My Music", "Music"}, {"open", "shell:MyComputerFolder", "This PC"}, {"open", "shell:RecycleBinFolder", "Recycle Bin"},
}

var namedKeys = map[string]uint16{
	"enter": 0x0D, "tab": 0x09, "esc": 0x1B, "escape": 0x1B, "space": 0x20,
	"backspace": 0x08, "delete": 0x2E, "del": 0x2E, "insert": 0x2D, "home": 0x24, "end": 0x23,
	"pageup": 0x21, "pagedown": 0x22, "left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"printscreen": 0x2C, "pause": 0x13,
	"playpause": 0xB3, "nexttrack": 0xB0, "prevtrack": 0xB1, "mediastop": 0xB2, "volumemute": 0xAD, "volumedown": 0xAE, "volumeup": 0xAF,
	",": 0xBC, ".": 0xBE, "/": 0xBF, ";": 0xBA, "'": 0xDE, "[": 0xDB, "]": 0xDD, "\\": 0xDC, "-": 0xBD, "=": 0xBB, "`": 0xC0,
}

// parseHotkey turns "Ctrl+Shift+M" into virtual-key codes, modifiers first.
func parseHotkey(s string) ([]uint16, error) {
	var mods []uint16
	var main uint16
	for _, p := range strings.Split(s, "+") {
		p = strings.ToLower(strings.TrimSpace(p))
		var vk uint16
		switch p {
		case "":
			return nil, fmt.Errorf("Write the keys with plus signs, like Ctrl+Shift+M.")
		case "ctrl", "control":
			mods = append(mods, vkCtrl)
			continue
		case "shift":
			mods = append(mods, vkShift)
			continue
		case "alt":
			mods = append(mods, vkAlt)
			continue
		case "win", "windows":
			mods = append(mods, vkWin)
			continue
		}
		if len(p) == 1 && (p[0] >= 'a' && p[0] <= 'z' || p[0] >= '0' && p[0] <= '9') {
			vk = uint16(strings.ToUpper(p)[0])
		} else if v, ok := namedKeys[p]; ok {
			vk = v
		} else if p[0] == 'f' {
			var n int
			if _, err := fmt.Sscanf(p, "f%d", &n); err == nil && n >= 1 && n <= 24 && p == fmt.Sprintf("f%d", n) {
				vk = uint16(0x70 + n - 1)
			}
		}
		if vk == 0 {
			return nil, fmt.Errorf("Perch doesn't know the key “%s”.", p)
		}
		if main != 0 {
			return nil, fmt.Errorf("Use one main key, plus Ctrl, Shift, Alt or Win.")
		}
		main = vk
	}
	if main == 0 {
		return nil, fmt.Errorf("Add a main key, like the M in Ctrl+Shift+M.")
	}
	return append(mods, main), nil
}

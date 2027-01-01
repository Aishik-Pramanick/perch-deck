package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
)

// The first 18 keys are the first page of the top keys, the next 12 are the small ones that stay below
// every page, and each further 18 are another page.
const (
	appSlots  = 18
	slotCount = 30
	maxPages  = 9
)

// rightLength reports whether that many keys fill whole pages.
func rightLength(n int) bool {
	return n >= slotCount && (n-slotCount)%appSlots == 0 && n <= slotCount+(maxPages-1)*appSlots
}

// Key is one button on the deck.
type Key struct {
	Kind   string `json:"kind"`   // "", "app", "open", "action", "hotkey", "text", "sound", "steps", and "wait" in steps
	Target string `json:"target"` // app id or path, address or folder, action id, keys, text, a sound device, or steps
	Label  string `json:"label"`
}

type Config struct {
	Keys   []Key    `json:"keys"`
	Follow []Rule   `json:"follow,omitempty"` // pages that open with an app; replaced as a whole
	NoKits []string `json:"noKits,omitempty"` // ready-made pages that were switched off; replaced as a whole
	Tablet string   `json:"tablet"`           // USB serial of the chosen tablet

	Autostart  bool     `json:"autostart,omitempty"`
	Brightness int      `json:"brightness,omitempty"` // percent; 0 leaves the tablet's own setting
	TurnedOff  []string `json:"turnedOff,omitempty"`  // tablet apps Perch switched off, so it can put them back
	OldHome    string   `json:"oldHome,omitempty"`    // the tablet's home screen before Perch
	Color      string   `json:"color,omitempty"`      // a colour of its own; empty follows Windows
	Mode       string   `json:"mode,omitempty"`       // light or dark; empty follows Windows
	Suggest    bool     `json:"suggest,omitempty"`    // empty top keys still have to be filled with apps
	Paged      bool     `json:"paged,omitempty"`      // a second page has been offered once

	Clips bool `json:"clips,omitempty"` // copied texts may be shown on the tablet

	Camera     bool   `json:"camera,omitempty"`     // the tablet's camera is one of this PC
	CameraSide string `json:"cameraSide,omitempty"` // back, or the one on the front
	Mic        bool   `json:"mic,omitempty"`        // and its microphone

	Island IslandSettings `json:"island,omitempty"`

	Sound       string `json:"sound,omitempty"`       // "tablet" or "both" when the tablet is a speaker
	SoundBack   string `json:"soundBack,omitempty"`   // the output to go back to; only set while the PC is silent
	SoundMuted  bool   `json:"soundMuted,omitempty"`  // it was silenced by muting it
	TabletLess  int    `json:"tabletLess,omitempty"`  // how much quieter the tablet plays than the PC, when both play
	TabletMuted bool   `json:"tabletMuted,omitempty"` // and whether it is silent then

	Memo map[string]string `json:"memo,omitempty"` // small things the tablet wants to remember; replaced as a whole

	Draw *DrawSettings `json:"draw,omitempty"` // replaced as a whole, never changed in place
}

type Store struct {
	mu   sync.Mutex
	path string
	c    Config
}

// The top keys are meant for apps, and the small ones below them for actions, but any key can hold anything.
func defaultKeys() []Key {
	return withActions([]Key{
		{"open", "explorer.exe", "Files"},
		{"open", "shell:Downloads", "Downloads"},
		{"open", "https://www.google.com", "Browser"},
		{"open", "https://claude.ai", "Claude"},
		{"open", "calc.exe", "Calculator"},
		{"open", "notepad.exe", "Notepad"},
		{"open", "taskmgr.exe", "Tasks"},
		{"open", "ms-settings:", "Settings"},
	})
}

var defaultActions = []Key{
	{"action", "lock", "Lock"}, {"action", "desktop", "Desktop"}, {"action", "screenshot", "Screenshot"},
	{"action", "micmute", "Mic"}, {"action", "switchapp", "Switch app"}, {"action", "closeapp", "Close app"},
	{"action", "copy", "Copy"}, {"action", "paste", "Paste"}, {"action", "undo", "Undo"},
	{"action", "screenoff", "Screens off"}, {"action", "sleep", "Sleep"}, {"action", "shutdown", "Shut down"},
}

// withActions leaves empty top keys for apps, then puts the own small keys first and fills up the rest.
func withActions(top []Key, small ...Key) []Key {
	out := append(make([]Key, 0, slotCount), top...)
	for len(out) < appSlots {
		out = append(out, Key{})
	}
	have := map[Key]bool{}
	for _, k := range append(append([]Key(nil), top...), small...) {
		k.Label = ""
		have[k] = true
	}
	out = append(out, small...)
	for _, k := range defaultActions {
		if len(out) < slotCount && !have[Key{Kind: k.Kind, Target: k.Target}] {
			out = append(out, k)
		}
	}
	for len(out) < slotCount {
		out = append(out, Key{})
	}
	return out
}

const oldSlots, oldLarge = 12, 8 // versions before 2.7

type suggestion struct{ name, label string }

// suggestedApps fill empty top keys once, where this PC has them, and secondPage the page after it.
var suggestedApps = []suggestion{
	{"Microsoft Edge", "Edge"}, {"Terminal", "Terminal"}, {"Paint", "Paint"}, {"Outlook", "Outlook"},
	{"Snipping Tool", "Snipping"}, {"Sticky Notes", "Sticky Notes"}, {"Phone Link", "Phone Link"},
	{"NVIDIA App", "NVIDIA"}, {"Microsoft Store", "Store"}, {"Media Player", "Media Player"},
	{"Clock", "Clock"}, {"Camera", "Camera"},
}

var secondPage = []suggestion{
	{"Clock", "Clock"}, {"Camera", "Camera"}, {"Weather", "Weather"}, {"Copilot", "Copilot"}, {"Xbox", "Xbox"},
	{"Microsoft Clipchamp", "Clipchamp"}, {"NVIDIA Broadcast", "Broadcast"}, {"PowerToys (Preview)", "PowerToys"}, {"PowerToys", "PowerToys"},
	{"Sound Recorder", "Recorder"}, {"Control Panel", "Control Panel"}, {"Windows Security", "Security"}, {"Visual Studio Code", "VS Code"},
}

// addPage appends the second page once.
func addPage(keys []Key, apps []AppEntry) []Key {
	n := len(keys)
	keys = append(append([]Key(nil), keys...), make([]Key, appSlots)...)
	keys[n], keys[n+1] = Key{"open", "shell:Personal", "Documents"}, Key{"open", "shell:My Pictures", "Pictures"}
	return suggestApps(keys, apps, secondPage, n, n+appSlots)
}

// appLabel is the name for a key: "Microsoft Edge" is "Edge" there.
func appLabel(name string) string {
	s := strings.TrimSpace(strings.Split(strings.TrimPrefix(name, "Microsoft "), " (")[0])
	if s == "" {
		s = name
	}
	if r := []rune(s); len(r) > 24 {
		s = strings.TrimSpace(string(r[:24]))
	}
	return s
}

func suggestApps(keys []Key, apps []AppEntry, list []suggestion, at, end int) []Key {
	used := map[string]bool{}
	for _, k := range keys {
		used[strings.ToLower(k.Target)], used[strings.ToLower(k.Label)] = true, true
	}
	for _, s := range list {
		for _, a := range apps {
			if !strings.EqualFold(a.Name, s.name) || used[strings.ToLower(a.ID)] || used[strings.ToLower(s.label)] || used[strings.ToLower(a.Name)] {
				continue
			}
			for at < end && keys[at].Kind != "" {
				at++
			}
			if at == end {
				return keys
			}
			keys[at] = Key{"app", a.ID, s.label}
			used[strings.ToLower(s.label)] = true
			break
		}
	}
	return keys
}

func loadConfig(path string) *Store {
	s := &Store{path: path, c: Config{Keys: defaultKeys(), Suggest: true}}
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		log.Printf("config unreadable, keeping a copy and using defaults: %v", err)
		_ = os.WriteFile(path+".broken", b, 0o600)
		return s
	}
	if n := len(c.Keys); n > 0 && n <= oldSlots {
		for len(c.Keys) < oldSlots {
			c.Keys = append(c.Keys, Key{})
		}
		var small []Key
		for _, k := range c.Keys[oldLarge:] {
			if k.Kind != "" {
				small = append(small, k)
			}
		}
		c.Keys, c.Suggest = withActions(c.Keys[:oldLarge], small...), true
	}
	if most := slotCount + (maxPages-1)*appSlots; len(c.Keys) > most {
		c.Keys = c.Keys[:most]
	}
	for !rightLength(len(c.Keys)) {
		c.Keys = append(c.Keys, Key{})
	}
	s.c = c
	return s
}

func (s *Store) get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.c
	c.Keys = append([]Key(nil), s.c.Keys...)
	c.TurnedOff = append([]string(nil), s.c.TurnedOff...)
	return c
}

func (s *Store) update(f func(*Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.c)
	b, _ := json.MarshalIndent(s.c, "", "  ")
	tmp := s.path + ".tmp"
	if s.path == "" {
		return nil
	}
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func checkKey(k *Key) error {
	k.Label = strings.TrimSpace(k.Label)
	if k.Kind != "text" { // a space at the end of a text can be meant
		k.Target = strings.TrimSpace(k.Target)
	}
	if r := []rune(k.Label); len(r) > 24 {
		k.Label = string(r[:24])
	}
	switch k.Kind {
	case "text":
		if strings.TrimSpace(k.Target) == "" {
			return errors.New("Write the text this key should paste.")
		}
		if len([]rune(k.Target)) > maxText {
			return fmt.Errorf("A text can have %d characters.", maxText)
		}
		if k.Label == "" {
			k.Label = textLabel(k.Target)
		}
	case "sound":
		if k.Target == "" || len(k.Target) > 300 {
			return errors.New("Choose a speaker or headphones.")
		}
	case "steps":
		t, err := checkSteps(k.Target)
		if err != nil {
			return err
		}
		k.Target = t
	case "":
		*k = Key{}
		return nil
	case "app", "open":
		if k.Target == "" {
			return errors.New("Choose what this key should open.")
		}
	case "action":
		if _, ok := findAction(k.Target); !ok {
			return errors.New("Choose one of the PC actions.")
		}
	case "hotkey":
		if _, err := parseHotkey(k.Target); err != nil {
			return err
		}
	default:
		return errors.New("Unknown key type.")
	}
	return nil
}

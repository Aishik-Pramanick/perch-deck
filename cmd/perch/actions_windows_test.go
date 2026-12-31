package main

import (
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"
)

// These act on a window of their own and put every setting back.
func TestActionsOnWindows(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("changes this PC for a moment")
	}
	c := exec.Command("notepad.exe")
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { _ = c.Process.Kill() }()
	for i := 0; i < 80 && frontClass() != "Notepad"; i++ {
		if w, _, _ := pFindWin.Call(uintptr(unsafe.Pointer(utf16("Notepad"))), 0); w != 0 {
			_, _, _ = user32.NewProc("SetForegroundWindow").Call(w)
		}
		time.Sleep(100 * time.Millisecond)
	}
	h, err := frontApplication()
	if err != nil || frontClass() != "Notepad" {
		t.Fatal(frontClass(), err)
	}
	for _, want := range []string{"Stays on top", "No longer on top", "Stays on top"} {
		if say, sign, err := runAction("ontop"); say != want || sign != "ontop" || err != nil {
			t.Fatal(say, sign, err)
		}
		style, _, _ := pGetLong.Call(h, ^uintptr(19))
		if (style&8 != 0) != (want == "Stays on top") {
			t.Fatalf("%s, but the style is %x", want, style)
		}
	}
	if _, _, err := runAction("minimize"); err != nil {
		t.Fatal(err)
	}
	iconic := user32.NewProc("IsIconic")
	small := func() bool { r, _, _ := iconic.Call(h); return r != 0 }
	for i := 0; i < 30 && !small(); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if !small() {
		t.Error("not minimized")
	}

	first := ""
	for i := 0; i < 2; i++ {
		say, _, err := runAction("darklight")
		light, _ := regDword(themeKey, "AppsUseLightTheme")
		all, _ := regDword(themeKey, "SystemUsesLightTheme")
		if err != nil || say == first || light != all || (light == 1) != (say == "Light mode") {
			t.Fatal(say, light, all, err)
		}
		first = say
	}
	for _, want := range []string{"The PC stays awake", "The PC may sleep again"} {
		if say, _, err := runAction("awake"); say != want || err != nil {
			t.Fatal(say, err)
		}
	}
	say, _, err := runAction("emptybin")
	t.Log("bin:", say, err)
	t.Log("icons:", desktopIcons())
	_, _, err = runAction("hibernate-not")
	if err == nil {
		t.Fatal("unknown action accepted")
	}
}

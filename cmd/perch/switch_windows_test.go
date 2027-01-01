package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// See TestOnWindows. This one opens two Notepads and moves between them, types into one, and copies.
func TestSwitchingOnWindows(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("set ON_WINDOWS to run it")
	}
	pad := filepath.Join(os.Getenv("windir"), "notepad.exe")
	for range 2 {
		c := exec.Command(pad)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Process.Kill() }()
		time.Sleep(1500 * time.Millisecond)
	}
	at := time.Now()
	all := appWindows()
	t.Logf("%d windows in %s: %+v", len(all), time.Since(at), all)
	at = time.Now()
	_ = appWindows()
	t.Logf("again in %s", time.Since(at))
	var mine []uintptr
	for _, w := range all {
		if (aim{match: "exe:notepad.exe"}).hits(w) {
			mine = append(mine, w.h)
		}
	}
	if len(mine) != 2 {
		t.Fatalf("%d Notepads", len(mine))
	}
	a := newApp(loadConfig(""))
	was := rootWindow(frontWindow())
	for i := range 3 {
		if stayed, err := a.open(pad, false); stayed || err != nil {
			t.Fatal(stayed, err)
		}
		now := rootWindow(frontWindow())
		if now == was || now != mine[0] && now != mine[1] {
			t.Fatalf("round %d: %x after %x, wanted another of %x", i, now, was, mine)
		}
		was = now
	}
	_, _, _ = pShowWin.Call(was, windows.SW_MINIMIZE)
	time.Sleep(300 * time.Millisecond)
	if !raiseWindow(was) {
		t.Error("a minimised window stayed away")
	}
	if stayed, err := a.open(pad, true); !stayed || err != nil {
		t.Error("a step should leave it alone", stayed, err)
	}
	if n := len(appWindows()); n != len(all) {
		t.Errorf("%d windows now, %d before", n, len(all))
	}
	if n := taskbarName(windows.HWND(was)); n != "" {
		t.Logf("its name on the taskbar: %q", n)
	}
}

func TestPadOnWindows(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("set ON_WINDOWS to run it")
	}
	peek, move, send, textOf, setFocus := user32.NewProc("PeekMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW"), user32.NewProc("GetWindowTextW"), user32.NewProc("SetFocus")
	made := make(chan uintptr)
	go func() {
		runtime.LockOSThread()
		const popup, visible, multiline = 0x80000000, 0x10000000, 4
		h, _, _ := pNewWindow.Call(0, uintptr(unsafe.Pointer(utf16("EDIT"))), uintptr(unsafe.Pointer(utf16(""))), popup|visible|multiline, 50, 50, 500, 300, 0, 0, 0, 0)
		_, _, _ = pForeground.Call(h)
		_, _, _ = setFocus.Call(h)
		made <- h
		var m [64]byte
		for {
			for {
				if r, _, _ := peek.Call(uintptr(unsafe.Pointer(&m[0])), 0, 0, 0, 1); r == 0 {
					break
				}
				_, _, _ = move.Call(uintptr(unsafe.Pointer(&m[0])))
				_, _, _ = send.Call(uintptr(unsafe.Pointer(&m[0])))
			}
			time.Sleep(3 * time.Millisecond)
		}
	}()
	h := <-made
	time.Sleep(300 * time.Millisecond)
	s := &padSession{buttons: map[string]bool{}, keys: map[string]heldKey{}, began: time.Now()}
	tap := func(names ...string) {
		for _, n := range names {
			if err := s.handle(fromPad{Key: n, On: true}); err != nil {
				t.Error(n, err)
			}
			time.Sleep(15 * time.Millisecond)
		}
		for i := len(names) - 1; i >= 0; i-- {
			_ = s.handle(fromPad{Key: names[i]})
			time.Sleep(15 * time.Millisecond)
		}
	}
	for _, k := range [][]string{{"shift", "H"}, {"i"}, {"shift", "!"}, {"Space"}, {"é"}, {"9"}, {"x"}, {"Backspace"}, {"/"}, {"Q"}, {"Left"}, {"Delete"}} {
		tap(k...)
	}
	time.Sleep(200 * time.Millisecond)
	var b [256]uint16
	_, _, _ = textOf.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	if got := windows.UTF16ToString(b[:]); got != "Hi! é9/" {
		t.Errorf("typed %q", got)
	}
	var from, to struct{ x, y int32 }
	_ = placeMouse(400, 300)
	time.Sleep(200 * time.Millisecond)
	_, _, _ = pCursor.Call(uintptr(unsafe.Pointer(&from)))
	for range 10 {
		s.slide(2.5, 1.25)
	}
	time.Sleep(50 * time.Millisecond)
	_, _, _ = pCursor.Call(uintptr(unsafe.Pointer(&to)))
	if to.x-from.x != 25 || to.y-from.y != 13 {
		t.Errorf("the pointer went from %v to %v", from, to)
	}
	s.wake = make(chan struct{}, 1) // now with the steps in between
	ctx, cancel := context.WithCancel(context.Background())
	s.ctx = ctx
	go s.glide()
	time.Sleep(200 * time.Millisecond)
	began := time.Now()
	for range 60 {
		s.mu.Lock()
		s.touch.now = s.ms(time.Now())
		s.slide(4.5, 2.25)
		s.mu.Unlock()
		time.Sleep(8 * time.Millisecond)
	}
	time.Sleep(150 * time.Millisecond)
	from = to
	_, _, _ = pCursor.Call(uintptr(unsafe.Pointer(&to)))
	t.Logf("60 moves in %v; steps %v; orders %v", time.Since(began), s.steps, s.orders)
	if d := to.x - from.x; d < 269 || d > 280 || to.y-from.y < 134 || to.y-from.y > 140 {
		t.Errorf("the pointer glided from %v to %v", from, to)
	}
	cancel()

	put := func(text string, more ...string) {
		u, _ := windows.UTF16FromString(text)
		_ = withClipboard(func() error {
			_, _, _ = pEmptyClip.Call()
			for i, f := range append([]string{""}, more...) {
				data := make([]byte, 4)
				format := clipFormat(f)
				if i == 0 {
					data, format = unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2), cfUnicode
				}
				m, _, _ := pAlloc.Call(2, uintptr(len(data)))
				p, _, _ := pHold.Call(m)
				copy(unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(data)), data)
				_, _, _ = pLetGo.Call(m)
				_, _, _ = pSetClip.Call(format, m)
			}
			return nil
		})
	}
	n := clipNumber()
	put("an address")
	if s, ok := copiedText(); !ok || s != "an address" || clipNumber() == n {
		t.Errorf("copied %q %v", s, ok)
	}
	for _, f := range []string{"ExcludeClipboardContentFromMonitorProcessing", "Clipboard Viewer Ignore", "CanIncludeInClipboardHistory"} {
		put("a password", f)
		if s, ok := copiedText(); ok {
			t.Errorf("%s: read %q all the same", f, s)
		}
	}
	if s := windowsName(); !strings.HasPrefix(s, "Windows 1") {
		t.Error(s)
	} else {
		t.Log(s)
	}
}

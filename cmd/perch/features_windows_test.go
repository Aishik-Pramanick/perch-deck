package main

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// These need a real screen, a clipboard and a sound device, so they only run when asked for.
func TestOnWindows(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("set ON_WINDOWS to run it")
	}
	peek, move, send, textOf, setFocus := user32.NewProc("PeekMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW"), user32.NewProc("GetWindowTextW"), user32.NewProc("SetFocus")
	type orderly struct{ f, done chan func() }
	made := make(chan uintptr)
	go func() { // a window to type into, with a thread that looks after it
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
			time.Sleep(5 * time.Millisecond)
		}
	}()
	h := <-made
	read := func() string {
		var b [4096]uint16
		_, _, _ = textOf.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		return windows.UTF16ToString(b[:])
	}
	clipText := func() (s string) {
		_ = withClipboard(func() error {
			for _, i := range readClip() {
				if i.format == cfUnicode {
					s = windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&i.data[0])), len(i.data)/2))
				}
			}
			return nil
		})
		return
	}
	time.Sleep(300 * time.Millisecond)
	was, _ := windows.UTF16FromString("copied before")
	private, _, _ := pNewFormat.Call(uintptr(unsafe.Pointer(utf16("Perch test"))))
	if err := withClipboard(func() error {
		return writeClip([]clipItem{{cfUnicode, unsafe.Slice((*byte)(unsafe.Pointer(&was[0])), len(was)*2)}, {private, []byte("a picture")}})
	}); err != nil {
		t.Fatal(err)
	}
	if err := pasteText("Dear customer,\nthank you – नमस्ते 🙂"); err != nil {
		t.Fatal(err)
	}
	if err := pasteText(" Bye."); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := read(); got != "Dear customer,\r\nthank you – नमस्ते 🙂 Bye." {
		t.Errorf("pasted %q", got)
	}
	if got := clipText(); got != " Bye." {
		t.Errorf("on the clipboard while pasting: %q", got)
	}
	time.Sleep(1200 * time.Millisecond)
	if got := clipText(); got != "copied before" {
		t.Errorf("the clipboard afterwards: %q", got)
	}
	kept := false
	_ = withClipboard(func() error {
		for _, i := range readClip() {
			kept = kept || i.format == private && strings.HasPrefix(string(i.data), "a picture")
		}
		return nil
	})
	if !kept {
		t.Error("only the text came back")
	}

	f, ok := frontApp()
	t.Log("in front:", f, ok, "window", frontWindow() == h)
	p, ok := programOf(uint32(os.Getpid()))
	t.Logf("this program: %+v %v", p, ok)
	for _, p := range openApps() {
		t.Logf("open: %+v", p)
	}
	outs, err := soundOutputs()
	b, _ := json.Marshal(outs)
	t.Logf("outputs: %s %v, now %q", b, err, outputName())
	if wav := os.Getenv("TEST_SOUND"); wav != "" {
		const file, async, loop = 0x20000, 1, 8
		_, _, _ = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW").Call(uintptr(unsafe.Pointer(utf16(wav))), 0, file|async|loop)
		time.Sleep(time.Second)
	}
	apps := soundApps()
	t.Logf("apps: %+v", apps)
	for _, a := range apps {
		if err := setAppSounds(func(m string) (*int, *bool) {
			if m == a.Match {
				return ptr(37), ptr(true)
			}
			return nil, nil
		}); err != nil {
			t.Error(err)
		}
	}
	for _, a := range soundApps() {
		if a.Level != 37 || !a.Muted {
			t.Errorf("not changed: %+v", a)
		}
	}
	_ = setAppSounds(func(string) (*int, *bool) { return ptr(100), ptr(false) })
	if os.Getenv("LISTEN_TO_MIC") != "" {
		listenTo.flow, listenTo.how = capture, 0
	}
	ctx, stop := context.WithTimeout(context.Background(), 6*time.Second)
	defer stop()
	samples, peak, level := 0, float32(0), 0.0
	var first, last time.Time
	captureSound(ctx, 48000, func(in []float32, l float64) {
		for _, v := range in {
			peak = max(peak, v)
		}
		if last = time.Now(); first.IsZero() {
			first = last
		}
		samples, level = samples+len(in)/2, l
	})
	t.Logf("listened: %d samples in %.2f s, loudest %.3f, level %.1f", samples, last.Sub(first).Seconds(), peak, level)
	if len(outs) > 1 {
		t.Log("switching:", useOutput(outs[1].ID))
	}
}

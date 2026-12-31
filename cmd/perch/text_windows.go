package main

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A saved text goes through the clipboard, as if somebody had copied and pasted it. What was on the
// clipboard comes back a moment later, and the text stays out of the clipboard history.

var (
	pOpenClip   = user32.NewProc("OpenClipboard")
	pCloseClip  = user32.NewProc("CloseClipboard")
	pEmptyClip  = user32.NewProc("EmptyClipboard")
	pSetClip    = user32.NewProc("SetClipboardData")
	pGetClip    = user32.NewProc("GetClipboardData")
	pNextFormat = user32.NewProc("EnumClipboardFormats")
	pFormatName = user32.NewProc("GetClipboardFormatNameW")
	pNewFormat  = user32.NewProc("RegisterClipboardFormatW")
	pClipCount  = user32.NewProc("GetClipboardSequenceNumber")
	pNewWindow  = user32.NewProc("CreateWindowExW")
	pEndWindow  = user32.NewProc("DestroyWindow")
	pAlloc      = kernel32.NewProc("GlobalAlloc")
	pFree       = kernel32.NewProc("GlobalFree")
	pHold       = kernel32.NewProc("GlobalLock")
	pLetGo      = kernel32.NewProc("GlobalUnlock")
	pGlobalSize = kernel32.NewProc("GlobalSize")
)

const cfText, cfUnicode = 1, 13

type clipItem struct {
	format uintptr
	data   []byte
}

var clip struct {
	mu    sync.Mutex
	saved []clipItem // from before the text
	count uintptr    // of the clipboard, right after the text was put there
	later *time.Timer
}

// withClipboard opens it for a window of our own, which Windows wants for putting something there. The window
// is gone again at once, so nobody ever waits for it.
func withClipboard(f func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		messageOnly := ^uintptr(2) // HWND_MESSAGE
		win, _, _ := pNewWindow.Call(0, uintptr(unsafe.Pointer(utf16("STATIC"))), 0, 0, 0, 0, 0, 0, messageOnly, 0, 0, 0)
		if win != 0 {
			defer pEndWindow.Call(win)
		}
		for i := 0; ; i++ {
			if r, _, _ := pOpenClip.Call(win); r != 0 {
				break
			}
			if i == 25 {
				done <- errors.New("Another program is using the clipboard. Try again.")
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		err := f()
		_, _, _ = pCloseClip.Call()
		done <- err
	}()
	return <-done
}

func formatName(f uintptr) string {
	var b [128]uint16
	_, _, _ = pFormatName.Call(f, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return windows.UTF16ToString(b[:])
}

// readClip copies what can be copied: text, pictures and files, but no handles to things in other programs.
func readClip() []clipItem {
	const most, longest = 48 << 20, 400 * time.Millisecond
	var out []clipItem
	size, start := 0, time.Now()
	for f, _, _ := pNextFormat.Call(0); f != 0; f, _, _ = pNextFormat.Call(f) {
		switch {
		case f == 2, f == 3, f == 9, f == 14, f >= 0x80 && f < 0xC000:
			continue
		case f >= 0xC000:
			if n := formatName(f); n == "DataObject" || n == "Ole Private Data" || strings.HasPrefix(n, "Link") {
				continue
			}
		}
		if time.Since(start) > longest {
			break
		}
		h, _, _ := pGetClip.Call(f)
		if h == 0 {
			continue
		}
		n, _, _ := pGlobalSize.Call(h)
		if n == 0 || size+int(n) > most {
			continue
		}
		p, _, _ := pHold.Call(h)
		if p == 0 {
			continue
		}
		b := make([]byte, n)
		copy(b, unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), n))
		_, _, _ = pLetGo.Call(h)
		out, size = append(out, clipItem{f, b}), size+int(n)
	}
	return out
}

func writeClip(items []clipItem) error {
	if r, _, err := pEmptyClip.Call(); r == 0 {
		return fmt.Errorf("Windows didn't give the clipboard. (%v)", err)
	}
	for _, n := range []string{"CanIncludeInClipboardHistory", "CanUploadToCloudClipboard", "ExcludeClipboardContentFromMonitorProcessing"} {
		if f, _, _ := pNewFormat.Call(uintptr(unsafe.Pointer(utf16(n)))); f != 0 {
			items = append(items, clipItem{f, make([]byte, 4)})
		}
	}
	for i, it := range items {
		const moveable = 2
		h, _, _ := pAlloc.Call(moveable, uintptr(len(it.data)))
		if h == 0 {
			continue
		}
		p, _, _ := pHold.Call(h)
		copy(unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(it.data)), it.data)
		_, _, _ = pLetGo.Call(h)
		if r, _, err := pSetClip.Call(it.format, h); r == 0 {
			_, _, _ = pFree.Call(h)
			if i == 0 {
				return fmt.Errorf("Windows didn't take the text. (%v)", err)
			}
		}
	}
	return nil
}

func pasteText(s string) error {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	u, err := windows.UTF16FromString(strings.ReplaceAll(s, "\x00", ""))
	if err != nil {
		return err
	}
	text := []clipItem{{cfUnicode, append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2)...)}}

	clip.mu.Lock()
	defer clip.mu.Unlock()
	waiting := clip.later != nil && clip.later.Stop() // our text from a moment ago is still there
	err = withClipboard(func() error {
		if !waiting {
			clip.saved = readClip()
		}
		return writeClip(text)
	})
	clip.later = nil
	if err != nil {
		return err
	}
	clip.count, _, _ = pClipCount.Call()
	err = sendKeys([]uint16{vkCtrl, 'V'})
	clip.later = time.AfterFunc(900*time.Millisecond, putBackClip)
	time.Sleep(60 * time.Millisecond) // a next step must not overtake it
	return err
}

func putBackClip() {
	clip.mu.Lock()
	defer clip.mu.Unlock()
	saved := clip.saved
	clip.saved, clip.later = nil, nil
	if now, _, _ := pClipCount.Call(); now != clip.count {
		return // something else was copied in the meantime
	}
	if err := withClipboard(func() error {
		if len(saved) == 0 {
			_, _, _ = pEmptyClip.Call()
			return nil
		}
		return writeClip(saved)
	}); err != nil {
		log.Printf("clipboard: %v", err)
	}
}

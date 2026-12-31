package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var pHasFormat = user32.NewProc("IsClipboardFormatAvailable")

func clipNumber() uint32 { r, _, _ := pClipCount.Call(); return uint32(r) }

func clipFormat(name string) uintptr {
	f, _, _ := pNewFormat.Call(uintptr(unsafe.Pointer(utf16(name))))
	return f
}

func hasFormat(f uintptr) bool { r, _, _ := pHasFormat.Call(f); return r != 0 }

// copiedText reads the text on the clipboard. It is false when there is none, or when the program that put it
// there asked others to leave it alone, as password managers do.
func copiedText() (text string, ok bool) {
	if !hasFormat(cfUnicode) || hasFormat(clipFormat("ExcludeClipboardContentFromMonitorProcessing")) || hasFormat(clipFormat("Clipboard Viewer Ignore")) {
		return "", false
	}
	err := withClipboard(func() error {
		if f := clipFormat("CanIncludeInClipboardHistory"); hasFormat(f) {
			if b := clipBytes(f); len(b) >= 4 && b[0] == 0 {
				return nil
			}
		}
		b := clipBytes(cfUnicode)
		if len(b) < 2 || len(b) > longestClip*2+2 {
			return nil
		}
		text, ok = windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&b[0])), len(b)/2)), true
		return nil
	})
	return text, ok && err == nil
}

// clipBytes copies one format from the open clipboard.
func clipBytes(f uintptr) []byte {
	h, _, _ := pGetClip.Call(f)
	if h == 0 {
		return nil
	}
	n, _, _ := pGlobalSize.Call(h)
	if n == 0 || n > longestClip*4 {
		return nil
	}
	p, _, _ := pHold.Call(h)
	if p == 0 {
		return nil
	}
	defer pLetGo.Call(h)
	b := make([]byte, n)
	copy(b, unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), n))
	return b
}

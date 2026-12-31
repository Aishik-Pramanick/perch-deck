package main

import (
	"log"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pLastPopup  = user32.NewProc("GetLastActivePopup")
	pRootOf     = user32.NewProc("GetAncestor")
	pShowLater  = user32.NewProc("ShowWindowAsync")
	pSwitchTo   = user32.NewProc("SwitchToThisWindow")
	pWinStore   = shell32.NewProc("SHGetPropertyStoreForWindow")
	pClearValue = ole32.NewProc("PropVariantClear")
	iidStore    = guid("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")
	appNameKey  = propKey{*guid("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"), 5} // System.AppUserModel.ID
)

// taskbarName is the name under which a window's button is filed, or "" for most programs.
func taskbarName(h windows.HWND) (name string) {
	if pWinStore.Find() != nil {
		return ""
	}
	onCOM(func() {
		var store unsafe.Pointer
		if r, _, _ := pWinStore.Call(uintptr(h), uintptr(unsafe.Pointer(iidStore)), uintptr(unsafe.Pointer(&store))); int32(r) < 0 || store == nil {
			return
		}
		defer release(store)
		var v struct {
			kind uint16
			_    [3]uint16
			text *uint16
			_    uintptr
		}
		const text = 31 // VT_LPWSTR
		if r := call(store, 5, uintptr(unsafe.Pointer(&appNameKey)), uintptr(unsafe.Pointer(&v))); int32(r) >= 0 {
			if v.kind == text && v.text != nil {
				name = windows.UTF16PtrToString(v.text)
			}
			_, _, _ = pClearValue.Call(uintptr(unsafe.Pointer(&v)))
		}
	})
	return name
}

// Asking which program a window belongs to takes a moment, so the answer is kept for as long as the window is there.
type knownWindow struct {
	pid  uint32
	w    appWindow
	ok   bool
	till time.Time // a new window can get its name a little later
}

var knownWindows = map[windows.HWND]knownWindow{} // used under listLock
var listLock = make(chan struct{}, 1)

// appWindows lists the windows on the taskbar, the one on top first.
func appWindows() []appWindow {
	listLock <- struct{}{}
	defer func() { <-listLock }()
	now := time.Now()
	next, out := map[windows.HWND]knownWindow{}, []appWindow{}
	for _, h := range windowsIn(0) {
		if !onTaskbar(h) {
			continue
		}
		pid := pidOf(h)
		k, ok := knownWindows[h]
		if !ok || k.pid != pid || now.After(k.till) {
			k = knownWindow{pid: pid, till: now.Add(20 * time.Second)}
			if class := classOf(h); class != "Progman" && class != "WorkerW" && !shellClasses[class] && pid != uint32(os.Getpid()) {
				var p Program
				name := taskbarName(h)
				if p, k.ok = windowProgram(h, class); !k.ok && class == "ApplicationFrameWindow" && strings.Contains(name, "!") {
					p.Match, k.ok = "id:"+name, true // the app itself sleeps, and only its frame is there
				}
				if k.ok {
					k.w = appWindow{h: uintptr(h), match: p.Match, id: name}
					if k.w.id == "" {
						k.w.id = strings.TrimPrefix(p.Match, "id:")
						if k.w.id == p.Match {
							k.w.id = ""
						}
					}
				}
			}
		}
		next[h] = k
		if k.ok {
			out = append(out, k.w)
		}
	}
	knownWindows = next
	return out
}

// onTaskbar leaves out what is hidden, belongs to another window, or sleeps on another desktop.
func onTaskbar(h windows.HWND) bool {
	const owner, exStyle, toolWindow, cloakedAttr = 4, -20, 0x80, 14
	if v, _, _ := pVisible.Call(uintptr(h)); v == 0 {
		return false
	}
	if n, _, _ := pTitleLen.Call(uintptr(h)); n == 0 {
		return false
	}
	if o, _, _ := pOwner.Call(uintptr(h), owner); o != 0 {
		return false
	}
	index := exStyle
	if s, _, _ := pWinLong.Call(uintptr(h), uintptr(index)); s&toolWindow != 0 {
		return false
	}
	var cloaked uint32
	return windows.DwmGetWindowAttribute(h, cloakedAttr, unsafe.Pointer(&cloaked), 4) != nil || cloaked == 0
}

// rootWindow is the window that a dialog belongs to.
func rootWindow(h uintptr) uintptr {
	const rootOwner = 3
	if r, _, _ := pRootOf.Call(h, rootOwner); r != 0 {
		return r
	}
	return h
}

// raiseWindow brings a window to the front, with the dialog that is open in it. It is false when Windows doesn't want to.
func raiseWindow(h uintptr) bool {
	if small, _, _ := pIconic.Call(h); small != 0 {
		_, _, _ = pShowLater.Call(h, windows.SW_RESTORE)
	}
	at := h
	if p, _, _ := pLastPopup.Call(h); p != 0 {
		if seen, _, _ := pVisible.Call(p); seen != 0 {
			at = p
		}
	}
	there := func() bool {
		for i := 0; i < 8; i++ {
			if rootWindow(frontWindow()) == h {
				return true
			}
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
	_ = sendKeys([]uint16{0xE8}) // see openTarget
	_, _, _ = pForeground.Call(at)
	if there() {
		return true
	}
	_, _, _ = pSwitchTo.Call(at, 1)
	if there() {
		return true
	}
	log.Printf("Windows didn't bring %q to the front", classOf(windows.HWND(h)))
	return false
}

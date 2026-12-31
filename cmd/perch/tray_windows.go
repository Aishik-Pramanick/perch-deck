package main

import (
	"log"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	pRegClass    = user32.NewProc("RegisterClassExW")
	pCreateWin   = user32.NewProc("CreateWindowExW")
	pDefProc     = user32.NewProc("DefWindowProcW")
	pGetMessage  = user32.NewProc("GetMessageW")
	pDispatch    = user32.NewProc("DispatchMessageW")
	pTranslate   = user32.NewProc("TranslateMessage")
	pLoadImage   = user32.NewProc("LoadImageW")
	pLoadIcon    = user32.NewProc("LoadIconW")
	pPopup       = user32.NewProc("CreatePopupMenu")
	pAppend      = user32.NewProc("AppendMenuW")
	pTrack       = user32.NewProc("TrackPopupMenu")
	pDestroyMenu = user32.NewProc("DestroyMenu")
	pForeground  = user32.NewProc("SetForegroundWindow")
	pCursor      = user32.NewProc("GetCursorPos")
	pRegMessage  = user32.NewProc("RegisterWindowMessageW")
	pModule      = kernel32.NewProc("GetModuleHandleW")
)

type notifyIcon struct {
	size             uint32
	hwnd             uintptr
	id, flags, msg   uint32
	icon             uintptr
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	version          uint32
	title            [64]uint16
	infoFlags        uint32
	guid             windows.GUID
	balloon          uintptr
}

const wmTray = 0x8001

// runTray shows the icon near the clock and handles its menu. It never returns.
func runTray(a *App, settingsURL string) {
	runtime.LockOSThread()
	inst, _, _ := pModule.Call(0)
	icon, _, _ := pLoadImage.Call(inst, 1, 1, 0, 0, 0x40) // the icon built into the exe
	if icon == 0 {
		icon, _, _ = pLoadIcon.Call(0, 32512)
	}
	nid := notifyIcon{id: 1, flags: 7, msg: wmTray, icon: icon}
	nid.size = uint32(unsafe.Sizeof(nid))
	copy(nid.tip[:], windows.StringToUTF16("Perch"))
	show := func(op uintptr) uintptr {
		r, _, _ := pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&nid)))
		return r
	}
	restarted, _, _ := pRegMessage.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))

	proc := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		switch msg {
		case wmTray:
			switch lp & 0xFFFF {
			case 0x0202: // left click
				go func() { _ = openTarget(settingsURL) }()
			case 0x0205: // right click
				switch trayMenu(hwnd) {
				case 1:
					go func() { _ = openTarget(settingsURL) }()
				case 2:
					go func() { _ = openTarget("http://localhost:8777/") }()
				case 3:
					a.tabletOff(false)
					a.quit()
				}
			}
			return 0
		case 0x0218: // the PC goes to sleep or wakes up, and the tablet follows
			switch wp {
			case 4:
				a.tabletOff(false)
			case 0x12:
				go a.link.again()
			}
			return 1
		case 0x0016: // Windows is shutting down or signing out
			if signingOut := lp&0x80000000 != 0; wp != 0 && !(signingOut && tellLeaving()) {
				a.tabletOff(!signingOut)
			}
			if wp != 0 {
				a.leave() // so the next start of Windows can be heard
			}
			return 0
		case restarted: // Explorer restarted, so the icon has to be added again
			show(0)
			return 0
		}
		r, _, _ := pDefProc.Call(hwnd, msg, wp, lp)
		return r
	})
	class := utf16("PCDeckTray")
	wc := struct {
		size, style            uint32
		proc                   uintptr
		clsExtra, wndExtra     int32
		inst, icon, cursor, bg uintptr
		menu, name             *uint16
		small                  uintptr
	}{proc: proc, inst: inst, name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	_, _, _ = pRegClass.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, err := pCreateWin.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		log.Printf("tray window: %v", err)
		select {}
	}
	nid.hwnd = hwnd
	a.quit = func() {
		a.leave()
		show(2)
		os.Exit(0)
	}
	if show(0) == 0 {
		log.Print("tray icon not added yet; waiting for the taskbar")
	}
	var m struct {
		hwnd   uintptr
		msg    uint32
		wp, lp uintptr
		time   uint32
		x, y   int32
		_      uint32
	}
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			show(2)
			os.Exit(0)
		}
		_, _, _ = pTranslate.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func trayMenu(hwnd uintptr) uintptr {
	menu, _, _ := pPopup.Call()
	defer pDestroyMenu.Call(menu)
	add := func(id uintptr, text string) {
		_, _, _ = pAppend.Call(menu, 0, id, uintptr(unsafe.Pointer(utf16(text))))
	}
	add(1, "Settings")
	add(2, "Open the deck on this PC")
	_, _, _ = pAppend.Call(menu, 0x800, 0, 0)
	add(3, "Quit Perch")
	var pt struct{ x, y int32 }
	_, _, _ = pCursor.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = pForeground.Call(hwnd)
	id, _, _ := pTrack.Call(menu, 0x0100, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	return id
}

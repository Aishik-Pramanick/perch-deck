package main

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pShowAsync   = user32.NewProc("ShowWindowAsync")
	pSetPos      = user32.NewProc("SetWindowPos")
	pGetLong     = user32.NewProc("GetWindowLongPtrW")
	pFindWinEx   = user32.NewProc("FindWindowExW")
	pPost        = user32.NewProc("PostMessageW")
	pSendTimeout = user32.NewProc("SendMessageTimeoutW")
	pExecState   = kernel32.NewProc("SetThreadExecutionState")
	pCanHiber    = powrprof.NewProc("IsPwrHibernateAllowed")
	pBinInfo     = shell32.NewProc("SHQueryRecycleBinW")
	pBinEmpty    = shell32.NewProc("SHEmptyRecycleBinW")
)

// runAction does what has no shortcut of its own. The words it returns are shown on the tablet.
func runAction(id string) (say, sign string, err error) {
	switch id {
	case "lock":
		if r, _, e := pLock.Call(); r == 0 {
			err = e
		}
	case "closeapp":
		if _, err = frontApplication(); err == nil {
			err = sendKeys([]uint16{vkAlt, 0x73})
		}
	case "minimize":
		var h uintptr
		if h, err = frontApplication(); err == nil {
			_, _, _ = pShowAsync.Call(h, 6)
		}
	case "ontop":
		return keepOnTop()
	case "taskmgr":
		err = openTarget("taskmgr.exe")
	case "micmute":
		err = toggleMic()
	case "screenoff":
		const broadcast, sysCommand, monitorPower = 0xFFFF, 0x0112, 0xF170
		_, _, _ = pSendNotify.Call(broadcast, sysCommand, monitorPower, 2)
	case "awake":
		if awake.toggle() {
			return "The PC stays awake", "awake", nil
		}
		return "The PC may sleep again", "sleep", nil
	case "darklight":
		return darkOrLight()
	case "desktopicons":
		err = desktopIcons()
	case "emptybin":
		return emptyBin()
	case "sleep":
		go func() { _, _, _ = pSuspend.Call(0, 0, 0) }()
	case "hibernate":
		if r, _, _ := pCanHiber.Call(); byte(r) == 0 {
			return "", "", errors.New("Hibernate is turned off in Windows.")
		}
		go func() { _, _, _ = pSuspend.Call(1, 0, 0) }()
	case "signout", "shutdown", "restart":
		args := map[string][]string{"signout": {"/l"}, "shutdown": {"/s", "/t", "0"}, "restart": {"/r", "/t", "0"}}[id] // a delay would also force programs to close
		c := exec.Command("shutdown.exe", args...)
		hideWindow(c)
		err = c.Run()
	default:
		err = errors.New("Unknown action.")
	}
	return
}

// frontApplication is the window in front, unless that is the desktop or the taskbar. There, closing would
// open Windows' own shut down window.
func frontApplication() (uintptr, error) {
	switch frontClass() {
	case "", "#32769", "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
		return 0, errors.New("No app is in front on the PC.")
	}
	h, _, _ := pFront.Call()
	return h, nil
}

func keepOnTop() (say, sign string, err error) {
	h, err := frontApplication()
	if err != nil {
		return "", "", err
	}
	const exStyle, topmost, noMoveSizeOrFocus = ^uintptr(19), 8, 0x13 // GWL_EXSTYLE is -20
	style, _, _ := pGetLong.Call(h, exStyle)
	place, say := ^uintptr(0), "Stays on top" // HWND_TOPMOST is -1, HWND_NOTOPMOST is -2
	if style&topmost != 0 {
		place, say = ^uintptr(1), "No longer on top"
	}
	if r, _, _ := pSetPos.Call(h, place, 0, 0, 0, 0, noMoveSizeOrFocus); r == 0 {
		return "", "", errors.New("Windows doesn't allow this for the app in front.")
	}
	return say, "ontop", nil
}

const themeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

// darkOrLight switches Windows and its apps together.
func darkOrLight() (say, sign string, err error) {
	now, found := regDword(themeKey, "AppsUseLightTheme")
	next, say := uint32(0), "Dark mode"
	if found && now == 0 {
		next, say = 1, "Light mode"
	}
	for _, name := range []string{"AppsUseLightTheme", "SystemUsesLightTheme"} {
		const dword = 4
		if r, _, _ := pRegSet.Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(themeKey))), uintptr(unsafe.Pointer(utf16(name))), dword, uintptr(unsafe.Pointer(&next)), 4); r != 0 {
			return "", "", fmt.Errorf("Windows didn't save the change. (%d)", r)
		}
	}
	go func() { // open windows hear about it one by one, and a stuck one must not hold up the rest
		const broadcast, settingChange, skipStuck = 0xFFFF, 0x1A, 2
		_, _, _ = pSendTimeout.Call(broadcast, settingChange, 0, uintptr(unsafe.Pointer(utf16("ImmersiveColorSet"))), skipStuck, 300, 0)
	}()
	return say, "darklight", nil
}

// desktopIcons presses "Show desktop icons" in the desktop's own menu.
func desktopIcons() error {
	child := func(parent, after uintptr, class string) uintptr {
		h, _, _ := pFindWinEx.Call(parent, after, uintptr(unsafe.Pointer(utf16(class))), 0)
		return h
	}
	icons := child(child(0, 0, "Progman"), 0, "SHELLDLL_DefView")
	for w := child(0, 0, "WorkerW"); icons == 0 && w != 0; w = child(0, w, "WorkerW") {
		icons = child(w, 0, "SHELLDLL_DefView")
	}
	if icons == 0 {
		return errors.New("Windows' desktop didn't answer.")
	}
	const command, showIcons = 0x111, 0x7402
	_, _, _ = pPost.Call(icons, command, showIcons, 0)
	return nil
}

// emptyBin leaves the last word to Windows, which asks on the PC before anything is gone for good.
func emptyBin() (say, sign string, err error) {
	var info struct {
		size         uint32
		bytes, items int64
	}
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, _ := pBinInfo.Call(0, uintptr(unsafe.Pointer(&info))); int32(r) < 0 {
		return "", "", errors.New("The Recycle Bin couldn't be read.")
	}
	if info.items == 0 {
		return "The bin is empty already", "emptybin", nil
	}
	_ = sendKeys([]uint16{0xE8}) // lets the question come to the front
	go func() {
		runtime.LockOSThread()
		_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
		_, _, _ = pBinEmpty.Call(0, 0, 0)
		windows.CoUninitialize()
	}()
	return "Windows asks on the PC", "emptybin", nil
}

// waker keeps the PC and its screens on. Windows ties that to a thread, so one stays for as long as it lasts.
type waker struct {
	mu   sync.Mutex
	stop chan struct{}
}

var awake waker

func (k *waker) toggle() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.stop != nil {
		close(k.stop)
		k.stop = nil
		return false
	}
	stop, ready := make(chan struct{}), make(chan struct{})
	k.stop = stop
	go func() {
		runtime.LockOSThread() // never unlocked, so the thread and its wish end together
		const lasting, system, display = 0x80000000, 1, 2
		_, _, _ = pExecState.Call(lasting | system | display)
		close(ready)
		<-stop
		_, _, _ = pExecState.Call(lasting)
	}()
	<-ready
	return true
}

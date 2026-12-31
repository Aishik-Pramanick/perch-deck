package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows service behind the tablet's lock screen. It runs as LocalSystem from boot, out of
// Program Files, where ordinary programs can't change it.

const svcName = "PCDeckLock"

// fakeSession is only set in test builds: a file that says signin, locked or open.
var fakeSession = ""

var (
	wtsapi32      = windows.NewLazySystemDLL("wtsapi32.dll")
	pWTSQuery     = wtsapi32.NewProc("WTSQuerySessionInformationW")
	pInputDesktop = user32.NewProc("OpenInputDesktop")
	pSetDesktop   = user32.NewProc("SetThreadDesktop")
	pObjectInfo   = user32.NewProc("GetUserObjectInformationW")
	pVkScan       = user32.NewProc("VkKeyScanW")
	pMapKey       = user32.NewProc("MapVirtualKeyW")
	pStayOn       = kernel32.NewProc("SetThreadExecutionState")
)

type svcConfig struct {
	Serial string `json:"serial"`
	ADBKey string `json:"adbKey"` // the key the tablet already trusts
	Hour24 bool   `json:"hour24"`
}

func svcDir() string {
	d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		d = `C:\Program Files`
	}
	return filepath.Join(d, oldName)
}

// ---- running as the service ----

var svcHandle windows.Handle

func setSvcState(state uint32) {
	s := windows.SERVICE_STATUS{ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, CurrentState: state}
	if state == windows.SERVICE_RUNNING {
		s.ControlsAccepted = windows.SERVICE_ACCEPT_STOP | windows.SERVICE_ACCEPT_SHUTDOWN | windows.SERVICE_ACCEPT_POWEREVENT
	}
	_ = windows.SetServiceStatus(svcHandle, &s)
}

func runService() {
	openLog(filepath.Join(svcDir(), "service.log"))
	stop := make(chan struct{})
	var sl *Link
	var front *Front
	started := false
	control := syscall.NewCallback(func(ctl, event, data, ctx uintptr) uintptr {
		switch ctl {
		case windows.SERVICE_CONTROL_STOP, windows.SERVICE_CONTROL_SHUTDOWN:
			setSvcState(windows.SERVICE_STOP_PENDING)
			if ctl == windows.SERVICE_CONTROL_SHUTDOWN && sl != nil {
				front.goDark(offFor, "Windows shuts down")
				time.Sleep(150 * time.Millisecond)
				sl.screen(false)
			}
			close(stop)
		case windows.SERVICE_CONTROL_POWEREVENT:
			if sl != nil && event == 4 { // sleep, and also a shutdown with Windows' fast startup
				front.goDark(offFor, "the PC goes to sleep")
				time.Sleep(150 * time.Millisecond)
				sl.screen(false)
			} else if sl != nil && event == 0x12 {
				log.Print("the PC woke up")
				sl.set(func(s *LinkStatus) { s.Ready = false })
				front.goBright()
				go sl.refresh()
			}
		}
		return 0
	})
	main := syscall.NewCallback(func(argc uint32, argv uintptr) uintptr {
		h, err := windows.RegisterServiceCtrlHandlerEx(utf16(svcName), control, 0)
		if err != nil {
			log.Printf("service control: %v", err)
			return 0
		}
		svcHandle = h
		setSvcState(windows.SERVICE_START_PENDING)
		if !started {
			started = true
			sl, front = startFront()
		}
		setSvcState(windows.SERVICE_RUNNING)
		<-stop
		setSvcState(windows.SERVICE_STOPPED)
		return 0
	})
	table := []windows.SERVICE_TABLE_ENTRY{{ServiceName: utf16(svcName), ServiceProc: main}, {}}
	if err := windows.StartServiceCtrlDispatcher(&table[0]); err != nil {
		log.Printf("service: %v", err)
	}
}

// startFront opens the tablet's address and links the tablet while nobody is signed in.
func startFront() (*Link, *Front) {
	log.Printf("service %d (Perch %s) started, %d s after Windows", serviceVersion, version, upSeconds())
	var cfg svcConfig
	b, _ := os.ReadFile(filepath.Join(svcDir(), "service.json"))
	_ = json.Unmarshal(b, &cfg)
	if cfg.ADBKey != "" {
		_ = os.Setenv("ADB_VENDOR_KEYS", cfg.ADBKey)
	}
	adbOnly = filepath.Join(svcDir(), "adb.exe")

	f := newFront()
	f.logFile = filepath.Join(svcDir(), "service.log")
	f.keep = filepath.Join(svcDir(), "look.json")
	if b, err := os.ReadFile(f.keep); err == nil {
		var l Look
		_ = json.Unmarshal(b, &l)
		f.setLook(l, false)
	}
	f.session, f.enter, f.power = consoleSession, enterSecret, lockPower
	f.clock = func() (string, string, string) {
		t := time.Now()
		if cfg.Hour24 {
			return t.Format("15:04"), "", t.Format("Monday 2 January")
		}
		return t.Format("3:04"), t.Format("PM"), t.Format("Monday 2 January")
	}
	if fakeSession != "" {
		f.session = func() string { b, _ := os.ReadFile(fakeSession); return strings.TrimSpace(string(b)) }
		f.enter = func(s string) error {
			if s == "2468" {
				return os.WriteFile(fakeSession, []byte("open"), 0o600)
			}
			return nil
		}
		f.power = func(string) error { return nil }
	}
	go f.watch()
	go func() {
		for ; ; time.Sleep(300 * time.Millisecond) { // the desktop Perch lets go of the address when it sees us
			l, err := net.Listen("tcp", deckAddr)
			if err == nil {
				log.Printf("tablet address open, %d s after Windows", upSeconds())
				log.Print((&http.Server{Handler: f.handler(), ReadHeaderTimeout: 5 * time.Second}).Serve(l))
			}
		}
	}()

	store := &Store{c: Config{Tablet: cfg.Serial}}
	l := newLink(store)
	l.bare = true
	l.idle = func() bool { s := f.state(); return s.App || s.State == "open" || s.State == "" || s.State == "off" }
	l.watching = f.watchers
	go l.run()
	return l, f
}

// consoleSession says what the person in front of the PC sees.
func consoleSession() string {
	id := windows.WTSGetActiveConsoleSessionId()
	if id == 0xFFFFFFFF {
		return "signin"
	}
	flags, user, ok := sessionFlags(id)
	switch {
	case !ok || !user:
		return "signin"
	case flags == 1:
		return "open"
	}
	return "locked"
}

// pcLocked reports whether the session this program runs in is locked. It asks Windows itself, so it is
// right with and without the tablet's lock screen.
func pcLocked() bool {
	flags, _, ok := sessionFlags(0xFFFFFFFF)
	return ok && flags == 0
}

// sessionFlags is 0 for a locked session and 1 for an open one.
func sessionFlags(id uint32) (flags int32, user, ok bool) {
	var p unsafe.Pointer
	var n uint32
	const sessionInfoEx = 25
	r, _, _ := pWTSQuery.Call(0, uintptr(id), sessionInfoEx, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || p == nil {
		return 0, false, false
	}
	defer windows.WTSFreeMemory(uintptr(p))
	i := (*struct {
		Level, _   uint32
		Session    uint32
		Connect    int32
		Flags      int32
		WinStation [33]uint16
		User       [21]uint16
	})(p)
	if n < uint32(unsafe.Sizeof(*i)) {
		return 0, false, false
	}
	return i.Flags, i.User[0] != 0, true
}

func enablePrivilege(name string) {
	var t windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &t) != nil {
		return
	}
	defer t.Close()
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	if windows.LookupPrivilegeValue(nil, utf16(name), &p.Privileges[0].Luid) == nil {
		p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
		_ = windows.AdjustTokenPrivileges(t, false, &p, 0, nil, nil)
	}
}

func lockPower(what string) error {
	arg := "/s"
	switch what {
	case "sleep":
		enablePrivilege("SeShutdownPrivilege")
		go func() { _, _, _ = pSuspend.Call(0, 0, 0) }()
		return nil
	case "restart":
		arg = "/r"
	}
	c := exec.Command("shutdown.exe", arg, "/t", "0") // a delay would also force programs to close
	hideWindow(c)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("Windows didn’t do that. (%s)", strings.TrimSpace(string(out)))
	}
	return nil
}

// enterSecret starts a helper on the sign-in screen, because a service can't reach it from its own
// session. The secret goes through a pipe, never on a command line or to disk.
func enterSecret(secret string) error {
	session := windows.WTSGetActiveConsoleSessionId()
	if session == 0xFFFFFFFF {
		return errors.New("no console session")
	}
	var own, token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &own); err != nil {
		return must(err, "own token")
	}
	defer own.Close()
	if err := windows.DuplicateTokenEx(own, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &token); err != nil {
		return must(err, "copy token")
	}
	defer token.Close()
	if err := windows.SetTokenInformation(token, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), 4); err != nil {
		return must(err, "move token")
	}

	var r, w windows.Handle
	sa := windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(sa))
	if err := windows.CreatePipe(&r, &w, &sa, 0); err != nil {
		return must(err, "pipe")
	}
	_ = windows.SetHandleInformation(w, windows.HANDLE_FLAG_INHERIT, 0)
	pipe := os.NewFile(uintptr(w), "pipe")
	defer pipe.Close()

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	si := windows.StartupInfo{Desktop: utf16(`winsta0\winlogon`), Flags: windows.STARTF_USESTDHANDLES, StdInput: r}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	err = windows.CreateProcessAsUser(token, utf16(exe), utf16(`"`+exe+`" -enter`), nil, nil, true, windows.CREATE_NO_WINDOW, nil, nil, &si, &pi)
	_ = windows.CloseHandle(r)
	if err != nil {
		return must(err, "helper")
	}
	defer windows.CloseHandle(pi.Process)
	_ = windows.CloseHandle(pi.Thread)
	_, err = pipe.Write([]byte(secret))
	_ = pipe.Close()
	if err != nil {
		return must(err, "helper pipe")
	}
	if ev, _ := windows.WaitForSingleObject(pi.Process, 12000); ev != windows.WAIT_OBJECT_0 {
		_ = windows.TerminateProcess(pi.Process, 9)
		return errors.New("the helper took too long")
	}
	var code uint32
	_ = windows.GetExitCodeProcess(pi.Process, &code)
	if code != 0 {
		return fmt.Errorf("helper stopped with %d", code)
	}
	return nil
}

// ---- the helper on the sign-in screen ----

// frontDesktop attaches this thread to whatever Windows shows now, and returns its name: "Winlogon" for
// the sign-in screen, "Default" for a person's own desktop.
func frontDesktop() string {
	h, _, _ := pInputDesktop.Call(0, 0, 0x10000000) // full access
	if h == 0 {
		return ""
	}
	var name [64]uint16
	var n uint32
	_, _, _ = pObjectInfo.Call(h, 2, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&n)))
	if r, _, _ := pSetDesktop.Call(h); r == 0 {
		return ""
	}
	return windows.UTF16ToString(name[:])
}

// signInDesktop is false when anything but the sign-in screen is in front, so a PIN can never end up in
// an ordinary window.
func signInDesktop() bool { return strings.EqualFold(frontDesktop(), signInName) }

func tap(vk uint16, with ...uint16) error {
	var in []keyInput
	ev := func(k uint16, flags uint32) {
		scan, _, _ := pMapKey.Call(uintptr(k), 0)
		in = append(in, keyInput{typ: 1, vk: k, scan: uint16(scan), flags: flags})
	}
	for _, m := range with {
		ev(m, 0)
	}
	ev(vk, 0)
	ev(vk, 2)
	for i := len(with) - 1; i >= 0; i-- {
		ev(with[i], 2)
	}
	r, _, err := pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(r) != len(in) {
		return err
	}
	return nil
}

// enterOnSignIn is the helper's whole job. Exit codes: 3 the sign-in screen didn't come, 4 a key was refused.
func enterOnSignIn() int {
	runtime.LockOSThread()
	b, _ := io.ReadAll(io.LimitReader(os.Stdin, 256))
	secret := []rune(string(b))
	defer func() {
		clear(b)
		clear(secret)
	}()
	if len(secret) == 0 {
		return 3
	}
	openLog(filepath.Join(svcDir(), "service.log"))
	_, _, _ = pStayOn.Call(3) // turn the monitor on
	locked := func() bool { return consoleSession() == "locked" }
	if !reachSignIn(frontDesktop, locked, func(vk uint16) error { return tap(vk) }, 6*time.Second) {
		return 3
	}
	// Space lifts the picture, or closes "That PIN is incorrect". In the box it is just a character to erase.
	if tap(0x20) != nil {
		return 4
	}
	time.Sleep(900 * time.Millisecond)
	if !signInDesktop() {
		return 3
	}
	// Twice, because the first round may only wake the monitor or lift the picture.
	for round := 0; round < 2; round++ {
		_ = tap('A', vkCtrl)
		for i := 0; i < 24; i++ {
			_ = tap(0x08)
		}
		time.Sleep(350 * time.Millisecond)
	}
	for _, c := range secret {
		vk, mods, ok := keyFor(c)
		if !ok {
			return 5
		}
		if !signInDesktop() {
			return 0 // Windows accepts a PIN at its last digit
		}
		if tap(vk, mods...) != nil {
			return 4
		}
		time.Sleep(18 * time.Millisecond)
	}
	time.Sleep(450 * time.Millisecond)
	if signInDesktop() {
		_ = tap(0x0D)
	}
	return 0
}

func keyFor(c rune) (vk uint16, mods []uint16, ok bool) {
	if c >= '0' && c <= '9' {
		return uint16(c), nil, true
	}
	if c > 0xFFFF {
		return 0, nil, false
	}
	r, _, _ := pVkScan.Call(uintptr(c))
	if int16(r) == -1 {
		return 0, nil, false
	}
	for i, m := range []uint16{vkShift, vkCtrl, vkAlt} {
		if r>>8&(1<<i) != 0 {
			mods = append(mods, m)
		}
	}
	return uint16(r & 0xFF), mods, true
}

// ---- installing and removing, run once with administrator rights ----

func openSvc(access uint32) (mgr, svc windows.Handle, err error) {
	if mgr, err = windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT); err != nil {
		return
	}
	if svc, err = windows.OpenService(mgr, utf16(svcName), access); err != nil {
		_ = windows.CloseServiceHandle(mgr)
	}
	return
}

// serviceState is "" when it isn't installed, otherwise "running" or "stopped".
func serviceState() string {
	m, s, err := openSvc(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return ""
	}
	defer windows.CloseServiceHandle(m)
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	if windows.QueryServiceStatus(s, &st) == nil && (st.CurrentState == windows.SERVICE_RUNNING || st.CurrentState == windows.SERVICE_START_PENDING) {
		return "running"
	}
	return "stopped"
}

func stopAndDelete() {
	m, s, err := openSvc(windows.SERVICE_STOP | windows.SERVICE_QUERY_STATUS | windows.DELETE)
	if err != nil {
		return
	}
	var st windows.SERVICE_STATUS
	_ = windows.ControlService(s, windows.SERVICE_CONTROL_STOP, &st)
	for i := 0; i < 50; i++ {
		if windows.QueryServiceStatus(s, &st) != nil || st.CurrentState == windows.SERVICE_STOPPED {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = windows.DeleteService(s)
	_ = windows.CloseServiceHandle(s)
	_ = windows.CloseServiceHandle(m)
}

func installService(cfg svcConfig, adb string) error {
	stopAndDelete()
	dir := svcDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	exe := filepath.Join(dir, "PCDeckService.exe")
	if err := copyFile(self, exe); err != nil {
		return err
	}
	if out, err := exec.Command(filepath.Join(dir, "adb.exe"), "kill-server").CombinedOutput(); err != nil {
		log.Printf("adb: %v %s", err, out)
	}
	for _, n := range []string{"adb.exe", "AdbWinApi.dll", "AdbWinUsbApi.dll"} {
		if err := copyFile(filepath.Join(filepath.Dir(adb), n), filepath.Join(dir, n)); err != nil && (n == "adb.exe" || !os.IsNotExist(err)) {
			return err
		}
	}
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, "service.json"), b, 0o644); err != nil {
		return err
	}
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_CREATE_SERVICE)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m)
	var s windows.Handle
	for i := 0; ; i++ { // Windows can still be clearing the old one away
		s, err = windows.CreateService(m, utf16(svcName), utf16("Perch lock screen"), windows.SERVICE_ALL_ACCESS, windows.SERVICE_WIN32_OWN_PROCESS,
			windows.SERVICE_AUTO_START, windows.SERVICE_ERROR_NORMAL, utf16(`"`+exe+`" -service`), nil, nil, nil, nil, nil)
		if err == nil || i == 20 {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(s)
	d := windows.SERVICE_DESCRIPTION{Description: utf16("Shows the lock screen on the Perch tablet and lets it sign in to Windows.")}
	_ = windows.ChangeServiceConfig2(s, windows.SERVICE_CONFIG_DESCRIPTION, (*byte)(unsafe.Pointer(&d)))
	again := []windows.SC_ACTION{{Type: windows.SC_ACTION_RESTART, Delay: 2000}, {Type: windows.SC_ACTION_RESTART, Delay: 10000}, {Type: windows.SC_ACTION_RESTART, Delay: 60000}}
	fa := windows.SERVICE_FAILURE_ACTIONS{ResetPeriod: 3600, ActionsCount: uint32(len(again)), Actions: &again[0]}
	_ = windows.ChangeServiceConfig2(s, windows.SERVICE_CONFIG_FAILURE_ACTIONS, (*byte)(unsafe.Pointer(&fa)))
	return windows.StartService(s, 0, nil)
}

func removeService() error {
	stopAndDelete()
	c := exec.Command(filepath.Join(svcDir(), "adb.exe"), "kill-server") // it would keep its own file in use
	hideWindow(c)
	_ = c.Run()
	var err error
	for i := 0; i < 20; i++ {
		if err = os.RemoveAll(svcDir()); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// askAdmin runs this program again with administrator rights. Windows shows its own question first.
func askAdmin(args string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	_ = sendKeys([]uint16{0xE8})
	err = windows.ShellExecute(0, utf16("runas"), utf16(exe), utf16(args), nil, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errors.New("You chose No in the Windows permission window, so nothing was changed.")
	}
	return must(err, "Windows couldn't ask for permission")
}

func hour24() bool {
	st := windows.Systemtime{Year: 2026, Month: 1, Day: 1, Hour: 13}
	var b [40]uint16
	_, _, _ = pTimeFormat.Call(0, 2, uintptr(unsafe.Pointer(&st)), 0, uintptr(unsafe.Pointer(&b[0])), 40)
	return strings.Contains(windows.UTF16ToString(b[:]), "13")
}

func userADBKey() string {
	p := filepath.Join(os.Getenv("USERPROFILE"), ".android", "adbkey")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	utf16enc "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	pdh      = windows.NewLazySystemDLL("pdh.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	powrprof = windows.NewLazySystemDLL("powrprof.dll")

	pSendInput   = user32.NewProc("SendInput")
	pLock        = user32.NewProc("LockWorkStation")
	pSendNotify  = user32.NewProc("SendNotifyMessageW")
	pSystemTimes = kernel32.NewProc("GetSystemTimes")
	pMemStatus   = kernel32.NewProc("GlobalMemoryStatusEx")
	pTimeFormat  = kernel32.NewProc("GetTimeFormatEx")
	pDateFormat  = kernel32.NewProc("GetDateFormatEx")
	pSuspend     = powrprof.NewProc("SetSuspendState")
	pPdhOpen     = pdh.NewProc("PdhOpenQueryW")
	pPdhAdd      = pdh.NewProc("PdhAddEnglishCounterW")
	pPdhCollect  = pdh.NewProc("PdhCollectQueryData")
	pPdhArray    = pdh.NewProc("PdhGetFormattedCounterArrayW")
	pCoCreate    = ole32.NewProc("CoCreateInstance")
)

func utf16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

func showError(msg string) {
	_, _ = windows.MessageBox(0, utf16(msg), utf16("Perch"), windows.MB_OK|windows.MB_ICONERROR)
}

// ---- stats ----

type sampler struct {
	procs          *procMeter
	rec            *Recorder
	idle, total    uint64
	query, counter uintptr
	gpuOK          bool
	nv             *nvml
	ifIndex        uint32
	inB, outB      uint64
	at             time.Time
}

func newSampler() *sampler {
	s := &sampler{nv: openNVML(), procs: newProcMeter()}
	if pdh.Load() == nil && pPdhAdd.Find() == nil {
		if r, _, _ := pPdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&s.query))); r == 0 {
			r, _, _ = pPdhAdd.Call(s.query, uintptr(unsafe.Pointer(utf16(`\GPU Engine(*engtype_3D)\Utilization Percentage`))), 0, uintptr(unsafe.Pointer(&s.counter)))
			s.gpuOK = r == 0
		}
	}
	return s
}

func ptr[T any](v T) *T { return &v }

func (s *sampler) sample(o *Snapshot, n int) {
	o.Time, o.Half, o.Date = clock()

	var idle, kern, usr windows.Filetime
	if r, _, _ := pSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kern)), uintptr(unsafe.Pointer(&usr))); r != 0 {
		f := func(t windows.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
		i, t := f(idle), f(kern)+f(usr) // kernel time already includes idle time
		if s.total != 0 && t > s.total {
			o.CPU = ptr(clamp(100 * (1 - float64(i-s.idle)/float64(t-s.total))))
		}
		s.idle, s.total = i, t
	}
	if all := s.procs.read(); o.CPU != nil && len(all) > 0 {
		o.Busy = ""
		if name, cpu := busiest(all); *o.CPU >= 10 && cpu >= 4 {
			o.Busy = strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".EXE")
		}
		if s.rec != nil {
			s.rec.add(time.Now(), *o.CPU, awaySeconds(), all)
		}
	}

	var ms struct {
		Length, Load                                                        uint32
		TotalPhys, AvailPhys, TotalPage, AvailPage, TotalVirt, AvailVirt, X uint64
	}
	ms.Length = uint32(unsafe.Sizeof(ms))
	if r, _, _ := pMemStatus.Call(uintptr(unsafe.Pointer(&ms))); r != 0 && ms.TotalPhys > 0 {
		o.MemTotal, o.MemUsed = ms.TotalPhys, ms.TotalPhys-ms.AvailPhys
		o.Mem = ptr(100 * float64(o.MemUsed) / float64(o.MemTotal))
	}

	o.GPU = s.gpu()
	o.GPUTemp = nil
	if s.nv != nil {
		load, temp, ok := s.nv.read()
		if ok {
			o.GPUTemp = ptr(float64(temp))
			if o.GPU == nil {
				o.GPU = ptr(float64(load))
			}
		}
	}
	s.network(o, n)
	if n%30 == 0 {
		o.Disks = disks()
	}
}

func clamp(v float64) float64 { return math.Max(0, math.Min(100, v)) }

func (s *sampler) gpu() *float64 {
	if !s.gpuOK {
		return nil
	}
	if r, _, _ := pPdhCollect.Call(s.query); r != 0 {
		return nil
	}
	const fmtDouble, moreData = 0x200, 0x800007D2
	var size, count uint32
	r, _, _ := pPdhArray.Call(s.counter, fmtDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if uint32(r) != moreData || size == 0 {
		return nil
	}
	type item struct {
		name   *uint16
		status uint32
		_      uint32
		value  float64
	}
	size += 4096 // processes can appear between the two calls
	buf := make([]uint64, size/8+1)
	r, _, _ = pPdhArray.Call(s.counter, fmtDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 || count == 0 {
		return nil
	}
	// Every program has its own entry. Add them up per graphics chip and show the busiest chip.
	chips, busiest := map[string]float64{}, 0.0
	for _, it := range unsafe.Slice((*item)(unsafe.Pointer(&buf[0])), count) {
		if it.status == 0 || it.status == 1 { // valid or new data
			id := gpuChip(windows.UTF16PtrToString(it.name))
			chips[id] += it.value
			busiest = math.Max(busiest, chips[id])
		}
	}
	runtime.KeepAlive(buf)
	return ptr(clamp(busiest))
}

func (s *sampler) network(o *Snapshot, n int) {
	if n%10 == 0 { // follow the connection that currently reaches the internet
		var idx uint32
		sa := &windows.SockaddrInet4{Addr: [4]byte{1, 1, 1, 1}}
		if windows.GetBestInterfaceEx(sa, &idx) != nil {
			idx = 0
		}
		if idx != s.ifIndex {
			s.ifIndex, s.at = idx, time.Time{}
		}
	}
	o.Down, o.Up = nil, nil
	if s.ifIndex == 0 {
		return
	}
	row := windows.MibIfRow2{InterfaceIndex: s.ifIndex}
	if windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row) != nil {
		return
	}
	now := time.Now()
	if !s.at.IsZero() && row.InOctets >= s.inB && row.OutOctets >= s.outB {
		dt := now.Sub(s.at).Seconds()
		o.Down, o.Up = ptr(float64(row.InOctets-s.inB)/dt), ptr(float64(row.OutOctets-s.outB)/dt)
	}
	s.inB, s.outB, s.at = row.InOctets, row.OutOctets, now
}

func disks() []Disk {
	var out []Disk
	mask, _ := windows.GetLogicalDrives()
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		name := string(rune('A'+i)) + ":"
		root := utf16(name + `\`)
		if windows.GetDriveType(root) != windows.DRIVE_FIXED {
			continue
		}
		var free, total uint64
		if windows.GetDiskFreeSpaceEx(root, &free, &total, nil) == nil && total > 0 {
			out = append(out, Disk{name, free, total})
		}
	}
	return out
}

// clock uses the time format chosen in Windows, without seconds or AM and PM.
// clock gives the time as Windows writes it, with AM or PM apart, and the date.
func clock() (now, half, date string) {
	f := func(p *windows.LazyProc, flags uintptr, pic *uint16, extra ...uintptr) string {
		var b [80]uint16
		a := append([]uintptr{0, flags, 0, uintptr(unsafe.Pointer(pic)), uintptr(unsafe.Pointer(&b[0])), 80}, extra...)
		_, _, _ = p.Call(a...)
		return windows.UTF16ToString(b[:])
	}
	t, d := f(pTimeFormat, 2|4, nil), f(pDateFormat, 0, utf16("dddd d MMMM"), 0)
	if t == "" {
		t = time.Now().Format("3:04")
	}
	if d == "" {
		d = time.Now().Format("Monday 2 January")
	}
	if !hour24() {
		half = strings.ToUpper(f(pTimeFormat, 0, utf16("tt")))
	}
	return t, half, d
}

// nvml reads NVIDIA cards through the driver's own library, when there is one.
type nvml struct {
	dev        uintptr
	temp, util *windows.LazyProc
}

func openNVML() *nvml {
	d := windows.NewLazySystemDLL("nvml.dll")
	if d.Load() != nil {
		return nil
	}
	init, get := d.NewProc("nvmlInit_v2"), d.NewProc("nvmlDeviceGetHandleByIndex_v2")
	n := &nvml{temp: d.NewProc("nvmlDeviceGetTemperature"), util: d.NewProc("nvmlDeviceGetUtilizationRates")}
	for _, p := range []*windows.LazyProc{init, get, n.temp, n.util} {
		if p.Find() != nil {
			return nil
		}
	}
	if r, _, _ := init.Call(); r != 0 {
		return nil
	}
	if r, _, _ := get.Call(0, uintptr(unsafe.Pointer(&n.dev))); r != 0 {
		return nil
	}
	return n
}

func (n *nvml) read() (load, temp uint32, ok bool) {
	var u struct{ gpu, mem uint32 }
	r, _, _ := n.temp.Call(n.dev, 0, uintptr(unsafe.Pointer(&temp)))
	_, _, _ = n.util.Call(n.dev, uintptr(unsafe.Pointer(&u)))
	return u.gpu, temp, r == 0
}

// ---- keyboard and actions ----

type keyInput struct {
	typ   uint32
	_     uint32
	vk    uint16
	scan  uint16
	flags uint32
	time  uint32
	_     uint32
	extra uintptr
	_     uint64
}

func sendKeys(vks []uint16) error {
	var in []keyInput
	ev := func(vk uint16, flags uint32) {
		switch {
		case vk >= 0x21 && vk <= 0x2E, vk == vkWin, vk >= 0xA6 && vk <= 0xB7:
			flags |= 1 // extended key
		}
		in = append(in, keyInput{typ: 1, vk: vk, flags: flags})
	}
	for _, k := range vks {
		ev(k, 0)
	}
	for i := len(vks) - 1; i >= 0; i-- {
		ev(vks[i], 2)
	}
	r, _, err := pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	if int(r) != len(in) {
		return fmt.Errorf("Windows blocked the key press. Unlock the PC, or close the admin window in front. (%v)", err)
	}
	return nil
}

func frontClass() string {
	h, _, _ := pFront.Call()
	if h == 0 {
		return ""
	}
	var b [128]uint16
	_, _, _ = pClassName.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return windows.UTF16ToString(b[:])
}

func openTarget(t string) error {
	if isSettings(t) && openWindow(t) {
		return nil
	}
	if strings.Contains(t, "%") && !strings.Contains(t, "://") {
		var b [2048]uint16
		if n, err := windows.ExpandEnvironmentStrings(utf16(t), &b[0], uint32(len(b))); err == nil && n > 0 && int(n) <= len(b) {
			t = windows.UTF16ToString(b[:])
		}
	}
	// An unassigned key press lets Windows bring the new window to the front.
	_ = sendKeys([]uint16{0xE8})
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // the thread ends with this goroutine, and its COM state with it
		_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
		err := windows.ShellExecute(0, nil, utf16(t), nil, nil, windows.SW_SHOWNORMAL)
		if err != nil && strings.HasPrefix(t, "shell:") {
			err = windows.ShellExecute(0, nil, utf16("explorer.exe"), utf16(t), nil, windows.SW_SHOWNORMAL)
		}
		windows.CoUninitialize()
		done <- err
	}()
	if err := <-done; err != nil {
		return fmt.Errorf("Windows couldn't open “%s”. Check this key in Perch's settings on the PC. (%v)", t, err)
	}
	return nil
}

var (
	pFindWin = user32.NewProc("FindWindowW")
	pIconic  = user32.NewProc("IsIconic")
	pShowWin = user32.NewProc("ShowWindow")
)

// openWindow shows Perch's settings in a window of their own, without tabs and address bar. The browsers
// built on Chromium can do that. It is false with another one, and then the page opens as a tab.
func openWindow(url string) bool {
	_ = sendKeys([]uint16{0xE8})                                           // see openTarget
	for _, title := range []string{settingsTitle, oldName + " settings"} { // it is open already
		h, _, _ := pFindWin.Call(0, uintptr(unsafe.Pointer(utf16(title))))
		if h == 0 {
			continue
		}
		if small, _, _ := pIconic.Call(h); small != 0 {
			_, _, _ = pShowWin.Call(h, windows.SW_RESTORE)
		}
		_, _, _ = pForeground.Call(h)
		return true
	}
	exe := defaultBrowser()
	if !windowBrowser(exe) {
		return false
	}
	c := exec.Command(exe, "--app="+url, "--window-size=1240,820")
	if err := c.Start(); err != nil {
		log.Printf("settings window: %v", err)
		return false
	}
	go func() { _ = c.Wait() }()
	return true
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

var (
	advapi32    = windows.NewLazySystemDLL("advapi32.dll")
	pRegGet     = advapi32.NewProc("RegGetValueW")
	pFront      = user32.NewProc("GetForegroundWindow")
	pClassName  = user32.NewProc("GetClassNameW")
	pRegSet     = advapi32.NewProc("RegSetKeyValueW")
	pRegDelete  = advapi32.NewProc("RegDeleteKeyValueW")
	pRegDelTree = advapi32.NewProc("RegDeleteTreeW")
)

func autostartValue() string {
	exe, _ := os.Executable()
	return `"` + exe + `" -background`
}

// Windows runs a sign-in task at once. Programs in its ordinary startup list wait for the desktop to
// settle, and unsigned ones from a downloaded zip can be held back, so that list is only the fallback.
const taskName = "Perch"

// applyAutostart makes Windows match the setting. It returns "task", "list" or "" for off.
func applyAutostart(on bool) (string, error) {
	if !on {
		_, _ = schtasks("/delete", "/tn", taskName, "/f")
		return "", setRunEntry(false)
	}
	err := createTask()
	if err == nil {
		_ = setRunEntry(false)
		return "task", nil
	}
	log.Printf("sign-in task: %v", err)
	return "list", setRunEntry(true)
}

func schtasks(args ...string) (string, error) {
	c := exec.Command("schtasks.exe", args...)
	hideWindow(c)
	b, err := c.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(b)))
	}
	return string(b), err
}

func createTask() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	f := filepath.Join(os.TempDir(), "pcdeck-task.xml")
	out := []byte{0xFF, 0xFE} // the task tool wants UTF-16
	for _, c := range utf16enc.Encode([]rune(taskXML(u.User.Sid.String(), exe))) {
		out = append(out, byte(c), byte(c>>8))
	}
	if err := os.WriteFile(f, out, 0o600); err != nil {
		return err
	}
	defer os.Remove(f)
	_, err = schtasks("/create", "/tn", taskName, "/xml", f, "/f")
	return err
}

// dropOldName takes the startup entries and the notification sender with the old name out of Windows.
func dropOldName() {
	_, _ = schtasks("/delete", "/tn", oldName, "/f")
	_, _, _ = pRegDelete.Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(runKey))), uintptr(unsafe.Pointer(utf16(oldName))))
	_, _, _ = pRegDelTree.Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(`Software\Classes\AppUserModelId\PCDeck.Notifications`))))
}

func hasRunEntry() bool {
	for _, n := range []string{taskName, oldName} {
		r, _, _ := pRegGet.Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(runKey))), uintptr(unsafe.Pointer(utf16(n))), 2, 0, 0, 0)
		if r == 0 {
			return true
		}
	}
	return false
}

// upSeconds is how long Windows has been running.
func upSeconds() int { return int(windows.DurationSinceBoot().Seconds()) }

// killOther closes other running copies of this program, found by file name.
func killOther() {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		log.Printf("process list: %v", err)
		return
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		name := strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
		if e.ProcessID == uint32(os.Getpid()) || !(strings.HasPrefix(name, "pc deck") || name == strings.ToLower(mainName) || isUpdate(name)) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, e.ProcessID)
		if err == nil {
			err = windows.TerminateProcess(h, 0)
			_ = windows.CloseHandle(h)
		}
		log.Printf("closing %s (%d): %v", name, e.ProcessID, err)
	}
}

func setRunEntry(on bool) error {
	key, name := uintptr(unsafe.Pointer(utf16(runKey))), uintptr(unsafe.Pointer(utf16("Perch")))
	if on {
		v, err := windows.UTF16FromString(autostartValue())
		if err != nil {
			return err
		}
		if r, _, _ := pRegSet.Call(uintptr(windows.HKEY_CURRENT_USER), key, name, 1, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2)); r != 0 {
			return fmt.Errorf("Windows didn't save the startup setting. (%d)", r)
		}
		return nil
	}
	if r, _, _ := pRegDelete.Call(uintptr(windows.HKEY_CURRENT_USER), key, name); r != 0 && r != 2 {
		return fmt.Errorf("Windows didn't change the startup setting. (%d)", r)
	}
	return nil
}

// ---- volume (Windows Core Audio through COM) ----

func guid(s string) *windows.GUID { g, _ := windows.GUIDFromString(s); return &g }

var (
	clsidEnum = guid("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	iidEnum   = guid("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	iidVolume = guid("{5CDF2C82-841E-4546-9722-0CF74078229A}")
)

// call runs method number i of a COM object. What the arguments point to stays in place until it returns.
//
//go:uintptrescapes
func call(obj unsafe.Pointer, i int, args ...uintptr) uintptr {
	vt := *(**[64]uintptr)(obj)
	r, _, _ := syscall.SyscallN(vt[i], append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

func release(obj unsafe.Pointer) { call(obj, 2) }

var comJobs = make(chan func())
var comStart sync.Once

// onCOM runs f on the one thread that uses COM.
func onCOM(f func()) {
	comStart.Do(func() {
		go func() {
			runtime.LockOSThread()
			_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
			for j := range comJobs {
				j()
			}
		}()
	})
	done := make(chan struct{})
	comJobs <- func() { defer close(done); f() }
	<-done
}

const render, capture = 0, 1

func withEndpoint(flow uintptr, f func(vol unsafe.Pointer) error) error {
	err := errors.New("Windows has no sound device right now.")
	onCOM(func() {
		var enum, dev, vol unsafe.Pointer
		if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(clsidEnum)), 0, 23, uintptr(unsafe.Pointer(iidEnum)), uintptr(unsafe.Pointer(&enum))); int32(r) < 0 || enum == nil {
			return
		}
		defer release(enum)
		if r := call(enum, 4, flow, 1, uintptr(unsafe.Pointer(&dev))); int32(r) < 0 || dev == nil {
			return
		}
		defer release(dev)
		if r := call(dev, 3, uintptr(unsafe.Pointer(iidVolume)), 23, 0, uintptr(unsafe.Pointer(&vol))); int32(r) < 0 || vol == nil {
			return
		}
		defer release(vol)
		err = f(vol)
	})
	return err
}

func getMute(vol unsafe.Pointer) bool {
	var m int32
	call(vol, 15, uintptr(unsafe.Pointer(&m)))
	return m != 0
}

func setMute(vol unsafe.Pointer, on bool) error {
	v := uintptr(0)
	if on {
		v = 1
	}
	if r := call(vol, 14, v, 0); int32(r) < 0 {
		return fmt.Errorf("Windows didn't change the mute setting. (0x%x)", uint32(r))
	}
	return nil
}

func audioState() (level *int, muted bool, mic *bool) {
	volume.mu.Lock() // not halfway through a change
	if l, m, err := volume.level(); err == nil {
		level, muted = &l, m
	}
	volume.mu.Unlock()
	_ = withEndpoint(capture, func(vol unsafe.Pointer) error { mic = ptr(getMute(vol)); return nil })
	return
}

var volume = Knob{
	level: func() (level int, muted bool, err error) {
		err = withEndpoint(render, func(vol unsafe.Pointer) error {
			var f float32
			if r := call(vol, 9, uintptr(unsafe.Pointer(&f))); int32(r) < 0 {
				return fmt.Errorf("Windows didn't share the volume. (0x%x)", uint32(r))
			}
			level, muted = int(math.Round(float64(f)*100)), getMute(vol)
			return nil
		})
		return
	},
	setLevel: func(level int) error {
		return withEndpoint(render, func(vol unsafe.Pointer) error {
			if r := call(vol, 7, uintptr(math.Float32bits(float32(level)/100)), 0); int32(r) < 0 {
				return fmt.Errorf("Windows didn't change the volume. (0x%x)", uint32(r))
			}
			return nil
		})
	},
	setMute: func(on bool) error {
		return withEndpoint(render, func(vol unsafe.Pointer) error { return setMute(vol, on) })
	},
	press: func(vk uint16) error { return sendKeys([]uint16{vk}) },
}

func setVolume(level *int, muted *bool) error { return volume.set(level, muted) }

func toggleMic() error {
	err := withEndpoint(capture, func(vol unsafe.Pointer) error { return setMute(vol, !getMute(vol)) })
	if err != nil {
		return errors.New("Windows has no microphone right now.")
	}
	return nil
}

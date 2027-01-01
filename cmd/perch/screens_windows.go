package main

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dxva2        = windows.NewLazySystemDLL("dxva2.dll")
	pPhysCount   = dxva2.NewProc("GetNumberOfPhysicalMonitorsFromHMONITOR")
	pPhysGet     = dxva2.NewProc("GetPhysicalMonitorsFromHMONITOR")
	pPhysDestroy = dxva2.NewProc("DestroyPhysicalMonitors")
	pVCPGet      = dxva2.NewProc("GetVCPFeatureAndVCPFeatureReply")
	pVCPSet      = dxva2.NewProc("SetVCPFeature")
	pBrightGet   = dxva2.NewProc("GetMonitorBrightness")
	pBrightSet   = dxva2.NewProc("SetMonitorBrightness")
	pPathSizes   = user32.NewProc("GetDisplayConfigBufferSizes")
	pPaths       = user32.NewProc("QueryDisplayConfig")
	pPathInfo    = user32.NewProc("DisplayConfigGetDeviceInfo")
	pLayered     = user32.NewProc("SetLayeredWindowAttributes")
	pAffinity    = user32.NewProc("SetWindowDisplayAffinity")
	pWinPos      = user32.NewProc("SetWindowPos")
	pDestroyWin  = user32.NewProc("DestroyWindow")
	pPeek        = user32.NewProc("PeekMessageW")
	pStock       = gdi32.NewProc("GetStockObject")
)

// ---- the Windows theme ----

func regDword(key, name string) (uint32, bool) {
	var v, n uint32 = 0, 4
	r, _, _ := pRegGet.Call(uintptr(windows.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(utf16(key))), uintptr(unsafe.Pointer(utf16(name))),
		0x10, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&n)))
	return v, r == 0
}

func windowsLook() (Look, bool) {
	l := defaultLook
	c, ok := regDword(`Software\Microsoft\Windows\DWM`, "AccentColor") // blue, green and red, from high to low
	if ok {
		l.Accent = fmt.Sprintf("#%02x%02x%02x", c&0xFF, c>>8&0xFF, c>>16&0xFF)
	}
	if v, found := regDword(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "SystemUsesLightTheme"); found {
		l.Light, ok = v != 0, true
	}
	return l, ok
}

// ---- monitor names ----

type displayPath struct {
	srcAdapter windows.LUID
	srcID      uint32
	_          [2]uint32
	dstAdapter windows.LUID
	dstID      uint32
	_          [10]uint32
}

type displayName struct { // DISPLAYCONFIG_TARGET_DEVICE_NAME
	kind, size     uint32
	adapter        windows.LUID
	id             uint32
	flags, tech    uint32
	maker, product uint16
	connector      uint32
	friendly       [64]uint16
	path           [128]uint16
}

type displaySource struct { // DISPLAYCONFIG_SOURCE_DEVICE_NAME
	kind, size uint32
	adapter    windows.LUID
	id         uint32
	gdi        [32]uint16
}

const builtInPanel = 0x80000000

// eachMonitor goes through the connections between names like \\.\DISPLAY1 and the monitors.
func eachMonitor(f func(gdi string, d displayName, ok bool)) {
	const activeOnly = 2
	var np, nm uint32
	if r, _, _ := pPathSizes.Call(activeOnly, uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&nm))); r != 0 || np == 0 {
		return
	}
	paths, modes := make([]displayPath, np), make([][64]byte, max(1, nm))
	if r, _, _ := pPaths.Call(activeOnly, uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&paths[0])), uintptr(unsafe.Pointer(&nm)), uintptr(unsafe.Pointer(&modes[0])), 0); r != 0 {
		return
	}
	for _, p := range paths[:np] {
		src := displaySource{kind: 1, adapter: p.srcAdapter, id: p.srcID}
		src.size = uint32(unsafe.Sizeof(src))
		dst := displayName{kind: 2, adapter: p.dstAdapter, id: p.dstID}
		dst.size = uint32(unsafe.Sizeof(dst))
		if r, _, _ := pPathInfo.Call(uintptr(unsafe.Pointer(&src))); r != 0 {
			continue
		}
		r, _, _ := pPathInfo.Call(uintptr(unsafe.Pointer(&dst)))
		f(windows.UTF16ToString(src.gdi[:]), dst, r == 0)
	}
}

// monitorNames gives the model name each monitor reports.
func monitorNames() map[string]string {
	out := map[string]string{}
	eachMonitor(func(gdi string, d displayName, ok bool) {
		name := ""
		if ok {
			if name = windows.UTF16ToString(d.friendly[:]); name == "" && d.tech == builtInPanel {
				name = "Built-in screen"
			}
		}
		if out[gdi] == "" {
			out[gdi] = name
		}
	})
	return out
}

// ---- the monitor's own brightness, over its cable (DDC/CI) ----

type physicalMonitor struct {
	handle uintptr
	name   [128]uint16
}

var errNoCable = errors.New("the monitor doesn't take brightness orders (DDC/CI)")

var cableMu sync.Mutex // one conversation at a time

func withMonitor(id string, f func(h uintptr) error) error {
	h := monitorHandle(id)
	if h == 0 || pPhysGet.Find() != nil {
		return errNoCable
	}
	cableMu.Lock()
	defer cableMu.Unlock()
	var n uint32
	if r, _, _ := pPhysCount.Call(h, uintptr(unsafe.Pointer(&n))); r == 0 || n == 0 {
		return errNoCable
	}
	all := make([]physicalMonitor, n)
	if r, _, _ := pPhysGet.Call(h, uintptr(n), uintptr(unsafe.Pointer(&all[0]))); r == 0 {
		return errNoCable
	}
	defer pPhysDestroy.Call(uintptr(n), uintptr(unsafe.Pointer(&all[0])))
	err := errNoCable
	for _, m := range all { // more than one when the same picture is shown twice
		if e := f(m.handle); e == nil {
			err = nil
		}
	}
	return err
}

const vcpBrightness = 0x10

var cableMax sync.Map // the largest value each monitor accepts

func readCable(id string) (int, error) {
	level := 0
	err := withMonitor(id, func(h uintptr) error {
		var cur, top, low uint32
		if r, _, _ := pVCPGet.Call(h, vcpBrightness, 0, uintptr(unsafe.Pointer(&cur)), uintptr(unsafe.Pointer(&top))); r == 0 || top == 0 {
			if r, _, _ := pBrightGet.Call(h, uintptr(unsafe.Pointer(&low)), uintptr(unsafe.Pointer(&cur)), uintptr(unsafe.Pointer(&top))); r == 0 || top == 0 {
				return errNoCable
			}
		}
		cableMax.Store(id, top)
		level = min(100, int(math.Round(float64(cur)*100/float64(top))))
		return nil
	})
	return level, err
}

func writeCable(id string, percent int) error {
	top := uint32(100)
	if v, ok := cableMax.Load(id); ok {
		top = v.(uint32)
	}
	v := uintptr(math.Round(float64(percent) * float64(top) / 100))
	return withMonitor(id, func(h uintptr) error {
		if r, _, _ := pVCPSet.Call(h, vcpBrightness, v); r != 0 {
			return nil
		}
		if r, _, _ := pBrightSet.Call(h, v); r != 0 {
			return nil
		}
		return errNoCable
	})
}

// ---- a dark layer, for monitors that don't take orders ----

type dimJob struct {
	s       Screen
	percent int
}

var dimJobs = make(chan dimJob, 16)
var dimStart sync.Once

func dimScreen(s Screen, percent int) {
	dimStart.Do(func() { go dimLoop() })
	dimJobs <- dimJob{s, percent}
}

// dimLoop owns the layers. Clicks go through them, they never take the focus, and screenshots leave them out.
func dimLoop() {
	runtime.LockOSThread()
	inst, _, _ := pModule.Call(0)
	black, _, _ := pStock.Call(4)
	class := utf16("PCDeckDim")
	wc := struct {
		size, style            uint32
		proc                   uintptr
		clsExtra, wndExtra     int32
		inst, icon, cursor, bg uintptr
		menu, name             *uint16
		small                  uintptr
	}{proc: syscall.NewCallback(func(h, m, w, l uintptr) uintptr { r, _, _ := pDefProc.Call(h, m, w, l); return r }), inst: inst, bg: black, name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	_, _, _ = pRegClass.Call(uintptr(unsafe.Pointer(&wc)))
	layers := map[string]uintptr{}
	apply := func(j dimJob) {
		h := layers[j.s.ID]
		if j.percent >= 100 {
			if h != 0 {
				_, _, _ = pDestroyWin.Call(h)
				delete(layers, j.s.ID)
			}
			return
		}
		if h == 0 {
			const look, popup = 0x80000 | 0x20 | 0x8 | 0x80 | 0x08000000, 0x80000000
			h, _, _ = pCreateWin.Call(look, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), popup, uintptr(j.s.X), uintptr(j.s.Y), uintptr(j.s.W), uintptr(j.s.H), 0, 0, inst, 0)
			if h == 0 {
				return
			}
			layers[j.s.ID] = h
			_, _, _ = pAffinity.Call(h, 0x11)
		}
		_, _, _ = pLayered.Call(h, 0, uintptr(230*(100-j.percent)/100), 2)
		_, _, _ = pWinPos.Call(h, ^uintptr(0), uintptr(j.s.X), uintptr(j.s.Y), uintptr(j.s.W), uintptr(j.s.H), 0x10|0x40)
	}
	var m [64]byte
	raise := time.Now()
	for {
		if len(layers) == 0 {
			apply(<-dimJobs)
			continue
		}
		select {
		case j := <-dimJobs:
			apply(j)
		case <-time.After(60 * time.Millisecond):
		}
		for {
			if r, _, _ := pPeek.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); r == 0 {
				break
			}
			_, _, _ = pDispatch.Call(uintptr(unsafe.Pointer(&m)))
		}
		if time.Since(raise) > 2*time.Second { // menus and full screen programs come up above it
			raise = time.Now()
			for _, h := range layers {
				_, _, _ = pWinPos.Call(h, ^uintptr(0), 0, 0, 0, 0, 0x10|0x1|0x2)
			}
		}
	}
}

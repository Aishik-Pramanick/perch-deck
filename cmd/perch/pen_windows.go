package main

import (
	"errors"
	"fmt"
	"image"
	"log"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pPenDevice     = user32.NewProc("CreateSyntheticPointerDevice")
	pPenInject     = user32.NewProc("InjectSyntheticPointerInput")
	pMetrics       = user32.NewProc("GetSystemMetrics")
	pEnumMonitors  = user32.NewProc("EnumDisplayMonitors")
	pMonitorInfo   = user32.NewProc("GetMonitorInfoW")
	pGetDC         = user32.NewProc("GetDC")
	pReleaseDC     = user32.NewProc("ReleaseDC")
	pCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	pDIBSection    = gdi32.NewProc("CreateDIBSection")
	pSelectObject  = gdi32.NewProc("SelectObject")
	pDeleteObject  = gdi32.NewProc("DeleteObject")
	pStretchMode   = gdi32.NewProc("SetStretchBltMode")
	pBrushOrg      = gdi32.NewProc("SetBrushOrgEx")
	pStretchBlt    = gdi32.NewProc("StretchBlt")
	pGdiFlush      = gdi32.NewProc("GdiFlush")
	monitorMu      sync.Mutex
	monitorFound   []Screen
	monitorHandles = map[string]uintptr{}
	monitorVisitor = sync.OnceValue(func() uintptr { return syscall.NewCallback(visitMonitor) })
)

func metric(i uintptr) int { r, _, _ := pMetrics.Call(i); return int(int32(r)) }

type point struct{ x, y int32 }

// penInfo is POINTER_TYPE_INFO holding a POINTER_PEN_INFO.
type penInfo struct {
	typ uint32
	_   uint32

	pointerType, id, frame, flags uint32
	device, window                uintptr
	pixel, himetric               point
	pixelRaw, himetricRaw         point
	time, history                 uint32
	data                          int32
	keys                          uint32
	counter                       uint64
	change                        uint32
	_                             uint32

	penFlags, mask, pressure, rotation uint32
	tiltX, tiltY                       int32

	_ [24]byte // the touch variant is longer
}

const (
	ptPen       = 3
	inRange     = 0x2
	inContact   = 0x4
	isPrimary   = 0x2000
	flagDown    = 0x10000
	flagUpdate  = 0x20000
	flagUp      = 0x40000
	penBarrel   = 1
	hasPressure = 1
)

var penDevice = sync.OnceValues(func() (uintptr, error) {
	if pPenDevice.Find() != nil || pPenInject.Find() != nil {
		return 0, errors.New("This Windows can't take pen input. Choose Mouse in Pen settings.")
	}
	const noRipples = 3
	h, _, err := pPenDevice.Call(ptPen, 1, noRipples)
	if h == 0 {
		return 0, fmt.Errorf("Windows didn't start the pen. Choose Mouse in Pen settings. (%v)", err)
	}
	log.Print("drawing: Windows has a pen")
	return h, nil
})

var (
	penMu   sync.Mutex // one step at a time, also while one tablet screen takes over from another
	asMouse bool       // how the last step went out
	counter = kernel32.NewProc("QueryPerformanceCounter")
	line    = penLine{step: penStepOut, now: microseconds}
	ticks   = sync.OnceValue(func() int64 {
		var f int64
		_, _, _ = kernel32.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&f)))
		return max(1, f)
	})
)

// microseconds is finer than Go's own clock on Windows.
func microseconds() int64 {
	var c int64
	_, _, _ = counter.Call(uintptr(unsafe.Pointer(&c)))
	f := ticks()
	return c/f*1e6 + c%f*1e6/f
}

func penCounts() (retried, lost int) {
	penMu.Lock()
	defer penMu.Unlock()
	return line.retried, line.lost
}

func injectPen(e penEvent, mouse bool) error {
	penMu.Lock()
	defer penMu.Unlock()
	if e.step == penMove || e.step == penUp {
		mouse = asMouse // finish a stroke the way it began
	}
	asMouse = mouse
	if mouse {
		return injectMouse(e)
	}
	return line.send(e)
}

func penStepOut(e penEvent) error {
	h, err := penDevice()
	if err != nil {
		return err
	}
	// Windows counts from the top left corner of all screens together.
	at := point{int32(e.x - metric(76)), int32(e.y - metric(77))}
	i := penInfo{typ: ptPen, pointerType: ptPen, pixel: at, pixelRaw: at, flags: isPrimary}
	switch e.step {
	case penHover:
		i.flags |= inRange | flagUpdate
	case penDown:
		i.flags |= inRange | inContact | flagDown
	case penMove:
		i.flags |= inRange | inContact | flagUpdate
	case penUp:
		i.flags |= inRange | flagUp
	case penLeave:
		i.flags |= flagUpdate
	}
	if e.right {
		i.penFlags = penBarrel
	}
	if i.flags&inContact != 0 {
		i.mask, i.pressure = hasPressure, uint32(max(1, e.pressure*1024))
	}
	if r, _, err := pPenInject.Call(h, uintptr(unsafe.Pointer(&i)), 1); r == 0 {
		if err == windows.ERROR_INVALID_PARAMETER {
			return errRefused
		}
		return fmt.Errorf("Windows doesn't allow the pen here. An admin window may be in front. (%v)", err)
	}
	return nil
}

type mouseInput struct {
	typ    uint32
	_      uint32
	dx, dy int32
	data   uint32
	flags  uint32
	time   uint32
	_      uint32
	extra  uintptr
}

func injectMouse(e penEvent) error {
	if e.again {
		return nil
	}
	const move, absolute, allScreens = 0x1, 0x8000, 0x4000
	in := mouseInput{flags: move | absolute | allScreens}
	scale := func(v, from, size int) int32 { return int32((float64(v-from) + .5) * 65536 / float64(max(1, size))) }
	in.dx, in.dy = scale(e.x, metric(76), metric(78)), scale(e.y, metric(77), metric(79))
	down, up := uint32(0x2), uint32(0x4)
	if e.right {
		down, up = 0x8, 0x10
	}
	switch e.step {
	case penDown:
		in.flags |= down
	case penUp:
		in.flags |= up
	case penLeave:
		return nil
	}
	return sendMouse(in)
}

func sendMouse(in mouseInput) error {
	if r, _, err := pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); r != 1 {
		return fmt.Errorf("Windows blocked the mouse. (%v)", err)
	}
	return nil
}

func turnWheel(n int) error { return sendMouse(mouseInput{flags: 0x800, data: uint32(int32(n * 120))}) }

// holdKeys presses keys and leaves them down, or lets them go.
func holdKeys(vks []uint16, down bool) error {
	var in []keyInput
	ev := func(vk uint16, flags uint32) {
		if vk >= 0x21 && vk <= 0x2E || vk == vkWin {
			flags |= 1
		}
		scan, _, _ := pMapKey.Call(uintptr(vk), 0)
		in = append(in, keyInput{typ: 1, vk: vk, scan: uint16(scan), flags: flags})
	}
	if down {
		for _, k := range vks {
			ev(k, 0)
		}
	} else {
		if k := vks[len(vks)-1]; k == vkAlt || k == vkWin { // alone, these would open a menu
			ev(0xE8, 0)
			ev(0xE8, 2)
		}
		for i := len(vks) - 1; i >= 0; i-- {
			ev(vks[i], 2)
		}
	}
	if r, _, err := pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0])); int(r) != len(in) {
		return fmt.Errorf("Windows blocked the key press. (%v)", err)
	}
	return nil
}

// ---- screens ----

func visitMonitor(h, dc, rect, data uintptr) uintptr {
	var i struct {
		size          uint32
		monitor, work windows.Rect
		flags         uint32
		device        [32]uint16
	}
	i.size = uint32(unsafe.Sizeof(i))
	if r, _, _ := pMonitorInfo.Call(h, uintptr(unsafe.Pointer(&i))); r != 0 {
		m, id := i.monitor, windows.UTF16ToString(i.device[:])
		monitorHandles[id] = h
		monitorFound = append(monitorFound, Screen{ID: id, Main: i.flags&1 != 0,
			X: int(m.Left), Y: int(m.Top), W: int(m.Right - m.Left), H: int(m.Bottom - m.Top)})
	}
	return 1
}

func findMonitors() {
	monitorFound = nil
	clear(monitorHandles)
	_, _, _ = pEnumMonitors.Call(0, 0, monitorVisitor(), 0)
}

func monitorHandle(id string) uintptr {
	monitorMu.Lock()
	defer monitorMu.Unlock()
	findMonitors()
	return monitorHandles[id]
}

func screens() []Screen {
	monitorMu.Lock()
	defer monitorMu.Unlock()
	findMonitors()
	out := monitorFound
	sort.SliceStable(out, func(i, j int) bool { return out[i].Main && !out[j].Main })
	for i := range out {
		out[i].Name = "Main screen"
		if i > 0 {
			out[i].Name = "Screen " + strings.TrimLeft(out[i].ID, `\.DISPLAY`)
		}
	}
	tidyNames(out, monitorNames())
	return out
}

// screenShot copies one screen, scaled down to w by h.
func screenShot(s Screen, w, h int, img *image.RGBA) (*image.RGBA, error) {
	runtime.LockOSThread() // Windows wants a screen handle back on the thread that took it
	defer runtime.UnlockOSThread()
	fault := errors.New("Windows didn't share the picture of the screen.")
	desk, _, _ := pGetDC.Call(0)
	if desk == 0 {
		return nil, fault
	}
	defer pReleaseDC.Call(0, desk)
	mem, _, _ := pCompatibleDC.Call(desk)
	if mem == 0 {
		return nil, fault
	}
	defer pDeleteDC.Call(mem)
	head := struct {
		size          uint32
		w, h          int32
		planes, bits  uint16
		compress, len uint32
		xppm, yppm    int32
		used, needed  uint32
		_             uint32
	}{size: 40, w: int32(w), h: -int32(h), planes: 1, bits: 32}
	var pixels unsafe.Pointer
	bmp, _, _ := pDIBSection.Call(desk, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bmp == 0 || pixels == nil {
		return nil, fault
	}
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(mem, bmp)
	defer pSelectObject.Call(mem, old)
	const smooth, copyAll = 4, 0x00CC0020
	_, _, _ = pStretchMode.Call(mem, smooth)
	_, _, _ = pBrushOrg.Call(mem, 0, 0, 0)
	if r, _, _ := pStretchBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), desk, uintptr(s.X), uintptr(s.Y), uintptr(s.W), uintptr(s.H), copyAll); r == 0 {
		return nil, fault
	}
	_, _, _ = pGdiFlush.Call()
	if img == nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	src := unsafe.Slice((*byte)(pixels), w*h*4)
	for i := 0; i+3 < len(src); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = src[i+2], src[i+1], src[i], 255
	}
	return img, nil
}

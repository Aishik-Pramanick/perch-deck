package main

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// touchInfo is POINTER_TYPE_INFO holding a POINTER_TOUCH_INFO. It is as long as penInfo.
type touchInfo struct {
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

	touchFlags, mask      uint32
	contact, contactRaw   windows.Rect
	orientation, pressure uint32
}

const ptTouch = 2

var touchDevice = sync.OnceValues(func() (uintptr, error) {
	if pPenDevice.Find() != nil || pPenInject.Find() != nil {
		return 0, errNoTouch
	}
	const ripples = 1
	h, _, err := pPenDevice.Call(ptTouch, maxFingers, ripples)
	if h == 0 {
		return 0, fmt.Errorf("%w: %v", errNoTouch, err)
	}
	log.Print("screen view: Windows has a touchscreen")
	return h, nil
})

var (
	touchMu    sync.Mutex
	touchLast  int64
	touchWorks bool
	touchMouse bool // touch didn't work here, so the first finger is the mouse
	standIn    mouseFinger
)

func injectTouch(all []finger) error {
	touchMu.Lock()
	defer touchMu.Unlock()
	h, err := touchDevice()
	if err != nil && !touchMouse {
		log.Printf("screen view: %v; using the mouse", err)
		touchMouse = true
	}
	if touchMouse {
		return standIn.out(all, injectMouse)
	}
	const areaAndPressure, half = 1 | 4, 10 // the contact is 20 pixels wide, so Windows can find what was meant
	in := make([]touchInfo, len(all))
	for i, f := range all {
		at := point{int32(f.x - metric(76)), int32(f.y - metric(77))}
		t := &in[i]
		*t = touchInfo{typ: ptTouch, pointerType: ptTouch, id: uint32(f.slot), pixel: at, pixelRaw: at, mask: areaAndPressure, pressure: 512,
			contact: windows.Rect{Left: at.x - half, Top: at.y - half, Right: at.x + half, Bottom: at.y + half}}
		t.contactRaw = t.contact
		switch f.step {
		case fingerDown:
			t.flags = inRange | inContact | flagDown
		case fingerMove:
			t.flags = inRange | inContact | flagUpdate
		case fingerUp:
			t.flags = flagUp
		}
		if f.main {
			t.flags |= isPrimary
		}
	}
	for try := int64(1); ; try++ {
		for microseconds() < touchLast+penGap*try { // two steps in the same instant are refused
		}
		r, _, e := pPenInject.Call(h, uintptr(unsafe.Pointer(&in[0])), uintptr(len(in)))
		touchLast = microseconds()
		switch {
		case r != 0:
			touchWorks = true
			return nil
		case e == windows.ERROR_INVALID_PARAMETER && try < 5:
			continue
		case e == windows.ERROR_ACCESS_DENIED:
			return errors.New("Windows doesn’t allow touch here. An admin window may be in front.")
		}
		if !touchWorks {
			log.Printf("screen view: Windows refused the first touch (%v); using the mouse", e)
			touchMouse = true
			return standIn.out(all, injectMouse)
		}
		return fmt.Errorf("Windows missed that touch. (%v)", e)
	}
}

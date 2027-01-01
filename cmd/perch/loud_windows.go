package main

import (
	"log"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ear is the object that Windows tells about the volume (IAudioEndpointVolumeCallback). It lives as long as
// the program, so it doesn't count who holds it.
type ear struct{ table *[4]uintptr }

type volumeData struct { // AUDIO_VOLUME_NOTIFICATION_DATA
	from   windows.GUID
	muted  int32
	level  float32
	amount uint32
	each   [1]float32
}

var (
	iidUnknown = guid("{00000000-0000-0000-C000-000000000046}")
	iidEar     = guid("{657804FA-D6AD-4496-8A60-352752AF4F89}")

	volumeEar  ear
	volumeCame func(level int, muted bool)
	earOnce    sync.Once
)

func makeEar(came func(level int, muted bool)) *ear {
	earOnce.Do(func() {
		volumeCame = came
		one := syscall.NewCallback(func(_ uintptr) uintptr { return 1 })
		volumeEar.table = &[4]uintptr{
			syscall.NewCallback(func(me, id, out uintptr) uintptr {
				if want := *(*windows.GUID)(unsafe.Pointer(id)); want != *iidUnknown && want != *iidEar {
					*(*uintptr)(unsafe.Pointer(out)) = 0
					return 0x80004002 // E_NOINTERFACE
				}
				*(*uintptr)(unsafe.Pointer(out)) = me
				return 0
			}), one, one,
			syscall.NewCallback(func(_, data uintptr) uintptr {
				if data != 0 {
					d := (*volumeData)(unsafe.Pointer(data))
					volumeCame(int(math.Round(float64(d.level)*100)), d.muted != 0)
				}
				return 0
			}),
		}
	})
	return &volumeEar
}

// hearVolume listens to the device in use, and moves along when Windows plays through another one.
func hearVolume(came func(level int, muted bool), wanted func() bool) {
	runtime.LockOSThread()
	_ = windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	me := uintptr(unsafe.Pointer(makeEar(came)))
	var enum, vol unsafe.Pointer
	id, said := "", false
	leave := func() {
		if vol != nil {
			call(vol, 4, me)
			release(vol)
			vol, id = nil, ""
		}
	}
	for ; ; time.Sleep(time.Second) {
		if !wanted() {
			continue
		}
		if enum == nil {
			if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(clsidEnum)), 0, 23, uintptr(unsafe.Pointer(iidEnum)), uintptr(unsafe.Pointer(&enum))); int32(r) < 0 || enum == nil {
				enum = nil
				continue
			}
		}
		dev := mainOutput(enum)
		if dev == nil { // nothing to play through, or Windows' sound service starts again
			leave()
			release(enum)
			enum = nil
			continue
		}
		var level float32
		if now := deviceID(dev); now != id || vol == nil || int32(call(vol, 9, uintptr(unsafe.Pointer(&level)))) < 0 {
			leave()
			if r := call(dev, 3, uintptr(unsafe.Pointer(iidVolume)), 23, 0, uintptr(unsafe.Pointer(&vol))); int32(r) < 0 || vol == nil {
				vol = nil
			} else if r := call(vol, 3, me); int32(r) < 0 {
				if !said {
					said = true
					log.Printf("volume: Windows doesn't report changes (0x%x), so the tablet follows once a second", uint32(r))
				}
				release(vol)
				vol = nil
			} else {
				id = now
			}
		}
		release(dev)
	}
}

// volumeSettled waits while Perch itself is halfway through a change.
func volumeSettled() { volume.mu.Lock(); defer volume.mu.Unlock() }

package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// What the PC plays, taken from the mix that Windows sends to its output ("loopback").

var (
	iidClient  = guid("{1CB9AD4C-DBFA-4C32-B178-C2F568A703B2}")
	iidCapture = guid("{C8ADBD64-E71E-48A0-A4DE-185C395CD317}")
	iidMeter   = guid("{C02216F6-8C67-4B5B-9D00-D008E73E0064}")
)

type waveFormat struct {
	tag, channels        uint16
	rate, bytesPerSecond uint32
	block, bits, extra   uint16
}

const (
	beat      = 4 * time.Millisecond // Windows hands over 10 ms at a time
	quietFor  = 30 * time.Second     // then the listening stops, or the PC could never go to sleep
	quietLook = 30 * time.Millisecond
)

// listenTo is the PC's output. Only the test on Wine, which can't do that, takes a microphone.
var listenTo = struct{ flow, how uintptr }{render, 0x20000}

// captureSound hands over stereo samples until ctx ends. It follows Windows to another output. level is the
// PC's volume in percent, or below zero when the samples have been turned down already.
func captureSound(ctx context.Context, rate int, put func(in []float32, level float64)) {
	runtime.LockOSThread() // the thread ends with this goroutine, and its COM state with it
	_ = windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	defer windows.CoUninitialize()
	said := ""
	for ctx.Err() == nil {
		err := captureOutput(ctx, rate, put)
		if err == nil {
			continue
		}
		if err.Error() != said {
			said = err.Error()
			log.Printf("tablet speaker: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(400 * time.Millisecond):
		}
	}
}

func activate(dev unsafe.Pointer, iid *windows.GUID) (unsafe.Pointer, error) {
	var o unsafe.Pointer
	if r := call(dev, 3, uintptr(unsafe.Pointer(iid)), 23, 0, uintptr(unsafe.Pointer(&o))); int32(r) < 0 || o == nil {
		return nil, fmt.Errorf("Windows didn't open its sound output. (0x%x)", uint32(r))
	}
	return o, nil
}

// openLoopback starts listening. When Windows won't convert to the wanted form, it is done here.
func openLoopback(dev unsafe.Pointer, rate int) (client, capture unsafe.Pointer, form waveFormat, err error) {
	const shared, convert, better, float = 0, 0x80000000, 0x08000000, 3
	const buffer = 2000000 // 200 ms
	client, err = activate(dev, iidClient)
	if err != nil {
		return
	}
	form = waveFormat{float, 2, uint32(rate), uint32(rate * 8), 8, 32, 0}
	r := call(client, 3, shared, listenTo.how|convert|better, buffer, 0, uintptr(unsafe.Pointer(&form)), 0)
	if int32(r) < 0 {
		first := uint32(r)
		release(client)
		if client, err = activate(dev, iidClient); err != nil {
			return
		}
		var mix *waveFormat
		if r = call(client, 8, uintptr(unsafe.Pointer(&mix))); int32(r) >= 0 && mix != nil {
			form = *mix
			r = call(client, 3, shared, listenTo.how, buffer, 0, uintptr(unsafe.Pointer(mix)), 0)
			windows.CoTaskMemFree(unsafe.Pointer(mix))
		}
		if int32(r) < 0 || form.bits != 32 || form.channels == 0 { // the mix is always 32-bit float
			release(client)
			return nil, nil, form, fmt.Errorf("Windows doesn't let its sound be listened to. (0x%x, 0x%x)", first, uint32(r))
		}
	}
	if r := call(client, 14, uintptr(unsafe.Pointer(iidCapture)), uintptr(unsafe.Pointer(&capture))); int32(r) < 0 || capture == nil {
		release(client)
		return nil, nil, form, fmt.Errorf("Windows doesn't let its sound be listened to. (0x%x)", uint32(r))
	}
	return
}

func captureOutput(ctx context.Context, rate int, put func(in []float32, level float64)) error {
	var enum unsafe.Pointer
	if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(clsidEnum)), 0, 23, uintptr(unsafe.Pointer(iidEnum)), uintptr(unsafe.Pointer(&enum))); int32(r) < 0 || enum == nil {
		return errNoOutput
	}
	defer release(enum)
	dev := mainDevice(enum, listenTo.flow)
	if dev == nil {
		return errNoOutput
	}
	defer release(dev)
	id, about := deviceID(dev), describe(dev)
	vol, err := activate(dev, iidVolume)
	if err != nil {
		return err
	}
	defer release(vol)
	meter, _ := activate(dev, iidMeter)
	if meter != nil {
		defer release(meter)
	}
	client, capture, form, err := openLoopback(dev, rate)
	if err != nil {
		return err
	}
	defer release(client)
	defer release(capture)
	const start, stop = 10, 11
	if r := call(client, start); int32(r) < 0 {
		return fmt.Errorf("Windows doesn't let its sound be listened to. (0x%x)", uint32(r))
	}
	defer func() { call(client, stop) }()

	var hardware uint32
	call(vol, 19, uintptr(unsafe.Pointer(&hardware)))
	turned := turnedDown{already: hardware&1 == 0} // a volume in software can come before the listening
	log.Printf("tablet speaker: listening to %s (%s), %d Hz, %d channels, volume in hardware: %v", about.Name, about.Of, form.rate, form.channels, hardware&1 != 0)

	var fit adapter
	var scalar, decibel float32
	var muted bool
	loud, looked, running := time.Now(), time.Time{}, true
	n := 0
	for ; ctx.Err() == nil; n++ {
		if time.Since(looked) > 40*time.Millisecond {
			looked = time.Now()
			call(vol, 9, uintptr(unsafe.Pointer(&scalar)))
			call(vol, 8, uintptr(unsafe.Pointer(&decibel)))
			muted = getMute(vol)
			if holding.Load() { // a volume key ends Windows' mute
				if !muted {
					_ = setMute(vol, true)
				}
				muted = false
			}
			if n%16 == 0 {
				d := mainDevice(enum, listenTo.flow)
				now := ""
				if d != nil {
					now = deviceID(d)
					release(d)
				}
				if now != id {
					return nil // Windows plays through something else now
				}
			}
			if turned.unsure() && !muted {
				turned.compare(sessionPeak(dev), math.Pow(10, float64(decibel)/20))
			}
		}
		if !running {
			var p float32
			if meter != nil {
				call(meter, 3, uintptr(unsafe.Pointer(&p)))
			}
			if p <= 1e-5 {
				time.Sleep(quietLook)
				continue
			}
			if r := call(client, start); int32(r) < 0 {
				return fmt.Errorf("Windows stopped its sound. (0x%x)", uint32(r))
			}
			loud, running = time.Now(), true
		}
		for {
			var frames, flags uint32
			var data unsafe.Pointer
			if r := call(capture, 5, uintptr(unsafe.Pointer(&frames))); int32(r) < 0 {
				return fmt.Errorf("Windows stopped its sound. (0x%x)", uint32(r))
			}
			if frames == 0 {
				break
			}
			if r := call(capture, 3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&flags)), 0, 0); int32(r) < 0 {
				return fmt.Errorf("Windows stopped its sound. (0x%x)", uint32(r))
			}
			const silent = 2
			in := make([]float32, int(frames)*int(form.channels))
			if flags&silent == 0 && data != nil {
				copy(in, unsafe.Slice((*float32)(data), len(in)))
			}
			call(capture, 4, uintptr(frames))
			peak := float32(0)
			for _, v := range in {
				peak = max(peak, v, -v)
			}
			if peak > 1e-5 {
				loud = time.Now()
			}
			turned.hear(peak)
			level := float64(scalar) * 100
			if muted {
				level = 0
			} else if turned.already {
				level = -1
			}
			put(fit.stereo(in, int(form.channels), int(form.rate), rate), level)
		}
		if time.Since(loud) > quietFor && meter != nil {
			call(client, stop)
			running = false
			continue
		}
		time.Sleep(beat)
	}
	return nil
}

// sessionPeak is how loud the loudest app is right now, before the PC's volume.
func sessionPeak(dev unsafe.Pointer) (loudest float64) {
	mgr, err := activate(dev, iidSessions)
	if err != nil {
		return 0
	}
	defer release(mgr)
	var all unsafe.Pointer
	if r := call(mgr, 5, uintptr(unsafe.Pointer(&all))); int32(r) < 0 || all == nil {
		return 0
	}
	defer release(all)
	var n int32
	call(all, 3, uintptr(unsafe.Pointer(&n)))
	for i := range n {
		var c, m unsafe.Pointer
		if r := call(all, 4, uintptr(i), uintptr(unsafe.Pointer(&c))); int32(r) < 0 || c == nil {
			continue
		}
		if r := call(c, 0, uintptr(unsafe.Pointer(iidMeter)), uintptr(unsafe.Pointer(&m))); int32(r) >= 0 && m != nil {
			var p float32
			call(m, 3, uintptr(unsafe.Pointer(&p)))
			loudest = max(loudest, float64(p))
			release(m)
		}
		release(c)
	}
	return
}

var holding atomic.Bool

// holdMute keeps the output muted, also when somebody presses a volume key.
func holdMute(on bool) error {
	holding.Store(on)
	return withEndpoint(render, func(vol unsafe.Pointer) error { return setMute(vol, on) })
}

// levelNow sets the volume without the display that Windows shows for its keys.
func levelNow(level int, muted bool) error {
	if err := volume.setLevel(level); err != nil {
		return err
	}
	return volume.setMute(muted)
}

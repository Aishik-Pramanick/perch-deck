package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The devices Windows can play through, and the volume of each app. Method numbers are places in the
// objects' tables, as Microsoft's headers list them.

var (
	pClearVariant = windows.NewLazySystemDLL("ole32.dll").NewProc("PropVariantClear")

	iidSessions = guid("{77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F}")
	iidControl2 = guid("{BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D}")
	iidSimple   = guid("{87CE5498-68D6-44E5-9215-6DA47EF883D8}")
	clsidPolicy = guid("{870AF99C-171D-4F9E-AF0D-E63DF40C2BC9}")
	iidPolicy   = guid("{F8679F50-850A-41CF-9C72-430F290290C8}")

	deviceDesc = propKey{*guid("{A45C254E-DF1C-4EFD-8020-67D146A850E0}"), 2}  // "Speakers"
	deviceOf   = propKey{*guid("{026E516E-B814-414B-83CD-856D6FEF4822}"), 2}  // "Realtek(R) Audio"
	deviceFull = propKey{*guid("{A45C254E-DF1C-4EFD-8020-67D146A850E0}"), 14} // both
	deviceForm = propKey{*guid("{1DA5D803-D492-4EDD-8C23-E0C0FFEE7F0E}"), 0}
)

// withDevices runs f with the list of all sound devices, on the thread for COM.
func withDevices(f func(enum unsafe.Pointer) error) error {
	err := errNoOutput
	onCOM(func() {
		var enum unsafe.Pointer
		if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(clsidEnum)), 0, 23, uintptr(unsafe.Pointer(iidEnum)), uintptr(unsafe.Pointer(&enum))); int32(r) < 0 || enum == nil {
			return
		}
		defer release(enum)
		err = f(enum)
	})
	return err
}

func mainOutput(enum unsafe.Pointer) unsafe.Pointer { return mainDevice(enum, render) }

func mainDevice(enum unsafe.Pointer, flow uintptr) unsafe.Pointer {
	var dev unsafe.Pointer
	if r := call(enum, 4, flow, 1, uintptr(unsafe.Pointer(&dev))); int32(r) < 0 {
		return nil
	}
	return dev
}

func deviceID(dev unsafe.Pointer) string {
	var s *uint16
	if r := call(dev, 5, uintptr(unsafe.Pointer(&s))); int32(r) < 0 || s == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(s))
	return windows.UTF16PtrToString(s)
}

type variant struct {
	typ  uint16
	_    [3]uint16
	data [2]uintptr
}

func describe(dev unsafe.Pointer) Output {
	o := Output{ID: deviceID(dev), Kind: "speaker"}
	var ps unsafe.Pointer
	if r := call(dev, 4, 0, uintptr(unsafe.Pointer(&ps))); int32(r) < 0 || ps == nil {
		return o
	}
	defer release(ps)
	get := func(k propKey) (text string, n uint32) {
		var v variant
		if r := call(ps, 5, uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&v))); int32(r) < 0 {
			return
		}
		const uint32Type, stringType = 19, 31
		switch v.typ {
		case stringType:
			if p := *(**uint16)(unsafe.Pointer(&v.data[0])); p != nil {
				text = windows.UTF16PtrToString(p)
			}
		case uint32Type:
			n = uint32(v.data[0])
		}
		_, _, _ = pClearVariant.Call(uintptr(unsafe.Pointer(&v)))
		return
	}
	o.Name, _ = get(deviceDesc)
	o.Of, _ = get(deviceOf)
	if o.Name == "" {
		full, _ := get(deviceFull)
		o.Name, o.Of, _ = strings.Cut(strings.TrimSuffix(full, ")"), " (")
	}
	if o.Name == "" {
		o.Name = "Sound device"
	}
	_, form := get(deviceForm)
	const spdif = 8
	o.Kind, o.Spare = outputKind(form, o.Name), form == spdif
	return o
}

func outputKind(form uint32, name string) string {
	const headphones, headset, display = 3, 5, 9
	n := strings.ToLower(name)
	switch {
	case form == headphones, form == headset, strings.Contains(n, "headphone"), strings.Contains(n, "headset"), strings.Contains(n, "earbud"):
		return "headphones"
	case form == display && !strings.Contains(n, "speaker"):
		return "screen"
	}
	return "speaker"
}

func soundOutputs() ([]Output, error) {
	var out []Output
	err := withDevices(func(enum unsafe.Pointer) error {
		const active = 1
		var all unsafe.Pointer
		if r := call(enum, 3, render, active, uintptr(unsafe.Pointer(&all))); int32(r) < 0 || all == nil {
			return fmt.Errorf("Windows didn't list its sound devices. (0x%x)", uint32(r))
		}
		defer release(all)
		now := ""
		if d := mainOutput(enum); d != nil {
			now = deviceID(d)
			release(d)
		}
		var n uint32
		call(all, 3, uintptr(unsafe.Pointer(&n)))
		for i := range n {
			var dev unsafe.Pointer
			if r := call(all, 4, uintptr(i), uintptr(unsafe.Pointer(&dev))); int32(r) < 0 || dev == nil {
				continue
			}
			o := describe(dev)
			release(dev)
			o.On = o.ID == now
			if o.ID != "" {
				out = append(out, o)
			}
		}
		return nil
	})
	return out, err
}

// useOutput does what choosing a device in Windows' sound menu does, for programs and for calls.
func useOutput(id string) error {
	err := errors.New("Windows didn't change the sound device.")
	onCOM(func() {
		var policy unsafe.Pointer
		if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(clsidPolicy)), 0, 23, uintptr(unsafe.Pointer(iidPolicy)), uintptr(unsafe.Pointer(&policy))); int32(r) < 0 || policy == nil {
			err = fmt.Errorf("Windows didn't change the sound device. (0x%x)", uint32(r))
			return
		}
		defer release(policy)
		for role := range uintptr(3) {
			if r := call(policy, 13, uintptr(unsafe.Pointer(utf16(id))), role); int32(r) < 0 {
				err = fmt.Errorf("Windows didn't change the sound device. (0x%x)", uint32(r))
				return
			}
		}
		err = nil
	})
	return err
}

var outputWas Output // only the thread for COM uses it

// outputName is the short name of what the PC plays through now.
func outputName() (name string) {
	_ = withDevices(func(enum unsafe.Pointer) error {
		d := mainOutput(enum)
		if d == nil {
			return nil
		}
		defer release(d)
		if id := deviceID(d); id != outputWas.ID {
			outputWas = describe(d)
		}
		name = outputWas.Name
		return nil
	})
	return
}

// eachSession goes through the volume mixer of the device in use.
func eachSession(f func(p Program, vol unsafe.Pointer, playing bool)) error {
	return withDevices(func(enum unsafe.Pointer) error {
		dev := mainOutput(enum)
		if dev == nil {
			return errNoOutput
		}
		defer release(dev)
		return sessionsOf(dev, f)
	})
}

// sessionsOf goes through the apps that use a device.
func sessionsOf(dev unsafe.Pointer, f func(p Program, vol unsafe.Pointer, playing bool)) error {
	var mgr, all unsafe.Pointer
	if r := call(dev, 3, uintptr(unsafe.Pointer(iidSessions)), 23, 0, uintptr(unsafe.Pointer(&mgr))); int32(r) < 0 || mgr == nil {
		return fmt.Errorf("Windows didn't share its volume mixer. (0x%x)", uint32(r))
	}
	defer release(mgr)
	if r := call(mgr, 5, uintptr(unsafe.Pointer(&all))); int32(r) < 0 || all == nil {
		return fmt.Errorf("Windows didn't share its volume mixer. (0x%x)", uint32(r))
	}
	defer release(all)
	var n int32
	call(all, 3, uintptr(unsafe.Pointer(&n)))
	for i := range n {
		var c unsafe.Pointer
		if r := call(all, 4, uintptr(i), uintptr(unsafe.Pointer(&c))); int32(r) >= 0 && c != nil {
			oneSession(c, f)
			release(c)
		}
	}
	return nil
}

func oneSession(c unsafe.Pointer, f func(p Program, vol unsafe.Pointer, playing bool)) {
	const activeNow, expired = 1, 2
	var state uint32
	if call(c, 3, uintptr(unsafe.Pointer(&state))); state == expired {
		return
	}
	var c2, vol unsafe.Pointer
	if r := call(c, 0, uintptr(unsafe.Pointer(iidControl2)), uintptr(unsafe.Pointer(&c2))); int32(r) < 0 || c2 == nil {
		return
	}
	defer release(c2)
	if r := call(c, 0, uintptr(unsafe.Pointer(iidSimple)), uintptr(unsafe.Pointer(&vol))); int32(r) < 0 || vol == nil {
		return
	}
	defer release(vol)
	p := Program{"system", "Windows sounds", ""}
	if call(c2, 15) != 0 { // 0 is the session for Windows' own sounds
		var pid uint32
		call(c2, 14, uintptr(unsafe.Pointer(&pid)))
		var ok bool
		if pid == uint32(os.Getpid()) {
			return // listening for the tablet
		}
		if p, ok = programOf(pid); !ok {
			return
		}
	}
	f(p, vol, state == activeNow)
}

var mixerSaid atomic.Value // what the log knows already

func soundApps() []AppSound {
	var out []AppSound
	at := map[string]int{}
	err := eachSession(func(p Program, vol unsafe.Pointer, playing bool) {
		var level float32
		var muted int32
		call(vol, 4, uintptr(unsafe.Pointer(&level)))
		call(vol, 6, uintptr(unsafe.Pointer(&muted)))
		s := AppSound{p, int(math.Round(float64(level) * 100)), muted != 0, playing}
		if i, ok := at[p.Match]; ok { // an app with several sounds: the one that plays speaks for it
			if playing && !out[i].Playing {
				out[i] = s
			}
			return
		}
		at[p.Match] = len(out)
		out = append(out, s)
	})
	if said := fmt.Sprint(err, " ", len(out)); mixerSaid.Swap(said) != said {
		log.Printf("volume mixer: %d apps, %v", len(out), err)
	}
	return out
}

func setAppSounds(want func(match string) (level *int, muted *bool)) error {
	var bad error
	err := eachSession(func(p Program, vol unsafe.Pointer, _ bool) {
		level, muted := want(p.Match)
		if level != nil {
			if r := call(vol, 3, uintptr(math.Float32bits(float32(*level)/100)), 0); int32(r) < 0 {
				bad = fmt.Errorf("Windows didn't change the volume of %s. (0x%x)", p.Name, uint32(r))
			}
		}
		if muted != nil {
			v := uintptr(0)
			if *muted {
				v = 1
			}
			if r := call(vol, 5, v, 0); int32(r) < 0 {
				bad = fmt.Errorf("Windows didn't mute %s. (0x%x)", p.Name, uint32(r))
			}
		}
	})
	return errors.Join(err, bad)
}

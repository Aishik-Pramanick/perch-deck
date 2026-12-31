package main

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The newer Windows interfaces ("WinRT"), as far as Perch needs them. Every method has a fixed place in its
// object's table; the numbers come from Microsoft's own definitions.

var (
	combase    = windows.NewLazySystemDLL("combase.dll")
	pRoInit    = combase.NewProc("RoInitialize")
	pRoFactory = combase.NewProc("RoGetActivationFactory")
	pRoMake    = combase.NewProc("RoActivateInstance")
	pHCreate   = combase.NewProc("WindowsCreateString")
	pHText     = combase.NewProc("WindowsGetStringRawBuffer")
	pHDelete   = combase.NewProc("WindowsDeleteString")
	pOverRA    = windows.NewLazySystemDLL("shcore.dll").NewProc("CreateStreamOverRandomAccessStream")

	iidAsyncInfo = guid("{00000036-0000-0000-C000-000000000046}")
	iidStream    = guid("{0000000C-0000-0000-C000-000000000046}")
)

type hresult uint32

func (h hresult) Error() string { return fmt.Sprintf("0x%08X", uint32(h)) }

func hrErr(r uintptr) error {
	if int32(r) < 0 {
		return hresult(uint32(r))
	}
	return nil
}

var errNothing = errors.New("nothing there")

func newHString(s string) uintptr {
	u := windows.StringToUTF16(s)
	var h uintptr
	_, _, _ = pHCreate.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h
}

func dropHString(h uintptr) { _, _, _ = pHDelete.Call(h) }

// factory is where a WinRT class begins.
func factory(class string, iid *windows.GUID) (unsafe.Pointer, error) {
	if err := pRoFactory.Find(); err != nil {
		return nil, err
	}
	h := newHString(class)
	defer dropHString(h)
	var f unsafe.Pointer
	r, _, _ := pRoFactory.Call(h, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&f)))
	if err := hrErr(r); err != nil {
		return nil, err
	}
	if f == nil {
		return nil, errNothing
	}
	return f, nil
}

// newObject makes a WinRT object that needs nothing to begin with, and returns the wanted side of it.
func newObject(class string, iid *windows.GUID) (unsafe.Pointer, error) {
	h := newHString(class)
	defer dropHString(h)
	o := new(unsafe.Pointer)
	r, _, _ := pRoMake.Call(h, uintptr(unsafe.Pointer(o)))
	if err := hrErr(r); err != nil || *o == nil {
		return nil, errors.Join(errNothing, err)
	}
	defer release(*o)
	return rtObject(*o, 0, uintptr(unsafe.Pointer(iid)))
}

// rtObject calls method i, whose last argument receives an object.
func rtObject(o unsafe.Pointer, i int, args ...uintptr) (unsafe.Pointer, error) {
	out := new(unsafe.Pointer)
	if err := hrErr(call(o, i, append(args, uintptr(unsafe.Pointer(out)))...)); err != nil {
		return nil, err
	}
	if *out == nil {
		return nil, errNothing
	}
	return *out, nil
}

func rtText(o unsafe.Pointer, i int) string {
	h := new(uintptr)
	if hrErr(call(o, i, uintptr(unsafe.Pointer(h)))) != nil || *h == 0 {
		return ""
	}
	defer dropHString(*h)
	var n uint32
	p, _, _ := pHText.Call(*h, uintptr(unsafe.Pointer(&n)))
	if p == 0 || n == 0 || n > 1<<16 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice(*(**uint16)(unsafe.Pointer(&p)), n))
}

func rtInt(o unsafe.Pointer, i int) int64 {
	v := new(int64) // large enough for every number and flag that is read this way
	if hrErr(call(o, i, uintptr(unsafe.Pointer(v)))) != nil {
		return 0
	}
	return *v
}

func rtFlag(o unsafe.Pointer, i int) bool { return rtInt(o, i)&0xFF != 0 }

// await waits for something Windows does in the background, and returns its result.
func await(op unsafe.Pointer, err error, limit time.Duration) (unsafe.Pointer, error) {
	if err != nil {
		return nil, err
	}
	defer release(op)
	if err := settled(op, limit); err != nil {
		return nil, err
	}
	return rtObject(op, 8)
}

// settled waits without asking for the result.
func settled(op unsafe.Pointer, limit time.Duration) error {
	info, err := rtObject(op, 0, uintptr(unsafe.Pointer(iidAsyncInfo)))
	if err != nil {
		return err
	}
	defer release(info)
	for end := time.Now().Add(limit); ; time.Sleep(2 * time.Millisecond) {
		switch int32(rtInt(info, 7)) {
		case 1:
			return nil
		case 2, 3:
			return hresult(uint32(rtInt(info, 8)))
		}
		if time.Now().After(end) {
			call(info, 9)
			return errors.New("Windows didn't answer in time")
		}
	}
}

// eachOf goes through a WinRT list.
func eachOf(list unsafe.Pointer, most int, f func(o unsafe.Pointer) bool) {
	n := int(uint32(rtInt(list, 7)))
	for i := 0; i < min(n, most); i++ {
		o, err := rtObject(list, 6, uintptr(i))
		if err != nil {
			continue
		}
		more := f(o)
		release(o)
		if !more {
			return
		}
	}
}

// readAll copies a picture out of a WinRT stream reference.
func readAll(ref unsafe.Pointer, most int) ([]byte, error) {
	op, err := rtObject(ref, 6)
	ra, err := await(op, err, 3*time.Second)
	if err != nil {
		return nil, err
	}
	defer release(ra)
	s := new(unsafe.Pointer)
	r, _, _ := pOverRA.Call(uintptr(ra), uintptr(unsafe.Pointer(iidStream)), uintptr(unsafe.Pointer(s)))
	if err := hrErr(r); err != nil || *s == nil {
		return nil, errors.Join(errNothing, err)
	}
	defer release(*s)
	var out []byte
	part := make([]byte, 64<<10)
	for len(out) < most {
		n := new(uint32)
		r := call(*s, 3, uintptr(unsafe.Pointer(&part[0])), uintptr(len(part)), uintptr(unsafe.Pointer(n)))
		if hrErr(r) != nil || *n == 0 {
			break
		}
		out = append(out, part[:*n]...)
	}
	return out, nil
}

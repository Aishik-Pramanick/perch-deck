package main

import (
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestDimLayer(t *testing.T) {
	find, rectOf, isWin := user32.NewProc("FindWindowW"), user32.NewProc("GetWindowRect"), user32.NewProc("IsWindow")
	attrs, long := user32.NewProc("GetLayeredWindowAttributes"), user32.NewProc("GetWindowLongPtrW")
	all := screens()
	if len(all) == 0 {
		t.Skip("no screen here")
	}
	if all[0].Name == "" || monitorHandle(all[0].ID) == 0 || monitorHandle("nothing") != 0 {
		t.Fatalf("%+v", all)
	}
	layer := func() uintptr {
		time.Sleep(400 * time.Millisecond)
		h, _, _ := find.Call(uintptr(unsafe.Pointer(utf16("PCDeckDim"))), 0)
		return h
	}
	front, _, _ := pFront.Call()
	alphas := []byte{}
	for _, p := range []int{75, 50, 10} {
		dimScreen(all[0], p)
		h := layer()
		if h == 0 {
			t.Fatal("no layer at ", p)
		}
		var key, flags uint32
		var a byte
		_, _, _ = attrs.Call(h, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&a)), uintptr(unsafe.Pointer(&flags)))
		alphas = append(alphas, a)
		var r windows.Rect
		_, _, _ = rectOf.Call(h, uintptr(unsafe.Pointer(&r)))
		if int(r.Right-r.Left) != all[0].W || int(r.Bottom-r.Top) != all[0].H {
			t.Fatalf("the layer is %+v on %+v", r, all[0])
		}
		style, _, _ := long.Call(h, ^uintptr(19)) // extended style
		if const1 := uintptr(0x80000 | 0x20 | 0x8 | 0x08000000); style&const1 != const1 {
			t.Fatalf("style %x: it would take clicks or the focus", style)
		}
	}
	if !(alphas[0] < alphas[1] && alphas[1] < alphas[2] && alphas[2] < 220) {
		t.Fatal("darkness ", alphas)
	}
	if now, _, _ := pFront.Call(); now != front {
		t.Fatal("the layer took the focus")
	}
	h := layer()
	dimScreen(all[0], 100)
	for i := 0; i < 10 && layer() != 0; i++ { // Wine takes two seconds to hide a window without a window manager
	}
	if layer() != 0 {
		t.Fatal("the layer stayed at full brightness")
	}
	if r, _, _ := isWin.Call(h); r != 0 {
		t.Fatal("not destroyed")
	}
	dimScreen(all[0], 60) // and it comes back
	if layer() == 0 {
		t.Fatal("didn't come back")
	}
	dimScreen(all[0], 100)
	t.Log(all, alphas)
}

func TestTouchStructures(t *testing.T) {
	if a, b := unsafe.Sizeof(touchInfo{}), unsafe.Sizeof(penInfo{}); a != 152 || b != 152 {
		t.Fatal(a, b) // POINTER_TYPE_INFO on 64-bit Windows
	}
	if a := unsafe.Offsetof(touchInfo{}.touchFlags); a != 104 {
		t.Fatal(a)
	}
}

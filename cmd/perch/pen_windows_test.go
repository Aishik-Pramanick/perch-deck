package main

import (
	"image/png"
	"os"
	"testing"
	"time"
	"unsafe"
)

// The sizes come from Microsoft's own header, measured with its compiler.
func TestPenLayout(t *testing.T) {
	var p penInfo
	for name, v := range map[string][2]uintptr{
		"whole": {unsafe.Sizeof(p), 152}, "flags": {unsafe.Offsetof(p.flags), 8 + 12}, "pixel": {unsafe.Offsetof(p.pixel), 8 + 32},
		"raw": {unsafe.Offsetof(p.pixelRaw), 8 + 48}, "time": {unsafe.Offsetof(p.time), 8 + 64}, "counter": {unsafe.Offsetof(p.counter), 8 + 80},
		"penFlags": {unsafe.Offsetof(p.penFlags), 8 + 96}, "pressure": {unsafe.Offsetof(p.pressure), 8 + 104}, "tiltY": {unsafe.Offsetof(p.tiltY), 8 + 116},
		"mouse": {unsafe.Sizeof(mouseInput{}), 40}, "keys": {unsafe.Sizeof(keyInput{}), 40},
	} {
		if v[0] != v[1] {
			t.Errorf("%s is %d, want %d", name, v[0], v[1])
		}
	}
}

// Runs on a real desktop: finds the screens, takes a picture, and moves the mouse.
func TestScreensAndMouse(t *testing.T) {
	all := screens()
	if len(all) == 0 || !all[0].Main || all[0].W < 100 {
		t.Fatalf("%+v", all)
	}
	s := pickScreen(all, "")
	start := time.Now()
	img, err := screenShot(s, 320, 180, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v, picture in %v, middle %v", all, time.Since(start), img.RGBAAt(160, 90))
	if f := os.Getenv("SHOT"); f != "" {
		w, _ := os.Create(f)
		_ = png.Encode(w, img)
		w.Close()
	}
	for _, at := range [][2]int{{s.X, s.Y}, {s.X + s.W/2, s.Y + s.H/3}, {s.X + s.W - 1, s.Y + s.H - 1}} {
		if err := injectMouse(penEvent{step: penHover, x: at[0], y: at[1]}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(60 * time.Millisecond)
		var p point
		_, _, _ = user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
		if abs(int(p.x)-at[0]) > 1 || abs(int(p.y)-at[1]) > 1 {
			t.Errorf("sent to %v, arrived at %v", at, p)
		}
	}
	down := func(vk uintptr) bool { r, _, _ := user32.NewProc("GetAsyncKeyState").Call(vk); return r&0x8000 != 0 }
	for _, vks := range [][]uint16{{vkShift}, {vkAlt}, {vkCtrl, 'Z'}} {
		if err := holdKeys(vks, true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(40 * time.Millisecond)
		on := down(uintptr(vks[0]))
		_ = holdKeys(vks, false)
		time.Sleep(40 * time.Millisecond)
		if !on || down(uintptr(vks[0])) {
			t.Errorf("%v: down while held %v, after %v", vks, on, down(uintptr(vks[0])))
		}
	}
	t.Log("pen:", injectPen(penEvent{step: penHover, x: 5, y: 5}, false))
}

func abs(v int) int { return max(v, -v) }

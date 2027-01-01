package main

import (
	"fmt"
	"image"
	"unicode"
	utf16enc "unicode/utf16"
	"unsafe"
)

var (
	pKeyFor     = user32.NewProc("VkKeyScanW")
	pKeyState   = user32.NewProc("GetKeyState")
	pCursorInfo = user32.NewProc("GetCursorInfo")
)

// cursorAt says where the pointer is and whether it can be seen.
func cursorAt() (at image.Point, shown, ok bool) {
	c := struct {
		size, flags uint32
		cursor      uintptr
		at          point
	}{}
	c.size = uint32(unsafe.Sizeof(c))
	r, _, _ := pCursorInfo.Call(uintptr(unsafe.Pointer(&c)))
	return image.Pt(int(c.at.x), int(c.at.y)), c.flags != 0, r != 0
}

func desks() []image.Rectangle {
	monitorMu.Lock()
	defer monitorMu.Unlock()
	findMonitors()
	var out []image.Rectangle
	for _, s := range monitorFound {
		out = append(out, image.Rect(s.X, s.Y, s.X+s.W, s.Y+s.H))
	}
	return out
}

// placeMouse puts the pointer on this pixel, counted over all screens.
func placeMouse(x, y int) error {
	const move, absolute, allScreens = 0x1, 0x8000, 0x4000
	return sendMouse(mouseInput{flags: move | absolute | allScreens, dx: overAll(x, metric(76), metric(78)), dy: overAll(y, metric(77), metric(79))})
}

// overAll is the middle of a pixel in the units of Windows, where all screens together are 65536 wide.
func overAll(v, from, size int) int32 {
	return int32((float64(v-from) + .5) * 65536 / float64(max(1, size)))
}

// moveMouse moves by that much, and Windows adds the speed and the acceleration that are set there.
func moveMouse(x, y int) error {
	return sendMouse(mouseInput{flags: 0x1, dx: int32(x), dy: int32(y)})
}

func pressMouse(flags uint32) error { return sendMouse(mouseInput{flags: flags}) }

// rollMouse turns the wheel up and the tilted wheel to the right; 120 is one step.
func rollMouse(x, y int) error {
	const wheel, tilt = 0x800, 0x1000
	if y != 0 {
		if err := sendMouse(mouseInput{flags: wheel, data: uint32(int32(y))}); err != nil {
			return err
		}
	}
	if x != 0 {
		return sendMouse(mouseInput{flags: tilt, data: uint32(int32(x))})
	}
	return nil
}

// plainUp lets a key go without a trace of anything else.
func plainUp(vk uint16) error {
	const extended, up = 1, 2
	in := keyInput{typ: 1, vk: vk, flags: up | extended}
	if r, _, err := pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); r != 1 {
		return fmt.Errorf("Windows blocked the key press. (%v)", err)
	}
	return nil
}

// keyWith finds the key that has this character on it, and whether it needs Shift.
func keyWith(r rune) (vk uint16, shift, ok bool) {
	if r > 0xFFFF {
		return 0, false, false
	}
	v, _, _ := pKeyFor.Call(uintptr(r))
	if n := uint16(v); n != 0xFFFF && n>>8 <= 1 {
		return n & 0xFF, n>>8 == 1, true
	}
	return 0, false, false
}

// capsTurns says whether Caps Lock would turn this letter around.
func capsTurns(r rune) bool {
	const caps = 0x14
	v, _, _ := pKeyState.Call(caps)
	return v&1 != 0 && unicode.IsLetter(r)
}

// typeText sends characters as they are, whatever the PC's keyboard looks like.
func typeText(s string) error {
	var in []keyInput
	const up, char = 2, 4
	for _, c := range utf16enc.Encode([]rune(s)) {
		in = append(in, keyInput{typ: 1, scan: c, flags: char}, keyInput{typ: 1, scan: c, flags: char | up})
	}
	if len(in) == 0 {
		return nil
	}
	if r, _, err := pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0])); int(r) != len(in) {
		return fmt.Errorf("Windows blocked the key press. (%v)", err)
	}
	return nil
}

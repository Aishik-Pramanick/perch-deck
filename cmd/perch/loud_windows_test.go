package main

import (
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows calls from a thread of its own. A thread pool does that here, with the same two arguments.
func TestVolumeEar(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("only by hand")
	}
	type news struct {
		level int
		muted bool
	}
	got := make(chan news, 4)
	me := makeEar(func(level int, muted bool) { got <- news{level, muted} })
	submit := windows.NewLazySystemDLL("kernel32.dll").NewProc("TrySubmitThreadpoolCallback")
	for _, d := range []*volumeData{{muted: 1, level: .375}, {level: 1}} {
		if r, _, err := submit.Call(me.table[3], uintptr(unsafe.Pointer(d)), 0); r == 0 {
			t.Fatal(err)
		}
		select {
		case n := <-got:
			if n.muted != (d.muted != 0) || n.level != 38 && n.level != 100 {
				t.Fatal(n)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("nothing came")
		}
	}
	var out unsafe.Pointer
	obj := unsafe.Pointer(me)
	if r := call(obj, 0, uintptr(unsafe.Pointer(iidEar)), uintptr(unsafe.Pointer(&out))); r != 0 || out != obj {
		t.Fatal(r, out)
	}
	if r := call(obj, 0, uintptr(unsafe.Pointer(iidVolume)), uintptr(unsafe.Pointer(&out))); uint32(r) != 0x80004002 || out != nil {
		t.Fatal(r, out)
	}
	go hearVolume(func(level int, muted bool) { t.Log("heard", level, muted); got <- news{level, muted} }, func() bool { return true })
	time.Sleep(1500 * time.Millisecond)
	if l, m, err := volume.level(); err == nil {
		t.Log("now", l, m)
		_ = volume.setLevel(max(0, l-3))
		select {
		case n := <-got:
			t.Log("Windows said", n)
		case <-time.After(time.Second):
			t.Log("Windows said nothing") // Wine doesn't
		}
		_ = volume.setLevel(l)
	} else {
		t.Log(err)
	}
}

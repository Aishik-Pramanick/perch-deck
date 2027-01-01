//go:build !windows

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDisplay does what Power Display 0.103 does: an order on the pipe reaches the monitor and its memory, but its
// sliders only show that after the signal. Somebody who moves a slider there changes the monitor too.
type fakeDisplay struct {
	mu      sync.Mutex
	f       *fakeLights
	off     bool
	refuse  bool
	window  bool
	memory  map[string]int
	sliders map[string]int
	orders  []string
	signals int
	stamp   int
}

func (d *fakeDisplay) ask(line string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.off {
		return "", errNoPartner
	}
	var q struct {
		Version, Command string
		Get              struct{ SettingFilter string }
		Set              struct{ MonitorId, Setting, RawValue string }
	}
	if err := json.Unmarshal([]byte(line), &q); err != nil || q.Version != "1.0" {
		return `{"isError":true,"error":{"code":"INTERNAL_ERROR"}}`, nil
	}
	id := strings.TrimPrefix(q.Set.MonitorId, `\\?\DISPLAY#DEL&X#`)
	switch {
	case q.Command == "get" && q.Get.SettingFilter == "brightness":
		return fmt.Sprintf(`{"isError":false,"version":"1.0","command":"get","monitors":[{"monitor":{"number":1,"id":"\\\\?\\DISPLAY#DEL&X#a","name":"LG","method":"DDC/CI"},"settings":[{"setting":"brightness","display":"%d%%","supported":true}]},`+
			`{"monitor":{"number":3,"id":"\\\\?\\DISPLAY#OTHER","name":"?"},"settings":[{"setting":"brightness","supported":false}]}]}`, d.memory["a"]), nil
	case q.Command == "set" && q.Set.Setting == "brightness" && !d.refuse && id == "a":
		var v int
		_, _ = fmt.Sscan(q.Set.RawValue, &v)
		d.orders = append(d.orders, q.Set.RawValue)
		d.memory[id] = v
		d.f.mu.Lock()
		d.f.level[id] = v
		d.f.mu.Unlock()
		return `{"isError":false,"version":"1.0","command":"set"}`, nil
	}
	return `{"isError":true,"version":"1.0","command":"set","error":{"code":"HARDWARE_FAILURE","detail":"no"}}`, nil
}

func (d *fakeDisplay) slide(v int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.memory["a"], d.sliders["a"] = v, v
	d.f.mu.Lock()
	d.f.level["a"] = v
	d.f.mu.Unlock()
	d.stamp++
}

func (d *fakeDisplay) state() (slider, orders, signals int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sliders["a"], len(d.orders), d.signals
}

func TestPowerDisplayAndPerchFollowEachOther(t *testing.T) {
	if testing.Short() {
		t.Skip("takes 20 seconds")
	}
	l, f := testLights()
	d := &fakeDisplay{f: f, off: true, memory: map[string]int{"a": 20}, sliders: map[string]int{"a": 20}}
	l.partner = &Partner{ask: d.ask, ids: func() map[string]string { return map[string]string{`\\?\display#del&x#a`: "a"} },
		renew: func() error {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.signals++
			for id, v := range d.memory {
				d.sliders[id] = v
			}
			return nil
		},
		saved: func() string { d.mu.Lock(); defer d.mu.Unlock(); return fmt.Sprint(d.stamp) },
		open:  func() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.window }}
	here := func() int { return l.now()[0].Level }
	both := func(what string, v int) {
		t.Helper()
		for end := time.Now().Add(7 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			s, _, _ := d.state()
			f.mu.Lock()
			m := f.level["a"]
			f.mu.Unlock()
			if here() == v && s == v && m == v {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%s: Perch %d, Power Display %d, the monitor %d, wanted %d", what, here(), s, m, v)
			}
		}
	}
	l.look(true)
	go l.withPartner(func() bool { return true })
	_ = l.set(map[string]int{"a": 64}) // works alone
	time.Sleep(700 * time.Millisecond)
	if _, n, _ := d.state(); n != 0 || here() != 64 {
		t.Fatal("without Power Display", n, here())
	}
	d.mu.Lock()
	d.off = false
	d.mu.Unlock()
	both("PowerToys was started, and its value is old", 64)
	d.slide(33)
	both("moved there", 33)
	_, n, _ := d.state()
	for v := 34; v <= 80; v++ {
		_ = l.set(map[string]int{"a": v, "b": v, "tablet": v})
		time.Sleep(4 * time.Millisecond)
	}
	both("moved here", 80)
	if _, m, s := d.state(); m != n+1 || s > 3 {
		t.Fatalf("one drag gave %d orders and %d signals", m-n, s)
	}
	time.Sleep(900 * time.Millisecond)
	d.slide(70) // right after our own change
	both("moved there at once", 70)
	d.mu.Lock()
	d.window = true
	d.mu.Unlock()
	d.slide(11)
	at := time.Now()
	both("its window is open", 11)
	if time.Since(at) > 700*time.Millisecond {
		t.Fatal("slow with an open window:", time.Since(at))
	}
	// The buttons of the monitor: neither program saw that, until Perch looks again.
	time.Sleep(lightSettle)
	f.mu.Lock()
	f.level["a"] = 90
	f.mu.Unlock()
	l.look(true)
	both("the monitor's own buttons", 90)
	_, n, _ = d.state()
	time.Sleep(time.Second)
	if _, m, _ := d.state(); m != n {
		t.Fatal("they don't come to rest")
	}
	// A monitor that it refuses: Perch keeps its own value and doesn't keep asking.
	d.mu.Lock()
	d.refuse = true
	d.mu.Unlock()
	_ = l.set(map[string]int{"a": 40})
	time.Sleep(3 * time.Second)
	if here() != 40 {
		t.Fatal(here())
	}
	d.mu.Lock()
	d.refuse, d.off = false, true // PowerToys was closed, and comes back with what the monitor says
	d.mu.Unlock()
	_ = l.set(map[string]int{"a": 55})
	time.Sleep(time.Second)
	if here() != 55 {
		t.Fatal("alone again", here())
	}
	d.mu.Lock()
	d.off, d.memory["a"], d.sliders["a"] = false, 12, 12
	d.mu.Unlock()
	both("PowerToys is back, with an old value", 55)
}

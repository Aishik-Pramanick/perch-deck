package main

import (
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pLastInput = user32.NewProc("GetLastInputInfo")
	pTick      = kernel32.NewProc("GetTickCount")
)

// procMeter reads every process in one call, so it also sees ones this user may not open.
type procMeter struct {
	buf  []uint64
	last map[int]int64
	at   time.Time
	cpus float64
}

func newProcMeter() *procMeter {
	n := windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS)
	return &procMeter{buf: make([]uint64, 128<<10), cpus: float64(max(1, n))}
}

func (m *procMeter) read() []Proc {
	for {
		var need uint32
		size := uint32(len(m.buf) * 8)
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&m.buf[0]), size, &need)
		if err == nil {
			break
		}
		if need <= size || need > 64<<20 {
			return nil
		}
		m.buf = make([]uint64, need/8+8192)
	}
	now, seen := time.Now(), map[int]int64{}
	span := float64(now.Sub(m.at)) / 100 * m.cpus // in 100 ns units over all processors
	var out []Proc
	base := unsafe.Pointer(&m.buf[0])
	for off := uintptr(0); ; {
		p := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Add(base, off))
		id := int(p.UniqueProcessID)
		used := p.UserTime + p.KernelTime
		seen[id] = used
		if was, ok := m.last[id]; ok && id != 0 && used >= was {
			name := p.ImageName.String()
			if name == "" {
				name = "System"
			}
			out = append(out, Proc{PID: id, Parent: int(p.InheritedFromUniqueProcessID), Name: name, CPU: 100 * float64(used-was) / span})
		}
		if p.NextEntryOffset == 0 {
			break
		}
		off += uintptr(p.NextEntryOffset)
	}
	m.last, m.at = seen, now
	return out
}

// awaySeconds is how long nobody has touched the mouse or keyboard.
func awaySeconds() int {
	var li struct{ size, tick uint32 }
	li.size = 8
	if r, _, _ := pLastInput.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return 0
	}
	now, _, _ := pTick.Call()
	return int((uint32(now) - li.tick) / 1000)
}

func procPath(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "(Windows keeps its location private)"
	}
	defer windows.CloseHandle(h)
	b := make([]uint16, 1024)
	n := uint32(len(b))
	if windows.QueryFullProcessImageName(h, 0, &b[0], &n) != nil {
		return "(unknown location)"
	}
	path := windows.UTF16ToString(b[:n])
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) == nil {
		path += ", started " + time.Unix(0, c.Nanoseconds()).Format("15:04:05")
	}
	return path
}

func aboutProc(p Proc) string {
	s := fmt.Sprintf("  %s (%d): %s, parent %d %s", p.Name, p.PID, procPath(p.PID), p.Parent, procPath(p.Parent))
	if strings.EqualFold(p.Name, "svchost.exe") {
		c := exec.Command("tasklist.exe", "/svc", "/fo", "csv", "/nh", "/fi", fmt.Sprintf("pid eq %d", p.PID))
		hideWindow(c)
		if b, err := c.Output(); err == nil {
			s += ", services " + strings.TrimSpace(string(b))
		}
	}
	return s
}

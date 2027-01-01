package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pTimerMake   = kernel32.NewProc("CreateWaitableTimerExW")
	pTimerSet    = kernel32.NewProc("SetWaitableTimer")
	pPriority    = kernel32.NewProc("SetThreadPriority")
	pThreadSet   = kernel32.NewProc("SetThreadInformation")
	pThreadToken = kernel32.NewProc("GetCurrentThread")
)

// steadySteps waits from one step to the next on the thread that calls it. The thread goes before others, like the
// one that moves the pointer for a real mouse, and Windows may not save power on it. The usual clock of Windows
// only counts every 16 ms, so this takes the fine one.
func steadySteps(every time.Duration) (wait, end func()) {
	const timeCritical, powerThrottling, fine, all = 15, 3, 2, 0x1F0003
	me, _, _ := pThreadToken.Call()
	pPriority.Call(me, timeCritical)
	if pThreadSet.Find() == nil {
		off := [3]uint32{1, 1, 0} // version, what to decide about, and no
		pThreadSet.Call(me, powerThrottling, uintptr(unsafe.Pointer(&off)), unsafe.Sizeof(off))
	}
	h, _, _ := pTimerMake.Call(0, 0, fine, all)
	if h == 0 {
		return func() { time.Sleep(every) }, func() {}
	}
	next := time.Now()
	return func() {
		now := time.Now()
		if next = next.Add(every); next.Before(now) {
			next = now.Add(every / 2)
		}
		due := -max(1, int64(next.Sub(now))/100)
		if r, _, _ := pTimerSet.Call(h, uintptr(unsafe.Pointer(&due)), 0, 0, 0, 0); r == 0 {
			time.Sleep(every)
			return
		}
		_, _ = windows.WaitForSingleObject(windows.Handle(h), 50)
	}, func() { _ = windows.CloseHandle(windows.Handle(h)) }
}

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// startWatcher starts the second copy.
func startWatcher() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	c := exec.Command(exe, "-watch", strconv.Itoa(os.Getpid()))
	hideWindow(c)
	if err := c.Start(); err != nil {
		log.Printf("nobody watches for crashes: %v", err)
		return
	}
	go func() { _ = c.Wait() }()
}

// runWatcher waits until the program with this number ends, and starts Perch again if it crashed.
func runWatcher(pid uint32, dir string) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_, _ = windows.WaitForSingleObject(h, windows.INFINITE)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil || !crashed(code) {
		return
	}
	if !mayStart(dir, time.Now()) {
		log.Printf("Perch crashed again (%#x), so it stays closed now", code)
		return
	}
	log.Printf("Perch crashed (%#x) and starts again", code)
	time.Sleep(time.Second)
	exe, err := os.Executable()
	if err == nil {
		err = exec.Command(exe, "-background").Start()
	}
	if err != nil {
		log.Printf("starting again: %v", err)
	}
}

// windowsName is like "Windows 11 25H2 (26200.7462)".
func windowsName() string {
	v := windows.RtlGetVersion()
	const place = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	name := "Windows 10"
	if v.BuildNumber >= 22000 {
		name = "Windows 11"
	}
	return fmt.Sprintf("%s %s (%d.%d)", name, registryText(place, "DisplayVersion"), v.BuildNumber, registryNumber(place, "UBR"))
}

func registryText(key, name string) string {
	var b [128]uint16
	n := uint32(unsafe.Sizeof(b))
	const text = 2
	if r, _, _ := pRegGet.Call(uintptr(windows.HKEY_LOCAL_MACHINE), uintptr(unsafe.Pointer(utf16(key))), uintptr(unsafe.Pointer(utf16(name))), text, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		return ""
	}
	return windows.UTF16ToString(b[:])
}

func registryNumber(key, name string) (v uint32) {
	n := uint32(4)
	const number = 0x10
	_, _, _ = pRegGet.Call(uintptr(windows.HKEY_LOCAL_MACHINE), uintptr(unsafe.Pointer(utf16(key))), uintptr(unsafe.Pointer(utf16(name))), number, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&n)))
	return v
}

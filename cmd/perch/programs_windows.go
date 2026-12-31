package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Which app a window or a sound belongs to.

var (
	pModelID   = kernel32.NewProc("GetApplicationUserModelId")
	pVisible   = user32.NewProc("IsWindowVisible")
	pOwner     = user32.NewProc("GetWindow")
	pWinLong   = user32.NewProc("GetWindowLongPtrW")
	pTitleLen  = user32.NewProc("GetWindowTextLengthW")
	iidItem2   = guid("{7E9FB0D3-919F-4307-AB2E-9B1860310C93}")
	linkTarget = propKey{*guid("{B9B4B3FC-2B51-4A42-B5D8-324146AFCF25}"), 2} // System.Link.TargetParsingPath
)

type propKey struct {
	set windows.GUID
	id  uint32
}

// These belong to Windows itself: the taskbar, the Start menu, the notification centre and the like. While
// one of them is in front, the app from before still counts.
var shellClasses = map[string]bool{
	"Shell_TrayWnd": true, "Shell_SecondaryTrayWnd": true, "NotifyIconOverflowWindow": true, "TopLevelWindowForOverflowXamlIsland": true,
	"XamlExplorerHostIslandWindow": true, "MultitaskingViewFrame": true, "ForegroundStaging": true, "TaskListThumbnailWnd": true,
	"Windows.UI.Core.CoreWindow": true, "Shell_InputSwitchTopLevelWindow": true, "LockScreenBackstopFrame": true, "ControlCenterWindow": true,
}

func classOf(h windows.HWND) string {
	var b [128]uint16
	n, _ := windows.GetClassName(h, &b[0], int32(len(b)))
	return windows.UTF16ToString(b[:max(0, n)])
}

func pidOf(h windows.HWND) uint32 {
	var pid uint32
	_, _ = windows.GetWindowThreadProcessId(h, &pid)
	return pid
}

var (
	listMu   sync.Mutex
	listed   []windows.HWND
	listNext = windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr { listed = append(listed, h); return 1 })
)

func windowsIn(parent windows.HWND) []windows.HWND {
	listMu.Lock()
	defer listMu.Unlock()
	listed = nil
	if parent == 0 {
		_ = windows.EnumWindows(listNext, nil)
	} else {
		windows.EnumChildWindows(parent, listNext, nil)
	}
	return listed
}

// windowProgram looks through the frame that Windows puts around apps from the Store.
func windowProgram(h windows.HWND, class string) (Program, bool) {
	pid := pidOf(h)
	if class == "ApplicationFrameWindow" {
		for _, c := range windowsIn(h) {
			if p := pidOf(c); p != pid && classOf(c) == "Windows.UI.Core.CoreWindow" {
				return programOf(p)
			}
		}
		return Program{}, false
	}
	return programOf(pid)
}

var frontWas struct { // only frontApp uses it, on one goroutine
	h     windows.HWND
	pid   uint32
	match string
}

// frontApp names the app in front. It is "" for the bare desktop, and false when that can't be said now.
func frontApp() (string, bool) {
	r, _, _ := pFront.Call()
	h := windows.HWND(r)
	if h == 0 {
		return "", gone(frontWas.h)
	}
	pid := pidOf(h)
	if h == frontWas.h && pid == frontWas.pid {
		return frontWas.match, true
	}
	class := classOf(h)
	if class == "Progman" || class == "WorkerW" {
		return "", true
	}
	if shellClasses[class] || pid == uint32(os.Getpid()) {
		return "", gone(frontWas.h)
	}
	p, ok := windowProgram(h, class)
	if !ok {
		return "", false
	}
	frontWas.h, frontWas.pid, frontWas.match = h, pid, p.Match
	return p.Match, true
}

// gone says whether a window was closed or minimised. Then nothing but the desktop is left of it.
func gone(h windows.HWND) bool {
	if h == 0 {
		return false
	}
	seen, _, _ := pVisible.Call(uintptr(h))
	small, _, _ := pIconic.Call(uintptr(h))
	return seen == 0 || small != 0
}

func frontWindow() uintptr { h, _, _ := pFront.Call(); return h }

// openApps lists the apps that have a window on the taskbar.
func openApps() []Program {
	seen, out := map[string]bool{}, []Program{}
	for _, h := range windowsIn(0) {
		const owner, exStyle, toolWindow, cloakedAttr = 4, -20, 0x80, 14
		if v, _, _ := pVisible.Call(uintptr(h)); v == 0 {
			continue
		}
		if n, _, _ := pTitleLen.Call(uintptr(h)); n == 0 {
			continue
		}
		if o, _, _ := pOwner.Call(uintptr(h), owner); o != 0 {
			continue
		}
		index := exStyle
		if s, _, _ := pWinLong.Call(uintptr(h), uintptr(index)); s&toolWindow != 0 {
			continue
		}
		var cloaked uint32
		if windows.DwmGetWindowAttribute(h, cloakedAttr, unsafe.Pointer(&cloaked), 4) == nil && cloaked != 0 {
			continue // asleep, or on another desktop
		}
		class := classOf(h)
		if class == "Progman" || class == "WorkerW" || shellClasses[class] || pidOf(h) == uint32(os.Getpid()) {
			continue
		}
		if p, ok := windowProgram(h, class); ok && !seen[strings.ToLower(p.Match)] {
			seen[strings.ToLower(p.Match)] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// programOf names the app a process belongs to. Parts of the Edge browser that other apps use count as those apps.
func programOf(pid uint32) (Program, bool) {
	for range 5 {
		if pid == 0 {
			break
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			return Program{}, false
		}
		var b [1024]uint16
		n := uint32(len(b))
		err = windows.QueryFullProcessImageName(h, 0, &b[0], &n)
		path := windows.UTF16ToString(b[:])
		id := modelID(h)
		var parent uint32
		if strings.EqualFold(filepath.Base(path), "msedgewebview2.exe") {
			var info windows.PROCESS_BASIC_INFORMATION
			if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil) == nil {
				parent = uint32(info.InheritedFromUniqueProcessId)
			}
		}
		_ = windows.CloseHandle(h)
		if err != nil || path == "" {
			return Program{}, false
		}
		if parent != 0 {
			pid = parent
			continue
		}
		if id != "" {
			return Program{"id:" + id, aboutFile(path), appsFolder + id}, true
		}
		return Program{"exe:" + strings.ToLower(filepath.Base(path)), aboutFile(path), path}, true
	}
	return Program{}, false
}

func modelID(h windows.Handle) string {
	if pModelID.Find() != nil {
		return ""
	}
	var b [512]uint16
	n := uint32(len(b))
	if r, _, _ := pModelID.Call(uintptr(h), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&b[0]))); r != 0 {
		return ""
	}
	return windows.UTF16ToString(b[:])
}

var aboutMu sync.Mutex
var aboutFiles = map[string]string{}

// aboutFile is the name a program gives itself, such as "Google Chrome".
func aboutFile(path string) string {
	aboutMu.Lock()
	defer aboutMu.Unlock()
	if n, ok := aboutFiles[path]; ok {
		return n
	}
	name := strings.TrimSpace(fileDescription(path))
	base := filepath.Base(path)
	if strings.EqualFold(base, "explorer.exe") {
		name = "File Explorer"
	}
	if name == "" {
		if name = strings.TrimSuffix(base, filepath.Ext(base)); name != "" {
			name = strings.ToUpper(name[:1]) + name[1:]
		}
	}
	if len(aboutFiles) > 300 {
		aboutFiles = map[string]string{}
	}
	aboutFiles[path] = name
	return name
}

func fileDescription(path string) string {
	var zero windows.Handle
	size, err := windows.GetFileVersionInfoSize(path, &zero)
	if err != nil || size == 0 || size > 1<<20 {
		return ""
	}
	b := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&b[0])) != nil {
		return ""
	}
	langs := []string{"040904b0", "040904e4", "000004b0"}
	var tr *[2]uint16
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&b[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&tr), &n) == nil && n >= 4 && tr != nil {
		langs = append([]string{fmt.Sprintf("%04x%04x", tr[0], tr[1])}, langs...)
	}
	for _, l := range langs {
		var s *uint16
		if windows.VerQueryValue(unsafe.Pointer(&b[0]), `\StringFileInfo\`+l+`\FileDescription`, unsafe.Pointer(&s), &n) == nil && s != nil && n > 1 {
			return windows.UTF16PtrToString(s)
		}
	}
	return ""
}

var exeName = regexp.MustCompile(`(?i)[^\\/]+\.exe$`)

// matchOf says how windows of an app from the Start menu can be told apart. Launchers don't say what they start.
func matchOf(id string) (string, error) {
	rest, ok := strings.CutPrefix(id, appsFolder)
	if ok && strings.Contains(rest, "!") {
		return "id:" + rest, nil
	}
	target := ""
	if ok {
		onCOM(func() {
			var item unsafe.Pointer
			if r, _, _ := pItemName.Call(uintptr(unsafe.Pointer(utf16(id))), 0, uintptr(unsafe.Pointer(iidItem2)), uintptr(unsafe.Pointer(&item))); int32(r) < 0 || item == nil {
				return
			}
			defer release(item)
			var s *uint16
			if r := call(item, 17, uintptr(unsafe.Pointer(&linkTarget)), uintptr(unsafe.Pointer(&s))); int32(r) >= 0 && s != nil {
				target = windows.UTF16PtrToString(s)
				windows.CoTaskMemFree(unsafe.Pointer(s))
			}
		})
	}
	exe := exeName.FindString(target)
	if exe == "" {
		exe = exeName.FindString(rest)
	}
	log.Printf("app %q runs %q", id, target)
	switch strings.ToLower(exe) {
	case "", "update.exe", "explorer.exe", "cmd.exe", "powershell.exe", "rundll32.exe", "mmc.exe", "launcher.exe":
		return "", errors.New("a launcher")
	}
	return "exe:" + strings.ToLower(exe), nil
}

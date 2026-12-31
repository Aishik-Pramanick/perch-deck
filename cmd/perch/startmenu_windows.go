package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clsidLink = guid("{00021401-0000-0000-C000-000000000046}")
	iidLink   = guid("{000214F9-0000-0000-C000-000000000046}")
	iidFile   = guid("{0000010B-0000-0000-C000-000000000046}")
)

// listInStart puts Perch in the Start menu, which is also what Windows Search looks through. It runs at every
// start and only writes when the entry is missing or points somewhere else, such as after moving the folder.
func listInStart(exe string) {
	if !strings.EqualFold(filepath.Base(exe), mainName) {
		return
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
	if err != nil {
		log.Printf("Start menu: %v", err)
		return
	}
	file := filepath.Join(dir, "Perch.lnk")
	if strings.EqualFold(linkOpens(file), exe) {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	log.Printf("added to the Start menu: %v", writeLink(file, exe))
}

// withLink opens a shell link object and the part of it that loads and saves files.
func withLink(f func(link, file unsafe.Pointer) error) error {
	var err error
	onCOM(func() {
		var link, file unsafe.Pointer
		if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(clsidLink)), 0, 1, uintptr(unsafe.Pointer(iidLink)), uintptr(unsafe.Pointer(&link))); int32(r) < 0 || link == nil {
			err = fmt.Errorf("Windows can't make shortcuts right now. (0x%x)", uint32(r))
			return
		}
		defer release(link)
		if r := call(link, 0, uintptr(unsafe.Pointer(iidFile)), uintptr(unsafe.Pointer(&file))); int32(r) < 0 || file == nil {
			err = fmt.Errorf("Windows can't save shortcuts right now. (0x%x)", uint32(r))
			return
		}
		defer release(file)
		err = f(link, file)
	})
	return err
}

// linkOpens is the program a shortcut opens, or "" when there is no such shortcut.
func linkOpens(path string) string {
	if !exists(path) {
		return ""
	}
	var b [1024]uint16
	_ = withLink(func(link, file unsafe.Pointer) error {
		if r := call(file, 5, uintptr(unsafe.Pointer(utf16(path))), 0); int32(r) < 0 {
			return nil
		}
		const asWritten = 4 // SLGP_RAWPATH
		call(link, 3, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, asWritten)
		return nil
	})
	return windows.UTF16ToString(b[:])
}

func writeLink(path, exe string) error {
	return withLink(func(link, file unsafe.Pointer) error {
		for _, s := range []struct {
			method int
			text   string
		}{{20, exe}, {9, filepath.Dir(exe)}, {7, "Settings for the tablet deck"}} { // SetPath, SetWorkingDirectory, SetDescription
			if r := call(link, s.method, uintptr(unsafe.Pointer(utf16(s.text)))); int32(r) < 0 {
				return fmt.Errorf("the shortcut wasn't made (0x%x)", uint32(r))
			}
		}
		call(link, 17, uintptr(unsafe.Pointer(utf16(exe))), 0) // its picture comes from the program
		if r := call(file, 6, uintptr(unsafe.Pointer(utf16(path))), 1); int32(r) < 0 {
			return fmt.Errorf("the shortcut wasn't saved (0x%x)", uint32(r))
		}
		return nil
	})
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32    = windows.NewLazySystemDLL("shell32.dll")
	gdi32      = windows.NewLazySystemDLL("gdi32.dll")
	pAssoc     = windows.NewLazySystemDLL("shlwapi.dll").NewProc("AssocQueryStringW")
	pItemName  = shell32.NewProc("SHCreateItemFromParsingName")
	pFileInfo  = shell32.NewProc("SHGetFileInfoW")
	pIconInfo  = user32.NewProc("GetIconInfo")
	pKillIcon  = user32.NewProc("DestroyIcon")
	pGetObject = gdi32.NewProc("GetObjectW")
	pDIBits    = gdi32.NewProc("GetDIBits")
	pDeleteObj = gdi32.NewProc("DeleteObject")
	pCreateDC  = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC  = gdi32.NewProc("DeleteDC")
	iidImage   = guid("{BCC18B79-BA16-442F-80C4-8A59C30C463B}")
)

const appsFolder = `shell:AppsFolder\`

// installedApps lists what the Start menu shows, Store apps included.
func installedApps() []AppEntry {
	out := startApps()
	if len(out) == 0 {
		out = startMenuLinks()
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func startApps() []AppEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; ConvertTo-Json -Compress @(Get-StartApps | Select-Object Name,AppID)")
	hideWindow(c)
	b, err := c.Output()
	if err != nil {
		log.Printf("Get-StartApps: %v", err)
		return nil
	}
	var in []struct{ Name, AppID string }
	if err := json.Unmarshal(bytes.TrimPrefix(bytes.TrimSpace(b), []byte("\xef\xbb\xbf")), &in); err != nil {
		log.Printf("Get-StartApps: %v", err)
		return nil
	}
	var out []AppEntry
	for _, a := range in {
		if a.Name != "" && a.AppID != "" && !strings.HasPrefix(a.AppID, "http") {
			out = append(out, AppEntry{a.Name, appsFolder + a.AppID})
		}
	}
	return out
}

func startMenuLinks() []AppEntry {
	var out []AppEntry
	seen := map[string]bool{}
	for _, v := range []string{"APPDATA", "ProgramData"} {
		root := filepath.Join(os.Getenv(v), `Microsoft\Windows\Start Menu\Programs`)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".lnk") {
				if n := strings.TrimSuffix(d.Name(), filepath.Ext(p)); !seen[n] {
					seen[n] = true
					out = append(out, AppEntry{n, p})
				}
			}
			return nil
		})
	}
	return out
}

// defaultBrowser is the program that opens web addresses.
func defaultBrowser() string {
	var b [1024]uint16
	n := uint32(len(b))
	const executable = 2
	if r, _, _ := pAssoc.Call(0, executable, uintptr(unsafe.Pointer(utf16("https"))), uintptr(unsafe.Pointer(utf16("open"))), uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		return ""
	}
	return windows.UTF16ToString(b[:])
}

// iconSource picks the thing whose icon stands for a target.
func iconSource(t string) string {
	l := strings.ToLower(t)
	switch {
	case strings.HasPrefix(l, "http://"), strings.HasPrefix(l, "https://"):
		return "" // see webIcon
	case strings.HasPrefix(l, "ms-settings:"):
		return appsFolder + "windows.immersivecontrolpanel_cw5n1h2txyewy!microsoft.windows.immersivecontrolpanel"
	case l == "calc.exe":
		return appsFolder + "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App"
	}
	if !strings.ContainsAny(t, `\/:`) {
		if p, err := exec.LookPath(t); err == nil {
			return p
		}
	}
	return t
}

func iconPNG(target string) []byte {
	src := iconSource(target)
	if src == "" {
		return nil
	}
	var img image.Image
	onCOM(func() {
		if img = shellImage(src); img == nil || img.Bounds().Dx() < 16 {
			img = fileIcon(src)
		}
	})
	if img == nil {
		return nil
	}
	var b bytes.Buffer
	if png.Encode(&b, img) != nil {
		return nil
	}
	return b.Bytes()
}

func shellImage(src string) image.Image {
	var f unsafe.Pointer
	if r, _, _ := pItemName.Call(uintptr(unsafe.Pointer(utf16(src))), 0, uintptr(unsafe.Pointer(iidImage)), uintptr(unsafe.Pointer(&f))); int32(r) < 0 || f == nil {
		return nil
	}
	defer release(f)
	const side, iconOnly = 128, 4
	var bmp uintptr
	size := uintptr(side) | uintptr(side)<<32 // SIZE is passed by value in one register
	if r := call(f, 3, size, iconOnly, uintptr(unsafe.Pointer(&bmp))); int32(r) < 0 || bmp == 0 {
		return nil
	}
	defer pDeleteObj.Call(bmp)
	return readBitmap(bmp, 0)
}

func fileIcon(src string) image.Image {
	var fi struct {
		icon  uintptr
		index int32
		attrs uint32
		name  [260]uint16
		typ   [80]uint16
	}
	if r, _, _ := pFileInfo.Call(uintptr(unsafe.Pointer(utf16(src))), 0, uintptr(unsafe.Pointer(&fi)), unsafe.Sizeof(fi), 0x100); r == 0 || fi.icon == 0 {
		return nil
	}
	defer pKillIcon.Call(fi.icon)
	var ii struct {
		isIcon, x, y uint32
		mask, colour uintptr
	}
	if r, _, _ := pIconInfo.Call(fi.icon, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return nil
	}
	defer pDeleteObj.Call(ii.mask)
	if ii.colour == 0 {
		return nil
	}
	defer pDeleteObj.Call(ii.colour)
	return readBitmap(ii.colour, ii.mask)
}

// readBitmap copies a Windows bitmap. Without an alpha channel it uses the mask.
func readBitmap(bmp, mask uintptr) image.Image {
	var bm struct {
		typ, w, h, stride int32
		planes, bits      uint16
		data              uintptr
	}
	if r, _, _ := pGetObject.Call(bmp, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 || bm.w <= 0 || bm.h <= 0 || bm.w > 1024 || bm.h > 1024 {
		return nil
	}
	w, h := int(bm.w), int(bm.h)
	dc, _, _ := pCreateDC.Call(0)
	defer pDeleteDC.Call(dc)
	read := func(b uintptr) []byte {
		hdr := struct {
			size                      uint32
			w, h                      int32
			planes, bits              uint16
			comp, img                 uint32
			xp, yp                    int32
			used, important, _p1, _p2 uint32
		}{size: 40, w: bm.w, h: -bm.h, planes: 1, bits: 32}
		px := make([]byte, w*h*4)
		if r, _, _ := pDIBits.Call(dc, b, 0, uintptr(h), uintptr(unsafe.Pointer(&px[0])), uintptr(unsafe.Pointer(&hdr)), 0); r == 0 {
			return nil
		}
		return px
	}
	px := read(bmp)
	if px == nil {
		return nil
	}
	alpha := false
	for i := 3; i < len(px); i += 4 {
		alpha = alpha || px[i] != 0
	}
	var mk []byte
	if !alpha && mask != 0 {
		mk = read(mask)
	}
	premul := mask == 0
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		b, g, r, a := px[i*4], px[i*4+1], px[i*4+2], px[i*4+3]
		if !alpha {
			a = 255
			if mk != nil && mk[i*4] != 0 {
				a = 0
			}
		}
		c := color.NRGBA{r, g, b, a}
		if premul && alpha {
			c = color.NRGBAModel.Convert(color.RGBA{min(r, a), min(g, a), min(b, a), a}).(color.NRGBA)
		}
		out.SetNRGBA(i%w, i/w, c)
	}
	return out
}

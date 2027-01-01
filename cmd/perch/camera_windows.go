package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// "Perch Camera" in Windows 11. Windows itself loads perchcam.dll, which is made from camera/perchcam.c, so it has
// to be in Program Files and registered for everybody. That takes the administrator's permission once.

//go:embed perchcam.dll
var cameraDLL []byte

const (
	cameraClass = "{7C1E6A52-0F3B-4D58-9E0A-5B2C6D8F1A47}" // the same as in perchcam.c
	cameraKey   = `Software\Classes\CLSID\` + cameraClass + `\InprocServer32`
	cameraPipe  = `\\.\pipe\PerchCamera`
	cameraLog   = `\\.\pipe\PerchCameraLog`
)

var (
	pPeekPipe  = kernel32.NewProc("PeekNamedPipe")
	pMFStartup = windows.NewLazySystemDLL("mfplat.dll").NewProc("MFStartup")
	pNewCamera = windows.NewLazySystemDLL("mfsensorgroup.dll").NewProc("MFCreateVirtualCamera")

	iidRenderClient = guid("{F294ACFC-3146-4483-A7BF-ADDCA7C260E2}")
	anyMayUsePipe   = false // for the test on Wine
)

func cameraFile() string {
	d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		d = `C:\Program Files`
	}
	return filepath.Join(d, "Perch", fmt.Sprintf("perchcam-%x.dll", sha256.Sum256(cameraDLL))[:len("perchcam-")+8]+".dll")
}

// cameraReady says whether Windows would load the camera that belongs to this version.
func cameraReady() bool {
	var k windows.Handle
	if windows.RegOpenKeyEx(windows.HKEY_LOCAL_MACHINE, utf16(cameraKey), 0, windows.KEY_READ, &k) != nil {
		return false
	}
	defer windows.RegCloseKey(k)
	var b [520]uint16
	n := uint32(len(b) * 2)
	if windows.RegQueryValueEx(k, nil, nil, nil, (*byte)(unsafe.Pointer(&b[0])), &n) != nil || !strings.EqualFold(windows.UTF16ToString(b[:]), cameraFile()) {
		return false
	}
	s, err := os.Stat(cameraFile())
	return err == nil && s.Size() == int64(len(cameraDLL))
}

// installCamera runs with administrator rights.
func installCamera() error {
	to := cameraFile()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(to, cameraDLL, 0o644); err != nil {
		if s, e := os.Stat(to); e != nil || s.Size() != int64(len(cameraDLL)) { // the same one, in use, is fine
			return err
		}
	}
	reg := filepath.Join(os.Getenv("SystemRoot"), "System32", "reg.exe")
	for _, v := range [][]string{{"/ve", "/d", to}, {"/v", "ThreadingModel", "/d", "Both"}} {
		c := exec.Command(reg, append(append([]string{"add", `HKLM\` + cameraKey}, v...), "/t", "REG_SZ", "/f")...)
		hideWindow(c)
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("Windows didn't add the camera. (%v %s)", err, oneLine(string(out)))
		}
	}
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(to), "perchcam-*.dll"))
	for _, f := range old {
		if f != to && os.Remove(f) != nil { // Windows still has it open: after the next start, then
			_ = windows.MoveFileEx(utf16(f), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		}
	}
	return nil
}

// addCamera makes sure that Windows has the camera. It asks for permission when something is missing.
func (a *App) addCamera() error {
	if pNewCamera.Find() != nil {
		return errors.New("Only Windows 11 can add a camera. The microphone works without that.")
	}
	if !cameraReady() {
		if err := askAdmin("-add-camera"); err != nil {
			return err
		}
		for end := time.Now().Add(30 * time.Second); !cameraReady(); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(end) {
				return errors.New("Windows didn’t finish adding the camera. Try once more.")
			}
		}
		log.Printf("camera: added %s", cameraFile())
	}
	return a.startCamera()
}

// virtual is the camera that Windows shows, for as long as Perch runs.
var virtual struct {
	mu   sync.Mutex
	it   unsafe.Pointer
	pipe sync.Once
}

var (
	mediaStart sync.Once
	mediaJobs  = make(chan func())
)

// onMedia runs f on a thread of its own that stays: Windows takes the camera away together with the last thread
// that could speak for it. It isn't the one for COM, which is bound to a window.
func onMedia(f func()) {
	mediaStart.Do(func() {
		go func() {
			runtime.LockOSThread()
			_ = windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
			for j := range mediaJobs {
				j()
			}
		}()
	})
	done := make(chan struct{})
	mediaJobs <- func() { defer close(done); f() }
	<-done
}

func (a *App) startCamera() error {
	virtual.pipe.Do(func() {
		go a.servePipe()
		for range 3 { // so that one always listens
			go hearCamera()
		}
	})
	virtual.mu.Lock()
	defer virtual.mu.Unlock()
	if virtual.it != nil {
		return nil
	}
	var err error
	onMedia(func() {
		const version = 0x00020070
		if r, _, _ := pMFStartup.Call(version, 0); int32(r) < 0 {
			err = fmt.Errorf("Windows’ media features are missing. (0x%x)", uint32(r))
			return
		}
		var cam unsafe.Pointer
		// a software camera, as long as this program runs, for this person
		if r, _, _ := pNewCamera.Call(0, 0, 0, uintptr(unsafe.Pointer(utf16("Perch Camera"))), uintptr(unsafe.Pointer(utf16(cameraClass))), 0, 0, uintptr(unsafe.Pointer(&cam))); int32(r) < 0 || cam == nil {
			err = cameraError("add", uint32(r))
			return
		}
		if r := call(cam, 36, 0); int32(r) < 0 { // Start
			err = cameraError("start", uint32(r))
			call(cam, 38) // Remove
			release(cam)
			return
		}
		virtual.it = cam
	})
	a.eye.mu.Lock()
	a.eye.camErr = ""
	if err != nil {
		a.eye.camErr = err.Error()
	}
	a.eye.mu.Unlock()
	log.Printf("camera: Perch Camera is in Windows: %v", err == nil)
	go func() {
		time.Sleep(3 * time.Second) // Windows makes its own entries for it first
		tellCameras()
	}()
	if err != nil {
		log.Printf("camera: %v", err)
	}
	return err
}

func cameraError(what string, r uint32) error {
	switch r {
	case 0x80070005: // access denied
		return errors.New("Windows doesn’t let desktop apps use cameras. Turn that on under Settings > Privacy & security > Camera, then try again.")
	case 0x80040154: // class not registered
		return errors.New("Windows doesn’t find the camera’s file. Switch the camera off and on again.")
	}
	return fmt.Errorf("Windows didn’t %s the camera. (0x%x)", what, r)
}

func (a *App) dropCamera() {
	virtual.mu.Lock()
	defer virtual.mu.Unlock()
	if virtual.it == nil {
		return
	}
	onMedia(func() {
		call(virtual.it, 38) // Remove
		release(virtual.it)
	})
	virtual.it = nil
	log.Print("camera: Perch Camera is gone from Windows")
}

// ---- the pipe that Windows gets the pictures from ----

// hearCamera takes in what perchcam.dll says. Windows loads it into its own service and into apps, also into those
// that are shut in, so everybody may write here. Nobody can read, and it only goes into the log.
func hearCamera() {
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GRGW;;;WD)(A;;GRGW;;;AC)(A;;GA;;;OW)S:(ML;;NW;;;LW)")
	if err != nil {
		log.Printf("camera log: %v", err)
		return
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	for lines := 0; lines < 150; lines++ {
		const noRemote = 8
		p, err := windows.CreateNamedPipe(utf16(cameraLog), windows.PIPE_ACCESS_INBOUND, noRemote, windows.PIPE_UNLIMITED_INSTANCES, 512, 2048, 0, &sa)
		if err != nil {
			log.Printf("camera log: %v", err)
			return
		}
		if err := windows.ConnectNamedPipe(p, nil); err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			go func() {
				var b [512]byte
				var n uint32
				if windows.ReadFile(p, b[:], &n, nil) == nil && n > 0 {
					log.Printf("camera in Windows: %.300s", oneLine(string(b[:n])))
				}
				windows.CloseHandle(p)
			}()
			continue
		}
		windows.CloseHandle(p)
	}
}

func (a *App) servePipe() {
	who := ""
	if u, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		who = "(A;;GA;;;" + u.User.Sid.String() + ")"
	}
	rights := "D:P(A;;GRGW;;;LS)(A;;GA;;;SY)" + who // Windows' camera service, and this program
	if anyMayUsePipe {
		rights = "D:(A;;GA;;;WD)"
	}
	sd, err := windows.SecurityDescriptorFromString(rights)
	if err != nil {
		log.Printf("camera pipe: %v", err)
		return
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	first := uint32(windows.FILE_FLAG_FIRST_PIPE_INSTANCE)
	for bad := 0; bad < 20; {
		const noRemote = 8
		p, err := windows.CreateNamedPipe(utf16(cameraPipe), windows.PIPE_ACCESS_DUPLEX|first, noRemote, windows.PIPE_UNLIMITED_INSTANCES, 2*camBytes, 4096, 0, &sa)
		if err != nil {
			bad++
			log.Printf("camera pipe: %v", err)
			time.Sleep(time.Second)
			continue
		}
		first = 0
		if err := windows.ConnectNamedPipe(p, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			windows.CloseHandle(p)
			continue
		}
		go a.pipeCall(p)
	}
}

func (a *App) pipeCall(p windows.Handle) {
	defer windows.CloseHandle(p)
	defer windows.DisconnectNamedPipe(p)
	var b [512]byte
	var n uint32
	if windows.ReadFile(p, b[:], &n, nil) != nil || n < 3 {
		return
	}
	said := oneLine(string(b[:n]))
	words := strings.Fields(said)
	if words[0] != "V" || len(words) < 3 {
		return
	}
	pid, _ := strconv.ParseUint(words[1], 10, 32)
	who := "An app"
	if prog, ok := programOf(uint32(pid)); ok && prog.Name != "" {
		who = prog.Name
	}
	log.Printf("camera: opened by %s, as %s", who, words[2])
	defer a.lookThrough(who)()
	a.eye.mu.Lock()
	last := a.eye.pic.n // not the end of the time before
	a.eye.mu.Unlock()
	head := binary.LittleEndian.AppendUint32(append([]byte("PCF1"), 0, 5, 0, 0), camH) // 1280
	head = binary.LittleEndian.AppendUint32(head, camBytes)
	complained := false
	for {
		ctx, stop := context.WithTimeout(context.Background(), 400*time.Millisecond)
		pic, ok := a.eye.after(ctx, last)
		stop()
		if !ok {
			if r, _, _ := pPeekPipe.Call(uintptr(p), 0, 0, 0, 0, 0); r == 0 {
				return // closed
			}
			continue
		}
		last = pic.n
		flat, err := a.eye.flatten(pic)
		if err != nil {
			if !complained {
				complained = true
				log.Printf("camera: %v", err)
			}
			continue
		}
		if windows.WriteFile(p, head, &n, nil) != nil || windows.WriteFile(p, flat, &n, nil) != nil {
			return
		}
	}
}

// ---- the microphone ----

// Windows can't add a microphone without a driver. A virtual cable is one: what is played into one end comes out
// of the other as a microphone. These are the ones that people have, by the name that Windows gives to both ends.
var cables = []string{"VB-Audio Virtual Cable", "Steam Streaming Microphone"}

// cableEnd finds one end of the cable: what to play into, or what apps listen to.
func cableEnd(enum unsafe.Pointer, flow uintptr) (dev unsafe.Pointer, name string) {
	var all unsafe.Pointer
	if r := call(enum, 3, flow, 1, uintptr(unsafe.Pointer(&all))); int32(r) < 0 || all == nil {
		return nil, ""
	}
	defer release(all)
	var n uint32
	call(all, 3, uintptr(unsafe.Pointer(&n)))
	for _, want := range cables {
		for i := range n {
			var d unsafe.Pointer
			if r := call(all, 4, uintptr(i), uintptr(unsafe.Pointer(&d))); int32(r) < 0 || d == nil {
				continue
			}
			if o := describe(d); strings.Contains(o.Of, want) || strings.Contains(o.Name, want) {
				return d, o.Name
			}
			release(d)
		}
	}
	return nil, ""
}

var cableSeen struct {
	mu   sync.Mutex
	name string
	at   time.Time
}

// micCable is what an app has to choose as its microphone, or nothing without a virtual cable.
func micCable() string {
	c := &cableSeen
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) < 3*time.Second {
		return c.name
	}
	c.name, c.at = "", time.Now()
	_ = withDevices(func(enum unsafe.Pointer) error {
		var d unsafe.Pointer
		if d, c.name = cableEnd(enum, capture); d != nil {
			release(d)
		}
		return nil
	})
	return c.name
}

// whoListens names the app that records from the cable.
func whoListens() (who string) {
	_ = withDevices(func(enum unsafe.Pointer) error {
		dev, _ := cableEnd(enum, capture)
		if dev == nil {
			return nil
		}
		defer release(dev)
		return sessionsOf(dev, func(p Program, _ unsafe.Pointer, running bool) {
			if running && p.Match != "system" {
				who = p.Name
			}
		})
	})
	return
}

// watchMic runs as long as Perch does. It looks whether an app listens, and only then lets the tablet listen.
func (a *App) watchMic() {
	var stop context.CancelFunc
	for ; ; time.Sleep(700 * time.Millisecond) {
		who := ""
		if a.cfg.get().Mic && a.stats.watchers() > 0 {
			who = whoListens()
		}
		e := &a.eye
		e.mu.Lock()
		was := e.hears
		e.hears = who
		if who != "" && stop == nil {
			var ctx context.Context
			ctx, stop = context.WithCancel(context.Background())
			e.sound = make(chan []int16, 12)
			go playInto(ctx, e.sound)
		} else if who == "" && stop != nil {
			stop()
			stop, e.sound = nil, nil
		}
		e.mu.Unlock()
		if who != was {
			log.Printf("microphone: used by %q", who)
			a.tellEye()
		}
	}
}

// playInto plays the tablet's microphone into the cable until ctx ends.
func playInto(ctx context.Context, in <-chan []int16) {
	runtime.LockOSThread()
	_ = windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	defer windows.CoUninitialize()
	for ctx.Err() == nil {
		if err := playCable(ctx, in); err != nil {
			log.Printf("microphone: %v", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

func playCable(ctx context.Context, in <-chan []int16) error {
	var enum unsafe.Pointer
	if r, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(clsidEnum)), 0, 23, uintptr(unsafe.Pointer(iidEnum)), uintptr(unsafe.Pointer(&enum))); int32(r) < 0 || enum == nil {
		return errNoOutput
	}
	defer release(enum)
	dev, name := cableEnd(enum, render)
	if dev == nil {
		return errors.New("the virtual cable is gone")
	}
	defer release(dev)
	client, err := activate(dev, iidClient)
	if err != nil {
		return err
	}
	defer release(client)
	const convert, better, float = 0x80000000, 0x08000000, 3
	form := waveFormat{float, 2, micRate, micRate * 8, 8, 32, 0}
	if r := call(client, 3, 0, convert|better, 1500000, 0, uintptr(unsafe.Pointer(&form)), 0); int32(r) < 0 { // 150 ms
		return fmt.Errorf("Windows doesn't take the sound. (0x%x)", uint32(r))
	}
	var size uint32
	call(client, 4, uintptr(unsafe.Pointer(&size)))
	var out unsafe.Pointer
	if r := call(client, 14, uintptr(unsafe.Pointer(iidRenderClient)), uintptr(unsafe.Pointer(&out))); int32(r) < 0 || out == nil {
		return fmt.Errorf("Windows doesn't take the sound. (0x%x)", uint32(r))
	}
	defer release(out)
	put := func(s []float32) error {
		var p unsafe.Pointer
		n := uint32(len(s) / 2)
		if n == 0 {
			return nil
		}
		if r := call(out, 3, uintptr(n), uintptr(unsafe.Pointer(&p))); int32(r) < 0 || p == nil {
			return fmt.Errorf("Windows stopped the sound. (0x%x)", uint32(r))
		}
		copy(unsafe.Slice((*float32)(p), len(s)), s)
		call(out, 4, uintptr(n), 0)
		return nil
	}
	const start, stop = 10, 11
	const cushion = micRate / 1000 * 40 // samples that should wait: the two clocks never run alike
	if err := put(make([]float32, 2*cushion)); err != nil {
		return err
	}
	if r := call(client, start); int32(r) < 0 {
		return fmt.Errorf("Windows didn't start the sound. (0x%x)", uint32(r))
	}
	defer call(client, stop)
	log.Printf("microphone: the tablet's sound goes into %s", name)
	var fit adapter
	smooth, empty, full, catchUp := float64(cushion), 0, 0, false
	defer func() { log.Printf("microphone: ran out %d times, too full %d times", empty, full) }()
	mono := make([]float32, micBlock)
	for {
		select {
		case <-ctx.Done():
			return nil
		case s := <-in:
			var waits uint32
			if r := call(client, 6, uintptr(unsafe.Pointer(&waits))); int32(r) < 0 {
				return fmt.Errorf("Windows stopped the sound. (0x%x)", uint32(r))
			}
			if waits == 0 {
				empty++
				if err := put(make([]float32, 2*cushion/2)); err != nil {
					return err
				}
			}
			if smooth += (float64(waits) - smooth) * .02; smooth > 2*cushion || waits+3*micBlock > size {
				catchUp = true // something held it up, and nobody wants to be heard late from then on
			}
			if catchUp {
				if catchUp = waits > cushion; catchUp {
					full++
					continue
				}
				smooth = float64(waits)
			}
			bend := max(-200, min(200, (cushion-smooth)/cushion*200)) // a little more or less than there is, too little to hear
			for i, v := range s {
				mono[i] = float32(v) / 32768
			}
			if err := put(fit.stereo(mono, 1, micRate, micRate+int(bend))); err != nil {
				return err
			}
		}
	}
}

// ---- what Windows knows about cameras, for the log ----

var (
	pListSize   = windows.NewLazySystemDLL("cfgmgr32.dll").NewProc("CM_Get_Device_Interface_List_SizeW")
	pList       = windows.NewLazySystemDLL("cfgmgr32.dll").NewProc("CM_Get_Device_Interface_ListW")
	pAttributes = windows.NewLazySystemDLL("mfplat.dll").NewProc("MFCreateAttributes")
	pEnumCams   = windows.NewLazySystemDLL("mf.dll").NewProc("MFEnumDeviceSources")
)

func tellCameras() {
	var s []string
	for _, c := range []struct{ name, id string }{
		{"video camera", "{E5323777-F976-4F5B-9B55-B94699C46E44}"}, {"video", "{6994AD05-93EF-11D0-A3CC-00A0C9223196}"}, {"capture", "{65E8773D-8F56-11D0-A3B9-00A0C9223196}"},
		{"sensor camera", "{24E552D7-6523-47F7-A647-D3465BF1F5CA}"}, {"sensor group", "{669C7214-0A88-4311-A7F3-4E79820E33BD}"},
	} {
		s = append(s, fmt.Sprintf("%s %d", c.name, len(interfaces(c.id))))
	}
	log.Printf("camera: Windows lists: %s", strings.Join(s, ", "))
	names, err := findCameras()
	log.Printf("camera: apps find: %s (%v)", strings.Join(names, ", "), err)
	log.Printf("camera: allowed: this PC %s, this person %s, desktop apps %s, the Camera app %s", consent(windows.HKEY_LOCAL_MACHINE, ""), consent(windows.HKEY_CURRENT_USER, ""),
		consent(windows.HKEY_CURRENT_USER, `\NonPackaged`), consent(windows.HKEY_CURRENT_USER, `\Microsoft.WindowsCamera_8wekyb3d8bbwe`))
}

func interfaces(class string) (paths []string) {
	id := guid(class)
	var n uint32
	if r, _, _ := pListSize.Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(id)), 0, 0); r != 0 || n < 2 {
		return nil
	}
	b := make([]uint16, n)
	if r, _, _ := pList.Call(uintptr(unsafe.Pointer(id)), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(n), 0); r != 0 {
		return nil
	}
	for len(b) > 0 && b[0] != 0 {
		p := windows.UTF16ToString(b)
		paths = append(paths, p)
		b = b[len(windows.StringToUTF16(p)):]
	}
	return paths
}

// findCameras lists them the way most apps do.
func findCameras() (names []string, err error) {
	onMedia(func() {
		var want, list unsafe.Pointer
		if r, _, _ := pAttributes.Call(uintptr(unsafe.Pointer(&want)), 1); int32(r) < 0 || want == nil {
			err = fmt.Errorf("0x%x", uint32(r))
			return
		}
		defer release(want)
		kind, cams := guid("{C60AC5FE-252A-478F-A0EF-BC8FA5F7CAD3}"), guid("{8AC3587A-4AE7-42D8-99E0-0A6013EEF90F}")
		call(want, 24, uintptr(unsafe.Pointer(kind)), uintptr(unsafe.Pointer(cams))) // SetGUID
		var n uint32
		if r, _, _ := pEnumCams.Call(uintptr(want), uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n))); int32(r) < 0 {
			err = fmt.Errorf("0x%x", uint32(r))
			return
		}
		if list == nil {
			return
		}
		defer windows.CoTaskMemFree(list)
		for _, c := range unsafe.Slice((*unsafe.Pointer)(list), n) {
			var s *uint16
			var l uint32
			if r := call(c, 13, uintptr(unsafe.Pointer(guid("{60D0E559-52F8-4FA2-BBCE-ACDB34A8EC01}"))), uintptr(unsafe.Pointer(&s)), uintptr(unsafe.Pointer(&l))); int32(r) >= 0 && s != nil {
				names = append(names, windows.UTF16PtrToString(s))
				windows.CoTaskMemFree(unsafe.Pointer(s))
			}
			release(c)
		}
	})
	return
}

// consent reads what is set under Settings > Privacy & security > Camera.
func consent(root windows.Handle, of string) string {
	var k windows.Handle
	if windows.RegOpenKeyEx(root, utf16(`SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam`+of), 0, windows.KEY_READ, &k) != nil {
		return "not set"
	}
	defer windows.RegCloseKey(k)
	var b [40]uint16
	n := uint32(len(b) * 2)
	if windows.RegQueryValueEx(k, utf16("Value"), nil, nil, (*byte)(unsafe.Pointer(&b[0])), &n) != nil {
		return "not set"
	}
	return windows.UTF16ToString(b[:])
}

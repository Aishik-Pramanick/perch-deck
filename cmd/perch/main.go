// Perch: shows this PC's stats on a USB-connected Android tablet and runs
// shortcuts from it. Everything listens on 127.0.0.1 only.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	deckAddr     = "127.0.0.1:8777" // reached by the tablet over the USB cable
	settingsAddr = "127.0.0.1:8778" // this PC only, never forwarded to the tablet; also marks that Perch is open

)

// version is shown in settings and decides whether a newly opened copy replaces a running one.
var version = "2.20.1"

func main() {
	background := flag.Bool("background", false, "start without opening the settings page")
	noTray := flag.Bool("no-tray", false, "run without a tray icon")
	service := flag.Bool("service", false, "run as the lock screen service")
	peek := flag.Bool("peek", false, "used by Perch to follow media and notifications")
	watch := flag.Uint("watch", 0, "used by Perch to start again after a crash")
	enter := flag.Bool("enter", false, "used by the service on the sign-in screen")
	install := flag.Bool("install-service", false, "install the lock screen service")
	camera := flag.Bool("add-camera", false, "add the tablet's camera to Windows")
	remove := flag.Bool("remove-service", false, "remove the lock screen service")
	serial := flag.String("serial", "", "tablet for the service")
	adb := flag.String("adb", "", "adb.exe to copy for the service")
	key := flag.String("adbkey", "", "adb key the tablet trusts")
	flag.Parse()
	switch {
	case *service:
		runService()
		return
	case *peek:
		runPeek()
		return
	case *watch != 0:
		openLog(filepath.Join(dataDir(), "log.txt"))
		runWatcher(uint32(*watch), dataDir())
		return
	case *enter:
		os.Exit(enterOnSignIn())
	case *camera:
		if err := installCamera(); err != nil {
			showError("The camera couldn't be added.\n\n" + err.Error())
			os.Exit(1)
		}
		return
	case *install, *remove:
		var err error
		if *install {
			err = installService(svcConfig{Serial: *serial, ADBKey: *key, Hour24: hour24()}, *adb)
		} else {
			err = removeService()
		}
		if err != nil {
			showError("The lock screen setup didn't finish.\n\n" + err.Error())
			os.Exit(1)
		}
		return
	}

	dir := dataDir()
	_ = os.MkdirAll(dir, 0o755)
	openLog(filepath.Join(dir, "log.txt"))
	how := "by hand"
	if *background {
		how = "by Windows"
	}
	log.Printf("Perch %s started %s, %d s after Windows", version, how, upSeconds())

	settingsURL := "http://" + settingsAddr + "/"
	setL, err := net.Listen("tcp", settingsAddr)
	if err != nil {
		running := runningVersion()
		if running == version {
			log.Print("already open")
			if !*background {
				_ = openTarget(settingsURL)
			}
			return
		}
		if running != "" { // another version is open: this one takes its place
			log.Printf("replacing version %s", running)
			stopOther()
			for i := 0; i < 40 && err != nil; i++ {
				time.Sleep(200 * time.Millisecond)
				setL, err = net.Listen("tcp", settingsAddr)
			}
		}
	}
	if err != nil {
		showError("Perch can't start because another program is using port 8778.\n\nClose that program, then open Perch again.")
		return
	}

	if exe, err := os.Executable(); err == nil {
		if next, err := takePlace(exe); err != nil {
			showError("The update couldn't replace the old Perch. Restart the PC and open the update again.\n\n" + err.Error())
			return
		} else if next != "" {
			log.Print("updated Perch.exe")
			setL.Close()
			_ = exec.Command(next).Start()
			return
		}
	}

	noteCrashes(dir)
	startWatcher()
	cfg := loadConfig(filepath.Join(dir, "config.json"))
	app := newApp(cfg)
	app.iconDir = filepath.Join(dir, "icons")
	app.copyDir = filepath.Join(dir, "copies")
	app.stats.rec = newRecorder(filepath.Join(dir, "cpu.txt"))
	app.stats.rec.about = aboutProc
	go app.stats.run()
	go app.followVolume()
	go app.link.run()
	go app.ui.watch()
	go app.watchLook()
	go app.lights.run(func() bool { return app.stats.watchers() > 0 })
	go app.lights.withPartner(func() bool { return app.stats.watchers() > 0 })
	go app.addApps()
	go app.warmIcons()
	go app.followFront()
	go app.watchOpen()
	go app.watchClips()
	app.startStage()
	go app.startEye()
	go app.keepCopies()
	app.island.locked = pcLocked
	go app.followIsland()
	app.boot = fmt.Sprintf("%s, %d s after Windows", how, upSeconds())
	go func() {
		app.keepAutostart()
		if exe, err := os.Executable(); err == nil {
			leaveOldName(exe)
			listInStart(exe)
		}
	}()

	go app.serveDeck()
	go func() { log.Print(newHTTP(app.settingsHandler()).Serve(setL)) }()

	if !*background {
		openTarget(settingsURL)
	}
	if *noTray {
		select {}
	}
	runTray(app, settingsURL)
}

// oldName is what Perch was called up to version 2.12. Its folders keep that name, so nothing has to move.
const oldName = "PC Deck"

// An update arrives as its own file beside the program, because a running program's file can't be
// replaced. Opening it puts it in place of "Perch.exe" and starts that.
const mainName = "Perch.exe"

// isUpdate knows an update by its name. Downloads change it: GitHub makes "Update.Perch.exe" of
// "Update Perch.exe", and a browser adds "(1)" to a second one.
func isUpdate(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "update") && strings.Contains(name, "perch") && strings.HasSuffix(name, ".exe")
}

// takePlace returns the program to start instead of this one, or "" to carry on.
func takePlace(exe string) (string, error) {
	dir, name := filepath.Split(exe)
	if isUpdate(name) {
		home := filepath.Join(dir, mainName)
		return home, copyFile(exe, home)
	}
	if !strings.EqualFold(name, mainName) {
		return "", nil
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		update := filepath.Join(dir, f.Name())
		if !isUpdate(f.Name()) || !sameFile(exe, update) { // an update nobody has opened yet stays
			continue
		}
		go func() { // the update that started this one can still be closing
			for i := 0; i < 20 && os.Remove(update) != nil && exists(update); i++ {
				time.Sleep(500 * time.Millisecond)
			}
		}()
	}
	return "", nil
}

// leaveOldName removes what the program left under its old name, once the new one starts with Windows.
func leaveOldName(exe string) {
	dir, name := filepath.Split(exe)
	old := filepath.Join(dir, oldName+".exe")
	if !strings.EqualFold(name, mainName) || !exists(old) {
		return
	}
	for i := 0; i < 20 && os.Remove(old) != nil && exists(old); i++ { // it can still be closing
		time.Sleep(500 * time.Millisecond)
	}
	dropOldName()
	log.Printf("was called %s before; old program removed: %v", oldName, !exists(old))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func sameFile(a, b string) bool {
	x, err := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err == nil && err2 == nil && bytes.Equal(x, y)
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(to); err == nil && bytes.Equal(old, b) {
		return nil
	}
	for i := 0; ; i++ { // the old program can take a moment to let go of its file
		if err = os.WriteFile(to, b, 0o755); err == nil || i == 30 {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func newHTTP(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
}

// runningVersion asks the Perch that is already open which version it is.
func runningVersion() string {
	c := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := c.Get("http://" + settingsAddr + "/")
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	return res.Header.Get("X-PC-Deck")
}

// stopOther asks the other copy to close. Version 1 can't be asked, so Windows closes that one.
func stopOther() {
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	req, _ := http.NewRequest("POST", "http://"+settingsAddr+"/quit", nil)
	req.Header.Set("X-PC-Deck", "1")
	if res, err := c.Do(req); err == nil {
		res.Body.Close()
		if res.StatusCode == 200 {
			return
		}
	}
	killOther()
}

// openLog keeps earlier starts in the file, and begins a new one when it grows past 200 kB.
func openLog(path string) {
	if st, err := os.Stat(path); err == nil && st.Size() > 200<<10 {
		_ = os.Rename(path, path+".old")
	}
	if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		log.SetOutput(f)
	}
}

func dataDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, oldName)
}

func must(err error, what string) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

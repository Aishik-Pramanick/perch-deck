package main

import (
	"errors"
	"log"
	"os/exec"
	"sync"
	"time"
)

// Google's USB tool, adb. Its licence doesn't allow Perch to bring it along, so Windows' own package manager
// gets it from Google when somebody presses the button.

type toolSetup struct {
	mu   sync.Mutex
	busy bool
	bad  string
}

var toolArgs = []string{"install", "--id", "Google.PlatformTools", "--exact", "--source", "winget",
	"--accept-source-agreements", "--accept-package-agreements", "--disable-interactivity"}

var findWinget = func() string { p, _ := exec.LookPath("winget"); return p }

func (l *Link) toolsState() map[string]any {
	missing := !l.status().ADB
	l.tools.mu.Lock()
	defer l.tools.mu.Unlock()
	return map[string]any{"busy": l.tools.busy, "error": l.tools.bad, "can": missing && findWinget() != ""}
}

// getTools starts the installation and returns at once.
func (l *Link) getTools() error {
	exe := findWinget()
	if exe == "" {
		return errors.New("Windows’ package manager is missing here. Use the steps below.")
	}
	l.tools.mu.Lock()
	defer l.tools.mu.Unlock()
	if l.tools.busy {
		return nil
	}
	l.tools.busy, l.tools.bad = true, ""
	go func() {
		c := exec.Command(exe, toolArgs...)
		hideWindow(c)
		kill := time.AfterFunc(5*time.Minute, func() { _ = c.Process.Kill() })
		out, err := c.CombinedOutput()
		kill.Stop()
		log.Printf("installing the USB tool: %v %s", err, lastLine(string(out)))
		bad := ""
		if findADB() == "" {
			bad = "That didn’t work. Use the steps below, or try again."
		}
		l.tools.mu.Lock()
		l.tools.busy, l.tools.bad = false, bad
		l.tools.mu.Unlock()
	}()
	return nil
}

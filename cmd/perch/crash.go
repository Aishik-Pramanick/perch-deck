package main

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"
)

// When Perch crashes, a second, sleeping copy of it notices, and starts it again. It ends together with
// Perch when somebody closes Perch, or when Windows does.

const (
	crashFile  = "crash.txt"      // of this run; empty while all is well
	crashKept  = "crash-last.txt" // of the last run that crashed
	crashTimes = "crashes.txt"
	mostStarts = 3 // in ten minutes, and then it stays closed
)

// noteCrashes lets Go write down why it crashed, and keeps what an earlier run left.
func noteCrashes(dir string) {
	now, kept := filepath.Join(dir, crashFile), filepath.Join(dir, crashKept)
	if b, _ := os.ReadFile(now); len(bytes.TrimSpace(b)) > 0 {
		log.Printf("the last run crashed: %.300s", strings.SplitN(string(bytes.TrimSpace(b)), "\n", 2)[0])
		_ = os.WriteFile(kept, b[:min(len(b), 32<<10)], 0o600)
	}
	f, err := os.Create(now)
	if err == nil {
		err = debug.SetCrashOutput(f, debug.CrashOptions{})
		_ = f.Close()
	}
	if err != nil {
		log.Printf("crash notes: %v", err)
	}
}

// lastCrash is the beginning of the newest crash, when it is less than a month old.
func lastCrash() string {
	f := filepath.Join(dataDir(), crashKept)
	st, err := os.Stat(f)
	if err != nil || time.Since(st.ModTime()) > 30*24*time.Hour {
		return ""
	}
	b, _ := os.ReadFile(f)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	return st.ModTime().Format("2006-01-02 15:04") + "\n" + strings.Join(lines[:min(len(lines), 25)], "\n")
}

// crashed tells a crash from the other ways to end: 0 is Perch itself or its update, 1 the Task Manager, and
// 0x40010004 Windows signing out. Go's own crashes are 2, and those in Windows' libraries begin at 0xC0000000.
func crashed(code uint32) bool { return code == 2 || code >= 0xC0000000 && code != 0xC000013A }

// mayStart notes this crash and says whether Perch may start once more.
func mayStart(dir string, now time.Time) bool {
	file := filepath.Join(dir, crashTimes)
	b, _ := os.ReadFile(file)
	keep := []string{}
	for _, l := range strings.Fields(string(b)) {
		if t, err := time.Parse(time.RFC3339, l); err == nil && now.Sub(t) < 10*time.Minute && !t.After(now) {
			keep = append(keep, l)
		}
	}
	ok := len(keep) < mostStarts
	keep = append(keep, now.Format(time.RFC3339))
	_ = os.WriteFile(file, []byte(strings.Join(keep, "\n")+"\n"), 0o600)
	return ok
}

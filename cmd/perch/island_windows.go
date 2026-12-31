package main

import (
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var pPlaySound = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")

func chime() {
	const async, alias = 0x1, 0x10000
	_, _, _ = pPlaySound.Call(uintptr(unsafe.Pointer(utf16("SystemExclamation"))), 0, async|alias)
}

// tail keeps the end of what the helper says when it falls over.
type tailWriter struct {
	mu sync.Mutex
	b  []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.b) < 1500 {
		t.b = append(t.b, p...)
	}
	return len(p), nil
}

func startPeek() (io.WriteCloser, io.Reader, func(), error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, nil, err
	}
	c := exec.Command(exe, "-peek")
	hideWindow(c)
	in, err := c.StdinPipe()
	if err != nil {
		return nil, nil, nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, nil, nil, err
	}
	var last tailWriter
	c.Stderr = &last
	if err := c.Start(); err != nil {
		return nil, nil, nil, err
	}
	var once sync.Once
	return in, out, func() {
		once.Do(func() {
			_ = in.Close()
			_ = c.Process.Kill()
			_ = c.Wait()
			last.mu.Lock()
			if s := strings.TrimSpace(string(last.b)); s != "" {
				log.Printf("island: the helper stopped: %.700s", s)
			}
			last.mu.Unlock()
		})
	}, nil
}

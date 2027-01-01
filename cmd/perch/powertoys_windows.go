package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	text16 "unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The names are in the source of PowerToys: PipeNames.cs, CliPipeProtocol.cs and shared_constants.h.
var (
	powerDisplayPipe  = `\\.\pipe\PowerDisplay_Cli_Session_%d`
	powerDisplayEvent = `Local\PowerToysPowerDisplay-SettingsUpdatedEvent-2e4d6f8a-1c3b-5e7f-9a1d-4c6e8f0b2d3e`
	powerDisplayBusy  = make(chan struct{}, 1)
)

// askPowerDisplay sends one line and returns one line, both in UTF-16. It never waits long: a program that hangs
// keeps only the goroutine, and no other question is asked until it has answered.
func askPowerDisplay(line string) (string, error) {
	select {
	case powerDisplayBusy <- struct{}{}:
	default:
		return "", errors.New("still waiting for the last answer")
	}
	type answer struct {
		s   string
		err error
	}
	got := make(chan answer, 1)
	go func() {
		defer func() { <-powerDisplayBusy }()
		s, err := exchange(line)
		got <- answer{s, err}
	}()
	select {
	case a := <-got:
		return a.s, a.err
	case <-time.After(2500 * time.Millisecond):
		return "", errors.New("it took too long")
	}
}

func exchange(line string) (string, error) {
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
		return "", err
	}
	const onlyAsk = 0x00100000 | 0x00010000 // the other side may see who asks, but not act for them
	name := utf16(fmt.Sprintf(powerDisplayPipe, session))
	var h windows.Handle
	for try := 0; ; try++ {
		var err error
		if h, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, onlyAsk, 0); err == nil {
			break
		}
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return "", errNoPartner
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) || try == 20 {
			return "", err
		}
		time.Sleep(25 * time.Millisecond)
	}
	defer windows.CloseHandle(h)
	var out []byte
	for _, u := range text16.Encode([]rune(line + "\n")) {
		out = append(out, byte(u), byte(u>>8))
	}
	for len(out) > 0 {
		var n uint32
		if err := windows.WriteFile(h, out, &n, nil); err != nil {
			return "", err
		}
		out = out[n:]
	}
	var in []uint16
	var left []byte
	buf := make([]byte, 4096)
	for len(in) < 1<<20 {
		var n uint32
		if err := windows.ReadFile(h, buf, &n, nil); err != nil {
			return "", err
		}
		left = append(left, buf[:n]...)
		for ; len(left) > 1; left = left[2:] {
			u := uint16(left[0]) | uint16(left[1])<<8
			if u == '\n' {
				return strings.TrimSuffix(string(text16.Decode(in)), "\r"), nil
			}
			in = append(in, u)
		}
	}
	return "", errors.New("the answer doesn't end")
}

// powerDisplayIDs: it names a monitor by the path of its device, without the class at the end.
func powerDisplayIDs() map[string]string {
	out := map[string]string{}
	eachMonitor(func(gdi string, d displayName, ok bool) {
		if path, _, _ := strings.Cut(windows.UTF16ToString(d.path[:]), "#{"); ok && path != "" {
			out[strings.ToLower(path)] = gdi
		}
	})
	return out
}

func renewPowerDisplay() error {
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, utf16(powerDisplayEvent))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h)
}

func powerDisplaySaved() string {
	dir, _ := os.UserCacheDir()
	i, err := os.Stat(filepath.Join(dir, "Microsoft", "PowerToys", "PowerDisplay", "monitor_state.json"))
	if err != nil {
		return ""
	}
	return i.ModTime().String()
}

func powerDisplayOpen() bool {
	h, _, _ := pFindWin.Call(0, uintptr(unsafe.Pointer(utf16("Power Display"))))
	if h == 0 {
		return false
	}
	r, _, _ := pVisible.Call(h)
	return r != 0
}

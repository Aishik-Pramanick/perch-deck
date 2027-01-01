package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
	text16 "unicode/utf16"

	"golang.org/x/sys/windows"
)

// The pipe and the signal as Power Display makes them: UTF-16 without a mark at the start, one line each way, no
// buffers, and a new pipe for every question.
func TestPowerDisplayPipe(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("only by hand")
	}
	powerDisplayPipe, powerDisplayEvent = `\\.\pipe\PerchTest_%d`, `Local\PerchTest`
	if _, err := askPowerDisplay("x"); !errors.Is(err, errNoPartner) {
		t.Fatal(err)
	}
	if renewPowerDisplay() == nil {
		t.Fatal("nobody waits for this signal")
	}
	var session uint32
	_ = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session)
	hang := make(chan struct{})
	go func() {
		for {
			p, err := windows.CreateNamedPipe(utf16(fmt.Sprintf(powerDisplayPipe, session)), windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE, windows.PIPE_UNLIMITED_INSTANCES, 0, 0, 0, nil)
			if err != nil {
				t.Error(err)
				return
			}
			if err := windows.ConnectNamedPipe(p, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
				t.Error(err)
			}
			var got []uint16
			b := make([]byte, 2)
			for n := uint32(0); ; {
				if err := windows.ReadFile(p, b, &n, nil); err != nil || n != 2 || b[0] == '\n' {
					break
				}
				got = append(got, uint16(b[0])|uint16(b[1])<<8)
			}
			q := string(text16.Decode(got))
			if q == "hang" {
				<-hang
			}
			var out []byte
			for _, u := range text16.Encode([]rune("[" + q + "] 53% ü 😀 " + strings.Repeat("long ", 3000) + "end\r\n")) {
				out = append(out, byte(u), byte(u>>8))
			}
			for n := uint32(0); len(out) > 0; out = out[n:] {
				if windows.WriteFile(p, out[:min(len(out), 1023)], &n, nil) != nil { // also in the middle of a letter
					break
				}
			}
			_ = windows.FlushFileBuffers(p)
			_ = windows.CloseHandle(p)
		}
	}()
	time.Sleep(200 * time.Millisecond)
	for i := range 20 {
		q := fmt.Sprintf(`{"n":%d,"id":"\\?\DISPLAY#DEL&A"}`, i)
		s, err := askPowerDisplay(q)
		if err != nil || !strings.HasPrefix(s, "["+q+"] 53% ü 😀 long") || !strings.HasSuffix(s, "long end") {
			t.Fatal(i, err, len(s))
		}
		time.Sleep(3 * time.Millisecond)
	}
	at := time.Now()
	if _, err := askPowerDisplay("hang"); err == nil || time.Since(at) > 3*time.Second {
		t.Fatal(err, time.Since(at))
	}
	at = time.Now()
	if _, err := askPowerDisplay("x"); err == nil || time.Since(at) > 100*time.Millisecond {
		t.Fatal(err, time.Since(at))
	}
	close(hang)
	time.Sleep(200 * time.Millisecond)
	if _, err := askPowerDisplay("x"); err != nil {
		t.Fatal(err)
	}
	e, err := windows.CreateEvent(nil, 0, 0, utf16(powerDisplayEvent))
	if err != nil {
		t.Fatal(err)
	}
	if err := renewPowerDisplay(); err != nil {
		t.Fatal(err)
	}
	if r, _ := windows.WaitForSingleObject(e, 500); r != windows.WAIT_OBJECT_0 {
		t.Fatal("no signal")
	}
	t.Log("names", monitorNames(), "ids", powerDisplayIDs(), "open", powerDisplayOpen(), "saved", powerDisplaySaved() != "")
}

//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The app on the tablet talks to this address without a browser in between.
func TestTouchLine(t *testing.T) {
	note, lock := filepath.Join(t.TempDir(), "log"), filepath.Join(t.TempDir(), "lock")
	t.Setenv("DEMO_PEN", note)
	t.Setenv("DEMO_LOCK", lock)
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "config.json")))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: a.deckHandler()}
	go srv.Serve(l)
	defer srv.Close()
	call := func(head string) (net.Conn, *bufio.Reader, string) {
		t.Helper()
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.WriteString(c, "GET /touches HTTP/1.1\r\nHost: localhost:8777\r\n"+head+"\r\n")
		r := bufio.NewReader(c)
		first, _ := r.ReadString('\n')
		for line := "x"; strings.TrimSpace(line) != "" && err == nil; {
			line, err = r.ReadString('\n')
		}
		return c, r, first
	}
	c, _, first := call("")
	c.Close()
	if !strings.Contains(first, "403") {
		t.Fatal("anyone may touch:", first)
	}
	c, r, first := call("X-PC-Deck: 1\r\n")
	if !strings.Contains(first, "101") {
		t.Fatal(first)
	}
	send := func(v ...any) {
		var b bytes.Buffer
		for _, x := range v {
			_ = binary.Write(&b, binary.BigEndian, x)
		}
		_, _ = c.Write(b.Bytes())
	}
	shape := `{"w":1248,"h":696,"left":[0,592,624,104],"right":[624,592,624,104]}`
	send(uint8('S'), float32(211), uint16(len(shape)), []byte(shape))
	touch := func(ms uint32, xy ...float32) {
		v := []any{uint8('T'), uint8(len(xy) / 2), uint8(0), uint16(1), ms}
		for i := 0; i < len(xy); i += 2 {
			v = append(v, uint8(i/2), xy[i], xy[i+1], float32(.3), float32(50))
		}
		send(v...)
	}
	kinds := func() string {
		s := ""
		for {
			_ = c.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
			k, err := r.ReadByte()
			if err != nil {
				return s
			}
			n, _ := r.ReadByte()
			if k == 'P' {
				send(uint8('P'), n)
			}
			if n > 0 {
				s += string(k)
			}
		}
	}
	touch(1000, 100, 640) // on the left button
	time.Sleep(30 * time.Millisecond)
	touch(1100)
	if k := kinds(); k != "PB" {
		t.Error("the tablet heard", k)
	}
	touch(3000, 300, 300)
	touch(3090)
	if k := kinds(); strings.Contains(k, "B") {
		t.Error("a tap: the tablet heard", k)
	}
	touch(4000, 100, 640)
	time.Sleep(50 * time.Millisecond)
	c.Close() // the cable is pulled while the button is down
	time.Sleep(200 * time.Millisecond)
	b, _ := os.ReadFile(note)
	if got := strings.Join(strings.Fields(string(b)), " "); got != "button 0x2 button 0x4 button 0x2 button 0x4 button 0x2 button 0x4" {
		t.Error(got)
	}
	_ = os.WriteFile(lock, []byte("locked"), 0o600)
	time.Sleep(50 * time.Millisecond)
	if pcLocked() {
		if c, _, first := call("X-PC-Deck: 1\r\n"); !strings.Contains(first, "423") {
			c.Close()
			t.Error("while the PC is locked:", first)
		}
	}
}

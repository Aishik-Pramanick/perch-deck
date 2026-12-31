package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTurningOffWithThePC(t *testing.T) {
	f := newFront()
	f.back = "127.0.0.1:1"
	f.session, f.clock = func() string { return "signin" }, func() (string, string, string) { return "", "", "" }
	did := ""
	f.power = func(s string) error { did = s; return nil }
	f.step()
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	call := func(method, path string) int {
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader("{}"))
		r.Host = "localhost:8777"
		r.Header.Set("X-PC-Deck", "1")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	r, _ := http.NewRequest("GET", srv.URL+"/lock/events", nil)
	r.Host = "localhost:8777"
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	news := make(chan string, 9)
	go func() {
		s := bufio.NewScanner(res.Body)
		for s.Scan() {
			var l LockState
			if json.Unmarshal([]byte(strings.TrimPrefix(s.Text(), "data: ")), &l) == nil {
				news <- l.State
			}
		}
	}()
	next := func() string {
		select {
		case s := <-news:
			return s
		case <-time.After(2 * time.Second):
			return "nothing"
		}
	}
	if s := next(); s != "signin" {
		t.Fatal(s)
	}
	if c := call("POST", "/lock/off"); c != 200 {
		t.Fatal(c)
	}
	if s := next(); s != "off" {
		t.Fatal("the page doesn't hear it: ", s)
	}
	f.step() // it stays off, whatever Windows says while it closes down
	if f.state().State != "off" || f.unlock("1234") == nil {
		t.Fatal(f.state())
	}
	f.goBright()
	if s := next(); s != "signin" {
		t.Fatal("after waking up: ", s)
	}
	f.goDark(10*time.Millisecond, "test")
	time.Sleep(20 * time.Millisecond)
	if f.step(); f.state().State != "signin" {
		t.Fatal("a shutdown that was called off keeps it dark")
	}
	if call("POST", "/lock/power/sleep"); did != "sleep" || f.state().State == "off" {
		t.Fatal(did, f.state())
	}
	if call("POST", "/lock/power/shutdown"); did != "shutdown" || f.state().State != "off" {
		t.Fatal(did, f.state())
	}
}

// The USB link, with a stand-in for adb that writes down what it is told.
func TestLinkOpensTheDeckUntilItShows(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	dir := t.TempDir()
	said := filepath.Join(dir, "said")
	adb := filepath.Join(dir, "adb")
	script := "#!/bin/sh\necho \"$*\" >> " + said + "\ncase \"$*\" in *dumpsys\\ package*) echo versionCode=99;; *set-active-admin*) echo Success;; *get*stay_on*) echo 7;; esac\n"
	if err := os.WriteFile(adb, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := adbOnly
	adbOnly = adb
	defer func() { adbOnly = old }()
	var here atomic.Bool
	here.Store(true)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				n := make([]byte, 4)
				if _, err := io.ReadFull(c, n); err != nil {
					return
				}
				var size int
				_, _ = fmt.Sscanf(string(n), "%04x", &size)
				b := make([]byte, size)
				_, _ = io.ReadFull(c, b)
				s := ""
				if here.Load() {
					s = "T1 device usb:1 model:Tab\n"
				}
				_, _ = fmt.Fprintf(c, "OKAY%04x%s", len(s), s)
			}()
		}
	}()
	l := newLink(&Store{c: Config{Tablet: "T1"}})
	l.addr = ln.Addr().String()
	var seen atomic.Int32
	l.watching = func() int { return int(seen.Load()) }
	go l.run()
	count := func(what string) int { b, _ := os.ReadFile(said); return strings.Count(string(b), what) }
	wait := func(what string, n int, limit time.Duration) {
		t.Helper()
		for end := time.Now().Add(limit); count(what) < n; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				b, _ := os.ReadFile(said)
				t.Fatalf("%q came %d times, not %d:\n%s", what, count(what), n, b)
			}
		}
	}
	wait("am start", 1, 3*time.Second)
	wait("set-active-admin local.pcdeck.tablet/.Admin", 1, 8*time.Second)
	wait("stay_on_while_plugged_in 0", 1, 3*time.Second)
	wait("am start", 2, 12*time.Second) // nothing shows yet
	wait("am force-stop local.pcdeck.tablet", 1, 12*time.Second)
	wait("am start", 3, 3*time.Second)
	seen.Store(1)
	time.Sleep(9 * time.Second)
	if n := count("am start"); n != 3 {
		t.Fatalf("opened %d times although it shows", n)
	}
	l.screen(false)
	wait("keyevent 223", 1, time.Second)
	l.again() // the PC slept
	wait("am start", 4, 6*time.Second)
	if n := count("set-active-admin"); n != 1 {
		t.Fatal(n)
	}
}

func TestTheDeckHearsThatThePCGoesOff(t *testing.T) {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	srv := httptest.NewServer(a.deckHandler())
	t.Cleanup(srv.Close) // after the listeners, which are closed first
	listen := func() chan string {
		r, _ := http.NewRequest("GET", srv.URL+"/events", nil)
		r.Host = "localhost:8777"
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		out := make(chan string, 50)
		go func() {
			for s := bufio.NewScanner(res.Body); s.Scan(); {
				if strings.HasPrefix(s.Text(), "event: off") {
					out <- s.Text()
				}
			}
		}()
		time.Sleep(100 * time.Millisecond)
		return out
	}
	one := listen()
	for range 2 { // the second evening works like the first
		a.tabletOff(false)
		select {
		case <-one:
		case <-time.After(time.Second):
			t.Fatal("it doesn't hear it")
		}
	}
	select {
	case <-listen(): // the page that loads the next morning
		t.Fatal("yesterday's news")
	case <-time.After(200 * time.Millisecond):
	}
}

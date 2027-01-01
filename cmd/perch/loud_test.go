//go:build !windows

package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What Windows reports reaches the tablet at once, in order, and with our own mute taken out.
func TestVolumeAtOnce(t *testing.T) {
	a := newApp(loadConfig(filepath.Join(t.TempDir(), "c.json")))
	srv := httptest.NewServer(http.HandlerFunc(a.events))
	defer srv.Close()
	go a.followVolume()
	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	type news struct {
		Level int
		Muted bool
		N     uint32
	}
	got := make(chan news, 100)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for volume := false; sc.Scan(); {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok && volume {
				var n news
				_ = json.Unmarshal([]byte(data), &n)
				got <- n
			}
			volume = sc.Text() == "event: volume"
		}
	}()
	until(t, "a listener", func() bool { a.loud.feed.mu.Lock(); defer a.loud.feed.mu.Unlock(); return len(a.loud.feed.subs) == 1 })
	next := func() news {
		t.Helper()
		select {
		case n := <-got:
			return n
		case <-time.After(500 * time.Millisecond):
			t.Fatal("nothing came")
		}
		return news{}
	}
	a.loud.came(48, false)
	if n := next(); n != (news{48, false, 1}) {
		t.Fatal(n)
	}
	// A key that is held: some steps may be left out, but never the last one.
	for v := 50; v <= 100; v++ {
		a.loud.came(v, false)
	}
	for n := next(); n.Level != 100; n = next() {
	}
	if a.stats.changes() != 52 {
		t.Fatal(a.stats.changes())
	}
	a.stage.mu.Lock()
	a.stage.carrier = mutedSpeaker
	a.stage.mu.Unlock()
	if a.loud.came(30, true); next().Muted {
		t.Fatal("the volume card shows our own mute")
	}
}

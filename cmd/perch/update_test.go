package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The program clears away the update it came from, but not one that still waits to be opened.
func TestUpdateFile(t *testing.T) {
	for _, c := range []struct {
		update string
		stays  bool
	}{{"new", true}, {"old", false}} {
		dir := t.TempDir()
		exe, update := filepath.Join(dir, mainName), filepath.Join(dir, updateName)
		_ = os.WriteFile(exe, []byte("old"), 0o755)
		_ = os.WriteFile(update, []byte(c.update), 0o755)
		if next, err := takePlace(exe); next != "" || err != nil {
			t.Fatal(next, err)
		}
		time.Sleep(300 * time.Millisecond)
		if exists(update) != c.stays {
			t.Fatalf("update %q: still there %v, want %v", c.update, !c.stays, c.stays)
		}
	}
}

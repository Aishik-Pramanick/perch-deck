package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestShortcut(t *testing.T) {
	dir := t.TempDir()
	exe, moved := filepath.Join(dir, "Ünal's deck", mainName), filepath.Join(dir, "other", mainName)
	for _, p := range []string{exe, moved} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("x"), 0o755)
	}
	l := filepath.Join(dir, "Perch.lnk")
	if got := linkOpens(l); got != "" {
		t.Fatalf("no shortcut yet, but it opens %q", got)
	}
	for _, p := range []string{exe, moved} {
		if err := writeLink(l, p); err != nil {
			t.Fatal(err)
		}
		if got := linkOpens(l); got != p {
			t.Fatalf("opens %q, want %q", got, p)
		}
	}
	_ = os.WriteFile(l, []byte("broken"), 0o644)
	if got := linkOpens(l); got != "" {
		t.Fatalf("a broken shortcut opens %q", got)
	}
}

// Perch adds itself once, leaves its entry alone after that, and never adds a copy with another name.
func TestListed(t *testing.T) {
	if os.Getenv("ON_WINDOWS") == "" {
		t.Skip("changes the Start menu")
	}
	l := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Perch.lnk`)
	_ = os.Remove(l)
	defer os.Remove(l)
	dir := t.TempDir()
	exe := filepath.Join(dir, mainName)
	_ = os.WriteFile(exe, []byte("x"), 0o755)
	listInStart(filepath.Join(dir, "Update Perch.exe"))
	if exists(l) {
		t.Fatal("the update file listed itself")
	}
	listInStart(exe)
	if got := linkOpens(l); got != exe {
		t.Fatalf("opens %q", got)
	}
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(l, old, old)
	listInStart(exe)
	if st, err := os.Stat(l); err != nil || time.Since(st.ModTime()) < 50*time.Minute {
		t.Fatalf("written again without need: %v", err)
	}
}

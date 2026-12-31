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
		name, update string
		stays        bool
	}{
		{"Update Perch.exe", "new", true},
		{"Update Perch.exe", "old", false},
		{"Update.Perch.exe", "new", true},
		{"Update.Perch.exe", "old", false},
	} {
		dir := t.TempDir()
		exe, update := filepath.Join(dir, mainName), filepath.Join(dir, c.name)
		_ = os.WriteFile(exe, []byte("old"), 0o755)
		_ = os.WriteFile(update, []byte(c.update), 0o755)
		if next, err := takePlace(exe); next != "" || err != nil {
			t.Fatal(next, err)
		}
		time.Sleep(300 * time.Millisecond)
		if exists(update) != c.stays {
			t.Fatalf("%s %q: still there %v, want %v", c.name, c.update, !c.stays, c.stays)
		}
	}
}

// An update has to take the program's place under any name that a download gives it.
func TestUpdateNames(t *testing.T) {
	for _, name := range []string{"Update Perch.exe", "Update.Perch.exe", "update-perch.exe", "Update.Perch (1).exe"} {
		dir := t.TempDir()
		exe, update := filepath.Join(dir, mainName), filepath.Join(dir, name)
		_ = os.WriteFile(exe, []byte("old"), 0o755)
		_ = os.WriteFile(update, []byte("new"), 0o755)
		if next, err := takePlace(update); next != exe || err != nil {
			t.Fatalf("%s: starts %q, %v", name, next, err)
		}
		if b, _ := os.ReadFile(exe); string(b) != "new" {
			t.Fatalf("%s didn't replace the program", name)
		}
	}
	for _, name := range []string{mainName, "Perch (1).exe", "Update.exe", "Update Perch.zip"} {
		if isUpdate(name) {
			t.Fatalf("%s is not an update", name)
		}
	}
}

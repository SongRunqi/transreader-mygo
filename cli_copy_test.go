package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestReplaceCopy swaps a copy of the program in for an old one and leaves
// nothing beside it.
func TestReplaceCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "new")
	dest := filepath.Join(dir, "transreader.exe")
	if err := os.WriteFile(src, []byte("new build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("old build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceCopy(src, dest); err != nil {
		t.Fatalf("replaceCopy: %v", err)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, []byte("new build")) {
		t.Fatalf("dest holds %q", got)
	}
	for _, left := range []string{dest + ".new", dest + ".old"} {
		if fileExists(left) {
			t.Errorf("%s left behind", filepath.Base(left))
		}
	}
	// With nothing there yet it is a plain copy.
	fresh := filepath.Join(dir, "fresh.exe")
	if err := replaceCopy(src, fresh); err != nil || !fileExists(fresh) {
		t.Fatalf("replaceCopy to a new path: %v", err)
	}
}

// TestOurProgram tells a build of this app from another file: the test
// binary is built from this module.
func TestOurProgram(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	if !ourProgram(exe) {
		t.Errorf("the test binary does not count as this app (module %q)", ownModule())
	}
	other := filepath.Join(t.TempDir(), "transreader.exe")
	if err := os.WriteFile(other, []byte("not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ourProgram(other) {
		t.Error("a file that is no program counts as this app")
	}
}

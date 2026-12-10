package main

import (
	"os"
	"path/filepath"
	"testing"
)

// spot mods check warns that stdin is not read for a pipe and for a file
// redirected in, not for /dev/null or an empty file.
func TestGivenInput(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	full := filepath.Join(t.TempDir(), "full")
	empty := filepath.Join(t.TempDir(), "empty")
	os.WriteFile(full, []byte("tcp LISTEN\n"), 0o600)
	os.WriteFile(empty, nil, 0o600)
	for name, want := range map[string]bool{full: true, empty: false, os.DevNull: false} {
		st, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if givenInput(st) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
	if st, err := r.Stat(); err != nil || !givenInput(st) {
		t.Errorf("a pipe: %v", err)
	}
}

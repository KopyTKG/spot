package ui

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestFileText(t *testing.T) {
	dir := t.TempDir()
	at := func(name, content string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(content), 0o600)
		return p
	}
	if s, ok := fileText(at("a", "one\ntwo\n")); !ok || s != "one\ntwo" {
		t.Errorf("%q %v", s, ok)
	}
	if _, ok := fileText(at("bin", "a\x00b")); ok {
		t.Error("a binary file was shown")
	}
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := fileText(pipe); ok {
		t.Error("a pipe was read")
	}
}

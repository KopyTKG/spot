package sandbox

import (
	"slices"
	"testing"
)

// A program spot starts outside the sandbox finds others in system folders
// only: every PATH it was given is replaced (#36).
func TestSystemEnv(t *testing.T) {
	got := SystemEnv([]string{"HOME=/home/u", "PATH=/home/u/.local/bin:/usr/bin", "A=1", "PATH=/home/u/bin"})
	want := []string{"HOME=/home/u", "A=1", "PATH=" + SystemPATH}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

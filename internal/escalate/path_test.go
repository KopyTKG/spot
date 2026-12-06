package escalate

import (
	"slices"
	"strings"
	"testing"
)

// Whatever escalator is installed, an old one too, gets root's PATH: never
// the daemon's, which leads to folders you can write.
func TestEnvironSetsRootPATH(t *testing.T) {
	got := Environ([]string{"HOME=/h", "PATH=/h/.local/bin:/usr/bin", "XDG_RUNTIME_DIR=/run/user/1", "PATH=/h/again"})
	paths := 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "PATH=") {
			paths++
		}
	}
	if paths != 1 || !slices.Contains(got, "PATH="+RootPATH) || !slices.Contains(got, "HOME=/h") || !slices.Contains(got, "XDG_RUNTIME_DIR=/run/user/1") {
		t.Errorf("%q", got)
	}
	if got := Environ(nil); !slices.Equal(got, []string{"PATH=" + RootPATH}) {
		t.Errorf("without one: %q", got)
	}
}

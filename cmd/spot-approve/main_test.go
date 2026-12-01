package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestWhoTheWriterActsFor(t *testing.T) {
	if uid, err := loginUser("1000\n"); err != nil || uid != 1000 {
		t.Error(uid, err)
	}
	for _, bad := range []string{"", "4294967295", "0", "-1", "1000 1001", "kopy", "99999999999"} {
		if uid, err := loginUser(bad); err == nil {
			t.Errorf("%q: acted for %d", bad, uid)
		}
	}
}

// The writer is small: nothing that draws, talks to a daemon or starts things.
func TestTheWriterLinksNoMoreThanItNeeds(t *testing.T) {
	c := exec.Command("go", "list", "-deps", ".")
	c.Env = append(c.Environ(), "CGO_ENABLED=0")
	out, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"approval": true, "mod": true, "modperm": true, "modsconf": true, "rootonly": true, "sandbox": true, "scan": true}
	for _, p := range strings.Fields(string(out)) {
		if rest, ok := strings.CutPrefix(p, "gitlab.com/KopyTKG/spot/internal/"); ok && !allowed[rest] {
			t.Errorf("the writer links %s", rest)
		}
		if p == "os/exec" {
			t.Errorf("the writer links %s", p)
		}
	}
}

package theme

import (
	"strings"
	"testing"
)

func TestShippedThemes(t *testing.T) {
	var names []string
	for _, th := range All() {
		names = append(names, th.Name)
		if !strings.Contains(th.CSS(), "@define-color accent "+th.Colors["accent"]) || th.Description == "" {
			t.Error(th.Name, "is not whole")
		}
	}
	if got := strings.Join(names, " "); got != "block ember glacier graphite paper phosphor redline" {
		t.Fatal(got)
	}
}

func TestUse(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if Current() != None {
		t.Fatal(Current())
	}
	if err := Use("paper"); err != nil || Current() != "paper" {
		t.Fatal(err, Current())
	}
	for _, bad := range []string{"", "nothing", "../paper", "themes/paper"} {
		if err := Use(bad); err == nil || Current() != "paper" {
			t.Error(bad, "was taken")
		}
	}
	if err := Use(None); err != nil || Current() != None || Use(None) != nil {
		t.Fatal(err, Current())
	}
}

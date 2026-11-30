package launcher

import (
	"os/exec"
	"testing"
)

// Several rows reach a command as one word each, whatever they hold.
func TestExpandChosen(t *testing.T) {
	rows := []sourceRow{{Value: "standard a", Label: "A"}, {Value: "$(id); 'x'", Label: "B b"}}
	cmd, values, labels := ExpandChosen(`printf '[%s]' {value}`, rows, "q")
	out, err := exec.Command("sh", "-c", cmd).Output()
	if err != nil || string(out) != "[standard a][$(id); 'x']" {
		t.Errorf("%q %v", out, err)
	}
	if values != "standard a\n$(id); 'x'" || labels != "A\nB b" {
		t.Errorf("%q %q", values, labels)
	}
	if one, _, _ := ExpandChosen("x {value}", rows[:1], ""); one != "x "+ShellQuote("standard a") {
		t.Errorf("one row is as before: %q", one)
	}
}

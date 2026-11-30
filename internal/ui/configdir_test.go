package ui

import (
	"os/exec"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// A terminal may not pass its caller's environment on: the folder is set inside.
func TestTerminalGetsTheConfigDir(t *testing.T) {
	cfg := &config.Config{Menu: &config.MenuConfig{Terminal: "env -i PATH=/usr/bin:/bin"}}
	cmd, _ := menuCommand(cfg, "", menuRow{entry: config.Entry{Terminal: `printf %s "$SPOT_CONFIG_DIR"`}},
		[]string{"SPOT_CONFIG_DIR=/a b/it's here"}, nil)
	out, err := exec.Command("sh", "-c", cmd).Output()
	if err != nil || strings.TrimSpace(string(out)) != "/a b/it's here" {
		t.Errorf("%q %v from %s", out, err, cmd)
	}
}

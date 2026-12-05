package commands

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/shell"
	"gitlab.com/KopyTKG/spot/internal/wrap"
)

// What approval shows as a plain program, the check before a command takes
// as that same program and checks: else a line listed as covered could run
// unchecked (#56, #57).
func TestApprovalAndTheCheckAgreeOnTheProgram(t *testing.T) {
	lines := []string{
		"arch-display", "  hyprshot -m region", "/usr/bin/foo --x", "~/.config/spot/qr.sh", "$SPOT_CONFIG_DIR/quick.sh state x",
		"${SPOT_CONFIG_DIR}/quick.sh", "$HOME/bin/x", "${HOME}/bin/x", `"$SPOT_CONFIG_DIR/quick.sh" state wifi`, `"$HOME/my scripts/x"`,
		`'/opt/my tool/run' -v`, "tool>out", "tool<in", "tool)", "a+b", "x,y", "user@host", "50%", "a:b",
	}
	// And everything the configs of a real setup run, where there is one.
	if b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "Projects/hypr-setup/spot-config/arch-menu.toml")); err == nil {
		cs, _ := FromFile("spot-config/arch-menu.toml", b)
		for _, c := range cs {
			lines = append(lines, c.Line)
		}
	}
	// The same behind the wrappers spot follows (#65), one or more deep.
	wrappers := []string{"uwsm-app -- ", "uwsm-app -s b -t scope -- ", "setsid -f ", "setsid -fw -- ", "systemd-run --user --scope -q -- ",
		"systemd-run --user -p Type=exec -u x ", "env ", "env -i ", "env A=1 B= ", "xdg-terminal-exec ", "xdg-terminal-exec -- "}
	for _, l := range append([]string(nil), lines...) {
		for _, w := range wrappers {
			lines = append(lines, w+l, "uwsm-app -- "+w+l, w+"setsid -f "+w+l)
		}
	}
	parts := []string{"a", "tool", "/bin/x", "~/", "$HOME/", "$SPOT_CONFIG_DIR/", `"`, "'", " ", "\t", ";", "|", "&", "$(", ")", "`", "\\", "=", "*", "{", "}", "#", "!", "\n", "x y", "${HOME}/", "-", ".", "/",
		"uwsm-app ", "setsid ", "systemd-run ", "env ", "xdg-terminal-exec ", "-- ", "-f ", "--user ", "-p ", "Type=exec ", "A=1 ", "-i ", "-s "}
	for i := range 300000 {
		r := rand.New(rand.NewSource(int64(i)))
		var b strings.Builder
		for range 1 + r.Intn(6) {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		lines = append(lines, b.String())
	}
	wrapped := 0
	for _, line := range lines {
		word, ok := FirstWord(line)
		if !ok {
			continue
		}
		if ws, _, _ := wrap.Unwrap(line); len(ws) > 0 {
			wrapped++
		}
		got, sok := shell.FirstWord(line)
		if !sok || got != word {
			t.Errorf("%q: approval shows %q as the program, the check takes %q (%v)", line, word, got, sok)
		}
	}
	if wrapped < 100 {
		t.Errorf("only %d lines followed through a wrapper", wrapped)
	}
}

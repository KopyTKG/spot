package commands

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/shell"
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
	parts := []string{"a", "tool", "/bin/x", "~/", "$HOME/", "$SPOT_CONFIG_DIR/", `"`, "'", " ", "\t", ";", "|", "&", "$(", ")", "`", "\\", "=", "*", "{", "}", "#", "!", "\n", "x y", "${HOME}/", "-", ".", "/"}
	for i := range 200000 {
		r := rand.New(rand.NewSource(int64(i)))
		var b strings.Builder
		for range 1 + r.Intn(6) {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		lines = append(lines, b.String())
	}
	for _, line := range lines {
		word, ok := FirstWord(line)
		if !ok {
			continue
		}
		got, sok := shell.FirstWord(line)
		if !sok || got != word {
			t.Errorf("%q: approval shows %q as the program, the check takes %q (%v)", line, word, got, sok)
		}
	}
}

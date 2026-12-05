package ui

import (
	"strings"
	"testing"

	_ "gitlab.com/KopyTKG/spot/internal/action/root"
	"gitlab.com/KopyTKG/spot/internal/config"
)

// Where the menus are shown, a config's actions are checked when it opens,
// with what is registered: one that is not there does not open.
func TestConfigsAreCheckedForActionsHere(t *testing.T) {
	_, err := config.ParseConfig([]byte("[[page.main.entry]]\nlabel = \"x\"\naction = { do = \"nokind.nothing\" }\n"), func(string) (string, bool) { return "", false })
	if err == nil || !strings.Contains(err.Error(), `no action "nokind.nothing"`) {
		t.Errorf("%v", err)
	}
}

// A config runs its commands itself: root.run is for mods, and a config that
// names it does not open, saying so (#37).
func TestAConfigCannotNameARootCommand(t *testing.T) {
	_, err := config.ParseConfig([]byte("[[page.main.entry]]\nlabel = \"x\"\naction = { do = \"root.run\", name = \"delete\", port = 22 }\n"), func(string) (string, bool) { return "", false })
	if err == nil || !strings.Contains(err.Error(), "root.run: it is for mods: a menu entry runs its command itself") {
		t.Errorf("%v", err)
	}
}

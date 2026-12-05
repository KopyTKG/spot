package ui

import (
	"strings"
	"testing"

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

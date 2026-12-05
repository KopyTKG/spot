package main

import (
	"testing"

	"gitlab.com/KopyTKG/spot/internal/notify"
)

// A dialog that did not open is notified of only where stderr is not seen.
func TestReportNotifiesOnlyWhereStderrIsNotSeen(t *testing.T) {
	oldSeen, oldNotify := stderrSeen, notifyFailure
	t.Cleanup(func() { stderrSeen, notifyFailure = oldSeen, oldNotify })
	var got []string
	notifyFailure = func(_ notify.Command, title, _ string) { got = append(got, title) }

	stderrSeen = func() bool { return true }
	report("/x/menu.toml", "broken")
	if len(got) != 0 {
		t.Errorf("notified at a terminal: %q", got)
	}
	stderrSeen = func() bool { return false }
	report("/x/menu.toml", "broken")
	if len(got) != 1 || got[0] != "spot: menu.toml did not open" {
		t.Errorf("%q", got)
	}
}

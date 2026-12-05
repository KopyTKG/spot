package main

import (
	"testing"

	"gitlab.com/KopyTKG/spot/internal/notify"
	"gitlab.com/KopyTKG/spot/internal/protocol"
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

	// A daemon that stopped while the dialog was open is said as that.
	got = nil
	reportResponse("/x/menu.toml", protocol.Response{Code: protocol.ExitError, DaemonStopped: true, Stderr: "spot: the daemon stopped\n"})
	reportResponse("/x/menu.toml", protocol.Response{Code: protocol.ExitError, Fault: true, Stderr: "spot: broken\n"})
	reportResponse("/x/menu.toml", protocol.Response{Code: 1})
	if len(got) != 2 || got[0] != "spot: the daemon stopped while menu.toml was open" || got[1] != "spot: menu.toml did not open" {
		t.Errorf("%q", got)
	}
}

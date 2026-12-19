//go:build gui

package ui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func meterShown(d *dialog) (text, level string) {
	row := gtk.BaseWidget(widgetByClass(d.root, "spot-meter-row"))
	for _, l := range []string{"warn", "crit"} {
		if row.HasCSSClass("spot-meter-" + l) {
			level += l
		}
	}
	return widgetByClass(d.root, "spot-meter-text").(*gtk.Label).Text(), level
}

// A meter with refresh is read again while the dialog is open, and its row is
// marked past a limit. A reading that fails shows no old number and is said;
// the next that works takes the words away.
func TestAMeterIsReadAgainAndMarked(t *testing.T) {
	file := filepath.Join(t.TempDir(), "n")
	put(t, file, "50")
	d, _ := jobDialog(t, "[[items]]\ntype='meter'\nstate='cat "+file+"'\nrefresh=500\nwarn_below=30\ncrit_below=10\nwarn_above=90\n", nil)
	for _, step := range [][3]string{{"50", "50", ""}, {"30", "30", ""}, {"29", "29", "warn"}, {"3", "3", "crit"}, {"95", "95", "warn"}, {"what", "…", ""}, {"60", "60", ""}} {
		put(t, file, step[0])
		waitFor(t, "the meter to show "+step[1], func() bool { text, _ := meterShown(d); return text == step[1] })
		if _, level := meterShown(d); level != step[2] {
			t.Errorf("%s: marked %q, want %q", step[0], level, step[2])
		}
		if said := errorShown(d); (said != "") != (step[0] == "what") {
			t.Errorf("%s: said %q", step[0], said)
		}
	}
}

// A command slower than refresh still gets to show what it read.
func TestASlowReadingIsNotOvertaken(t *testing.T) {
	d, _ := jobDialog(t, "[[items]]\ntype='meter'\nstate='sleep 1.2; echo 42'\nrefresh=500\n", nil)
	waitFor(t, "the number", func() bool { text, _ := meterShown(d); return text == "42" })
}

// refresh moves a control nobody touched, but not one whose value was picked
// for the submit.
func TestRefreshLeavesWhatWasPicked(t *testing.T) {
	file := filepath.Join(t.TempDir(), "v")
	put(t, file, "a")
	d, _ := jobDialog(t, "[[items]]\ntype='segmented'\nid='s'\noptions=['a','b','c']\nstate='cat "+file+"'\nrefresh=500\n[submit]\nstdout='{s}'\n", nil)
	on := func() string {
		for _, w := range allByClass(d.root, "spot-segment") {
			if b := w.(*gtk.ToggleButton); b.Active() {
				return b.Label()
			}
		}
		return ""
	}
	waitFor(t, "a", func() bool { return on() == "a" })
	put(t, file, "b")
	waitFor(t, "b, chosen elsewhere", func() bool { return on() == "b" })
	allByClass(d.root, "spot-segment")[2].(*gtk.ToggleButton).SetActive(true)
	for end := time.Now().Add(1300 * time.Millisecond); time.Now().Before(end); {
		settleLoop()
	}
	if on() != "c" {
		t.Errorf("what was picked went back to %q", on())
	}
}

// A control and a meter of a mod's value follow it, without refresh.
func TestAControlFollowsItsModAsItChanges(t *testing.T) {
	m := &watchMods{updates: make(chan config.ModUpdate, 1), stopped: make(chan struct{})}
	m.values = map[string]string{"bat.level": "80"}
	d, _ := jobDialog(t, "[[items]]\ntype='meter'\nfrom='bat.level'\nwarn_below=20\n", m)
	shows := func(want, marked string) func() bool {
		return func() bool { text, level := meterShown(d); return text == want && level == marked }
	}
	waitFor(t, "80", shows("80", ""))
	m.updates <- config.ModUpdate{Result: json.RawMessage("15")}
	waitFor(t, "15", shows("15", "warn"))
	m.updates <- config.ModUpdate{Result: json.RawMessage("15"), Warning: "it is an old one"}
	waitFor(t, "no old number", shows("…", ""))
	if !strings.Contains(errorShown(d), "old one") {
		t.Errorf("said %q", errorShown(d))
	}
	m.updates <- config.ModUpdate{Result: json.RawMessage("16")}
	waitFor(t, "16", shows("16", "warn"))
	if errorShown(d) != "" {
		t.Errorf("still said %q", errorShown(d))
	}
	d.release()
	select {
	case <-m.stopped:
	case <-time.After(2 * time.Second):
		t.Error("the watch did not end with the dialog")
	}
}

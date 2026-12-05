package approval

import (
	"slices"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/mod"
)

// What can hide notifications, spot's own among them, is said at review;
// audio and brightness are not dangerous (#67).
func TestNotifyModeIsSaid(t *testing.T) {
	if d := danger("notify", "mode"); d == "" {
		t.Error("notify mode: nothing said")
	}
	for _, c := range [][2]string{{"notify", "send"}, {"audio", "read"}, {"audio", "output"}, {"brightness", "kbd_backlight"}} {
		if d := danger(c[0], c[1]); d != "" {
			t.Errorf("%s %s: %s", c[0], c[1], d)
		}
	}
}

// Every permissions table a mod can declare is shown at review: one missing
// from the list would be approved unseen (#36).
func TestEveryKindIsReviewed(t *testing.T) {
	for kind := range (&mod.Permissions{}).Kinds() {
		if !slices.Contains(kinds, kind) {
			t.Errorf("permissions.%s is not shown at review", kind)
		}
	}
}

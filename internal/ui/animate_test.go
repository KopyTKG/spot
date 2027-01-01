package ui

import (
	"strings"
	"testing"

	"github.com/KopyTKG/spot/internal/config"
)

func TestEnterAndLeaveCSS(t *testing.T) {
	for _, c := range []struct {
		m            config.Move
		enter, leave string // of going on
	}{
		{config.Move{Style: "fade", MS: 200}, "from { opacity: 0; }", "to { opacity: 0; }"},
		// Going on, what leaves goes the other way from what comes.
		{config.Move{Style: "slide-up", MS: 200}, "translateY(32px)", "translateY(-32px)"},
		{config.Move{Style: "custom", MS: 200, Forward: "opacity: 0.5;", Back: "opacity: 0.6;"},
			"from { opacity: 0.5; }", "to { opacity: 0.5; }"},
	} {
		in, out := enterCSS(c.m), leaveCSS(c.m)
		first := func(css string) string { s, _, _ := strings.Cut(css, "\n"); return s }
		if !strings.Contains(first(in), c.enter) || !strings.Contains(first(out), c.leave) {
			t.Errorf("%+v: %q, %q", c.m, first(in), first(out))
		}
		if !strings.Contains(out, ".spot-leave-back { animation: spot-leave-back 200ms") {
			t.Errorf("%+v: %s", c.m, out)
		}
	}
	if enterCSS(config.Move{}) != "" || leaveCSS(config.Move{}) != "" {
		t.Error("something moves that was not asked to")
	}
}

package config

import (
	"strings"
	"testing"
)

func TestAnimationOver(t *testing.T) {
	ms := func(n int) *int { return &n }
	for name, c := range map[string]struct {
		own, def *Animation
		style    string
		ms       int
	}{
		"nothing said":          {nil, nil, "", 0},
		"an empty table":        {&Animation{}, nil, "slide", 150},
		"the daemon's":          {nil, &Animation{Style: "fade"}, "fade", 150},
		"key by key":            {&Animation{Duration: ms(300)}, &Animation{Style: "fade"}, "fade", 300},
		"turned off":            {&Animation{Duration: ms(0)}, &Animation{Style: "fade"}, "", 0},
		"turned off by style":   {&Animation{Style: "none"}, &Animation{}, "", 0},
		"on again for this one": {&Animation{Style: "slide"}, &Animation{Style: "none"}, "slide", 150},
	} {
		got := c.own.Over(c.def)
		style, dur := "", 0
		if got != nil {
			style, dur = got.Style, *got.Duration
		}
		if style != c.style || dur != c.ms {
			t.Errorf("%s: %q %d, want %q %d", name, style, dur, c.style, c.ms)
		}
	}
}

func TestAnimationConfig(t *testing.T) {
	for toml, want := range map[string]string{
		"[animation]":                  "",
		"[animation]\nstyle = 'fade'":  "",
		"[animation]\nstyle = 'spin'":  "unknown style",
		"[animation]\nduration = -1":   "0-2000",
		"[animation]\nduration = 9000": "0-2000",
	} {
		_, err := ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: %v", toml, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: %v, want %q", toml, err, want)
		}
		_, err = parseDaemonConfig([]byte(toml), "")
		if (err == nil) != (want == "") {
			t.Errorf("daemon.toml %q: %v", toml, err)
		}
	}
}

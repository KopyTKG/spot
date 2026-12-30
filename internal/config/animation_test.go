package config

import (
	"strings"
	"testing"
)

func TestAnimationResolve(t *testing.T) {
	ms := func(n int) *int { return &n }
	slide := Move{Style: "slide", MS: 150}
	fade := Move{Style: "fade", MS: 150}
	for name, c := range map[string]struct {
		own, def *Animation
		in, out  Move
	}{
		"nothing said":   {nil, nil, Move{}, Move{}},
		"an empty table": {&Animation{}, nil, slide, slide},
		"the daemon's":   {nil, &Animation{Style: "fade"}, fade, fade},
		"key by key": {&Animation{Duration: ms(300)}, &Animation{Style: "fade"},
			Move{Style: "fade", MS: 300}, Move{Style: "fade", MS: 300}},
		"turned off":            {&Animation{Duration: ms(0)}, &Animation{Style: "fade"}, Move{}, Move{}},
		"on again for this one": {&Animation{Style: "slide"}, &Animation{Style: "none"}, slide, slide},
		"in alone":              {&Animation{In: &AnimationIn{}}, nil, slide, Move{}},
		"out alone":             {&Animation{Out: &AnimationOut{Style: "fade"}}, nil, Move{}, fade},
		"each its own": {&Animation{Style: "slide", Out: &AnimationOut{Style: "fade", Duration: ms(80)}}, nil,
			slide, Move{Style: "fade", MS: 80}},
		"one turned off":                        {&Animation{Style: "fade", In: &AnimationIn{Style: "none"}}, nil, Move{}, fade},
		"the dialog's beats the daemon's table": {&Animation{Style: "fade"}, &Animation{In: &AnimationIn{Style: "zoom"}}, fade, fade},
		"custom for both": {&Animation{Style: "custom", From: "a", Back: "b"}, nil,
			Move{Style: "custom", MS: 150, Forward: "a", Back: "b"}, Move{Style: "custom", MS: 150, Forward: "b", Back: "a"}},
		"custom for each": {&Animation{In: &AnimationIn{Style: "custom", From: "a"}, Out: &AnimationOut{Style: "custom", To: "z"}}, nil,
			Move{Style: "custom", MS: 150, Forward: "a", Back: "a"}, Move{Style: "custom", MS: 150, Forward: "z", Back: "z"}},
	} {
		if got := c.own.Resolve(c.def); got.In != c.in || got.Out != c.out {
			t.Errorf("%s: %+v, want in %+v out %+v", name, got, c.in, c.out)
		}
	}
}

func TestAnimationConfig(t *testing.T) {
	for toml, want := range map[string]string{
		"[animation]":                                           "",
		"[animation]\nstyle = 'fade'":                           "",
		"[animation]\nstyle = 'zoom'":                           "",
		"[animation]\nstyle = 'slide-up'":                       "",
		"[animation]\nstyle = 'custom'\nfrom = 'opacity: 0;'":   "",
		"[animation]\nstyle = 'custom'":                         "needs the CSS",
		"[animation]\nfrom = 'opacity: 0;'":                     "only apply",
		"[animation]\nstyle = 'custom'\nfrom = '} * {'":         "declarations",
		"[animation.in]\nstyle = 'fade'":                        "",
		"[animation.out]\nstyle = 'custom'\nto = 'opacity: 0;'": "",
		"[animation.out]\nstyle = 'custom'":                     "animation.out.to",
		"[animation.in]\nstyle = 'spin'":                        "animation.in.style",
		"[animation]\nstyle = 'spin'":                           "unknown style",
		"[animation]\nduration = -1":                            "0-2000",
		"[animation]\nduration = 9000":                          "0-2000",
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

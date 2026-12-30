package config

import (
	"strings"
	"testing"
)

func TestWidgetConfig(t *testing.T) {
	for toml, want := range map[string]string{
		`layer = "bottom"`:                                 "",
		"layer = \"background\"\nmonitor = \"all\"":        "",
		`monitor = "DP-1"`:                                 "only applies to a widget",
		"layer = \"bottom\"\nkeyboard = \"exclusive\"":     "does not take the keyboard",
		"layer = \"bottom\"\nwindow = true":                "no window",
		"layer = \"bottom\"\n[[items]]\ntype=\"password\"": "password",
		`layer = "middle"`:                                 "unknown layer",
		"layer = \"bottom\"\n[submit]\nstdout = \"x\"":     "no caller to print to",
		"layer = \"bottom\"\n[submit]\nformat = \"json\"":  "no caller to print to",
	} {
		_, err := ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: %v", toml, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: %v, want %q", toml, err, want)
		}
	}
}

func TestClockAndFile(t *testing.T) {
	for toml, ok := range map[string]bool{
		"type = 'clock'": true, "type = 'clock'\nformat = '%H:%M:%S'": true,
		"type = 'file'\nfile = 'notes.txt'": true, "type = 'file'\nstate = 'echo x'": true,
		"type = 'file'": false, "type = 'file'\nfile = 'a'\nstate = 'echo a'": false,
	} {
		_, err := ParseConfig([]byte("[[items]]\n"+toml), func(string) (string, bool) { return "", false })
		if (err == nil) != ok {
			t.Errorf("%q: %v", toml, err)
		}
	}
}

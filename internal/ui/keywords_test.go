package ui

import "testing"

func TestHiddenWords(t *testing.T) {
	const words = "waybar nightlight idle notifications touchpad gaps transparency"
	for query, want := range map[string]bool{
		"night": true, "gaps idle": true, "Waybar": true,
		"open with": false, "wbr": false, "light": false, "": false,
	} {
		if got := hasWords(words, query); got != want {
			t.Errorf("%q: %v", query, got)
		}
	}
}

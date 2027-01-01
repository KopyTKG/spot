package ui

import (
	"slices"
	"testing"
)

// From every workspace a switch picks that one; the last one off is every one.
func TestToggled(t *testing.T) {
	for _, c := range []struct {
		on   []string
		one  string
		want []string
	}{
		{nil, "6", []string{"6"}},
		{[]string{"6"}, "2", []string{"2", "6"}},
		{[]string{"2", "web"}, "10", []string{"2", "10", "web"}},
		{[]string{"6"}, "6", []string{}},
	} {
		if got := toggled(c.on, c.one); !slices.Equal(got, c.want) || got == nil {
			t.Errorf("toggled(%q, %q) = %#v, want %q", c.on, c.one, got, c.want)
		}
	}
}

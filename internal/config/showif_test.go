package config

import (
	"slices"
	"testing"
)

func parsed(t *testing.T, toml string) *Config {
	t.Helper()
	c, err := ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	c.Hide(func(cmd string) bool { return cmd == "no" })
	return c
}

func TestHideEntries(t *testing.T) {
	c := parsed(t, `
[[page.main.entry]]
heading = "gone"
[[page.main.entry]]
label = "a"
exec = "true"
show_if = "no"
[[page.main.entry]]
heading = "stays"
[[page.main.entry]]
label = "b"
exec = "true"
show_if = "no"
[[page.main.entry]]
label = "c"
exec = "true"
show_if = "yes"
[[page.main.entry]]
heading = "gone too"
[[page.main.entry]]
label = "d"
exec = "true"
show_if = "no"
`)
	var got []string
	for _, e := range c.Pages["main"].Entry {
		got = append(got, e.Heading+e.Label)
	}
	if want := []string{"stays", "c"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestHideItems(t *testing.T) {
	c := parsed(t, `
[[items]]
type = "row"
id = "outer"
items = ["inner"]
[[items]]
type = "column"
id = "inner"
items = ["battery"]
[[items]]
type = "field"
id = "battery"
show_if = "no"
[[items]]
type = "tiles"
id = "power"
tiles = [{ label = "x", value = "x", show_if = "no" }]
[[items]]
type = "split"
id = "both"
items = ["left", "right"]
[[items]]
type = "field"
id = "left"
[[items]]
type = "field"
id = "right"
show_if = "no"
`)
	var got []string
	for _, it := range c.Items {
		got = append(got, it.Type+" "+it.ID)
	}
	if want := []string{"column both", "field left"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	for _, id := range []string{"battery", "power", "right"} {
		if !slices.Contains(c.Hidden, id) {
			t.Errorf("%s is not in Hidden: %q", id, c.Hidden)
		}
	}
	if slices.Contains(c.Hidden, "outer") {
		t.Errorf("a container has a value: %q", c.Hidden)
	}
}

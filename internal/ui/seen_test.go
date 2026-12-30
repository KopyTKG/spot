package ui

import "testing"

func TestWidgetHidden(t *testing.T) {
	monitors := []byte(`[{"name":"A","dpmsStatus":true,"activeWorkspace":{"id":1}},
		{"name":"B","dpmsStatus":false,"activeWorkspace":{"id":2}}]`)
	window := func(workspace, fullscreen string) []byte {
		return []byte(`[{"mapped":true,"hidden":false,"fullscreen":` + fullscreen + `,"workspace":{"id":` + workspace + `}}]`)
	}
	for _, c := range []struct {
		name    string
		clients []byte
		monitor string
		want    bool
	}{
		{"nothing open", []byte(`[]`), "A", false},
		{"a window", window("1", "0"), "A", false},
		{"maximized", window("1", "1"), "A", false},
		{"fullscreen", window("1", "2"), "A", true},
		{"fullscreen elsewhere", window("3", "2"), "A", false},
		{"screen off", []byte(`[]`), "B", true},
		{"unknown monitor", window("1", "2"), "C", false},
		{"nonsense", []byte(`?`), "B", false},
	} {
		if got := widgetHidden(monitors, c.clients, c.monitor); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

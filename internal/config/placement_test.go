package config

import (
	"slices"
	"strings"
	"testing"
)

func TestPlacement(t *testing.T) {
	item := "\n[[items]]\nid = \"t\"\ntype = \"clock\"\n"
	for _, c := range []struct {
		top, layer, err string
		widget          bool
		spaces          []string
	}{
		{top: `placement = "above"`, widget: true, layer: "top"},
		{top: "placement = \"above\"\nlayer = \"overlay\"", widget: true, layer: "overlay"},
		{top: `placement = "under"`, widget: true, layer: "bottom"},
		{top: "placement = \"reserve\"\nanchor = \"top right\"\norder = 2", widget: true, layer: "bottom"},
		{top: "layer = \"background\"\nworkspace = 6", widget: true, layer: "background", spaces: []string{"6"}},
		{top: "placement = \"above\"\nworkspace = [6, \"web\"]", widget: true, layer: "top", spaces: []string{"6", "web"}},
		{top: `placement = "over"`, err: "placement: unknown"},
		{top: "placement = \"above\"\nlayer = \"bottom\"", err: `placement = "above"`},
		{top: "placement = \"under\"\nlayer = \"top\"", err: `placement = "under"`},
		{top: `placement = "reserve"`, err: "needs an anchor"},
		{top: "placement = \"above\"\norder = 1", err: "order only applies"},
		{top: `workspace = 1`, err: "workspace only applies"},
		{top: "placement = \"above\"\nworkspace = []", err: "workspace: want"},
		{top: "placement = \"above\"\nworkspace = [[1]]", err: "workspace: want"},
		{top: "placement = \"above\"\nworkspace = true", err: "workspace: want"},
		{top: "placement = \"above\"\nkeyboard = \"exclusive\"", err: "does not take the keyboard"},
	} {
		cfg, err := ParseConfig([]byte(c.top+item), func(string) (string, bool) { return "", false })
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: %v, want %q", c.top, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.top, err)
			continue
		}
		if cfg.Widget() != c.widget || cfg.WidgetLayer() != c.layer || !slices.Equal(cfg.Workspaces(), c.spaces) {
			t.Errorf("%q: widget %v, layer %s, workspaces %q", c.top, cfg.Widget(), cfg.WidgetLayer(), cfg.Workspaces())
		}
	}
}

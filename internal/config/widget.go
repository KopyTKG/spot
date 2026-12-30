package config

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Where a widget is relative to windows (#97).
const (
	PlaceUnder   = "under"   // below windows
	PlaceAbove   = "above"   // over them
	PlaceReserve = "reserve" // beside them: they are laid out around it
)

// Widget reports whether the config is a desktop widget: in a process of its
// own, and there until it is turned off (#91). A placement makes one, as the
// layers under the windows do.
func (c *Config) Widget() bool {
	return c.Placement != "" || c.Layer == "bottom" || c.Layer == "background"
}

// WidgetLayer is the layer a widget is shown on.
func (c *Config) WidgetLayer() string {
	switch {
	case c.Layer != "":
		return c.Layer
	case c.Placement == PlaceAbove:
		return "top"
	}
	return "bottom"
}

// Workspaces are the workspaces a widget is shown on; none is all of them.
func (c *Config) Workspaces() []string {
	names, _ := workspaces(c.Workspace)
	return names
}

func workspaces(v any) ([]string, error) {
	switch v := v.(type) {
	case nil:
		return nil, nil
	case int64:
		return []string{strconv.FormatInt(v, 10)}, nil
	case string:
		if v != "" {
			return []string{v}, nil
		}
	case []any:
		var all []string
		for _, one := range v {
			if _, nested := one.([]any); nested {
				return nil, errWorkspace
			}
			names, err := workspaces(one)
			if err != nil {
				return nil, err
			}
			all = append(all, names...)
		}
		if len(all) > 0 {
			return all, nil
		}
	}
	return nil, errWorkspace
}

var errWorkspace = errors.New("workspace: want a number, a name, or a list of them")

// ReserveEdge is the edge of the monitor whose strip a widget with
// placement = "reserve" stacks in: a column beside the anchor's side, else a row
// at its top or bottom. "" when the anchor names no edge.
func (c *Config) ReserveEdge() string {
	words := strings.Fields(strings.ToLower(c.Anchor))
	for _, edge := range []string{"left", "right", "top", "bottom"} {
		if slices.Contains(words, edge) {
			return edge
		}
	}
	return ""
}

func (c *Config) checkPlacement() error {
	under := c.Layer == "bottom" || c.Layer == "background"
	switch c.Placement {
	case "":
	case PlaceUnder:
		if c.Layer != "" && !under {
			return fmt.Errorf("placement = \"under\" is layer = \"bottom\" or \"background\", not %q", c.Layer)
		}
	case PlaceAbove:
		if under {
			return fmt.Errorf("placement = \"above\" is layer = \"top\" or \"overlay\", not %q", c.Layer)
		}
	case PlaceReserve:
		if c.ReserveEdge() == "" {
			return errors.New("placement = \"reserve\" needs an anchor at an edge: left, right, top or bottom")
		}
	default:
		return fmt.Errorf("placement: unknown %q (want \"under\", \"above\" or \"reserve\")", c.Placement)
	}
	if _, err := workspaces(c.Workspace); err != nil {
		return err
	}
	if c.Workspace != nil && !c.Widget() {
		return errors.New("workspace only applies to a widget (placement, or layer = \"bottom\" or \"background\")")
	}
	if c.Order != 0 && c.Placement != PlaceReserve {
		return errors.New("order only applies with placement = \"reserve\"")
	}
	return nil
}

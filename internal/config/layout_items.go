package config

import (
	"errors"
	"fmt"
	"reflect"
)

// Containers: an item of type row, column or grid shows other items side by
// side, one below the other or in columns; tabs shows one of them at a time,
// and split two with a divider between them.
// It names them by id, so [[items]] stays one flat list however deep a layout
// goes, and everything that goes through the items (values, passwords, checks)
// sees all of them.

const maxLayoutDepth = 8

// Container reports whether the item only places others.
func (it *Item) Container() bool {
	switch it.Type {
	case "row", "column", "grid", "tabs", "split", "collapsible":
		return true
	}
	return false
}

func (it *Item) validateContainer() error {
	if !it.Container() {
		if len(it.Items) > 0 {
			return fmt.Errorf("item %q: items only applies to row, column, grid, tabs, split and collapsible", it.ID)
		}
		if it.Position != 0 || it.Vertical {
			return fmt.Errorf("item %q: position and vertical only apply to a split", it.ID)
		}
		return nil
	}
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%s %q: "+format, append([]any{it.Type, it.ID}, args...)...)
	}
	if len(it.Items) == 0 {
		return fail("items: name the items in it by their id")
	}
	if it.Type != "grid" && it.Columns != 0 {
		return fail("columns only applies to a grid")
	}
	if it.Columns < 0 || it.Columns > maxColumns {
		return fail("columns: 1 to %d", maxColumns)
	}
	if it.Type == "split" {
		if len(it.Items) != 2 {
			return fail("items: a split has two parts")
		}
		if it.Position != 0 && (it.Position < 10 || it.Position > 90) {
			return fail("position: 10 to 90 (percent)")
		}
	} else if it.Position != 0 || it.Vertical {
		return fail("position and vertical only apply to a split")
	}
	if it.Type == "collapsible" {
		switch {
		case it.Grouped && len(it.Items) != 1:
			return fail("grouped goes with one item: a list, or tiles from run")
		case !it.Grouped && it.Label == "":
			return fail("label: what its header says")
		}
	}
	if !reflect.DeepEqual(*it, Item{Type: it.Type, ID: it.ID, ShowIf: it.ShowIf, Label: it.Label, Items: it.Items, Columns: it.Columns, Position: it.Position, Vertical: it.Vertical, Open: it.Open, Grouped: it.Grouped}) {
		return fail("a container takes only id, label, items and, for a grid, columns, for a split, position and vertical, for a collapsible, open and grouped")
	}
	return nil
}

// checkLayout wants each item named by a container to be there once, in one
// container, no container to be inside itself, and no tabs inside tabs.
func (c *Config) checkLayout() error {
	ids, in := map[string][]*Item{}, map[string]*Item{}
	for i := range c.Items {
		if it := &c.Items[i]; it.ID != "" {
			ids[it.ID] = append(ids[it.ID], it)
		}
	}
	for i := range c.Items {
		it := &c.Items[i]
		for _, id := range it.Items {
			switch {
			case len(ids[id]) == 0:
				return fmt.Errorf("%s %q: no item has the id %q", it.Type, it.ID, id)
			case len(ids[id]) > 1:
				return fmt.Errorf("%s %q: more than one item has the id %q", it.Type, it.ID, id)
			case in[id] != nil:
				return fmt.Errorf("%s %q: %q is already in the %s %q", it.Type, it.ID, id, in[id].Type, in[id].ID)
			}
			in[id] = it
		}
	}
	for i := range c.Items {
		depth := 0
		for at := in[c.Items[i].ID]; at != nil; at = in[at.ID] { // in[""] is none: no id is named empty
			if at == &c.Items[i] {
				return fmt.Errorf("%s %q is inside itself", at.Type, at.ID)
			}
			if depth++; depth > maxLayoutDepth {
				return errors.New("items: containers are nested too deep, or one is inside itself")
			}
			if at.Type == "collapsible" && c.Items[i].Type == "collapsible" {
				return fmt.Errorf("collapsible %q: is in the collapsible %q; collapsibles cannot be nested", c.Items[i].ID, at.ID)
			}
			if at.Type == "tabs" && c.Items[i].Type == "tabs" {
				return fmt.Errorf("tabs %q: is in the tabs %q; tabs cannot be inside tabs", c.Items[i].ID, at.ID)
			}
		}
	}
	return c.checkGrouped(ids)
}

// checkGrouped wants what a grouped collapsible holds to be what can be split
// into blocks, and tells that item so.
func (c *Config) checkGrouped(ids map[string][]*Item) error {
	for i := range c.Items {
		box := &c.Items[i]
		if box.Type != "collapsible" || !box.Grouped {
			continue
		}
		it := ids[box.Items[0]][0]
		switch {
		case it.Type == "list":
			if it.Multi || it.Switches || it.Check || it.Details || len(it.Headers) > 0 || it.From != "" || it.Parse != "" {
				return fmt.Errorf("item %q: a grouped list takes no multi, switches, check, details, headers, from or parse", it.ID)
			}
		case it.Type == "tiles" && it.Lines():
		default:
			return fmt.Errorf("collapsible %q: grouped goes with one item: a list, or tiles from run", box.ID)
		}
		it.Fold, it.FoldOpen = true, box.Open != nil && *box.Open
	}
	return nil
}

// TopItems are the items that stand in no container, in order.
func (c *Config) TopItems() []Item {
	in := map[string]bool{}
	for i := range c.Items {
		for _, id := range c.Items[i].Items {
			in[id] = true
		}
	}
	var top []Item
	for _, it := range c.Items {
		if it.ID == "" || !in[it.ID] {
			top = append(top, it)
		}
	}
	return top
}

// Inside are the items a container names, in its order.
func (c *Config) Inside(container Item) []Item {
	var inside []Item
	for _, id := range container.Items {
		for _, it := range c.Items {
			if it.ID == id {
				inside = append(inside, it)
				break
			}
		}
	}
	return inside
}

package config

import "slices"

// AllItems are the items with those show_if left out, by id only.
func (c *Config) AllItems() []Item {
	out := slices.Clip(c.Items)
	for _, id := range c.Hidden {
		out = append(out, Item{ID: id})
	}
	return out
}

// ShowIfs are the distinct show_if commands of the config.
func (c *Config) ShowIfs() []string {
	var out []string
	add := func(cmd string) {
		if cmd != "" && !slices.Contains(out, cmd) {
			out = append(out, cmd)
		}
	}
	for _, it := range c.Items {
		add(it.ShowIf)
		for _, t := range it.Tiles {
			add(t.ShowIf)
		}
	}
	for _, p := range c.Pages {
		for _, e := range p.Entry {
			add(e.ShowIf)
		}
	}
	return out
}

// Hide leaves out every entry, tile and item whose show_if command hidden
// says no to, and what is left empty by that: a heading without its entries,
// tiles without a tile, a container without an item. The ids of the items that
// went are kept in Hidden, so that their values are empty, not missing.
func (c *Config) Hide(hidden func(cmd string) bool) {
	gone := func(cmd string) bool { return cmd != "" && hidden(cmd) }
	for _, p := range c.Pages {
		p.Entry = hideEntries(p.Entry, gone)
	}

	out := map[string]bool{}
	drop := func(it Item) bool {
		if it.ID != "" {
			out[it.ID] = true
			if !it.Container() { // a container has no value
				c.Hidden = append(c.Hidden, it.ID)
			}
		}
		return true
	}
	c.Items = slices.DeleteFunc(c.Items, func(it Item) bool { return gone(it.ShowIf) && drop(it) })
	for i := range c.Items {
		it := &c.Items[i]
		if len(it.Tiles) == 0 {
			continue
		}
		it.Tiles = slices.DeleteFunc(it.Tiles, func(t Tile) bool { return gone(t.ShowIf) })
	}
	c.Items = slices.DeleteFunc(c.Items, func(it Item) bool {
		// Tiles that had only the ones written here, and lost them all.
		return it.Type == "tiles" && it.Tiles != nil && len(it.Tiles) == 0 && it.Run == "" && it.From == "" && drop(it)
	})
	// A container may be emptied by one emptied inside it: until nothing changes.
	for changed := len(out) > 0; changed; {
		changed = false
		c.Items = slices.DeleteFunc(c.Items, func(it Item) bool {
			if !it.Container() {
				return false
			}
			left := slices.DeleteFunc(slices.Clone(it.Items), func(id string) bool { return out[id] })
			if len(left) > 0 {
				return false
			}
			changed = true
			return drop(it)
		})
	}
	for i := range c.Items {
		it := &c.Items[i]
		isOut := func(id string) bool { return out[id] }
		it.Items = slices.DeleteFunc(it.Items, isOut)
		it.Accepts = slices.DeleteFunc(it.Accepts, isOut)
		if it.Type == "split" && len(it.Items) == 1 {
			it.Type, it.Position, it.Vertical = "column", 0, false
		}
	}
}

func hideEntries(entries []Entry, gone func(string) bool) []Entry {
	var out []Entry
	heading, lost := -1, false // the last heading in out, and whether it lost an entry
	end := func() {
		if heading >= 0 && lost && heading == len(out)-1 {
			out = out[:heading]
		}
		heading, lost = -1, false
	}
	for _, e := range entries {
		switch {
		case gone(e.ShowIf):
			lost = true
			if e.Heading != "" { // a heading hidden by itself: its entries stay
				end()
			}
		case e.Heading != "":
			end()
			heading = len(out)
			out = append(out, e)
		default:
			out = append(out, e)
		}
	}
	end()
	return out
}

package config

import (
	"fmt"
	"slices"
)

// Moving a thing onto a tile: accepts names the items whose rows or tiles may be
// put on the tiles of this one, and on_drop is the command that does it.

// Carries reports whether what is in the item id can be moved onto some tile.
func (c *Config) Carries(id string) bool {
	return id != "" && slices.ContainsFunc(c.Items, func(it Item) bool { return slices.Contains(it.Accepts, id) })
}

// checkDrops wants what is accepted to be there, once, and to have things in it
// that can be moved one at a time.
func (c *Config) checkDrops() error {
	for _, it := range c.Items {
		fail := func(format string, args ...any) error {
			return fmt.Errorf("item %q: "+format, append([]any{it.ID}, args...)...)
		}
		switch {
		case it.OnDrop == "" && len(it.Accepts) == 0:
			continue
		case it.Type != "tiles":
			return fail("accepts and on_drop only apply to tiles")
		case it.OnDrop == "" || len(it.Accepts) == 0:
			return fail("accepts (what may be put on a tile) and on_drop (the command that does it) go together")
		}
		for _, id := range it.Accepts {
			n := 0
			for _, from := range c.Items {
				if id == "" || from.ID != id {
					continue
				}
				n++
				if from.Type != "list" && from.Type != "tiles" || from.Multi {
					return fail("accepts: %q is no list or tiles whose rows can be moved one at a time", id)
				}
			}
			if n != 1 {
				return fail("accepts: %d items have the id %q, want one", n, id)
			}
		}
	}
	return nil
}

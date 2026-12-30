package config

import (
	"fmt"
	"slices"
	"strings"
)

// Actions are named sets of things to do with what is on screen, opened by a
// right click or from the keyboard: [actions] name = [ {...}, ... ], used by
// actions = "name". Only a config defines them; nothing a command or a mod
// gives can add or change one. The thing acted on reaches the command in
// SPOT_VALUE and SPOT_LABEL.

// Action does exactly one of Exec, Terminal and Open.
type Action struct {
	Label    string
	Exec     string `spot:"command"` // run a command
	Terminal string `spot:"command"` // run a command in a terminal
	Open     string // open a file or URL
	Hold     bool   // terminal only: wait for Enter before the terminal closes
	Stay     bool   // exec only: the dialog stays open and reads its states again
	Key      string // a shortcut, such as "ctrl+d"
	Confirm  string // a question asked first

	Remove bool `toml:"-"` // built in: take the application out of the launcher
}

// Shortcut is a Key taken apart. Name is the keyboard's name of the key.
type Shortcut struct {
	Ctrl, Alt, Shift bool
	Name             string
}

// ParseShortcut reads "ctrl+d", "alt+Return" or "F5". A key that types
// something needs ctrl or alt, or it could not be typed any more.
func ParseShortcut(s string) (Shortcut, error) {
	var k Shortcut
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "+")
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "ctrl":
			k.Ctrl = true
		case "alt":
			k.Alt = true
		case "shift":
			k.Shift = true
		default:
			return k, fmt.Errorf("key %q: unknown %q (want ctrl, alt or shift)", s, m)
		}
	}
	name := parts[len(parts)-1]
	function := len(name) >= 2 && name[0] == 'f' && slices.Contains([]string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}, name[1:])
	switch {
	case len(name) == 1 && (name[0] >= 'a' && name[0] <= 'z' || name[0] >= '0' && name[0] <= '9'):
		k.Name = name
	case function:
		k.Name = "F" + name[1:]
	case name == "delete":
		k.Name = "Delete"
	case name == "return" || name == "enter":
		k.Name = "Return"
	default:
		return k, fmt.Errorf("key %q: want a letter, a digit, F1 to F12, delete or enter", s)
	}
	if !function && !k.Ctrl && !k.Alt {
		return k, fmt.Errorf("key %q: needs ctrl or alt", s)
	}
	if k.Name == "F10" && k.Shift {
		return k, fmt.Errorf("key %q: it opens the actions", s)
	}
	return k, nil
}

func (c *Config) checkActions() error {
	for name, set := range c.Actions {
		if len(set) == 0 {
			return fmt.Errorf("actions.%s: it is empty", name)
		}
		keys := map[Shortcut]bool{}
		for i, a := range set {
			fail := func(format string, args ...any) error {
				return fmt.Errorf("actions.%s, number %d: "+format, append([]any{name, i + 1}, args...)...)
			}
			n := 0
			for _, v := range []string{a.Exec, a.Terminal, a.Open} {
				if v != "" {
					n++
				}
			}
			switch {
			case strings.TrimSpace(a.Label) == "" || strings.ContainsAny(a.Label, "\n\r"):
				return fail("wants a label of one line")
			case n != 1:
				return fail("wants exactly one of exec, terminal, open")
			case a.Hold && a.Terminal == "":
				return fail("hold goes with terminal")
			case a.Stay && a.Exec == "":
				return fail("stay goes with exec")
			case strings.HasPrefix(a.Open, "-"):
				return fail("open takes a file or URL, not an option")
			}
			if a.Key != "" {
				k, err := ParseShortcut(a.Key)
				if err != nil {
					return fail("%v", err)
				}
				if keys[k] {
					return fail("key %q is used twice", a.Key)
				}
				keys[k] = true
			}
		}
	}
	used := func(where, name string) error {
		if name != "" && c.Actions[name] == nil {
			return fmt.Errorf("%s: there is no [actions] %q", where, name)
		}
		return nil
	}
	for i := range c.Items {
		it := &c.Items[i]
		where := fmt.Sprintf("item %q", it.ID)
		if it.Actions != "" {
			switch {
			case it.Type == "password":
				return fmt.Errorf("%s: a password has no actions: it is not handed to a command", where)
			case it.Type == "separator":
				return fmt.Errorf("%s: a separator has no actions", where)
			case it.Multi:
				return fmt.Errorf("%s: actions are for one row at a time, not a multi list (use check)", where)
			}
		}
		if err := used(where, it.Actions); err != nil {
			return err
		}
		for j := range it.Tiles {
			if err := used(fmt.Sprintf("%s, tile %d", where, j+1), it.Tiles[j].Actions); err != nil {
				return err
			}
		}
	}
	for name, p := range c.Pages {
		if err := used(fmt.Sprintf("page %q", name), p.Actions); err != nil {
			return err
		}
		for i, e := range p.Entry {
			if err := used(fmt.Sprintf("page %q, entry %d", name, i+1), e.Actions); err != nil {
				return err
			}
		}
	}
	return nil
}

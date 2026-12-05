package config

import (
	"errors"
	"fmt"
	"maps"
)

// ActionCall is a built-in action named by a menu entry or a button (#36):
// action = { do = "hyprland.look.gaps", toggle = [[5, 10], [0, 0]] }. It is
// written as an action, not as a command line: do is its name, the other keys
// its arguments, as typed as TOML has them. It is not a command (it is not
// marked spot:"command"); the review of a setup lists it on its own.
type ActionCall map[string]any

// Do is the action's name; Args are its arguments, without do.
func (a ActionCall) Do() string {
	s, _ := a["do"].(string)
	return s
}

// Args are the action's arguments: every key but do.
func (a ActionCall) Args() map[string]any {
	out := maps.Clone(map[string]any(a))
	delete(out, "do")
	return out
}

// CheckAction checks an action a config names, with what is registered where
// the config is opened: action.Check, for a config (package ui sets it). Config
// does not link package action itself: the root writer reads configs and must
// link no more than it needs. While it is nil no action passes: a config that
// names one cannot be opened where none can be checked.
var CheckAction func(do string, args map[string]any) error

// check is the action's shape, then CheckAction.
func (a ActionCall) check() error {
	do, ok := a["do"].(string)
	switch {
	case !ok || do == "":
		return errors.New(`action: say which, with do = "<kind>.<action>"`)
	case CheckAction == nil:
		return fmt.Errorf("action %s: no action can be checked here", visibleAction(do))
	}
	if err := CheckAction(do, a.Args()); err != nil {
		return fmt.Errorf("action: %w", err)
	}
	return nil
}

func visibleAction(s string) string {
	if len(s) > 64 {
		s = s[:64] + "..."
	}
	return fmt.Sprintf("%q", s)
}

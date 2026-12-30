package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// MinRefresh is the shortest refresh, in ms: a command run more
// often than this would be the dialog's whole work.
const MinRefresh = 500

// MaxRefresh is the longest: a day.
const MaxRefresh = 24 * 60 * 60 * 1000

// readsState reports whether the item is one value read while the dialog is open.
func (it *Item) readsState() bool {
	switch it.Type {
	case "switch", "segmented", "scale", "stepper", "meter", "graph", "image", "info", "file":
		return true
	}
	return false
}

// checkLevels wants the limits of a meter or graph in an order that can all be seen.
func (it *Item) checkLevels() error {
	past := func(a, b *float64) bool { return a != nil && b != nil && *a > *b }
	switch {
	case past(it.CritBelow, it.WarnBelow):
		return errors.New("crit_below must not be above warn_below")
	case past(it.WarnAbove, it.CritAbove):
		return errors.New("crit_above must not be below warn_above")
	case past(it.WarnBelow, it.WarnAbove), past(it.CritBelow, it.CritAbove), past(it.CritBelow, it.WarnAbove), past(it.WarnBelow, it.CritAbove):
		return errors.New("a limit below must not be higher than one above: every number would be past one")
	}
	return nil
}

// MeterLevel is "crit", "warn" or "" for the number of a meter or graph: past a limit, and
// not on it.
func (it *Item) MeterLevel(n float64) string {
	past := func(below, above *float64) bool { return below != nil && n < *below || above != nil && n > *above }
	switch {
	case past(it.CritBelow, it.CritAbove):
		return "crit"
	case past(it.WarnBelow, it.WarnAbove):
		return "warn"
	}
	return ""
}

// MaxPoints is the most readings a graph shows: about one for each pixel.
const MaxPoints = 2000

// FormatValue is the text beside a meter or graph for a number.
func (it *Item) FormatValue(v string) string {
	if it.Format == "" {
		return v
	}
	return strings.ReplaceAll(it.Format, "{value}", v)
}

// validateLive checks the keys of the controls that apply at once.
func (it *Item) validateLive() error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("item %q: "+format, append([]any{it.ID}, args...)...)
	}
	switch it.Type {
	case "switch":
		if it.ID == "" {
			return fail("a switch needs an id")
		}
		switch it.Look {
		case "", "switch", "button", "checkbox":
		default:
			return fail("look: unknown %q (want \"switch\", \"button\" or \"checkbox\")", it.Look)
		}
	case "segmented":
		if it.ID == "" || len(it.Options) == 0 {
			return fail("a segmented control needs an id and options")
		}
		if len(it.Labels) != 0 && len(it.Labels) != len(it.Options) {
			return fail("labels must be as many as options")
		}
	case "button":
		n := 0
		for _, a := range []bool{it.Exec != "", it.Call != "", it.Action != nil} {
			if a {
				n++
			}
		}
		if n != 1 || it.Label == "" {
			return fail("a button needs a label and exactly one of exec, call and action")
		}
		if it.Action != nil {
			if err := it.Action.check(); err != nil {
				return fail("%v", err)
			}
		}
	}
	if it.Check && (it.Type != "list" && it.Type != "apps" || it.Multi || it.Switches || it.Collapsible) {
		return fail("check applies to a plain list or to apps with sources (not multi, switches or collapsible)")
	}
	if it.DefaultRun != "" {
		switch {
		case it.Type != "field" && it.Type != "text" && it.Type != "select" && it.Type != "list" && it.Type != "tiles" && it.Type != "toggle" && it.Type != "scale" && it.Type != "stepper" && it.Type != "segmented":
			return fail("default_run applies to field, text, select, list, tiles, toggle, scale, stepper and segmented (not password; a switch has state)")
		case it.Default != nil:
			return fail("default or default_run, not both")
		}
	}
	if it.Details && (it.Type != "list" || it.Switches || it.Collapsible || it.From != "" || it.Parse != "") {
		return fail("details applies to a plain list (not switches, collapsible, from or parse)")
	}
	if len(it.Headers) > 0 {
		switch {
		case it.Type != "list" || it.Details || it.Collapsible:
			return fail("headers applies to a list (not details or collapsible)")
		case it.Switches:
			// Its lines are LABEL<TAB>KEY<TAB>STATE: the tabs are taken.
			return fail("headers and switches: a mod's rows (from, parse) can be both, with cells and state")
		case len(it.Headers) > 12:
			return fail("headers: at most 12")
		case slices.Contains(it.Headers, ""):
			return fail("headers: a column needs a name")
		}
	}
	if it.Switches && (it.Type != "list" || it.Multi || it.Collapsible) {
		return fail("switches only applies to a plain list (not multi or collapsible)")
	}
	switch {
	case it.Type == "image":
		switch {
		case (it.File == "") == (it.State == ""):
			return fail("an image wants file, or state naming one")
		case it.OnChange != "" || it.Call != "" || it.From != "" || it.Default != nil || it.DefaultRun != "":
			return fail("an image only shows: it takes file or state (a mod does not choose what file is read)")
		}
	case it.Type == "file":
		if it.From != "" || it.Default != nil || it.DefaultRun != "" {
			return fail("a file item only shows: it takes file or state (a mod does not choose what file is read)")
		}
	case it.File != "":
		return fail("file only applies to an image or a file item")
	}
	switch {
	case it.Refresh == 0:
	case (it.Type == "list" || it.Type == "tiles") && it.Fed():
	case it.readsState() && (it.State != "" || it.From != ""):
	default:
		return fail("refresh applies to a list or tiles whose rows come from run or from, and to a switch, segmented, scale, meter, graph, image or info with state or from")
	}
	switch {
	case it.Refresh == 0:
	case it.Refresh < MinRefresh || it.Refresh > MaxRefresh:
		return fail("refresh is in ms, from %d to %d", MinRefresh, MaxRefresh)
	}
	switch {
	case it.Preview == "" && (it.PreviewType != "" || it.PreviewWidth != 0):
		return fail("preview_type and preview_width go with preview")
	case it.Preview != "" && (it.Type != "list" && it.Type != "apps" || it.Multi):
		return fail("preview applies to lists (not multi) and apps")
	case it.PreviewType != "" && it.PreviewType != "text" && it.PreviewType != "image":
		return fail("preview_type: unknown %q (want \"text\" or \"image\")", it.PreviewType)
	case it.PreviewWidth < 0:
		return fail("preview_width must not be negative")
	}
	live := it.Type == "switch" || it.Type == "segmented" || it.Type == "scale" || it.Type == "stepper" || it.Switches || it.Type == "tiles" && it.Run != ""
	if !live && it.Type != "meter" && it.Type != "graph" && it.Type != "image" && it.Type != "info" && it.Type != "file" && (it.State != "" || it.OnChange != "") {
		return fail("state and on_change only apply to switch, segmented, scale, stepper, meter, graph, image, info, file, lists with switches, tiles with run and each of [[items.tiles]]")
	}
	if it.Type == "meter" || it.Type == "graph" {
		switch {
		case it.State == "" && it.From == "":
			return fail("a %s needs state or from", it.Type)
		case it.OnChange != "" || it.Call != "":
			return fail("a %s only shows: it takes no on_change or call", it.Type)
		case it.Type == "graph" && it.Refresh == 0:
			return fail("a graph needs refresh: the ms between two readings")
		case it.Min != nil && it.Max != nil && *it.Max <= *it.Min:
			return fail("max must be greater than min")
		}
		if err := it.checkLevels(); err != nil {
			return fail("%v", err)
		}
	} else if it.Type == "stepper" {
		if it.Format != "" && strings.Count(it.Format, "{value}") != 1 {
			return fail("format: say {value} once, where the number goes")
		}
		if it.Min != nil && it.Max != nil && *it.Max < *it.Min {
			return fail("min is greater than max")
		}
		if it.Step != nil && *it.Step <= 0 {
			return fail("step must be greater than 0")
		}
	} else if it.Format != "" && it.Type != "clock" {
		return fail("format only applies to a meter, graph, stepper or clock")
	} else if it.WarnBelow != nil || it.WarnAbove != nil || it.CritBelow != nil || it.CritAbove != nil {
		return fail("warn_below, warn_above, crit_below and crit_above only apply to a meter or graph")
	}
	switch {
	case it.Points == 0:
	case it.Type != "graph":
		return fail("points only applies to a graph")
	case it.Points < 2 || it.Points > MaxPoints:
		return fail("points is from 2 to %d", MaxPoints)
	}
	if it.Type == "file" && (it.File == "") == (it.State == "") {
		return fail("a file item shows exactly one of file and state")
	}
	if it.Type == "info" {
		n := 0
		for _, from := range []string{it.Value, it.State, it.From} {
			if from != "" {
				n++
			}
		}
		switch {
		case n != 1:
			return fail("an info row shows exactly one of value, state and from")
		case strings.ContainsAny(it.Value, "\r\n"):
			return fail("value is one line")
		case it.OnChange != "" || it.Default != nil:
			return fail("an info row only shows: it takes no on_change or default")
		}
	} else if it.Value != "" || it.Copy {
		return fail("value and copy only apply to an info row")
	}
	if it.Type == "tiles" {
		switch {
		case it.Fed() && len(it.Tiles) > 0:
			return fail("tiles come from run or from, or are written as [[items.tiles]], not both")
		case it.Picture != "" && !it.Fed():
			return fail("picture goes with tiles whose rows come from run or from")
		case it.State != "":
			return fail("state goes with each of [[items.tiles]]; rows from run or from say theirs")
		}
		for i := range it.Tiles {
			if err := it.Tiles[i].validate(); err != nil {
				return fail("tile %d: %v", i+1, err)
			}
		}
	}
	if it.Picture != "" && it.Type != "tiles" {
		return fail("picture only applies to tiles")
	}
	if it.Look != "" && it.Type != "switch" {
		return fail("look only applies to a switch")
	}
	if it.Type != "button" && (it.Exec != "" || it.Close || it.Action != nil) {
		return fail("exec, action and close only apply to a button")
	}
	if it.Timeout < 0 {
		return fail("timeout must not be negative")
	}
	return nil
}

// CommandTimeout bounds a control's command, so that a hanging one cannot leave
// the control busy for ever.
func (it *Item) CommandTimeout() time.Duration {
	if it.Timeout == 0 {
		return 10 * time.Second
	}
	return time.Duration(it.Timeout) * time.Millisecond
}

// ParseSwitch reads what a state command printed: on, off, or neither (ok is
// false). Besides the item's own on / off values the usual words count.
func (it *Item) ParseSwitch(out string) (on, ok bool) {
	v := LastLine(out)
	switch {
	case v == "":
		return false, false
	case v == it.OnValue():
		return true, true
	case v == it.OffValue():
		return false, true
	}
	switch strings.ToLower(v) {
	case "on", "true", "1", "yes":
		return true, true
	case "off", "false", "0", "no":
		return false, true
	}
	return false, false
}

// LastLine is the last non-empty line of a command's output, trimmed.
func LastLine(out string) string {
	out = strings.TrimSpace(out)
	return strings.TrimSpace(out[strings.LastIndexByte(out, '\n')+1:])
}

var cssClass = regexp.MustCompile(`^-?[A-Za-z_][A-Za-z0-9_-]*$`)

func (t *Tile) validate() error {
	for _, c := range strings.Fields(t.Class) {
		if !cssClass.MatchString(c) {
			return fmt.Errorf("class: %q is not a CSS class name", c)
		}
	}
	switch {
	case t.Dialog != "" && (t.Live() || t.Flips()):
		return errors.New("dialog goes with a plain tile, without state, from, on_change and call")
	case t.State != "" && t.From != "":
		return errors.New("state or from, not both")
	case t.OnChange != "" && t.Call != "":
		return errors.New("on_change or call, not both")
	case t.OnChange != "" && t.State == "":
		return errors.New("on_change needs state: to flip, the tile must know what is on")
	case t.Call != "" && t.From == "":
		return errors.New("call needs from")
	case t.From != "" && !modItem.MatchString(t.From):
		return errors.New("from: say <mod>.<value>")
	case t.Call != "" && !modItem.MatchString(t.Call):
		return errors.New("call: say <mod>.<request>")
	}
	return nil
}

// CSSValue is a tile's value as the end of a class name.
func CSSValue(value string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, value)
}

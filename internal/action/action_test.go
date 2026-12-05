package action

import (
	"context"
	"strings"
	"testing"
)

func init() {
	Register(Spec{Do: "test.look.gaps", Kind: "test", Grant: "look", Params: []Param{
		{Name: "set", Type: Int, Min: 0, Max: 50, Len: 2, Optional: true},
		{Name: "toggle", Type: Int, Min: 0, Max: 50, Len: 2, Toggle: true, Optional: true},
	}}, func(_ context.Context, c Checked) (any, error) { return c.Values, nil })
	Register(Spec{Do: "testunit.start", Kind: "testunit", Target: "unit", Params: []Param{
		{Name: "unit", Type: Name},
		{Name: "mode", Type: Choice, Choices: []string{"replace", "fail"}, Optional: true},
	}}, func(_ context.Context, c Checked) (any, error) { return c.Values["unit"], nil })
	Register(Spec{Do: "test.say.it", Kind: "test", Grant: "say", Params: []Param{
		{Name: "text", Type: Text}, {Name: "level", Type: Number, Min: 0, Max: 1, Optional: true}, {Name: "on", Type: Bool, Optional: true},
	}}, func(context.Context, Checked) (any, error) { return nil, nil })
}

var mine = Asker{Mod: "m", Grants: map[string]map[string]string{"test": {"look": "why"}, "testunit": {"hypridle.service": "why"}}}

func TestValuesAreTypedAndBounded(t *testing.T) {
	for _, c := range []struct {
		args map[string]any
		why  string
	}{
		{map[string]any{"set": []any{5.0, 10.0}}, ""},
		{map[string]any{"set": []any{int64(5), 10}}, ""},
		{map[string]any{"toggle": []any{[]any{5.0, 10.0}, []any{0.0, 0.0}}}, ""},
		{map[string]any{"set": []any{5.0, 51.0}}, "from 0 to 50"},
		{map[string]any{"set": []any{5.5, 1.0}}, "whole number"},
		{map[string]any{"set": []any{5.0}}, "list of 2"},
		{map[string]any{"set": "5 10"}, "list of 2"},
		{map[string]any{"set": []any{"5", 1.0}}, "whole number"},
		{map[string]any{"toggle": []any{[]any{5.0, 10.0}}}, "2 to 8"},
		{map[string]any{"exec": "rm -rf ~"}, `no parameter "exec"`},
	} {
		_, err := Check(Request{Do: "test.look.gaps", Args: c.args}, mine)
		if c.why == "" && err != nil || c.why != "" && (err == nil || !strings.Contains(err.Error(), c.why)) {
			t.Errorf("%v: %v, want %q", c.args, err, c.why)
		}
	}
	for _, c := range []struct {
		args map[string]any
		ok   bool
	}{
		{map[string]any{"text": "Battery low: 5%"}, true},
		{map[string]any{"text": "two\nlines"}, false},
		{map[string]any{"text": "\x1b[31m"}, false},
		{map[string]any{"text": "‮evil"}, false},
		{map[string]any{"text": strings.Repeat("x", TextMax+1)}, false},
		{map[string]any{"text": "x", "level": 2.0}, false},
		{map[string]any{"text": "x", "on": "yes"}, false},
		{map[string]any{}, false},
	} {
		_, err := Check(Request{Do: "test.say.it", Args: c.args}, Asker{Config: true})
		if (err == nil) != c.ok {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}

// A mod may do only what its approval grants, a target only by its name; a
// config needs no grant; the zero asker and a parser nothing (F1, F7).
func TestOnlyWhatIsGranted(t *testing.T) {
	gaps := Request{Do: "test.look.gaps", Args: map[string]any{"set": []any{1.0, 1.0}}}
	unit := func(u string) Request { return Request{Do: "testunit.start", Args: map[string]any{"unit": u}} }
	for name, c := range map[string]struct {
		req  Request
		from Asker
		ok   bool
	}{
		"granted":          {gaps, mine, true},
		"not granted":      {Request{Do: "test.say.it", Args: map[string]any{"text": "x"}}, mine, false},
		"its unit":         {unit("hypridle.service"), mine, true},
		"another unit":     {unit("sshd.service"), mine, false},
		"a unit not plain": {unit("hypridle.service;x"), mine, false},
		"a dashed unit":    {unit("--user"), Asker{Config: true}, false},
		"a config":         {unit("sshd.service"), Asker{Config: true}, true},
		"nobody":           {gaps, Asker{}, false},
		"a parser":         {gaps, Asker{Mod: "p", Parser: true, Grants: mine.Grants}, false},
		"unknown":          {Request{Do: "test.look.eval"}, Asker{Config: true}, false},
	} {
		if _, err := Check(c.req, c.from); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	if v, err := Do(context.Background(), unit("hypridle.service"), mine); err != nil || v != "hypridle.service" {
		t.Errorf("%v %v", v, err)
	}
}

// A target that is no plain name itself is named by what Named says, and
// only the one entry of that name passes; the Doer is told which.
func TestANamedEntry(t *testing.T) {
	Register(Spec{Do: "testterm.open", Kind: "testterm", Target: "program",
		Named:  func(e string) string { w, _, _ := strings.Cut(e, " "); return w },
		Params: []Param{{Name: "program", Type: Name}}},
		func(_ context.Context, c Checked) (any, error) { return c.Entry, nil })
	from := Asker{Mod: "m", Grants: map[string]map[string]string{"testterm": {
		"htop -d 10": "why", "journalctl -f": "why", "journalctl --user -f": "why"}}}
	open := func(p string) Request { return Request{Do: "testterm.open", Args: map[string]any{"program": p}} }
	if v, err := Do(context.Background(), open("htop"), from); err != nil || v != "htop -d 10" {
		t.Errorf("htop: %v %v", v, err)
	}
	for _, p := range []string{"journalctl", "top", "htop -d 10"} {
		if _, err := Check(open(p), from); err == nil {
			t.Errorf("%q passed", p)
		}
	}
	if c, err := Check(open("htop"), Asker{Config: true}); err != nil || c.Entry != "" {
		t.Errorf("a config: %+v %v", c, err)
	}
	defer func() {
		if recover() == nil {
			t.Error("Named with no target registered")
		}
	}()
	Register(Spec{Do: "x.y", Kind: "x", Grant: "y", Named: func(string) string { return "" }}, nil)
}

// An entry may add parameters of its own (a root command's holes, #37): each
// typed and checked, and nothing else let through; a Spec may be for mods
// alone.
func TestAnEntryAddsParameters(t *testing.T) {
	Register(Spec{Do: "testmore.run", Kind: "testmore", Target: "name", ModsOnly: "for mods",
		Named: func(e string) string { n, _, _ := strings.Cut(e, ":"); return n },
		More: func(e string) ([]Param, error) {
			switch _, p, _ := strings.Cut(e, ":"); p {
			case "n":
				return []Param{{Name: "n", Type: Int, Min: 1, Max: 9}}, nil
			case "name":
				return []Param{{Name: "name", Type: Int}}, nil
			}
			return nil, nil
		},
		Params: []Param{{Name: "name", Type: Name}}},
		func(_ context.Context, c Checked) (any, error) { return c.Values, nil })
	from := Asker{Mod: "m", Grants: map[string]map[string]string{"testmore": {"a:n": "why", "b:": "why", "c:name": "why"}}}
	run := func(args map[string]any) (any, error) {
		return Do(context.Background(), Request{Do: "testmore.run", Args: args}, from)
	}
	if v, err := run(map[string]any{"name": "a", "n": 3.0}); err != nil || v.(map[string]any)["n"] != int64(3) {
		t.Errorf("%v %v", v, err)
	}
	if _, err := run(map[string]any{"name": "b"}); err != nil {
		t.Error(err)
	}
	for _, bad := range []map[string]any{
		{"name": "a"}, {"name": "a", "n": 10}, {"name": "a", "n": 3, "m": 1}, {"name": "b", "n": 3}, {"name": "c"}, {"name": "d", "n": 3},
	} {
		if v, err := run(bad); err == nil {
			t.Errorf("%v: %v", bad, v)
		}
	}
	if _, err := Check(Request{Do: "testmore.run", Args: map[string]any{"name": "a", "n": 3}}, Asker{Config: true}); err == nil || !strings.Contains(err.Error(), "for mods") {
		t.Errorf("a config: %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("More with no target registered")
		}
	}()
	Register(Spec{Do: "x.y", Kind: "x", Grant: "y", More: func(string) ([]Param, error) { return nil, nil }}, nil)
}

// No action is named, nor has a parameter, for running, evaluating or
// sending keys (F3); every Spec is checked when it is registered.
func TestNoActionRunsEvaluatesOrSendsKeys(t *testing.T) {
	for _, s := range []Spec{
		{Do: "hyprland.dispatch", Kind: "hyprland", Grant: "window"},
		{Do: "x.eval.y", Kind: "x", Grant: "y"},
		{Do: "x.y", Kind: "x", Grant: "y", Params: []Param{{Name: "command", Type: Text}}},
		{Do: "x.y", Kind: "x", Grant: "y", Target: "u", Params: []Param{{Name: "u", Type: Name}}},
		{Do: "x.y", Kind: "x", Target: "u", Params: []Param{{Name: "u", Type: Text}}},
		{Do: "x.y", Kind: "x", Grant: "y", Params: []Param{{Name: "n", Type: Int, Min: 2, Max: 1}}},
		{Do: "y.z", Kind: "x", Grant: "y"},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("registered %+v", s)
				}
			}()
			Register(s, nil)
		}()
	}
	for _, s := range All() {
		if err := s.valid(); err != nil {
			t.Errorf("%s: %v", s.Do, err)
		}
	}
}

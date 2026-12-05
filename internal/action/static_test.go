package action

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func init() {
	pair := []Elem{{Name: "in", Min: 0, Max: 50}, {Name: "out", Min: 0, Max: 100}}
	Register(Spec{Do: "teststatic.look.gaps", Kind: "teststatic", Grant: "look", OneOf: [][]string{{"set", "toggle"}},
		Params: []Param{
			{Name: "set", Type: Int, Min: 0, Max: 100, Len: 2, Elems: pair, Optional: true},
			{Name: "toggle", Type: Int, Min: 0, Max: 100, Len: 2, Elems: pair, Toggle: true, Optional: true},
		}}, func(_ context.Context, c Checked) (any, error) { return nil, nil })
	Register(Spec{Do: "teststatic.unit.start", Kind: "teststatic", Target: "unit", Params: []Param{{Name: "unit", Type: Name}},
		Static: func(v map[string]any) error {
			if !strings.HasSuffix(v["unit"].(string), ".service") {
				return errors.New("only a .service")
			}
			return nil
		}}, func(_ context.Context, c Checked) (any, error) { return nil, nil })
	Register(Spec{Do: "teststatic.term.open", Kind: "teststatic", Grant: "term", ModsOnly: "for mods only"},
		func(_ context.Context, c Checked) (any, error) { return nil, nil })
}

// What can be known of the values alone is refused by Check, for a config
// as it opens and for a mod as it asks, with the same words (#36).
func TestWhatCanBeKnownStaticallyIsChecked(t *testing.T) {
	mod := Asker{Mod: "m", Grants: map[string]map[string]string{"teststatic": {"look": "", "term": "", "x.timer": "", "x.service": ""}}}
	for _, c := range []struct {
		do   string
		args map[string]any
		want string // "" passes
	}{
		{"teststatic.look.gaps", map[string]any{"set": []any{5.0, 10.0}}, ""},
		{"teststatic.look.gaps", nil, "teststatic.look.gaps: give set or toggle, one of them"},
		{"teststatic.look.gaps", map[string]any{"set": []any{5.0, 10.0}, "toggle": []any{[]any{0.0, 0.0}, []any{1.0, 1.0}}}, "give set or toggle, one of them"},
		{"teststatic.look.gaps", map[string]any{"set": []any{51.0, 10.0}}, "teststatic.look.gaps: set: in must be from 0 to 50"},
		{"teststatic.look.gaps", map[string]any{"set": []any{5.0, 100.0}}, ""},
		{"teststatic.look.gaps", map[string]any{"set": []any{5.0, 101.0}}, "set: out must be from 0 to 100"},
		{"teststatic.unit.start", map[string]any{"unit": "x.timer"}, "teststatic.unit.start: only a .service"},
		{"teststatic.unit.start", map[string]any{"unit": "x.service"}, ""},
	} {
		for _, from := range []Asker{{Config: true}, mod} {
			_, err := Check(Request{Do: c.do, Args: c.args}, from)
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("%s %v (config %v): %v, want %q", c.do, c.args, from.Config, err, c.want)
			}
		}
	}
	if _, err := Check(Request{Do: "teststatic.term.open"}, Asker{Config: true}); err == nil || err.Error() != "teststatic.term.open: for mods only" {
		t.Errorf("config: %v", err)
	}
	if _, err := Check(Request{Do: "teststatic.term.open"}, mod); err != nil {
		t.Errorf("mod: %v", err)
	}
}

// A name that is not one says why: too long, empty, a leading -, or what
// it is made of.
func TestANameSaysWhyItIsNotOne(t *testing.T) {
	for s, want := range map[string]string{
		strings.Repeat("a", NameMax+1): "at most 128 long, not 129",
		"":                             "not empty",
		"-x":                           "does not start with -",
		"a b":                          "letters, digits and _ . - @ : only",
		"eDP-1":                        "",
	} {
		err := NameError(s)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, want %q", s, err, want)
		}
	}
	if _, err := Check(Request{Do: "testunit.start", Args: map[string]any{"unit": strings.Repeat("a", 200)}}, mine); err == nil || !strings.Contains(err.Error(), "at most 128 long") {
		t.Error(err)
	}
}

// A malformed OneOf or Elems is no Spec.
func TestMalformedStaticSpecs(t *testing.T) {
	for _, s := range []Spec{
		{Do: "x.y", Kind: "x", Grant: "y", OneOf: [][]string{{"a"}}, Params: []Param{{Name: "a", Type: Bool, Optional: true}}},
		{Do: "x.y", Kind: "x", Grant: "y", OneOf: [][]string{{"a", "b"}}, Params: []Param{{Name: "a", Type: Bool, Optional: true}, {Name: "b", Type: Bool}}},
		{Do: "x.y", Kind: "x", Grant: "y", Params: []Param{{Name: "a", Type: Int, Max: 10, Len: 2, Elems: []Elem{{Name: "in", Max: 10}}}}},
		{Do: "x.y", Kind: "x", Grant: "y", Params: []Param{{Name: "a", Type: Int, Max: 10, Len: 1, Elems: []Elem{{Name: "in", Max: 11}}}}},
	} {
		if err := s.valid(); err == nil {
			t.Errorf("%+v: valid", s)
		}
	}
}

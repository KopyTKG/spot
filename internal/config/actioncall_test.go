package config

import (
	"context"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// A fake kind: the real ones register from packages of their own.
func init() {
	action.Register(action.Spec{Do: "fakeconf.look.gaps", Kind: "fakeconf", Grant: "look", Params: []action.Param{
		{Name: "set", Type: action.Int, Min: 0, Max: 50, Len: 2, Optional: true},
		{Name: "toggle", Type: action.Int, Min: 0, Max: 50, Len: 2, Toggle: true, Optional: true},
	}}, func(context.Context, action.Checked) (any, error) { return nil, nil })
}

// checkWith sets CheckAction as package ui does, for the test.
func checkWith(t *testing.T) {
	old := CheckAction
	CheckAction = func(do string, args map[string]any) error {
		_, err := action.Check(action.Request{Do: do, Args: args}, action.Asker{Config: true})
		return err
	}
	t.Cleanup(func() { CheckAction = old })
}

func menuWith(entry string) string {
	return "[[page.main.entry]]\nlabel = \"Gaps\"\n" + entry + "\n"
}

// A menu entry and a button name an action as an action; one that is not
// there, or whose arguments are not its own, fails to open, naming the entry.
func TestAnActionIsCheckedWhenTheConfigOpens(t *testing.T) {
	checkWith(t)
	c, err := ParseConfig([]byte(menuWith(`action = { do = "fakeconf.look.gaps", toggle = [[5, 10], [0, 0]] }`)), noEnv)
	if err != nil {
		t.Fatal(err)
	}
	a := c.Pages["main"].Entry[0].Action
	if a.Do() != "fakeconf.look.gaps" || len(a.Args()) != 1 || a.Args()["toggle"] == nil {
		t.Errorf("%#v", a)
	}
	if _, ok := a["do"]; !ok {
		t.Error("Args took do away from the entry's own")
	}
	if _, err := ParseConfig([]byte("[[items]]\ntype = \"button\"\nlabel = \"Gaps\"\nclose = true\naction = { do = \"fakeconf.look.gaps\", set = [0, 0] }\n"), noEnv); err != nil {
		t.Errorf("button: %v", err)
	}
	for entry, want := range map[string]string{
		`action = { do = "fakeconf.look.nothing" }`:                     `page "main", entry 1 ("Gaps"): action: no action "fakeconf.look.nothing"`,
		`action = { do = "fakeconf.look.gaps", set = [5, 99] }`:         `entry 1 ("Gaps"): action: fakeconf.look.gaps: set: must be from 0 to 50`,
		`action = { do = "fakeconf.look.gaps", exec = "rm -rf ~" }`:     `no parameter "exec"`,
		`action = { set = [1, 1] }`:                                     `do = "<kind>.<action>"`,
		`action = { do = 5 }`:                                           `do = "<kind>.<action>"`,
		"action = { do = \"fakeconf.look.gaps\" }\nexec = \"true\"":     "exactly one of page, exec, terminal, open, dialog, action",
		"action = { do = \"fakeconf.look.gaps\" }\nhold = true":         "hold goes with terminal",
		"heading = \"x\"\naction = { do = \"fakeconf.look.gaps\" }":     "a heading takes no other keys",
		"action = { do = \"fakeconf.look.gaps\" }\nconfirm = \"Sure?\"": "",
	} {
		_, err := ParseConfig([]byte(menuWith(entry)), noEnv)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s:\n  %v\n  want %q", entry, err, want)
		}
	}
	for item, want := range map[string]string{
		"type = \"button\"\nlabel = \"x\"\nexec = \"true\"\naction = { do = \"fakeconf.look.gaps\" }": "exactly one of exec, call and action",
		"type = \"button\"\nlabel = \"x\"\naction = { do = \"nope.x\" }":                              `item "": action: no action "nope.x"`,
		"type = \"switch\"\nid = \"s\"\naction = { do = \"fakeconf.look.gaps\" }":                     "exec, action and close only apply to a button",
	} {
		_, err := ParseConfig([]byte("[[items]]\n"+item+"\n"), noEnv)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s:\n  %v\n  want %q", item, err, want)
		}
	}
}

// Where nothing can check an action, a config naming one does not open.
func TestNoActionPassesUnchecked(t *testing.T) {
	old := CheckAction
	CheckAction = nil
	t.Cleanup(func() { CheckAction = old })
	_, err := ParseConfig([]byte(menuWith(`action = { do = "fakeconf.look.gaps" }`)), noEnv)
	if err == nil || !strings.Contains(err.Error(), "no action can be checked here") {
		t.Errorf("%v", err)
	}
}

// What Check knows of the values alone keeps a config from opening: neither
// set nor toggle, a mod's action, each named the way a mod is told (#36).
func TestAConfigWithAnActionThatCanNeverWorkDoesNotOpen(t *testing.T) {
	checkWith(t)
	for entry, want := range map[string]string{
		`action = { do = "fakeconf.one.gaps" }`:                           `entry 1 ("Gaps"): action: fakeconf.one.gaps: give set or toggle, one of them`,
		`action = { do = "fakeconf.one.gaps", set = 1, toggle = [1, 2] }`: "give set or toggle, one of them",
		`action = { do = "fakeconf.one.gaps", set = 1 }`:                  "",
		`action = { do = "fakeconf.term.open" }`:                          "fakeconf.term.open: it is for mods",
	} {
		_, err := ParseConfig([]byte(menuWith(entry)), noEnv)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s:\n  %v\n  want %q", entry, err, want)
		}
	}
}

func init() {
	action.Register(action.Spec{Do: "fakeconf.one.gaps", Kind: "fakeconf", Grant: "one", OneOf: [][]string{{"set", "toggle"}}, Params: []action.Param{
		{Name: "set", Type: action.Int, Min: 0, Max: 50, Optional: true},
		{Name: "toggle", Type: action.Int, Min: 0, Max: 50, Toggle: true, Optional: true},
	}}, func(context.Context, action.Checked) (any, error) { return nil, nil })
	action.Register(action.Spec{Do: "fakeconf.term.open", Kind: "fakeconf", Grant: "term", ModsOnly: "it is for mods"},
		func(context.Context, action.Checked) (any, error) { return nil, nil })
}

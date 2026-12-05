package modd

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/action/system"
	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/mod"
)

func init() {
	action.Register(action.Spec{Do: "notify.fake.echo", Kind: "notify", Grant: "fakeecho", Read: true, Params: []action.Param{
		{Name: "n", Type: action.Int, Min: 0, Max: 9},
		{Name: "text", Type: action.Text, Optional: true},
	}}, func(_ context.Context, c action.Checked) (any, error) {
		text, _ := c.Values["text"].(string)
		return []any{map[string]any{"n": c.Values["n"], "len": len(text)}}, nil
	})
	action.Register(action.Spec{Do: "notify.fake.other", Kind: "notify", Grant: "fakeother"},
		func(context.Context, action.Checked) (any, error) { return "should not be", nil })
}

// A mod asks through its real host; the daemon does what its approval grants
// and refuses the rest, and the audit log has both, without the text (F1, F9).
func TestAnActionThroughARealHost(t *testing.T) {
	f := newFixture(t)
	f.write("mods/m/mod.toml", "[permissions.notify]\nfakeecho='to show it'\n")
	f.write("mods/m/init.lua", `
spot.on("echo", function()
  local r = spot.act("notify.fake.echo", { n = 3, text = "private words" })
  return r[1].n * 10 + r[1].len
end)
spot.on("other", function() local ok, err = pcall(function() return spot.act("notify.fake.other") end) return err end)
spot.on("many", function()
  local refused = 0
  for i = 1, 70 do if not pcall(function() return spot.act("notify.fake.echo", { n = 1 }) end) then refused = refused + 1 end end
  return refused
end)
`)
	f.approve()
	if got, err := f.Call("m.echo", nil); err != nil || string(got) != "43" {
		t.Errorf("granted: %s %v", got, err)
	}
	if got, err := f.Call("m.other", nil); err != nil || !strings.Contains(string(got), "has no permissions.notify fakeother") {
		t.Errorf("not granted: %s %v", got, err)
	}
	// The bound is per message: a call under it after others is fine.
	if got, err := f.Call("m.echo", nil); err != nil || string(got) != "43" {
		t.Errorf("the bound is per message: %s %v", got, err)
	}
	// Past it the host is stopped, as any mod that breaks its contract, and
	// tried again later.
	if got, err := f.Call("m.many", nil); err == nil || !strings.Contains(err.Error(), "more than 64 actions") {
		t.Errorf("past the bound: %s %v", got, err)
	}
	b, _ := os.ReadFile(AuditPath(f.store, "m"))
	log := string(b)
	if !strings.Contains(log, `action   "action notify.fake.echo n=3"`) || !strings.Contains(log, `refused  "action notify.fake.other: notify.fake.other: mod m has no permissions.notify fakeother"`) ||
		strings.Count(log, "more than 64 actions") != 1 || strings.Contains(log, "private") {
		t.Errorf("audit log:\n%s", log)
	}
}

func TestTheAskerIsTheApprovalsActionTables(t *testing.T) {
	a := Asker("m", &approval.Record{Permissions: &mod.Permissions{
		Run: map[string]string{"/usr/bin/x": "r"}, Hyprland: map[string]string{"look": "l"}, Service: map[string]string{"hypridle.service": "s"}}})
	if a.Mod != "m" || a.Config || a.Parser || len(a.Grants) != 2 || a.Grants["hyprland"]["look"] != "l" || a.Grants["service"]["hypridle.service"] != "s" {
		t.Errorf("%+v", a)
	}
	if a := Asker("m", nil); len(a.Grants) != 0 || a.Config {
		t.Errorf("%+v", a)
	}
}

// What any approved mod may write is what the actions that start something
// outside the sandbox refuse, whichever mod asks (#36 review).
func TestWritableIsEveryApprovedMods(t *testing.T) {
	f := newFixture(t)
	f.write("mods/m/mod.toml", "[permissions.write]\n'~/.local/bin' = 'to put its tool there'\n")
	f.write("mods/m/init.lua", "\n")
	f.approve()
	got, err := Writable(f.store)
	if err != nil || len(got) != 1 || got[0] != f.store.Home+"/.local/bin" {
		t.Errorf("%q %v", got, err)
	}
	// The actions are told, and paths mean what the store says they mean.
	was, wasEnv := system.Writable, system.Getenv
	t.Cleanup(func() { system.Writable, system.Getenv = was, wasEnv })
	SetActions(f.store)
	if got, err := system.Writable(); err != nil || len(got) != 1 || system.Getenv("HOME") != f.store.Home {
		t.Errorf("%q %v %s", got, err, system.Getenv("HOME"))
	}
	Unknown(errors.New("no store"))
	if _, err := system.Writable(); err == nil {
		t.Error("unknown is known")
	}
}

package modd

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/action/root"
	"gitlab.com/KopyTKG/spot/internal/action/system"
	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/mod"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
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

// A root command through a real host: the daemon builds its words from the
// approval and the checked values, hands them to the escalator as words of
// their own, and the audit log has the command in full and how it ended
// (#37). The mod gets an id, and is told by it how the command ended.
func TestARootCommandThroughARealHost(t *testing.T) {
	f := newFixture(t)
	d := t.TempDir()
	os.Chmod(d, 0o700)
	was, wasBy, wasAudit, wasEnded, wasWritable := escalate.Escalator, escalate.By, root.Audit, root.Ended, system.Writable
	t.Cleanup(func() {
		escalate.Escalator, escalate.By, root.Audit, root.Ended, system.Writable = was, wasBy, wasAudit, wasEnded, wasWritable
	})
	escalate.Escalator, escalate.By = d+"/escalate", rootonly.Check{Owner: os.Getuid(), Top: d}
	os.WriteFile(escalate.Escalator, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '[%s]' \"$a\"; done > "+d+"/args\nexit 4\n"), 0o755)
	os.WriteFile(d+"/ufw", []byte("#!/bin/sh\n"), 0o755)
	f.write("mods/m/mod.toml", `
[[permissions.root]]
name    = "delete"
command = ["`+d+`/ufw", "delete", "allow", "{port}/{proto}"]
port    = "port"
proto   = ["tcp", "udp"]
reason  = "delete a rule"
`)
	f.write("mods/m/init.lua", `
local ended = "none"
spot.on("delete", function() return spot.act("root.run", { name = "delete", port = 22, proto = "tcp" }) end)
spot.on("bad", function() local ok, err = pcall(function() return spot.act("root.run", { name = "delete", port = 22, proto = "tcp; reboot" }) end) return err end)
spot.on("root_ended", function(args) ended = table.concat(args, " ") end)
spot.on("ended", function() return ended end)
`)
	f.approve()
	SetActions(f.store)
	id, err := f.Call("m.delete", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.Call("m.bad", nil); err != nil || !strings.Contains(string(got), "proto: must be one of tcp, udp") {
		t.Errorf("%s %v", got, err)
	}
	var got string
	for range 300 {
		b, _ := f.Call("m.ended", nil)
		if got = string(b); got != `"none"` {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if want := `"` + string(id) + ` delete 4 false ended"`; got != want {
		t.Errorf("the mod was told %s, want %s", got, want)
	}
	b, _ := os.ReadFile(AuditPath(f.store, "m"))
	log := string(b)
	for _, want := range []string{
		`action   "action root.run name=delete"`,
		`root     "started (` + string(id) + `): ` + d + `/ufw delete allow 22/tcp"`,
		`root     "ended (` + string(id) + `), status 4 (refused, a wrong password, or the command failed): ` + d + `/ufw delete allow 22/tcp"`,
		`refused  "action root.run: root.run: proto: must be one of tcp, udp"`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("missing %s in the audit log:\n%s", want, log)
		}
	}
	if b, _ := os.ReadFile(d + "/args"); string(b) != "[m][delete a rule][--]["+d+"/ufw][delete][allow][22/tcp]" {
		t.Errorf("%s", b)
	}
	// Nobody else may say that a root command ended.
	if _, err := f.Call("m.root_ended", []string{"1", "delete", "0", "true", "ended"}); err == nil || !strings.Contains(err.Error(), "only spot makes this request") {
		t.Errorf("a forged end: %v", err)
	}
}

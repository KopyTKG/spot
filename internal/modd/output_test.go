package modd

import (
	"os"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action/root"
	"gitlab.com/KopyTKG/spot/internal/action/system"
	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// What a root command whose entry says output = true prints reaches the mod
// through a real host: it reads it with root.output when root_ended says the
// command ended; its error output does not, and the audit log says how much
// was kept, not what (#67).
func TestARootCommandsOutputThroughARealHost(t *testing.T) {
	f := newFixture(t)
	d := t.TempDir()
	os.Chmod(d, 0o700)
	was, wasBy, wasAudit, wasEnded, wasWritable := escalate.Escalator, escalate.By, root.Audit, root.Ended, system.Writable
	t.Cleanup(func() {
		escalate.Escalator, escalate.By, root.Audit, root.Ended, system.Writable = was, wasBy, wasAudit, wasEnded, wasWritable
	})
	escalate.Escalator, escalate.By = d+"/escalate", rootonly.Check{Owner: os.Getuid(), Top: d}
	os.WriteFile(escalate.Escalator, []byte("#!/bin/sh\necho 'tcp LISTEN 0 0 *:22'\necho 'udp UNCONN 0 0 *:53'\necho secret >&2\n"), 0o755)
	os.WriteFile(d+"/ss", []byte("#!/bin/sh\n"), 0o755)
	f.write("mods/m/mod.toml", `
[[permissions.root]]
name    = "sockets"
command = ["`+d+`/ss", "-H", "-tunap"]
output  = true
reason  = "show every socket's process"
`)
	f.write("mods/m/init.lua", `
local rows = "none"
spot.on("sockets", function() return spot.act("root.run", { name = "sockets" }) end)
spot.on("root_ended", function(args)
  local out = spot.act("root.output", { name = args[2], id = tonumber(args[1]) })
  rows = out.text .. tostring(out.cut)
end)
spot.on("rows", function() return rows end)
`)
	f.approve()
	SetActions(f.store)
	id, err := f.Call("m.sockets", nil)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for range 300 {
		b, _ := f.Call("m.rows", nil)
		if got = string(b); got != `"none"` {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if want := `"tcp LISTEN 0 0 *:22\nudp UNCONN 0 0 *:53\nfalse"`; got != want {
		t.Errorf("the mod read %s, want %s", got, want)
	}
	b, _ := os.ReadFile(AuditPath(f.store, "m"))
	log := string(b)
	for _, want := range []string{
		`root     "output (` + string(id) + `): 40 bytes, kept for the mod"`,
		`action   "action root.output name=sockets id=` + string(id) + `"`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("missing %s in the audit log:\n%s", want, log)
		}
	}
	if strings.Contains(log, "LISTEN") || strings.Contains(log, "secret") {
		t.Errorf("the output is in the audit log:\n%s", log)
	}
}

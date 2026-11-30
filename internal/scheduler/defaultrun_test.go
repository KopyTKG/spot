package scheduler

import (
	"os"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func TestDefaultRun(t *testing.T) {
	dir := t.TempDir()
	build := func(toml string, env ...string) *Job {
		t.Helper()
		os.WriteFile(dir+"/d.toml", []byte(toml), 0o600)
		j, err := BuildJob(protocol.Request{Config: dir + "/d.toml", Env: append(os.Environ(), env...), Dir: dir}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	item := func(typ, run string) string {
		return "[[items]]\ntype='" + typ + "'\nid='v'\ndefault_run='''" + run + "'''\n"
	}
	// The last line; what it holds is text, whatever it looks like.
	j := build(item("field", `printf 'noise\n$(touch PWNED)\n\n'`))
	if got := j.Cfg.Items[0].DefaultString(); got != "$(touch PWNED)" {
		t.Errorf("%q", got)
	}
	if _, err := os.Stat(dir + "/PWNED"); err == nil {
		t.Error("the output was run")
	}
	if got := build(item("text", `printf 'a\nb\n'`)).Cfg.Items[0].DefaultString(); got != "a\nb" {
		t.Errorf("text: %q", got)
	}
	if it := build(item("scale", "echo 42")).Cfg.Items[0]; it.ScaleDefault() != 42 {
		t.Error(it.ScaleDefault())
	}
	// A failure leaves it empty and says why.
	it := build(item("field", "echo half; echo gone >&2; exit 3")).Cfg.Items[0]
	if it.Default != nil || !strings.Contains(it.DefaultNote, "gone") {
		t.Errorf("%v %q", it.Default, it.DefaultNote)
	}
	// The caller's word wins, and the command is not run.
	it = build(item("field", "touch RAN; echo no"), "SPOT_DEFAULT_V=mine").Cfg.Items[0]
	if _, err := os.Stat(dir + "/RAN"); err == nil || it.DefaultString() != "mine" {
		t.Error("ran although overridden", it.Default)
	}
	for _, bad := range []string{item("password", "x"), item("switch", "x"), item("field", "x") + "default='y'\n"} {
		os.WriteFile(dir+"/d.toml", []byte(bad), 0o600)
		if _, err := BuildJob(protocol.Request{Config: dir + "/d.toml", Env: os.Environ(), Dir: dir}, nil); err == nil {
			t.Error(bad)
		}
	}
}

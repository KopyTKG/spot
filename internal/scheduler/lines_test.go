package scheduler

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func TestRowsFromACommandsLines(t *testing.T) {
	dir := t.TempDir()
	build := func(run string) *Job {
		t.Helper()
		toml := "[[items]]\ntype='list'\nid='l'\nrun='''" + run + "'''\n"
		if err := os.WriteFile(dir+"/d.toml", []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
		j, err := BuildJob(protocol.Request{Config: dir + "/d.toml", Env: os.Environ(), Dir: dir}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	// What the command prints is text, whatever it looks like.
	j := build(`printf '%s\n' one '$(id)' -x`)
	if got := j.Cfg.Items[0].Options; !slices.Equal(got, []string{"one", "$(id)", "-x"}) {
		t.Errorf("%q", got)
	}
	j = build(`echo gone >&2; exit 3`)
	if it := j.Cfg.Items[0]; !strings.Contains(it.Note, "gone") || len(it.Options) != 0 {
		t.Errorf("a failing command: %q %q", it.Options, it.Note)
	}

	rows, note := Fetch(nil, "", `printf 'Home\t/home\nplain\n\nodd\t\n'`, "", os.Environ(), dir, nil)
	var got []string
	for _, r := range rows {
		got = append(got, r.Label+"="+r.Key)
	}
	if note != "" || !slices.Equal(got, []string{"Home=/home", "plain=plain", "odd=odd"}) {
		t.Errorf("menu rows: %q %q", got, note)
	}
}

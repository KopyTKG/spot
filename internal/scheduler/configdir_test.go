package scheduler

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func TestConfigDir(t *testing.T) {
	real, link := t.TempDir(), filepath.Join(t.TempDir(), "setup")
	real, _ = filepath.EvalSymlinks(real)
	os.WriteFile(real+"/helper.sh", []byte("#!/bin/sh\necho from-helper\n"), 0o700)
	os.WriteFile(real+"/d.toml", []byte("[[items]]\ntype='list'\nid='l'\nrun='\"$SPOT_CONFIG_DIR/helper.sh\"; echo \"$SPOT_CONFIG_DIR\"'\n"), 0o600)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "SPOT_CONFIG_DIR=/inherited/from/a/parent")
	// Called from elsewhere, through a link.
	j, err := BuildJob(protocol.Request{Config: link + "/d.toml", Env: env, Dir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := j.Cfg.Items[0].Options; !slices.Equal(got, []string{"from-helper", real}) {
		t.Errorf("%q", got)
	}
	n := 0
	for _, kv := range j.Env {
		if strings.HasPrefix(kv, ConfigDirVar+"=") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d of it", n)
	}
	// What is no file has no folder, and keeps nobody else's.
	if got := withConfigDir(env, "/dev/null"); slices.ContainsFunc(got, func(kv string) bool { return strings.HasPrefix(kv, ConfigDirVar+"=") }) {
		t.Error("inherited")
	}
}

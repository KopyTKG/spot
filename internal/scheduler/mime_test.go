package scheduler

import (
	"os"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func TestAboutTheTarget(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(dir+"/bin", 0o700)
	// A stand-in: what it is asked is only ever an argument.
	os.WriteFile(dir+"/bin/xdg-mime", []byte("#!/bin/sh\ncase $2 in filetype) echo \"$3\" >> "+dir+"/asked; echo text/markdown;; default) echo ed.desktop;; esac\n"), 0o700)
	nasty := "a '$(touch PWNED)'.md"
	os.WriteFile(dir+"/"+nasty, nil, 0o600)
	os.WriteFile(dir+"/d.toml", []byte("[apps]\nrank='mime'\n[[items]]\ntype='apps'\nid='a'\n"), 0o600)
	env := []string{"PATH=" + dir + "/bin:/usr/bin:/bin", "SPOT_TARGET=" + nasty, "SPOT_MIME_DEFAULT=inherited"}
	j, err := BuildJob(protocol.Request{Config: dir + "/d.toml", Env: env, Dir: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := protocol.EnvLookup(j.Env)
	mime, _ := get("SPOT_MIME")
	def, _ := get("SPOT_MIME_DEFAULT")
	if mime != "text/markdown" || def != "ed.desktop" {
		t.Errorf("%q %q", mime, def)
	}
	if b, _ := os.ReadFile(dir + "/asked"); string(b) != dir+"/"+nasty+"\n" {
		t.Errorf("asked about %q", b)
	}
	if _, err := os.Stat(dir + "/PWNED"); err == nil {
		t.Error("the name was run")
	}
	// Without a target nothing is asked, and nothing inherited is kept.
	j, _ = BuildJob(protocol.Request{Config: dir + "/d.toml", Env: env[:1], Dir: dir}, nil)
	if _, ok := protocol.EnvLookup(j.Env)("SPOT_MIME"); ok {
		t.Error("a type of nothing")
	}
}

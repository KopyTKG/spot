package config

import (
	"errors"
	"testing"
)

func TestWindow(t *testing.T) {
	cfg, err := ParseConfig([]byte("window=true\n[[items]]\ntype='field'\nid='a'\n"), noEnv)
	if err != nil || !cfg.Window || cfg.Submits() {
		t.Errorf("%v %+v", err, cfg)
	}
	if _, err := ParseConfig([]byte("window=true\n[[items]]\ntype='password'\nid='a'\n"), noEnv); !errors.Is(err, ErrPasswordWindow) {
		t.Errorf("a password in a window: %v", err)
	}
	for _, s := range []string{"stdout='x'", "exec='x'", "format='json'", "copy='x'", "call='m.r'"} {
		cfg, err := ParseConfig([]byte("[[items]]\ntype='field'\nid='a'\n[submit]\n"+s), noEnv)
		if err != nil || !cfg.Submits() {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestBackend(t *testing.T) {
	item := "\n[[items]]\ntype='info'\nid='a'\nfrom='b.x'\n"
	if cfg, err := ParseConfig([]byte("[backend]\nname='b'\nrun='x'"+item), noEnv); err != nil || cfg.Backend.Name != "b" {
		t.Error(err)
	}
	for _, bad := range []string{"name='B'\nrun='x'", "name='a.b'\nrun='x'", "run='x'", "name='b'", "name='b'\nrun=' '"} {
		if _, err := ParseConfig([]byte("[backend]\n"+bad+item), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

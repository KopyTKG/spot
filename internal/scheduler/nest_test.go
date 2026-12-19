package scheduler

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func reply(j *Job) int {
	select {
	case r := <-j.Reply:
		return r.Code
	default:
		return -1
	}
}

func TestNest(t *testing.T) {
	back := protocol.Response{Code: protocol.ExitBack}
	done := protocol.Response{Code: protocol.ExitSubmitted}
	cancel := protocol.Response{Code: protocol.ExitCancelled}

	s, p, _ := newTestScheduler()
	menu, child := mkJob("menu"), mkJob("child")
	s.Enqueue(menu)
	if !s.Nest(menu, child) || s.Cur != child {
		t.Fatal("not nested")
	}
	// Back returns to the menu, which has not answered its caller yet.
	s.Complete(child, back)
	if s.Cur != menu || reply(menu) != -1 || !slices.Contains(p.log, "resume:menu") {
		t.Fatal(p.log)
	}
	// Any other end of a child ends the menu too, with 0, as before.
	for _, r := range []protocol.Response{done, cancel} {
		s, p, _ = newTestScheduler()
		menu, child = mkJob("menu"), mkJob("child")
		grand := mkJob("grand")
		next := mkJob("next")
		s.Enqueue(menu)
		s.Nest(menu, child)
		s.Nest(child, grand)
		s.Enqueue(next)
		s.Complete(grand, r)
		if reply(menu) != protocol.ExitSubmitted || reply(child) != protocol.ExitSubmitted || s.Cur != next || slices.Contains(p.log, "resume:menu") {
			t.Fatal(r.Code, p.log)
		}
	}
	// Only what is on screen can open something.
	s, _, _ = newTestScheduler()
	a, b := mkJob("a"), mkJob("b")
	s.Enqueue(a)
	s.Enqueue(b)
	if s.Nest(b, mkJob("c")) {
		t.Error("a waiting dialog opened one")
	}
	// A caller that gives up on the menu leaves the child on screen.
	child = mkJob("child")
	s.Nest(a, child)
	s.Complete(a, cancel)
	if s.Cur != child {
		t.Fatal("child gone")
	}
	s.Complete(child, back)
	if s.Cur != b {
		t.Error("not on to the next", s.Cur)
	}
}

// The menu's key pressed while something it opened is up closes all of it.
func TestNestToggle(t *testing.T) {
	s, _, _ := newTestScheduler()
	toggled := func(name string) *Job {
		j := mkJob(name)
		j.Cfg = &config.Config{Toggle: true}
		return j
	}
	menu, child, again := toggled("menu"), mkJob("child"), toggled("menu")
	s.Enqueue(menu)
	s.Nest(menu, child)
	s.Enqueue(again)
	if s.Cur != nil || len(s.stack)+len(s.queue) != 0 || reply(again) != protocol.ExitCancelled || reply(menu) == -1 {
		t.Error(s.Cur, len(s.stack), len(s.queue))
	}
}

func TestChild(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/other.toml", []byte("[[items]]\ntype='field'\nid='a'\n"), 0o600)
	os.WriteFile(dir+"/pw.toml", []byte("[[items]]\ntype='password'\nid='p'\n"), 0o600)
	parent := mkJob("m")
	parent.Config, parent.Env, parent.Dir = dir+"/menu.toml", []string{"HOME=/home/x", "SPOT_TITLE=t", "SPOT_DEFAULT_A=1", "KEEP=1", "SPOT_CONFIG_DIR=/p"}, dir
	req := ChildRequest(parent, "other.toml")
	if req.Config != dir+"/other.toml" || !req.Back || strings.Join(req.Env, " ") != "HOME=/home/x KEEP=1 SPOT_CONFIG_DIR=/p" {
		t.Errorf("%+v", req)
	}
	j, err := Child(req, nil)
	if err != nil || j.Back == nil || j.Back.Cmd != "" {
		t.Fatal(err, j.Back)
	}
	if got := OpenedPath("/a/m.toml", "~/x.toml", parent.Env); got != "/home/x/x.toml" {
		t.Error(got)
	}
	if _, err := Child(ChildRequest(parent, "pw.toml"), nil); !errors.Is(err, ErrOwnProcess) {
		t.Error(err)
	}
	// A window is not shown in an overlay; what a window opens is, as far as it
	// asks for no password, shown in it.
	if err := os.WriteFile(filepath.Join(filepath.Dir(parent.Config), "win.toml"), []byte("window=true\n[[items]]\ntype='field'\nid='a'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Child(ChildRequest(parent, "win.toml"), nil); !errors.Is(err, ErrOwnProcess) {
		t.Errorf("a window from an overlay: %v", err)
	}
	inWindow := ChildRequest(parent, "win.toml")
	inWindow.Window = true
	if j, err := Child(inWindow, nil); err != nil || !j.Cfg.Window {
		t.Errorf("a window from a window: %v", err)
	}
	inWindow.Config = filepath.Join(filepath.Dir(parent.Config), "pw.toml")
	if _, err := Child(inWindow, nil); !errors.Is(err, ErrOwnProcess) {
		t.Errorf("a password from a window: %v", err)
	}
	// A backend ends with the process of its dialog, so it has one of its own.
	ran := filepath.Join(filepath.Dir(parent.Config), "ran")
	if err := os.WriteFile(filepath.Join(filepath.Dir(parent.Config), "backend.toml"), []byte("[backend]\nname='b'\nrun='touch "+ran+"'\n[[items]]\ntype='info'\nid='a'\nfrom='b.x'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	withBackend := ChildRequest(parent, "backend.toml")
	withBackend.Window = true
	if _, err := Child(withBackend, nil); !errors.Is(err, ErrOwnProcess) {
		t.Errorf("a backend inside another dialog: %v", err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the backend was started all the same")
	}
	if _, err := Child(ChildRequest(parent, "gone.toml"), nil); err == nil {
		t.Error("a missing file")
	}
}

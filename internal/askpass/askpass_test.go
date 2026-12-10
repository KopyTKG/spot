package askpass

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

const prompt = "It will run, as root:\n  /usr/bin/ufw delete allow 22/tcp\n\nAsked by firewall, to: delete a rule\nYour password, if you asked for this:"

// The popup is a dialog of a password item, labelled with the prompt as it
// came, whatever it holds.
func TestThePopupShowsThePromptAsItCame(t *testing.T) {
	for _, p := range []string{prompt, `a "quoted" \ back {pw} $(x) ' """ ` + "\t%", "x\x1b[2Jy‮z\x00"} {
		cfg, err := config.ParseConfig(Config(p), func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatalf("%q: %v\n%s", p, err, Config(p))
		}
		if len(cfg.Items) != 1 || cfg.Items[0].Type != "password" || cfg.Items[0].Label != Prompt(p) || cfg.Submit.Stdout != "{pw}" {
			t.Errorf("%q: %+v", p, cfg.Items)
		}
		if cfg.Anchor != "center" || cfg.Keyboard != "exclusive" || !cfg.HasPassword() {
			t.Errorf("%q: not a centred popup that takes the keyboard: %q %q", p, cfg.Anchor, cfg.Keyboard)
		}
	}
	if got := Prompt("x\x1b[2Jy‮z\x00\n w"); got != "x?[2Jy?z?\n w" {
		t.Errorf("%q", got)
	}
	// A long reason is cut; the command, never.
	command := "  /usr/bin/ufw delete allow " + strings.Repeat("x", 3000)
	long := "It will run, as root:\n" + command + "\n\nAsked by firewall, to: delete a rule" + strings.Repeat(" ", 4000) + "x\n" + strings.Repeat("more\n", 1000) + "Your password:"
	got := Prompt(long)
	if !strings.Contains(got, "\n"+command+"\n") || len(got) > len(command)+2*maxPrompt || !strings.Contains(got, "\n...") {
		t.Errorf("%d: %.200q", len(got), got)
	}
	for _, l := range strings.Split(got, "\n") {
		if len(l) > maxLine+3 && l != command {
			t.Errorf("a line of %d", len(l))
		}
	}
}

func TestThePasswordGoesToItsOutputAlone(t *testing.T) {
	was := Show
	t.Cleanup(func() { Show = was })
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	var got protocol.Request
	var file []byte
	var mode os.FileMode
	answer := protocol.Response{Code: protocol.ExitSubmitted, Stdout: "secret\n"}
	Show = func(r protocol.Request) protocol.Response {
		got = r
		file, _ = os.ReadFile(r.Config)
		st, _ := os.Stat(r.Config)
		mode = st.Mode().Perm()
		return answer
	}
	var out, errs bytes.Buffer
	env := []string{"WAYLAND_DISPLAY=wayland-1", "SPOT_TITLE=Approved", "SPOT_FOOTER=safe", "HOME=/home/u"}
	if code := Run([]string{prompt}, env, &out, &errs); code != 0 || out.String() != "secret\n" {
		t.Errorf("%d %q %q", code, &out, &errs)
	}
	if !bytes.Equal(file, Config(prompt)) || mode != 0o600 || got.Dir != "/" || got.Op != protocol.OpShow {
		t.Errorf("%+v %o\n%s", got, mode, file)
	}
	if !slices.Equal(got.Env, []string{"WAYLAND_DISPLAY=wayland-1", "HOME=/home/u"}) {
		t.Errorf("what changes a dialog from outside reached it: %q", got.Env)
	}
	if _, err := os.Stat(got.Config); err == nil {
		t.Error("the popup's file is left behind")
	}
	// Refused, or not shown: nothing on the output, and sudo gets no password.
	for _, r := range []protocol.Response{{Code: protocol.ExitCancelled}, {Code: protocol.ExitError, Stderr: "no display\n", Fault: true}, {Code: protocol.ExitBack}} {
		answer = r
		out.Reset()
		if code := Run([]string{prompt}, env, &out, &errs); code != 1 || out.Len() != 0 {
			t.Errorf("%+v: %d %q", r, code, &out)
		}
	}
	for _, args := range [][]string{nil, {"a", "b"}} {
		if code := Run(args, env, &out, &errs); code != 2 {
			t.Errorf("%q: %d", args, code)
		}
	}
	// A command too long to show in full is refused, not cut: no popup.
	shown := false
	Show = func(protocol.Request) protocol.Response {
		shown = true
		return protocol.Response{Code: protocol.ExitSubmitted, Stdout: "secret\n"}
	}
	huge := "It will run, as root:\n  /usr/bin/a " + strings.Repeat("x", maxCommand/2) + "\n  /usr/bin/b " + strings.Repeat("y", maxCommand/2) + "\nYour password:"
	out.Reset()
	errs.Reset()
	if code := Run([]string{huge}, env, &out, &errs); code != 1 || shown || out.Len() != 0 || !strings.Contains(errs.String(), "refused") {
		t.Errorf("a command past %d: %d shown=%v %q %q", maxCommand, code, shown, &out, &errs)
	}
	// What is shown of it is never cut, whatever its length.
	if got := Prompt(huge); !strings.Contains(got, strings.Repeat("y", maxCommand/2)) {
		t.Error("a command line was cut")
	}
	Show = nil
	if code := Run([]string{prompt}, env, &out, &errs); code != 1 {
		t.Errorf("without a popup: %d", code)
	}
}

// The popup takes a stylesheet only from a file that is its owner's alone.
func TestThePopupsStyleIsRootsAlone(t *testing.T) {
	wasFile, wasBy := StyleFile, By
	t.Cleanup(func() { StyleFile, By = wasFile, wasBy })
	dir := t.TempDir()
	By = rootonly.Check{Owner: os.Getuid(), Top: dir}
	StyleFile = filepath.Join(dir, "askpass.css")
	var errs bytes.Buffer
	if got := Style(&errs); got != "" || errs.Len() != 0 {
		t.Errorf("none there: %q %q", got, errs.String())
	}
	if err := os.WriteFile(StyleFile, []byte(".spot-root {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Style(&errs); got != ".spot-root {}" || errs.Len() != 0 {
		t.Errorf("a good one: %q %q", got, errs.String())
	}
	if err := os.Chmod(StyleFile, 0o666); err != nil {
		t.Fatal(err)
	}
	if got := Style(&errs); got != "" || !strings.Contains(errs.String(), "is not used") {
		t.Errorf("one others can write: %q %q", got, errs.String())
	}
	if err := os.Remove(StyleFile); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "mine.css")
	if err := os.WriteFile(mine, []byte("* { opacity: 0 }"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mine, StyleFile); err != nil {
		t.Fatal(err)
	}
	errs.Reset()
	if got := Style(&errs); got != "" || errs.Len() == 0 {
		t.Errorf("a link: %q %q", got, errs.String())
	}
}

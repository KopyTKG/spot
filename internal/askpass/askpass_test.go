package askpass

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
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
	Show = nil
	if code := Run([]string{prompt}, env, &out, &errs); code != 1 {
		t.Errorf("without a popup: %d", code)
	}
}

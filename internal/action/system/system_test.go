package system

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
)

// fakes puts programs that record how they were run in a folder of their own
// and makes it binDir. Each line of the log is the program's path and its
// arguments, split by tabs. systemctl show prints the file "show"; wl-copy
// keeps its input in "copied"; wl-paste prints "clipboard", or fails
// without one.
func fakes(t *testing.T) (dir string, log func() []string) {
	t.Helper()
	dir = t.TempDir()
	logFile := filepath.Join(dir, "log")
	script := `#!/bin/sh
{ printf '%s' "$0"; for a in "$@"; do printf '\t%s' "$a"; done; echo; } >> ` + logFile + `
case "${0##*/}" in
systemctl) [ "$2" = show ] && cat ` + dir + `/show ;;
wl-copy) cat > ` + dir + `/copied ;;
wl-paste) [ -f ` + dir + `/clipboard ] || { echo "nothing copied: secret" >&2; exit 1; }; cat ` + dir + `/clipboard ;;
esac
exit 0
`
	for _, name := range []string{systemctl, wlCopy, wlPaste, xdgOpen, terminalStart, "htop", "python3", "notify-send"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := binDir
	binDir = dir
	t.Cleanup(func() { binDir = old })
	t.Setenv("PATH", dir+":"+os.Getenv("PATH")) // notify-send, found as internal/notify finds it
	t.Setenv("SPOT_NO_NOTIFY", "")
	return dir, func() []string {
		b, _ := os.ReadFile(logFile)
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
}

// home makes a home folder of its own, with the variables paths may name.
func home(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(v, "")
	}
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(h, "run"))
	return h
}

func mod(grants map[string]map[string]string) action.Asker {
	return action.Asker{Mod: "m", Grants: grants}
}

func do(from action.Asker, what string, args map[string]any) (any, error) {
	return action.Do(context.Background(), action.Request{Do: what, Args: args}, from)
}

// waitFor waits for n lines in the log: of a program started and not waited
// on.
func waitFor(t *testing.T, log func() []string, n int) []string {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if l := log(); len(l) >= n && l[0] != "" {
			return l
		}
	}
	t.Fatalf("the log has %q", log())
	return nil
}

func line(dir string, words ...string) string {
	words[0] = filepath.Join(dir, words[0])
	return strings.Join(words, "\t")
}

const unitFile = "/usr/lib/systemd/user/hypridle.service"

func showing(t *testing.T, dir, fragment, dropIns, execStart string) {
	t.Helper()
	show := "LoadState=loaded\nActiveState=active\nFragmentPath=" + fragment + "\nDropInPaths=" + dropIns +
		"\nExecStart={ path=" + execStart + " ; argv[]=" + execStart + " ; ignore_errors=no ; start_time=[n/a] ; stop_time=[n/a] ; pid=0 ; code=(null) ; status=0/0 }\n"
	if err := os.WriteFile(filepath.Join(dir, "show"), []byte(show), 0o644); err != nil {
		t.Fatal(err)
	}
}

const shown = "--property=LoadState,ActiveState,FragmentPath,DropInPaths,ExecCondition,ExecStartPre,ExecStart,ExecStartPost,ExecReload,ExecStop,ExecStopPost"

func TestServiceStartsOnlyAListedUnitWithItsNameOneWord(t *testing.T) {
	home(t)
	dir, log := fakes(t)
	showing(t, dir, unitFile, "", "/usr/bin/hypridle")
	m := mod(map[string]map[string]string{"service": {"hypridle.service": "idle"}})
	if _, err := do(m, "service.restart", map[string]any{"unit": "hypridle.service"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		line(dir, systemctl, "--user", "show", shown, "--", "hypridle.service"),
		line(dir, systemctl, "--user", "--no-ask-password", "restart", "--", "hypridle.service"),
	}
	if got := log(); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	if v, err := do(m, "service.state", map[string]any{"unit": "hypridle.service"}); err != nil || v != "active" {
		t.Errorf("state %v %v", v, err)
	}
}

func TestHostileServiceRequestsRunNothing(t *testing.T) {
	home(t)
	dir, log := fakes(t)
	showing(t, dir, unitFile, "", "/usr/bin/hypridle")
	m := mod(map[string]map[string]string{"service": {"hypridle.service": "idle", "--user": "x", "a b": "x"}})
	for _, args := range []map[string]any{
		{"unit": "sshd.service"}, {"unit": "--user"}, {"unit": "a b"}, {"unit": "hypridle.service;reboot"},
		{"unit": "hypridle.service\n"}, {"unit": []any{"hypridle.service"}}, {"unit": "hypridle.service", "mode": "x"}, {},
	} {
		if _, err := do(m, "service.start", args); err == nil {
			t.Errorf("%q: started", args)
		}
	}
	if _, err := do(m, "service.kill", map[string]any{"unit": "hypridle.service"}); err == nil {
		t.Error("service.kill")
	}
	if l := log(); l[0] != "" {
		t.Errorf("ran %q", l)
	}
}

// A unit runs what its file says: one the mod could change is not started
// or stopped. Its state may still be read.
func TestAUnitTheModCouldWriteIsRefused(t *testing.T) {
	h := home(t)
	dir, log := fakes(t)
	mine := filepath.Join(h, "mine")
	if err := os.MkdirAll(mine, 0o755); err != nil {
		t.Fatal(err)
	}
	grants := func(write string) action.Asker {
		return mod(map[string]map[string]string{"service": {"x.service": "x"}, "write": {write: "data"}})
	}
	for name, c := range map[string]struct {
		fragment, dropIns, exec, write string
	}{
		"its file":           {mine + "/x.service", "", "/usr/bin/x", "~/mine"},
		"its drop-in":        {unitFile, "/etc/x.conf " + mine + "/x.service.d/a.conf", "/usr/bin/x", "~/mine"},
		"its program":        {unitFile, "", mine + "/x.sh", "$HOME/mine"},
		"the unit folder":    {unitFile, "", "/usr/bin/x", "~/.config/systemd/user"},
		"above unit folders": {unitFile, "", "/usr/bin/x", "~/.config"},
		"its environment":    {unitFile, "", "/usr/bin/x", "~/.config/environment.d"},
	} {
		os.MkdirAll(filepath.Join(h, strings.TrimPrefix(c.write, "~/")), 0o755)
		showing(t, dir, c.fragment, c.dropIns, c.exec)
		_, err := do(grants(c.write), "service.start", map[string]any{"unit": "x.service"})
		if err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := do(grants(c.write), "service.state", map[string]any{"unit": "x.service"}); err != nil {
			t.Errorf("%s: state: %v", name, err)
		}
	}
	for _, l := range log() {
		if !strings.Contains(l, "\tshow\t") {
			t.Errorf("ran %q", l)
		}
	}
	// Writing elsewhere is no matter; nor is a unit that is not there.
	showing(t, dir, unitFile, "", "/usr/bin/x")
	if _, err := do(grants("~/mine"), "service.stop", map[string]any{"unit": "x.service"}); err != nil {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(dir, "show"), []byte("LoadState=not-found\n"), 0o644)
	if _, err := do(grants("~/mine"), "service.stop", map[string]any{"unit": "x.service"}); err == nil {
		t.Error("a unit not found was stopped")
	}
}

func TestNotifyIsPrefixedWithWhoAsks(t *testing.T) {
	dir, log := fakes(t)
	m := mod(map[string]map[string]string{"notify": {"send": "battery"}})
	if _, err := do(m, "notify.send", map[string]any{"title": "spot: Battery", "body": "<b>5%</b>"}); err != nil {
		t.Fatal(err)
	}
	if _, err := do(action.Asker{Config: true}, "notify.send", map[string]any{"title": "Hi"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		line(dir, "notify-send", "--app-name=spot", "--", "m: spot: Battery", "&lt;b&gt;5%&lt;/b&gt;"),
		line(dir, "notify-send", "--app-name=spot", "--", "spot: Hi", ""),
	}
	if got := log(); !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	for _, c := range []struct {
		from action.Asker
		args map[string]any
	}{
		{m, map[string]any{"title": "two\nlines"}},
		{m, map[string]any{"title": "x", "body": "\x1b]0;x\a"}},
		{m, map[string]any{"title": strings.Repeat("x", action.TextMax+1)}},
		{mod(nil), map[string]any{"title": "x"}},
	} {
		if _, err := do(c.from, "notify.send", c.args); err == nil {
			t.Errorf("%q: sent", c.args)
		}
	}
	if len(log()) != 2 {
		t.Errorf("ran %q", log())
	}
}

func TestClipboard(t *testing.T) {
	dir, log := fakes(t)
	w := mod(map[string]map[string]string{"clipboard": {"write": "copy"}})
	r := mod(map[string]map[string]string{"clipboard": {"read": "paste"}})
	if _, err := do(w, "clipboard.write", map[string]any{"text": "$(rm -rf ~) -x"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "copied")); string(b) != "$(rm -rf ~) -x" {
		t.Errorf("copied %q", b)
	}
	if got, want := log(), []string{line(dir, wlCopy, "--type", "text/plain;charset=utf-8")}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	for _, c := range []struct {
		from action.Asker
		do   string
		args map[string]any
	}{
		{w, "clipboard.write", map[string]any{"text": "ls\n"}},
		{w, "clipboard.write", map[string]any{"text": "\x1b[201~"}},
		{r, "clipboard.write", map[string]any{"text": "x"}},
		{w, "clipboard.read", nil},
		{w, "clipboard.read", map[string]any{"type": "image/png"}},
	} {
		if _, err := do(c.from, c.do, c.args); err == nil {
			t.Errorf("%s %q passed", c.do, c.args)
		}
	}
	if len(log()) != 1 {
		t.Errorf("ran %q", log())
	}

	// Read, and what is on it is never in an error.
	if _, err := do(r, "clipboard.read", nil); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("nothing copied: %v", err)
	}
	for content, ok := range map[string]bool{"hunter2\nline": true, "secret\xff": false, strings.Repeat("secret", clipboardMax): false} {
		os.WriteFile(filepath.Join(dir, "clipboard"), []byte(content), 0o600)
		v, err := do(r, "clipboard.read", nil)
		if ok && (err != nil || v != content) || !ok && (err == nil || strings.Contains(err.Error(), "secret")) {
			t.Errorf("read %.20q: %.20q %v", content, v, err)
		}
	}
	if got := log()[1]; got != line(dir, wlPaste, "--no-newline", "--type", "text") {
		t.Errorf("ran %q", got)
	}
}

func TestOpenBuildsTheURLOfAListedHost(t *testing.T) {
	for _, c := range []struct{ scheme, host, path, want string }{
		{"", "github.com", "", "https://github.com/"},
		{"http", "localhost:8080", "/a/b?q=1&r=%20#x", "http://localhost:8080/a/b?q=1&r=%20#x"},
		{"", "github.com", "/@evil.com", "https://github.com/@evil.com"},
		{"", "github.com", "//evil.com", ""},
		{"", "github.com", "evil.com", ""},
		{"", "github.com", "/a b", ""},
		{"", "github.com", `/\evil.com`, ""},
		{"", "github.com", "/ä", ""},
		{"", "user@github.com", "/", ""},
		{"", "github.com:x", "/", ""},
		{"", "-github.com", "/", ""},
		{"javascript", "github.com", "/", ""},
		{"file", "github.com", "/", ""},
	} {
		got, err := pageURL(c.scheme, c.host, c.path)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s %s %s: %q %v, want %q", c.scheme, c.host, c.path, got, err, c.want)
		}
	}

	dir, log := fakes(t)
	m := mod(map[string]map[string]string{"open": {"github.com": "issues"}})
	for _, args := range []map[string]any{
		{"host": "evil.com"}, {"host": "github.com.evil.com"}, {"host": "GitHub.com"},
		{"host": "github.com", "scheme": "file"}, {"host": "github.com", "path": "//evil.com/"},
		{"host": "github.com", "url": "https://evil.com"},
	} {
		if _, err := do(m, "open.url", args); err == nil {
			t.Errorf("%q opened", args)
		}
	}
	if _, err := do(m, "open.url", map[string]any{"host": "github.com", "path": "/KopyTKG/spot/issues/36"}); err != nil {
		t.Fatal(err)
	}
	if got, want := waitFor(t, log, 1), []string{line(dir, xdgOpen, "https://github.com/KopyTKG/spot/issues/36")}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

func TestTerminalRunsTheListedCommandOnly(t *testing.T) {
	h := home(t)
	dir, log := fakes(t)
	for entry, name := range map[string]string{
		"htop -d 10": "htop", "/usr/bin/htop": "htop", "~/bin/x a": "x",
		"htop; rm -rf ~": "", "htop  -d": "", "sh -c 'x'": "", "htop $HOME": "", "-x": "", "htop\n": "", "a b|c": "",
		"x ~": "", "x a~b": "", "x *": "", "": "",
	} {
		if got := entryName(entry); got != name {
			t.Errorf("%q is named %q, want %q", entry, got, name)
		}
	}
	m := mod(map[string]map[string]string{"terminal": {"htop -d 10": "watch", "python3 ~/mine/run.py": "run", "htop; rm -rf ~": "x"}})
	for _, args := range []map[string]any{
		{"program": "htop -d 10"}, {"program": "htop; rm -rf ~"}, {"program": "top"}, {"program": "/usr/bin/htop"},
		{"program": "htop", "args": "-d 1"},
	} {
		if _, err := do(m, "terminal.open", args); err == nil {
			t.Errorf("%q ran", args)
		}
	}
	if _, err := do(action.Asker{Config: true}, "terminal.open", map[string]any{"program": "htop"}); err == nil {
		t.Error("a config ran a terminal command")
	}
	// A script in a folder the mod may write is not run.
	os.MkdirAll(filepath.Join(h, "mine"), 0o755)
	m.Grants["write"] = map[string]string{"~/mine": "its data"}
	if _, err := do(m, "terminal.open", map[string]any{"program": "python3"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("the mod's own script: %v", err)
	}
	// Nor a program.
	m.Grants["write"] = map[string]string{dir: "oops"}
	if _, err := do(m, "terminal.open", map[string]any{"program": "htop"}); err == nil || !strings.Contains(err.Error(), "may write") {
		t.Errorf("a program the mod may write: %v", err)
	}
	if l := log(); l[0] != "" {
		t.Errorf("ran %q", l)
	}
	delete(m.Grants, "write")
	if _, err := do(m, "terminal.open", map[string]any{"program": "htop"}); err != nil {
		t.Fatal(err)
	}
	if got, want := waitFor(t, log, 1), []string{line(dir, terminalStart, "--", filepath.Join(dir, "htop"), "-d", "10")}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

// F3: what these actions start is one of a few programs, fixed in the code;
// a request gives their arguments only. Every call of command names one of
// the constants, and nothing else here starts a program.
func TestNoActionHereRunsAProgramItIsGiven(t *testing.T) {
	fixed := []string{"systemctl", "wlCopy", "wlPaste", "xdgOpen", "terminalStart", "name"}
	files, _ := filepath.Glob("*.go")
	calls := 0
	defer func() {
		if calls < 5 {
			t.Errorf("%d calls of command found: the test looks for the wrong thing", calls)
		}
	}()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn, _ := call.Fun.(*ast.Ident)
			switch {
			case fn != nil && fn.Name == "command":
				calls++
				if id, ok := call.Args[1].(*ast.Ident); !ok || !slices.Contains(fixed, id.Name) {
					t.Errorf("%s: command runs %v", f, call.Args[1])
				}
			case fn != nil && fn.Name == "start":
				if id, ok := call.Args[0].(*ast.Ident); !ok || !slices.Contains(fixed[:5], id.Name) {
					t.Errorf("%s: start runs %v", f, call.Args[0])
				}
			}
			return true
		})
	}
	// "name" above is start's own parameter, passed on to command.
	for _, s := range action.All() {
		if strings.HasPrefix(s.Do, "terminal.") || strings.HasPrefix(s.Do, "open.") || s.Do == "clipboard.read" {
			if s.Dangerous == "" {
				t.Errorf("%s is not dangerous", s.Do)
			}
		}
	}
}

func TestProcessSignalsOnlyListedOnesOfTheUser(t *testing.T) {
	sleep, err := os.ReadFile("/usr/bin/sleep")
	if err != nil {
		t.Skip("no /usr/bin/sleep")
	}
	exe := filepath.Join(t.TempDir(), "spotfakesleep")
	if err := os.WriteFile(exe, sleep, 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := os.StartProcess(exe, []string{exe, "30"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	m := mod(map[string]map[string]string{"process": {"spotfakesleep": "x", "system.test": "x"}})
	running := func(name string) any {
		v, err := do(m, "process.running", map[string]any{"name": name})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if running("spotfakesleep") != true {
		t.Error("not seen running")
	}
	// spot itself is never one.
	if running("system.test") != false {
		t.Error("spot is one")
	}
	for _, args := range []map[string]any{
		{"name": "spotfakesleep", "signal": "KILL"}, {"name": "spotfakesleep", "signal": "STOP"},
		{"name": "spotfakesleep", "signal": 9}, {"name": "spotfakesleep"}, {"name": "sleep", "signal": "TERM"},
		{"name": "spotfakesleep*", "signal": "TERM"},
	} {
		if _, err := do(m, "process.signal", args); err == nil {
			t.Errorf("%v: signalled", args)
		}
	}
	n, err := do(m, "process.signal", map[string]any{"name": "spotfakesleep", "signal": "TERM"})
	if err != nil || n != int64(1) {
		t.Fatalf("signalled %v: %v", n, err)
	}
	st, _ := p.Wait()
	if st.Success() || !strings.Contains(st.String(), "terminated") {
		t.Errorf("ended %v", st)
	}
	if running("spotfakesleep") != false {
		t.Error("still running")
	}
}

// A process of another user's is not the user's, whatever it is named.
func TestOnlyTheUsersOwnProcesses(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("as root")
	}
	if ours(1) {
		t.Error("pid 1 is taken for the user's")
	}
	if !ours(os.Getpid()) {
		t.Error("this process is not")
	}
}

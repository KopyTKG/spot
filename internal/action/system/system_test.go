package system

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/sandbox"
)

// fakes puts programs that record how they were run in a folder of their own
// and makes it binDir. Each line of the log is the program's path and its
// arguments, split by tabs. systemctl show prints the file "show-<unit>" of
// each unit, or that it is not found; systemd-analyze prints "unit-paths";
// wl-copy keeps its input in "copied"; wl-paste prints "clipboard", or fails
// without one, and its types are "types", or text/plain; xdg-terminal-exec
// writes its XTE_CACHE_ENABLED and folder to "xte". busctl call says the
// notification daemon is "server", or mako, and fails with "noserver";
// makoctl keeps its modes in "modes"; pw-dump prints "pw.json", or fails
// without one. What any mod may write is nothing, until a test says.
func fakes(t *testing.T) (dir string, log func() []string) {
	t.Helper()
	dir = t.TempDir()
	logFile := filepath.Join(dir, "log")
	script := `#!/bin/sh
{ printf '%s' "$0"; for a in "$@"; do printf '\t%s' "$a"; done; echo; } >> ` + logFile + `
D=` + dir + `
case "${0##*/}" in
systemctl) if [ "$2" = show ]; then shift 4; for u; do if [ -f "$D/show-$u" ]; then cat "$D/show-$u"; else echo LoadState=not-found; fi; echo; done; fi
	[ "$2" = show-environment ] && { cat "$D/environment" 2>/dev/null || echo PATH=/usr/bin; } ;;
systemd-analyze) cat "$D/unit-paths" 2>/dev/null ;;
busctl) if [ "$2" = call ]; then exit 0; fi
	if [ "$3" = call ]; then [ -f "$D/noserver" ] && { echo "The name is not activatable" >&2; exit 1; }
		cat "$D/server" 2>/dev/null || echo '{"type":"ssss","data":["mako","emersion","1.9.0","1.2"]}'; exit 0; fi
	unit=${5##*/}; shift 6; for p; do cat "$D/bus-$unit-$p" 2>/dev/null || echo '{"type":"a(sasbttttuii)","data":[]}'; done ;;
makoctl) M="$D/modes"; [ -f "$M" ] || echo default > "$M"
	case "$2" in -a) echo "$3" >> "$M" ;; -r) grep -vx "$3" "$M" > "$M.t"; mv "$M.t" "$M" ;; *) cat "$M" ;; esac ;;
pw-dump) cat "$D/pw.json" 2>/dev/null || { echo "failed to connect: Host is down" >&2; exit 1; } ;;
xdg-open) echo "$PATH" > "$D/path" ;;
wl-copy) cat > "$D/copied" ;;
wl-paste) [ -f "$D/clipboard" ] || { echo "nothing copied: secret" >&2; exit 1; }
	if [ "$1" = --list-types ]; then cat "$D/types" 2>/dev/null || echo text/plain; else cat "$D/clipboard"; fi ;;
xdg-terminal-exec) echo "$XTE_CACHE_ENABLED $(pwd)" > "$D/xte" ;;
esac
exit 0
`
	for _, name := range []string{systemctl, systemdAnalyze, busctl, wlCopy, wlPaste, xdgOpen, terminalStart, makoctl, pwDump, wpctl, "htop", "python3", "bash", "env"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := binDir
	binDir = dir
	t.Cleanup(func() { binDir = old })
	mayWrite(t)
	return dir, func() []string {
		b, _ := os.ReadFile(logFile)
		if len(b) == 0 {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
}

// mayWrite is what the daemon says approved mods may write.
func mayWrite(t *testing.T, folders ...string) {
	t.Helper()
	was := Writable
	Writable = func() ([]string, error) { return folders, nil }
	t.Cleanup(func() { Writable = was })
}

// ran are the lines of the log of one program.
func ran(dir string, log []string, name string) []string {
	var out []string
	for _, l := range log {
		if strings.HasPrefix(l, filepath.Join(dir, name)+"\t") || l == filepath.Join(dir, name) {
			out = append(out, l)
		}
	}
	return out
}

// home makes a home folder of its own, with the variables paths may name.
func home(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_CONFIG_DIRS", "XDG_DATA_DIRS"} {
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
		if l := log(); len(l) >= n {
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

func TestPathsInAWord(t *testing.T) {
	for word, want := range map[string][2][]string{
		"/a/b":                      {{"/a/b"}, nil},
		"a/b":                       {nil, {"a/b"}},
		"-d":                        {nil, nil},
		"--config=/x/y":             {{"/x/y"}, nil},
		"--config=x/y":              {nil, {"x/y"}},
		"LD_PRELOAD=/a.so:/h/b.so":  {{"/a.so", "/h/b.so"}, nil},
		"PYTHONPATH=/a,rel/b":       {{"/a"}, {"rel/b"}},
		"-I/usr/include":            {{"/usr/include"}, nil},
		"https://github.com/a":      {nil, nil},
		"--url=https://github.com/": {nil, nil},
	} {
		abs, rel := pathsIn(word)
		if !slices.Equal(abs, want[0]) || !slices.Equal(rel, want[1]) {
			t.Errorf("%s: %q %q, want %q", word, abs, rel, want)
		}
	}
}

// What mods may write is what the daemon says of all of them, and the
// asker's own: unknown, a mod's action that runs something is refused.
func TestWhatModsMayWrite(t *testing.T) {
	h := home(t)
	fakes(t)
	mayWrite(t, "/srv/other")
	got, err := writable(mod(map[string]map[string]string{"write": {"~/mine": "x"}}))
	if err != nil || !slices.Contains(got, "/srv/other") || !slices.Contains(got, filepath.Join(h, "mine")) {
		t.Errorf("%q %v", got, err)
	}
	mayWrite(t, "relative")
	if _, err := writable(mod(nil)); err == nil {
		t.Error("a relative folder taken")
	}
	Writable = nil
	if _, err := writable(mod(nil)); err == nil {
		t.Error("a mod's action with Writable unset")
	}
	if _, err := writable(action.Asker{Config: true}); err == nil {
		t.Error("a config's action with Writable unset")
	}
	// A grant means what the approval store says paths mean, as the
	// sandbox reads it.
	mayWrite(t)
	was := Getenv
	Getenv = func(name string) string {
		if name == "HOME" {
			return "/store/home"
		}
		return ""
	}
	got, err = writable(mod(map[string]map[string]string{"write": {"~/mine": "x"}}))
	Getenv = was
	if err != nil || !slices.Equal(got, []string{"/store/home/mine"}) {
		t.Errorf("as the store says: %q %v", got, err)
	}
	// A file not there yet lies where its folder's links lead.
	os.MkdirAll(filepath.Join(h, "real"), 0o755)
	os.Symlink(filepath.Join(h, "real"), filepath.Join(h, "link"))
	if r := resolved(filepath.Join(h, "link", "new", "file")); r != filepath.Join(h, "real", "new", "file") {
		t.Errorf("resolved %s", r)
	}
	if err := notWritable([]string{filepath.Join(h, "real")}, "x", filepath.Join(h, "link", "new")); err == nil {
		t.Error("through a link")
	}
}

func TestNotifyIsPrefixedWithWhoAsks(t *testing.T) {
	_, log := fakes(t)
	var sent []string
	was := notifyAction
	notifyAction = func(_ context.Context, title, body string) error { sent = append(sent, title+"|"+body); return nil }
	t.Cleanup(func() { notifyAction = was })
	m := mod(map[string]map[string]string{"notify": {"send": "battery"}})
	if _, err := do(m, "notify.send", map[string]any{"title": "spot: Battery", "body": "<b>5%</b>"}); err != nil {
		t.Fatal(err)
	}
	if _, err := do(action.Asker{Config: true}, "notify.send", map[string]any{"title": "Hi"}); err != nil {
		t.Fatal(err)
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
	if want := []string{"m: spot: Battery|<b>5%</b>", "spot: Hi|"}; !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q", sent, want)
	}
	if l := log(); l != nil {
		t.Errorf("ran %q", l)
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
	if got := ran(dir, log(), wlPaste); !slices.Contains(got, line(dir, wlPaste, "--no-newline", "--type", "text")) ||
		!slices.Contains(got, line(dir, wlPaste, "--list-types")) {
		t.Errorf("ran %q", got)
	}
	// What a password manager copied is not given.
	os.WriteFile(filepath.Join(dir, "clipboard"), []byte("secret"), 0o600)
	os.WriteFile(filepath.Join(dir, "types"), []byte("text/plain\nx-kde-passwordManagerHint\nUTF8_STRING\n"), 0o600)
	before := len(log())
	if v, err := do(r, "clipboard.read", nil); err == nil || v != "" || strings.Contains(err.Error(), "secret") {
		t.Errorf("a password: %v %v", v, err)
	}
	if got := log()[before:]; !slices.Equal(got, []string{line(dir, wlPaste, "--list-types")}) {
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
		{"", "github.com:99999", "/", ""},
		{"", "localhost:0", "/", ""},
		{"", "localhost:65535", "/", "https://localhost:65535/"},
		{"", "GitHub.com", "/A", "https://github.com/A"},
		{"", "-github.com", "/", ""},
		{"javascript", "github.com", "/", ""},
		{"file", "github.com", "/", ""},
	} {
		got, err := pageURL(c.scheme, c.host, c.path)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s %s %s: %q %v, want %q", c.scheme, c.host, c.path, got, err, c.want)
		}
	}

	h := home(t)
	dir, log := fakes(t)
	m := mod(map[string]map[string]string{"open": {"github.com": "issues"}})
	for _, args := range []map[string]any{
		{"host": "evil.com"}, {"host": "github.com.evil.com"},
		{"host": "github.com", "scheme": "file"}, {"host": "github.com", "path": "//evil.com/"},
		{"host": "github.com", "url": "https://evil.com"},
	} {
		if _, err := do(m, "open.url", args); err == nil {
			t.Errorf("%q opened", args)
		}
	}
	// Not while a mod may write what chooses the browser, or the browser's
	// own configuration.
	for _, w := range []string{"~/.config", "~", "~/.local/share/applications", "~/.local/share", "~/.mozilla/firefox", "~/.config/chromium"} {
		mayWrite(t, filepath.Join(h, strings.TrimPrefix(strings.TrimPrefix(w, "~"), "/")))
		if _, err := do(m, "open.url", map[string]any{"host": "github.com"}); err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("a mod may write %s: %v", w, err)
		}
	}
	Writable = nil
	if _, err := do(m, "open.url", map[string]any{"host": "github.com"}); err == nil {
		t.Error("opened, what mods may write unknown")
	}
	if l := log(); l != nil {
		t.Errorf("ran %q", l)
	}
	// Nor while a list or an entry that chooses it is a link to what a mod
	// may write.
	mine := filepath.Join(h, ".config/myapp")
	os.MkdirAll(mine, 0o755)
	os.MkdirAll(filepath.Join(h, ".local/share/applications"), 0o755)
	mayWrite(t, mine, filepath.Join(h, ".cache/x"))
	for _, link := range []string{".config/mimeapps.list", ".config/hyprland-xdg-terminals.list", ".local/share/applications/firefox.desktop"} {
		os.Symlink(filepath.Join(mine, "x"), filepath.Join(h, link))
		if _, err := do(m, "open.url", map[string]any{"host": "github.com"}); err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("%s is a link to what a mod may write: %v", link, err)
		}
		os.Remove(filepath.Join(h, link))
	}
	if l := log(); l != nil {
		t.Errorf("ran %q", l)
	}
	if _, err := do(m, "open.url", map[string]any{"host": "github.com", "path": "/KopyTKG/spot/issues/36"}); err != nil {
		t.Fatal(err)
	}
	if got, want := waitFor(t, log, 1), []string{line(dir, xdgOpen, "https://github.com/KopyTKG/spot/issues/36")}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	// A host is of any case: granted one way, asked another, it is the one
	// host, in small letters (#36).
	for _, c := range []struct {
		granted, asked string
	}{{"github.com", "GitHub.com"}, {"GitHub.com", "github.com"}} {
		m := mod(map[string]map[string]string{"open": {c.granted: "issues"}})
		if _, err := do(m, "open.url", map[string]any{"host": c.asked}); err != nil {
			t.Errorf("%s granted, %s asked: %v", c.granted, c.asked, err)
		}
	}
	if got := waitFor(t, log, 3); len(got) != 3 || got[1] != line(dir, xdgOpen, "https://github.com/") || got[2] != got[1] {
		t.Errorf("ran %q", got)
	}
	// A port there cannot be is refused as the request is checked.
	for _, host := range []string{"github.com:99999", "localhost:0"} {
		m := mod(map[string]map[string]string{"open": {host: "x"}})
		for _, from := range []action.Asker{m, {Config: true}} {
			if _, err := action.Check(action.Request{Do: "open.url", Args: map[string]any{"host": host}}, from); err == nil || !strings.Contains(err.Error(), "a port is from 1 to 65535") {
				t.Errorf("%s: %v", host, err)
			}
		}
	}
	// What it finds by name, it finds in system folders only.
	time.Sleep(100 * time.Millisecond)
	if b, _ := os.ReadFile(filepath.Join(dir, "path")); string(b) != sandbox.SystemPATH+"\n" {
		t.Errorf("xdg-open ran with PATH %q", b)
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
	mine := filepath.Join(h, "mine")
	os.MkdirAll(mine, 0o755)
	m := mod(map[string]map[string]string{"terminal": {
		"htop -d 10": "watch", "python3 ~/mine/run.py": "run", "htop; rm -rf ~": "x",
		"env LD_PRELOAD=/usr/lib/a.so:" + mine + "/x.so htop": "env", "bash rel/run.sh": "bash",
	}})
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
	// A file named relative to a folder of no one's choosing is not run.
	if _, err := do(m, "terminal.open", map[string]any{"program": "bash"}); err == nil || !strings.Contains(err.Error(), "full path") {
		t.Errorf("a relative script: %v", err)
	}
	// A script, a library or a program in a folder a mod may write is not
	// run: this mod's grant, or another's.
	for program, folders := range map[string][]string{"python3": {mine}, "env": {mine}, "htop": {dir}} {
		mayWrite(t, folders...)
		if _, err := do(m, "terminal.open", map[string]any{"program": program}); err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("%s, a mod may write %q: %v", program, folders, err)
		}
	}
	// Nor while a mod may write what chooses the terminal, or its cache.
	for _, w := range []string{".config", ".config/kitty", ".config/xdg-terminal-exec", ".local/share/applications", ".cache", ""} {
		mayWrite(t, filepath.Join(h, w))
		if _, err := do(m, "terminal.open", map[string]any{"program": "htop"}); err == nil || !strings.Contains(err.Error(), "may write") {
			t.Errorf("a mod may write ~/%s: %v", w, err)
		}
	}
	Writable = nil
	if _, err := do(m, "terminal.open", map[string]any{"program": "htop"}); err == nil {
		t.Error("ran, what mods may write unknown")
	}
	if l := log(); l != nil {
		t.Errorf("ran %q", l)
	}
	mayWrite(t, filepath.Join(h, ".cache/other"), filepath.Join(h, ".config/myapp"))
	if _, err := do(m, "terminal.open", map[string]any{"program": "htop"}); err != nil {
		t.Fatal(err)
	}
	if got, want := waitFor(t, log, 1), []string{line(dir, terminalStart, "--", filepath.Join(dir, "htop"), "-d", "10")}; !slices.Equal(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
	// Without its cache, in /.
	time.Sleep(100 * time.Millisecond)
	if b, _ := os.ReadFile(filepath.Join(dir, "xte")); string(b) != "false /\n" {
		t.Errorf("xdg-terminal-exec ran with %q", b)
	}
}

// F3: what these actions start is one of a few programs, fixed in the code;
// a request gives their arguments only. Every call of command names one of
// the constants, and nothing else here starts a program.
func TestNoActionHereRunsAProgramItIsGiven(t *testing.T) {
	fixed := []string{"systemctl", "systemdAnalyze", "busctl", "wlCopy", "wlPaste", "xdgOpen", "terminalStart", "makoctl", "pwDump", "wpctl", "uwsmApp", "gio"}
	files, _ := filepath.Glob("*.go")
	calls := 0
	defer func() {
		if calls < 6 {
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
				// "name" is start's own parameter, passed on to command.
				if id, ok := call.Args[1].(*ast.Ident); !ok || !slices.Contains(append(fixed, "name"), id.Name) {
					t.Errorf("%s: command runs %v", f, call.Args[1])
				}
			case fn != nil && fn.Name == "start":
				if id, ok := call.Args[0].(*ast.Ident); !ok || !slices.Contains(fixed, id.Name) {
					t.Errorf("%s: start runs %v", f, call.Args[0])
				}
			}
			return true
		})
	}
	for _, s := range action.All() {
		if strings.HasPrefix(s.Do, "terminal.") || strings.HasPrefix(s.Do, "open.") || s.Do == "clipboard.read" {
			if s.Dangerous == "" {
				t.Errorf("%s is not dangerous", s.Do)
			}
		}
	}
}

// sleeper runs a copy of sleep under name.
func sleeper(t *testing.T, name string) *os.Process {
	t.Helper()
	sleep, err := os.ReadFile("/usr/bin/sleep")
	if err != nil {
		t.Skip("no /usr/bin/sleep")
	}
	exe := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(exe, sleep, 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := os.StartProcess(exe, []string{exe, "30"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Kill(); p.Wait() })
	return p
}

func TestProcessSignalsOnlyListedOnesOfTheUser(t *testing.T) {
	p := sleeper(t, "spotfakesleep")
	sleeper(t, "spot-mod-host")
	m := mod(map[string]map[string]string{"process": {"spotfakesleep": "x", "system.test": "x", "spot-mod-host": "x"}})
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
	// spot itself is never one, nor a program of spot's.
	if running("system.test") != false || running("spot-mod-host") != false {
		t.Error("spot is one")
	}
	if n, err := do(m, "process.signal", map[string]any{"name": "spot-mod-host", "signal": "TERM"}); n != int64(0) {
		t.Errorf("a mod host signalled: %v %v", n, err)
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
	// In a container the user's own process may be pid 1 (CI): then there
	// is no process of another to try.
	var st syscall.Stat_t
	if err := syscall.Stat("/proc/1", &st); err == nil && int(st.Uid) != os.Getuid() && ours(1) {
		t.Error("pid 1 is taken for the user's")
	}
	if !ours(os.Getpid()) {
		t.Error("this process is not")
	}
}

// A process that is there but cannot be held is reported, not taken for gone.
func TestAProcessThatCannotBeHeldIsSaid(t *testing.T) {
	sleeper(t, "spotfakesleep")
	defer func(f func(int, int) (int, error)) { pidfdOpen = f }(pidfdOpen)
	pidfdOpen = func(int, int) (int, error) { return -1, unix.EMFILE }
	n, err := signal("spotfakesleep", unix.SIGTERM)
	if n != 0 || err == nil || !errors.Is(err, unix.EMFILE) {
		t.Errorf("signalled %d: %v", n, err)
	}
	pidfdOpen = func(int, int) (int, error) { return -1, unix.ESRCH }
	if n, err := signal("spotfakesleep", unix.SIGTERM); n != 0 || err != nil {
		t.Errorf("gone: %d %v", n, err)
	}
}

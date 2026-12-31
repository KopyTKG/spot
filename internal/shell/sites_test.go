package shell

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// started are the programs spot starts other than through Command: its own,
// or fixed ones that no config names. Each by file, as many as there are. A new
// one is to be looked at before it is added here (#56).
var started = map[string]int{
	// /etc/spot/escalate, root's (F15): for the writer of approvals, and for
	// a mod's root command as its approval lists it, with typed holes (#37).
	"internal/escalate/escalate.go":  1,
	"cmd/spot-mod-host/supervise.go": 1, // itself
	"cmd/spot-mod-host/main.go":      1, // itself, once more
	"internal/client/client.go":      2, // spot daemon; /usr/bin/systemctl start spot.service
	"internal/daemon/widget.go":      2, // spot itself: a widget of daemon.toml or of one more monitor, and one switched on (#100)
	"internal/daemon/reload.go":      1, // spot itself, for a widget whose files changed
	"mods_ask.go":                    1, // spot watch: itself again, the new binary once upgraded under it
	"manage.go":                      1, // spot itself: ends the asking for a password if spot manage is killed
	"internal/modd/stale.go":         2, // /usr/bin/systemctl
	"internal/provider/run.go":       2, // a mod's program, checked against its own approval
	"internal/modhost/modhost.go":    1, // the mod host
	"internal/notify/notify.go":      4, // notify-send, the same with an action, spot manage (#61), notify-send for a notify.send action (#36)
	// Built-in actions (#36, #67): systemctl, systemd-analyze, busctl,
	// wl-copy, wl-paste, xdg-open, xdg-terminal-exec, makoctl, pw-dump and
	// wpctl, each a constant in /usr/bin, its arguments checked values as
	// words of their own; terminal.open's command is the one its approval
	// lists in full, run with no shell.
	"internal/action/system/system.go": 1,
	"internal/ui/command.go":           1, // wl-copy
	"internal/shell/shell.go":          2, // /usr/bin/sh -c, the one place a shell starts
}

// shellAt is the one file that may start a shell: it does so by its full path.
const shellAt = "internal/shell/shell.go"

// onPath are the programs of the list above still found on PATH, by a bare
// name: whatever is first there runs. A program is named by its full path
// (in /usr/bin); none is left, and none may be added.
var onPath = map[string][]string{}

// starts are what starts a program, by import path and name: used in any way,
// called or passed on.
var starts = map[string]bool{
	"os/exec.Command": true, "os/exec.CommandContext": true, "os.StartProcess": true,
	"syscall.Exec": true, "syscall.ForkExec": true, "syscall.StartProcess": true,
	"golang.org/x/sys/unix.Exec": true,
}

// shells are literals that name a shell, or ask one to run a line.
var shells = map[string]bool{"sh": true, "-c": true, "/bin/sh": true, "/usr/bin/sh": true, "dash": true, "bash": true, "zsh": true, "fish": true}

// Every command line of a config is started by Command, where the check of
// its setup is: nothing else in spot starts a program but those listed above,
// however it names the package, and nothing builds an exec.Cmd of its own.
func TestEveryCommandGoesThroughTheCheck(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]int{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && rel != "." || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		n, problems, err := startsIn(path, nil)
		if err != nil {
			return err
		}
		if n > 0 {
			found[rel] = n
		}
		for _, p := range problems {
			if name, ok := strings.CutPrefix(p, "finds "); ok && slices.Contains(onPath[rel], strings.TrimSuffix(name, " on PATH")) {
				continue
			}
			if rel == shellAt && strings.HasPrefix(p, "starts a shell itself") {
				continue
			}
			t.Errorf("%s %s", rel, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for file, n := range found {
		if started[file] != n {
			t.Errorf("%s starts %d programs, %d are known: a command line of a config goes through shell.Command", file, n, started[file])
		}
	}
	for file, n := range started {
		if found[file] != n {
			t.Errorf("%s: %d known, %d found; correct the list", file, n, found[file])
		}
	}
}

// startsIn counts what starts a program in a file, and what must not be.
func startsIn(path string, src any) (n int, problems []string, err error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		return 0, nil, err
	}
	// What each name a file gives a package stands for.
	pkgs := map[string]string{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := p[strings.LastIndex(p, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		pkgs[name] = p
	}
	what := func(e ast.Expr) string {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return ""
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || pkgs[x.Name] == "" {
			return ""
		}
		return pkgs[x.Name] + "." + sel.Sel.Name
	}
	ast.Inspect(f, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.SelectorExpr:
			if starts[what(node)] {
				n++
			}
		case *ast.CompositeLit:
			if what(node.Type) == "os/exec.Cmd" {
				problems = append(problems, "makes an exec.Cmd of its own: a command goes through shell.Command")
			}
		case *ast.CallExpr:
			if !starts[what(node.Fun)] {
				return true
			}
			for _, a := range node.Args {
				lit, ok := a.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				if s, _ := strconv.Unquote(lit.Value); shells[s] || shells[filepath.Base(s)] {
					problems = append(problems, "starts a shell itself: it goes through shell.Command")
				}
			}
			// The program, by a bare name: found on PATH.
			i := map[string]int{"os/exec.Command": 0, "os/exec.CommandContext": 1}
			if at, ok := i[what(node.Fun)]; ok && at < len(node.Args) {
				if lit, ok := node.Args[at].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, _ := strconv.Unquote(lit.Value); !strings.ContainsRune(s, '/') {
						problems = append(problems, "finds "+s+" on PATH")
					}
				}
			}
		}
		return true
	})
	return n, problems, nil
}

// The test above sees through what would hide a start from it.
func TestStartsAreFoundHoweverWritten(t *testing.T) {
	for src, want := range map[string]struct{ n, problems int }{
		`package p; import x "os/exec"; func f() { x.Command("/bin/sh", "-c", "y") }`:     {1, 2},
		`package p; import "os/exec"; var f = exec.CommandContext`:                        {1, 0},
		`package p; import "os/exec"; var c = &exec.Cmd{Path: "/bin/zsh"}`:                {0, 1},
		`package p; import "os/exec"; func f() { exec.Command("fish") }`:                  {1, 2},
		`package p; import "os"; func f() { os.StartProcess("dash", nil, nil) }`:          {1, 1},
		`package p; import u "golang.org/x/sys/unix"; func f() { u.Exec("x", nil, nil) }`: {1, 0},
		`package p; import "strings"; func f() { strings.Count("sh", "-c") }`:             {0, 0},
		`package p; import "os/exec"; func f() { exec.CommandContext(c, "notify-send") }`: {1, 1},
		`package p; import "os/exec"; func f() { exec.Command("/usr/bin/notify-send") }`:  {1, 0},
	} {
		n, problems, err := startsIn("x.go", src)
		if err != nil || n != want.n || len(problems) != want.problems {
			t.Errorf("%s: %d starts, %q, %v", src, n, problems, err)
		}
	}
}

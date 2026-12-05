package shell

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// started are the programs spot starts other than through Command: its own,
// or fixed ones that no config names. Each by file, as many as there are. A new
// one is to be looked at before it is added here (#56).
var started = map[string]int{
	"escalate.go":                    1, // /etc/spot/escalate, root's (F15)
	"cmd/spot-mod-host/supervise.go": 1, // itself
	"cmd/spot-mod-host/main.go":      1, // itself, once more
	"internal/client/client.go":      1, // spot daemon
	"internal/modd/stale.go":         2, // /usr/bin/systemctl
	"internal/provider/run.go":       2, // a mod's program, checked against its own approval
	"internal/modhost/modhost.go":    1, // the mod host
	"internal/notify/notify.go":      1, // notify-send
	"internal/ui/command.go":         1, // wl-copy
}

// starts are the calls that start a program.
var starts = map[string]bool{"exec.Command": true, "exec.CommandContext": true, "os.StartProcess": true, "syscall.Exec": true, "syscall.ForkExec": true}

// Every command line of a config is started by Command, where the check of
// its setup is: nothing else in spot starts a program but those listed above.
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
			if strings.HasPrefix(d.Name(), ".") && rel != "." || rel == "internal/shell" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || !starts[x.Name+"."+sel.Sel.Name] {
				return true
			}
			found[rel]++
			for _, a := range call.Args {
				if lit, ok := a.(*ast.BasicLit); ok && (lit.Value == `"sh"` || lit.Value == `"-c"` || strings.Contains(lit.Value, "bash")) {
					t.Errorf("%s starts a shell itself: it goes through shell.Command", rel)
				}
			}
			return true
		})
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

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/daemon"
	"github.com/KopyTKG/spot/internal/disabled"
	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/visible"
	"github.com/KopyTKG/spot/internal/widgetrun"
)

const widgetsUsage = `usage: spot widgets [list] [--json]    every widget, and what it is
       spot widgets disable <name>     turn it off, and keep it off
       spot widgets enable <name>      let it up again; one of daemon.toml's starts
       spot widgets show <name>        put it up, or bring back a hidden one
       spot widgets hide <name>        keep it running, out of sight
       spot widgets log <name>         what it said, and why it did not open
       spot widgets place <name> [<workspace>...|all] [--monitor <monitor>|all|any]
                                       put it there, whatever its config says
       spot widgets place <name> --reset
                                       back to what its config says

<name> is a config's file name without .toml, or its path. After --, a name
may start with -.
`

// widgetsCommand is `spot widgets ...` (#100).
func widgetsCommand(args []string) int {
	usage := func() int {
		fmt.Fprint(os.Stderr, widgetsUsage)
		return protocol.ExitUsage
	}
	asJSON, reset := false, false
	var monitor *string
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" { // what follows is a name, whatever it looks like
			rest = append(rest, args[i+1:]...)
			break
		}
		switch a {
		case "--json":
			asJSON = true
		case "--reset":
			reset = true
		case "--monitor":
			if i++; i == len(args) {
				return usage()
			}
			monitor = &args[i]
		case "-h", "--help", "help":
			fmt.Print(widgetsUsage)
			return 0
		default:
			rest = append(rest, a)
		}
	}
	verb := "list"
	if len(rest) > 0 {
		verb, rest = rest[0], rest[1:]
	}
	s, err := modStore()
	if err != nil {
		return modsError("%v", err)
	}
	all, err := manage.Widgets(s)
	if err != nil {
		if len(all) == 0 {
			return modsError("%v", err)
		}
		fmt.Fprintf(os.Stderr, "spot: %v\n", err)
	}
	if (reset || monitor != nil) && verb != "place" {
		return usage()
	}
	switch verb {
	case "place":
		if len(rest) == 0 || asJSON {
			return usage()
		}
		return placeWidget(all, rest[0], rest[1:], monitor, reset)
	case "list":
		if len(rest) != 0 {
			return usage()
		}
		return listWidgets(s, all, asJSON)
	case "enable", "disable", "show", "hide", "log":
	default:
		return usage()
	}
	if len(rest) != 1 || asJSON {
		return usage()
	}
	w, err := oneWidget(all, rest[0])
	if err != nil {
		return modsError("%v", err)
	}
	if verb == "log" {
		b, err := os.ReadFile(w.Log)
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Printf("Nothing recorded for %s\n", visible.Line(w.Name))
			return 0
		}
		if err != nil {
			return modsError("%v", err)
		}
		fmt.Print(approval.Visible(string(b)))
		return 0
	}
	// What it said before it was last started says nothing of this time.
	starts := !widgetrun.Running(w.Path) && (verb == "show" && w.Enabled ||
		verb == "enable" && w.AtStart && os.Getenv("WAYLAND_DISPLAY") != "")
	if starts {
		widgetrun.Forget(w.Path)
	}
	if err := switchWidget(w, verb); err != nil {
		return modsError("%v", err)
	}
	if starts {
		if err := cameUp(w.Path); err != nil {
			return modsError("%v", err)
		}
	}
	return 0
}

// placeWidget is `spot widgets place` (#105). A widget that is up moves by
// itself.
func placeWidget(all []manage.Widget, name string, workspaces []string, monitor *string, reset bool) int {
	var change placement.Place
	if len(workspaces) > 0 {
		names, err := placement.Workspaces(workspaces)
		if err != nil {
			return modsError("%v", err)
		}
		change.Workspaces = &names
	}
	if monitor != nil {
		named, err := placement.Monitor(*monitor)
		if err != nil {
			return modsError("%v", err)
		}
		change.Monitor = &named
	}
	// One of the two: to place it, or to take that back.
	if reset != change.None() {
		fmt.Fprint(os.Stderr, widgetsUsage)
		return protocol.ExitUsage
	}
	w, err := oneWidget(all, name)
	if err != nil {
		return modsError("%v", err)
	}
	if reset {
		err = placement.Reset(w.Path)
	} else {
		err = placement.Set(w.Path, change)
	}
	if err != nil {
		return modsError("%v", err)
	}
	return 0
}

// cameUp waits for a widget just started to be up, or to say why it did not
// open. One that says neither in time is left to it.
func cameUp(path string) error {
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		switch now := widgetrun.Now(path); now.State {
		case widgetrun.Up, widgetrun.Hidden:
			return nil
		case widgetrun.Failed:
			return errors.New(approval.Oneline(now.Reason))
		}
	}
	return nil
}

// switchWidget does enable, disable, show or hide.
func switchWidget(w manage.Widget, verb string) error {
	switch verb {
	case "disable":
		if err := disabled.Set(disabled.Widget, w.Path, true); err != nil {
			return err
		}
		widgetrun.Close(w.Path)
		return nil
	case "enable":
		if err := disabled.Set(disabled.Widget, w.Path, false); err != nil {
			return err
		}
		if w.AtStart && !widgetrun.Running(w.Path) && os.Getenv("WAYLAND_DISPLAY") != "" {
			return daemon.StartWidget(w.Path)
		}
		return nil
	case "show":
		if !w.Enabled {
			return fmt.Errorf("%s is disabled: spot widgets enable %s", w.Name, w.Name)
		}
		if err := widgetrun.SetHidden(w.Path, false); err != nil {
			return err
		}
		if widgetrun.Running(w.Path) {
			return nil
		}
		return daemon.StartWidget(w.Path)
	case "hide":
		if !widgetrun.Running(w.Path) {
			return fmt.Errorf("%s is not up", w.Name)
		}
		return widgetrun.SetHidden(w.Path, true)
	}
	return fmt.Errorf("unknown: %s", verb)
}

// oneWidget is the widget meant by arg: its name, or the path of its config.
func oneWidget(all []manage.Widget, arg string) (manage.Widget, error) {
	var found []manage.Widget
	for _, w := range all {
		if w.Name == arg {
			found = append(found, w)
		}
	}
	if len(found) == 0 && strings.ContainsRune(arg, '/') || len(found) == 0 && strings.HasSuffix(arg, ".toml") {
		if path, err := filepath.Abs(config.ResolveConfigPath(arg)); err == nil {
			for _, w := range all {
				if disabled.Resolve(w.Path) == disabled.Resolve(path) {
					found = append(found, w)
				}
			}
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return manage.Widget{}, fmt.Errorf("there is no widget %s: see spot widgets", approval.Line(arg))
	}
	var paths []string
	for _, w := range found {
		paths = append(paths, approval.Line(w.Path))
	}
	return manage.Widget{}, fmt.Errorf("%d widgets are named %s, say which by its path:\n  %s", len(found), approval.Line(arg), strings.Join(paths, "\n  "))
}

func listWidgets(s approval.Store, all []manage.Widget, asJSON bool) int {
	if asJSON {
		if all == nil {
			all = []manage.Widget{}
		}
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		if err := out.Encode(all); err != nil {
			return modsError("%v", err)
		}
		return 0
	}
	if len(all) == 0 {
		fmt.Printf("No widgets in %s\n", s.Config)
		return 0
	}
	for _, w := range all {
		said, _ := w.Said()
		placement := w.Placement
		if placement == "" { // its config cannot be read
			placement = "?"
		}
		line := fmt.Sprintf("%-20s %-28s %s", visible.Line(w.Name), said, visible.Line(placement))
		if w.Monitor != "" {
			line += ", monitor " + visible.Line(w.Monitor)
		}
		if len(w.Workspaces) > 0 {
			line += ", workspace " + visible.Line(strings.Join(w.Workspaces, " "))
		}
		if w.Placed {
			line += " (placed by you)"
		}
		if w.Reason != "" {
			line += ": " + approval.Oneline(w.Reason)
		}
		if len(w.BlockedBy) > 0 {
			line += " (blocked by " + approval.Oneline(strings.Join(w.BlockedBy, ", ")) + ")"
		}
		fmt.Println(line)
	}
	return 0
}

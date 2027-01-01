package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/manage"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/theme"
	"github.com/KopyTKG/spot/internal/themeswitch"
	"github.com/KopyTKG/spot/internal/visible"
)

const themeUsage = `usage: spot theme [--json]       the themes, and which is in use
       spot theme <name> [--json]
                                 switch to it: what is up changes at once
       spot theme none           no theme: each config looks as its style says
       spot theme --rows         a line for each, for a menu page's run
       spot theme remove <name>  take an installed one out; your copy stays

A theme of your own is a folder in ~/.config/spot/themes with theme.toml and,
if you like, theme.css. Approve it in spot manage to install it.
`

// themeCommand is `spot theme ...` (#102).
func themeCommand(args []string) int {
	asJSON, rows := false, false
	var rest []string
	for _, a := range args {
		switch a {
		case "--rows":
			rows = true
		case "--json":
			asJSON = true
		case "-h", "--help", "help":
			fmt.Print(themeUsage)
			return 0
		default:
			rest = append(rest, a)
		}
	}
	if rows {
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, themeUsage)
			return protocol.ExitUsage
		}
		// LABEL<TAB>KEY lines, for a menu page's run.
		for _, t := range append(theme.All(), theme.Theme{Name: theme.None}) {
			label := t.Name
			if t.Name == theme.Applied() {
				label += " (in use)"
			}
			fmt.Printf("%s\t%s\n", visible.Line(label), t.Name)
		}
		return 0
	}
	if len(rest) == 2 && rest[0] == "remove" {
		if !theme.ValidName(rest[1]) {
			return modsError("%s is not a theme that can be removed", approval.Line(rest[1]))
		}
		if err := escalateWriter("remove the theme "+rest[1], "theme-remove", rest[1]); err != nil {
			// The writer has said why.
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return protocol.ExitError
			}
			return modsError("%v", err)
		}
		dropTheme(rest[1], themeswitch.To)
		return 0
	}
	if len(rest) > 1 || len(rest) == 1 && rest[0] == "remove" {
		fmt.Fprint(os.Stderr, themeUsage)
		return protocol.ExitUsage
	}
	if len(rest) == 1 {
		if err := themeswitch.To(rest[0]); err != nil {
			return modsError("%v", err)
		}
		if !asJSON {
			return 0
		}
	}
	current, all := theme.Applied(), theme.All()
	if asJSON {
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		if err := out.Encode(struct {
			Current string        `json:"current"`
			Themes  []theme.Theme `json:"themes"`
		}{current, all}); err != nil {
			return modsError("%v", err)
		}
		return 0
	}
	for _, t := range append(all, theme.Theme{Name: theme.None, Description: "each config's own style"}) {
		mark := " "
		if t.Name == current {
			mark = "*"
		}
		fmt.Printf("%s %-12s %s\n", mark, visible.Line(t.Name), visible.Line(t.Description))
	}
	// Those that are not as they should be, and why.
	if s, err := modStore(); err == nil {
		for _, x := range manage.Themes(s) {
			why := cmp.Or(x.Broken, x.Err)
			said := manage.ThemeSaid(x)
			if x.Shipped {
				said = "comes with spot" // why says the rest
			}
			switch {
			case why != nil:
				fmt.Printf("  %-12s %s: %s\n", visible.Line(x.Name), said, visible.Line(why.Error()))
			case x.State != approval.Approved:
				fmt.Printf("  %-12s %s: spot manage open theme %s\n", visible.Line(x.Name), manage.ThemeSaid(x), visible.Line(x.Name))
			}
		}
	}
	return 0
}

// dropTheme goes back to no theme when the one removed was in use.
func dropTheme(name string, to func(string) error) {
	if theme.Current() == name {
		if err := to(theme.None); err != nil {
			fmt.Fprintf(os.Stderr, "spot: %v\n", err)
		}
	}
}

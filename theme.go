package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/manage"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/setupcheck"
	"gitlab.com/KopyTKG/spot/internal/shell"
	"gitlab.com/KopyTKG/spot/internal/theme"
	"gitlab.com/KopyTKG/spot/internal/visible"
)

const themeUsage = `usage: spot theme [--json]       the themes, and which is in use
       spot theme <name> [--json]
                                 switch to it: what is up changes at once
       spot theme none           no theme: each config looks as its style says
       spot theme remove <name>  take an installed one out; your copy stays

A theme of your own is a folder in ~/.config/spot/themes with theme.toml and,
if you like, theme.css. Approve it in spot manage to install it.
`

// themeCommand is `spot theme ...` (#102).
func themeCommand(args []string) int {
	asJSON := false
	var rest []string
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "-h", "--help", "help":
			fmt.Print(themeUsage)
			return 0
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) == 2 && rest[0] == "remove" {
		if !theme.ValidName(rest[1]) {
			return modsError("%s is not a theme that can be removed", approval.Line(rest[1]))
		}
		if err := escalateWriter("remove the theme "+rest[1], "theme-remove", rest[1]); err != nil {
			return modsError("%v", err)
		}
		dropTheme(rest[1])
		return 0
	}
	if len(rest) > 1 || len(rest) == 1 && rest[0] == "remove" {
		fmt.Fprint(os.Stderr, themeUsage)
		return protocol.ExitUsage
	}
	if len(rest) == 1 {
		if err := switchTheme(rest[0]); err != nil {
			return modsError("%v", err)
		}
		if !asJSON {
			return 0
		}
	}
	current, all := theme.Current(), theme.All()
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
	// Those of your own that are not what is installed.
	if s, err := modStore(); err == nil {
		for _, x := range manage.Themes(s) {
			if !x.Shipped && (x.State != approval.Approved || x.Err != nil) {
				fmt.Printf("  %-12s %s: spot manage open theme %s\n", visible.Line(x.Name), manage.ThemeSaid(x), visible.Line(x.Name))
			}
		}
	}
	return 0
}

// dropTheme goes back to no theme when the one removed was in use.
func dropTheme(name string) {
	if theme.Current() == name {
		if err := switchTheme(theme.None); err != nil {
			fmt.Fprintf(os.Stderr, "spot: %v\n", err)
		}
	}
}

// switchTheme switches, and then has the rest of the desktop told. A hook that
// fails is said and does not undo the switch.
func switchTheme(name string) error {
	if err := theme.Use(name); err != nil {
		return err
	}
	if err := themeHook(name); err != nil {
		fmt.Fprintf(os.Stderr, "spot: theme_hook of daemon.toml: %v\n", err)
	}
	return nil
}

// hookLimit is how long a hook is waited for.
const hookLimit = 30 * time.Second

// themeHook runs theme_hook of daemon.toml with the theme in $SPOT_THEME and
// each colour in $SPOT_THEME_BG and so on; with no theme they are empty. As any
// command of daemon.toml it runs only as approved, where the file lies in a
// setup (#56).
func themeHook(name string) error {
	d := config.Daemon()
	if strings.TrimSpace(d.ThemeHook) == "" {
		return nil
	}
	env := append(os.Environ(), "SPOT_THEME="+name)
	t, _ := theme.Load(name) // none has no colours
	for _, n := range theme.Names {
		env = append(env, "SPOT_THEME_"+strings.ToUpper(n)+"="+t.Colors[n])
	}
	check := setupcheck.New(setupcheck.Store())
	if d.File != "" {
		if err := check.File(d.File, d.Sum); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), hookLimit)
	defer cancel()
	cmd, err := shell.Command(ctx, check, d.ThemeHook, env, "")
	if err != nil {
		return err
	}
	// What it prints is no part of what spot prints, such as --json.
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

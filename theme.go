package main

import (
	"encoding/json"
	"fmt"
	"os"

	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/theme"
)

const themeUsage = `usage: spot theme [--json]       the themes, and which is in use
       spot theme <name> [--json]
                                 switch to it: what is up changes at once
       spot theme none           no theme: each config looks as its style says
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
	if len(rest) > 1 {
		fmt.Fprint(os.Stderr, themeUsage)
		return protocol.ExitUsage
	}
	if len(rest) == 1 {
		if err := theme.Use(rest[0]); err != nil {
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
		fmt.Printf("%s %-12s %s\n", mark, t.Name, t.Description)
	}
	return 0
}

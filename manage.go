package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/daemon"
	"gitlab.com/KopyTKG/spot/internal/manage"
	"gitlab.com/KopyTKG/spot/internal/mod"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/ui"
)

const manageUsage = `usage: spot manage                          a window of every mod and setup
       spot manage approve mod|setup <name>   approve one, then wait for Enter
       spot manage revoke mod|setup <name>    take one approval back, then wait

The window opens a terminal running the second and third for the one row
chosen: there the root writer shows what it read itself. They are spot mods
allow and spot configs allow, and the revokes, with a pause at the end so that
what the writer said can be read before the terminal closes.
`

// manageCommand is `spot manage`: a window of its own, in a process of its
// own. The daemon is left as it is: its window is an overlay with a config's
// stylesheet on its display, and it runs what dialogs and mods ask for. This
// one loads no config at all; approving goes to a terminal (#61).
func manageCommand(args []string) int {
	if daemon.IsRoot() {
		return modsError("spot manage shows your own mods and setups: run it as yourself")
	}
	if len(args) == 3 && (args[0] == "approve" || args[0] == "revoke") && (args[1] == "mod" || args[1] == "setup") {
		return atTerminal(args[0], args[1], args[2])
	}
	if len(args) != 0 {
		fmt.Fprint(os.Stderr, manageUsage)
		return protocol.ExitUsage
	}
	s, err := modStore()
	if err != nil {
		return modsError("%v", err)
	}
	load := func() ui.Overview {
		mods, err := manage.Mods(s, modStates())
		return ui.Overview{Store: s, Mods: mods, ModsErr: err, Setups: manage.Setups(s)}
	}
	if code := ui.RunManager(load, ui.TerminalOpener()); code != 0 {
		return modsError("spot manage needs a desktop to open its window on")
	}
	return 0
}

// atTerminal approves or revokes one mod or setup, as spot mods and spot
// configs do, and waits for Enter so that the terminal the manager opened
// stays until what was said has been read.
func atTerminal(verb, kind, name string) int {
	code := func() int {
		s, err := modStore()
		if err != nil {
			return modsError("%v", err)
		}
		if kind == "mod" {
			name = strings.TrimSuffix(name, "/")
			if !mod.ValidName(name) {
				return modsError("%q is not a mod's name", name)
			}
			if verb == "approve" {
				return allowMod(s, name)
			}
			return revokeMod(s, name)
		}
		// The manager names the setup's own folder: one that is no longer a
		// setup is not taken for the setup above it.
		folder, err := approval.FindSetup(name)
		if err == nil && folder != "" && folder != name {
			if verb == "revoke" && s.SetupRecorded(name) {
				return revokeSetup(s, name)
			}
			return modsError("%s has no setup.toml any more: it is not the setup %s", approval.Line(name), approval.Line(folder))
		}
		if err != nil || folder == "" {
			if verb == "revoke" && s.SetupRecorded(name) {
				return revokeSetup(s, name)
			}
			return modsError("%s is in no setup", approval.Line(name))
		}
		if verb == "approve" {
			return allowSetup(s, folder)
		}
		return revokeSetup(s, folder)
	}()
	if code == 0 {
		fmt.Println("\nDone.")
	}
	fmt.Print("\nPress Enter to close this window.")
	bufio.NewReader(os.Stdin).ReadString('\n')
	return code
}

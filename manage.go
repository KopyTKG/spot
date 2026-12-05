package main

import (
	"fmt"
	"os"

	"gitlab.com/KopyTKG/spot/internal/daemon"
	"gitlab.com/KopyTKG/spot/internal/manage"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/ui"
)

// manageCommand is `spot manage`: a window of its own, in a process of its
// own. The daemon is left as it is: its window is an overlay with a config's
// stylesheet on its display, and it runs what dialogs and mods ask for. This
// one loads no config at all and only reads.
func manageCommand(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "usage: spot manage")
		return protocol.ExitUsage
	}
	if daemon.IsRoot() {
		return modsError("spot manage shows your own mods and setups: run it as yourself")
	}
	s, err := modStore()
	if err != nil {
		return modsError("%v", err)
	}
	load := func() ui.Overview {
		mods, err := manage.Mods(s, modStates())
		return ui.Overview{Store: s, Mods: mods, ModsErr: err, Setups: manage.Setups(s)}
	}
	if code := ui.RunManager(load); code != 0 {
		return modsError("spot manage needs a desktop to open its window on")
	}
	return 0
}

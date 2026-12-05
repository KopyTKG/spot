package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/commands"
	"gitlab.com/KopyTKG/spot/internal/daemon"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

const configsUsage = `usage: spot configs [setup]             whether the setup is approved, and what its configs run
       spot configs allow [setup]       read it, and approve it
       spot configs diff [setup]        what changed since you approved it
       spot configs revoke [setup]      take the approval back

A setup is a folder with a setup.toml naming the folders it covers; give it, or
any folder or file inside it. Without one, the setup your spot config is in.
`

// configsCommand is `spot configs ...`. It returns the exit status.
func configsCommand(args []string) int {
	usage := func() int {
		fmt.Fprint(os.Stderr, configsUsage)
		return protocol.ExitUsage
	}
	verb := "status"
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			fmt.Print(configsUsage)
			return 0
		case "allow", "diff", "revoke", "status":
			verb, args = args[0], args[1:]
		}
	}
	if len(args) > 1 {
		return usage()
	}
	s, err := modStore()
	if err != nil {
		return modsError("%v", err)
	}
	where := s.Config
	if len(args) == 1 {
		where = args[0]
	}
	folder, err := approval.FindSetup(where)
	if verb == "revoke" && len(args) == 1 && (err != nil || folder == "") {
		// A setup that is gone can still have its approval taken back.
		if abs, aerr := filepath.Abs(where); aerr == nil && s.SetupRecorded(abs) {
			folder, err = abs, nil
		}
	}
	switch {
	case err != nil:
		return modsError("%v", err)
	case folder == "":
		return modsError("%s is in no setup: no setup.toml in it or above it, so nothing of it is checked", approval.Line(where))
	}
	switch verb {
	case "allow":
		return allowSetup(s, folder)
	case "diff":
		return diffSetup(s, folder)
	case "revoke":
		return revokeSetup(s, folder)
	}
	return showSetup(s, folder)
}

func describeSetup(state approval.State, r *approval.SetupRecord) string {
	switch state {
	case approval.Approved:
		return "approved " + r.Approved.Format("2006-01-02")
	case approval.Changed:
		return "CHANGED since it was approved: its configs will not open"
	}
	return "not approved: its configs will not open"
}

func showSetup(s approval.Store, folder string) int {
	state, x, r, err := s.SetupState(folder)
	if x == nil {
		return modsError("%v", err)
	}
	fmt.Printf("%s: %s\n", approval.Line(x.Folder), describeSetup(state, r))
	if err != nil {
		fmt.Println("  " + approval.Visible(err.Error()))
	}
	approval.SetupReview(os.Stdout, x, r)
	return 0
}

func diffSetup(s approval.Store, folder string) int {
	state, x, r, err := s.SetupState(folder)
	if err != nil {
		return modsError("%v", err)
	}
	if r == nil {
		return modsError("%s was never approved: read it with spot configs %s", approval.Line(x.Folder), approval.Line(x.Folder))
	}
	if state == approval.Approved {
		fmt.Printf("%s has not changed since you approved it\n", approval.Line(x.Folder))
		return 0
	}
	for _, c := range approval.Uncovered(x, r) {
		fmt.Printf("!! %s IS NO LONGER COVERED\n", approval.Line(c))
	}
	if !approval.WriteSetupDiff(os.Stdout, x, r) {
		fmt.Println("No file differs.")
	}
	return 0
}

// allowSetup says in a line what is there to read, and starts the writer, which
// reads it all again itself, as root with your rights, and shows it.
func allowSetup(s approval.Store, folder string) int {
	if daemon.IsRoot() {
		return modsError("approve as yourself: spot asks for the password when it needs it")
	}
	state, x, old, err := s.SetupState(folder)
	if x == nil {
		return modsError("%v", err)
	}
	if err == nil && state == approval.Approved {
		fmt.Printf("%s is approved, and has not changed since\n", approval.Line(x.Folder))
		return 0
	}
	if err != nil {
		fmt.Println(approval.Visible(err.Error()))
		old = nil
	}
	tty, err := approval.Terminal()
	if err != nil {
		return modsError("%v", err)
	}
	tty.Close()
	if err := canEscalate(); err != nil {
		return modsError("%v", err)
	}
	n := map[commands.Kind]int{}
	for _, c := range x.Commands {
		n[c.Kind]++
	}
	changed := ""
	if old != nil {
		changed = ", changed since you approved it"
	}
	fmt.Printf("%s: %d files in %d covered folders, %d commands (%d not covered, %d not checked)%s.\nRoot's writer now reads the files itself and shows them: read and approve there.\n\n",
		approval.Line(x.Folder), len(x.Files), len(x.Covers), len(x.Commands), n[commands.NotCovered], n[commands.Unchecked], changed)
	if err := escalate("approve the setup "+x.Folder, "setup", x.Folder); err != nil {
		return modsError("%s was not approved", approval.Line(x.Folder))
	}
	// The escalator is yours to write: what it says is checked.
	if state, _, _, err := s.SetupState(x.Folder); err != nil || state != approval.Approved {
		return modsError("%s is still not approved, or changed meanwhile: spot configs %s", approval.Line(x.Folder), approval.Line(x.Folder))
	}
	return 0
}

// revokeSetup takes a setup's approval back, through the writer: the password,
// not the name.
func revokeSetup(s approval.Store, folder string) int {
	if !s.SetupRecorded(folder) {
		return modsError("%s was not approved", approval.Line(folder))
	}
	if err := escalate("revoke the setup "+folder, "revoke-setup", folder); err != nil {
		var left *exec.ExitError
		if !errors.As(err, &left) {
			return modsError("%v", err)
		}
	}
	if s.SetupRecorded(folder) {
		return modsError("%s is still approved", approval.Line(folder))
	}
	return 0
}

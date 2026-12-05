package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/commands"
	"gitlab.com/KopyTKG/spot/internal/daemon"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

const configsUsage = `usage: spot configs [setup]             whether the setup is approved, and what its configs run
       spot configs allow [setup]       read it, and approve it
       spot configs diff [setup]        what changed since you approved it
       spot configs revoke [setup]      take the approval back
       spot configs edit [setup] [--for 30m]
                                        editing mode: changed files of the setup
                                        load until then, at most 2h
       spot configs edit --stop [setup] end editing mode now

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
		case "allow", "diff", "revoke", "status", "edit":
			verb, args = args[0], args[1:]
		}
	}
	var long time.Duration
	stop := false
	if verb == "edit" {
		var err error
		if args, long, stop, err = editArgs(args); err != nil {
			fmt.Fprintf(os.Stderr, "spot: %v\n", err)
			return usage()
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
	if (verb == "revoke" || stop) && len(args) == 1 && (err != nil || folder == "") {
		// A setup that is gone can still have its approval taken back, and
		// its editing mode ended.
		if abs, aerr := filepath.Abs(where); aerr == nil && (s.SetupRecorded(abs) || s.EditingRecorded(abs)) {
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
	case "edit":
		if stop {
			return stopEditing(s, folder)
		}
		return editSetup(s, folder, long)
	}
	return showSetup(s, folder)
}

// editArgs reads what follows spot configs edit: the setup, if named, how long
// (--for, 30 minutes when not said) or --stop.
func editArgs(args []string) (rest []string, long time.Duration, stop bool, err error) {
	long = 30 * time.Minute
	given := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--stop":
			stop = true
		case a == "--for" || strings.HasPrefix(a, "--for="):
			v, ok := strings.CutPrefix(a, "--for=")
			if !ok {
				if i+1 >= len(args) {
					return nil, 0, false, errors.New("--for says how long: --for 30m")
				}
				i++
				v = args[i]
			}
			if long, err = editLength(v); err != nil {
				return nil, 0, false, err
			}
			given = true
		case strings.HasPrefix(a, "-") && a != "-":
			return nil, 0, false, fmt.Errorf("%s: no such option of spot configs edit", a)
		default:
			rest = append(rest, a)
		}
	}
	if stop && given {
		return nil, 0, false, errors.New("--stop ends editing mode: it takes no --for")
	}
	return rest, long, stop, nil
}

// editLength is how long editing mode is asked for: whole minutes, at most two
// hours (F19).
func editLength(v string) (time.Duration, error) {
	d, err := time.ParseDuration(v)
	switch {
	case err != nil:
		return 0, fmt.Errorf("--for %s: say how long as 30m, 1h or 1h30m", approval.Line(v))
	case d%time.Minute != 0 || d < time.Minute:
		return 0, fmt.Errorf("--for %s: whole minutes, at least one", approval.Line(v))
	case d > approval.MaxEditing:
		return 0, fmt.Errorf("--for %s: editing mode lasts at most 2h", approval.Line(v))
	}
	return d, nil
}

// editSetup turns on editing mode of an approved setup through the writer:
// the password, and the setup's word typed there (#58).
func editSetup(s approval.Store, folder string, long time.Duration) int {
	if daemon.IsRoot() {
		return modsError("edit as yourself: spot asks for the password when it needs it")
	}
	switch r, err := s.SetupRecord(folder); {
	case err != nil:
		return modsError("%v", err)
	case r == nil:
		return modsError("%s is not approved: approve it first with spot configs allow %s", approval.Line(folder), approval.Line(folder))
	}
	tty, err := approval.Terminal()
	if err != nil {
		return modsError("%v", err)
	}
	tty.Close()
	if err := canEscalate(); err != nil {
		return modsError("%v", err)
	}
	minutes := int(long.Minutes())
	fmt.Printf("%s: editing mode for %d minutes. Root's writer now says what that means: accept there.\n\n", approval.Line(folder), minutes)
	if err := escalateWriter(fmt.Sprintf("turn on editing mode of the setup %s for %d minutes", folder, minutes), "edit-setup", folder, strconv.Itoa(minutes)); err != nil {
		return modsError("editing mode of %s was not turned on", approval.Line(folder))
	}
	// The escalator is yours to write: what it says is checked.
	until, on := s.Editing(folder, time.Now())
	if !on {
		return modsError("editing mode of %s is not on", approval.Line(folder))
	}
	fmt.Printf("%s: editing until %s\n", approval.Line(folder), until.Format("15:04"))
	return 0
}

// stopEditing ends editing mode through the writer: the password, not the
// word.
func stopEditing(s approval.Store, folder string) int {
	if !s.EditingRecorded(folder) {
		return modsError("editing mode of %s is not on", approval.Line(folder))
	}
	if err := escalateWriter("end editing mode of the setup "+folder, "stop-editing", folder); err != nil {
		var left *exec.ExitError
		if !errors.As(err, &left) {
			return modsError("%v", err)
		}
	}
	if s.EditingRecorded(folder) {
		return modsError("editing mode of %s is still on", approval.Line(folder))
	}
	return 0
}

func describeSetup(s approval.Store, folder string, state approval.State, r *approval.SetupRecord) string {
	if r != nil {
		if until, on := s.Editing(folder, time.Now()); on {
			said := "approved " + r.Approved.Format("2006-01-02")
			if state == approval.Changed {
				said = "CHANGED since it was approved on " + r.Approved.Format("2006-01-02")
			}
			return said + "; editing until " + until.Format("15:04") + ": changed files load"
		}
	}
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
	fmt.Printf("%s: %s\n", approval.Line(x.Folder), describeSetup(s, x.Folder, state, r))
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
	fmt.Printf("%s: %d files in %d covered folders, %d commands (%d not covered, %d not checked), %d actions%s.\nRoot's writer now reads the files itself and shows them: read and approve there.\n\n",
		approval.Line(x.Folder), len(x.Files), len(x.Covers), len(x.Commands), n[commands.NotCovered], n[commands.Unchecked], len(x.Actions), changed)
	if err := escalateWriter("approve the setup "+x.Folder, "setup", x.Folder); err != nil {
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
	if err := escalateWriter("revoke the setup "+folder, "revoke-setup", folder); err != nil {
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

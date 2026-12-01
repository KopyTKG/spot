package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/daemon"
	"gitlab.com/KopyTKG/spot/internal/mod"
	"gitlab.com/KopyTKG/spot/internal/modload"
	"gitlab.com/KopyTKG/spot/internal/modperm"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func modsError(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "spot: "+format+"\n", a...)
	return protocol.ExitError
}

// approvable reports why a mod could not run even if approved.
func approvable(s approval.Store, m *approval.Mod) error {
	if why := m.Refused(); len(why) > 0 {
		return errors.New("its code would not be run:\n  " + strings.Join(why, "\n  "))
	}
	grants, err := modperm.Resolve(m.Provider.Manifest.Permissions, s.Getenv)
	if err != nil {
		return err
	}
	return grants.Policy("/nonexistent").Check(modload.Protected(grants.Vars))
}

// allowMod says in a line what is asked for, and then starts the writer, which
// shows what it reads itself, as root, and records that once you type the words
// there. There is no flag that skips any of it.
func allowMod(s approval.Store, name string) int {
	if daemon.IsRoot() {
		return modsError("mods do not run as root: approve as yourself, spot asks for the password when it needs it")
	}
	state, m, old, err := s.State(name)
	if m == nil {
		return modsError("%v", err)
	}
	if err == nil && state == approval.Approved {
		fmt.Printf("%s is approved, and has not changed since\n", name)
		return 0
	}
	if err != nil {
		fmt.Println(approval.Visible(err.Error()))
		old = nil
	}
	if err := approvable(s, m); err != nil {
		return modsError("%s cannot be approved: %s", name, approval.Visible(err.Error()))
	}
	tty, err := approval.Terminal()
	if err != nil {
		return modsError("%v", err)
	}
	tty.Close()
	if err := canEscalate(); err != nil {
		return modsError("%v", err)
	}
	// Only a word beforehand: what there is to read, the writer shows.
	var dangers int
	items := approval.Review(io.Discard, m, old)
	for _, i := range items {
		if i.Danger != "" {
			dangers++
		}
	}
	changed := ""
	if old != nil {
		changed = ", changed since you approved it"
	}
	fmt.Printf("%s: %d permissions, %d of them dangerous%s.\nRoot's writer now reads the files itself and shows them: read and approve there.\n\n", name, len(items), dangers, changed)
	if err := escalate("approve the mod "+name, "mod", name); err != nil {
		return modsError("%s was not approved", name)
	}
	// The escalator is yours to write: what it says is checked.
	if state, _, _, err := s.State(name); err != nil || state != approval.Approved {
		return modsError("%s is still not approved, or changed meanwhile: spot mods show %s", name, name)
	}
	if m.Provider.Manifest.Type == "provider" {
		fmt.Printf("It runs once \"%s\" is in mods in mods.toml.\n", name)
	}
	return 0
}

// revokeMod takes an approval back, through the writer.
func revokeMod(s approval.Store, name string) int {
	if !s.Recorded(name) {
		return modsError("%s was not approved", name)
	}
	if err := escalate("revoke the mod "+name, "revoke", name); err != nil {
		var left *exec.ExitError
		if !errors.As(err, &left) {
			return modsError("%v", err)
		}
	}
	reloadMods(name) // stops it now
	if s.Recorded(name) {
		return modsError("%s is still approved", name)
	}
	return 0
}

func describe(state approval.State, r *approval.Record) string {
	switch state {
	case approval.Approved:
		return "approved " + r.Approved.Format("2006-01-02")
	case approval.Changed:
		return "CHANGED since it was approved: will not run"
	}
	return "not approved: will not run"
}

// describeNamed is describe, knowing of approvals the old way.
func describeNamed(s approval.Store, name string, state approval.State, r *approval.Record) string {
	if state == approval.NotApproved && s.ApprovedBefore(name) {
		return "approved before 0.11: approve it again, will not run"
	}
	return describe(state, r)
}

func showMod(s approval.Store, name string) int {
	state, m, r, err := s.State(name)
	if m == nil {
		return modsError("%v", err)
	}
	fmt.Printf("%s: %s\n", name, describeNamed(s, name, state, r))
	if err != nil {
		fmt.Println("  " + err.Error())
	}
	approval.WriteCode(os.Stdout, m)
	return 0
}

func diffMod(s approval.Store, name string) int {
	state, m, r, err := s.State(name)
	if err != nil {
		return modsError("%v", err)
	}
	if r == nil {
		return modsError("%s was never approved: read it with spot mods show %s", name, name)
	}
	if state == approval.Approved {
		fmt.Printf("%s has not changed since you approved it\n", name)
		return 0
	}
	if !approval.WriteDiff(os.Stdout, m, r) {
		fmt.Println("No file differs: a program of your own that it runs has changed.")
	}
	return 0
}

func listMods() int {
	s, err := modStore()
	if err != nil {
		return modsError("%v", err)
	}
	entries, err := os.ReadDir(s.Mods)
	if errors.Is(err, fs.ErrNotExist) || err == nil && len(entries) == 0 {
		fmt.Printf("No mods in %s\n", s.Mods)
		return 0
	}
	if err != nil {
		return modsError("%v", err)
	}
	doing := modStates()
	// A parser is approved on its own, or as part of each mod that uses it.
	with := map[string][]string{}
	for _, e := range entries {
		if state, m, _, err := s.State(e.Name()); err == nil && state == approval.Approved {
			for parser := range m.Parsers {
				with[parser] = append(with[parser], e.Name())
			}
		}
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if st, err := os.Stat(s.Mods + "/" + name); err != nil || !st.IsDir() {
			continue
		}
		if !mod.ValidName(name) {
			fmt.Printf("%-20q cannot be a mod: small letters, digits, - and _\n", name)
			continue
		}
		state, m, r, err := s.State(name)
		switch {
		case err != nil:
			fmt.Printf("%-20s broken: %s\n", name, approval.Oneline(err.Error()))
		default:
			now := ""
			d, known := doing[name]
			switch {
			case known && d.Error != "":
				now = fmt.Sprintf(", FAILING since %s, %d times, fault of %s: %s", d.Since, d.Count, d.Fault, approval.Oneline(d.Error))
			case known && d.Running:
				now = ", running"
			}
			if known && d.Unlimited {
				now += " (NO memory or task limit: no systemd user session)"
			}
			said := describeNamed(s, name, state, r)
			if users := with[name]; len(users) > 0 && state != approval.Approved {
				said = "approved as part of " + strings.Join(users, ", ")
			}
			fmt.Printf("%-20s %-9s %s%s\n", name, m.Provider.Manifest.Type, said, now)
		}
	}
	return 0
}

// printRecord shows a mod's log or audit log, with nothing hidden or obeyed.
func printRecord(path, name string) int {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Printf("Nothing recorded for %s\n", name)
		return 0
	}
	if err != nil {
		return modsError("%v", err)
	}
	fmt.Print(approval.Visible(string(b)))
	return 0
}

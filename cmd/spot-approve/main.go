// Command spot-approve is the writer of approval records: the one part of spot
// that runs as root. It is started by /etc/spot/escalate, and it trusts
// nothing it is told but the name of a mod: who it acts for comes from the
// kernel (F16), and what it records is what it read, as that user, and printed
// itself (F17, F18).
//
// It is built without cgo and takes nothing from the environment.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/mod"
	"gitlab.com/KopyTKG/spot/internal/theme"
)

const usage = `usage: spot-approve mod <name>       approve a mod, as shown here
       spot-approve revoke <name>    take the approval back
       spot-approve setup <folder>   approve a setup, as shown here: its full path
       spot-approve revoke-setup <folder>
                                     take a setup's approval back
       spot-approve edit-setup <folder> <minutes>
                                     turn on editing mode of an approved
                                     setup, for 1 to 120 minutes
       spot-approve stop-editing <folder>
                                     end editing mode of a setup
       spot-approve theme-remove <name>
                                     take an installed theme out
       spot-approve listed (mod|setup|theme <name> <fingerprint>)...
                                     approve all of these, as spot manage listed
                                     them: none, unless each is what was listed

It is started by spot, through /etc/spot/escalate: use spot mods allow <name>.
`

func main() {
	os.Clearenv()
	syscall.Umask(0o022)
	if !validArgs(os.Args[1:]) {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3:]); err != nil {
		fmt.Fprintf(os.Stderr, "spot-approve: %s\n", approval.Visible(err.Error()))
		os.Exit(1)
	}
}

// validArgs accepts a verb and a mod's name, or for a setup a full, plain path
// with nothing in it that the screen would obey or hide; for editing mode, and
// then how many minutes it lasts.
func validArgs(args []string) bool {
	if len(args) < 2 {
		return false
	}
	verb, arg := args[0], args[1]
	switch verb {
	case "listed":
		items, err := approval.ParseListed(args[1:])
		if err != nil {
			return false
		}
		for _, i := range items {
			if i.Kind == "mod" && !mod.ValidName(i.Name) || i.Kind == "setup" && !setupPath(i.Name) || i.Kind == "theme" && !theme.ValidName(i.Name) {
				return false
			}
		}
		return true
	case "mod":
		return len(args) == 2 && mod.ValidName(arg)
	case "theme-remove":
		return len(args) == 2 && theme.ValidName(arg)
	case "revoke": // a record of a name spot now keeps for itself too
		return len(args) == 2 && mod.RecordName(arg)
	case "setup", "revoke-setup", "stop-editing":
		return len(args) == 2 && setupPath(arg)
	case "edit-setup":
		_, ok := editMinutes(args[2:])
		return len(args) == 3 && setupPath(arg) && ok
	}
	return false
}

func setupPath(arg string) bool {
	return len(arg) <= 4096 && filepath.IsAbs(arg) && filepath.Clean(arg) == arg && approval.Line(arg) == arg
}

// editMinutes is how long editing mode is asked for: a whole number of minutes
// written plainly, at most two hours (F19).
func editMinutes(rest []string) (time.Duration, bool) {
	if len(rest) != 1 {
		return 0, false
	}
	n, err := strconv.Atoi(rest[0])
	if err != nil || strconv.Itoa(n) != rest[0] || n < 1 || time.Duration(n)*time.Minute > approval.MaxEditing {
		return 0, false
	}
	return time.Duration(n) * time.Minute, true
}

// loginUser is who logged in, as the kernel has it: it stays through sudo, and
// no argument or variable changes it.
func loginUser(content string) (int, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(content), 10, 32)
	switch {
	case err != nil:
		return 0, errors.New("cannot tell who logged in: /proc/self/loginuid is not a number")
	case n == 1<<32-1:
		return 0, errors.New("no one logged in, as far as the kernel knows, so there is no one to approve for")
	case n == 0:
		return 0, errors.New("you are logged in as root: log in as yourself, root's own mods are not run")
	}
	return int(n), nil
}

// person is who the writer acts for.
type person struct {
	uid, gid int
	name     string
	groups   []int
}

func lookup(uid int) (person, error) {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return person{}, fmt.Errorf("user %d is not in /etc/passwd: %w", uid, err)
	}
	p := person{uid: uid, name: u.Username}
	if p.gid, err = strconv.Atoi(u.Gid); err != nil || p.gid == 0 {
		return p, fmt.Errorf("%s: no usable group", u.Username)
	}
	ids, err := u.GroupIds()
	if err != nil {
		return p, err
	}
	for _, id := range ids {
		if n, err := strconv.Atoi(id); err == nil {
			p.groups = append(p.groups, n)
		}
	}
	return p, nil
}

// as does f with the rights of p and no more, so that no link or path can make
// the writer read for them what they could not. The real user stays root, so
// that the user cannot signal or trace the writer meanwhile.
func as(p person, f func() error) (err error) {
	had, err := syscall.Getgroups()
	if err != nil {
		return err
	}
	gid := syscall.Getegid()
	// Going on with the wrong rights is never right, either way.
	must := func(what string, err error) {
		if err != nil {
			fmt.Fprintf(os.Stderr, "spot-approve: %s: %v\n", what, err)
			os.Exit(1)
		}
	}
	defer func() {
		must("taking root's rights back", syscall.Setresuid(-1, 0, -1))
		must("taking root's group back", syscall.Setresgid(-1, gid, -1))
		must("taking root's groups back", syscall.Setgroups(had))
	}()
	must("taking the user's groups", syscall.Setgroups(p.groups))
	must("taking the user's group", syscall.Setresgid(-1, p.gid, -1))
	must("taking the user's rights", syscall.Setresuid(-1, p.uid, -1))
	if syscall.Geteuid() != p.uid {
		return errors.New("the user's rights did not take")
	}
	return f()
}

func run(verb, name string, rest []string) error {
	if syscall.Getuid() != 0 || syscall.Geteuid() != 0 {
		switch verb {
		case "theme-remove":
			return fmt.Errorf("it writes what only root may: use spot theme remove %s", name)
		case "edit-setup":
			return fmt.Errorf("it writes what only root may: use spot configs edit %s", approval.Line(name))
		case "stop-editing":
			return fmt.Errorf("it writes what only root may: use spot configs edit --stop %s", approval.Line(name))
		case "setup":
			return fmt.Errorf("it writes what only root may: use spot configs allow %s", approval.Line(name))
		case "revoke-setup":
			return fmt.Errorf("it writes what only root may: use spot configs revoke %s", approval.Line(name))
		}
		return fmt.Errorf("it writes what only root may: use spot mods %s %s", map[string]string{"mod": "allow", "revoke": "revoke"}[verb], name)
	}
	b, err := os.ReadFile("/proc/self/loginuid")
	if err != nil {
		return fmt.Errorf("cannot tell who logged in: %w", err)
	}
	uid, err := loginUser(string(b))
	if err != nil {
		return err
	}
	p, err := lookup(uid)
	if err != nil {
		return err
	}
	// Taking an approval back, and approving what spot manage listed, ask
	// nothing: the password or key that started this is the answer (#101).
	// Everything else is asked at a terminal.
	var tty, out *os.File
	switch verb {
	case "listed", "revoke", "revoke-setup", "theme-remove":
		out = os.Stderr
	default:
		if tty, err = approval.Terminal(); err != nil {
			return err
		}
		defer tty.Close()
		out = tty
	}

	var store approval.Store
	if err := as(p, func() (err error) { store, err = approval.ForUser(p.uid); return }); err != nil {
		return err
	}
	store.Group = p.gid

	switch verb {
	case "theme-remove":
		had, err := theme.Remove(name)
		if err != nil {
			return err
		}
		if !had {
			return fmt.Errorf("the theme %s is not installed", name)
		}
		fmt.Fprintf(out, "the theme %s is removed; your own copy stays\n", name)
		return nil
	case "listed":
		items, err := approval.ParseListed(append([]string{name}, rest...))
		if err != nil {
			return err
		}
		return approveListed(out, func(f func() error) error { return as(p, f) }, store, items)
	case "setup":
		return approveSetup(tty, p, store, name)
	case "edit-setup":
		long, _ := editMinutes(rest)
		return editSetup(tty, p, store, name, long)
	case "stop-editing":
		had, err := store.StopEditing(name)
		if err != nil {
			return err
		}
		if !had {
			return fmt.Errorf("editing mode of the setup %s was not on", approval.Line(name))
		}
		fmt.Fprintf(tty, "editing mode of the setup %s is off: files that changed no longer load until approved\n", approval.Line(name))
		return nil
	case "revoke-setup":
		had, err := store.RevokeSetup(name)
		if err != nil {
			return err
		}
		if !had {
			return fmt.Errorf("the setup %s was not approved", approval.Line(name))
		}
		fmt.Fprintf(out, "the setup %s is no longer approved: its configs will not open\n", approval.Line(name))
		return nil
	}

	if verb == "revoke" {
		had, err := store.Revoke(name)
		if err != nil {
			return err
		}
		if !had {
			return fmt.Errorf("%s was not approved", name)
		}
		fmt.Fprintf(out, "%s is no longer approved\n", name)
		return nil
	}

	if err := store.Usable(); err != nil {
		return err
	}
	// The record is root's: read with root's rights, before the user's.
	old, bad := store.Record(name)
	var m *approval.Mod
	if err := as(p, func() (err error) { m, err = store.Read(name); return }); err != nil {
		return err
	}
	if bad == nil && old != nil && old.Hash == m.Hash {
		fmt.Fprintf(tty, "%s is approved, and has not changed since\n", name)
		return nil
	}
	if why := m.Refused(); len(why) > 0 {
		return fmt.Errorf("%s cannot be approved, its code would not be run:\n  %s", name, strings.Join(why, "\n  "))
	}

	// What spot itself refuses to approve, or to load once approved (a write
	// that reaches its own folders), the writer does not record either: it
	// says so before any word is typed.
	if err := as(p, func() error { return store.Grantable(m, nil, nil) }); err != nil {
		return fmt.Errorf("%s cannot be approved: %w", name, err)
	}

	ok, err := ask(tty, p, store, m, old, bad)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("not approved: %s will not run", name)
	}
	// What is written is what was read above: nothing is read again.
	if err := store.Approve(m); err != nil {
		return err
	}
	fmt.Fprintln(tty, "Approved.")
	return nil
}

// approveListed records each of items as read here, as the user, if it is what
// was listed. All are read and checked first: one that differs, or cannot be
// approved, and none is recorded (#101).
func approveListed(out io.Writer, asUser func(func() error) error, store approval.Store, items []approval.Listed) error {
	if err := store.Usable(); err != nil {
		return err
	}
	var write []func() error
	for _, i := range items {
		shown := approval.Line(i.Name)
		changed := fmt.Errorf("%s is not what was listed: it changed since. Nothing was approved", shown)
		if i.Kind == "setup" {
			var x *approval.Setup
			if err := asUser(func() (err error) { x, err = store.ReadSetup(i.Name); return }); err != nil {
				return fmt.Errorf("%w. Nothing was approved", err)
			}
			if x.Folder != i.Name || x.Hash != i.Hash {
				return changed
			}
			write = append(write, func() error { return store.ApproveSetup(x) })
			continue
		}
		if i.Kind == "theme" {
			var x *theme.Source
			if err := asUser(func() (err error) { x, err = theme.Read(filepath.Join(store.Config, "themes"), i.Name); return }); err != nil {
				return fmt.Errorf("%w. Nothing was approved", err)
			}
			if x.Hash != i.Hash {
				return changed
			}
			write = append(write, func() error { return theme.Install(x) })
			continue
		}
		var m *approval.Mod
		if err := asUser(func() (err error) { m, err = store.Read(i.Name); return }); err != nil {
			return fmt.Errorf("%w. Nothing was approved", err)
		}
		if m.Hash != i.Hash {
			return changed
		}
		if why := m.Refused(); len(why) > 0 {
			return fmt.Errorf("%s cannot be approved, its code would not be run. Nothing was approved:\n  %s", shown, strings.Join(why, "\n  "))
		}
		if err := asUser(func() error { return store.Grantable(m, nil, nil) }); err != nil {
			return fmt.Errorf("%s cannot be approved: %w. Nothing was approved", shown, err)
		}
		write = append(write, func() error { return store.Approve(m) })
	}
	// What is written is what was read above: nothing is read again.
	for n, f := range write {
		if err := f(); err != nil {
			return fmt.Errorf("%s: %w", approval.Line(items[n].Name), err)
		}
		fmt.Fprintf(out, "Approved %s\n", approval.Line(items[n].Name))
	}
	return nil
}

// ask shows what was read and has the words typed: full screen, or printed one
// after the other where the terminal is too small for that.
func ask(tty *os.File, p person, store approval.Store, m *approval.Mod, old *approval.Record, bad error) (bool, error) {
	head := fmt.Sprintf("spot-approve: read by root's writer, for %s", approval.Oneline(p.name))
	var changes, review bytes.Buffer
	fmt.Fprintf(&review, "From: %s\n", approval.Line(store.Mods+"/"+m.Name))
	if bad != nil {
		fmt.Fprintf(&review, "The earlier approval is not used: %s\n", approval.Visible(bad.Error()))
		old = nil
	}
	if old != nil && !approval.WriteDiff(&changes, m, old) {
		changes.WriteString("No file differs: a program of your own that it runs has changed.\n")
	}
	items := approval.Review(&review, m, old)
	fmt.Fprintf(&review, "\nFingerprint: %s\n", m.Hash)
	words := approval.Words(m, items)

	if fits, why := approval.Fits(tty, words, m.Name); !fits {
		fmt.Fprintf(tty, "\n===== %s\n(%s, so everything is printed instead)\n", head, why)
		if old != nil {
			fmt.Fprintf(tty, "\nWhat differs from what you approved:\n%s\n", &changes)
		}
		review.WriteTo(tty)
		return approval.Ask(tty, items, words, m.Name, func() { approval.WriteCode(tty, m) })
	}
	pages := []approval.Page{{Title: "the review", Text: review.String()}}
	if old != nil {
		// What changed is what there is to read first.
		pages = append([]approval.Page{{Title: "what differs from what you approved", Text: changes.String()}}, pages...)
	}
	ok, err := approval.View(tty, head+": "+m.Name, append(pages, approval.Pages(m)...), items, words, m.Name)
	if err != nil {
		return false, fmt.Errorf("the full-screen view failed: %w", err)
	}
	// The view is gone from the screen: what it was about stays in a line.
	fmt.Fprintf(tty, "%s: %s, fingerprint %s\n", head, m.Name, m.Hash)
	return ok, err
}

// approveSetup shows the setup in folder as read here, as the user, and records
// it once the words are typed (#55).
func approveSetup(tty *os.File, p person, store approval.Store, folder string) error {
	if err := store.Usable(); err != nil {
		return err
	}
	var x *approval.Setup
	if err := as(p, func() (err error) { x, err = store.ReadSetup(folder); return }); err != nil {
		return err
	}
	// The record is root's: read with root's rights.
	old, bad := store.SetupRecord(x.Folder)
	if bad == nil && old != nil && old.Hash == x.Hash {
		fmt.Fprintf(tty, "the setup %s is approved, and has not changed since\n", approval.Line(x.Folder))
		return nil
	}

	head := fmt.Sprintf("spot-approve: read by root's writer, for %s", approval.Oneline(p.name))
	var changes, review bytes.Buffer
	if bad != nil {
		fmt.Fprintf(&review, "The earlier approval is not used: %s\n\n", approval.Visible(bad.Error()))
		old = nil
	}
	if old != nil {
		// Said first, and loudest.
		for _, c := range approval.Uncovered(x, old) {
			fmt.Fprintf(&changes, "!! %s IS NO LONGER COVERED: what is in it now runs unchecked\n\n", approval.Line(c))
		}
	}
	if old != nil && !approval.WriteSetupDiff(&changes, x, old) {
		changes.WriteString("No file differs: only what is covered has changed.\n")
	}
	approval.SetupReview(&review, x, old)
	fmt.Fprintf(&review, "\nFingerprint: %s\n", x.Hash)
	words := []string{x.Word()}

	var ok bool
	var err error
	if fits, why := approval.Fits(tty, words, ""); !fits {
		fmt.Fprintf(tty, "\n===== %s\n(%s, so everything is printed instead)\n", head, why)
		if old != nil {
			fmt.Fprintf(tty, "\nWhat differs from what you approved:\n%s\n", &changes)
		}
		review.WriteTo(tty)
		ok, err = approval.Ask(tty, nil, words, "", func() { approval.WriteSetupFiles(tty, x) })
	} else {
		pages := []approval.Page{{Title: "the review", Text: review.String()}}
		if old != nil {
			pages = append([]approval.Page{{Title: "what differs from what you approved", Text: changes.String()}}, pages...)
		}
		ok, err = approval.View(tty, head+": setup "+approval.Oneline(x.Folder), append(pages, approval.SetupPages(x)...), nil, words, "")
		if err != nil {
			return fmt.Errorf("the full-screen view failed: %w", err)
		}
		fmt.Fprintf(tty, "%s: setup %s, fingerprint %s\n", head, approval.Line(x.Folder), x.Hash)
	}
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("not approved: the configs of %s will not open", approval.Line(x.Folder))
	}
	// What is written is what was read above: nothing is read again.
	if err := store.ApproveSetup(x); err != nil {
		return err
	}
	fmt.Fprintln(tty, "Approved.")
	return nil
}

// editSetup turns on editing mode of the approved setup in folder for long,
// once the setup's word is typed (#58, F19). It reads none of the setup's
// files: what loads meanwhile is shown at the next approval.
func editSetup(tty *os.File, p person, store approval.Store, folder string, long time.Duration) error {
	if err := store.Usable(); err != nil {
		return err
	}
	// The record is root's: read with root's rights. Without one there is
	// nothing to edit against: the folder must be the very one approved.
	r, err := store.SetupRecord(folder)
	switch {
	case err != nil:
		return err
	case r == nil:
		return fmt.Errorf("the setup %s is not approved: approve it first with spot configs allow", approval.Line(folder))
	}
	words := []string{(&approval.Setup{Folder: r.Folder, Hash: r.Hash}).Word()}
	text := approval.EditingText(r.Folder, long, time.Now())
	head := fmt.Sprintf("spot-approve: editing mode, for %s", approval.Oneline(p.name))

	var ok bool
	if fits, why := approval.Fits(tty, words, ""); !fits {
		fmt.Fprintf(tty, "\n===== %s\n(%s, so it is printed instead)\n\n%s", head, why, text)
		ok, err = approval.Ask(tty, nil, words, "", nil)
	} else {
		ok, err = approval.View(tty, head+": setup "+approval.Oneline(r.Folder), []approval.Page{{Title: "editing mode", Text: text}}, nil, words, "")
		if err != nil {
			return fmt.Errorf("the full-screen view failed: %w", err)
		}
		fmt.Fprintf(tty, "%s: setup %s, for %d minutes\n", head, approval.Line(r.Folder), int(long.Minutes()))
	}
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("editing mode was not turned on: files of %s that changed do not load", approval.Line(r.Folder))
	}
	e, err := store.StartEditing(r.Folder, time.Now(), long)
	if err != nil {
		return err
	}
	fmt.Fprintf(tty, "Editing mode is on until %s.\n", e.Until.Format("15:04"))
	return nil
}

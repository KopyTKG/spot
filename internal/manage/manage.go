// Package manage gathers what is known of each mod and setup, for `spot mods`
// and for the window of `spot manage`, so that both say the same. It reads;
// it approves and revokes nothing. Widgets are here too (#100).
package manage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/mod"
	"github.com/KopyTKG/spot/internal/modd"
)

// Mod is one folder of the mods folder, and what is known of it.
type Mod struct {
	Name    string
	Invalid bool  // the folder's name cannot be a mod's
	Err     error // it could not be read
	Type    string
	State   approval.State
	Said    string   // its approval, as `spot mods` says it
	PartOf  []string // the approved mods it is approved as part of, a parser not approved on its own
	Now     string   // what the daemon says of it, as `spot mods` adds it; "" for nothing
	Mod     *approval.Mod
	Record  *approval.Record
}

// Short is the mod's state in a word or two, for a list, and whether it is
// one to look at. It agrees with Said.
func (m Mod) Short() (string, bool) {
	switch {
	case m.Invalid:
		return "cannot be a mod", true
	case m.Err != nil:
		return "broken", true
	case len(m.PartOf) > 0:
		return "approved as part of " + strings.Join(m.PartOf, ", "), false
	case m.State == approval.Approved:
		return "approved", false
	case m.State == approval.Changed:
		return "CHANGED", true
	case strings.HasPrefix(m.Said, "approved before 0.11"):
		return "approved before 0.11", true
	}
	return "not approved", true
}

// Describe says how a mod stands against its approval r.
func Describe(state approval.State, r *approval.Record) string {
	switch state {
	case approval.Approved:
		return "approved " + r.Approved.Format("2006-01-02")
	case approval.Changed:
		return "CHANGED since it was approved: will not run"
	}
	return "not approved: will not run"
}

// DescribeNamed is Describe, knowing of approvals the old way.
func DescribeNamed(s approval.Store, name string, state approval.State, r *approval.Record) string {
	if state == approval.NotApproved && s.ApprovedBefore(name) {
		return "approved before 0.11: approve it again, will not run"
	}
	return Describe(state, r)
}

// Doing says what the daemon knows of a mod that runs or fails, starting
// ", " (or " (" for a mod without limits only), as `spot mods` adds it.
func Doing(d modd.Status, known bool) string {
	now := ""
	switch {
	case known && d.Error != "":
		now = fmt.Sprintf(", FAILING since %s, %d times, fault of %s: %s", d.Since, d.Count, d.Fault, approval.Oneline(d.Error))
	case known && d.Running:
		now = ", running"
	}
	if known && d.Unlimited {
		now += " (NO memory or task limit: no systemd user session)"
	}
	return now
}

// Mods are the folders of s's mods folder, hidden ones and files left out, in
// order. doing is what the daemon says of the mods it knows. None when the
// folder is not there.
func Mods(s approval.Store, doing map[string]modd.Status) ([]Mod, error) {
	entries, err := os.ReadDir(s.Mods)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// A parser is approved on its own, or as part of each mod that uses it.
	with := map[string][]string{}
	for _, e := range entries {
		if state, m, _, err := s.State(e.Name()); err == nil && state == approval.Approved {
			for parser := range m.Parsers {
				with[parser] = append(with[parser], e.Name())
			}
		}
	}
	var out []Mod
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if st, err := os.Stat(s.Mods + "/" + name); err != nil || !st.IsDir() {
			continue
		}
		if !mod.ValidName(name) {
			out = append(out, Mod{Name: name, Invalid: true})
			continue
		}
		state, m, r, err := s.State(name)
		if err != nil {
			out = append(out, Mod{Name: name, Err: err, Mod: m})
			continue
		}
		d, known := doing[name]
		said := DescribeNamed(s, name, state, r)
		var partOf []string
		if users := with[name]; len(users) > 0 && state != approval.Approved {
			said = "approved as part of " + strings.Join(users, ", ")
			partOf = users
		}
		out = append(out, Mod{Name: name, Type: m.Provider.Manifest.Type, State: state, Said: said, PartOf: partOf, Now: Doing(d, known), Mod: m, Record: r})
	}
	return out, nil
}

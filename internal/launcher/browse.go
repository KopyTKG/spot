package launcher

// The app browser (#107): every application under one category, and the
// user's own choices about them. Beside hidden-apps and picked-apps, and like
// them data, not configuration:
//
//	pinned-apps     listed first in the launcher, desktop ids one a line
//	app-categories  moved by the user, "id<TAB>category" one a line

import (
	"cmp"
	"slices"
	"strings"
)

const (
	pinnedList   = "pinned-apps"
	categoryList = "app-categories"
)

// Categories are those of the browser, in the order it shows them.
var Categories = []string{
	"Games", "Internet", "Multimedia", "Graphics", "Office", "Development",
	"Education", "Settings", "System", "Utilities", "Other",
}

// byDesktopCategory says which category a main category of the menu
// specification stands for. The first that an entry has wins: what an
// application is for comes before what it also is.
var byDesktopCategory = []struct{ desktop, category string }{
	{"Game", "Games"},
	{"Development", "Development"},
	{"Graphics", "Graphics"},
	{"AudioVideo", "Multimedia"},
	{"Audio", "Multimedia"},
	{"Video", "Multimedia"},
	{"Office", "Office"},
	{"Education", "Education"},
	{"Science", "Education"},
	{"Network", "Internet"},
	{"Settings", "Settings"},
	{"System", "System"},
	{"Utility", "Utilities"},
}

// Group is a category with its applications, by name.
type Group struct {
	Name string
	Apps []*AppEntry
}

// CategoryOf is the one category the application is in: where the user moved
// it, else what its .desktop file says.
func (r *Results) CategoryOf(e *AppEntry) string {
	if c := r.moved[e.ID]; c != "" {
		return c
	}
	return naturalCategory(e)
}

func naturalCategory(e *AppEntry) string {
	for _, m := range byDesktopCategory {
		if slices.Contains(e.Categories, m.desktop) {
			return m.category
		}
	}
	return "Other"
}

// Browsable reports whether the browser shows the application: all but those
// hidden. Where only picked ones are in the launcher, a picked one shows even
// if it was switched off back when the other way was in use.
func (r *Results) Browsable(id string) bool { return !r.off[id] || r.pickOnly && r.picked[id] }

// Groups are the categories that hold something.
func (r *Results) Groups() []Group {
	in := map[string][]*AppEntry{}
	for _, e := range r.apps {
		if r.Browsable(e.ID) {
			c := r.CategoryOf(e)
			in[c] = append(in[c], e)
		}
	}
	var out []Group
	for _, name := range Categories {
		apps := in[name]
		if len(apps) == 0 {
			continue
		}
		slices.SortStableFunc(apps, func(a, b *AppEntry) int {
			return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		out = append(out, Group{name, apps})
	}
	return out
}

// Search ranks every browsable application, whatever its category.
func (r *Results) Search(query string) []*AppEntry {
	apps := slices.DeleteFunc(slices.Clone(r.apps), func(e *AppEntry) bool { return !r.Browsable(e.ID) })
	return rankApps(apps, query, r.frec, r.nowFunc(), 0)
}

// readBrowsed reads what the browser keeps.
func (r *Results) readBrowsed() {
	r.pinned = readList(r.beside(pinnedList))
	r.moved = map[string]string{}
	for line := range readList(r.beside(categoryList)) {
		if id, c, ok := strings.Cut(line, "\t"); ok && slices.Contains(Categories, c) {
			r.moved[id] = c
		}
	}
}

// Pinned reports whether the application is listed first in the launcher.
func (r *Results) Pinned(id string) bool { return r.pinned[id] }

// SetPinned pins or unpins. Pinning also puts the application in the launcher.
func (r *Results) SetPinned(id string, pin bool) error {
	if r.hidden == "" {
		return nil
	}
	if pin {
		if err := r.SetShown(id, true); err != nil {
			return err
		}
	}
	return r.editList(pinnedList, id, pin)
}

// Hide takes the application out of the launcher and the browser, whichever
// way the launcher is chosen. The app center switches it on again.
func (r *Results) Hide(id string) error {
	if r.hidden == "" {
		return nil
	}
	if err := r.editList(pickedList, id, false); err != nil {
		return err
	}
	if err := r.editList(pinnedList, id, false); err != nil {
		return err
	}
	return r.editList("hidden-apps", id, true)
}

// MoveTo puts the application in another category. Moved back to where its
// .desktop file has it, nothing is kept.
func (r *Results) MoveTo(e *AppEntry, category string) error {
	if r.hidden == "" || !slices.Contains(Categories, category) {
		return nil
	}
	r.readChoice()
	lines := map[string]bool{}
	for id, c := range r.moved {
		if id != e.ID {
			lines[id+"\t"+c] = true
		}
	}
	if category != naturalCategory(e) {
		lines[e.ID+"\t"+category] = true
	}
	if err := writeList(r.beside(categoryList), lines); err != nil {
		return err
	}
	r.readChoice()
	return nil
}

// editList puts id in a list beside hidden-apps, or takes it out.
func (r *Results) editList(name, id string, in bool) error {
	list := readList(r.beside(name)) // another may have written meanwhile
	if list[id] != in {
		if in {
			list[id] = true
		} else {
			delete(list, id)
		}
		if err := writeList(r.beside(name), list); err != nil {
			return err
		}
	}
	r.readChoice()
	return nil
}

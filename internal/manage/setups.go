package manage

import (
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/visible"
)

// Setup is one setup that files of spot's config folder belong to.
type Setup struct {
	Folder  string   // the setup's folder, or for Err, what led to it
	Configs []string // the files of the config folder in it, as found there
	Err     error    // it could not be read
	State   approval.State
	Setup   *approval.Setup
	Record  *approval.SetupRecord
}

// Bounds of the look through the config folder.
const (
	mostLooked = 5000 // files
	mostDeep   = 8    // folders down, links followed included
)

// Setups are the setups the files of s's config folder belong to, links
// followed, in order of their folders.
func Setups(s approval.Store) []Setup {
	found := map[string]*Setup{}
	looked := 0
	seen := map[string]bool{}
	var walk func(dir, shown string, depth int)
	walk = func(dir, shown string, depth int) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil || seen[real] || depth > mostDeep {
			return
		}
		seen[real] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if looked >= mostLooked {
				return
			}
			path, as := filepath.Join(dir, e.Name()), filepath.Join(shown, e.Name())
			if e.Name() == ".git" {
				continue
			}
			st, err := os.Stat(path) // through a link
			switch {
			case err != nil:
				continue
			case st.IsDir():
				walk(path, as, depth+1)
				continue
			case !st.Mode().IsRegular():
				continue
			}
			looked++
			folder, err := approval.FindSetup(path)
			key := folder
			if err != nil {
				key = "\x00" + as
			}
			if key == "" {
				continue
			}
			x := found[key]
			if x == nil {
				x = &Setup{Folder: folder, Err: err}
				if err != nil {
					x.Folder = as
				}
				found[key] = x
			}
			x.Configs = append(x.Configs, as)
		}
	}
	walk(s.Config, s.Config, 0)
	var out []Setup
	for _, k := range sorted(found) {
		x := found[k]
		if x.Err == nil {
			x.State, x.Setup, x.Record, x.Err = s.SetupState(x.Folder)
		}
		out = append(out, *x)
	}
	return out
}

// SetupSaid says how a setup stands against its approval.
func SetupSaid(x Setup) string {
	switch {
	case x.Err != nil:
		return "cannot be read"
	case x.State == approval.Approved:
		return "approved " + x.Record.Approved.Format("2006-01-02")
	case x.State == approval.Changed:
		return "CHANGED since it was approved on " + x.Record.Approved.Format("2006-01-02")
	}
	return "not approved"
}

// SetupPages are what there is to read about x: what the writer would review,
// what changed since the approval, every file, and the commands its configs
// run.
func SetupPages(x Setup) []Page {
	var b strings.Builder
	b.WriteString("State: " + SetupSaid(x) + "\n")
	if x.Err != nil {
		b.WriteString(x.Err.Error() + "\n")
	} else {
		approval.SetupReview(&b, x.Setup, x.Record)
	}
	if len(x.Configs) > 0 {
		b.WriteString("\nIn spot's config folder:\n")
		for _, c := range x.Configs {
			b.WriteString("  " + visible.Line(c) + "\n")
		}
	}
	out := []Page{{Title: "Review", Text: b.String()}, commandsPage(x)}
	if x.Setup == nil {
		return out
	}
	now := x.Setup.Texts()
	if x.State == approval.Changed && x.Record != nil {
		out = append(out, changed(now, x.Record.Files)...)
	}
	return append(out, files(now)...)
}

// commandsPage is where every command the setup's configs run, and what of
// them is not covered, is to be listed.
//
// TODO(#57): list them here; until then the page says that they are not.
func commandsPage(Setup) Page {
	return Page{Title: "Commands, and what is not covered", Text: "" +
		"Not listed yet.\n\n" +
		"Every command the configs of this setup run, and what they run that the\n" +
		"setup does not cover, is to be shown here (#57). Until then read the\n" +
		"configs themselves: each is a page of its own.\n"}
}

// SetupName is how a setup is named in a list: its folder, home as ~.
func SetupName(home string, x Setup) string {
	f := x.Folder
	if home != "" {
		if rest, ok := strings.CutPrefix(f, home+"/"); ok {
			f = "~/" + rest
		}
	}
	return visible.Line(f)
}

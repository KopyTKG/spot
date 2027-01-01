package manage

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/theme"
	"gitlab.com/KopyTKG/spot/internal/visible"
)

// Theme is one theme: one spot brings, one installed, or one of the user's own
// that is not yet.
type Theme struct {
	Name      string
	Shipped   bool
	Installed *theme.Source // nil when not
	Own       *theme.Source // the user's own copy, nil without a usable one
	Err       error         // why their copy cannot be installed
	State     approval.State
}

// ThemesDir is where the user keeps themes of their own.
func ThemesDir(s approval.Store) string { return filepath.Join(s.Config, "themes") }

// Themes are all there are, by name. Approved is one that can be switched to
// and is as the user's copy says.
func Themes(s approval.Store) []Theme {
	names := append(theme.InstalledNames(), theme.OwnNames(ThemesDir(s))...)
	for _, t := range theme.All() {
		names = append(names, t.Name)
	}
	slices.Sort(names)
	var out []Theme
	for _, name := range slices.Compact(names) {
		x := Theme{Name: name, State: approval.NotApproved}
		if t, err := theme.Load(name); err == nil && t.Shipped {
			x.Shipped, x.State = true, approval.Approved
			out = append(out, x)
			continue
		}
		if in, err := theme.Installed(name); err == nil && theme.ValidName(name) {
			x.Installed, x.State = in, approval.Approved
		}
		own, err := theme.Read(ThemesDir(s), name)
		switch {
		case err == nil:
			x.Own = own
			if x.Installed != nil && x.Installed.Hash != own.Hash {
				x.State = approval.Changed
			}
		case !errors.Is(err, fs.ErrNotExist):
			x.Err = err
		}
		out = append(out, x)
	}
	return out
}

// ThemeSaid says how a theme stands.
func ThemeSaid(x Theme) string {
	switch {
	case x.Shipped:
		return "comes with spot"
	case x.Err != nil && x.Installed == nil:
		return "cannot be installed"
	case x.Err != nil:
		return "installed; your copy cannot be"
	case x.State == approval.Changed:
		return "CHANGED since it was installed"
	case x.Installed != nil:
		return "installed"
	}
	return "not installed"
}

// ThemePages are what there is to read about x: every file, as approving would
// install it, and what differs from what is installed.
func ThemePages(x Theme) []Page {
	var b strings.Builder
	b.WriteString("State: " + ThemeSaid(x) + "\n")
	if x.Err != nil {
		b.WriteString(visible.Line(x.Err.Error()) + "\n")
	}
	if !x.Shipped {
		b.WriteString("\nApproving copies these files to " + filepath.Join(theme.Folder, x.Name) + ", which only root can\nchange. Every user of this machine can then switch to it.\n")
	}
	out := []Page{{Title: "Review", Text: b.String()}}
	src := x.Own
	if src == nil {
		src = x.Installed
	}
	if src == nil {
		return out
	}
	texts := func(s *theme.Source) map[string]string {
		m := map[string]string{theme.Colours: visible.Text(string(s.Data))}
		if s.Style != nil {
			m[theme.Style] = visible.Text(string(s.Style))
		}
		return m
	}
	now := texts(src)
	if x.State == approval.Changed {
		out = append(out, changed(now, texts(x.Installed))...)
	}
	return append(out, files(now)...)
}

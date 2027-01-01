package manage

// The widgets there are (#100): every config of spot's folder that is one, and
// those daemon.toml puts up from elsewhere.

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/disabled"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/visible"
	"github.com/KopyTKG/spot/internal/widgetrun"
)

// Widget is one widget, and what is known of it.
type Widget struct {
	Name       string   `json:"name"` // the file's, without .toml
	Path       string   `json:"path"`
	Setup      string   `json:"setup,omitempty"` // its setup's folder
	Monitor    string   `json:"monitor,omitempty"`
	Workspaces []string `json:"workspaces,omitempty"`
	Placement  string   `json:"placement"`
	Placed     bool     `json:"placed"`   // monitor or workspaces are the user's, not the config's
	AtStart    bool     `json:"at_start"` // in daemon.toml's widgets
	Enabled    bool     `json:"enabled"`
	Blocked    bool     `json:"blocked"`              // its setup is not approved as it is
	BlockedBy  []string `json:"blocked_by,omitempty"` // the files that differ
	State      string   `json:"state"`                // up, off, hidden or failed
	Reason     string   `json:"reason,omitempty"`     // of hidden and failed
	Log        string   `json:"log"`
	// What the config itself says of where it is, placed or not.
	ConfigMonitor    string   `json:"-"`
	ConfigWorkspaces []string `json:"-"`
}

// Said is the widget's state in a few words, and whether it is one to look at.
func (w Widget) Said() (string, bool) {
	words := []string{w.State}
	if !w.Enabled {
		words = append(words, "disabled")
	}
	if w.Blocked {
		words = append(words, "BLOCKED")
	}
	return strings.Join(words, ", "), w.Blocked || w.State == widgetrun.Failed
}

// Widgets are the widgets of the config folder of s and of the list in
// daemon.toml, in order of their names.
func Widgets(s approval.Store) ([]Widget, error) {
	listed, listErr := config.DaemonWidgets()
	atStart := map[string]bool{}
	paths := map[string]string{} // resolved: as found
	add := func(path string) string {
		real := disabled.Resolve(path)
		if paths[real] == "" {
			paths[real] = path
		}
		return real
	}
	looked := 0
	err := filepath.WalkDir(s.Config, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil
		case d.IsDir():
			if d.Name() == ".git" || d.Name() == "mods" || path == ThemesDir(s) {
				return fs.SkipDir
			}
			return nil
		case looked >= mostLooked:
			return fs.SkipAll
		case filepath.Ext(path) != ".toml":
			return nil
		}
		switch d.Name() {
		case "daemon.toml", "mods.toml", "setup.toml":
			return nil
		}
		looked++
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			return nil
		}
		if cfg, _ := widgetConfig(path); cfg != nil && cfg.Widget() {
			add(path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, name := range listed {
		path, err := filepath.Abs(config.ResolveConfigPath(name))
		if err != nil {
			continue
		}
		atStart[add(path)] = true
	}
	var out []Widget
	for real, path := range paths {
		w := Widget{Name: strings.TrimSuffix(filepath.Base(path), ".toml"), Path: path, AtStart: atStart[real],
			Enabled: !disabled.Is(disabled.Widget, real), Log: widgetrun.LogPath(path)}
		now := widgetrun.Now(path)
		w.State, w.Reason = now.State, now.Reason
		cfg, cfgErr := widgetConfig(path)
		if cfg != nil {
			w.ConfigMonitor, w.ConfigWorkspaces = cfg.Monitor, cfg.Workspaces()
			placed := placement.Of(path)
			placed.Apply(cfg)
			w.Placed = !placed.None()
			w.Monitor, w.Workspaces = cfg.Monitor, cfg.Workspaces()
			w.Placement = cfg.Placement
			if w.Placement == "" {
				w.Placement = "layer " + cfg.WidgetLayer()
			}
		}
		if cfgErr != nil && w.State == widgetrun.Off {
			w.State, w.Reason = widgetrun.Failed, cfgErr.Error()
		}
		w.Setup, w.Blocked, w.BlockedBy = blocked(s, path)
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b Widget) int { return strings.Compare(a.Name+"\x00"+a.Path, b.Name+"\x00"+b.Path) })
	return out, listErr
}

func widgetConfig(path string) (*config.Config, error) {
	data, err := config.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := config.ParseConfigAt(path, data, os.LookupEnv)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// blocked is the setup a config is in, whether that keeps it from opening, and
// which files differ from what was approved.
func blocked(s approval.Store, path string) (folder string, is bool, by []string) {
	folder, err := approval.FindSetup(path)
	if err != nil {
		return "", true, []string{err.Error()}
	}
	if folder == "" {
		return "", false, nil
	}
	state, x, r, err := s.SetupState(folder)
	switch {
	case err != nil:
		return folder, true, []string{err.Error()}
	case state == approval.Approved:
		return folder, false, nil
	case r == nil:
		return folder, true, []string{"the setup was never approved"}
	}
	if _, on := s.Editing(r.Folder, time.Now()); on {
		return folder, false, nil // changed files load meanwhile
	}
	texts := x.Texts()
	for _, p := range changed(texts, r.Files) {
		by = append(by, strings.TrimPrefix(p.Title, "changed "))
	}
	return folder, true, by
}

// WidgetPages are what there is to read about w: how it stands, its log and its
// config.
func WidgetPages(w Widget) []Page {
	var b strings.Builder
	line := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&b, "%-12s %s\n", name+":", visible.Line(value))
		}
	}
	said, _ := w.Said()
	line("State", said)
	line("Why", w.Reason)
	line("Config", w.Path)
	line("Setup", w.Setup)
	line("Blocked by", strings.Join(w.BlockedBy, ", "))
	line("Placement", w.Placement)
	line("Monitor", w.Monitor)
	line("Workspaces", strings.Join(w.Workspaces, ", "))
	if w.Placed {
		line("Placed", "by you, not as the config says: spot widgets place "+w.Name+" --reset")
	}
	if w.AtStart {
		line("At start", "yes, listed in daemon.toml")
	} else {
		line("At start", "no, not in widgets of daemon.toml")
	}
	text := "Not read\n"
	if data, err := config.ReadFile(w.Path); err == nil {
		text = string(data)
	}
	return []Page{{Title: "Widget", Text: b.String()}, recorded("Log", w.Log, w.Name), {Title: visible.Line(filepath.Base(w.Path)), Text: text}}
}

// Package config is what a TOML file means: dialog and daemon configs, validation,
// SPOT_* overrides, placement and the submit templates. No GTK.
package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Source       string `toml:"-"` // the file it was read from, "" when there is none
	Title        string
	Anchor       string // center (default) | top | bottom | left | right
	MarginTop    int    `toml:"margin_top"`    // px kept free above the dialog
	MarginBottom int    `toml:"margin_bottom"` // ... below it
	MarginLeft   int    `toml:"margin_left"`   // ... to its left
	MarginRight  int    `toml:"margin_right"`  // ... to its right
	OffsetX      int    `toml:"offset_x"`      // px to shift the dialog from where the anchor puts it; + is right, - left
	OffsetY      int    `toml:"offset_y"`      // ... + is down, - up
	Width        int
	Height       int
	Style        string // path to CSS, relative to TOML file
	Footer       string
	Keyboard     string // exclusive (default) | on-demand | none
	// Let the keyboard go while the pointer is on another monitor (#90);
	// default [daemon] keyboard_release, else false.
	Release *bool  `toml:"keyboard_release"`
	Toggle  bool   // a keybind dialog: asking for it again closes it, and repeats do not queue up
	Replace bool   // a keybind dialog: it takes the place of the dialog on screen instead of waiting (#74)
	Window  bool   // a normal window, in a process of its own, instead of an overlay (#27)
	Layer   string // "top", "overlay" (above fullscreen windows), or "bottom" / "background" (a widget, #91); default [daemon] layer, else top
	Monitor string // widget: the monitor's name ("DP-1"), or "all" for one on each
	// Widget (#97): where it is relative to windows: "under", "above" or "reserve".
	Placement string
	Workspace any // widget: the workspaces it is shown on, a number, a name or a list
	Order     int // placement = "reserve": where in the strip, lower first
	Items     []Item
	Submit    Submit
	Opacity   *Opacity
	// default [daemon] animation, else none.
	Animation *Animation
	// What that and daemon.toml come to. Set by the shell, which shows it.
	Moves   Moves `toml:"-"`
	Back    *Back
	Backend *Backend            // [backend]
	Menu    *MenuConfig         // [menu]
	Pages   map[string]*Page    `toml:"page"` // [page.<name>]: the config is a menu
	Include []string            // files with more pages and actions
	Actions map[string][]Action // named sets, for actions = "name"
	Files   []string            `toml:"-"` // the files that were included
	Digests map[string]string   `toml:"-"` // of each of them: the SHA-256 of what was parsed
	// What lets a command of it start (#56); nil checks nothing. shell.Check,
	// written out: config is read by the root writer, which starts nothing
	// and so must not link the package that does.
	Check interface {
		Command(line string, env []string, dir string) error
	} `toml:"-"`
	// Set when its setup is in editing mode (#58): the line every dialog and
	// menu of it shows. Never read from the file.
	Editing string `toml:"-"`
	// Ids of the items show_if left out: their values are empty.
	Hidden  []string       `toml:"-"`
	Apps    *AppsConfig    // [apps]: the application index and how apps are launched (type = "apps")
	Sources []SourceConfig // [[sources]]: prefixes that hand the launcher's search to a command (see package launcher)

	// From SPOT_BACK: the caller wants a Back control, and what to run on it.
	backEnv bool
	backCmd string
}

// Back configures the Back control. It is only shown when the caller asks for
// it (--back, or SPOT_BACK in the environment), because only the caller knows
// whether there is anything to go back to.
type Back struct {
	Label string // default "‹ Back"
	Show  string // auto (default: when asked for) | never
}

// Backend is a program that runs as long as the dialog is open: it publishes
// values (from) and answers requests (call) under its name, as a mod does.
type Backend struct {
	Name string // what comes before the dot in from and call
	Run  string `spot:"command"`
}

// Opacity fades the dialog itself depending on where the pointer is.
// Percentages are 0-100. Without an [opacity] table the defaults below apply;
// set outside = 100 for a constant, opaque dialog.
type Opacity struct {
	Inside     *float64 `toml:"inside"`     // % while the pointer is over the dialog (default 100)
	Outside    *float64 `toml:"outside"`    // % while the pointer is outside it (default 85)
	Transition *int     `toml:"transition"` // fade time in ms (default 150, 0 = instant)
}

type Item struct {
	Include      string // a file whose items stand here; the entry has no other key
	ShowIf       string `toml:"show_if" spot:"command"` // the item is there only when this exits 0 (#88)
	Type         string // field | password | text | select | list | apps | tiles | toggle | scale | switch | button | segmented | separator | meter | graph | image | info
	ID           string
	Label        string
	Placeholder  string
	Default      any      // string; bool for toggle, number for scale
	DefaultRun   string   `toml:"default_run" spot:"command"` // a command printing the value to start with
	Options      []string // select, list
	Stdin        bool     // list: read newline-delimited options from stdin
	Height       int      // list, text: min content height in px; image, tiles with picture: of the picture; graph: of the graph (default 48)
	Points       int      // graph: how many readings it shows (default 60)
	Columns      int      // tiles: max children per row (default 3); grid: how many items side by side (default 2)
	Position     int      `toml:"position"` // split: the first part's share in percent (default 50)
	Vertical     bool     `toml:"vertical"` // split: the second part below the first, not beside it
	Picture      string   `spot:"command"`  // tiles with run or from: a command printing the file of a tile's picture
	Accepts      []string // tiles: the ids of the lists and tiles whose rows may be put on a tile
	OnDrop       string   `toml:"on_drop" spot:"command"` // ... and the command that moves {value} to the tile {key}
	Items        []string // row, column, grid: the ids of the items in it
	Tiles        []Tile   // tiles: per-tile icon/label/value
	Current      string   // tiles: value of the tile marked as the live setting (.spot-active); "default": the starting one
	Multi        bool     // list: allow several rows to be selected
	Manage       bool     // apps: every application with a switch, shown in the launcher or not (#89)
	Browse       bool     // apps: by category, in two cards that cascade (#107)
	Check        bool     // list, apps with sources: tick several rows; ticks stay while searching
	Match        string   // list: "contains" (default) | "smart" (see smartScore)
	Details      bool     // list: rows are "NAME<TAB>DETAIL", the detail under the name
	Headers      []string // list: rows are "A<TAB>B<TAB>…", shown as cells under these headers; the value is the first
	Value        string   // info: what it shows (or state, or from)
	Copy         bool     // info: picking the row copies the value
	File         string   // image: the picture to show (or state: a command naming it)
	Preview      string   `spot:"command"`       // list, apps: a command run for the selected row, shown beside
	PreviewType  string   `toml:"preview_type"`  // "text" (default) | "image"
	PreviewWidth int      `toml:"preview_width"` // px (default 360)
	Separator    *string  // list (multi): joins the selected options (default newline)
	Query        string   // list, apps: text the search box starts with (SPOT_QUERY overrides it)
	HideEmpty    bool     `toml:"hide_empty"` // list, apps: the results list is hidden while it has no rows (a bare search bar)
	Refresh      int      // list with run, from or parse, control with state or from: ms between readings while open (0: only on F5, after an action)
	Open         *bool    // collapsible: open the first time; what the user does is remembered after that
	Grouped      bool     // collapsible: its one list or tiles item has rows "GROUP<TAB>ROW", a block per group
	// Of 0.27 and before: kept so that a config using them says so.
	Collapsible any      `toml:"collapsible" schema:"-"`
	Collapsed   any      `toml:"collapsed" schema:"-"`
	GroupSep    any      `toml:"group_separator" schema:"-"`
	Fold        bool     `toml:"-"` // list, tiles: inside a grouped collapsible
	FoldOpen    bool     `toml:"-"` // ... whose groups start open
	On          *string  // toggle: value when checked (default "true")
	Off         *string  // toggle: value when unchecked (default "false")
	Min         *float64 // scale (default 0), stepper (default none)
	Max         *float64 // scale (default 100), stepper (default none)
	Step        *float64 // scale, stepper (default 1)
	Required    bool     // field, password, text, select, list: must not be empty
	Pattern     string   // field, password, text: regexp the value must match
	Error       string   // message shown when the item is invalid

	// Live controls: they apply at once and the dialog stays open (see live.go).
	State    string     `spot:"command"`                  // switch, segmented, scale, list (switches): command printing the current value
	OnChange string     `toml:"on_change" spot:"command"` // ... and the command that applies a new one
	Look     string     // switch: "switch" (default) | "button" | "checkbox"
	Labels   []string   // segmented: what each option shows (default: the option)
	Exec     string     `spot:"command"` // button: the command it runs
	Action   ActionCall `spot:"action"`  // button: a built-in action it does instead: { do = "...", <its arguments> }
	Close    bool       // button: start the command and close the dialog
	Timeout  int        // ms a control's command may take (default 10000)
	// meter, graph: past these the row is marked, for a stylesheet (see MeterLevel).
	WarnBelow *float64 `toml:"warn_below"`
	WarnAbove *float64 `toml:"warn_above"`
	CritBelow *float64 `toml:"crit_below"`
	CritAbove *float64 `toml:"crit_above"`
	Format    string   // meter, graph: the text beside the bar; stepper: its text; with {value} (default "{value}")
	Switches  bool     // list: rows are "LABEL<TAB>KEY<TAB>on|off"; rows with a state are switches

	// Mods (see mods.go).
	From             string // list, switch, segmented, scale: <mod>.<value> to show
	Call             string // the same and button: <mod>.<request> a change makes
	Run              string `spot:"command"` // list: a command whose output goes through parse
	Parse            string // list: the parser for what run prints
	AllowLeadingDash bool   `toml:"allow_leading_dash"`
	Actions          string // the name of a set in [actions]
	Rows             []Row  `toml:"-"` // what from or parse gave, before the dialog opens
	Note             string `toml:"-"` // why it gave nothing, or something old
	DefaultNote      string `toml:"-"` // why default_run gave nothing

	pattern *regexp.Regexp
}

type Tile struct {
	Icon  string // text rendered large above the label (NF glyph, emoji, etc.)
	Label string
	Value string // returned as the item's value when selected
	Class string // CSS classes of this tile, beside spot-value-<value>

	ShowIf string `toml:"show_if" spot:"command"` // the tile is there only when this exits 0

	Actions string // the name of a set in [actions], instead of the item's
	Dialog  string // picking it shows another config, with Back to here

	// A tile with a state shows whether something is on. With on_change (or
	// call) picking it flips that, and the dialog stays open.
	State    string `spot:"command"`                  // command printing on or off
	OnChange string `toml:"on_change" spot:"command"` // command that applies {value}
	From     string // or a mod's value, and
	Call     string // the request a flip makes
}

// Live reports whether the tile shows a state; Flips whether picking it changes it.
func (t *Tile) Live() bool  { return t.State != "" || t.From != "" }
func (t *Tile) Flips() bool { return t.OnChange != "" || t.Call != "" }

type Submit struct {
	Exec   string `spot:"command"` // command template; {id} substituted from field values
	Stdout string // print template to stdout on submit (exit 1 on cancel)
	Format string // "json": print every item's value as a JSON object
	Spawn  bool   // (exec only) fire-and-forget then close

	Copy    string   // text put on the clipboard, a template like stdout; no shell
	Call    string   // <mod>.<request> made instead of exec
	Args    []string // its arguments, each a template
	OnError string   `toml:"on_error"` // (exec only) show (default) | exit
}

// ResolveConfigPath maps the command-line argument to a config file. An
// argument that is not an existing file and looks like a bare name
// ("ssh") is looked up as $XDG_CONFIG_HOME/spot/<name>.toml.
func ResolveConfigPath(arg string) string {
	if _, err := os.Stat(arg); err == nil {
		return arg
	}
	if arg == "" || strings.ContainsRune(arg, filepath.Separator) || strings.HasSuffix(arg, ".toml") {
		return arg
	}
	dir := configDir()
	if dir == "" {
		return arg
	}
	return filepath.Join(dir, arg+".toml")
}

// BaseStyle is the stylesheet every widget starts from: spot.css beside the
// configs. "" without a home.
func BaseStyle() string {
	if dir := configDir(); dir != "" {
		return filepath.Join(dir, "spot.css")
	}
	return ""
}

// configDir is ${XDG_CONFIG_HOME:-~/.config}/spot, or "" without a home.
func configDir() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "spot")
}

// ParseConfig decodes and validates a config, and applies the SPOT_* overrides
// looked up through env.
func ParseConfig(data []byte, env func(string) (string, bool)) (*Config, error) {
	return ParseConfigAt("", data, env)
}

// ParseConfigAt is ParseConfig for the file at path, which can include others.
func ParseConfigAt(path string, data []byte, env func(string) (string, bool)) (*Config, error) {
	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, menuHint(data, err)
	}
	if err := cfg.include(path); err != nil {
		return nil, err
	}
	if err := cfg.includeItems(path); err != nil {
		return nil, err
	}
	if err := cfg.meantAsMenu(data); err != nil {
		return nil, err
	}
	applyEnv(&cfg, env)
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// applyEnv lets one shared config be parameterised per invocation.
func applyEnv(cfg *Config, env func(string) (string, bool)) {
	if v, ok := env("SPOT_TITLE"); ok {
		cfg.Title = v
	}
	if v, ok := env("SPOT_FOOTER"); ok {
		cfg.Footer = v
	}
	if v, ok := env("SPOT_BACK"); ok && v != "" {
		cfg.backEnv, cfg.backCmd = true, v
	}
	if v, ok := env("SPOT_PLACEHOLDER"); ok {
		for i := range cfg.Items {
			t := cfg.Items[i].Type
			if t == "field" || t == "password" || t == "text" || t == "list" || t == "apps" {
				cfg.Items[i].Placeholder = v
				break
			}
		}
	}
	if v, ok := env("SPOT_QUERY"); ok {
		for i := range cfg.Items {
			if t := cfg.Items[i].Type; t == "list" || t == "apps" {
				cfg.Items[i].Query = v
				break
			}
		}
	}
	if v, ok := env("SPOT_DEFAULT"); ok {
		for i := range cfg.Items {
			if takesDefault(cfg.Items[i].Type) {
				cfg.Items[i].Default, cfg.Items[i].DefaultRun = v, "" // the caller said
				break
			}
		}
	}
	// SPOT_DEFAULT_<ID> targets one item by id (upper-cased, non-alphanumerics
	// as "_") and wins over SPOT_DEFAULT, so a config with several sections can
	// pre-select each one.
	for i := range cfg.Items {
		it := &cfg.Items[i]
		if it.ID == "" || !takesDefault(it.Type) {
			continue
		}
		if v, ok := env("SPOT_DEFAULT_" + strings.ToUpper(SanitizeID(it.ID))); ok {
			it.Default, it.DefaultRun = v, ""
		}
		// SPOT_CURRENT_<ID> marks the tile that is the live setting, e.g. the
		// power profile in use, independently of what is selected.
		if v, ok := env("SPOT_CURRENT_" + strings.ToUpper(SanitizeID(it.ID))); ok && it.Type == "tiles" {
			it.Current = v
		}
	}
}

// takesDefault reports whether an item type has a default value.
func takesDefault(t string) bool {
	switch t {
	case "field", "text", "select", "list", "tiles", "toggle", "scale", "stepper", "switch", "segmented":
		return true
	}
	return false
}

// Browsing is the item that makes the dialog an app browser, nil for none.
func (c *Config) Browsing() *Item {
	for i := range c.Items {
		if c.Items[i].Type == "apps" && c.Items[i].Browse {
			return &c.Items[i]
		}
	}
	return nil
}

func (c *Config) validate() error {
	if err := c.checkWidget(); err != nil {
		return err
	}
	if c.Window && c.HasPassword() {
		return ErrPasswordWindow
	}
	if err := c.Animation.check(); err != nil {
		return err
	}
	switch c.Submit.Format {
	case "", "json":
	default:
		return fmt.Errorf("submit.format: unknown format %q (want \"json\")", c.Submit.Format)
	}
	if c.Submit.Format != "" && c.Submit.Stdout != "" {
		return errors.New("submit.format and submit.stdout both write to stdout; set only one")
	}
	switch c.Submit.OnError {
	case "", "show", "exit":
	default:
		return fmt.Errorf("submit.on_error: unknown mode %q (want \"show\" or \"exit\")", c.Submit.OnError)
	}
	if c.Backend != nil {
		switch {
		case !modName.MatchString(c.Backend.Name):
			return fmt.Errorf("backend.name: %q: lowercase letters, digits, - and _, starting with a letter", c.Backend.Name)
		case strings.TrimSpace(c.Backend.Run) == "":
			return errors.New("backend.run: say the command that starts it")
		}
	}
	if c.Back != nil {
		switch c.Back.Show {
		case "", "auto", "never":
		default:
			return fmt.Errorf("back.show: unknown mode %q (want \"auto\" or \"never\")", c.Back.Show)
		}
	}
	if err := c.checkMenu(); err != nil {
		return err
	}
	if err := c.checkActions(); err != nil {
		return err
	}
	if err := ValidateSources(c.Sources); err != nil {
		return err
	}
	if err := c.checkValueVars(); err != nil {
		return err
	}
	if err := c.checkModValues(); err != nil {
		return err
	}
	if err := c.checkSubmit(); err != nil {
		return err
	}
	if c.MarginTop < 0 || c.MarginBottom < 0 || c.MarginLeft < 0 || c.MarginRight < 0 {
		return errors.New("margin_top, margin_bottom, margin_left and margin_right must not be negative (use offset_x / offset_y to shift)")
	}
	if c.Apps != nil && c.Apps.Rank != "" && c.Apps.Rank != "mime" {
		return fmt.Errorf("apps.rank: unknown %q (want \"mime\")", c.Apps.Rank)
	}
	if c.Apps != nil && (c.Apps.IconSize < 0 || c.Apps.IconSizeSel < 0) {
		return fmt.Errorf("apps.icon_size and apps.icon_size_selected must not be negative")
	}
	for i := range c.Items {
		it := &c.Items[i]
		switch it.Type {
		case "apps":
			if it.Multi || it.Stdin || len(it.Options) > 0 {
				return fmt.Errorf("item %q: an apps item takes no options, stdin or multi", it.ID)
			}
			if c.Apps == nil {
				c.Apps = &AppsConfig{}
			}
			if it.Match == "" {
				it.Match = "smart"
			}
			if it.Browse {
				switch {
				case len(c.Items) > 1 || len(c.Sources) > 0 || c.Submits():
					return fmt.Errorf("item %q: browse stands alone: no other item, [[sources]] or [submit]", it.ID)
				case it.Manage || it.Check || it.Actions != "" || it.Preview != "" || it.HideEmpty:
					return fmt.Errorf("item %q: browse takes no manage, check, actions, preview or hide_empty", it.ID)
				case c.Window || c.Widget():
					return fmt.Errorf("item %q: browse is an overlay dialog: no window, no widget", it.ID)
				case c.Apps.Rank == "mime":
					return fmt.Errorf("item %q: browse does not go with rank = \"mime\"", it.ID)
				}
			}
			if it.Manage && !c.Apps.Hides() {
				return fmt.Errorf("item %q: manage switches what the launcher leaves out: not with hideable = false or rank = \"mime\"", it.ID)
			}
			if it.Manage && (it.Check || it.Actions != "" || it.Preview != "" || len(c.Sources) > 0 || c.Submits()) {
				return fmt.Errorf("item %q: manage takes no check, actions, preview, [[sources]] or [submit]", it.ID)
			}
		case "list":
		default:
			if it.HideEmpty {
				return fmt.Errorf("item %q: hide_empty only applies to lists and apps", it.ID)
			}
		}
		if it.Collapsible != nil || it.Collapsed != nil || it.GroupSep != nil {
			return fmt.Errorf("item %q: collapsible, collapsed and group_separator are gone since 0.28.0: "+
				"put the item in an [[items]] of type = \"collapsible\" with grouped = true (docs/toml.md#collapsible)", it.ID)
		}
		if it.Type != "collapsible" && (it.Open != nil || it.Grouped) {
			return fmt.Errorf("item %q: open and grouped only apply to a collapsible", it.ID)
		}
		if it.Browse && it.Type != "apps" {
			return fmt.Errorf("item %q: browse only applies to apps", it.ID)
		}
		if it.Manage && it.Type != "apps" {
			return fmt.Errorf("item %q: manage only applies to apps", it.ID)
		}
		if it.Pattern != "" {
			re, err := regexp.Compile(it.Pattern)
			if err != nil {
				return fmt.Errorf("item %q: pattern: %w", it.ID, err)
			}
			it.pattern = re
		}
		switch it.Match {
		case "", "contains", "smart":
		default:
			return fmt.Errorf("item %q: match: unknown mode %q (want \"contains\" or \"smart\")", it.ID, it.Match)
		}
		if err := it.validateContainer(); err != nil {
			return err
		}
		if err := it.validateLive(); err != nil {
			return err
		}
		if err := it.validateMods(); err != nil {
			return err
		}
		if it.Type == "scale" {
			if it.MinValue() > it.MaxValue() {
				return fmt.Errorf("item %q: min is greater than max", it.ID)
			}
		}
	}
	if err := c.checkDrops(); err != nil {
		return err
	}
	return c.checkLayout()
}

// Valid reports whether value satisfies the item's required / pattern rules.
func (it *Item) Valid(value string) bool {
	if value == "" {
		return !it.Required
	}
	return it.pattern == nil || it.pattern.MatchString(value)
}

// HasPattern reports whether values are checked against a pattern.
func (it *Item) HasPattern() bool { return it.pattern != nil }

// DefaultString renders Default as text whatever its TOML type.
func (it *Item) DefaultString() string {
	switch v := it.Default.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return FormatNumber(v)
	default:
		return fmt.Sprint(v)
	}
}

func (it *Item) DefaultBool() bool {
	switch v := it.Default.(type) {
	case bool:
		return v
	case string:
		on := it.OnValue()
		return v == on || strings.EqualFold(v, "true")
	}
	return false
}

func (it *Item) OnValue() string {
	if it.On != nil {
		return *it.On
	}
	return "true"
}

func (it *Item) OffValue() string {
	if it.Off != nil {
		return *it.Off
	}
	return "false"
}

func (it *Item) MinValue() float64 {
	if it.Min != nil {
		return *it.Min
	}
	return 0
}

func (it *Item) MaxValue() float64 {
	if it.Max != nil {
		return *it.Max
	}
	return 100
}

func (it *Item) StepValue() float64 {
	if it.Step != nil && *it.Step > 0 {
		return *it.Step
	}
	return 1
}

// StepperBounds are a stepper's min and max: without them it has none.
func (it *Item) StepperBounds() (lo, hi float64) {
	lo, hi = math.Inf(-1), math.Inf(1)
	if it.Min != nil {
		lo = *it.Min
	}
	if it.Max != nil {
		hi = *it.Max
	}
	return lo, hi
}

// StepperDefault is the number a stepper starts at: its default, else 0, kept
// within its bounds.
func (it *Item) StepperDefault() float64 {
	v := 0.0
	if f, err := strconv.ParseFloat(it.DefaultString(), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		v = f
	}
	lo, hi := it.StepperBounds()
	return math.Min(math.Max(v, lo), hi)
}

// ScaleDefault is the slider's starting position, clamped into [min, max].
func (it *Item) ScaleDefault() float64 {
	v := it.MinValue()
	if s := it.DefaultString(); s != "" {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			v = f
		}
	}
	return max(it.MinValue(), min(it.MaxValue(), v))
}

func (it *Item) JoinWith() string {
	if it.Separator != nil {
		return *it.Separator
	}
	return "\n"
}

// SanitizeID strips characters that GApplication ID validation rejects.
func SanitizeID(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := b.String()
	if out == "" {
		out = "cfg"
	}
	return out
}

// BackSpec is the Back control of one dialog.
type BackSpec struct {
	Label string
	Cmd   string // run when Back is used; may be empty
}

// BackSpec reports the Back control this dialog gets, or nil for none. flag is
// --back on the command line; SPOT_BACK (already read into the config) asks
// for it too and also names the command to run. A config can opt out with
// back.show = "never" (a top-level menu, say, whatever its caller exports).
func (c *Config) BackSpec(flag bool) *BackSpec {
	if c.Back != nil && c.Back.Show == "never" {
		return nil
	}
	if !flag && !c.backEnv {
		return nil
	}
	b := &BackSpec{Label: "\u2039 Back", Cmd: c.backCmd}
	if c.Back != nil && c.Back.Label != "" {
		b.Label = c.Back.Label
	}
	return b
}

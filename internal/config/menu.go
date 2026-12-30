package config

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/pelletier/go-toml/v2"
)

// A config with [page.<name>] tables is a menu: pages of entries in one window.

// MenuConfig is [menu].
type MenuConfig struct {
	Start       string // the first page; default "main"
	Placeholder string // of the search box
	Height      int    // of the list, px
	Terminal    string `spot:"command"` // the command that opens a terminal; default xdg-terminal-exec
	Columns     int    // pages as a grid of tiles, this many wide; 0 or 1: a list
	Search      *bool  // the search box shown while empty (default true); typing searches either way
}

// SearchShown is whether the menu's search box is there while nothing is
// typed. Without it, typing still searches: the box comes with the first key
// and goes when it is empty again.
func (c *Config) SearchShown() bool {
	return c.Menu == nil || c.Menu.Search == nil || *c.Menu.Search
}

// Page is one [page.<name>]. Its rows are the entries written there, and, before
// them, those a mod gives: from a value (From), or from a parser reading what a
// command of the menu prints (Run and Parse). A row of the second kind never
// holds a command: what picking it does is written here, once for the page.
type Page struct {
	Title   string
	Entry   []Entry
	Columns int // of this page, instead of [menu] columns

	From  string // <mod>.<value>
	Run   string `spot:"command"` // a command whose output Parse reads; $SPOT_PICKED and, live, $SPOT_QUERY
	Parse string // a parser mod
	Ask   string // <mod>.<request>: the rows it returns, asked with the pick before (and the query, live)
	Group bool   // show only the rows of the group picked on the page before

	Check    bool // tick several rows: exec and terminal get them in $SPOT_VALUES, call as its arguments
	Live     bool // what is typed is the query of run or ask, not a filter of the rows
	Delay    *int `toml:"delay"`     // live: ms after the last key (default 150)
	MinChars int  `toml:"min_chars"` // live: the shortest query asked (default 1)
	Timeout  int  // ms before run or ask is given up (default 10000; live 5000)
	Refresh  int  // from, run: ms between fetches of the rows while the page is shown (0: only on F5)

	Actions string // the name of a set in [actions], for the rows of this page

	// What picking such a row does: exactly one of these.
	Then     string // go to this page
	Exec     string `spot:"command"` // run, with the row in $SPOT_VALUE and $SPOT_LABEL
	Terminal string `spot:"command"` // the same, in a terminal
	Call     string // <mod>.<request>, with the row's key

	Hold             bool // terminal only
	AllowLeadingDash bool `toml:"allow_leading_dash"`
}

// Dynamic reports whether a mod or a command gives rows of the page.
func (p *Page) Dynamic() bool { return p.From != "" || p.Parse != "" || p.Run != "" || p.Ask != "" }

// Picks reports whether the page's rows depend on what was picked before it:
// they are fetched again for each pick. A group page filters one fetch instead.
func (p *Page) Picks() bool { return (p.Run != "" || p.Ask != "") && !p.Group }

// Debounce is how long a live page waits after the last key.
func (p *Page) Debounce() time.Duration {
	if p.Delay == nil {
		return 150 * time.Millisecond
	}
	return time.Duration(*p.Delay) * time.Millisecond
}

// MinQuery is the shortest query a live page asks for.
func (p *Page) MinQuery() int {
	if p.MinChars <= 0 {
		return 1
	}
	return p.MinChars
}

// FetchTimeout is how long run or ask may take.
func (p *Page) FetchTimeout() time.Duration {
	switch {
	case p.Timeout > 0:
		return time.Duration(p.Timeout) * time.Millisecond
	case p.Live:
		return 5 * time.Second
	}
	return 10 * time.Second
}

// leads are the pages that picking something on p goes to.
func (p *Page) leads() []string {
	var out []string
	for _, e := range p.Entry {
		if e.Page != "" {
			out = append(out, e.Page)
		}
	}
	if p.Then != "" {
		out = append(out, p.Then)
	}
	return out
}

// Entry is one row. It does exactly one of Page, Exec, Terminal, Open, Dialog,
// Action, or State with OnChange.
type Entry struct {
	Label    string
	Page     string     // go to this page
	Exec     string     `spot:"command"` // close the menu and run a command
	Terminal string     `spot:"command"` // close the menu and run a command in a terminal
	Open     string     // close the menu and open a file or URL
	Dialog   string     // show another config in this window, with Back to here
	Action   ActionCall `spot:"action"` // close the menu and do a built-in action: { do = "...", <its arguments> }
	Hold     bool       // terminal only: wait for Enter before the terminal closes
	Back     bool       // exec only: the command's dialog gets a Back to this page
	Actions  string     // the name of a set in [actions], instead of the page's

	Heading  string // the title of a section; the entry is nothing else
	Keywords string // words a search finds the entry by, not shown
	Confirm  string // a question asked before exec, terminal or open
	ShowIf   string `toml:"show_if" spot:"command"` // the entry is there only when this exits 0 (#88)

	// What it is set to now, shown after the label: a command's last line, or
	// a mod's or a backend's value.
	ValueRun  string `toml:"value_run" spot:"command"`
	ValueFrom string `toml:"value_from"`

	// A switch: Enter flips it and the menu stays.
	State    string  `spot:"command"`                  // command printing on or off
	OnChange string  `toml:"on_change" spot:"command"` // command that applies {value}
	Look     string  // "switch" (default) | "button" | "checkbox"
	On       *string // the value when on (default "true")
	Off      *string // the value when off (default "false")
}

const (
	maxPages   = 500
	maxEntries = 10000
)

// IsMenu reports whether the config is a menu.
func (c *Config) IsMenu() bool { return len(c.Pages) > 0 }

// StartPage is the menu's first page.
func (c *Config) StartPage() string {
	if c.Menu != nil && c.Menu.Start != "" {
		return c.Menu.Start
	}
	return "main"
}

// PageTitle is what a page is called on screen.
func (c *Config) PageTitle(name string) string {
	if p := c.Pages[name]; p != nil && p.Title != "" {
		return p.Title
	}
	if name == c.StartPage() {
		return c.Title
	}
	return name
}

// PagePath is the way from the start page to name, both included, over the
// fewest pages; nil when no entry leads there.
func (c *Config) PagePath(name string) []string {
	start := c.StartPage()
	from := map[string]string{start: ""}
	queue := []string{start}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if p == name {
			var path []string
			for ; p != ""; p = from[p] {
				path = append(path, p)
			}
			slices.Reverse(path)
			return path
		}
		for _, next := range c.Pages[p].leads() {
			if _, seen := from[next]; !seen {
				from[next] = p
				queue = append(queue, next)
			}
		}
	}
	return nil
}

// WithoutIcon is a label without the glyph and spaces in front of it.
func WithoutIcon(label string) string {
	return strings.TrimLeftFunc(label, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Co, r) || unicode.Is(unicode.So, r)
	})
}

// include reads the pages of the files c.Include names. They are looked for
// relative to the config and must lie below its folder, links followed.
func (c *Config) include(path string) error {
	if len(c.Include) == 0 {
		return nil
	}
	if path == "" {
		return errors.New("include: only a config file can include others")
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	var files []string
	for _, pattern := range c.Include {
		found, err := included(root, filepath.Dir(path), pattern)
		if err != nil {
			return err
		}
		files = append(files, found...)
	}
	if len(files) > maxIncludes {
		return fmt.Errorf("include: more than %d files", maxIncludes)
	}
	for _, f := range files {
		part, err := c.readIncluded(f, "[page.*] and [actions] tables", "page", "actions")
		if err != nil {
			return err
		}
		c.Files = append(c.Files, f)
		for name, p := range part.Pages {
			if _, ok := c.Pages[name]; ok {
				return fmt.Errorf("include %s: page %q is defined twice", f, name)
			}
			if c.Pages == nil {
				c.Pages = map[string]*Page{}
			}
			c.Pages[name] = p
		}
		for name, set := range part.Actions {
			if _, ok := c.Actions[name]; ok {
				return fmt.Errorf("include %s: actions %q are defined twice", f, name)
			}
			if c.Actions == nil {
				c.Actions = map[string][]Action{}
			}
			c.Actions[name] = set
		}
	}
	return nil
}

// meantAsMenu refuses a config that was meant as a menu and, misspelled, would
// open as an empty window.
func (c *Config) meantAsMenu(data []byte) error {
	if c.IsMenu() || len(c.Items) > 0 {
		return nil
	}
	var keys map[string]any
	if toml.Unmarshal(data, &keys) != nil {
		return nil
	}
	for _, k := range []string{"page", "pages", "include", "menu"} {
		if _, ok := keys[k]; ok {
			return errors.New("this looks like a menu, but it has no entries: write [[page.<name>.entry]]")
		}
	}
	return nil
}

// menuHint says how a page is written when that is likely what went wrong.
func menuHint(data []byte, err error) error {
	if bytes.Contains(data, []byte("[page.")) && strings.Contains(err.Error(), "table") {
		return fmt.Errorf("%w (an entry of a page is [[page.<name>.entry]], with two brackets)", err)
	}
	return err
}

// PageColumns is how many tiles wide a page is; 1 means a list.
func (c *Config) PageColumns(name string) int {
	if p := c.Pages[name]; p != nil && p.Columns > 0 {
		return p.Columns
	}
	if c.Menu != nil && c.Menu.Columns > 0 {
		return c.Menu.Columns
	}
	return 1
}

const maxColumns = 12

func (c *Config) checkMenu() error {
	if !c.IsMenu() {
		if c.Menu != nil {
			return errors.New("[menu] without any [page.*]")
		}
		return nil
	}
	if len(c.Items) > 0 || c.Submit.Exec != "" || c.Submit.Stdout != "" || c.Submit.Format != "" ||
		c.Submit.Copy != "" || c.Submit.Call != "" || c.Apps != nil || len(c.Sources) > 0 {
		return errors.New("a menu has pages only: no [[items]], [submit], [apps] or [[sources]]")
	}
	if c.Menu != nil && (c.Menu.Columns < 0 || c.Menu.Columns > maxColumns) {
		return fmt.Errorf("menu.columns: 1 to %d", maxColumns)
	}
	if len(c.Pages) > maxPages {
		return fmt.Errorf("more than %d pages", maxPages)
	}
	if c.Pages[c.StartPage()] == nil {
		return fmt.Errorf("no [page.%s] to start on", c.StartPage())
	}
	entries := 0
	for _, name := range slices.Sorted(mapKeys(c.Pages)) {
		p := c.Pages[name]
		if p.Columns < 0 || p.Columns > maxColumns {
			return fmt.Errorf("page %q: columns: 1 to %d", name, maxColumns)
		}
		if err := c.checkDynamic(name, p); err != nil {
			return err
		}
		if len(p.Entry) == 0 && !p.Dynamic() {
			return fmt.Errorf("page %q has no entries", name)
		}
		entries += len(p.Entry)
		for i, e := range p.Entry {
			where := fmt.Sprintf("page %q, entry %d", name, i+1)
			if e.Heading != "" {
				switch {
				case !reflect.DeepEqual(e, Entry{Heading: e.Heading, ShowIf: e.ShowIf}):
					return fmt.Errorf("%s: a heading takes no other keys", where)
				case strings.ContainsAny(e.Heading, "\n\r"):
					return fmt.Errorf("%s: a heading is one line", where)
				case c.PageColumns(name) > 1:
					return fmt.Errorf("%s: headings are for pages shown as a list (columns = 1)", where)
				}
				continue
			}
			if strings.TrimSpace(e.Label) == "" {
				return fmt.Errorf("%s: no label", where)
			}
			if strings.ContainsAny(e.Label, "\n\r") {
				return fmt.Errorf("%s: a label is one line", where)
			}
			actions := 0
			for _, a := range []string{e.Page, e.Exec, e.Terminal, e.Open, e.Dialog, e.State + e.OnChange} {
				if a != "" {
					actions++
				}
			}
			if e.Action != nil {
				actions++
			}
			if actions != 1 {
				return fmt.Errorf("%s (%q): wants exactly one of page, exec, terminal, open, dialog, action, or state with on_change", where, WithoutIcon(e.Label))
			}
			if e.Action != nil {
				if err := e.Action.check(); err != nil {
					return fmt.Errorf("%s (%q): %w", where, WithoutIcon(e.Label), err)
				}
			}
			switch {
			case (e.State == "") != (e.OnChange == ""):
				return fmt.Errorf("%s: a switch needs both state and on_change", where)
			case e.State == "" && (e.Look != "" || e.On != nil || e.Off != nil):
				return fmt.Errorf("%s: look, on and off go with a switch", where)
			case e.Look != "" && e.Look != "switch" && e.Look != "button" && e.Look != "checkbox":
				return fmt.Errorf("%s: look: unknown %q (want \"switch\", \"button\" or \"checkbox\")", where, e.Look)
			case e.Confirm != "" && e.Exec == "" && e.Terminal == "" && e.Open == "" && e.Dialog == "" && e.Action == nil:
				return fmt.Errorf("%s: confirm goes with exec, terminal, open, dialog or action", where)
			case strings.HasPrefix(e.Dialog, "-"):
				return fmt.Errorf("%s: dialog takes a config file", where)
			case e.ValueRun != "" && e.ValueFrom != "":
				return fmt.Errorf("%s: value_run or value_from, not both", where)
			case e.State != "" && (e.ValueRun != "" || e.ValueFrom != ""):
				return fmt.Errorf("%s: a switch shows where it stands: it takes no value_run or value_from", where)
			case e.ValueFrom != "" && !modItem.MatchString(e.ValueFrom):
				return fmt.Errorf("%s: value_from: say <mod>.<value>", where)
			}
			if e.Page != "" && c.Pages[e.Page] == nil {
				return fmt.Errorf("%s: there is no page %q", where, e.Page)
			}
			if e.Hold && e.Terminal == "" {
				return fmt.Errorf("%s: hold goes with terminal", where)
			}
			if e.Back && e.Exec == "" {
				return fmt.Errorf("%s: back goes with exec", where)
			}
			if strings.HasPrefix(e.Open, "-") {
				return fmt.Errorf("%s: open takes a file or URL, not an option", where)
			}
		}
	}
	if entries > maxEntries {
		return fmt.Errorf("more than %d entries", maxEntries)
	}
	return nil
}

// checkDynamic checks the keys of a page whose rows a mod gives.
func (c *Config) checkDynamic(name string, p *Page) error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("page %q: "+format, append([]any{name}, args...)...)
	}
	actions := 0
	for _, a := range []string{p.Then, p.Exec, p.Terminal, p.Call} {
		if a != "" {
			actions++
		}
	}
	if !p.Dynamic() {
		if actions > 0 || p.Group || p.Hold || p.AllowLeadingDash || p.Check || p.Live || p.Delay != nil || p.MinChars != 0 || p.Timeout != 0 || p.Refresh != 0 {
			return fail("then, exec, terminal, call, group, hold, allow_leading_dash, check, live, delay, min_chars, timeout and refresh go with from, ask, or run and parse")
		}
		return nil
	}
	sources := 0
	for _, s := range []string{p.From, p.Run, p.Ask} {
		if s != "" {
			sources++
		}
	}
	switch {
	case sources > 1:
		return fail("one of from, ask, or run (with or without parse)")
	case p.Run == "" && p.Parse != "":
		return fail("parse reads what run prints: say run")
	case p.From != "" && !modItem.MatchString(p.From):
		return fail("from: say <mod>.<value>")
	case p.Ask != "" && !modItem.MatchString(p.Ask):
		return fail("ask: say <mod>.<request>")
	case p.Check && p.Then != "":
		return fail("check goes with exec, terminal or call: a page leads to one page")
	case p.Live && p.From != "":
		return fail("live goes with run or ask: a value takes no query")
	case p.Live && p.Group:
		return fail("live and group: a live page's rows are its query's, not a group's")
	case !p.Live && (p.Delay != nil || p.MinChars != 0):
		return fail("delay and min_chars go with live")
	case p.Delay != nil && (*p.Delay < 0 || *p.Delay > 5000):
		return fail("delay: from 0 to 5000 ms")
	case p.MinChars < 0 || p.MinChars > 100:
		return fail("min_chars: from 0 to 100")
	case p.Timeout < 0 || p.Timeout > 60000:
		return fail("timeout: from 0 to 60000 ms")
	case p.Refresh != 0 && (p.Ask != "" || p.Live):
		// A mod's request may ask for a password; a live page's rows are its query's.
		return fail("refresh goes with from or run, not ask or live")
	case p.Refresh < 0 || p.Refresh != 0 && (p.Refresh < MinRefresh || p.Refresh > MaxRefresh):
		return fail("refresh is in ms, from %d to %d", MinRefresh, MaxRefresh)
	case p.Timeout != 0 && p.From != "":
		return fail("timeout goes with run or ask")
	case p.Ask != "" && p.Timeout > 5000:
		return fail("timeout: at most 5000 ms for ask: a mod's request is stopped after 5 s")
	case p.Parse != "" && !modName.MatchString(p.Parse):
		return fail("parse: say the name of a parser")
	case actions != 1:
		return fail("wants exactly one of then, exec, terminal, call for what its rows do")
	case p.Call != "" && !modItem.MatchString(p.Call):
		return fail("call: say <mod>.<request>")
	case p.Then != "" && c.Pages[p.Then] == nil:
		return fail("there is no page %q", p.Then)
	case p.Hold && p.Terminal == "":
		return fail("hold goes with terminal")
	}
	return nil
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

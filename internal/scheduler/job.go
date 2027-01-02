package scheduler

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/backend"
	"github.com/KopyTKG/spot/internal/capture"
	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/launcher"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/setupcheck"
	"github.com/KopyTKG/spot/internal/shell"
)

// Check reads and checks the config of req as BuildJob does, and runs nothing
// of it: whether it would open now.
func Check(req protocol.Request) (*config.Config, error) {
	cfg, _, _, err := load(req)
	return cfg, err
}

// load is the config of req and its stylesheet, with the path of that, checked.
func load(req protocol.Request) (*config.Config, string, string, error) {
	data, err := config.ReadFile(req.Config)
	if err != nil {
		return nil, "", "", err
	}
	cfg, err := config.ParseConfigAt(req.Config, data, protocol.EnvLookup(req.Env))
	if err != nil {
		return nil, "", "", fmt.Errorf("%s: %w", req.Config, err)
	}

	if cfg.Backend != nil && !req.Own {
		return nil, "", "", fmt.Errorf("%s has a backend: %w", req.Config, ErrOwnProcess)
	}
	if cfg.Widget() && !req.Own {
		return nil, "", "", fmt.Errorf("%s is a widget: %w", req.Config, ErrOwnProcess)
	}
	if req.Window {
		if cfg.Widget() {
			return nil, "", "", fmt.Errorf("%s: a widget is no window", req.Config)
		}
		if cfg.HasPassword() {
			return nil, "", "", config.ErrPasswordWindow
		}
		cfg.Window = true
	}

	// The stylesheet is read here, once: what is checked is what is shown.
	css, style := "", ""
	if cfg.Style != "" {
		css = cfg.Style
		if !filepath.IsAbs(css) {
			css = filepath.Join(filepath.Dir(req.Config), css)
		}
		if b, err := config.ReadSmall(css, maxStyle); err != nil {
			log.Printf("css: %v (continuing without styles)", err)
		} else {
			style = string(b)
		}
	}

	// A widget's stylesheet only says what differs from the one they share.
	base, baseStyle := "", ""
	if cfg.Widget() {
		if base = config.BaseStyle(); base != "" && base != css {
			if b, err := config.ReadSmall(base, maxStyle); err == nil {
				baseStyle = string(b)
			} else if !errors.Is(err, os.ErrNotExist) {
				log.Printf("css: %v (continuing without it)", err)
			}
		}
	}

	// Nothing of a setup opens, and nothing it names runs, unless it is as
	// approved (#56). Before any command of it runs.
	if cfg.Check, err = checkSetup(req.Config, data, cfg, map[string]string{css: style, base: baseStyle}); err != nil {
		return nil, "", "", fmt.Errorf("%s did not open: %w", req.Config, err)
	}

	if baseStyle != "" {
		style = baseStyle + "\n" + style // the later rule wins
	}

	// A dialog that can call mods must not be someone else's to change (S17):
	// checked before any command of it runs, not only before its mods are.
	if cfg.UsesMods() {
		for _, f := range append([]string{req.Config}, cfg.Files...) {
			if err := approval.Trusted(f); err != nil {
				return nil, "", "", fmt.Errorf("a dialog that uses mods: %w", err)
			}
		}
	}

	return cfg, css, style, nil
}

// BuildJob reads the config named by req and prepares it for display. It
// touches no GTK, so it may run on any goroutine.
func BuildJob(req protocol.Request, mods config.ModSource) (*Job, error) {
	cfg, css, style, err := load(req)
	if err != nil {
		return nil, err
	}

	// Every command of the config can find what lies beside it.
	req.Env = withConfigDir(req.Env, req.Config)
	cfg.Source = req.Config

	if req.Page != "" && cfg.Pages[req.Page] == nil {
		return nil, fmt.Errorf("%s has no page %q", req.Config, req.Page)
	}

	// What does not apply here is left out before anything is read or drawn (#88).
	showIf(cfg, req.Env, req.Dir)

	// Nothing after this fails: a backend that was started has a job that ends it.
	var own *backend.Backend
	if cfg.Backend != nil {
		if err := nameFree(cfg.Backend.Name); err != nil {
			return nil, fmt.Errorf("%s: %w", req.Config, err)
		}
		own = backend.Start(*cfg.Backend, cfg.Check, req.Env, req.Dir)
		mods = backend.Source{Backend: own, Mods: mods}
	}

	for i := range cfg.Items {
		if cfg.Items[i].Type == "list" && cfg.Items[i].Stdin {
			cfg.Items[i].Options = stdinLines(req.Stdin)
		}
	}

	// Rows that are a command's lines need no mod: they are read here, and from
	// then on are like rows from stdin.
	for i := range cfg.Items {
		if it := &cfg.Items[i]; it.Type == "tiles" && it.Lines() {
			_, it.Rows, it.Note = FetchRows(context.Background(), cfg.Check, *it, req.Env, req.Dir, nil)
		} else if it.Type == "list" && it.Lines() {
			var options []string
			options, _, it.Note = FetchRows(context.Background(), cfg.Check, *it, req.Env, req.Dir, nil)
			if it.Note == "" {
				it.Options = options
			}
		}
	}

	if cfg.Apps != nil && cfg.Apps.Rank == "mime" {
		req.Env = aboutTarget(cfg.Check, req.Env, req.Dir)
	}

	// What an item starts with, where a command says. It is only ever a value.
	for i := range cfg.Items {
		if it := &cfg.Items[i]; it.DefaultRun != "" {
			out, err := output(cfg.Check, it.DefaultRun, req.Env, req.Dir, it.CommandTimeout())
			if err != nil {
				it.DefaultNote = fmt.Sprintf("%s: %v", it.DefaultRun, err)
				continue
			}
			v := strings.TrimRight(string(out), "\n")
			if it.Type != "text" { // one line: the last
				v = config.LastLine(v)
			}
			if v != "" {
				it.Default = v
			}
		}
	}

	if cfg.UsesMods() { // trusted: checked above
		for i := range cfg.Items {
			fetch(cfg.Check, &cfg.Items[i], req, mods)
		}
	}

	return &Job{req: req, Config: req.Config, Page: req.Page, Mods: mods, Backend: own, Cfg: cfg, CSS: css, Style: style, Env: req.Env, Dir: req.Dir, Back: cfg.BackSpec(req.Back), Reply: make(chan protocol.Response, 1)}, nil
}

// nameFree refuses a backend the name of an installed mod: one name is one
// thing, whatever is enabled or approved now.
func nameFree(name string) error {
	store := setupcheck.Store()
	dir := store.Mods
	if conf, err := config.ModsConfig(store.Config); err == nil && conf.Dir != "" {
		dir = conf.Dir
	}
	if dir == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
		return fmt.Errorf("backend.name: %s is an installed mod (%s): take another name", name, filepath.Join(dir, name))
	}
	return nil
}

// stdinLines splits newline-delimited list options.
func stdinLines(s string) []string {
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

// fetch gets what an item shows from a mod, before the dialog is drawn. A
// failure does not keep the dialog from opening: it is said under the item.
func fetch(check shell.Check, it *config.Item, req protocol.Request, mods config.ModSource) {
	if it.Lines() || it.Type != "list" && it.Type != "tiles" || it.From == "" && it.Parse == "" {
		return // already read, with no mod; or nothing of a mod
	}
	if mods == nil {
		it.Note = "mods are not available here"
		return
	}
	_, it.Rows, it.Note = FetchRows(context.Background(), check, *it, req.Env, req.Dir, mods)
}

// FetchRows gets the rows of a list, as when its dialog opened and again while
// it is open (refresh, F5, after an action): a command's lines (options; rows for
// tiles), or a mod's rows. note says what went wrong; rows may come with it (an old value of
// a mod, whose switch positions are then unknown).
func FetchRows(ctx context.Context, check shell.Check, it config.Item, env []string, dir string, mods config.ModSource) (options []string, rows []config.Row, note string) {
	if it.Lines() {
		out, err := outputCtx(ctx, check, it.Run, env, dir, it.CommandTimeout())
		if err != nil {
			return nil, nil, fmt.Sprintf("%s: %v", it.Run, err)
		}
		if it.Type == "tiles" {
			return nil, it.LineRows(stdinLines(string(out))), ""
		}
		return stdinLines(string(out)), nil, ""
	}
	if mods == nil {
		return nil, nil, "mods are not available here"
	}
	var raw []byte
	var err error
	if it.From != "" {
		var warning string
		raw, warning, err = mods.Get(it.From)
		if err == nil {
			rows, err = config.Rows(raw)
		}
		if err == nil && warning != "" {
			// Old rows may be shown, an old switch position never.
			for i := range rows {
				rows[i].State = nil
			}
			return nil, rows, warning
		}
	} else {
		var out []byte
		out, err = outputCtx(ctx, check, it.Run, env, dir, it.CommandTimeout())
		if err != nil {
			return nil, nil, fmt.Sprintf("%s: %v", it.Run, err)
		}
		raw, err = mods.Parse(it.Parse, out)
		if err == nil {
			rows, err = config.Rows(raw)
		}
	}
	if err != nil {
		return nil, nil, err.Error()
	}
	return nil, rows, ""
}

// Asked is what a page's rows are fetched for: the row picked on the page
// before (empty on a page reached otherwise), and a live page's query.
type Asked struct {
	Picked, PickedLabel, Query string
}

// FetchPage gets the rows of a menu page. A command sees the pick in
// $SPOT_PICKED and $SPOT_PICKED_LABEL and a live page's query in $SPOT_QUERY;
// a mod's request gets them as its arguments: the pick, then the query. They
// are never pasted into a command. ctx gives the fetch up (a live page's
// query typed over); it is then not said why there are no rows.
func FetchPage(ctx context.Context, check shell.Check, p *config.Page, a Asked, env []string, dir string, mods config.ModSource) (rows []config.Row, note string) {
	if p.Run != "" {
		// What the caller had from another dialog's rows is not this page's.
		env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
			for _, k := range []string{"SPOT_VALUE", "SPOT_LABEL", "SPOT_PICKED", "SPOT_QUERY="} {
				if strings.HasPrefix(kv, k) {
					return true
				}
			}
			return false
		})
		env = append(env, "SPOT_PICKED="+a.Picked, "SPOT_PICKED_LABEL="+a.PickedLabel)
		if p.Live {
			env = append(env, "SPOT_QUERY="+a.Query)
		}
	}
	if p.Ask == "" {
		if p.Run == "" {
			return Fetch(check, p.From, "", "", env, dir, mods)
		}
		out, err := outputCtx(ctx, check, p.Run, env, dir, p.FetchTimeout())
		switch {
		case ctx.Err() != nil:
			return nil, ""
		case err != nil:
			return nil, fmt.Sprintf("%s: %v", p.Run, err)
		case p.Parse == "":
			return lineRows(out), ""
		case mods == nil:
			return nil, "mods are not available here"
		}
		raw, err := mods.Parse(p.Parse, out)
		if err == nil {
			rows, err = config.Rows(raw)
		}
		if err != nil {
			return nil, err.Error()
		}
		return rows, ""
	}
	if mods == nil {
		return nil, "mods are not available here"
	}
	args := []string{a.Picked}
	if p.Live {
		args = append(args, a.Query)
	}
	type answer struct {
		raw json.RawMessage
		err error
	}
	got := make(chan answer, 1)
	go func() {
		raw, err := mods.Ask(p.Ask, args)
		got <- answer{raw, err}
	}()
	limit := time.NewTimer(p.FetchTimeout())
	defer limit.Stop()
	select {
	case <-ctx.Done():
		return nil, ""
	case <-limit.C:
		return nil, p.Ask + ": took too long"
	case g := <-got:
		if g.err == nil {
			rows, g.err = config.Rows(g.raw)
		}
		if g.err != nil {
			return nil, g.err.Error()
		}
		return rows, ""
	}
}

// lineRows are a command's lines as rows; "LABEL<TAB>KEY" gives one a key of
// its own.
func lineRows(out []byte) (rows []config.Row) {
	for _, line := range stdinLines(string(out)) {
		if line == "" || strings.ContainsRune(line, 0) {
			continue
		}
		label, key, ok := strings.Cut(line, "\t")
		if !ok || key == "" {
			key = label
		}
		rows = append(rows, config.Row{Label: label, Key: key})
	}
	return rows
}

// Fetch gets the rows of a menu page: of a mod's value, or of a parser reading
// what a command prints. note says why there are none, or that they are old.
func Fetch(check shell.Check, from, run, parse string, env []string, dir string, mods config.ModSource) (rows []config.Row, note string) {
	it := config.Item{Type: "list", From: from, Run: run, Parse: parse}
	if it.Lines() {
		// A line is a row; "LABEL<TAB>KEY" gives it a key of its own.
		out, err := output(check, run, env, dir, it.CommandTimeout())
		if err != nil {
			return nil, fmt.Sprintf("%s: %v", run, err)
		}
		return lineRows(out), ""
	}
	fetch(check, &it, protocol.Request{Env: env, Dir: dir}, mods)
	return it.Rows, it.Note
}

// output is what the dialog's own command prints. It runs as you, like state
// and exec; only the parser that reads it is sandboxed.
func output(check shell.Check, cmd string, env []string, dir string, limit time.Duration) ([]byte, error) {
	return outputCtx(context.Background(), check, cmd, env, dir, limit)
}

// outputCtx is output, given up when ctx is.
func outputCtx(parent context.Context, check shell.Check, cmd string, env []string, dir string, limit time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	var out, errs capture.Buffer
	c, err := shell.Command(ctx, check, cmd, env, dir)
	if err != nil {
		return nil, err
	}
	c.Stdout, c.Stderr = &out, &errs
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = 300 * time.Millisecond
	err = c.Run()
	switch {
	case parent.Err() != nil:
		return nil, parent.Err()
	case ctx.Err() != nil:
		return nil, errors.New("took too long")
	case err != nil && !errors.Is(err, exec.ErrWaitDelay):
		if msg := strings.TrimSpace(errs.String()); msg != "" {
			err = errors.New(msg)
		}
		return nil, err
	}
	return out.Bytes(), nil
}

// ConfigDirVar names the folder of the config that was opened.
const ConfigDirVar = "SPOT_CONFIG_DIR"

// withConfigDir sets it, links followed as for include, and drops what was
// inherited: a dialog opened by another one has a folder of its own. A config
// that is no file (spot <(generate)) has none.
func withConfigDir(env []string, path string) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, ConfigDirVar+"=") })
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() || !filepath.IsAbs(path) {
		return out
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return out
	}
	return append(out, ConfigDirVar+"="+dir)
}

// aboutTarget finds out the type of $SPOT_TARGET and what opens it now, for the
// order of the application list and for the config's actions. A caller may name
// the type itself (SPOT_MIME).
func aboutTarget(check shell.Check, env []string, dir string) []string {
	get := launcher.EnvGetter(env)
	raw, mime := get(launcher.TargetVar), get(launcher.MimeVar)
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return strings.HasPrefix(kv, launcher.MimeVar+"=") || strings.HasPrefix(kv, launcher.MimeDefaultVar+"=")
	})
	if raw == "" {
		return env
	}
	ask := func(cmd string) string {
		out, err := output(check, cmd, env, dir, 3*time.Second)
		if err != nil {
			return ""
		}
		return config.LastLine(string(out))
	}
	if mime == "" {
		known, path := launcher.TypeWithoutLooking(raw, dir)
		if mime = known; mime == "" && path != "" {
			mime = ask("xdg-mime query filetype " + launcher.ShellQuote(path))
		}
	}
	if mime == "" {
		return env
	}
	env = append(env, launcher.MimeVar+"="+mime)
	return append(env, launcher.MimeDefaultVar+"="+ask("xdg-mime query default "+launcher.ShellQuote(mime)))
}

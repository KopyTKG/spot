// Package themeswitch switches the theme as the user asks for it, from the
// command line, from spot manage or from an entry or button of a config: the
// choice is kept, and theme_hook of daemon.toml tells the rest of the desktop
// (#102). No GTK.
package themeswitch

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/setupcheck"
	"gitlab.com/KopyTKG/spot/internal/shell"
	"gitlab.com/KopyTKG/spot/internal/theme"
)

// To switches to name, theme.None for none, and waits for the hook: for the
// command line. A hook that fails is said and does not undo the switch.
func To(name string) error {
	wait, err := begin(name)
	if err == nil {
		wait()
	}
	return err
}

// Start is To for what draws: a window, an entry or a button. It returns once
// the hook has started, so that a slow one holds nothing up.
func Start(name string) error {
	wait, err := begin(name)
	if err == nil {
		go wait()
	}
	return err
}

// begin switches and starts the hook; wait is its end.
func begin(name string) (wait func(), err error) {
	if err := theme.Use(name); err != nil {
		return nil, err
	}
	said := func(err error) {
		if err != nil {
			log.Printf("theme_hook of daemon.toml: %v", err)
		}
	}
	end, err := hook(name)
	said(err)
	return func() {
		if end != nil {
			said(end())
		}
	}, nil
}

// hookLimit is how long a hook is waited for.
const hookLimit = 30 * time.Second

// hook starts theme_hook of daemon.toml with the theme in $SPOT_THEME and each
// colour in $SPOT_THEME_BG and so on; with no theme they are empty. As any
// command of daemon.toml it runs only as approved, where the file lies in a
// setup (#56).
func hook(name string) (end func() error, err error) {
	d := config.Daemon()
	if strings.TrimSpace(d.ThemeHook) == "" {
		return nil, nil
	}
	env := append(os.Environ(), "SPOT_THEME="+name)
	t, _ := theme.Load(name) // none has no colours
	for _, n := range theme.Names {
		env = append(env, "SPOT_THEME_"+strings.ToUpper(n)+"="+t.Colors[n])
	}
	check := setupcheck.New(setupcheck.Store())
	if d.File != "" {
		if err := check.File(d.File, d.Sum); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), hookLimit)
	c, err := shell.Command(ctx, check, d.ThemeHook, env, "")
	if err != nil {
		cancel()
		return nil, err
	}
	// What it prints is no part of what spot prints, such as --json.
	c.Stdout, c.Stderr = os.Stderr, os.Stderr
	if err := c.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("it failed: %w", err)
	}
	return func() error {
		defer cancel()
		if err := c.Wait(); err != nil {
			return fmt.Errorf("it failed: %w", err)
		}
		return nil
	}, nil
}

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

// To switches to name, theme.None for none. A hook that fails is said and does
// not undo the switch.
func To(name string) error {
	if err := theme.Use(name); err != nil {
		return err
	}
	if err := hook(name); err != nil {
		log.Printf("theme_hook of daemon.toml: %v", err)
	}
	return nil
}

// hookLimit is how long a hook is waited for.
const hookLimit = 30 * time.Second

// hook runs theme_hook of daemon.toml with the theme in $SPOT_THEME and each
// colour in $SPOT_THEME_BG and so on; with no theme they are empty. As any
// command of daemon.toml it runs only as approved, where the file lies in a
// setup (#56).
func hook(name string) error {
	d := config.Daemon()
	if strings.TrimSpace(d.ThemeHook) == "" {
		return nil
	}
	env := append(os.Environ(), "SPOT_THEME="+name)
	t, _ := theme.Load(name) // none has no colours
	for _, n := range theme.Names {
		env = append(env, "SPOT_THEME_"+strings.ToUpper(n)+"="+t.Colors[n])
	}
	check := setupcheck.New(setupcheck.Store())
	if d.File != "" {
		if err := check.File(d.File, d.Sum); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), hookLimit)
	defer cancel()
	c, err := shell.Command(ctx, check, d.ThemeHook, env, "")
	if err != nil {
		return err
	}
	// What it prints is no part of what spot prints, such as --json.
	c.Stdout, c.Stderr = os.Stderr, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("it failed: %w", err)
	}
	return nil
}

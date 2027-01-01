// Package themes is the built-in action theme.set (#102): an entry or a button
// of a config switches the theme, and what is up changes at once.
package themes

import (
	"context"
	"errors"

	"github.com/KopyTKG/spot/internal/action"
	"github.com/KopyTKG/spot/internal/theme"
	"github.com/KopyTKG/spot/internal/themeswitch"
)

func init() {
	action.Register(action.Spec{
		Do: "theme.set", Kind: "theme", Grant: "set", OneOf: [][]string{{"name", "step"}},
		Params: []action.Param{
			{Name: "name", Type: action.Name, Optional: true, About: `the theme, or "none"`},
			{Name: "step", Type: action.Choice, Choices: []string{"next", "prev"}, Optional: true, About: "the theme after the one in use, or before it, by name"},
		},
		About: "switch the theme of everything spot shows",
	}, func(_ context.Context, c action.Checked) (any, error) {
		if name, ok := c.Values["name"].(string); ok {
			return nil, themeswitch.Start(name)
		}
		back := c.Values["step"] == "prev"
		next, err := beside(theme.All(), theme.Current(), back)
		if err != nil {
			return nil, err
		}
		return nil, themeswitch.Start(next)
	})
}

// beside is the theme after current, or before it; from none, the first or the
// last.
func beside(all []theme.Theme, current string, back bool) (string, error) {
	n := len(all)
	if n == 0 {
		return "", errors.New("there are no themes")
	}
	at := -1
	for i, t := range all {
		if t.Name == current {
			at = i
		}
	}
	switch {
	case at < 0 && back:
		return all[n-1].Name, nil
	case back:
		return all[(at+n-1)%n].Name, nil
	}
	return all[(at+1)%n].Name, nil
}

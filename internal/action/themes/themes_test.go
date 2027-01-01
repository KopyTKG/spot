package themes

import (
	"context"
	"testing"

	"github.com/KopyTKG/spot/internal/action"
	"github.com/KopyTKG/spot/internal/theme"
)

func TestThemeSet(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	was := theme.Folder
	theme.Folder = t.TempDir() + "/none"
	t.Cleanup(func() { theme.Folder = was })
	all := theme.All()
	do := func(args map[string]any) error {
		_, err := action.Do(context.Background(), action.Request{Do: "theme.set", Args: args}, action.Asker{Config: true})
		return err
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"name": "paper"}, "paper"},
		{map[string]any{"step": "next"}, "phosphor"},
		{map[string]any{"step": "prev"}, "paper"},
		{map[string]any{"name": "none"}, "none"},
		{map[string]any{"step": "next"}, all[0].Name},
		{map[string]any{"step": "prev"}, all[len(all)-1].Name},
	} {
		if err := do(c.args); err != nil || theme.Current() != c.want {
			t.Fatal(c.args, err, theme.Current(), "want", c.want)
		}
	}
	for _, bad := range []map[string]any{{}, {"name": "nothing"}, {"name": "paper", "step": "next"}} {
		if do(bad) == nil {
			t.Error(bad, "was done")
		}
	}
}

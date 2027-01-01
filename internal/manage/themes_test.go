package manage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KopyTKG/spot/internal/approval"
	"github.com/KopyTKG/spot/internal/rootonly"
	"github.com/KopyTKG/spot/internal/theme"
)

// A theme that cannot be used says why, whichever copy is at fault (#102).
func TestAThemeSaysWhyItCannotBeUsed(t *testing.T) {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	was, by := theme.Folder, theme.Trust
	theme.Folder, theme.Trust = d+"/installed", rootonly.Check{Owner: os.Getuid(), Top: d}
	t.Cleanup(func() { theme.Folder, theme.Trust = was, by })
	s := approval.Store{Config: d + "/config"}
	colours := "[colors]\n"
	for _, n := range theme.Names {
		colours += n + " = \"#123456\"\n"
	}
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(ThemesDir(s)+"/bare/"+theme.Style, "window { }")
	write(ThemesDir(s)+"/paper/"+theme.Colours, colours)
	write(theme.Folder+"/loose/"+theme.Colours, colours)
	os.Chmod(theme.Folder+"/loose/"+theme.Colours, 0o666)

	said := map[string]string{}
	for _, x := range Themes(s) {
		said[x.Name] = ThemeSaid(x) + "\n" + ThemePages(x)[0].Text
	}
	for name, want := range map[string]string{
		"bare":  "there is no theme.toml",
		"paper": "your folder themes/paper is not used",
		"loose": "installed, but does not count",
	} {
		if !strings.Contains(said[name], want) {
			t.Errorf("%s: no %q in %q", name, want, said[name])
		}
	}
}

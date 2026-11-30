package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func openWith(t *testing.T, mime, def string) (*Results, string) {
	t.Helper()
	home := t.TempDir()
	apps, data := home+"/apps", home+"/data"
	os.MkdirAll(apps, 0o700)
	os.MkdirAll(data+"/mime", 0o700)
	os.WriteFile(data+"/mime/subclasses", []byte("text/markdown text/plain\ntext/x-special text/markdown\n"), 0o600)
	os.WriteFile(data+"/mime/aliases", []byte("text/x-markdown text/markdown\n"), 0o600)
	for id, types := range map[string]string{
		"typora": "text/x-markdown;", "editor": "text/plain;", "viewer": "text/markdown;",
		"images": "image/png;", "aaa-browser": "text/html;",
	} {
		os.WriteFile(apps+"/"+id+".desktop", []byte("[Desktop Entry]\nType=Application\nName="+id+"\nExec=true %f\nMimeType="+types+"\n"), 0o600)
	}
	env := map[string]string{"SPOT_TARGET": "/x/a.md", "SPOT_MIME": mime, "SPOT_MIME_DEFAULT": def,
		"XDG_DATA_HOME": data, "XDG_DATA_DIRS": "/nonexistent", "XDG_STATE_HOME": home}
	return NewResults(&config.AppsConfig{Paths: []string{apps}, Rank: "mime"}, nil, func(k string) string { return env[k] }, home), home
}

func shown(r *Results, query string) string {
	var out []string
	for _, line := range r.lines(query) {
		if IsHeading(line) {
			out = append(out, "["+Heading(line)+"]")
		} else {
			out = append(out, r.EntryOf(line).ID)
		}
	}
	return strings.Join(out, " ")
}

func TestOpenWithOrder(t *testing.T) {
	r, _ := openWith(t, "text/markdown", "editor.desktop")
	// The default, then what is for the type (its own name before a parent's),
	// then the rest.
	if got, want := shown(r, ""), "editor [Recommended] typora viewer [Other applications] aaa-browser images"; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	if !r.IsDefault(r.EntryByID("editor")) || !r.Fits(r.EntryByID("typora")) || r.Fits(r.EntryByID("images")) {
		t.Error("marks")
	}
	// A search is one list without headings.
	if got := shown(r, "ima"); got != "images" {
		t.Error(got)
	}
	// Set as default.
	if _, changed := r.SetDefault("viewer.desktop", ""); !changed {
		t.Error("not changed")
	}
	if got := shown(r, ""); !strings.HasPrefix(got, "viewer [Recommended] typora editor ") {
		t.Error(got)
	}
	// What was picked for this type before comes first, even if it does not say it can.
	r.frec.bump(mimeKey("text/markdown", "images"), time.Now())
	if got := shown(r, ""); !strings.HasPrefix(got, "viewer [Recommended] images typora editor [Other") {
		t.Error(got)
	}
	// Further up the kinds, and by an alias.
	r, _ = openWith(t, "text/x-special", "")
	if got := shown(r, ""); !strings.HasPrefix(got, "[Recommended] typora viewer editor [Other") {
		t.Error(got)
	}
	// A type nothing opens: just the list.
	r, _ = openWith(t, "application/x-nothing", "")
	if got := shown(r, ""); strings.Contains(got, "[") {
		t.Error(got)
	}
}

func TestTypeWithoutLooking(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/f", nil, 0o600)
	for raw, want := range map[string][2]string{
		"https://x.org/a.pdf": {"x-scheme-handler/https", ""}, "mailto:a@b": {"x-scheme-handler/mailto", ""},
		".": {"inode/directory", ""}, "f": {"", filepath.Join(dir, "f")}, "file://" + dir + "/f": {"", dir + "/f"},
		"": {"", ""},
	} {
		mime, path := TypeWithoutLooking(raw, dir)
		if mime != want[0] || path != want[1] {
			t.Errorf("%q: %q %q", raw, mime, path)
		}
	}
}

func TestPlainTextIsTheLastResort(t *testing.T) {
	if got := kinds("text/x-unlisted", nil); got["text/plain"] != 1 {
		t.Error(got)
	}
	got := kinds("text/a", map[string][]string{"text/a": {"text/b"}})
	if got["text/b"] != 1 || got["text/plain"] != 2 {
		t.Error(got)
	}
}

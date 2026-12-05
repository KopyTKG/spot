package manage

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/modd"
	"gitlab.com/KopyTKG/spot/internal/visible"
)

// Page is one thing to read about a mod or a setup: a text, or what changed
// in a file since it was approved. Title is already safe to show; Text, Old
// and New are as they are, and the view makes them visible.
type Page struct {
	Title string
	Diff  bool // Old against New, not Text
	Text  string
	Old   string
}

// mostRecorded is how much of the end of a log is shown.
const mostRecorded = 1 << 20

// ModPages are what there is to read about m: what the writer would review,
// what changed since the approval, every file, and what the mod said and did.
func ModPages(s approval.Store, m Mod) []Page {
	var b strings.Builder
	switch {
	case m.Invalid:
		return []Page{{Title: "Review", Text: "This folder cannot be a mod: its name may have small letters, digits, - and _ only.\n"}}
	case m.Err != nil:
		b.WriteString("Broken: " + m.Err.Error() + "\n")
	default:
		b.WriteString("State: " + m.Said + m.Now + "\n")
		approval.Review(&b, m.Mod, m.Record)
	}
	out := []Page{{Title: "Review", Text: b.String()}}
	if m.Mod != nil {
		now := m.Mod.Texts()
		if m.State == approval.Changed && m.Record != nil {
			changes := changed(now, m.Record.Files)
			if len(changes) == 0 {
				changes = []Page{{Title: "Changes", Text: "No file differs: a program of your own that it runs has changed.\n"}}
			}
			out = append(out, changes...)
		}
		out = append(out, files(now)...)
	}
	return append(out,
		recorded("Log", modd.LogPath(s, m.Name), m.Name),
		recorded("Audit log", modd.AuditPath(s, m.Name), m.Name))
}

// files is a page for each file, in order.
func files(texts map[string]string) []Page {
	var out []Page
	for _, f := range sorted(texts) {
		out = append(out, Page{Title: visible.Line(f), Text: texts[f]})
	}
	return out
}

// changed is a diff for each file that differs between then and now, in
// order, a new or removed one included.
func changed(now, then map[string]string) []Page {
	names := sorted(now)
	for f := range then {
		if _, ok := now[f]; !ok {
			names = append(names, f)
		}
	}
	slices.Sort(names)
	var out []Page
	for _, f := range names {
		before, had := then[f]
		after, has := now[f]
		if had && has && before == after {
			continue
		}
		title := "changed " + visible.Line(f)
		switch {
		case !had:
			title += " (new)"
		case !has:
			title += " (removed)"
		}
		out = append(out, Page{Title: title, Diff: true, Old: before, Text: after})
	}
	return out
}

// recorded is a log of the mod's, its last MB. Only a plain file is read,
// opened so that nothing put in its place can make the window wait: a pipe
// would block an open without O_NONBLOCK, and a link could lead anywhere.
func recorded(title, path, name string) Page {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return Page{Title: title, Text: "Nothing recorded for " + name + "\n"}
	}
	if err != nil {
		return Page{Title: title, Text: "Not read: " + path + ": " + err.Error() + "\n"}
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Page{Title: title, Text: err.Error() + "\n"}
	}
	if !st.Mode().IsRegular() {
		return Page{Title: title, Text: "Not read: " + path + " is not a plain file\n"}
	}
	cut := ""
	if st.Size() > mostRecorded {
		f.Seek(st.Size()-mostRecorded, io.SeekStart)
		cut = "(only the last MB is shown)\n"
	}
	b, err := io.ReadAll(io.LimitReader(f, mostRecorded))
	if err != nil {
		return Page{Title: title, Text: err.Error() + "\n"}
	}
	return Page{Title: title, Text: cut + string(b)}
}

func sorted[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

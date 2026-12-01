package approval

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// WriteCode prints every file of m, with nothing a terminal would obey or hide.
func WriteCode(w io.Writer, m *Mod) {
	texts := m.Texts()
	for _, f := range keys(texts) {
		fmt.Fprintf(w, "\n===== %s\n", Visible(f))
		for i, l := range strings.Split(strings.TrimSuffix(texts[f], "\n"), "\n") {
			fmt.Fprintf(w, "%4d  %s\n", i+1, Visible(l))
		}
	}
	if len(m.Programs) > 0 {
		fmt.Fprintln(w, "\n===== programs of your own")
		for _, p := range keys(m.Programs) {
			fmt.Fprintf(w, "  %s  %s\n", m.Programs[p][:16], Visible(p))
		}
	}
}

// WriteDiff prints what differs from the approval r. It reports whether any
// file does.
func WriteDiff(w io.Writer, m *Mod, r *Record) bool {
	now := m.Texts()
	files := keys(now)
	for f := range r.Files {
		if _, ok := now[f]; !ok {
			files = append(files, f)
		}
	}
	slices.Sort(files)
	changed := false
	for _, f := range files {
		before, had := r.Files[f]
		after, has := now[f]
		if had && has && before == after {
			continue
		}
		changed = true
		fmt.Fprintf(w, "===== %s%s\n", Visible(f), map[bool]string{!had: " (new)", !has: " (removed)"}[true])
		for _, l := range Diff(before, after) {
			fmt.Fprintln(w, l)
		}
	}
	return changed
}

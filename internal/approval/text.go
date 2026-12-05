package approval

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"gitlab.com/KopyTKG/spot/internal/visible"
)

// Oneline makes a reason or a description safe on the screen: one line of at
// most 200 characters, with nothing invisible and nothing that reorders text.
func Oneline(s string) string {
	s = strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
	s = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "..."
	}
	return s
}

// Visible shows a mod's code as it is: what a terminal would obey or hide is
// written out, since removing it would hide what the reader should see.
func Visible(s string) string { return visible.Text(s) }

// Line is Visible for what must stay on one line, as a path does: a newline in
// it could write lines that look like spot's own.
func Line(s string) string { return visible.Line(s) }

// safe lets nothing through that a terminal would obey or hide.
type safe struct{ w io.Writer }

func (s safe) Write(b []byte) (int, error) {
	if _, err := io.WriteString(s.w, Visible(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

// Diff is the lines that differ between old and new, with their numbers. No
// changed line is ever left out: where there is too much to match line by line,
// the whole changed stretch is listed, old and then new.
func Diff(old, new string) []string {
	var out []string
	for _, c := range visible.Diff(old, new) {
		switch c.Op {
		case visible.Removed:
			out = append(out, fmt.Sprintf("-%4d  %s", c.Old, Visible(c.Text)))
		case visible.Added:
			out = append(out, fmt.Sprintf("+%4d  %s", c.New, Visible(c.Text)))
		}
	}
	return out
}

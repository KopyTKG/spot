package approval

import (
	"fmt"
	"io"
	"strings"
	"unicode"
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
func Visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == unicode.ReplacementChar:
			b.WriteString(`\u{fffd}`)
		case r < 0x80 && !unicode.IsPrint(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		case !unicode.IsPrint(r):
			fmt.Fprintf(&b, `\u{%04x}`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Line is Visible for what must stay on one line, as a path does: a newline in
// it could write lines that look like spot's own.
func Line(s string) string {
	return strings.NewReplacer("\n", `\n`, "\t", `\t`).Replace(Visible(s))
}

// safe lets nothing through that a terminal would obey or hide.
type safe struct{ w io.Writer }

func (s safe) Write(b []byte) (int, error) {
	if _, err := io.WriteString(s.w, Visible(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

// maxCells bounds the table lines are compared in.
const maxCells = 16 << 20

// Diff is the lines that differ between old and new, with their numbers. No
// changed line is ever left out: where there is too much to match line by line,
// the whole changed stretch is listed, old and then new.
func Diff(old, new string) []string {
	a, b := strings.Split(old, "\n"), strings.Split(new, "\n")
	// What is the same at both ends needs no comparing.
	first := 0
	for first < len(a) && first < len(b) && a[first] == b[first] {
		first++
	}
	endA, endB := len(a), len(b)
	for endA > first && endB > first && a[endA-1] == b[endB-1] {
		endA, endB = endA-1, endB-1
	}
	a, b = a[first:endA], b[first:endB]
	var out []string
	removed := func(i int) { out = append(out, fmt.Sprintf("-%4d  %s", first+i+1, Visible(a[i]))) }
	added := func(j int) { out = append(out, fmt.Sprintf("+%4d  %s", first+j+1, Visible(b[j]))) }
	n, m := len(a), len(b)
	if (n+1)*(m+1) > maxCells {
		for i := range a {
			removed(i)
		}
		for j := range b {
			added(j)
		}
		return out
	}
	// The longest common subsequence of lines.
	l := make([][]int32, n+1)
	for i := range l {
		l[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				l[i][j] = l[i+1][j+1] + 1
			} else {
				l[i][j] = max(l[i+1][j], l[i][j+1])
			}
		}
	}
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && a[i] == b[j]:
			i, j = i+1, j+1
		case j == m || i < n && l[i+1][j] >= l[i][j+1]:
			removed(i)
			i++
		default:
			added(j)
			j++
		}
	}
	return out
}

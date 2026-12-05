package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"gitlab.com/KopyTKG/spot/internal/visible"
)

// What a text view shows, worked out before any widget is made: every line
// with its number, what became of it in a diff, and where a search finds text.

// shownLine is one line of a text view. The gutter holds the line's numbers
// and, in a diff, its marker; parts are the text, with what was written out
// kept apart (visible.Parts).
type shownLine struct {
	op     visible.Op
	gutter string
	parts  []visible.Part
}

// text is the line as shown, without the gutter.
func (l shownLine) text() string {
	var b strings.Builder
	for _, p := range l.parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// textLines are the lines of s, numbered. A last newline ends the last line
// rather than starting an empty one.
func textLines(s string) []shownLine {
	ls := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	w := len(strconv.Itoa(len(ls)))
	out := make([]shownLine, len(ls))
	for i, l := range ls {
		out[i] = shownLine{op: visible.Same, gutter: fmt.Sprintf("%*d  ", w, i+1), parts: visible.Parts(l)}
	}
	return out
}

// diffMarks begin a diff's gutter: a removed or an added line is told apart by
// these, not only by its colour.
var diffMarks = [...]string{visible.Same: " ", visible.Removed: "-", visible.Added: "+"}

// diffLines are every line of old and new, each with its marker and its number
// in the old text and in the new one, as far as it is in each.
func diffLines(old, new string) []shownLine {
	old, new = strings.TrimSuffix(old, "\n"), strings.TrimSuffix(new, "\n")
	cs := visible.Diff(old, new)
	if old == "" && new == "" {
		return nil
	}
	if old == "" { // all of it is new: not a removed empty line, then the rest
		cs = cs[1:]
	} else if new == "" {
		cs = cs[:len(cs)-1]
	}
	most := 0
	for _, c := range cs {
		most = max(most, c.Old, c.New)
	}
	w := len(strconv.Itoa(most))
	num := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", w)
		}
		return fmt.Sprintf("%*d", w, n)
	}
	out := make([]shownLine, len(cs))
	for i, c := range cs {
		out[i] = shownLine{op: c.Op, gutter: diffMarks[c.Op] + " " + num(c.Old) + " " + num(c.New) + "  ", parts: visible.Parts(c.Text)}
	}
	return out
}

// found is where a search found text: a line and the runes it covers, counted
// from the start of the line's text, not of its gutter.
type found struct{ line, at, n int }

// findAll is every place query is in the lines' text as shown, upper and lower
// case alike, in order. What a line has written out is searched as written, so
// `\u{202e}` finds a direction override.
func findAll(lines []shownLine, query string) []found {
	q := []rune(query)
	if len(q) == 0 {
		return nil
	}
	var out []found
	for i, l := range lines {
		t := []rune(l.text())
		for at := 0; at+len(q) <= len(t); at++ {
			if foldedPrefix(t[at:], q) {
				out = append(out, found{i, at, len(q)})
				at += len(q) - 1
			}
		}
	}
	return out
}

// foldedPrefix reports whether t starts with q, case not counting.
func foldedPrefix(t, q []rune) bool {
	for i, r := range q {
		if !sameFolded(t[i], r) {
			return false
		}
	}
	return true
}

func sameFolded(a, b rune) bool {
	if a == b {
		return true
	}
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

// firstMatch is the first match on or after line, or round the end the first
// of all; -1 when there is none.
func firstMatch(ms []found, line int) int {
	for i, m := range ms {
		if m.line >= line {
			return i
		}
	}
	if len(ms) == 0 {
		return -1
	}
	return 0
}

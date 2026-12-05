package ui

import (
	"fmt"
	"strings"
	"testing"
)

func shownText(ls []shownLine) string {
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(l.gutter + l.text() + "\n")
	}
	return b.String()
}

func TestTextLinesAreNumberedAndVisible(t *testing.T) {
	got := shownText(textLines("a\tb\nx\x1b[2Jy\nrlo\u202Eend\u2066\u200F\n"))
	want := "1  a\tb\n2  x\\x1b[2Jy\n3  rlo\\u{202e}end\\u{2066}\\u{200f}\n"
	if got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	ls := textLines(strings.Repeat("x\n", 120))
	if len(ls) != 120 || ls[0].gutter != "  1  " || ls[119].gutter != "120  " {
		t.Errorf("%d lines, %q %q", len(ls), ls[0].gutter, ls[len(ls)-1].gutter)
	}
	// What was written out stays apart, so the view can mark it.
	parts := textLines("a\u202Eb")[0].parts
	if len(parts) != 3 || !parts[1].Escaped || parts[0].Escaped || parts[2].Escaped {
		t.Errorf("%+v", parts)
	}
}

func TestDiffLinesAreMarkedNotOnlyColoured(t *testing.T) {
	got := shownText(diffLines("one\ntwo\nthree\n", "one\n2\u202E\nthree\nfour\n"))
	want := "" +
		"  1 1  one\n" +
		"- 2    two\n" +
		"+   2  2\\u{202e}\n" +
		"  3 3  three\n" +
		"+   4  four\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := shownText(diffLines("", "a\nb\n")); got != "+   1  a\n+   2  b\n" {
		t.Errorf("all new:\n%s", got)
	}
	if got := shownText(diffLines("a\n", "")); got != "- 1    a\n" {
		t.Errorf("all gone:\n%s", got)
	}
	if got := diffLines("", ""); len(got) != 0 {
		t.Errorf("nothing: %q", shownText(got))
	}
	// Against nothing, every line is a change, blank ones first, between and
	// last too.
	for _, c := range []struct{ old, new, want string }{
		{"", "a\n\nb\n", "+   1  a\n+   2  \n+   3  b\n"},
		{"a\n\nb\n", "", "- 1    a\n- 2    \n- 3    b\n"},
		{"\nx", "", "- 1    \n- 2    x\n"},
		{"", "\nx", "+   1  \n+   2  x\n"},
		{"", "x\n\n", "+   1  x\n+   2  \n"},
		{"\n", "", "- 1    \n"},
	} {
		if got := shownText(diffLines(c.old, c.new)); got != c.want {
			t.Errorf("%q to %q:\n%s\nwant\n%s", c.old, c.new, got, c.want)
		}
	}
	// A last newline only one text has is a change, as the writer says.
	if got := shownText(diffLines("a\n", "a")); got != "  1 1  a\n- 2    \n" {
		t.Errorf("newline at the end:\n%s", got)
	}
	if got := shownText(diffLines("a\n", "a\n")); got != "  1 1  a\n" {
		t.Errorf("same:\n%s", got)
	}
	// Every gutter is as wide, the widest number counting.
	var long []string
	for i := range 1000 {
		long = append(long, fmt.Sprint(i))
	}
	ls := diffLines(strings.Join(long, "\n"), strings.Join(long[1:], "\n"))
	for _, l := range ls {
		if len(l.gutter) != len(ls[0].gutter) {
			t.Fatalf("%q beside %q", l.gutter, ls[0].gutter)
		}
	}
	if ls[0].gutter != "-    1       " {
		t.Errorf("%q", ls[0].gutter)
	}
}

func TestFindAllIgnoresCaseAndFindsWhatWasWrittenOut(t *testing.T) {
	ls := textLines("Hello hello\nnothing\nHELLO\nrlo\u202Ehere\n\u00C9t\u00E9 \u00E9T\u00C9")
	find := func(q string) []found {
		out, more := findAll(lineTexts(ls), q, 100)
		if more {
			t.Errorf("%q: more than 100", q)
		}
		return out
	}
	got := fmt.Sprint(find("hello"))
	if want := "[{0 0 5} {0 6 5} {2 0 5}]"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if got := fmt.Sprint(find(`\u{202E}`)); got != "[{3 3 8}]" {
		t.Errorf("override: %s", got)
	}
	if got := fmt.Sprint(find("\u00E9t\u00E9")); got != "[{4 0 3} {4 4 3}]" {
		t.Errorf("folded: %s", got)
	}
	if find("") != nil || find("absent") != nil {
		t.Error("found nothing")
	}
	// Matches do not overlap.
	if got, _ := findAll(lineTexts(textLines("aaaa")), "aa", 10); fmt.Sprint(got) != "[{0 0 2} {0 2 2}]" {
		t.Error(got)
	}
	// Past most, the rest are only said to be there.
	if got, more := findAll(lineTexts(textLines("aaaaaa\naa")), "a", 7); len(got) != 7 || !more || got[6] != (found{1, 0, 1}) {
		t.Error(got, more)
	}
	if got, more := findAll(lineTexts(textLines("aa")), "a", 2); len(got) != 2 || more {
		t.Error(got, more)
	}
	ms := find("hello")
	for line, want := range map[int]int{0: 0, 1: 2, 2: 2, 3: 0} {
		if got := firstMatch(ms, line); got != want {
			t.Errorf("from line %d: %d, want %d", line, got, want)
		}
	}
	if firstMatch(nil, 0) != -1 {
		t.Error("none")
	}
}

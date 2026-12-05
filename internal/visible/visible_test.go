package visible

import (
	"fmt"
	"strings"
	"testing"
)

func TestWhatWouldBeObeyedOrHiddenIsWrittenOut(t *testing.T) {
	for in, want := range map[string]string{
		"plain\ttab\nnext":            "plain\ttab\nnext",
		"a\x1b[2Jb":                   `a\x1b[2Jb`,
		"cr\rbell\a nul\x00":          `cr\x0dbell\x07 nul\x00`,
		"del\x7f c1\u009b":            `del\x7f c1\u{009b}`,
		"bad\xffbyte":                 `bad\u{fffd}byte`,
		"real\uFFFDone":               `real\u{fffd}one`,
		"rlo\u202Eevil\u202C":         `rlo\u{202e}evil\u{202c}`,
		"lre\u202A lro\u202D":         `lre\u{202a} lro\u{202d}`,
		"rle\u202B pdf\u202C":         `rle\u{202b} pdf\u{202c}`,
		"iso\u2066\u2067\u2068\u2069": `iso\u{2066}\u{2067}\u{2068}\u{2069}`,
		"lrm\u200E rlm\u200F":         `lrm\u{200e} rlm\u{200f}`,
		"zw\u200B bom\uFEFF":          `zw\u{200b} bom\u{feff}`,
		"漢字 ünï":                      "漢字 ünï",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Line("a\nb\tc\u202E"); got != `a\nb\tc\u{202e}` {
		t.Errorf("Line: %q", got)
	}
}

func TestPartsMarkWhatWasWrittenOut(t *testing.T) {
	got := Parts("a\u202Ebc\x1b\xff")
	want := []Part{{"a", false}, {`\u{202e}`, true}, {"bc", false}, {`\x1b`, true}, {`\u{fffd}`, true}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v, want %v", got, want)
	}
	if Parts("") != nil || len(Parts("x")) != 1 {
		t.Error(Parts(""), Parts("x"))
	}
}

func show(cs []Change) string {
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, "%c%d,%d:%s\n", " -+"[c.Op], c.Old, c.New, c.Text)
	}
	return b.String()
}

func TestDiffListsEveryLineWithItsNumbers(t *testing.T) {
	got := show(Diff("a\nb\nc\nd\ne", "a\nc\nX\nd\ne\nf"))
	want := " 1,1:a\n-2,0:b\n 3,2:c\n+0,3:X\n 4,4:d\n 5,5:e\n+0,6:f\n"
	if got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	if got := show(Diff("same\nlines", "same\nlines")); got != " 1,1:same\n 2,2:lines\n" {
		t.Error(got)
	}
	if got := show(Diff("", "a")); got != "-1,0:\n+0,1:a\n" {
		t.Error(got)
	}
}

func TestDiffOfTooMuchStillHasEveryLine(t *testing.T) {
	var long []string
	for i := range 10000 {
		long = append(long, fmt.Sprintf("-- %d", i))
	}
	other := append([]string{"FIRST"}, long...)
	other = append(other, "LAST")
	d := Diff(strings.Join(long, "\n"), strings.Join(other, "\n"))
	removed, added := 0, 0
	for _, c := range d {
		switch c.Op {
		case Removed:
			removed++
		case Added:
			added++
		}
	}
	if removed != 10000 || added != 10002 || d[0].Text != "-- 0" || d[len(d)-1].Text != "LAST" {
		t.Errorf("%d removed, %d added, from %q to %q", removed, added, d[0].Text, d[len(d)-1].Text)
	}
}

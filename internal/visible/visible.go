// Package visible writes out what a terminal or a text widget would obey or
// hide: control characters, direction marks and overrides, invalid UTF-8. The
// root writer and spot's own windows show text from mods and configs through
// it, so both show the same. It needs nothing but the standard library: the
// writer is a static program run as root.
package visible

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Part is a stretch of shown text: either text as it was, or one character
// written out because it would otherwise be obeyed or hidden.
type Part struct {
	Text    string
	Escaped bool
}

// escape is how r is written out, or "" when r is shown as it is.
func escape(r rune) string {
	switch {
	case r == '\n' || r == '\t':
		return ""
	case r == utf8.RuneError:
		return `\u{fffd}`
	case r < 0x80 && !unicode.IsPrint(r):
		return fmt.Sprintf(`\x%02x`, r)
	case !unicode.IsPrint(r):
		return fmt.Sprintf(`\u{%04x}`, r)
	}
	return ""
}

// Parts is s as Text shows it, with what was written out kept apart, so that a
// window can mark it as well.
func Parts(s string) []Part {
	var out []Part
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if e := escape(r); e != "" {
			if start < i {
				out = append(out, Part{Text: s[start:i]})
			}
			out = append(out, Part{Text: e, Escaped: true})
			start = i + size
		}
		i += size
	}
	if start < len(s) {
		out = append(out, Part{Text: s[start:]})
	}
	return out
}

// Text shows s as it is: what a terminal would obey or hide is written out,
// since removing it would hide what the reader should see. Newlines and tabs
// stay.
func Text(s string) string {
	var b strings.Builder
	for _, p := range Parts(s) {
		b.WriteString(p.Text)
	}
	return b.String()
}

// Line is Text for what must stay on one line, as a path does: a newline in it
// could write lines that look like spot's own.
func Line(s string) string {
	return strings.NewReplacer("\n", `\n`, "\t", `\t`).Replace(Text(s))
}

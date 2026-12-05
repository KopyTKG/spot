package approval

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// The full-screen view of an approval: what Ask shows, in pages, with what has
// to be typed kept at the bottom. It is drawn by hand, so that the writer needs
// nothing more as root and reads nothing about the terminal from a file.

// Page is one part of what is read before approving.
type Page struct {
	Title string
	Text  string
}

// Pages are the files of m, one page each, numbered as WriteCode numbers them.
func Pages(m *Mod) []Page {
	out := textPages(m.Texts())
	if len(m.Programs) > 0 {
		var b bytes.Buffer
		for _, p := range keys(m.Programs) {
			fmt.Fprintf(&b, "%s  %s\n", m.Programs[p][:16], Visible(p))
		}
		out = append(out, Page{"programs of your own", b.String()})
	}
	return out
}

// textPages are files, one page each, numbered.
func textPages(texts map[string]string) []Page {
	var out []Page
	for _, f := range keys(texts) {
		var b strings.Builder
		for i, l := range strings.Split(strings.TrimSuffix(texts[f], "\n"), "\n") {
			fmt.Fprintf(&b, "%4d  %s\n", i+1, Visible(l))
		}
		out = append(out, Page{f, b.String()})
	}
	return out
}

// Below this there is no room for a view, and the plain Ask is used.
const minWidth, minHeight = 40, 12

// size is the window's, as the terminal says; a pty made by another program
// may not have been told, so the other ends are asked too.
func size(tty *os.File) (int, int) {
	for _, fd := range []int{int(tty.Fd()), 0, 1, 2} {
		if ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ); err == nil && ws.Col > 0 && ws.Row > 0 {
			return int(ws.Col), int(ws.Row)
		}
	}
	return 0, 0
}

// view is what is on the screen and what has been typed.
type view struct {
	title  string
	pages  []Page
	words  []string
	name   string
	danger string

	w, h      int
	page, top int
	input     []rune
	waiting   bool // not yet listening
}

type outcome int

const (
	reading outcome = iota
	approved
	refused
)

// cells is how wide r may be. Anything that is not plain ASCII is counted as
// two: a line that wraps early is better than one the terminal wraps itself.
func cells(r rune) int {
	if r < 0x7f {
		return 1
	}
	return 2
}

// wrap cuts one line into rows of at most width cells. Nothing is dropped, and
// rows after the first are marked, so that none can pass for a line of its own.
func wrap(line string, width int) []string {
	line = Line(strings.ReplaceAll(line, "\t", "    "))
	var rows []string
	var b strings.Builder
	used := 0
	for _, r := range line {
		if used+cells(r) > width {
			rows = append(rows, b.String())
			b.Reset()
			b.WriteString("↳ ")
			used = 3
		}
		b.WriteRune(r)
		used += cells(r)
	}
	return append(rows, b.String())
}

func wrapAll(text string, width int) []string {
	var rows []string
	for _, l := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		rows = append(rows, wrap(l, width)...)
	}
	return rows
}

// prompt is what stands before what is typed.
func (v *view) prompt() string {
	shown := make([]string, len(v.words))
	for i, w := range v.words {
		shown[i] = Line(w)
	}
	switch {
	case v.waiting:
		return "Read first: typing is taken in a moment."
	case len(shown) == 1 && v.words[0] == v.name:
		return fmt.Sprintf("Type the mod's name (%s) and Enter to approve, Esc refuses: ", shown[0])
	case len(shown) == 1:
		return fmt.Sprintf("Type %s and Enter to accept it, Esc refuses: ", shown[0])
	}
	return fmt.Sprintf("Type ALL %d (%s) and Enter to accept them, Esc refuses: ", len(shown), strings.Join(shown, " "))
}

// room is how much may be typed: what is asked for, and some mistakes, so that
// the prompt cannot grow until the page is gone.
func (v *view) room() int { return utf8.RuneCountInString(strings.Join(v.words, " ")) + 40 }

// bottom is the dangers and the prompt, in as many rows as they take.
func (v *view) bottom() []string {
	var rows []string
	if v.danger != "" {
		rows = wrap(v.danger, v.w-1)
		if len(rows) > 2 {
			rows = []string{rows[0], "↳ ... all of them are marked in the review"}
		}
	}
	return append(rows, wrap(v.prompt()+string(v.input), v.w-1)...)
}

// body is how many rows are left for the page: all but the title, the page's
// name, the status line and the bottom.
func (v *view) body() int { return v.h - 3 - len(v.bottom()) }

func (v *view) fits() bool { return v.w >= minWidth && v.h >= minHeight && v.body() >= 3 }

func (v *view) rows() []string { return wrapAll(v.pages[v.page].Text, v.w-1) }

// move scrolls by n rows, staying on the page.
func (v *view) move(n int) {
	v.top = max(0, min(v.top+n, len(v.rows())-v.body()))
}

func (v *view) turn(n int) {
	v.page, v.top = (v.page+n+len(v.pages))%len(v.pages), 0
}

// key takes what one read of the terminal gave: a key, or several typed or
// pasted at once.
func (v *view) key(b []byte) outcome {
	for len(b) > 0 {
		if b[0] == 0x1b {
			if len(b) == 1 {
				return refused // Esc itself: nothing follows it
			}
			// An escape sequence: ESC [ or ESC O, parameters, one final byte.
			n := 1
			if len(b) > 1 && (b[1] == '[' || b[1] == 'O') {
				for n = 2; n < len(b) && (b[n] < 0x40 || b[n] > 0x7e); n++ {
				}
				n = min(n+1, len(b))
			}
			if v.fits() {
				switch string(b[1:n]) {
				case "[A", "OA":
					v.move(-1)
				case "[B", "OB":
					v.move(1)
				case "[C", "OC":
					v.turn(1)
				case "[D", "OD", "[Z":
					v.turn(-1)
				case "[5~":
					v.move(1 - v.body())
				case "[6~":
					v.move(v.body() - 1)
				case "[H", "OH", "[1~":
					v.top = 0
				case "[F", "OF", "[4~":
					v.move(len(v.rows()))
				}
			}
			b = b[n:]
			continue
		}
		r, n := utf8.DecodeRune(b)
		b = b[n:]
		switch {
		case r == 3 || r == 4: // Ctrl+C, Ctrl+D
			return refused
		case r == 0x7f || r == 8: // taking back works in any window
			if len(v.input) > 0 {
				v.input = v.input[:len(v.input)-1]
			}
		case r == 0x15: // Ctrl+U
			v.input = nil
		case !v.fits(): // what cannot be seen cannot be approved
		case r == '\r' || r == '\n':
			if len(strings.TrimSpace(string(v.input))) == 0 {
				continue // Enter alone does nothing here: Esc refuses
			}
			if Accepted(string(v.input), v.words) {
				return approved
			}
			return refused
		case r == '\t':
			v.turn(1)
		case r >= ' ' && r != utf8.RuneError && len(v.input) < v.room() && Line(string(r)) == string(r):
			v.input = append(v.input, r)
		}
	}
	return reading
}

// more reports whether fd has input within wait. A poll the Go runtime's
// own signals interrupt (EINTR, which they do every few milliseconds) is
// polled again for what is left of wait: taken for "nothing came", it made
// the rest of a split arrow key arrive alone, and its Esc refused.
func more(fd int, wait time.Duration) bool {
	return pollIn(func(ms int) (int, error) {
		return unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, ms)
	}, wait)
}

func pollIn(poll func(ms int) (int, error), wait time.Duration) bool {
	end := time.Now().Add(wait)
	for {
		left := time.Until(end)
		if left < 0 {
			left = 0
		}
		ready, err := poll(int(left.Milliseconds()))
		if err == unix.EINTR && time.Now().Before(end) {
			continue
		}
		return err == nil && ready > 0
	}
}

// unfinished reports whether b ends in the middle of a key's bytes: an Esc, or
// an Esc [ or Esc O with its last byte still to come.
func unfinished(b []byte) bool {
	i := bytes.LastIndexByte(b, 0x1b)
	if i < 0 {
		return false
	}
	rest := b[i+1:]
	switch {
	case len(rest) == 0:
		return true
	case rest[0] == 'O':
		return len(rest) == 1
	case rest[0] != '[':
		return false
	}
	for _, c := range rest[1:] {
		if c >= 0x40 && c <= 0x7e {
			return false
		}
	}
	return true
}

// frame draws the whole screen in one piece.
func (v *view) frame() string {
	const bar, plain, erase = "\x1b[7m", "\x1b[0m", "\x1b[K"
	var b strings.Builder
	b.WriteString("\x1b[H")
	if !v.fits() {
		b.WriteString("\x1b[2JMake the window larger.\r\nEsc refuses.")
		return b.String()
	}
	// pad fills a bar to the edge, and cuts what spot itself wrote to fit.
	pad := func(s string) string {
		var out strings.Builder
		used := 0
		for _, r := range Line(s) {
			if used+cells(r) > v.w-1 {
				break
			}
			out.WriteRune(r)
			used += cells(r)
		}
		return out.String() + strings.Repeat(" ", v.w-1-used)
	}
	line := func(s string) { b.WriteString(s + erase + "\r\n") }
	rows, body := v.rows(), v.body()
	v.top = max(0, min(v.top, len(rows)-body)) // the window may have changed
	last := min(v.top+body, len(rows))
	line(bar + pad(" "+v.title) + plain)
	line(bar + pad(fmt.Sprintf(" %d/%d  %s", v.page+1, len(v.pages), v.pages[v.page].Title)) + plain)
	for i := range body {
		if v.top+i < len(rows) {
			line(rows[v.top+i])
		} else {
			line("")
		}
	}
	more := ""
	if last < len(rows) {
		more = " MORE BELOW"
	}
	line(bar + pad(fmt.Sprintf(" %d-%d/%d%s | ↑↓ PgUp PgDn | ←→ page", v.top+1, last, len(rows), more)) + plain)
	bottom := v.bottom()
	b.WriteString(strings.Join(bottom, erase+"\r\n") + erase + "\x1b[J")
	return b.String()
}

// Fits reports whether the terminal has room for View with these words, and if
// not, says why.
func Fits(tty *os.File, words []string, name string) (bool, string) {
	v := &view{words: words, name: name, danger: "x"}
	v.w, v.h = size(tty)
	if v.fits() {
		return true, ""
	}
	return false, fmt.Sprintf("full screen needs a window of at least %dx%d; this one reports %dx%d", minWidth, minHeight, v.w, v.h)
}

// View shows the pages full screen and reads the words, with the same pause as
// Ask before anything typed counts. It reports whether exactly those words came
// back. The terminal is as it was when View returns.
func View(tty *os.File, title string, pages []Page, items []Item, words []string, name string) (ok bool, err error) {
	v := &view{title: title, pages: pages, words: words, name: name, waiting: true}
	var dangers []string
	for _, i := range items {
		if i.Danger != "" {
			dangers = append(dangers, i.Kind+" "+Oneline(i.What))
		}
	}
	if len(dangers) > 0 {
		v.danger = "Dangerous: " + strings.Join(dangers, "; ")
	}
	if len(pages) == 0 {
		return false, errors.New("nothing to show")
	}

	fd := int(tty.Fd())
	was, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return false, err
	}
	raw := *was
	raw.Iflag &^= unix.ICRNL | unix.IXON | unix.INLCR | unix.IGNCR | unix.ISTRIP
	raw.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0

	signals := make(chan os.Signal, 8)
	signal.Notify(signals, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(signals)

	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return false, err
	}
	// The other screen, so that the shell's own is as it was afterwards.
	fmt.Fprint(tty, "\x1b[?1049h\x1b[2J")
	defer func() {
		fmt.Fprint(tty, "\x1b[?1049l")
		if e := unix.IoctlSetTermios(fd, unix.TCSETS, was); e != nil && err == nil {
			err = e
		}
	}()

	draw := func() error {
		v.w, v.h = size(tty)
		_, err := tty.WriteString(v.frame())
		return err
	}
	if err := draw(); err != nil {
		return false, err
	}

	// Nothing is read until the pause is over; what came before it is dropped.
	typed := make(chan []byte)
	done := make(chan struct{})
	defer close(done)
	ready := time.After(Wait)
	for {
		select {
		case <-ready:
			if err := unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIFLUSH); err != nil {
				return false, fmt.Errorf("discarding earlier input: %w", err)
			}
			v.waiting = false
			go func() {
				for {
					buf := make([]byte, 4096)
					n, err := tty.Read(buf)
					if err != nil || n == 0 {
						close(typed)
						return
					}
					// An arrow key is Esc and more, and the more may come a
					// moment later: Esc is Esc only if nothing follows.
					for range 4 {
						if !unfinished(buf[:n]) || n == len(buf) {
							break
						}
						if !more(fd, 100*time.Millisecond) {
							break
						}
						m, err := tty.Read(buf[n:])
						if err != nil {
							break
						}
						n += m
					}
					select {
					case typed <- slices.Clone(buf[:n]):
					case <-done:
						return
					}
				}
			}()
		case s := <-signals:
			if s != syscall.SIGWINCH {
				return false, nil // interrupted: not an approval
			}
		case b, more := <-typed:
			if !more {
				return false, nil // closed: not an approval
			}
			v.w, v.h = size(tty)
			if o := v.key(b); o != reading {
				return o == approved, nil
			}
		}
		if err := draw(); err != nil {
			return false, err
		}
	}
}

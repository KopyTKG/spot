package approval

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func newView(w, h int, words ...string) *view {
	var long strings.Builder
	for i := range 100 {
		fmt.Fprintf(&long, "line-%d\n", i)
	}
	return &view{title: "t", name: "m", words: words, w: w, h: h,
		pages: []Page{{"one", long.String()}, {"two", "second\n"}}}
}

func TestWrappingDropsNothingAndNeverOverflows(t *testing.T) {
	for _, in := range []string{"", "short", strings.Repeat("x", 500), strings.Repeat("漢", 90), "a\tb\x1b[2Jc\rd‮e" + strings.Repeat(" ", 80) + "END"} {
		rows := wrap(in, 39)
		joined := rows[0]
		for i, r := range rows {
			n := 0
			for _, c := range r {
				n += cells(c)
			}
			if n > 39 || strings.ContainsAny(r, "\x1b\r\n\t‮") {
				t.Errorf("%q: row %d is %d wide: %q", in, i, n, r)
			}
			if i > 0 {
				if !strings.HasPrefix(r, "↳ ") {
					t.Errorf("%q: row %d is not marked", in, i)
				}
				joined += strings.TrimPrefix(r, "↳ ")
			}
		}
		if want := Line(strings.ReplaceAll(in, "\t", "    ")); joined != want {
			t.Errorf("lost: %q, want %q", joined, want)
		}
	}
}

func TestOnlyTheWordsApprove(t *testing.T) {
	type press = []string
	for _, c := range []struct {
		keys press
		want outcome
	}{
		{press{"m", "\r"}, approved},
		{press{"m\r"}, approved},
		{press{"x", "\x7f", "m", "\r"}, approved},
		{press{"junk", "\x15", "m\r"}, approved},
		{press{"\r", "\r", " ", "\r"}, reading},
		{press{"y\r"}, refused},
		{press{"\x1b"}, refused},
		{press{"m\x1b"}, refused},      // Esc after other keys in one read
		{press{"\x1b[A\x1b"}, refused}, // and after an arrow
		{press{"m", "\x03"}, refused},
		{press{"\x04"}, refused},
		{press{"\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D", "\x1b[5~", "\x1b[6~", "\x1b[H", "\x1b[F", "\x1b[1;5C", "\x1b[200~"}, reading},
		{press{"\x1b[6~m\r"}, approved},
		{press{"m\x00\x01\x1a\x1c", "\r"}, approved},
	} {
		v := newView(80, 24, "m")
		got := reading
		for _, k := range c.keys {
			if got = v.key([]byte(k)); got != reading {
				break
			}
		}
		if got != c.want {
			t.Errorf("%q: %d, want %d (typed %q)", c.keys, got, c.want, string(v.input))
		}
	}
}

func TestEveryLineCanBeReached(t *testing.T) {
	v := newView(80, 24, "m")
	seen := map[string]bool{}
	note := func() {
		for _, l := range strings.Split(v.frame(), "\r\n") {
			seen[strings.TrimSuffix(l, "\x1b[K")] = true
		}
	}
	for range 30 {
		note()
		v.key([]byte("\x1b[6~"))
	}
	for i := range 100 {
		if !seen[fmt.Sprintf("line-%d", i)] {
			t.Errorf("line-%d was never on the screen", i)
		}
	}
	v.key([]byte("\t"))
	if !strings.Contains(v.frame(), "second") || v.top != 0 {
		t.Error("the next page does not start at its top")
	}
	v.key([]byte("\t"))
	if v.page != 0 {
		t.Error("the last page does not lead to the first")
	}
}

func TestNothingIsApprovedInAWindowTooSmall(t *testing.T) {
	v := newView(80, 24, "m")
	v.key([]byte("m"))
	v.w, v.h = 20, 5
	if got := v.key([]byte("\r")); got != reading || !strings.Contains(v.frame(), "larger") {
		t.Error("approved unseen")
	}
	if v.key([]byte("\x1b")) != refused {
		t.Error("Esc does not refuse")
	}
}

func TestTypingCannotPushThePageAway(t *testing.T) {
	v := newView(40, 12, "m")
	v.key([]byte(strings.Repeat("z", 5000)))
	if !v.fits() {
		t.Error("typing filled the window")
	}
	for _, size := range [][2]int{{40, 12}, {80, 24}, {200, 60}} {
		v.w, v.h = size[0], size[1]
		if n := strings.Count(v.frame(), "\r\n") + 1; n > v.h {
			t.Errorf("%v: %d rows drawn", size, n)
		}
	}
}

// pty is a terminal of the test's own.
func pty(t *testing.T, w, h int) (master, tty *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo-terminals:", err)
	}
	t.Cleanup(func() { master.Close() })
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0); err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(w), Row: uint16(h)}); err != nil {
		t.Fatal(err)
	}
	return master, tty
}

func TestViewAtATerminal(t *testing.T) {
	for _, c := range []struct {
		early, late string
		want        bool
	}{
		{"", "m\r", true},
		{"m\r", "\x1b", false}, // typed before it listened: dropped
		{"", "no\r", false},
	} {
		master, tty := pty(t, 80, 24)
		var mu sync.Mutex
		var screen bytes.Buffer
		go func() {
			b := make([]byte, 4096)
			for {
				n, err := master.Read(b)
				mu.Lock()
				screen.Write(b[:n])
				mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
		fd := int(tty.Fd())
		before, err := unix.IoctlGetTermios(fd, unix.TCGETS)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			time.Sleep(Wait / 4)
			master.WriteString(c.early)
			time.Sleep(Wait)
			master.WriteString(c.late)
		}()
		ok, err := View(tty, "TITLE", []Page{{"p", "BODY\n"}}, nil, []string{"m"}, "m")
		if err != nil || ok != c.want {
			t.Errorf("%q then %q: %v %v", c.early, c.late, ok, err)
		}
		after, err := unix.IoctlGetTermios(fd, unix.TCGETS)
		if err != nil || *after != *before {
			t.Errorf("the terminal was left changed: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
		mu.Lock()
		out := screen.String()
		mu.Unlock()
		for _, want := range []string{"\x1b[?1049h", "TITLE", "BODY", "\x1b[?1049l"} {
			if !strings.Contains(out, want) {
				t.Errorf("not on the screen: %q", want)
			}
		}
		tty.Close()
	}
}

// An arrow key whose bytes come a moment apart is not Esc.
func TestASplitArrowKeyIsNotEsc(t *testing.T) {
	master, tty := pty(t, 80, 24)
	go func() {
		time.Sleep(Wait + 300*time.Millisecond)
		master.WriteString("\x1b")
		time.Sleep(10 * time.Millisecond)
		master.WriteString("[B")
		time.Sleep(300 * time.Millisecond)
		master.WriteString("m\r")
	}()
	go func() { // keep the terminal's output from filling
		b := make([]byte, 4096)
		for {
			if _, err := master.Read(b); err != nil {
				return
			}
		}
	}()
	ok, err := View(tty, "T", []Page{{"p", "x\n"}}, nil, []string{"m"}, "m")
	if err != nil || !ok {
		t.Errorf("a split arrow key refused: %v %v", ok, err)
	}
}

func TestWhereAKeyEnds(t *testing.T) {
	for in, want := range map[string]bool{"": false, "a": false, "\x1b": true, "\x1b[": true, "\x1b[1": true, "\x1b[1;5": true,
		"\x1b[A": false, "\x1b[5~": false, "\x1bO": true, "\x1bOA": false, "\x1bm": false, "\x1b[Aa": false, "a\x1b[A\x1b": true, "\x1b[A\x1b[": true} {
		if got := unfinished([]byte(in)); got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
}

// Keys that come one byte at a time, as over a slow link, are still keys.
func TestKeysOneByteAtATime(t *testing.T) {
	for _, gap := range []time.Duration{5 * time.Millisecond, 20 * time.Millisecond} {
		master, tty := pty(t, 80, 24)
		go func() {
			time.Sleep(Wait + 300*time.Millisecond)
			for _, s := range []string{"\x1b", "[", "A", "\x1b", "[", "B"} {
				master.WriteString(s)
				time.Sleep(gap)
			}
			time.Sleep(300 * time.Millisecond)
			master.WriteString("m\r")
		}()
		go func() {
			b := make([]byte, 4096)
			for {
				if _, err := master.Read(b); err != nil {
					return
				}
			}
		}()
		ok, err := View(tty, "T", []Page{{"p", "x\n"}}, nil, []string{"m"}, "m")
		if err != nil || !ok {
			t.Errorf("gap %v: %v %v", gap, ok, err)
		}
	}
}

package backend

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// begin runs a sh script as the backend "b".
func begin(t *testing.T, script string) *Backend {
	t.Helper()
	b := Start(config.Backend{Name: "b", Run: script}, nil, []string{"PATH=/usr/bin:/bin"}, t.TempDir())
	t.Cleanup(b.Stop)
	return b
}

// shorter waits, for a test that waits them out.
func shorter(t *testing.T, v *time.Duration, d time.Duration) {
	old := *v
	*v = d
	t.Cleanup(func() { *v = old })
}

func next(t *testing.T, c <-chan config.ModUpdate) config.ModUpdate {
	t.Helper()
	select {
	case u := <-c:
		return u
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
		return config.ModUpdate{}
	}
}

const hello = `echo '{"protocol": 1}'; `

func TestValuesAndRequests(t *testing.T) {
	b := begin(t, hello+`echo '{"later": "a message of a later protocol"}'
echo '{"publish": "n", "data": 1}'; echo '{"publish": "bad", "error": "no sound card"}'
while read -r line; do case $line in
  *'"name":"set","args":["a b","$x"]'*) echo '{"publish": "n", "data": 2}'; echo '{"reply": 1, "data": "ok"}' ;;
  *) echo '{"reply": 99}'; echo '{"reply": 2, "error": "no such request"}' ;;
esac; done`)
	out, stop := b.Watch("n")
	if raw, warning, err := b.Get("n"); string(raw) != "1" || warning != "" || err != nil {
		t.Fatalf("%s %q %v", raw, warning, err)
	}
	if u := next(t, out); string(u.Result) != "1" {
		t.Errorf("%+v", u)
	}
	if _, _, err := b.Get("bad"); err == nil || err.Error() != "no sound card" {
		t.Errorf("a value that is not known: %v", err)
	}
	if raw, err := b.Ask("set", []string{"a b", "$x"}); string(raw) != `"ok"` || err != nil {
		t.Errorf("%s %v", raw, err)
	}
	if u := next(t, out); string(u.Result) != "2" {
		t.Errorf("%+v", u)
	}
	if _, err := b.Ask("what", nil); err == nil || err.Error() != "no such request" {
		t.Errorf("%v", err)
	}
	stop()
}

// One that ends says why, to a request under way too; what it published stays,
// as old; and it can be started again.
func TestItEndsAndStartsAgain(t *testing.T) {
	once := filepath.Join(t.TempDir(), "once")
	b := begin(t, hello+`echo '{"publish": "n", "data": 1}'
if [ -e '`+once+`' ]; then echo '{"publish": "n", "data": 2}'; cat >/dev/null; fi
touch '`+once+`'; read -r line; echo "Traceback" >&2; echo "no such device" >&2; exit 3`)
	out, stop := b.Watch("n")
	defer stop()
	next(t, out)
	if _, err := b.Ask("x", nil); err == nil || err.Error() != "the backend b ended (exit status 3): no such device" {
		t.Errorf("%v", err)
	}
	if u := next(t, out); string(u.Result) != "1" || !strings.Contains(u.Warning, "no such device") {
		t.Errorf("%+v", u)
	}
	if raw, warning, err := b.Get("n"); string(raw) != "1" || warning == "" || err != nil {
		t.Errorf("%s %q %v", raw, warning, err)
	}
	if _, _, err := b.Get("other"); err == nil {
		t.Error("a value it never published")
	}
	if _, err := b.Ask("x", nil); err == nil {
		t.Error("a request to one that ended")
	}
	b.Again()
	for u := next(t, out); string(u.Result) != "2"; u = next(t, out) {
		if u.Warning != "" || u.Err != "" {
			t.Fatalf("%+v", u)
		}
	}
	b.mu.Lock()
	r := b.run
	b.mu.Unlock()
	b.Again() // it runs: left alone
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run != r {
		t.Error("one that runs was started again")
	}
}

func TestWhatIsNoBackend(t *testing.T) {
	for script, why := range map[string]string{
		`echo '{"protocol": 2}'; cat`:                  "speaks protocol 2, and this spot speaks 1",
		`echo '{"publish": "n", "data": 1}'; cat`:      "its first line must be",
		hello + `echo 'debug: here'; cat`:              `not a message: "debug: here"`,
		hello + `exec >&-; sleep 60`:                   "closed its output",
		`/no/such/program`:                             "/no/such/program",
		hello + `exit 0`:                               "the backend b ended",
		hello + `head -c 17000000 /dev/zero; sleep 60`: "too long",
	} {
		t.Run(why, func(t *testing.T) {
			b := begin(t, script)
			began := time.Now()
			if _, _, err := b.Get("n"); err == nil || !strings.Contains(err.Error(), why) {
				t.Errorf("%v", err)
			}
			if time.Since(began) > 4*time.Second {
				t.Error("it was waited for")
			}
		})
	}
}

type no struct{}

func (no) Command(string, []string, string) error { return errors.New("not as approved") }

func TestARefusedCommandIsNotRun(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "ran")
	b := Start(config.Backend{Name: "b", Run: "touch " + mark}, no{}, nil, "/")
	defer b.Stop()
	if _, _, err := b.Get("n"); err == nil || !strings.Contains(err.Error(), "not as approved") {
		t.Error(err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("it ran")
	}
}

func TestOneThatDoesNotAnswer(t *testing.T) {
	shorter(t, &firstWait, 200*time.Millisecond)
	shorter(t, &replyWait, 200*time.Millisecond)
	shorter(t, &writeWait, 200*time.Millisecond)
	b := begin(t, hello+`sleep 60`)
	if _, _, err := b.Get("n"); err == nil || !strings.Contains(err.Error(), "has not published n") {
		t.Error(err)
	}
	if _, err := b.Ask("x", nil); err == nil || !strings.Contains(err.Error(), "did not answer x") {
		t.Error(err)
	}
	// More than the pipe holds, and it never reads.
	if _, err := b.Ask("x", []string{strings.Repeat("a", 1<<20)}); err == nil || !strings.Contains(err.Error(), "does not read") && !strings.Contains(err.Error(), "did not answer") {
		t.Error(err)
	}
}

// With its dialog the backend ends, and what it started: one that reads its
// input by that alone, one that does not by force.
func TestItEndsWithItsDialog(t *testing.T) {
	for _, script := range []string{`cat >/dev/null`, `trap '' TERM; sleep 61 & while :; do sleep 1; done`} {
		pidf := filepath.Join(t.TempDir(), "pid")
		b := begin(t, hello+`echo $$ > '`+pidf+`'; echo '{"publish": "n", "data": 1}'; `+script)
		if _, _, err := b.Get("n"); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(pidf)
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		b.Stop()
		b.Stop()
		for end := time.Now().Add(3 * time.Second); running(pid); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Errorf("%s: it goes on", script)
				syscall.Kill(-pid, syscall.SIGKILL)
				break
			}
		}
		b.Again()
		if _, err := b.Ask("x", nil); err == nil {
			t.Error("it was started again after its dialog")
		}
	}
}

// running reports whether a process of the group still runs. One that ended
// counts for nothing, also before it is reaped: where the first process of a
// container reaps nobody, it stays as a zombie for good.
func running(group int) bool {
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, f := range stats {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		// pid (name) state ppid pgrp ...: the name may hold spaces and parentheses.
		after := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
		if len(after) > 2 && after[0] != "Z" && after[2] == strconv.Itoa(group) {
			return true
		}
	}
	return false
}

// The control centre, with programs that only pretend: it publishes, changes,
// and says which program is missing.
func TestControlCentre(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	dir, err := filepath.Abs("../../examples/control-centre")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "control-centre.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseConfig(data, func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	if w := config.UnknownKeys(data); len(w) > 0 {
		t.Error(w)
	}
	bin := t.TempDir()
	if err := os.Symlink(python, filepath.Join(bin, "python3")); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"wpctl": `case $1 in
get-volume) read -r v < "$0.v"; echo "Volume: $v" ;;
set-volume) [ "$3" = 45% ] && echo "0.45 [MUTED]" > "$0.v" ;;
esac`,
		"powerprofilesctl": `echo balanced`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(bin, "wpctl.v"), []byte("0.40\n"), 0o600)
	b := Start(*cfg.Backend, nil, []string{"PATH=" + bin, "SPOT_CONFIG_DIR=" + dir}, "/")
	defer b.Stop()
	get := func(name, want string) {
		t.Helper()
		if raw, _, err := b.Get(name); string(raw) != want || err != nil {
			t.Errorf("%s: %s %v", name, raw, err)
		}
	}
	get("volume", "40")
	get("muted", "false")
	get("profile", `"balanced"`)
	if _, _, err := b.Get("brightness"); err == nil || !strings.Contains(err.Error(), "brightnessctl is not installed") {
		t.Error(err)
	}
	if _, err := b.Ask("set_volume", []string{"45"}); err != nil {
		t.Error(err)
	}
	get("volume", "45")
	for _, bad := range [][]string{{"set_volume", "1; x"}, {"set_profile", "x"}, {"nothing"}} {
		if _, err := b.Ask(bad[0], bad[1:]); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	for _, it := range cfg.Items { // every name of the config is one of the program
		if _, item, _ := strings.Cut(it.From, "."); it.From != "" && item != "brightness" {
			if _, _, err := b.Get(item); err != nil {
				t.Errorf("%s: %v", it.From, err)
			}
		}
	}
}

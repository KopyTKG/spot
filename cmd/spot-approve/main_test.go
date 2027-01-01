package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestWhoTheWriterActsFor(t *testing.T) {
	if uid, err := loginUser("1000\n"); err != nil || uid != 1000 {
		t.Error(uid, err)
	}
	for _, bad := range []string{"", "4294967295", "0", "-1", "1000 1001", "kopy", "99999999999"} {
		if uid, err := loginUser(bad); err == nil {
			t.Errorf("%q: acted for %d", bad, uid)
		}
	}
}

// The writer is small: nothing that draws, talks to a daemon or starts things.
func TestTheWriterLinksNoMoreThanItNeeds(t *testing.T) {
	c := exec.Command("go", "list", "-deps", ".")
	c.Env = append(c.Environ(), "CGO_ENABLED=0")
	out, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"commands": true, "config": true, "match": true, "approval": true, "mod": true, "modperm": true, "modsconf": true, "rootonly": true, "sandbox": true, "scan": true, "theme": true, "visible": true, "wrap": true}
	for _, p := range strings.Fields(string(out)) {
		if rest, ok := strings.CutPrefix(p, "github.com/KopyTKG/spot/internal/"); ok && !allowed[rest] {
			t.Errorf("the writer links %s", rest)
		}
		if p == "os/exec" {
			t.Errorf("the writer links %s", p)
		}
	}
}

// A setup is named by its full, plain path; nothing in it may dress up the
// screen.
func TestWhatTheWriterIsGiven(t *testing.T) {
	for _, c := range []struct {
		verb, arg string
		ok        bool
	}{
		{"mod", "sockets", true},
		{"mod", "../x", false},
		{"mod", "spot-old", false},
		{"revoke", "spot-old", true}, // a record from before spot kept its names
		{"revoke", "../x", false},
		{"setup", "/home/u/hypr-setup", true},
		{"setup", "hypr-setup", false},
		{"setup", "/home/u/../root", false},
		{"setup", "/home/u/setup/", false},
		{"setup", "/home/u/a\nApproved.", false},
		{"setup", "/home/u/\u202esetup", false},
		{"revoke-setup", "/home/u/x", true},
		{"revoke-setup", "x", false},
		{"approve", "/home/u/x", false},
		{"stop-editing", "/home/u/x", true},
		{"stop-editing", "x", false},
	} {
		if validArgs([]string{c.verb, c.arg}) != c.ok {
			t.Errorf("%s %q: want %v", c.verb, c.arg, c.ok)
		}
	}
	for _, extra := range [][]string{{"mod", "m", "x"}, {"setup", "/home/u/x", "30"}, {"stop-editing", "/home/u/x", "30"}, {"mod"}, nil} {
		if validArgs(extra) {
			t.Errorf("%q was taken", extra)
		}
	}
}

// Editing mode is asked for in whole minutes, at most two hours (F19).
func TestHowLongEditingModeIsAskedFor(t *testing.T) {
	for _, c := range []struct {
		args []string
		ok   bool
	}{
		{[]string{"edit-setup", "/home/u/x", "30"}, true},
		{[]string{"edit-setup", "/home/u/x", "1"}, true},
		{[]string{"edit-setup", "/home/u/x", "120"}, true},
		{[]string{"edit-setup", "/home/u/x", "121"}, false},
		{[]string{"edit-setup", "/home/u/x", "0"}, false},
		{[]string{"edit-setup", "/home/u/x", "-5"}, false},
		{[]string{"edit-setup", "/home/u/x", "+30"}, false},
		{[]string{"edit-setup", "/home/u/x", "030"}, false},
		{[]string{"edit-setup", "/home/u/x", "30m"}, false},
		{[]string{"edit-setup", "/home/u/x", " 30"}, false},
		{[]string{"edit-setup", "/home/u/x", "99999999999999999999"}, false},
		{[]string{"edit-setup", "/home/u/x"}, false},
		{[]string{"edit-setup", "/home/u/x", "30", "30"}, false},
		{[]string{"edit-setup", "x", "30"}, false},
		{[]string{"edit-setup", "/home/u/../x", "30"}, false},
		{[]string{"edit-setup", "/home/u/a\nEditing mode is on", "30"}, false},
	} {
		if validArgs(c.args) != c.ok {
			t.Errorf("%q: want %v", c.args, c.ok)
		}
	}
}

// What spot manage listed is named whole, with a fingerprint each (#101).
func TestWhatIsListedForTheWriter(t *testing.T) {
	sum := strings.Repeat("0a", 32)
	for _, c := range []struct {
		args []string
		ok   bool
	}{
		{[]string{"listed", "mod", "sockets", sum}, true},
		{[]string{"listed", "mod", "sockets", sum, "setup", "/home/u/x", sum}, true},
		{[]string{"listed"}, false},
		{[]string{"listed", "mod", "sockets"}, false},
		{[]string{"listed", "mod", "../x", sum}, false},
		{[]string{"listed", "setup", "x", sum}, false},
		{[]string{"listed", "revoke", "sockets", sum}, false},
		{[]string{"listed", "mod", "sockets", sum[:63]}, false},
		{[]string{"listed", "mod", "sockets", strings.Repeat("g", 64)}, false},
		{[]string{"listed", "mod", "sockets", sum, "mod"}, false},
	} {
		if validArgs(c.args) != c.ok {
			t.Errorf("%q: want %v", c.args, c.ok)
		}
	}
}

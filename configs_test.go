package main

import (
	"os"
	"slices"
	"testing"
	"time"
)

// spot configs edit takes the setup, --for in whole minutes up to two hours,
// or --stop (#58).
func TestWhatSpotConfigsEditTakes(t *testing.T) {
	for _, c := range []struct {
		args []string
		rest []string
		long time.Duration
		stop bool
	}{
		{nil, nil, 30 * time.Minute, false},
		{[]string{"~/setup"}, []string{"~/setup"}, 30 * time.Minute, false},
		{[]string{"--for", "1h"}, nil, time.Hour, false},
		{[]string{"~/setup", "--for=90m"}, []string{"~/setup"}, 90 * time.Minute, false},
		{[]string{"--for", "2h", "x"}, []string{"x"}, 2 * time.Hour, false},
		{[]string{"--for", "1m"}, nil, time.Minute, false},
		{[]string{"--stop"}, nil, 30 * time.Minute, true},
		{[]string{"x", "--stop"}, []string{"x"}, 30 * time.Minute, true},
	} {
		rest, long, stop, err := editArgs(c.args)
		if err != nil || !slices.Equal(rest, c.rest) || long != c.long || stop != c.stop {
			t.Errorf("%q: %q %v %v %v", c.args, rest, long, stop, err)
		}
	}
	for _, bad := range [][]string{
		{"--for"}, {"--for", "2h1m"}, {"--for", "3h"}, {"--for", "0"}, {"--for", "-30m"},
		{"--for", "30s"}, {"--for", "90"}, {"--for", "1m30s"}, {"--for=abc"},
		{"--stop", "--for", "1h"}, {"--yes"}, {"-f", "1h"},
	} {
		if _, _, _, err := editArgs(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// Editing mode goes to the writer as the setup and whole minutes, separate
// arguments as ever.
func TestEditingModeIsAskedOfTheWriter(t *testing.T) {
	d := fakeEscalator(t)
	if err := escalateWriter("turn on editing mode", "edit-setup", "/home/u/setup", "45"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(d + "/args")
	if want := "[spot]\n[turn on editing mode]\n[--]\n[" + writer + "]\n[edit-setup]\n[/home/u/setup]\n[45]\n"; string(got) != want {
		t.Errorf("%q, want %q", got, want)
	}
}

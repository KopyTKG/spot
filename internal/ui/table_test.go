package ui

import (
	"slices"
	"testing"
)

func TestSplitCells(t *testing.T) {
	for in, want := range map[string][]string{
		"a\tb\tc":    {"a", "b", "c"},
		"a\tb":       {"a", "b", ""},
		"a\tb\tc\td": {"a", "b", "c  d"},
		"":           {"", "", ""},
	} {
		if got := splitCells(in, 3); !slices.Equal(got, want) {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestTableOrder(t *testing.T) {
	rows := []string{"ssh\t22", "web\t443", "dns\t53", "odd\t-", "WEB2\t8080"}
	tb := &table{names: []string{"Name", "Port"}, sortCol: 1}
	if got := tb.order(rows); !slices.Equal(got, []string{"ssh\t22", "dns\t53", "web\t443", "WEB2\t8080", "odd\t-"}) {
		t.Errorf("by port: %q", got)
	}
	tb.sortCol, tb.desc = 0, true
	if got := tb.order(rows); !slices.Equal(got, []string{"WEB2\t8080", "web\t443", "ssh\t22", "odd\t-", "dns\t53"}) {
		t.Errorf("by name, down: %q", got)
	}
	if got := (*table)(nil).order(rows); !slices.Equal(got, rows) {
		t.Error("no table, no order")
	}
	for s, want := range map[string]bool{"443": true, "-1.5": true, "12%": true, "3 MB": true, "20G": true, "tcp": false, "1 and more": false, "": false, "0x1F": false, "v2": false} {
		if _, ok := number(s); ok != want {
			t.Errorf("number(%q) = %v", s, ok)
		}
	}
}

func TestTableOrderOfSizes(t *testing.T) {
	rows := []string{"a\t2G", "b\t500K", "c\t-", "d\t3 MB"}
	tb := &table{names: []string{"Name", "Size"}, sortCol: 1}
	if got := tb.order(rows); !slices.Equal(got, []string{"b\t500K", "d\t3 MB", "a\t2G", "c\t-"}) {
		t.Errorf("up: %q", got)
	}
	tb.desc = true // numbers still first
	if got := tb.order(rows); !slices.Equal(got, []string{"a\t2G", "d\t3 MB", "b\t500K", "c\t-"}) {
		t.Errorf("down: %q", got)
	}
}

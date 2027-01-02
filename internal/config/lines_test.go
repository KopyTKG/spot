package config

import (
	"strings"
	"testing"
)

// A command's lines as rows need no mod.
func TestRunWithoutParseUsesNoMod(t *testing.T) {
	for name, toml := range map[string]string{
		"a list":      "[[items]]\ntype='list'\nid='l'\nrun='ls'\nmulti=true\n[submit]\nstdout='{l}'",
		"grouped":     "[[items]]\ntype='collapsible'\ngrouped=true\nitems=['l']\n[[items]]\ntype='list'\nid='l'\nrun='ls'",
		"switches":    "[[items]]\ntype='list'\nid='l'\nrun='ls'\nswitches=true",
		"a menu page": "[page.main]\nrun='ls'\nexec='true'",
	} {
		c, err := ParseConfig([]byte(toml), noEnv)
		if err != nil || c.UsesMods() {
			t.Errorf("%s: %v", name, err)
		}
		if w := UnknownKeys([]byte(toml)); len(w) != 0 {
			t.Errorf("%s: %v", name, w)
		}
	}
	c, err := ParseConfig([]byte("[[items]]\ntype='list'\nid='l'\nrun='ls'"), noEnv)
	if err != nil || c.LeadingDash(map[string]string{"l": "-rf"}) == nil {
		t.Errorf("a leading dash from a command's line: %v", err)
	}
}

// refresh goes with what can be read again, a list's rows or a control's value,
// and not too often.
func TestRefresh(t *testing.T) {
	for _, ok := range []string{"run='ls'", "from='m.rows'", "run='ls'\nparse='p'"} {
		toml := "[[items]]\ntype='list'\nid='l'\nrefresh=2000\n" + ok
		if _, err := ParseConfig([]byte(toml), noEnv); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
		if w := UnknownKeys([]byte(toml)); len(w) != 0 {
			t.Errorf("%s: %v", ok, w)
		}
	}
	for _, ok := range []string{
		"type='meter'\nstate='echo 1'", "type='meter'\nfrom='m.v'", "type='switch'\nid='s'\nstate='echo on'",
		"type='segmented'\nid='s'\noptions=['a']\nfrom='m.v'", "type='scale'\nid='s'\nstate='echo 1'", "type='image'\nstate='echo /x'",
	} {
		toml := "[[items]]\nrefresh=500\n" + ok
		if _, err := ParseConfig([]byte(toml), noEnv); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"type='scale'\nid='s'\nrefresh=2000",
		"type='image'\nfile='/x'\nrefresh=2000",
		"type='field'\nid='f'\nrefresh=2000",
		"type='list'\nid='l'\nstdin=true\nrefresh=2000",
		"type='list'\nid='l'\noptions=['a']\nrefresh=2000",
		"type='meter'\nid='m'\nstate='echo 1'\nrefresh=100",
		"type='list'\nid='l'\nrun='ls'\nrefresh=100",
		"type='list'\nid='l'\nrun='ls'\nrefresh=-1",
	} {
		if _, err := ParseConfig([]byte("[[items]]\n"+bad), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestPageRefresh(t *testing.T) {
	for _, ok := range []string{"from='m.rows'", "run='ls'", "run='ls'\nparse='p'"} {
		if _, err := ParseConfig([]byte("[page.main]\nexec='true'\nrefresh=1000\n"+ok), noEnv); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"[page.main]\nrefresh=1000\n[[page.main.entry]]\nlabel='a'\nexec='true'", // entries only
		"[page.main]\nexec='true'\nrefresh=1000\nask='m.req'",
		"[page.main]\nexec='true'\nrefresh=1000\nrun='ls'\nlive=true",
		"[page.main]\nexec='true'\nrefresh=10\nrun='ls'",
	} {
		if _, err := ParseConfig([]byte(bad), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

func TestHeaders(t *testing.T) {
	for _, bad := range []string{
		"type='list'\nid='l'\nheaders=['A']\nrun='ls'\nswitches=true",
		"type='list'\nid='l'\nheaders=['A']\ndetails=true\noptions=['a']",
		"type='list'\nid='l'\nheaders=['A','']\noptions=['a']",
		"type='select'\nid='l'\nheaders=['A']\noptions=['a']",
	} {
		if _, err := ParseConfig([]byte("[[items]]\n"+bad), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if _, err := ParseConfig([]byte("[[items]]\ntype='list'\nid='l'\nheaders=['A','B']\nfrom='m.rows'"), noEnv); err != nil {
		t.Error(err)
	}
}

// The limits of a meter: past one, not on it; crit before warn; and none that
// leave no number unmarked or that can never show.
func TestMeterLimits(t *testing.T) {
	parse := func(keys string) (*Config, error) {
		return ParseConfig([]byte("[[items]]\ntype='meter'\nstate='echo 1'\n"+keys), noEnv)
	}
	cfg, err := parse("warn_below=30\ncrit_below=10\nwarn_above=80\ncrit_above=95")
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range map[float64]string{5: "crit", 10: "warn", 29.9: "warn", 30: "", 80: "", 81: "warn", 95: "warn", 96: "crit"} {
		if got := cfg.Items[0].MeterLevel(n); got != want {
			t.Errorf("%v: %q, want %q", n, got, want)
		}
	}
	for _, bad := range []string{"warn_below=10\ncrit_below=30", "warn_above=95\ncrit_above=80", "warn_below=60\nwarn_above=40", "crit_below=60\ncrit_above=40"} {
		if _, err := parse(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if _, err := ParseConfig([]byte("[[items]]\ntype='scale'\nid='s'\nwarn_below=3"), noEnv); err == nil {
		t.Error("a scale took a limit")
	}
}

// An info row shows one thing, and only it takes value and copy.
func TestInfo(t *testing.T) {
	for _, ok := range []string{"value='x'", "state='uname -r'\nrefresh=500\ncopy=true", "from='m.v'"} {
		if _, err := ParseConfig([]byte("[[items]]\ntype='info'\nlabel='l'\n"+ok), noEnv); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"type='info'", "type='info'\nvalue='x'\nstate='y'", "type='info'\nstate='x'\nfrom='m.v'", "type='info'\nvalue='x'\nrefresh=500",
		"type='info'\nstate='x'\non_change='y'", "type='info'\nvalue=\"a\\nb\"", "type='meter'\nstate='x'\ncopy=true", "type='field'\nid='f'\nvalue='x'",
		"type='info'\nfrom='m.v'\ncall='m.r'",
	} {
		if _, err := ParseConfig([]byte("[[items]]\n"+bad), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// Tiles come from a command or a mod, or are written out; not both.
func TestFedTiles(t *testing.T) {
	for _, ok := range []string{"run='x'", "run='x'\non_change='y {key}'\nrefresh=500", "run='x'\nparse='p'", "from='m.v'\ncall='m.r'\nrefresh=1000", "from='m.v'\npicture='p {key}'\nheight=90"} {
		if _, err := ParseConfig([]byte("[[items]]\ntype='tiles'\nid='t'\n"+ok), noEnv); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"run='x'\nfrom='m.v'", "run='x'\nstate='y'", "on_change='y'", "run='x'\n[[items.tiles]]\nvalue='a'", "refresh=500", "parse='p'", "picture='p'", "from='m.v'\non_change='y'", "call='m.r'"} {
		if _, err := ParseConfig([]byte("[[items]]\ntype='tiles'\nid='t'\n"+bad), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	it := &Item{}
	rows := it.LineRows([]string{"Web\t1\ton\tfirefox", "", "Plain", "Off\t\toff\t/etc/x.png\tone\t\ttwo"})
	if len(rows) != 3 || rows[0].Key != "1" || rows[0].State == nil || !*rows[0].State || rows[0].Icon != "firefox" ||
		rows[1].Key != "Plain" || rows[1].State != nil || rows[2].Key != "Off" || *rows[2].State || rows[2].Icon != "" ||
		len(rows[0].Cells) != 0 || strings.Join(rows[2].Cells, ",") != "one,two" {
		t.Errorf("%+v", rows)
	}
}

// A graph is a meter with a past: it must know how often to read.
func TestGraph(t *testing.T) {
	for _, ok := range []string{"state='x'", "from='m.v'\npoints=2\nheight=90\nmin=-5\nformat='{value} W'\nwarn_above=3\ncrit_above=4"} {
		if _, err := ParseConfig([]byte("[[items]]\ntype='graph'\nrefresh=500\n"+ok), noEnv); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"type='graph'\nstate='x'", "type='graph'\nrefresh=500", "type='graph'\nstate='x'\nrefresh=100", "type='graph'\nstate='x'\nrefresh=500\npoints=1",
		"type='graph'\nstate='x'\nrefresh=500\npoints=2001", "type='graph'\nstate='x'\nrefresh=500\npoints=-3", "type='graph'\nstate='x'\nrefresh=500\non_change='y'",
		"type='graph'\nstate='x'\nrefresh=500\nmin=5\nmax=5", "type='meter'\nstate='x'\npoints=9",
	} {
		if _, err := ParseConfig([]byte("[[items]]\n"+bad), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

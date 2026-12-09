package config

import "testing"

// A command's lines as rows need no mod.
func TestRunWithoutParseUsesNoMod(t *testing.T) {
	for name, toml := range map[string]string{
		"a list":      "[[items]]\ntype='list'\nid='l'\nrun='ls'\nmulti=true\n[submit]\nstdout='{l}'",
		"collapsible": "[[items]]\ntype='list'\nid='l'\nrun='ls'\ncollapsible=true",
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

// refresh goes with a list whose rows can be read again, and not too often.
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
	for _, bad := range []string{
		"type='list'\nid='l'\nstdin=true\nrefresh=2000",
		"type='list'\nid='l'\noptions=['a']\nrefresh=2000",
		"type='meter'\nid='m'\nstate='echo 1'\nrefresh=2000",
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

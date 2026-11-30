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

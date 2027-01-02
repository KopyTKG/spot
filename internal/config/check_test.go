package config

import (
	"strings"
	"testing"
)

func TestCheckLists(t *testing.T) {
	ok := "[[items]]\ntype='list'\nid='l'\nrun='ls'\ncheck=true\n"
	c, err := ParseConfig([]byte(ok), noEnv)
	if err != nil || len(UnknownKeys([]byte(ok))) != 0 {
		t.Fatal(err)
	}
	// Every ticked row counts for the leading dash, not only the first.
	if err := c.LeadingDash(map[string]string{"l": "fine\n--force"}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("%v", err)
	}
	for _, bad := range []string{"type='field'", "type='list'\nmulti=true", "type='list'\nswitches=true"} {
		if _, err := ParseConfig([]byte("[[items]]\n"+bad+"\nid='x'\ncheck=true"), noEnv); err == nil {
			t.Error(bad)
		}
	}
	grouped := "[[items]]\ntype='collapsible'\ngrouped=true\nitems=['x']\n[[items]]\ntype='list'\nid='x'\ncheck=true"
	if _, err := ParseConfig([]byte(grouped), noEnv); err == nil {
		t.Error("a grouped list took check")
	}
}

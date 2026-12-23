package config

import (
	"strings"
	"testing"
)

func TestContainers(t *testing.T) {
	const ab = "[[items]]\ntype='field'\nid='a'\n[[items]]\ntype='meter'\nid='b'\nstate='echo 1'\n"
	cfg, err := ParseConfig([]byte("[[items]]\ntype='row'\nid='r'\nitems=['b','a']\n[[items]]\ntype='separator'\n"+ab+"[[items]]\ntype='column'\nlabel='C'\nitems=['r']\n"), noEnv)
	if err != nil {
		t.Fatal(err)
	}
	types := func(items []Item) string {
		var s []string
		for _, it := range items {
			s = append(s, it.Type)
		}
		return strings.Join(s, " ")
	}
	if got := types(cfg.TopItems()); got != "separator column" {
		t.Errorf("top: %q", got)
	}
	if got := types(cfg.Inside(cfg.Items[0])); got != "meter field" {
		t.Errorf("inside the row: %q", got)
	}
	if _, err := ParseConfig([]byte("[[items]]\ntype='tabs'\nlabel='T'\nitems=['r', 'b']\n[[items]]\ntype='row'\nid='r'\nitems=['a']\n"+ab), noEnv); err != nil {
		t.Errorf("tabs: %v", err)
	}
	if _, err := ParseConfig([]byte("[[items]]\ntype='split'\nposition=30\nvertical=true\nitems=['a', 'b']\n"+ab), noEnv); err != nil {
		t.Errorf("split: %v", err)
	}
	if w := UnknownKeys([]byte("[[items]]\ntype='grid'\ncolumns=2\nitems=['a']\n")); len(w) != 0 {
		t.Error(w)
	}
	for _, bad := range []string{
		"[[items]]\ntype='row'\n",
		"[[items]]\ntype='row'\nitems=['nobody']\n",
		"[[items]]\ntype='row'\nitems=['a','a']\n",
		"[[items]]\ntype='row'\nitems=['a']\n[[items]]\ntype='column'\nitems=['a']\n",
		"[[items]]\ntype='row'\nitems=['a']\n[[items]]\ntype='field'\nid='a'\n",
		"[[items]]\ntype='row'\nid='r'\nitems=['r']\n",
		"[[items]]\ntype='row'\nid='r'\nitems=['c']\n[[items]]\ntype='column'\nid='c'\nitems=['r']\n",
		"[[items]]\ntype='row'\nid='r'\nitems=['a']\ncolumns=2\n",
		"[[items]]\ntype='grid'\nitems=['a']\ncolumns=99\n",
		"[[items]]\ntype='row'\nitems=['a']\nrequired=true\n",
		"[[items]]\ntype='list'\nid='l'\nitems=['a']\n",
		"[[items]]\ntype='tabs'\nitems=['a']\ncolumns=2\n",
		"[[items]]\ntype='split'\nitems=['a']\n",
		"[[items]]\ntype='split'\nitems=['a','b']\nposition=5\n",
		"[[items]]\ntype='split'\nitems=['a','b']\ncolumns=2\n",
		"[[items]]\ntype='row'\nitems=['a','b']\nvertical=true\n",
		"[[items]]\ntype='field'\nid='x'\nposition=40\n",
		"[[items]]\ntype='tabs'\nid='x'\nitems=['y']\n[[items]]\ntype='tabs'\nid='y'\nitems=['a']\n",
		"[[items]]\ntype='tabs'\nitems=['y']\n[[items]]\ntype='tabs'\nid='y'\nitems=['a']\n",
		"[[items]]\ntype='tabs'\nitems=['c']\n[[items]]\ntype='column'\nid='c'\nitems=['y']\n[[items]]\ntype='tabs'\nid='y'\nitems=['a']\n",
	} {
		if _, err := ParseConfig([]byte(bad+ab), noEnv); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

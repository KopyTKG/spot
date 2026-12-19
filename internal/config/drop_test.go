package config

import "testing"

// What can be put on tiles is named by the tiles, and is a list or tiles.
func TestDrops(t *testing.T) {
	const list, drop = "[[items]]\ntype='list'\nid='l'\noptions=['a']\n", "accepts=['l']\non_drop='x {value} {key}'\n"
	tiles := func(keys string) string {
		return "[[items]]\ntype='tiles'\nid='t'\n" + keys + "[[items.tiles]]\nlabel='T'\nvalue='t'\n"
	}
	cfg, err := ParseConfig([]byte(list+tiles(drop)), noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Carries("l") || cfg.Carries("t") || cfg.Carries("") {
		t.Error("what can be moved")
	}
	if _, err := ParseConfig([]byte(tiles("accepts=['t']\non_drop='x'\n")), noEnv); err != nil {
		t.Errorf("a tile onto another: %v", err)
	}
	for name, bad := range map[string]string{
		"no command":    list + tiles("accepts=['l']\n"),
		"nothing taken": list + tiles("on_drop='x'\n"),
		"not there":     tiles(drop),
		"twice":         list + list + tiles(drop),
		"several rows":  "[[items]]\ntype='list'\nid='l'\nmulti=true\noptions=['a']\n" + tiles(drop),
		"a field":       "[[items]]\ntype='field'\nid='l'\n" + tiles(drop),
		"onto a list":   "[[items]]\ntype='list'\nid='l'\noptions=['a']\n" + drop,
		"without an id": "[[items]]\ntype='list'\noptions=['a']\n" + tiles("accepts=['']\non_drop='x'\n"),
	} {
		if _, err := ParseConfig([]byte(bad), noEnv); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

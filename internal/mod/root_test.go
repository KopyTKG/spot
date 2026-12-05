package mod

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const ufw = `
[[permissions.root]]
name    = "delete"
command = ["/usr/bin/ufw", "delete", "allow", "{port}/{proto}"]
port    = "port"
proto   = ["tcp", "udp"]
reason  = "delete a rule"

[[permissions.root]]
name    = "reload"
command = ["/usr/bin/ufw", "reload"]
reason  = "apply the rules"
`

func TestARootCommandIsReadWithItsHoles(t *testing.T) {
	m, err := parseManifest([]byte(ufw))
	if err != nil {
		t.Fatal(err)
	}
	roots := m.Permissions.Roots()
	want := []Root{
		{Name: "delete", Command: []string{"/usr/bin/ufw", "delete", "allow", "{port}/{proto}"}, Reason: "delete a rule",
			Holes: []Hole{{Name: "port", Type: "port"}, {Name: "proto", Choices: []string{"tcp", "udp"}}}},
		{Name: "reload", Command: []string{"/usr/bin/ufw", "reload"}, Reason: "apply the rules"},
	}
	if !reflect.DeepEqual(roots, want) {
		t.Fatalf("%#v", roots)
	}
	kinds := m.Permissions.Kinds()["root"]
	if kinds["delete: /usr/bin/ufw delete allow {port}/{proto}  (port: port; proto: [tcp|udp])"] != "delete a rule" ||
		kinds["reload: /usr/bin/ufw reload"] != "apply the rules" || len(kinds) != 2 {
		t.Errorf("%q", kinds)
	}
	// As the approval record keeps it, and reads it back.
	b, _ := json.Marshal(m.Permissions)
	var back Permissions
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(back.Roots(), want) {
		t.Errorf("%s: %v %#v", b, err, back.Roots())
	}
}

func TestAKeyIsReadBackAsItWasWritten(t *testing.T) {
	m, _ := parseManifest([]byte(ufw))
	for _, r := range m.Permissions.Roots() {
		back, err := ParseKey(r.Key())
		r.Reason = ""
		if err != nil || !reflect.DeepEqual(back, r) {
			t.Errorf("%s: %v %#v", r.Key(), err, back)
		}
	}
	for _, bad := range []string{
		"", "delete", "delete: ufw reload", "delete: /usr/bin/ufw {x}",
		"delete: /usr/bin/ufw {x}  (x: port", "delete: /usr/bin/ufw {x}  (x: port; x: int)",
		"delete: /usr/bin/ufw {x}  (x: text)", "delete: /usr/bin/ufw  reload",
		"delete: /usr/bin/ufw {x}  (x: [a|a])",
	} {
		if r, err := ParseKey(bad); err == nil {
			t.Errorf("%q: read as %#v", bad, r)
		}
	}
	// A list of one value that is also a type's name stays a list.
	r, err := RootEntry{"name": "a", "reason": "r", "command": []any{"/bin/x", "{p}"}, "p": []any{"port"}}.Root()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseKey(r.Key())
	if err != nil || back.Holes[0].Type != "" || back.Holes[0].Choices[0] != "port" {
		t.Errorf("%s: %#v %v", r.Key(), back, err)
	}
}

func TestRootCommandMistakes(t *testing.T) {
	entry := func(lines ...string) string {
		return "[[permissions.root]]\n" + strings.Join(lines, "\n") + "\n"
	}
	cmd := `command = ["/usr/bin/ufw", "allow", "{port}"]`
	for name, c := range map[string]struct{ toml, says string }{
		"no name":            {entry(cmd, `port = "port"`, `reason = "r"`), "name: say which command"},
		"a name with spaces": {entry(`name = "a b"`, cmd, `port = "port"`, `reason = "r"`), "name: say which"},
		"no reason":          {entry(`name = "a"`, cmd, `port = "port"`), "needs the reason"},
		"a blank reason":     {entry(`name = "a"`, cmd, `port = "port"`, `reason = " "`), "needs the reason"},
		"a long reason":      {entry(`name = "a"`, cmd, `port = "port"`, `reason = "delete a rule`+strings.Repeat(" ", 4000)+`x"`), "reason: one line"},
		"a reason too long":  {entry(`name = "a"`, cmd, `port = "port"`, `reason = "`+strings.Repeat("x", 201)+`"`), "reason: one line"},
		"spaces in reason":   {entry(`name = "a"`, cmd, `port = "port"`, `reason = "a  b"`), "reason: one line"},
		"a reason of lines":  {entry(`name = "a"`, cmd, `port = "port"`, `reason = "a\nb"`), "reason: one line"},
		"a tab in reason":    {entry(`name = "a"`, cmd, `port = "port"`, `reason = "a\tb"`), "reason: one line"},
		"a padded reason":    {entry(`name = "a"`, cmd, `port = "port"`, `reason = " a"`), "reason: one line"},
		"a foreign reason":   {entry(`name = "a"`, cmd, `port = "port"`, `reason = "smazat pravidlo č. 1"`), "reason: one line"},
		"no command":         {entry(`name = "a"`, `reason = "r"`), "command: a list of words"},
		"a command line":     {entry(`name = "a"`, `command = "/usr/bin/ufw allow 22"`, `reason = "r"`), "command: a list of words"},
		"an empty command":   {entry(`name = "a"`, `command = []`, `reason = "r"`), "command: a list of words"},
		"a relative program": {entry(`name = "a"`, `command = ["ufw", "reload"]`, `reason = "r"`), "full, plain path"},
		"an unclean program": {entry(`name = "a"`, `command = ["/usr/bin/../bin/ufw"]`, `reason = "r"`), "full, plain path"},
		"a hole for program": {entry(`name = "a"`, `command = ["{p}"]`, `p = "name"`, `reason = "r"`), "never a hole"},
		"a hole in program":  {entry(`name = "a"`, `command = ["/usr/bin/{p}"]`, `p = "name"`, `reason = "r"`), "never a hole"},
		"a word with space":  {entry(`name = "a"`, `command = ["/usr/bin/ufw", "allow 22"]`, `reason = "r"`), "word 2: printable ASCII"},
		"an empty word":      {entry(`name = "a"`, `command = ["/usr/bin/ufw", ""]`, `reason = "r"`), "word 2"},
		"a look-alike":       {entry(`name = "a"`, `command = ["/usr/bin/ufw", "аllow"]`, `reason = "r"`), "word 2"},
		"a control char":     {entry(`name = "a"`, `command = ["/usr/bin/ufw", "a\u001b[2J"]`, `reason = "r"`), "word 2"},
		"a lone brace":       {entry(`name = "a"`, `command = ["/usr/bin/ufw", "{port"]`, `port = "port"`, `reason = "r"`), "only for holes"},
		"an undeclared hole": {entry(`name = "a"`, cmd, `reason = "r"`), "{port} is used, and not given a type"},
		"a hole of no type":  {entry(`name = "a"`, cmd, `port = "text"`, `reason = "r"`), `"name", "ip" or "ports"`},
		"a number for type":  {entry(`name = "a"`, cmd, `port = 22`, `reason = "r"`), `"name", "ip" or "ports"`},
		"an unused hole":     {entry(`name = "a"`, cmd, `port = "port"`, `proto = ["tcp"]`, `reason = "r"`), "no word of the command has {proto}"},
		"a bad hole name":    {entry(`name = "a"`, `command = ["/usr/bin/x", "{Port}"]`, `Port = "port"`, `reason = "r"`), "a hole is named"},
		"{name}":             {entry(`name = "a"`, `command = ["/usr/bin/x", "{name}"]`, `reason = "r"`), "{name} is used"},
		"no choices":         {entry(`name = "a"`, cmd, `port = []`, `reason = "r"`), "a list of 1 to"},
		"a choice w/ space":  {entry(`name = "a"`, cmd, `port = ["a b"]`, `reason = "r"`), "a value is printable"},
		"a choice w/ pipe":   {entry(`name = "a"`, cmd, `port = ["a|b"]`, `reason = "r"`), "a value is printable"},
		"a choice twice":     {entry(`name = "a"`, cmd, `port = ["a", "a"]`, `reason = "r"`), `"a" twice`},
		"two of one name":    {entry(`name = "a"`, cmd, `port = "port"`, `reason = "r"`) + entry(`name = "a"`, `command = ["/usr/bin/x"]`, `reason = "r"`), "two commands are named a"},
		"too many words":     {entry(`name = "a"`, `command = ["/x"`+strings.Repeat(`, "w"`, maxRootWords)+`]`, `reason = "r"`), "more than"},
		"a word too long":    {entry(`name = "a"`, `command = ["/x", "`+strings.Repeat("w", maxRootWord+1)+`"]`, `reason = "r"`), "word 2"},
		"a table for root":   {"[permissions.root]\nx = 'y'\n", "[[permissions.root]], with two brackets"},
	} {
		_, err := parseManifest([]byte(c.toml))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v; want %q", name, err, c.says)
		}
	}
	var many strings.Builder
	for i := range maxRoot + 1 {
		many.WriteString(entry(`name = "a`+strings.Repeat("b", i)+`"`, `command = ["/x"]`, `reason = "r"`))
	}
	if _, err := parseManifest([]byte(many.String())); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too many: %v", err)
	}
	holes := []string{`name = "a"`, `reason = "r"`}
	words := `command = ["/x"`
	for i := range maxRootHoles + 1 {
		h := string(rune('a' + i))
		words += `, "{` + h + `}"`
		holes = append(holes, h+` = "int"`)
	}
	if _, err := parseManifest([]byte(entry(append(holes, words+"]")...))); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too many holes: %v", err)
	}
}

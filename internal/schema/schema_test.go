package schema

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

var update = flag.Bool("update", false, "write schema/*.json")

const dir = "../../schema"

// The committed files are what the structs say, and every key is described.
func TestSchemaFiles(t *testing.T) {
	files, seen, err := Files()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		path := filepath.Join(dir, name)
		if *update {
			if err := os.WriteFile(path, want, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Errorf("schema/%s is out of date: go test ./internal/schema -update", name)
		}
	}
	for id := range descriptions {
		if !seen[id] {
			t.Errorf("%s is described, but spot reads no such key", id)
		}
	}
	for id := range values {
		if !seen[id] {
			t.Errorf("%s has values, but spot reads no such key", id)
		}
	}
}

// check is as much of JSON Schema as these files use.
func check(root, s map[string]any, v any, where string) []string {
	if ref, ok := s["$ref"].(string); ok {
		return check(root, root["definitions"].(map[string]any)[strings.TrimPrefix(ref, "#/definitions/")].(map[string]any), v, where)
	}
	var out []string
	if all, ok := s["allOf"].([]any); ok {
		for _, a := range all {
			out = append(out, check(root, a.(map[string]any), v, where)...)
		}
	}
	if enum, ok := s["enum"].([]any); ok && !slices.Contains(enum, v) {
		out = append(out, fmt.Sprintf("%s: %v is not one of %v", where, v, enum))
	}
	kind := ""
	switch x := v.(type) {
	case string:
		kind = "string"
	case bool:
		kind = "boolean"
	case int64:
		kind = "integer"
		if s["type"] == "number" {
			kind = "number"
		}
	case float64:
		kind = "number"
	case []any:
		kind = "array"
		if items, ok := s["items"].(map[string]any); ok {
			for i, e := range x {
				out = append(out, check(root, items, e, fmt.Sprintf("%s[%d]", where, i))...)
			}
		}
	case map[string]any:
		kind = "object"
		props, _ := s["properties"].(map[string]any)
		for k, e := range x {
			if p, ok := props[k].(map[string]any); ok {
				out = append(out, check(root, p, e, where+"."+k)...)
				continue
			}
			switch more := s["additionalProperties"].(type) {
			case bool:
				if !more {
					out = append(out, where+": unknown key "+k)
				}
			case map[string]any:
				out = append(out, check(root, more, e, where+"."+k)...)
			}
		}
	}
	if want, ok := s["type"].(string); ok && want != kind {
		out = append(out, fmt.Sprintf("%s: %s where %s belongs", where, kind, want))
	}
	return out
}

func validate(t *testing.T, schema, path string) []string {
	t.Helper()
	var s, doc map[string]any
	b, err := os.ReadFile(filepath.Join(dir, schema))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if b, err = os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	if err := toml.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return check(s, s, doc, path)
}

// An editor must not underline what spot's own examples do.
func TestExamplesPass(t *testing.T) {
	n := 0
	err := filepath.WalkDir("../../examples", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".toml" {
			return err
		}
		schema := "dialog.json"
		switch d.Name() {
		case "daemon.toml":
			schema = "daemon.json"
		case "mods.toml":
			schema = "mods.json"
		case "mod.toml":
			schema = "mod.json"
		}
		var doc map[string]any
		b, _ := os.ReadFile(path)
		if err := toml.Unmarshal(b, &doc); err != nil {
			return nil // a mod's sample input, say
		}
		if strings.Contains(path, "/example/") {
			return nil // a parser's test data, not spot's files
		}
		n++
		for _, problem := range validate(t, schema, path) {
			t.Error(problem)
		}
		return nil
	})
	if err != nil || n < 10 {
		t.Fatalf("%d files, %v", n, err)
	}
}

func TestTyposAreSeen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.toml")
	os.WriteFile(path, []byte("titel='x'\nwidth='wide'\n[[items]]\ntype='lsit'\nchek=true\n"), 0o600)
	got := strings.Join(validate(t, "dialog.json", path), "\n")
	for _, want := range []string{"unknown key titel", "unknown key chek", "lsit is not one of", "string where integer belongs"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q not in:\n%s", want, got)
		}
	}
}

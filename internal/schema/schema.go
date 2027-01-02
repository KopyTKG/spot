// Package schema is the JSON Schema of spot's files, made from the structs they
// are read into, for editors to complete, explain and underline with.
//
// After changing a key: go test ./internal/schema -update
package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/mod"
)

// object is a JSON object; encoding/json writes its keys sorted, so the files
// do not change by themselves.
type object = map[string]any

type file struct {
	name, title string
	root        any      // a struct as the parser reads it
	only        []string // of its keys, these; nil is all
}

var files = []file{
	{"dialog.json", "spot dialog or menu", config.Config{}, nil},
	{"menu-pages.json", "spot: a file included at the top, with more pages or actions", config.Config{}, []string{"page", "actions"}},
	{"items.json", "spot dialog: an included file with items", config.Config{}, []string{"items"}},
	{"daemon.json", "spot daemon.toml", config.DaemonConfig{}, nil},
	{"mods.json", "spot mods.toml", config.ModsFile(), nil},
	{"mod.json", "spot mod.toml", mod.Manifest{}, nil},
}

type generator struct {
	defs object
	// What was met, so that a test can compare it with what is described.
	seen    map[string]bool
	missing []string
}

// key is how a field is written in a file; "" when it is not read from one.
func key(f reflect.StructField) string {
	if !f.IsExported() || f.Tag.Get("schema") == "-" {
		return ""
	}
	name, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
	switch name {
	case "-":
		return ""
	case "":
		return strings.ToLower(f.Name)
	}
	return name
}

var (
	actionCall = reflect.TypeOf(config.ActionCall{})
	rootEntry  = reflect.TypeOf(mod.RootEntry{})
)

func (g *generator) value(t reflect.Type) object {
	if t == rootEntry {
		// name, command, reason and output; every other key is a hole of the
		// command, its type or the values allowed (docs/modding.md).
		hole := object{"description": "A hole of the command, {name} in a word: \"port\" (1 to 65535), \"int\" (0 and up), \"name\" (a plain name), \"ip\" (an IPv4 or IPv6 address or network: 192.168.1.5, 2001:db8::1, 10.0.0.0/8), \"ports\" (a port, a range first:last, or a list split by commas: 22, 8000:8100, 80,443), or a list of the values allowed.",
			"oneOf": []any{object{"type": "string", "enum": []any{mod.HolePort, mod.HoleInt, mod.HoleName, mod.HoleIP, mod.HolePorts}}, object{"type": "array", "items": object{"type": "string"}, "minItems": 1}}}
		return object{"type": "object", "required": []any{"name", "command", "reason"}, "additionalProperties": hole,
			"properties": object{
				"name":    object{"type": "string", "description": "What the mod asks for it by: spot.act(\"root.run\", { name = ... }). Small letters, digits, - and _."},
				"command": object{"type": "array", "items": object{"type": "string"}, "minItems": 1, "description": "The command, word by word, the program first by its full path: [\"/usr/bin/ufw\", \"delete\", \"allow\", \"{port}/{proto}\"]. No shell reads it."},
				"reason":  object{"type": "string", "description": "Why it needs root for this: shown at approval and in the password popup."},
				"output":  object{"type": "boolean", "description": "true: what the command prints (text, at most 1 MiB; never its error output) is handed to the mod, which reads it with spot.act(\"root.output\", { name = ..., id = ... }) once it has ended. Said at approval; changing it is approved again."},
			}}
	}
	if t == actionCall {
		// do names the action; the rest are its arguments, which differ by
		// action (docs/modding.md) and are checked when the config opens.
		return object{"type": "object", "required": []any{"do"}, "additionalProperties": object{},
			"properties": object{"do": object{"type": "string", "description": "The action, as <kind>.<action>: \"hyprland.look.gaps\"."}}}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return g.value(t.Elem())
	case reflect.String:
		return object{"type": "string"}
	case reflect.Bool:
		return object{"type": "boolean"}
	case reflect.Int, reflect.Int64:
		return object{"type": "integer"}
	case reflect.Float64:
		return object{"type": "number"}
	case reflect.Interface:
		return object{} // anything
	case reflect.Slice:
		return object{"type": "array", "items": g.value(t.Elem())}
	case reflect.Map:
		return object{"type": "object", "additionalProperties": g.value(t.Elem())}
	case reflect.Struct:
		name := t.Name()
		if _, ok := g.defs[name]; !ok {
			g.defs[name] = object{} // before its fields, which may lead back
			g.defs[name] = g.table(t, nil)
		}
		return object{"$ref": "#/definitions/" + name}
	}
	panic("schema: no schema for a " + t.Kind().String())
}

func (g *generator) table(t reflect.Type, only []string) object {
	props := object{}
	for i := range t.NumField() {
		f := t.Field(i)
		k := key(f)
		if k == "" || only != nil && !slices.Contains(only, k) {
			continue
		}
		p := g.value(f.Type)
		id := t.Name() + "." + k
		g.seen[id] = true
		text, ok := descriptions[id]
		if !ok {
			g.missing = append(g.missing, id)
		}
		if v, ok := values[id]; ok {
			p["enum"] = v
		}
		// Beside a $ref, draft-07 ignores everything else.
		if ref, ok := p["$ref"]; ok {
			p = object{"allOf": []any{object{"$ref": ref}}}
		}
		p["description"] = text
		props[k] = p
	}
	return object{"type": "object", "additionalProperties": false, "properties": props}
}

// Files are the schemas by file name, and every key they describe.
func Files() (map[string][]byte, map[string]bool, error) {
	out, seen := map[string][]byte{}, map[string]bool{}
	var missing []string
	for _, f := range files {
		g := &generator{defs: object{}, seen: seen}
		s := g.table(reflect.TypeOf(f.root), f.only)
		s["$schema"] = "http://json-schema.org/draft-07/schema#"
		s["title"] = f.title
		if len(g.defs) > 0 {
			s["definitions"] = g.defs
		}
		missing = append(missing, g.missing...)
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		if err := e.Encode(s); err != nil {
			return nil, nil, err
		}
		out[f.name] = b.Bytes()
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return out, seen, fmt.Errorf("keys without a description: %s", strings.Join(slices.Compact(missing), ", "))
	}
	return out, seen, nil
}

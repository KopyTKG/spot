package schema

import (
	"reflect"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// Every key described as a command is marked as one, so that the approval of
// a setup lists it (#57); and every key marked is text.
func TestEveryCommandKeyIsMarked(t *testing.T) {
	types := map[string]reflect.Type{}
	var collect func(reflect.Type)
	collect = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map || t.Kind() == reflect.Array {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || types[t.Name()] != nil {
			return
		}
		types[t.Name()] = t
		for i := range t.NumField() {
			collect(t.Field(i).Type)
		}
	}
	collect(reflect.TypeOf(config.Config{}))
	collect(reflect.TypeOf(config.DaemonConfig{}))

	// Described with the word, and not a command themselves.
	notCommands := map[string]bool{
		"Item.preview_type": true, "Item.close": true, "Item.timeout": true, "Item.allow_leading_dash": true,
		"Config.sources": true, "AppsConfig.override": true, "SourceConfig.timeout": true, "Entry.back": true,
	}
	marked := map[string]bool{}
	for _, typ := range types {
		for i := range typ.NumField() {
			f := typ.Field(i)
			if f.Tag.Get("spot") != "command" {
				continue
			}
			id := typ.Name() + "." + key(f)
			marked[id] = true
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() != reflect.String {
				t.Errorf("%s is marked a command but is not text", id)
			}
		}
	}
	// Keys named as commands are, wherever they are text.
	names := map[string]bool{"exec": true, "terminal": true, "run": true, "state": true, "on_change": true, "preview": true, "default_run": true, "activate": true, "command": true, "notify": true}
	for _, typ := range types {
		for i := range typ.NumField() {
			f := typ.Field(i)
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if id := typ.Name() + "." + key(f); names[key(f)] && ft.Kind() == reflect.String && !marked[id] {
				t.Errorf("%s is text named as a command but not marked spot:\"command\"", id)
			}
		}
	}
	for id, text := range descriptions {
		if !strings.Contains(strings.ToLower(text), "command") || notCommands[id] {
			continue
		}
		typ, _, _ := strings.Cut(id, ".")
		if types[typ] == nil {
			continue // not a config's key
		}
		if !marked[id] {
			t.Errorf("%s is described as a command (%q) but not marked spot:\"command\"", id, text)
		}
	}
}

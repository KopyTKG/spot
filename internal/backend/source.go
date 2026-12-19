package backend

import (
	"encoding/json"
	"errors"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// Source is the mods with the backend beside them, under its name.
type Source struct {
	Backend *Backend
	Mods    config.ModSource // everyone else; may be nil
}

var errNoMods = errors.New("mods are not available here")

// ours is the item of a name that is the backend's.
func (s Source) ours(full string) (string, bool) {
	name, item, _ := strings.Cut(full, ".")
	return item, name == s.Backend.name
}

func (s Source) Get(full string) (json.RawMessage, string, error) {
	if item, ok := s.ours(full); ok {
		return s.Backend.Get(item)
	}
	if s.Mods == nil {
		return nil, "", errNoMods
	}
	return s.Mods.Get(full)
}

func (s Source) Ask(full string, args []string) (json.RawMessage, error) {
	if item, ok := s.ours(full); ok {
		return s.Backend.Ask(item, args)
	}
	if s.Mods == nil {
		return nil, errNoMods
	}
	return s.Mods.Ask(full, args)
}

func (s Source) Call(full string, args []string) error {
	if item, ok := s.ours(full); ok {
		_, err := s.Backend.Ask(item, args)
		return err
	}
	if s.Mods == nil {
		return errNoMods
	}
	return s.Mods.Call(full, args)
}

func (s Source) Parse(parser string, input []byte) (json.RawMessage, error) {
	if s.Mods == nil {
		return nil, errNoMods
	}
	return s.Mods.Parse(parser, input)
}

func (s Source) Watch(full string) (<-chan config.ModUpdate, func(), error) {
	if item, ok := s.ours(full); ok {
		out, stop := s.Backend.Watch(item)
		return out, stop, nil
	}
	w, ok := s.Mods.(config.ModWatcher)
	if !ok {
		return nil, nil, errNoMods
	}
	return w.Watch(full)
}

// Again is F5 in the dialog.
func (s Source) Again() bool { return s.Backend.Again() }

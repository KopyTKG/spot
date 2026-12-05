package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	maxIncludes     = 100 // files read for one config, of either kind
	maxIncludeDepth = 5   // item files including item files
)

// included are the files one include names: looked for in base, and wanted
// below root, links followed.
func included(root, base, pattern string) ([]string, error) {
	if !filepath.IsLocal(pattern) {
		return nil, fmt.Errorf("include %q: only files below the config's folder", pattern)
	}
	found, err := filepath.Glob(filepath.Join(base, pattern))
	if err != nil {
		return nil, fmt.Errorf("include %q: %w", pattern, err)
	}
	if len(found) == 0 && !strings.ContainsAny(pattern, "*?[") {
		return nil, fmt.Errorf("include %q: no such file", pattern)
	}
	if len(found) > maxIncludes {
		return nil, fmt.Errorf("include: more than %d files", maxIncludes)
	}
	sort.Strings(found)
	for i, f := range found {
		real, err := filepath.EvalSymlinks(f)
		if err != nil {
			return nil, fmt.Errorf("include: %w", err)
		}
		if rel, err := filepath.Rel(root, real); err != nil || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("include %s: it leads outside the config's folder", f)
		}
		found[i] = real
	}
	return found, nil
}

// readIncluded reads an included file, which may hold only the tables named,
// and keeps in c the digest of what was parsed.
func (c *Config) readIncluded(file, what string, tables ...string) (*Config, error) {
	data, err := readRegular(file)
	if err != nil {
		return nil, fmt.Errorf("include: %w", err)
	}
	c.parsed(file, data)
	var keys map[string]any
	if err := toml.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("include %s: %w", file, err)
	}
	for k := range keys {
		if !slices.ContainsFunc(tables, func(t string) bool { return strings.EqualFold(k, t) }) {
			return nil, fmt.Errorf("include %s: only %s belong in it, not %q", file, what, k)
		}
	}
	var part Config
	if err := toml.Unmarshal(data, &part); err != nil {
		return nil, fmt.Errorf("include %s: %w", file, err)
	}
	return &part, nil
}

// parsed notes the digest of what was read of file, for the check of its
// setup (#56). A file read twice with different bytes matches no digest.
func (c *Config) parsed(file string, data []byte) {
	sum := sha256.Sum256(data)
	d := hex.EncodeToString(sum[:])
	if c.Digests == nil {
		c.Digests = map[string]string{}
	}
	if old, ok := c.Digests[file]; ok && old != d {
		d = "read twice, not the same"
	}
	c.Digests[file] = d
}

// includeItems puts the items of a file where an [[items]] entry says
// include = "file". Such a file names others relative to itself; all of them
// stay below the config's folder.
func (c *Config) includeItems(path string) error {
	if !slices.ContainsFunc(c.Items, func(it Item) bool { return it.Include != "" }) {
		return nil
	}
	if path == "" {
		return errors.New("include: only a config file can include others")
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return err
	}
	read := 0
	var expand func(items []Item, base string, open []string) ([]Item, error)
	expand = func(items []Item, base string, open []string) ([]Item, error) {
		var out []Item
		for _, it := range items {
			if it.Include == "" {
				out = append(out, it)
				continue
			}
			if !reflect.DeepEqual(it, Item{Include: it.Include}) {
				return nil, fmt.Errorf("include %q: an item that includes takes no other keys", it.Include)
			}
			files, err := included(root, base, it.Include)
			if err != nil {
				return nil, err
			}
			for _, f := range files {
				name, _ := filepath.Rel(root, f)
				switch {
				case slices.Contains(open, f):
					return nil, fmt.Errorf("include %s: it includes itself", name)
				case len(open) >= maxIncludeDepth:
					return nil, fmt.Errorf("include %s: more than %d files deep", name, maxIncludeDepth)
				}
				if read++; read > maxIncludes {
					return nil, fmt.Errorf("include: more than %d files", maxIncludes)
				}
				part, err := c.readIncluded(f, "[[items]]", "items")
				if err != nil {
					return nil, err
				}
				if !slices.Contains(c.Files, f) {
					c.Files = append(c.Files, f)
				}
				more, err := expand(part.Items, filepath.Dir(f), append(slices.Clip(open), f))
				if err != nil {
					return nil, err
				}
				out = append(out, more...)
			}
		}
		return out, nil
	}
	// The folder as it was named, so that a linked config finds its parts.
	var open []string
	if real, err := filepath.EvalSymlinks(path); err == nil {
		open = []string{real}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	c.Items, err = expand(c.Items, filepath.Dir(path), open)
	return err
}

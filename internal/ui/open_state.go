package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Which headers of collapsibles are open, kept from one run to the next in
// $XDG_STATE_HOME/spot/open: "CONFIG<TAB>NAME<TAB>0|1", a line each.

func (b *builder) openFile() string {
	dir := b.envOf("XDG_STATE_HOME")
	if dir == "" {
		home := b.envOf("HOME")
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".local/state")
	}
	return filepath.Join(dir, "spot", "open")
}

func (b *builder) openKey(name string) string {
	flat := strings.NewReplacer("\t", " ", "\n", " ")
	return flat.Replace(b.cfg.Source) + "\t" + flat.Replace(name) + "\t"
}

// opened reports whether header name is to be open: as it was left, else first.
func (b *builder) opened(name string, first bool) bool {
	data, _ := os.ReadFile(b.openFile())
	key := b.openKey(name)
	for line := range strings.SplitSeq(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, key); ok {
			return v == "1"
		}
	}
	return first
}

// remember keeps what the user did with header name. Where it cannot be
// written, the header starts as the config says.
func (b *builder) remember(name string, open bool) {
	file := b.openFile()
	if file == "" {
		return
	}
	data, _ := os.ReadFile(file)
	key := b.openKey(name)
	lines := slices.DeleteFunc(strings.Split(string(data), "\n"), func(l string) bool {
		return l == "" || strings.HasPrefix(l, key)
	})
	v := "0"
	if open {
		v = "1"
	}
	lines = append(lines, key+v)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return
	}
	tmp := file + ".tmp"
	if os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600) == nil {
		_ = os.Rename(tmp, file)
	}
}

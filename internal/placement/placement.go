// Package placement is where the user has put widgets (#105): the workspaces and
// the monitor that stand in place of what a widget's config says. Like what is
// switched off, it is spot's own state and no configuration: it does not lie
// among the files a setup approves, so moving a widget blocks nothing. It takes
// plain names only, and changes nothing of what a widget runs.
package placement

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"

	"github.com/KopyTKG/spot/internal/action"
	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/disabled"
)

// Words that stand for no name.
const (
	All = "all" // as a workspace: every one; as a monitor: a widget on each
	Any = "any" // as a monitor: none named
)

// mostWorkspaces is how many one widget may be put on.
const mostWorkspaces = 100

// Place is what the user has said of one widget. What is nil is the config's.
type Place struct {
	Workspaces *[]string `json:"workspaces,omitempty"` // empty: every workspace
	Monitor    *string   `json:"monitor,omitempty"`    // "": none named; "all": one on each
}

// None reports whether the config decides everything.
func (p Place) None() bool { return p.Workspaces == nil && p.Monitor == nil }

// Apply puts what the user has said in place of what the config does.
func (p Place) Apply(c *config.Config) {
	if p.Workspaces != nil {
		c.Workspace = nil
		if len(*p.Workspaces) > 0 {
			all := make([]any, len(*p.Workspaces))
			for i, w := range *p.Workspaces {
				all[i] = w
			}
			c.Workspace = all
		}
	}
	if p.Monitor != nil {
		c.Monitor = *p.Monitor
	}
}

// String tells two placements apart.
func (p Place) String() string {
	data, _ := json.Marshal(p)
	return string(data)
}

// Workspaces reads workspaces as they are asked for: numbers and plain names,
// or "all" alone for every one. The result is in order, each once.
func Workspaces(words []string) ([]string, error) {
	if len(words) == 1 && words[0] == All {
		return []string{}, nil
	}
	if len(words) > mostWorkspaces {
		return nil, fmt.Errorf("at most %d workspaces", mostWorkspaces)
	}
	out := []string{}
	for _, w := range words {
		if w == All {
			return nil, errors.New(`"all" is every workspace: say it alone`)
		}
		if err := action.NameError(w); err != nil {
			return nil, fmt.Errorf("workspace: %w", err)
		}
		if n, err := strconv.Atoi(w); err == nil {
			if n < 1 {
				return nil, fmt.Errorf("workspace: %s is no workspace's number", w)
			}
			w = strconv.Itoa(n)
		}
		out = append(out, w)
	}
	slices.SortFunc(out, Compare)
	return slices.Compact(out), nil
}

// Compare has numbered workspaces first, by number, then the named ones.
func Compare(a, b string) int {
	x, errA := strconv.Atoi(a)
	y, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return x - y
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Monitor reads a monitor as it is asked for: its name, "all" or "any".
func Monitor(word string) (string, error) {
	if word == Any {
		return "", nil
	}
	if err := action.NameError(word); err != nil {
		return "", fmt.Errorf("monitor: %w", err)
	}
	return word, nil
}

// Path is $XDG_DATA_HOME/spot/placement.json, beside the list of what is
// switched off.
func Path() string {
	list := disabled.Path()
	if list == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(list), "placement.json")
}

func read(path string) (map[string]Place, error) {
	all := map[string]Place{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return all, err
	}
	if err := json.Unmarshal(data, &all); err != nil {
		return map[string]Place{}, fmt.Errorf("%s: %w", path, err)
	}
	return all, nil
}

// Of is what the user has said of the widget of that config. What cannot be
// read, and what is no plain name, is not taken.
func Of(cfgPath string) Place {
	all, _ := read(Path())
	p := all[disabled.Resolve(cfgPath)]
	if p.Workspaces != nil {
		words := *p.Workspaces
		if len(words) == 0 {
			words = []string{All}
		}
		if clean, err := Workspaces(words); err == nil {
			p.Workspaces = &clean
		} else {
			p.Workspaces = nil
		}
	}
	if p.Monitor != nil && *p.Monitor != "" && action.NameError(*p.Monitor) != nil {
		p.Monitor = nil
	}
	return p
}

// Set puts what change says of the widget over what was said before.
func Set(cfgPath string, change Place) error {
	return write(cfgPath, func(p Place) Place {
		if change.Workspaces != nil {
			p.Workspaces = change.Workspaces
		}
		if change.Monitor != nil {
			p.Monitor = change.Monitor
		}
		return p
	})
}

// Reset has the widget's config decide again.
func Reset(cfgPath string) error {
	return write(cfgPath, func(Place) Place { return Place{} })
}

func write(cfgPath string, change func(Place) Place) error {
	path := Path()
	if path == "" {
		return errors.New("no home directory to keep placements in")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// Read and written by one at a time, or one change undoes another.
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close() // unlocks
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	all, err := read(path)
	if err != nil {
		return err // what cannot be read is not written over
	}
	name := disabled.Resolve(cfgPath)
	if p := change(all[name]); p.None() {
		delete(all, name)
	} else {
		all[name] = p
	}
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "placement-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already after the rename
	_, err = f.Write(append(data, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

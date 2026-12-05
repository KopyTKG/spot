package approval

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Editing mode (#58, F19): for a while, the files of one setup that differ
// from its approval load and run, so that it can be worked on without a
// password after every save. Only the writer turns it on; it is believed only
// as a record of root's (F10) that names the setup, and it ends by itself.

// MaxEditing is the longest editing mode may last.
const MaxEditing = 2 * time.Hour

// maxEditRecord is the most an editing record is read of: it holds a path and
// two times.
const maxEditRecord = 8 << 10

// EditRecord is editing mode of one setup: on from Start until Until.
type EditRecord struct {
	Folder string    `json:"folder"`
	Start  time.Time `json:"start"`
	Until  time.Time `json:"until"`
}

// editPath is where editing mode of the setup in folder is recorded: beside
// its approval, named by the same digest.
func (s Store) editPath(folder string) string {
	return filepath.Join(s.Records, "setups", digest([]byte(folder))[:32]+".edit.json")
}

// Editing is when editing mode of the setup in folder ends, and whether it is
// on at now. It is on only by a record that counts as root's (F10), names this
// folder, lasts at most MaxEditing and has not ended; anything else is off.
// It is read each time it is asked: nothing keeps it past its end.
func (s Store) Editing(folder string, now time.Time) (time.Time, bool) {
	path := s.editPath(folder)
	if s.Trust.File(path) != nil {
		return time.Time{}, false
	}
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxEditRecord+1))
	if err != nil || len(b) > maxEditRecord {
		return time.Time{}, false
	}
	var r EditRecord
	if json.Unmarshal(b, &r) != nil || r.Folder != folder {
		return time.Time{}, false
	}
	switch long := r.Until.Sub(r.Start); {
	case long <= 0 || long > MaxEditing, now.Before(r.Start), !now.Before(r.Until):
		return time.Time{}, false
	}
	return r.Until, true
}

// StartEditing records editing mode of the setup in folder, from start for
// long: only the writer can, as only root can write where records are. It
// replaces one that was there.
func (s Store) StartEditing(folder string, start time.Time, long time.Duration) (*EditRecord, error) {
	if long <= 0 || long > MaxEditing {
		return nil, fmt.Errorf("editing mode lasts at most %d minutes", int(MaxEditing.Minutes()))
	}
	r := EditRecord{Folder: folder, Start: start, Until: start.Add(long)}
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return nil, err
	}
	path := s.editPath(folder)
	if err := s.folders(filepath.Dir(path)); err != nil {
		return nil, err
	}
	if err := s.write(path, b); err != nil {
		return nil, err
	}
	return &r, nil
}

// StopEditing ends editing mode of the setup in folder; it reports whether
// there was a record of it, whether or not it had ended.
func (s Store) StopEditing(folder string) (bool, error) {
	err := os.Remove(s.editPath(folder))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// EditingRecorded reports whether there is a record of editing mode of the
// setup in folder, whatever it is worth.
func (s Store) EditingRecorded(folder string) bool {
	_, err := os.Lstat(s.editPath(folder))
	return err == nil
}

// EditingText is what the writer shows before editing mode of the setup in
// folder is turned on for long, and what is typed for it is asked below.
func EditingText(folder string, long time.Duration, now time.Time) string {
	until := now.Add(long)
	return fmt.Sprintf(`Editing mode for the setup %s

For %d minutes from when you accept: until about %s.

Until then, files of this setup that differ from what you approved load and
run: its configs, what they include, their styles, setup.toml, and the programs
in its covered folders that commands name. Every dialog and menu of it says
that editing mode is on, and until when. Mods, and other setups, are checked as
always.

The limit: until then, anything running as you can change these files
unnoticed until the next approval, where it appears in the differences.

When it ends, files that changed stop loading until you approve them with
spot configs allow, which shows everything that changed since you last
approved the setup, not only since now. spot configs edit --stop ends it
sooner.
`, Line(folder), int(long.Minutes()), until.Format("15:04, 2006-01-02"))
}

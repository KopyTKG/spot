// Package approval is what stands between a mod and its first run: the record
// of what you approved, tied to a hash of every byte of it. No mod is exempt,
// your own included: your files can be changed by someone else.
package approval

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"gitlab.com/KopyTKG/spot/internal/mod"
	"gitlab.com/KopyTKG/spot/internal/modperm"
	"gitlab.com/KopyTKG/spot/internal/modsconf"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
	"gitlab.com/KopyTKG/spot/internal/scan"
)

const (
	maxProgram = 16 << 20
	maxRecord  = 64 << 20
)

// Store is where mods are and where approvals are kept.
type Store struct {
	Mods    string // folder of mods
	Records string // folder of approval records: root's
	Old     string // where records were before 0.11; they count for nothing
	Home    string // for the paths in permissions
	Config  string // spot's configuration folder
	Dir     string // spot's state folder
	Owner   int    // whose mods these are; 0 is whoever is running
	Group   int    // the user's group, read records where there are no ACLs; 0 leaves it as it is

	// Trust is whose a record must be to count (F10). The zero value, root's
	// all the way up, is the only one spot uses; the tests have their own.
	Trust rootonly.Check
}

func (s Store) owner() int {
	if s.Owner != 0 {
		return s.Owner
	}
	return os.Getuid()
}

// RecordsRoot holds every user's approvals, in a folder named by their number.
const RecordsRoot = "/var/lib/spot/approvals"

// Default is the store of this user, found through the system's user database
// and not through environment variables: a daemon started on demand inherits
// the environment of whoever called, which could point it somewhere else.
func Default() (Store, error) { return ForUser(os.Getuid()) }

// ForUser is the store of the user uid.
func ForUser(uid int) (Store, error) {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return Store{}, fmt.Errorf("who is running: %w", err)
	}
	if !filepath.IsAbs(u.HomeDir) {
		return Store{}, errors.New("this user has no home folder")
	}
	conf, state := filepath.Join(u.HomeDir, ".config", "spot"), filepath.Join(u.HomeDir, ".local", "state", "spot")
	mods, err := modsconf.Dir(conf)
	if err != nil {
		return Store{}, err
	}
	return Store{Mods: mods, Records: filepath.Join(RecordsRoot, strconv.Itoa(uid)), Old: filepath.Join(state, "approvals"), Home: u.HomeDir, Config: conf, Dir: state, Owner: uid}, nil
}

// Mod is a mod as read from disk, once: what is shown, hashed and later loaded
// are these bytes.
type Mod struct {
	Name     string
	Provider mod.Mod            // the mod itself, a parser too
	Files    map[string][]byte  // every .lua file
	Parsers  map[string]mod.Mod // that it uses, directly or through another
	Programs map[string]string  // programs of your own, by path: their digest
	All      map[string][]byte  // every file of the mod and its parsers, "name/path"
	Hash     string
}

// trusted refuses a file or folder others than you or root could change,
// checking every folder above it too (S17). A folder anyone may write is fine
// when only owners can remove things from it, as in /tmp.
func trusted(path string, owner int) error {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	for _, start := range []string{filepath.Clean(path), real} {
		for p := start; ; p = filepath.Dir(p) {
			st, err := os.Lstat(p)
			if err != nil {
				return err
			}
			sys, ok := st.Sys().(*syscall.Stat_t)
			if !ok {
				return fmt.Errorf("%s: cannot tell who owns it", p)
			}
			if sys.Uid != 0 && int(sys.Uid) != owner {
				return fmt.Errorf("%s belongs to someone else", p)
			}
			if st.Mode()&fs.ModeSymlink == 0 && st.Mode()&0o022 != 0 && st.Mode()&fs.ModeSticky == 0 {
				return fmt.Errorf("%s can be changed by others (mode %o)", p, st.Mode().Perm())
			}
			if p == filepath.Dir(p) {
				break
			}
		}
	}
	return nil
}

// Trusted refuses a file or folder others than you or root could change. One
// that is not there is no trouble.
func Trusted(path string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return trusted(path, os.Getuid())
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Read reads the installed mod name with everything it uses.
func (s Store) Read(name string) (*Mod, error) {
	if !mod.ValidName(name) {
		return nil, fmt.Errorf("%q is not a mod name", name)
	}
	dir := filepath.Join(s.Mods, name)
	every := map[string][]byte{}
	read := func(dir string) (mod.Mod, map[string][]byte, error) {
		name := filepath.Base(dir)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return mod.Mod{Name: name}, nil, mod.NoInit(name, dir)
		}
		// Every file is read once: a dialog or a script shipped beside the
		// code is approved with it, and the code is these same bytes.
		all, err := mod.All(dir)
		if err != nil {
			return mod.Mod{Name: name}, nil, fmt.Errorf("mod %s: %w", name, err)
		}
		for _, rel := range append([]string{"."}, keys(all)...) {
			if err := trusted(filepath.Join(dir, rel), s.owner()); err != nil {
				return mod.Mod{Name: name}, nil, fmt.Errorf("mod %s: %w", name, err)
			}
		}
		m, files, err := mod.FromAll(dir, all)
		if err != nil {
			return m, nil, err
		}
		for rel, b := range all {
			every[m.Name+"/"+rel] = b
		}
		return m, files, nil
	}
	m, files, err := read(dir)
	if err != nil {
		return nil, err
	}
	out := &Mod{Name: name, Provider: m, Files: files, Parsers: map[string]mod.Mod{}, Programs: map[string]string{}, All: every}
	var use func(m mod.Mod, chain []string) error
	use = func(m mod.Mod, chain []string) error {
		for _, u := range m.Manifest.Uses {
			if slices.Contains(chain, u) {
				return fmt.Errorf("uses goes in a circle: %s", strings.Join(append(chain, u), " -> "))
			}
			if len(chain) >= mod.MaxDepth {
				return fmt.Errorf("uses is more than %d deep", mod.MaxDepth)
			}
			p, ok := out.Parsers[u]
			if !ok {
				var err error
				if p, _, err = read(filepath.Join(s.Mods, u)); err != nil {
					return fmt.Errorf("%s uses %s: %w", m.Name, u, err)
				}
				if p.Manifest.Type != "parser" {
					return fmt.Errorf("%s uses %s, which is not a parser", m.Name, u)
				}
				out.Parsers[u] = p
			}
			if err := use(p, append(chain, u)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := use(m, []string{name}); err != nil {
		return nil, err
	}
	// Programs of your own are part of what is approved (S10).
	if perms := m.Manifest.Permissions; perms != nil {
		for run := range perms.Run {
			if !strings.ContainsRune(run, '/') {
				continue
			}
			path, err := modperm.Expand(run, modperm.Vars(s.Getenv))
			if err != nil {
				return nil, fmt.Errorf("mod %s: run %w", name, err)
			}
			b, err := program(path)
			if err != nil {
				return nil, fmt.Errorf("mod %s: run %q: %w", name, run, err)
			}
			out.Programs[path] = digest(b)
		}
	}
	out.Hash = out.hash()
	return out, nil
}

// Getenv is what paths in permissions mean, and where permitted variables come
// from. The folders are those of the user, not what the environment of whoever
// started us says; other variables are ours.
func (s Store) Getenv(name string) string {
	switch name {
	case "HOME":
		return s.Home
	case "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME":
		return "" // the usual places under HOME
	case "XDG_RUNTIME_DIR":
		return "/run/user/" + strconv.Itoa(s.owner())
	}
	return os.Getenv(name)
}

func program(path string) ([]byte, error) { return mod.ReadProgram(path, maxProgram) }

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// hash covers every file of the mod and of the parsers it uses, whether each
// has a mod.toml, and its own programs. Every part is written with its length,
// so that no content can pass for the next part's name.
func (m *Mod) hash() string {
	h := sha256.New()
	part := func(fields ...string) {
		for _, f := range fields {
			fmt.Fprintf(h, "%d:%s", len(f), f)
		}
		h.Write([]byte{'\n'})
	}
	one := func(name string, x mod.Mod, files map[string][]byte) {
		if x.Raw == nil {
			part("no-manifest", name)
		} else {
			part("manifest", name, strconv.Itoa(len(x.Raw)), digest(x.Raw))
		}
		for _, f := range keys(files) {
			part("file", name, f, strconv.Itoa(len(files[f])), digest(files[f]))
		}
	}
	one(m.Name, m.Provider, m.Files)
	for _, n := range keys(m.Parsers) {
		one(n, m.Parsers[n], map[string][]byte{"init.lua": m.Parsers[n].Source})
	}
	for _, f := range keys(m.All) {
		part("any", f, strconv.Itoa(len(m.All[f])), digest(m.All[f]))
	}
	for _, p := range keys(m.Programs) {
		part("program", p, m.Programs[p])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Texts is every file as approved, for showing and comparing: "name/file". Code,
// dialogs and scripts are always given in full, whatever bytes they hold: one
// stray byte must not hide the rest. Other files that are not text are named by
// their size and digest.
func (m *Mod) Texts() map[string]string { return texts(m.All) }

// texts is files as text, as Mod.Texts describes.
func texts(files map[string][]byte) map[string]string {
	out := map[string]string{}
	for name, b := range files {
		odd := !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0
		ext := filepath.Ext(name)
		switch {
		case !odd:
			out[name] = string(b)
		case ext == ".lua" || ext == ".toml" || bytes.HasPrefix(b, []byte("#!")):
			// A byte that is no text becomes U+FFFD, as it would in the record;
			// the digest tells apart what then looks the same.
			out[name] = string([]rune(string(b))) + fmt.Sprintf("\n(has bytes that are not text: sha256 %s)", digest(b))
		default:
			out[name] = fmt.Sprintf("(not text: %d bytes, sha256 %s)", len(b), digest(b))
		}
	}
	return out
}

// Outside are the files of the mod's folder that run outside the sandbox.
func (m *Mod) Outside() []scan.Outside {
	own := map[string][]byte{}
	for name, b := range m.All {
		if rest, ok := strings.CutPrefix(name, m.Name+"/"); ok {
			own[rest] = b
		}
	}
	return scan.Beside(own)
}

// Refused is the code that breaks the strict form: such a mod cannot be
// approved.
func (m *Mod) Refused() []string {
	var out []string
	check := func(name string, r scan.Report) {
		for _, n := range r.Refused {
			out = append(out, name+"/"+n.Where()+"  "+n.What)
		}
	}
	check(m.Name, scan.Mod(m.Files, m.Provider.Manifest.Permissions))
	for _, n := range keys(m.Parsers) {
		check(n, scan.Mod(map[string][]byte{"init.lua": m.Parsers[n].Source}, nil))
	}
	return out
}

// Grantable is why the mod's permissions could never be granted, nil when
// they can: what spot refuses to load (a write that reaches its own folders,
// a path under /dev or /proc), said before any word is typed rather than
// after it is approved and never loads (#36). The paths are as s says them,
// and as getenv does where it differs (the daemon's own environment); sockets
// are spot's, where one is known.
func (s Store) Grantable(m *Mod, getenv func(string) string, sockets []string) error {
	grants, err := modperm.Resolve(m.Provider.Manifest.Permissions, s.Getenv)
	if err != nil {
		return err
	}
	vars := []map[string]string{grants.Vars}
	if getenv != nil {
		vars = append(vars, modperm.Vars(getenv))
	}
	return grants.Policy("/nonexistent").Check(modperm.Protected(sockets, vars...))
}

// Record is one approval.
type Record struct {
	Name        string            `json:"name"`
	Folder      string            `json:"folder,omitempty"` // where it was read
	Hash        string            `json:"hash"`
	Approved    time.Time         `json:"approved"`
	Permissions *mod.Permissions  `json:"permissions,omitempty"`
	Files       map[string]string `json:"files"`
}

func (s Store) recordPath(name string) string { return filepath.Join(s.Records, name+".json") }

// Record is the approval of name, nil when there is none.
func (s Store) Record(name string) (*Record, error) {
	if !mod.RecordName(name) {
		return nil, fmt.Errorf("%q is not a mod name", name)
	}
	path := s.recordPath(name)
	switch err := s.Trust.File(path); {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("the approval of %s is not to be trusted: %w", name, err)
	}
	if err := s.private(path); err != nil {
		return nil, fmt.Errorf("the approval of %s does not count, as others can read it: %w; approve it again to fix that", name, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Record
	if len(b) > maxRecord || json.Unmarshal(b, &r) != nil || r.Name != name {
		return nil, fmt.Errorf("the approval of %s is damaged: approve it again", name)
	}
	return &r, nil
}

// Approve records m as approved: exactly these bytes. Only the writer can, as
// only root can write where records are.
func (s Store) Approve(m *Mod) error {
	r := Record{Name: m.Name, Folder: filepath.Join(s.Mods, m.Name), Hash: m.Hash, Approved: time.Now(), Permissions: m.Provider.Manifest.Permissions, Files: m.Texts()}
	b, err := json.MarshalIndent(r, "", " ")
	if err != nil {
		return err
	}
	if len(b) > maxRecord {
		return errors.New("the mod is too large to keep a record of")
	}
	if err := s.folders(s.Records); err != nil {
		return err
	}
	return s.write(s.recordPath(m.Name), b)
}

// folders makes the user's folder of records, and dir inside it, as they should
// be: everyone may reach the folder of all; only its user may read their own (#66).
func (s Store) folders(dir string) error {
	if err := os.MkdirAll(filepath.Dir(s.Records), 0o755); err != nil {
		return err
	}
	for _, d := range []string{s.Records, dir} {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if err := s.own(d, true); err != nil {
			return err
		}
	}
	return nil
}

// write puts b at path whole or not at all, and says at once if it will not
// count.
func (s Store) write(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = s.own(f.Name(), false)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
		return err
	}
	// Written, and no use unless it counts: say so now rather than later.
	if err := s.Trust.File(path); err != nil {
		return fmt.Errorf("the record was written but will not count: %w", err)
	}
	if err := s.private(path); err != nil {
		return fmt.Errorf("the record was written but will not count: %w", err)
	}
	return nil
}

// Usable reports why a record written now would not count or could not be read:
// asked before anyone is made to type anything. Folders not there yet are made
// as they should be.
func (s Store) Usable() error {
	all := filepath.Dir(s.Records)
	for _, dir := range []string{filepath.Dir(all), all, s.Records} {
		st, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		switch {
		case !st.IsDir():
			return fmt.Errorf("%s is not a folder", dir)
		case !ok || int(sys.Uid) != s.Trust.Owner:
			return fmt.Errorf("%s is not root's, so no record in it would count: sudo chown root %s", dir, dir)
		case st.Mode()&0o022 != 0:
			return fmt.Errorf("%s can be changed by others, so no record in it would count: sudo chmod go-w %s", dir, dir)
		case dir != s.Records && st.Mode()&0o005 != 0o005:
			// The user's own folder is given its mode when written to.
			return fmt.Errorf("%s is closed to you, so spot could not read a record in it: sudo chmod 755 %s", dir, dir)
		}
	}
	// Where there are no ACLs, the user's group must be theirs alone: said
	// now, not after the words are typed.
	if s.Group != 0 {
		probe := s.Records
		for !exists(probe) && probe != filepath.Dir(probe) {
			probe = filepath.Dir(probe)
		}
		if !hasACLs(probe) {
			if others := groupOthers(s.Group, s.owner()); len(others) > 0 {
				return fmt.Errorf("%s has no ACLs, and your group %d is shared with %s: no record written there would count. "+
					"Keep /var/lib/spot on a filesystem with ACLs, or give yourself a group of your own", probe, s.Group, strings.Join(others, ", "))
			}
		}
	}
	return nil
}

// Recorded reports whether there is a record of name, whatever it is worth.
func (s Store) Recorded(name string) bool {
	_, err := os.Lstat(s.recordPath(name))
	return mod.RecordName(name) && err == nil
}

// ApprovedBefore reports whether name was approved the way it was before 0.11,
// in your home, and not since: that approval counts for nothing now.
func (s Store) ApprovedBefore(name string) bool {
	if s.Old == "" || !mod.ValidName(name) || s.Recorded(name) {
		return false
	}
	_, err := os.Lstat(filepath.Join(s.Old, name+".json"))
	return err == nil
}

// Revoke removes the approval of name; it reports whether there was one.
func (s Store) Revoke(name string) (bool, error) {
	if !mod.RecordName(name) {
		return false, fmt.Errorf("%q is not a mod name", name)
	}
	err := os.Remove(s.recordPath(name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// State of a mod against its approval.
type State int

const (
	NotApproved State = iota
	Changed           // approved once, different now
	Approved
)

// State reads name and compares it with its approval. This is what anything that
// starts a mod must ask, and then load the returned bytes and no others.
func (s Store) State(name string) (State, *Mod, *Record, error) {
	m, err := s.Read(name)
	if err != nil {
		return NotApproved, nil, nil, err
	}
	r, err := s.Record(name)
	switch {
	case err != nil:
		return NotApproved, m, nil, err
	case r == nil:
		return NotApproved, m, nil, nil
	case r.Hash != m.Hash:
		return Changed, m, r, nil
	}
	return Approved, m, r, nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

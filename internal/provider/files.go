package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/modperm"
)

// The kernel already confines the host. These checks add what it cannot: no
// hard links, no pipes or devices, nothing of a process, and errors that say
// what was refused.

const (
	maxFile    = 8 << 20
	maxWritten = 64 << 20 // per hour
)

var errRefused = errors.New("no permission")

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

var ofProcess = regexp.MustCompile(`^/proc/(self|thread-self|[0-9]+)(/|$)`)

// real is where asked leads, if the mod may have it: under one of dirs both as
// asked and after every link.
func (r *Runtime) real(asked string, dirs []string) (string, error) {
	p, err := modperm.Expand(asked, r.grants.Vars)
	if err != nil {
		return "", err
	}
	// The named exceptions lead into the host's own process folder.
	own := p == "/proc/mounts" || within(p, "/proc/net")
	if within(p, "/dev") || ofProcess.MatchString(p) {
		return "", errRefused
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		// Reaching outside the grants is refused and recorded, also for what
		// is not there; "not found" is only said of what the mod may read.
		if !slices.ContainsFunc(dirs, func(d string) bool { return within(p, d) }) {
			return "", errRefused
		}
		return "", err
	}
	if within(real, "/dev") || ofProcess.MatchString(real) && !own {
		return "", errRefused
	}
	for _, d := range dirs {
		rd, err := filepath.EvalSymlinks(d)
		if err != nil {
			continue
		}
		if within(real, rd) {
			return real, nil
		}
		// Entries of a /sys class folder are links to devices elsewhere.
		if within(rd, "/sys") && within(p, d) && within(real, "/sys") {
			return real, nil
		}
	}
	return "", errRefused
}

// open opens a resolved path without following anything, so that a link swapped
// in since the check makes it fail.
func open(real string, flags int) (*os.File, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, real, &unix.OpenHow{Flags: uint64(flags | unix.O_CLOEXEC), Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), real), nil
}

// linkedElsewhere reports a file that has another name somewhere: it may be a
// file outside the grants. Files of the system that we cannot write are fine.
func linkedElsewhere(st *unix.Stat_t) bool {
	return st.Nlink > 1 && (st.Uid != 0 || st.Mode&0o022 != 0 || os.Getuid() == 0)
}

func (r *Runtime) readFile(asked string) ([]byte, error) {
	real, err := r.real(asked, r.grants.Read)
	if err != nil {
		return nil, err
	}
	f, err := open(real, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return nil, err
	}
	switch {
	case st.Mode&unix.S_IFMT != unix.S_IFREG:
		return nil, errors.New("not a plain file")
	case linkedElsewhere(&st):
		return nil, errors.New("the file has more than one name")
	}
	// Files under /proc say they are empty: the limit is on what is read.
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err == nil && len(b) > maxFile {
		err = fmt.Errorf("larger than %d bytes", maxFile)
	}
	return b, err
}

// writeFile puts a new file in place of the old one, never truncating first.
func (r *Runtime) writeFile(asked string, data []byte) error {
	p, err := modperm.Expand(asked, r.grants.Vars)
	if err != nil {
		return err
	}
	dir, name := filepath.Split(p)
	real, err := r.real(dir, r.grants.Write)
	if err != nil {
		return err
	}
	if within(real, "/proc") || within(real, "/sys") || name == "" || name == "." || name == ".." {
		return errRefused
	}
	if len(data) > maxFile {
		return fmt.Errorf("larger than %d bytes", maxFile)
	}
	// A mod must not be able to fill the disk by writing in a loop.
	if time.Since(r.since) > time.Hour {
		r.written, r.since = 0, time.Now()
	}
	if r.written+len(data) > maxWritten {
		return fmt.Errorf("more than %d MB written within an hour", maxWritten>>20)
	}
	r.written += len(data)
	d, err := open(real, unix.O_PATH|unix.O_DIRECTORY)
	if err != nil {
		return err
	}
	defer d.Close()
	dfd := int(d.Fd())
	mode := uint32(0o600)
	var st unix.Stat_t
	switch err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); {
	case errors.Is(err, unix.ENOENT):
	case err != nil:
		return err
	case st.Mode&unix.S_IFMT != unix.S_IFREG:
		return errors.New("what is there is not a plain file")
	case st.Nlink > 1:
		return errors.New("the file has more than one name")
	default:
		mode = st.Mode & 0o777
	}
	tmp := fmt.Sprintf(".%s.spot-%d", name, r.next())
	fd, err := unix.Openat(dfd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, mode)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), tmp)
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = unix.Renameat(dfd, tmp, dfd, name)
	}
	if err != nil {
		_ = unix.Unlinkat(dfd, tmp, 0)
	}
	return err
}

func (r *Runtime) listDir(asked string) ([]string, error) {
	real, err := r.real(asked, r.grants.Read)
	if err != nil {
		return nil, err
	}
	f, err := open(real, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(10_001)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > 10_000 {
		return nil, errors.New("more than 10000 entries")
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names, nil
}

// kindOf is "file", "dir" or "" for nothing there. The kernel lets anyone ask,
// so the permission is checked here.
func (r *Runtime) kindOf(asked string) (string, error) {
	real, err := r.real(asked, r.grants.Read)
	if errors.Is(err, fs.ErrNotExist) {
		p, perr := modperm.Expand(asked, r.grants.Vars)
		if perr != nil {
			return "", perr
		}
		if _, perr = r.real(filepath.Dir(p), r.grants.Read); perr != nil {
			return "", errRefused
		}
		return "", nil
	}
	if err != nil {
		return "", err
	}
	st, err := os.Lstat(real)
	if err != nil {
		return "", nil
	}
	if st.IsDir() {
		return "dir", nil
	}
	return "file", nil
}

// Counting and removing are bounded: a folder of millions of files must not
// hold the host past its call's time.
const (
	maxCounted = 2_000_000 // entries spot.size looks at
	maxRemoved = 1_000_000 // entries spot.remove takes away
	maxDepth   = 256       // folders within folders spot.remove goes into
	maxEntries = 10_000    // the biggest entries of a folder spot.size returns
)

// sized is one direct entry of a folder spot.size counted.
type sized struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Dir   bool   `json:"dir"`
}

// usage is what spot.size returns.
type usage struct {
	Bytes   int64   `json:"bytes"`
	Entries []sized `json:"entries"`
	// Left are the smaller entries left out past maxEntries.
	Left int `json:"left"`
	// Unreadable are the folders it could not look into (another user's, or
	// on another filesystem): what is in them is not counted.
	Unreadable int `json:"unreadable"`
}

// sizeOf counts a folder the mod may size as du does: the space each file
// takes on disk, a file of several names once, without going into another
// filesystem, never reading what a file holds. Only names and sizes.
func (r *Runtime) sizeOf(ctx context.Context, asked string) (usage, error) {
	real, err := r.real(asked, r.grants.Size)
	if err != nil {
		return usage{}, err
	}
	root, err := open(real, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		if errors.Is(err, unix.ENOTDIR) {
			return usage{}, errors.New("not a folder")
		}
		return usage{}, err
	}
	defer root.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(root.Fd()), &st); err != nil {
		return usage{}, err
	}
	c := counter{ctx: ctx, dev: st.Dev, root: int(root.Fd()), seen: map[[2]uint64]bool{}}
	u := usage{Bytes: st.Blocks * 512}
	top, err := c.read(root)
	if err != nil {
		return usage{}, err
	}
	for _, e := range top {
		b := e.bytes
		if e.walk {
			n, err := c.folder(e.name)
			if err != nil {
				return usage{}, err
			}
			b += n
		}
		u.Bytes += b
		u.Entries = append(u.Entries, sized{Name: e.name, Bytes: b, Dir: e.dir})
	}
	sort.SliceStable(u.Entries, func(i, j int) bool { return u.Entries[i].Bytes > u.Entries[j].Bytes })
	if len(u.Entries) > maxEntries {
		u.Left = len(u.Entries) - maxEntries
		u.Entries = u.Entries[:maxEntries]
	}
	u.Unreadable = c.unreadable
	if u.Entries == nil {
		u.Entries = []sized{}
	}
	return u, nil
}

type counter struct {
	ctx        context.Context
	dev        uint64
	root       int
	seen       map[[2]uint64]bool
	n          int
	unreadable int
}

type entry struct {
	name  string // relative to the folder counted
	bytes int64
	dir   bool // a folder
	walk  bool // of the same filesystem, to go into
}

// read is a folder's entries with their own sizes: what is in a folder is
// counted when it is gone into.
func (c *counter) read(f *os.File) ([]entry, error) {
	dfd := int(f.Fd())
	var out []entry
	for {
		names, err := f.Readdirnames(1024)
		for _, name := range names {
			if c.n++; c.n > maxCounted {
				return nil, fmt.Errorf("more than %d files", maxCounted)
			}
			if c.n%1024 == 0 && c.ctx.Err() != nil {
				return nil, errors.New("took too long")
			}
			var st unix.Stat_t
			if unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
				continue // gone since it was listed
			}
			e := entry{name: name}
			id := [2]uint64{st.Dev, st.Ino}
			switch {
			case st.Mode&unix.S_IFMT == unix.S_IFDIR:
				e.dir = true
				if st.Dev == c.dev {
					e.bytes = st.Blocks * 512
					e.walk = true
				} else {
					c.unreadable++ // a filesystem mounted here: not counted, as du -x
				}
			case st.Nlink > 1 && c.seen[id]:
			default:
				if st.Nlink > 1 {
					c.seen[id] = true
				}
				e.bytes = st.Blocks * 512
			}
			out = append(out, e)
		}
		if errors.Is(err, io.EOF) || err == nil && len(names) == 0 {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// folder is the size of what is in a folder below the root, by its path from
// there: opened beneath the root without following a link or leaving the
// filesystem, so one swapped in since it was listed is not gone into. One
// folder is open at a time.
func (c *counter) folder(rel string) (int64, error) {
	var total int64
	todo := []string{rel}
	for len(todo) > 0 {
		dir := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		fd, err := unix.Openat2(c.root, dir, &unix.OpenHow{
			Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC,
			Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV | unix.RESOLVE_NO_MAGICLINKS,
		})
		if err != nil {
			c.unreadable++
			continue
		}
		f := os.NewFile(uintptr(fd), dir)
		entries, err := c.read(f)
		f.Close()
		if err != nil {
			return 0, err
		}
		for _, e := range entries {
			total += e.bytes
			if e.walk {
				todo = append(todo, dir+"/"+e.name)
			}
		}
	}
	return total, nil
}

// remove takes away a file, a link (not what it leads to) or a folder with
// all that is in it, in a folder the mod may write; never a granted folder
// itself or one holding one, never across a mount (another filesystem, or a
// bind mount of the same one, which would reach what no grant names). Nothing
// there is no error: it reports whether something was removed.
func (r *Runtime) remove(ctx context.Context, asked string) (bool, error) {
	p, err := modperm.Expand(asked, r.grants.Vars)
	if err != nil {
		return false, err
	}
	p = filepath.Clean(p)
	dir, name := filepath.Split(p)
	real, err := r.real(dir, r.grants.Write)
	if err != nil {
		return false, err
	}
	if within(real, "/proc") || within(real, "/sys") || name == "" || name == "." || name == ".." {
		return false, errRefused
	}
	target := filepath.Join(real, name)
	for _, g := range slices.Concat(r.grants.Write, r.grants.Read, r.grants.Size) {
		// A granted folder is held by what it is when the host starts: one
		// made again in its place is another, not granted.
		if rg, err := filepath.EvalSymlinks(g); err == nil && within(rg, target) || within(filepath.Clean(g), p) {
			return false, errRefused
		}
	}
	d, err := open(real, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return false, err
	}
	defer d.Close()
	rm := remover{ctx: ctx}
	err = rm.at(int(d.Fd()), name, 0)
	if errors.Is(err, unix.ENOENT) && rm.n == 0 {
		return false, nil
	}
	return rm.n > 0, err
}

type remover struct {
	ctx     context.Context
	n       int // entries removed
	visited int // entries looked at
}

// beneath opens a folder of the folder dfd without following a link or
// crossing a mount: a mount point, of any filesystem, is EXDEV.
func beneath(dfd int, name string) (*os.File, error) {
	fd, err := unix.Openat2(dfd, name, &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV | unix.RESOLVE_NO_MAGICLINKS,
	})
	if errors.Is(err, unix.EXDEV) {
		return nil, errors.New("a mount is inside: nothing of it is removed")
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

// at removes the entry name of the folder dfd: a folder with all in it.
func (rm *remover) at(dfd int, name string, depth int) error {
	var st unix.Stat_t
	if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		// A file that is a mount point is EBUSY: the kernel refuses it.
		if err := unix.Unlinkat(dfd, name, 0); err != nil {
			return err
		}
		rm.n++
		return nil
	}
	if depth > maxDepth {
		return fmt.Errorf("folders more than %d deep", maxDepth)
	}
	f, err := beneath(dfd, name)
	if err != nil {
		return err
	}
	defer f.Close()
	fd := int(f.Fd())
	for {
		names, rerr := f.Readdirnames(1024)
		for _, n := range names {
			if rm.visited++; rm.visited > maxRemoved {
				return fmt.Errorf("more than %d files", maxRemoved)
			}
			if rm.visited%1024 == 0 && rm.ctx.Err() != nil {
				return errors.New("took too long")
			}
			if err := rm.at(fd, n, depth+1); err != nil && !errors.Is(err, unix.ENOENT) {
				return err
			}
		}
		if errors.Is(rerr, io.EOF) || rerr == nil && len(names) == 0 {
			break
		}
		if rerr != nil {
			return rerr
		}
		// Names taken away shift what is left: read from the start again.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	if err := unix.Unlinkat(dfd, name, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	rm.n++
	return nil
}

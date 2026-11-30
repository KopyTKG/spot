package launcher

// Open with: with [apps] rank = "mime" and a $SPOT_TARGET, the list is ordered
// by what the applications say they can open: the current default first, then
// those for the type (or one it is a kind of), then the rest.

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// MimeVar and MimeDefaultVar carry what was found out about the target; the
// actions of a config have them too.
const (
	TargetVar      = targetVar
	MimeVar        = "SPOT_MIME"
	MimeDefaultVar = "SPOT_MIME_DEFAULT" // a desktop file name, as xdg-mime says it
)

// TypeWithoutLooking is the type of a target that needs no look inside: a URL's
// scheme, or a folder. path is what to ask about when it does.
func TypeWithoutLooking(raw, dir string) (mime, path string) {
	t := newTarget(raw, dir)
	switch {
	case t.empty():
		return "", ""
	case t.path == t.uri && isURL(t.uri):
		scheme, _, _ := strings.Cut(t.uri, ":")
		return "x-scheme-handler/" + strings.ToLower(scheme), ""
	}
	if st, err := os.Stat(t.path); err == nil && st.IsDir() {
		return "inode/directory", ""
	}
	return "", t.path
}

// mimeTables reads name pairs ("a b" per line) of the shared MIME database.
func mimeTables(file string, dirs []string) map[string][]string {
	out := map[string][]string{}
	for _, d := range dirs {
		f, err := os.Open(filepath.Join(d, "mime", file))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if a, b, ok := strings.Cut(strings.TrimSpace(sc.Text()), " "); ok && !slices.Contains(out[a], b) {
				out[a] = append(out[a], b)
			}
		}
		f.Close()
	}
	return out
}

func dataDirs(env func(string) string, home string) []string {
	user := env("XDG_DATA_HOME")
	if user == "" {
		user = filepath.Join(home, ".local/share")
	}
	system := env("XDG_DATA_DIRS")
	if system == "" {
		system = "/usr/local/share:/usr/share"
	}
	return append([]string{user}, strings.Split(system, ":")...)
}

// kinds are the types a file of type mime can also be treated as, itself at
// distance 0.
func kinds(mime string, subclasses map[string][]string) map[string]int {
	out := map[string]int{mime: 0}
	queue := []string{mime}
	furthest := 0
	for len(queue) > 0 {
		m := queue[0]
		queue = queue[1:]
		for _, p := range subclasses[m] {
			if _, seen := out[p]; !seen {
				out[p] = out[m] + 1
				furthest = max(furthest, out[p])
				queue = append(queue, p)
			}
		}
	}
	// Every text is plain text, listed or not: the last resort.
	if _, ok := out["text/plain"]; !ok && strings.HasPrefix(mime, "text/") {
		out["text/plain"] = furthest + 1
	}
	return out
}

// opener is what ranking needs to know of a target.
type opener struct {
	mime    string
	def     string         // desktop id of the default
	kinds   map[string]int // the type and those it is a kind of
	aliases map[string][]string
}

func newOpener(env func(string) string, home string) *opener {
	mime := env(MimeVar)
	if mime == "" || env(targetVar) == "" {
		return nil
	}
	dirs := dataDirs(env, home)
	o := &opener{mime: mime, aliases: mimeTables("aliases", dirs)}
	if to := o.aliases[mime]; len(to) > 0 {
		o.mime = to[0]
	}
	o.kinds = kinds(o.mime, mimeTables("subclasses", dirs))
	o.setDefault(env(MimeDefaultVar))
	return o
}

func (o *opener) setDefault(file string) {
	o.def = strings.TrimSuffix(strings.TrimSpace(file), ".desktop")
}

// distance is how closely e is meant for the type: 0 for the type itself, more
// for what it is a kind of, -1 for not at all.
func (o *opener) distance(e *AppEntry) int {
	best := -1
	for _, m := range e.MimeTypes {
		if to := o.aliases[m]; len(to) > 0 {
			m = to[0]
		}
		if d, ok := o.kinds[m]; ok && (best < 0 || d < best) {
			best = d
		}
	}
	return best
}

// mimeKey is how a launch for a type is remembered, beside the app's own.
func mimeKey(mime, id string) string { return mime + "\t" + id }

// groups puts apps (already in their usual order) into default, those for the
// type, and the rest.
func (o *opener) groups(apps []*AppEntry, frec *frecencyStore, now time.Time) (def, fit, rest []*AppEntry) {
	type hit struct {
		e    *AppEntry
		used float64
		d    int
	}
	var hits []hit
	for _, e := range apps {
		d, used := o.distance(e), frec.score(mimeKey(o.mime, e.ID), now)
		switch {
		case e.ID == o.def:
			def = append(def, e)
		case d >= 0 || used > 0: // picked for this type before counts too
			if d < 0 {
				d = 1 << 20
			}
			hits = append(hits, hit{e, used, d})
		default:
			rest = append(rest, e)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].used != hits[j].used {
			return hits[i].used > hits[j].used
		}
		return hits[i].d < hits[j].d
	})
	for _, h := range hits {
		fit = append(fit, h.e)
	}
	return def, fit, rest
}

// headingMark begins the line of a heading in the list: an invisible character
// no name starts with.
const headingMark = "⁣"

// IsHeading reports whether a list line is a heading: nothing to pick.
func IsHeading(line string) bool { return strings.HasPrefix(line, headingMark) }

// Heading is the text of a heading line.
func Heading(line string) string { return strings.TrimPrefix(line, headingMark) }

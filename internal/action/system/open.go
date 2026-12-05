package system

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/sandbox"
)

// open: a page in the browser, of a host listed in [permissions.open]. The
// request gives the host and the path apart; spot builds the URL, parses it
// again and opens it only if its host is exactly the one listed and its
// scheme https or http. A host is of any case, and taken in small letters,
// in the URL and when it is matched with the list; a port is 1 to 65535.
// Through xdg-open, the URL its one argument. A URL can carry data out in its
// path and query: dangerous, said at approval.
func init() {
	action.Register(action.Spec{
		Do: "open.url", Kind: "open", Target: "host", Params: []action.Param{
			{Name: "host", Type: action.Name, About: "the host, as listed in [permissions.open]: a name, and a :port"},
			{Name: "path", Type: action.Text, Optional: true, About: `from the "/" after the host on: path, ?query and #fragment, percent-encoded`},
			{Name: "scheme", Type: action.Choice, Choices: []string{"https", "http"}, Optional: true, About: "https unless said"},
		},
		Dangerous:  "opens pages of this host in your browser: a URL can carry data out",
		About:      "open a page of a listed host in your browser",
		FoldTarget: true,
		Static:     func(v map[string]any) error { return validHost(v["host"].(string)) },
	}, func(_ context.Context, c action.Checked) (any, error) {
		path, _ := c.Values["path"].(string)
		scheme, _ := c.Values["scheme"].(string)
		u, err := pageURL(scheme, c.Values["host"].(string), path)
		if err != nil {
			return nil, err
		}
		folders, err := writable(c.Asker)
		if err != nil {
			return nil, fmt.Errorf("open: %w", err)
		}
		if err := desktopNotReached(folders); err != nil {
			return nil, fmt.Errorf("open: %w", err)
		}
		return nil, start(xdgOpen, "xdg-utils", u)
	})
}

// hostName is a host as a URL names it: labels of letters, digits and -,
// and a port. No user, no brackets, nothing a browser would read as more.
var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*(:[0-9]{1,5})?$`)

// validHost is whether host is a host name, and its port, if any, one there
// can be: 1 to 65535.
func validHost(host string) error {
	if !hostName.MatchString(host) {
		return fmt.Errorf("%q is not a host name", host)
	}
	if _, port, ok := strings.Cut(host, ":"); ok {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%q: a port is from 1 to 65535", host)
		}
	}
	return nil
}

// urlRune is what a path may hold: what RFC 3986 lets stand in a URL, and %
// for the rest.
func urlRune(r rune) bool {
	return r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
		strings.ContainsRune("-._~:/?#[]@!$&'()*+,;=%", r))
}

// pageURL is the URL of path on host, or why there is none.
func pageURL(scheme, host, path string) (string, error) {
	if scheme == "" {
		scheme = "https"
	}
	if scheme != "https" && scheme != "http" {
		return "", errors.New("open: only https and http")
	}
	host = strings.ToLower(host)
	if err := validHost(host); err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	if path == "" {
		path = "/"
	}
	if path[0] != '/' || strings.HasPrefix(path, "//") || strings.ContainsFunc(path, func(r rune) bool { return !urlRune(r) }) {
		return "", errors.New(`open: a path starts with one "/" and holds only what a URL may, the rest percent-encoded`)
	}
	u, err := url.Parse(scheme + "://" + host + path)
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	// What the browser will read, read again: the same scheme and host,
	// nobody's name before it.
	s := u.String()
	again, err := url.Parse(s)
	if err != nil || again.Scheme != scheme || again.Host != host || again.User != nil || again.Opaque != "" {
		return "", errors.New("open: the URL would not be of the listed host")
	}
	return s, nil
}

// start starts a program that stays as long as it likes, out of spot's
// session, and does not wait for it. It runs in /, where no word of a command
// names a file a mod may have put there; and xdg-terminal-exec without its
// cache, a file in ~/.cache that holds a whole command line. Both are scripts
// that find their helpers, the browser and the terminal by name: on a PATH of
// system folders only, never the user's (sandbox.SystemPATH).
func start(name, pkg string, args ...string) error {
	c := command(context.Background(), name, args...)
	c.Dir = "/"
	c.Env = sandbox.SystemEnv(append(os.Environ(), "XTE_CACHE_ENABLED=false"))
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return fmt.Errorf("%s: %w", name, notInstalled(err, name, pkg))
	}
	go c.Wait() // reaped: the daemon outlives it
	return nil
}

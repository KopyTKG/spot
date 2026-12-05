package approval

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/mod"
)

// RootCommand is a root command (#37) as the review shows it: in full, word for
// word, below it what each hole may be, and whether what it prints is handed
// to the mod (#67). Lines after the first are begun with indent.
//
//	delete, run as root:
//	    /usr/bin/ufw delete allow {port}/{proto}
//	    {port}: a port, 1 to 65535
//	    {proto}: one of tcp, udp
func RootCommand(r mod.Root, indent string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s, run as root:\n%s%s", r.Name, indent, strings.Join(r.Command, " "))
	for _, h := range r.Holes {
		fmt.Fprintf(&b, "\n%s{%s}: %s", indent, h.Name, HoleType(h))
	}
	if r.Output {
		fmt.Fprintf(&b, "\n%sITS OUTPUT IS HANDED TO THE MOD: what it prints, text, at most 1 MiB", indent)
	}
	return b.String()
}

// rootDanger is what the review says against a root command: always that it
// runs as root, and also what makes it run more than it shows.
func rootDanger(key string) string {
	const always = "runs this command AS ROOT, after your password each time, with any values its holes allow: what the program can do as root, this mod can ask for"
	r, err := mod.ParseKey(key)
	if err != nil {
		return always
	}
	var more []string
	prog := filepath.Base(r.Command[0])
	switch {
	case slices.Contains(runsAnything, prog) || slices.ContainsFunc(interpreters, func(p string) bool { return strings.HasPrefix(prog, p) }):
		more = append(more, prog+" runs whatever it is given: this is root for anything")
	case prog == "find" && slices.ContainsFunc(r.Command, func(w string) bool { return slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, w) }):
		more = append(more, "find with -exec runs other programs as root")
	}
	if slices.ContainsFunc(r.Command[1:], func(w string) bool { return w == "-c" || w == "-e" }) {
		more = append(more, "a word -c or -e: many programs run the next word as code")
	}
	if r.Output {
		more = append(more, "what it prints is handed to the mod: what root can read with it, the mod can see")
	}
	for _, w := range r.Command {
		if p := userPath(w); p != "" {
			more = append(more, "it names "+p+", which you can write: whatever is there then runs or is read as root")
			break
		}
	}
	if len(more) == 0 {
		return always
	}
	return always + ". ALSO: " + strings.Join(more, "; ")
}

// runsAnything are programs that run what they are given; interpreters, by
// the start of their name (python3.12).
var (
	runsAnything = []string{"sh", "bash", "dash", "zsh", "fish", "ksh", "mksh", "csh", "tcsh", "busybox", "env", "sudo", "su", "doas",
		"pkexec", "run0", "xargs", "nohup", "setsid", "nice", "ionice", "timeout", "stdbuf", "chroot", "nsenter", "systemd-run",
		"script", "expect", "awk", "gawk", "mawk", "nawk", "vi", "vim", "nvim", "emacs", "nano", "less", "more", "flock", "watch", "strace", "gdb"}
	interpreters = []string{"python", "perl", "ruby", "node", "nodejs", "deno", "bun", "lua", "luajit", "php", "tclsh", "wish", "guile", "Rscript", "julia", "java", "osascript"}
)

// userPath is the path a word names, if it lies in a folder a user may write
// (a home, /tmp), else "".
func userPath(word string) string {
	for _, part := range append([]string{word}, strings.FieldsFunc(word, func(r rune) bool { return r == '=' || r == ':' || r == ',' })...) {
		if i := strings.IndexByte(part, '/'); i >= 0 {
			part = part[i:]
		}
		for _, top := range []string{"/home/", "/root/", "/var/home/", "/tmp/", "/var/tmp/", "/dev/shm/", "/run/user/"} {
			if strings.HasPrefix(part, top) {
				return part
			}
		}
	}
	return ""
}

// HoleType says in words what a hole may be.
func HoleType(h mod.Hole) string {
	switch {
	case h.Choices != nil:
		return "one of " + strings.Join(h.Choices, ", ")
	case h.Type == mod.HolePort:
		return "a port, 1 to 65535"
	case h.Type == mod.HoleInt:
		return fmt.Sprintf("a whole number, 0 to %d", mod.MaxHoleInt)
	case h.Type == mod.HoleName:
		return "a name: letters, digits and _ . - @ :, not starting with - and not only dots"
	case h.Type == mod.HoleIP:
		return "an IP address or network, IPv4 or IPv6 (192.168.1.5, 2001:db8::1, 10.0.0.0/8)"
	case h.Type == mod.HolePorts:
		return fmt.Sprintf("ports: a port, a range first:last or a list split by commas (22, 8000:8100, 80,443), at most %d ports", mod.MaxPorts)
	}
	return "?"
}

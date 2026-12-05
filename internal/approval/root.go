package approval

import (
	"fmt"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/mod"
)

// RootCommand is a root command (#37) as the review shows it: in full, word for
// word, and below it what each hole may be. Lines after the first are begun
// with indent.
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
	return b.String()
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
	}
	return "?"
}

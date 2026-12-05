package mod

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Limits of the values of an "ip" and a "ports" hole.
const (
	maxIP = 64 // the longest IPv6 network is 43 long
	// MaxPorts is how many ports a "ports" value names at most, a range
	// counting as two: as many as ufw takes (iptables' multiport).
	MaxPorts = 15
	maxPorts = 6 * 2 * MaxPorts // "65535:65535," a range, each
)

// IPValue is s as an "ip" hole passes it: an IPv4 or IPv6 address
// (192.168.1.5, 2001:db8::1), or a network, an address and its prefix length
// (10.0.0.0/8, ::/0), in netip's canonical text: IPv6 in small letters with
// its zeros cut (2001:0DB8::1 is passed as 2001:db8::1). A network's address
// is kept as given, its host bits too (192.168.1.5/24): what runs is what was
// asked. Refused: a zone (fe80::1%eth0), an IPv4 address written as IPv6
// (::ffff:1.2.3.4: which of the two it is depends on the program), leading
// zeros (01.2.3.4, which some read as octal), a prefix length out of range,
// a name (any, localhost) and anything else.
func IPValue(s string) (string, error) {
	if s == "" || len(s) > maxIP || !plainWord(s) {
		return "", errors.New("must be an IP address or network: 192.168.1.5, 2001:db8::1, 10.0.0.0/8")
	}
	var a netip.Addr
	text := ""
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return "", fmt.Errorf("%q is no IP network: an address, / and its prefix length (10.0.0.0/8, 2001:db8::/32)", s)
		}
		a, text = p.Addr(), p.String()
	} else {
		var err error
		if a, err = netip.ParseAddr(s); err != nil {
			return "", fmt.Errorf("%q is no IP address (192.168.1.5, 2001:db8::1)", s)
		}
		if a.Zone() != "" {
			return "", fmt.Errorf("%q: an address with a zone (%%%s) is refused", s, a.Zone())
		}
		text = a.String()
	}
	if a.Is4In6() {
		return "", fmt.Errorf("%q: an IPv4 address written as IPv6 is refused: give it as IPv4", s)
	}
	// netip writes nothing else; checked anyway, as no value may become an
	// option or more than one word.
	if text == "" || text[0] == '-' || strings.Trim(text, "0123456789abcdef.:/") != "" {
		return "", fmt.Errorf("%q is no IP address", s)
	}
	return text, nil
}

// PortsValue is s as a "ports" hole passes it, unchanged: a port (22), a range
// of ports, first:last with first below last (8000:8100), or a list of those
// split by commas (80,443,8000:8100), naming at most MaxPorts ports, a range
// counting as two, none twice. Each port is 1 to 65535, written in digits
// alone: no sign, no leading zero, no space. Anything else is refused, not
// rewritten: what was asked is what runs.
func PortsValue(s string) (string, error) {
	if s == "" || len(s) > maxPorts {
		return "", errors.New("must be ports: 22, 8000:8100 or 80,443")
	}
	items := strings.Split(s, ",")
	n := 0
	for i, item := range items {
		first, last, isRange := strings.Cut(item, ":")
		a, err := port(first)
		if err != nil {
			return "", fmt.Errorf("%q: %w", item, err)
		}
		n++
		if isRange {
			b, err := port(last)
			if err != nil {
				return "", fmt.Errorf("%q: %w", item, err)
			}
			if a >= b {
				return "", fmt.Errorf("%q: a range is first:last, the first below the last", item)
			}
			n++
		}
		if slices.Contains(items[:i], item) {
			return "", fmt.Errorf("%q twice", item)
		}
	}
	if n > MaxPorts {
		return "", fmt.Errorf("names %d ports, at most %d (a range counts as two)", n, MaxPorts)
	}
	return s, nil
}

// port is a port as PortsValue takes it.
func port(s string) (int, error) {
	if s == "" || len(s) > 5 || s[0] == '0' || strings.Trim(s, "0123456789") != "" {
		return 0, errors.New("a port is 1 to 65535, in digits alone, no leading zero")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, errors.New("a port is 1 to 65535")
	}
	return n, nil
}

// HoleValue is the word a hole of the type t passes for the string s, or why
// it may not: for HoleIP and HolePorts.
func HoleValue(t, s string) (string, error) {
	switch t {
	case HoleIP:
		return IPValue(s)
	case HolePorts:
		return PortsValue(s)
	}
	return "", errors.New("of no type")
}

package approval

import (
	"errors"
	"fmt"
	"strings"
)

// Listed is one mod or setup to be approved as it was shown (#101): its name,
// or for a setup its folder, and the fingerprint of what was shown. The writer
// records it only if what it reads has that fingerprint.
type Listed struct {
	Kind string // "mod", "setup" or "theme"
	Name string
	Hash string
}

// MostListed is how many can be approved at once.
const MostListed = 100

// Args are the items as the writer takes them.
func Args(items []Listed) []string {
	var out []string
	for _, i := range items {
		out = append(out, i.Kind, i.Name, i.Hash)
	}
	return out
}

// ParseListed reads what Args wrote, checking the shape of the kinds and
// fingerprints. Names are for the caller to check.
func ParseListed(args []string) ([]Listed, error) {
	if len(args) == 0 || len(args)%3 != 0 || len(args)/3 > MostListed {
		return nil, fmt.Errorf("want 1 to %d of: mod|setup <name> <fingerprint>", MostListed)
	}
	var out []Listed
	for n := 0; n < len(args); n += 3 {
		i := Listed{Kind: args[n], Name: args[n+1], Hash: args[n+2]}
		if i.Kind != "mod" && i.Kind != "setup" && i.Kind != "theme" {
			return nil, errors.New("only a mod, a setup or a theme is approved")
		}
		if len(i.Hash) != 64 || strings.Trim(i.Hash, "0123456789abcdef") != "" {
			return nil, errors.New("that is no fingerprint")
		}
		out = append(out, i)
	}
	return out, nil
}

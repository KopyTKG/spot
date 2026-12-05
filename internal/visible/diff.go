package visible

import "strings"

// Op is what became of a line between two texts.
type Op int

const (
	Same Op = iota
	Removed
	Added
)

// Change is one line of a diff: its numbers in the old and the new text, 0
// where it is not in that text, and the line as it is, not yet made visible.
type Change struct {
	Op       Op
	Old, New int
	Text     string
}

// maxCells bounds the table lines are compared in.
const maxCells = 16 << 20

// Diff is every line of old and new, in order, each the same in both, removed
// or added. No changed line is ever left out: where there is too much to match
// line by line, the whole changed stretch is listed, old and then new.
func Diff(old, new string) []Change {
	a, b := strings.Split(old, "\n"), strings.Split(new, "\n")
	var out []Change
	// What is the same at both ends needs no comparing.
	first := 0
	for first < len(a) && first < len(b) && a[first] == b[first] {
		out = append(out, Change{Same, first + 1, first + 1, a[first]})
		first++
	}
	endA, endB := len(a), len(b)
	for endA > first && endB > first && a[endA-1] == b[endB-1] {
		endA, endB = endA-1, endB-1
	}
	out = append(out, middle(a[first:endA], b[first:endB], first)...)
	for i, j := endA, endB; i < len(a); i, j = i+1, j+1 {
		out = append(out, Change{Same, i + 1, j + 1, a[i]})
	}
	return out
}

// middle compares the lines between what is the same at both ends; they start
// at line first+1 in both texts.
func middle(a, b []string, first int) []Change {
	var out []Change
	same := func(i, j int) { out = append(out, Change{Same, first + i + 1, first + j + 1, a[i]}) }
	removed := func(i int) { out = append(out, Change{Removed, first + i + 1, 0, a[i]}) }
	added := func(j int) { out = append(out, Change{Added, 0, first + j + 1, b[j]}) }
	n, m := len(a), len(b)
	if (n+1)*(m+1) > maxCells {
		for i := range a {
			removed(i)
		}
		for j := range b {
			added(j)
		}
		return out
	}
	// The longest common subsequence of lines.
	l := make([][]int32, n+1)
	for i := range l {
		l[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				l[i][j] = l[i+1][j+1] + 1
			} else {
				l[i][j] = max(l[i+1][j], l[i][j+1])
			}
		}
	}
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && a[i] == b[j]:
			same(i, j)
			i, j = i+1, j+1
		case j == m || i < n && l[i+1][j] >= l[i][j+1]:
			removed(i)
			i++
		default:
			added(j)
			j++
		}
	}
	return out
}

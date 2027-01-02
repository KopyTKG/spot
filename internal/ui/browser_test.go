package ui

import "testing"

// A pointer on its way to the applications is not taken to mean the categories
// it crosses (#107).
func TestAiming(t *testing.T) {
	for _, c := range []struct {
		name               string
		px, py, x, y, edge float64
		want               bool
	}{
		{"straight across", 50, 100, 70, 100, 228, true},
		{"down toward the far end", 50, 20, 100, 110, 228, true},
		{"straight down the list", 50, 20, 50, 60, 228, false},
		{"down more than across", 50, 20, 55, 90, 228, false},
		{"away from it", 100, 100, 80, 100, 228, false},
		{"to a card on the left", 300, 100, 270, 110, 228, true},
	} {
		if got := aiming(c.px, c.py, c.x, c.y, c.edge, 0, 420); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestWrapStep(t *testing.T) {
	for _, c := range []struct{ at, n, count, want int }{
		{-1, 1, 4, 0}, {-1, -1, 4, 3}, {3, 1, 4, 0}, {0, -1, 4, 3}, {1, 8, 4, 3}, {2, -8, 4, 0},
	} {
		if got := wrapStep(c.at, c.n, c.count); got != c.want {
			t.Errorf("wrapStep(%d, %d, %d) = %d, want %d", c.at, c.n, c.count, got, c.want)
		}
	}
}

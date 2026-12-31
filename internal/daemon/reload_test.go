package daemon

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestFollower(t *testing.T) {
	var refuse error
	f := &follower{check: func() error { return refuse }}
	at := time.Now()
	look := func(content byte, after time.Duration) bool {
		at = at.Add(after)
		return f.look([32]byte{content}, at)
	}
	if look(0, 0) || look(1, filesEvery) {
		t.Fatal("loaded before the file settled")
	}
	if !look(1, filesEvery) {
		t.Fatal("a settled change is not loaded")
	}
	refuse = errors.New("not approved")
	if look(1, refusedEvery) {
		t.Fatal("a refused change is loaded")
	}
	refuse = nil
	if look(1, filesEvery) {
		t.Fatal("tried again too soon")
	}
	if !look(1, refusedEvery) {
		t.Fatal("approved since, not loaded")
	}
}

func TestListChange(t *testing.T) {
	added, removed := listChange([]string{"a", "b"}, []string{"b", "c"})
	if !slices.Equal(added, []string{"c"}) || !slices.Equal(removed, []string{"a"}) {
		t.Fatal(added, removed)
	}
}

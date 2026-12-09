package daemon

import (
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/modd"
)

// A dialog's watch gets the newest value, not a queue, and ends when told.
func TestRelayKeepsOnlyTheNewest(t *testing.T) {
	in := make(chan modd.Update)
	done := make(chan struct{})
	out := relay(in, done)
	for _, v := range []string{"1", "2", "3"} {
		in <- modd.Update{Result: []byte(v)}
	}
	in <- modd.Update{Err: "gone"} // taken once 3 is replaced
	time.Sleep(50 * time.Millisecond)
	if u := <-out; u.Err != "gone" {
		t.Errorf("got %+v, not the newest", u)
	}
	in <- modd.Update{Result: []byte("4"), Warning: "old"}
	if u := <-out; string(u.Result) != "4" || u.Warning != "old" {
		t.Errorf("%+v", u)
	}
	close(done)
	select {
	case in <- modd.Update{}:
		t.Error("still relaying after done")
	case <-time.After(100 * time.Millisecond):
	}
}

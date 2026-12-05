package daemon

import (
	"testing"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// Accepted goes only to a client that asks for it (#36 review): another, a
// build of the same version string, would take it for the dialog's answer.
func TestAcceptedOnlyWhenAsked(t *testing.T) {
	for _, ask := range []bool{false, true} {
		var got []protocol.Response
		sayAccepted(protocol.Request{Op: protocol.OpShow, Accept: ask}, func(r protocol.Response) { got = append(got, r) })
		if ask != (len(got) == 1 && got[0].Accepted) || len(got) > 1 {
			t.Errorf("asked %v: %+v", ask, got)
		}
	}
}

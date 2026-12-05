package approval

import (
	"slices"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/mod"
)

// Every permissions table a mod can declare is shown at review: one missing
// from the list would be approved unseen (#36).
func TestEveryKindIsReviewed(t *testing.T) {
	for kind := range (&mod.Permissions{}).Kinds() {
		if !slices.Contains(kinds, kind) {
			t.Errorf("permissions.%s is not shown at review", kind)
		}
	}
}

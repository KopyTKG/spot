package scheduler

import (
	"context"
	"os"
	"testing"
	"time"
)

// Only a command that ran and said no hides.
func TestSaysNo(t *testing.T) {
	for cmd, want := range map[string]bool{
		"true": false, "false": true, "exit 2": true,
		"no-such-command-here": false, "/dev/null": false, "sleep 5": false,
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		if got := saysNo(ctx, nil, cmd, os.Environ(), t.TempDir()); got != want {
			t.Errorf("%q: %v", cmd, got)
		}
	}
}

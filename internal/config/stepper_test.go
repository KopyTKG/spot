package config

import (
	"math"
	"testing"
)

func TestStepper(t *testing.T) {
	for _, bad := range []string{
		"min = 5\nmax = 1\n",
		"step = 0\n",
		"step = -1\n",
		"format = 's'\n",
		"format = '{value} of {value}'\n",
	} {
		if _, err := ParseConfig([]byte("[[items]]\ntype='stepper'\nid='n'\n"+bad), noEnv); err == nil {
			t.Errorf("%q parses", bad)
		}
	}
	if _, err := ParseConfig([]byte("[[items]]\ntype='field'\nid='n'\nformat='{value} s'\n"), noEnv); err == nil {
		t.Error("format on a field parses")
	}
	for _, good := range []string{
		"min = 1\nmax = 65535\ndefault = 8080\n",
		"format = '{value} s'\nstate = 'echo 3'\non_change = 'true'\nrefresh = 1000\n",
		"from = 'm.v'\ncall = 'm.set'\n",
		"default_run = 'echo 4'\n",
	} {
		if _, err := ParseConfig([]byte("[[items]]\ntype='stepper'\nid='n'\n"+good), noEnv); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		it   Item
		want float64
	}{
		{Item{}, 0},
		{Item{Default: "12"}, 12},
		{Item{Default: int64(3), Min: f(5)}, 5},
		{Item{Default: "x", Min: f(-4), Max: f(-2)}, -2},
		{Item{Default: "1e400"}, 0},
	} {
		if got := c.it.StepperDefault(); got != c.want {
			t.Errorf("%+v: %v", c.it, got)
		}
	}
	if lo, hi := (&Item{}).StepperBounds(); !math.IsInf(lo, -1) || !math.IsInf(hi, 1) {
		t.Errorf("no bounds: %v %v", lo, hi)
	}
}

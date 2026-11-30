package ui

import "testing"

func TestMeterTip(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"96 %", "96"}:  "96 %", // not the same number twice
		{"96", "96"}:    "96",
		{"full", "100"}: "full\n100",
	} {
		if got := meterTip(in[0], in[1]); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

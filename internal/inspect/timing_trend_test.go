package inspect

import (
	"slices"
	"testing"
	"time"
)

func TestAnalyzeDurations(t *testing.T) {
	for _, tc := range []struct {
		ms    []time.Duration
		kind  TrendKind
		start int
	}{
		{[]time.Duration{10, 30, 60, 90}, TooFew, -1},
		{[]time.Duration{100, 101, 102, 103, 104, 800}, Spike, -1},
		{[]time.Duration{100, 100, 100, 100, 100, 149}, Steady, -1},
		{[]time.Duration{100, 100, 100, 100, 100, 150}, Spike, -1},
		{[]time.Duration{0, 0, 0, 0, 0, 0}, Steady, -1},
		{[]time.Duration{1000, 1001, 1002, 1003, 1004, 1100}, Steady, -1},
		{[]time.Duration{70, 100, 120, 153, 152, 191}, Slowing, 1},
		{[]time.Duration{500, 110, 600, 120, 510, 100, 610, 110}, Variable, 0},
		{[]time.Duration{600, 500, 510, 430, 101, 105, 99, 102}, Recovered, 4},
		{[]time.Duration{100, 100, 100, 800, 100, 100, 100, 100}, Steady, -1},
	} {
		v := slices.Clone(tc.ms)
		for i := range v {
			v[i] *= time.Millisecond
		}
		got := AnalyzeDurations(v)
		if got.Kind != tc.kind || got.Start != tc.start {
			t.Errorf("%v: %+v", tc.ms, got)
		}
		if tc.kind == Spike && (!got.Outliers[len(v)-1] || got.From != v[2]) {
			t.Errorf("wrong baseline: %+v", got)
		}
		if tc.ms[0] == 100 && len(v) == 8 && !got.Outliers[3] {
			t.Error("historical spike lost")
		}
	}
}

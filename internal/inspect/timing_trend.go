package inspect

import (
	"slices"
	"time"
)

type TrendKind int

const (
	TooFew TrendKind = iota
	Steady
	Spike
	Slowing
	Variable
	Recovered
)

// DurationTrend compares durations in capture order. From and To are the
// values behind the finding; Start is the first point of a highlighted band.
type DurationTrend struct {
	Kind     TrendKind
	From, To time.Duration
	Start    int
	Outliers []bool
}

// Median returns the midpoint of a nonempty set of nonnegative observations.
func Median[T time.Duration | int | float64](values []T) T {
	v := slices.Clone(values)
	slices.Sort(v)
	lo, hi := v[(len(v)-1)/2], v[len(v)/2]
	return lo + (hi-lo)/2
}

// AnalyzeDurations uses the last point as the current observation, never
// as part of its own outlier baseline. All input durations must be observed.
func AnalyzeDurations(v []time.Duration) DurationTrend {
	n := len(v)
	d := DurationTrend{Start: -1, Outliers: make([]bool, n)}
	if n < 5 {
		return d
	}
	if n >= 6 {
		base := Median(v[:n-1])
		dev := make([]time.Duration, n-1)
		for i, x := range v[:n-1] {
			dev[i] = max(x, base) - min(x, base)
		}
		mad := Median(dev)
		for i, x := range v {
			d.Outliers[i] = x-base >= max(50*time.Millisecond, base/2) && (x-base)/4 >= mad
		}
		if d.Outliers[n-1] && !d.Outliers[n-2] && !d.Outliers[n-3] {
			d.Kind, d.From, d.To = Spike, base, v[n-1]
		}
	}
	last := v[n-5:]
	rises := 0
	for i, x := range last[1:] {
		if x > last[i] {
			rises++
		}
	}
	// Require a material rise before the final observation too. A single
	// slow response after a few milliseconds of jitter is not a trend.
	if rises >= 3 && last[4]-last[0] >= max(50*time.Millisecond, last[0]/2) && last[3]-last[0] >= max(25*time.Millisecond, last[0]/4) && last[4] >= last[3] {
		d.Kind, d.From, d.To, d.Start = Slowing, last[0], last[4], n-5
		return d
	}
	if d.Kind == Spike {
		return d
	}
	if n >= 8 {
		before, after := Median(v[n-8:n-4]), Median(v[n-4:])
		if before-after >= max(50*time.Millisecond, before/3) && slices.Max(v[n-4:])-slices.Min(v[n-4:]) <= max(20*time.Millisecond, after/4) {
			d.Kind, d.From, d.To, d.Start = Recovered, before, after, n-4
			return d
		}
		ordered := slices.Clone(v)
		slices.Sort(ordered)
		q1, q3 := Median(ordered[:n/2]), Median(ordered[(n+1)/2:])
		if q3-q1 >= max(50*time.Millisecond, Median(v)/2) {
			d.Kind, d.From, d.To, d.Start = Variable, q1, q3, 0
			return d
		}
	}
	if n >= 6 {
		d.Kind = Steady
	}
	return d
}

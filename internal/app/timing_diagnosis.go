package app

import (
	"maps"
	"slices"
	"time"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func timingSeries(samples []timingSample, name string) []time.Duration {
	v := make([]time.Duration, len(samples))
	for i, sample := range samples {
		v[i] = singlePhase(sample.Timing, name)
	}
	return v
}

type timingChange struct {
	name        string
	before, now time.Duration
}

// Report a measured shift rather than attributing overlapping phases to a
// root cause. Connection includes DNS, TCP and TLS, so prefer its children.
func changedPhase(samples []timingSample, kind inspect.TrendKind) timingChange {
	n := len(samples) - 1
	current := samples[n]
	var best, connection timingChange
	var largest time.Duration
	for _, p := range current.Phases {
		if p.Name == "" || singlePhase(current.Timing, p.Name) < 0 {
			continue
		}
		values := timingSeries(samples, p.Name)
		if slices.Contains(values, -1) {
			continue
		}
		before, now := inspect.Median(values[:n]), values[n]
		switch kind {
		case inspect.Slowing:
			before = values[n-4]
			if now <= before {
				continue
			}
		case inspect.Spike:
			if now <= before {
				continue
			}
		case inspect.Recovered:
			before, now = inspect.Median(values[n-7:n-3]), inspect.Median(values[n-3:])
			if now >= before {
				continue
			}
		case inspect.Variable:
			slices.Sort(values)
			before, now = inspect.Median(values[:len(values)/2]), inspect.Median(values[(len(values)+1)/2:])
		}
		diff := max(now, before) - min(now, before)
		if diff < max(20*time.Millisecond, before/5) {
			continue
		}
		change := timingChange{p.Name, before, now}
		if p.Name == "Connection" {
			connection = change
		} else if diff > largest {
			best, largest = change, diff
		}
	}
	if best.name == "" {
		return connection
	}
	return best
}

func serverChanges(samples []timingSample) []timingChange {
	n := len(samples) - 1
	var changes []timingChange
	for _, name := range slices.Sorted(maps.Keys(samples[n].server)) {
		now := samples[n].server[name]
		if now < 0 {
			continue
		}
		var values []time.Duration
		for _, sample := range samples[:n] {
			if d, ok := sample.server[name]; ok && d >= 0 {
				values = append(values, d)
			}
		}
		if len(values) == n {
			changes = append(changes, timingChange{name, inspect.Median(values), now})
		}
	}
	return changes
}

// Compare per-request rates, not the ratio of two independently sorted medians.
func transferEvidence(samples []timingSample) []string {
	var sizes []int
	var rates []float64
	for _, sample := range samples {
		if sample.bytes <= 0 {
			return nil
		}
		sizes = append(sizes, sample.bytes)
		if d := singlePhase(sample.Timing, "Receive"); d > 0 {
			rates = append(rates, float64(sample.bytes)/d.Seconds())
		}
	}
	n := len(samples) - 1
	before, now := inspect.Median(sizes[:n]), sizes[n]
	lines := []string{locales.ResponseSize() + "   " + humanBytes(before) + " → " + humanBytes(now)}
	if len(rates) == len(samples) {
		lines = append(lines, locales.TrendRate()+"   "+humanBytes(int(inspect.Median(rates[:n])))+"/s → "+humanBytes(int(rates[n]))+"/s")
	}
	if max(before, now)-min(before, now) >= max(1024, before/2) {
		lines = append(lines, locales.TrendSize())
	}
	return lines
}

func trendTitle(kind inspect.TrendKind) string {
	switch kind {
	case inspect.Spike:
		return locales.TrendSpike()
	case inspect.Slowing:
		return locales.TrendSlowing()
	case inspect.Variable:
		return locales.TrendVariable()
	case inspect.Recovered:
		return locales.TrendRecovered()
	case inspect.Steady:
		return locales.TrendQuiet()
	default:
		return locales.TrendFew()
	}
}

func timingDiagnosis(t *ui.Theme, samples []timingSample, selectPhase func(string)) {
	d := inspect.AnalyzeDurations(timingSeries(samples, ""))
	phase := changedPhase(samples, d.Kind)
	open := ui.NewSignal(false)
	pair := func(a, b time.Duration) string {
		return uikit.FormatTiming(a, true) + " → " + uikit.FormatTiming(b, true)
	}
	span := pair
	if d.Kind == inspect.Variable {
		span = func(a, b time.Duration) string {
			return uikit.FormatTiming(a, true) + " – " + uikit.FormatTiming(b, true)
		}
	}
	ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(t.Space(uikit.SpaceXS)), s.Padding(t.Space(uikit.SpaceS)), s.Background(uikit.P.Muted), s.Radius(uikit.RadiusControl)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
			ink := s.Palette.TextMuted
			if d.Kind == inspect.Recovered {
				ink = s.Palette.Success
			} else if d.Kind >= inspect.Spike {
				ink = s.Palette.Warning
			}
			uikit.BodyStrong(trendTitle(d.Kind)).Style(s.TextColor(ink))
			if d.Kind >= inspect.Spike {
				uikit.Small(span(d.From, d.To))
			}
			ui.Spacer()
			uikit.CompactButton(func() string {
				if open.Get() {
					return locales.TrendClose()
				}
				return locales.TrendWhy()
			}).OnClick(func() { open.Set(!open.Peek()) })
		})
		if phase.name != "" {
			ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
				if d.Kind == inspect.Steady || d.Kind == inspect.TooFew {
					uikit.Meta(locales.TrendPhase())
				} else {
					uikit.Meta(locales.TimingPhase())
				}
				uikit.CompactButton(timingPhaseName(phase.name) + "  ↘").OnClick(func() { selectPhase(phase.name) })
				uikit.Small(span(phase.before, phase.now))
			})
		}
		ui.DynamicOn(open.Get, func(show bool) {
			if !show {
				return
			}
			switch d.Kind {
			case inspect.Spike:
				uikit.Small(locales.TrendSpikeRule())
			case inspect.Slowing:
				uikit.Small(locales.TrendSlowRule())
			case inspect.Variable:
				uikit.Small(locales.TrendVariableRule())
			case inspect.Recovered:
				uikit.Small(locales.TrendRecoveryRule())
			default:
				uikit.Small(locales.TrendMin())
			}
			uikit.Meta(locales.TimingHistory(len(samples)-1) + " · " + locales.TimingMedian() + " → " + locales.Current())
			for _, line := range transferEvidence(samples) {
				uikit.Small(line)
			}
			if changes := serverChanges(samples); len(changes) > 0 {
				uikit.Meta(locales.TrendServer())
				for _, m := range changes {
					uikit.Small("Server-Timing · " + m.name + "   " + pair(m.before, m.now)).Style(s.SingleLine(true))
				}
			}
		})
	})
}

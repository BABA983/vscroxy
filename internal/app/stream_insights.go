package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const rateBars = 16

type streamLane struct {
	count, bytes, peak int
	last               time.Time
	gap                time.Duration
	bars               [rateBars]int
}

type streamStats struct {
	in, out  streamLane
	bucket   time.Duration
	controls string
}

// Use the same time axis and scale in both directions. A missing timestamp
// never becomes a burst at time zero. Only data contributes to the rates.
func streamSummary(list []messageView, end capture.StreamEnd) streamStats {
	var stats streamStats
	var first, last time.Time
	missing := false
	for _, m := range list {
		switch m.kind {
		case "ping":
			end.Pings++
			continue
		case "pong":
			end.Pongs++
			continue
		case "text", "binary", "event":
		default:
			continue
		}
		lane := &stats.in
		if m.direction == "out" {
			lane = &stats.out
		} else if m.direction != "in" {
			continue
		}
		if m.at.IsZero() || (!lane.last.IsZero() && m.at.Before(lane.last)) {
			missing = true
		}
		if first.IsZero() || m.at.Before(first) {
			first = m.at
		}
		if m.at.After(last) {
			last = m.at
		}
		lane.count++
		lane.bytes += m.size
		lane.gap, lane.last = m.at.Sub(lane.last), m.at
	}
	var facts []string
	if end.Pings+end.Pongs > 0 {
		facts = append(facts, fmt.Sprintf("Ping %d · Pong %d", end.Pings, end.Pongs))
	}
	if end.ServerClose != 0 {
		facts = append(facts, fmt.Sprintf("↓ Close %d", end.ServerClose))
	}
	if end.ClientClose != 0 {
		facts = append(facts, fmt.Sprintf("↑ Close %d", end.ClientClose))
	}
	if end.Comments > 0 {
		facts = append(facts, fmt.Sprintf("%s × %d", locales.StreamComment(), end.Comments))
	}
	if end.RetryMS != "" {
		facts = append(facts, "retry: "+end.RetryMS+" ms")
	}
	stats.controls = strings.Join(facts, " · ")
	if missing || first.IsZero() {
		return stats
	}
	stats.bucket = (last.Sub(first)/time.Second/rateBars + 1) * time.Second
	for _, m := range list {
		if m.kind != "text" && m.kind != "binary" && m.kind != "event" {
			continue
		}
		lane := &stats.in
		if m.direction == "out" {
			lane = &stats.out
		} else if m.direction != "in" {
			continue
		}
		i := m.at.Sub(first) / stats.bucket
		lane.bars[i]++
		lane.peak = max(lane.peak, lane.bars[i])
	}
	return stats
}

func streamChart(stats streamStats, sse bool) {
	if stats.in.count+stats.out.count == 0 && stats.controls == "" {
		return
	}
	t := ui.Untrack(ui.Current().Theme)
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS)), s.Background(uikit.WashNote(uikit.P.Socket)), s.Radius(uikit.RadiusControl)).Children(func() {
		if stats.in.count+stats.out.count > 0 {
			axis := locales.StreamTimeMissing()
			if stats.bucket > 0 {
				axis = stats.bucket.String() + " " + locales.StreamBucket()
			}
			uikit.Meta(locales.StreamRates() + " · " + axis)
			draw := func(arrow string, lane streamLane, ink s.Color) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.DataMeta(fmt.Sprintf("%s %d · %s", arrow, lane.count, messageBytes(lane.bytes))).Style(s.TextColor(ink), s.Width(uikit.WidthNarrow))
					if stats.bucket == 0 {
						return
					}
					ui.Box().Style(s.Grow(1), s.Height(uikit.IconInline)).Draw(func(p *ui.Painter, r ui.Rect) {
						step := r.W / rateBars
						for i, n := range lane.bars {
							h := max(float32(uikit.HairlineWidth), r.H*float32(n)/float32(max(stats.in.peak, stats.out.peak)))
							color := ink
							if n == 0 {
								color = uikit.P.Border
							}
							p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y + r.H - h, W: step * 0.8, H: h}, color, 0)
						}
					})
					gap := "—"
					if lane.count > 1 {
						gap = lane.gap.Round(time.Millisecond).String()
						if lane.gap > 0 && lane.gap < time.Millisecond {
							gap = "<1ms"
						}
					}
					uikit.DataMeta(fmt.Sprintf("%.3g/s · Δ %s", float64(lane.peak)/stats.bucket.Seconds(), gap)).Style(s.Width(uikit.WidthPicker))
				})
			}
			draw("↓", stats.in, uikit.P.Socket)
			if !sse {
				draw("↑", stats.out, uikit.P.Info)
			}
		}
		if stats.controls != "" {
			uikit.Caption(stats.controls)
		}
	})
}

func messageBytes(size int) string {
	if size == 0 {
		return "0 B"
	}
	return humanBytes(size)
}

func wsStats(events []wsSessionEvent) streamStats {
	list := make([]messageView, 0, len(events))
	var closeCode int
	for _, e := range events {
		if e.PeerClose {
			closeCode = e.CloseCode
		}
		if e.Direction != "" {
			list = append(list, messageView{direction: strings.ToLower(e.Direction), kind: "text", size: e.Size, at: e.At})
		}
	}
	stats := streamSummary(list, capture.StreamEnd{})
	if closeCode != 0 {
		stats.controls = fmt.Sprintf("%s %d", locales.StreamPeerClose(), closeCode)
	}
	return stats
}

func sseStats(events []sseSessionEvent) streamStats {
	list := make([]messageView, 0, len(events))
	var end capture.StreamEnd
	waits := 0
	for _, e := range events {
		switch {
		case e.comment:
			end.Comments++
		case e.retryMS != "":
			end.RetryMS = e.retryMS
		case e.reconnecting:
			waits++
		case e.eventType != "":
			list = append(list, messageView{direction: "in", kind: "event", size: e.size, at: e.at})
		}
	}
	stats := streamSummary(list, end)
	if waits > 0 {
		if stats.controls != "" {
			stats.controls += " · "
		}
		stats.controls += fmt.Sprintf("%s × %d", locales.StreamRetryWait(), waits)
	}
	return stats
}

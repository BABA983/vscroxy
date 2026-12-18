package app

import (
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/ui"
)

const activitySpan = 5 * time.Minute
const activityStep = 5 * time.Second
const activityBuckets = int(activitySpan / activityStep)

// activityRange belongs to a capture view, not a saved filter. It is a window
// in absolute time, chosen once from the buckets that were under the pointer:
// the rows it keeps and the band the strip draws are then the same window,
// whatever the axis does afterwards. Bucketing and filtering take their
// boundaries from here, never from two copies that can drift apart.
type activityRange struct {
	end    time.Time // the axis' end the window was drawn on
	from   time.Time
	to     time.Time
	frozen bool
}

func (r activityRange) active() bool { return r.to.After(r.from) }

func (r activityRange) bounds() (time.Time, time.Time) { return r.from, r.to }

func (r activityRange) label() string {
	return r.from.Local().Format("15:04:05") + "–" + r.to.Local().Format("15:04:05")
}

// band is the window as buckets of the axis starting at start, for the strip
// to draw. A window the axis has scrolled past clamps to an empty band.
func (r activityRange) band(start time.Time) uikit.ActivityRange {
	if !r.active() {
		return uikit.ActivityRange{}
	}
	from := int(r.from.Sub(start) / activityStep)
	to := int(r.to.Sub(start) / activityStep)
	return uikit.ActivityRange{From: max(0, min(activityBuckets, from)), To: max(0, min(activityBuckets, to))}
}

// activityEnd follows the live clock, or the latest timestamp of an imported
// or stopped capture. End is exclusive, so the current five-second bucket is
// included even when the newest request falls exactly on its boundary.
func (a *app) activityEnd(now time.Time) time.Time {
	if a.activity.active() && a.activity.frozen {
		return a.activity.end
	}
	latest := a.tally.latest
	if latest.IsZero() || a.tally.live > 0 && a.srv != nil && a.srv.Running() {
		latest = now
	}
	return latest.Truncate(activityStep).Add(activityStep)
}

// activityAxis is the span the strip draws: the last five minutes, whatever
// the traffic in them. An axis cut to the traffic moved every bar as each
// request arrived, so a bucket keeps its place now and new traffic walks in
// from the right.
func (a *app) activityAxis(end time.Time) (time.Time, int) {
	return end.Add(-activitySpan), activityBuckets
}

// activityCache is the strip's counts for the rows, end and brush it was
// counted for.
type activityCache struct {
	valid           bool
	end             time.Time
	start           time.Time
	used            int
	selection       uikit.ActivityRange
	buckets         [activityBuckets]uikit.ActivityBucket
	total, selected int
}

func (a *app) countActivity(start, end time.Time, band uikit.ActivityRange) (buckets [activityBuckets]uikit.ActivityBucket, total, selected int) {
	for _, at := range a.activityRows {
		f := a.flows[at]
		if f.at.Before(start) || !f.at.Before(end) {
			continue
		}
		i := int(f.at.Sub(start) / activityStep)
		status := 0
		switch {
		case f.conn.error != "", f.status >= 500:
			status = 3
		case f.status >= 400:
			status = 2
		case f.status >= 300 && f.status != 304:
			status = 1
		case f.millis >= slowMillis:
			// A slow exchange is a signal color of its own, above the
			// neutral part it counts in.
			status = 4
		}
		buckets[i][status]++
		total++
		if i >= band.From && i < band.To {
			selected++
		}
	}
	return buckets, total, selected
}

// currentActivity is the strip's counts as of now, counted again only when
// the rows, the axis's end or the brush moved.
func (a *app) currentActivity() *activityCache {
	end := a.activityEnd(a.timerClock().Now())
	start, used := a.activityAxis(end)
	band := a.activity.band(start)
	cache := &a.activityCounts
	if !cache.valid || !cache.end.Equal(end) || cache.selection != band {
		*cache = activityCache{valid: true, end: end, start: start, used: used, selection: band}
		cache.buckets, cache.total, cache.selected = a.countActivity(start, end, band)
	}
	return cache
}

// A single occupied bucket shows no distribution. Keep a brush even if its
// traffic disappears so the reader can still adjust or clear the range.
func (a *app) activityDrawn() bool {
	if a.activity.active() {
		return true
	}
	seen := false
	for _, bucket := range a.currentActivity().buckets {
		if bucket != (uikit.ActivityBucket{}) {
			if seen {
				return true
			}
			seen = true
		}
	}
	return false
}

// activityInline folds the strip into the capture toolbar. It draws the same
// counts and reads the same brush as the strip, in the toolbar's row; the
// toolbar places it only when activityDrawn.
func (a *app) activityInline(compact bool) {
	cache := a.currentActivity()
	key := 0
	if view := a.views.activeView(); view != nil {
		key = view.id
	}
	// The strip owns the brush while the reader drags it, and the model owns
	// it otherwise (a saved filter, Clear): the signal follows the model, and
	// the strip writes it back.
	selection := ui.NewSignal(a.activity.band(cache.start))
	ui.Watch(derive(func() uikit.ActivityRange { return a.activity.band(a.currentActivity().start) }).Get,
		func(band, _ uikit.ActivityRange) { selection.Set(band) })
	uikit.ActivityInline(
		collectionValues(func() []uikit.ActivityBucket { c := a.currentActivity(); return c.buckets[:c.used] }),
		selection,
		derive(func() string { return a.currentActivity().end.Local().Format("15:04:05") }).Get,
		compact,
		act(func() {
			band := selection.Peek()
			if band.To > band.From {
				// The band indexes the axis the strip drew, counted for
				// this change of the model.
				now := a.currentActivity()
				end, start := now.end, now.start
				a.activity = activityRange{
					end:    end,
					from:   start.Add(time.Duration(band.From) * activityStep),
					to:     start.Add(time.Duration(band.To) * activityStep),
					frozen: true,
				}
			} else {
				a.activity = activityRange{}
			}
			a.views.capture(a)
			a.applyFilter()
		}),
	).Key(key).Disabled(derive(func() bool { return a.currentActivity().total == 0 && !a.activity.active() }).Get)
}

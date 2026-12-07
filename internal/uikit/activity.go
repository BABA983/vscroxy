package uikit

import (
	"math"

	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ActivityBucket stacks normal responses, redirects, client errors, server
// errors and slow ones, in that order. A bucket's height measures its total,
// not its worst code.
type ActivityBucket [5]int

// ActivityRange selects whole buckets, From inclusive and To exclusive.
// Its zero value leaves the table unfiltered.
type ActivityRange struct{ From, To int }

// The activity strip's own sizes: the plot's height and smallest width, the
// range's way out (a fixed width so the bars never move) and its clear button.
const (
	activityPlotHeight   = 14
	activityPlotMinWidth = 40
	activityRangeWidth   = 48
	activityClearHeight  = 18
)

// The shortest and narrowest a bar is drawn: a bucket with one request must
// still read as a bar, not a dot, next to a busy one.
const activityMinBar = 5
const activityMinBarWidth = 6

// ActivityStrip is a 24-DIP row: its summary, the stacked bars and the latest
// time at the end. Drag a new range anywhere except the two handles, which
// resize it. Arrows move a range, Shift+arrows extend it, and Escape clears it.
// changed runs after pointer, keyboard and Clear edits, without retaining
// build-scoped elements.
func ActivityStrip(buckets []ActivityBucket, selected *ActivityRange, last string, changed func()) ui.Element {
	return activityStrip(buckets, selected, last, changed, false, false)
}

// ActivityInline is the same plot without its own row: no border, padding or
// fill, at the tab bar's height and the words "Last request HH:MM:SS" after
// the bars. A capture toolbar folds the strip in beside its actions with it.
func ActivityInline(buckets []ActivityBucket, selected *ActivityRange, last string, compact bool, changed func()) ui.Element {
	return activityStrip(buckets, selected, last, changed, true, compact)
}

func activityStrip(buckets []ActivityBucket, selected *ActivityRange, last string, changed func(), inline, compact bool) ui.Element {
	c := ui.Current()
	t, palette := c.Theme(), Colors(c.Theme())
	strip := ui.Row().Style(s.Height(HeightStatus), s.NoShrink(true), s.Align(s.Center)).Label(locales.ActivityStrip())
	if inline {
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		strip.Height(HeightTabs).Gap(t.Space(SpaceS)).Grow(1)
	} else {
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.FillWidth(…) in the element's Style, given a signal or a function of the state
		strip.FillWidth().Padding(0, t.Space(SpaceL)).Gap(t.Space(SpaceM))
		// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
		strip.Border(0, s.Palette.Border).BorderWidth(0, 0, 1, 0)
	}
	strip.Children(func() {
		plot := ui.Box().Key("plot").Style(s.Height(activityPlotHeight), s.Grow(1), s.MinWidth(activityPlotMinWidth)).Focusable().Role(ui.RoleGroup).Label(locales.ActivityTimeRange()).
			Description(locales.ActivityDragHelp())
		if inline && compact {
			// With no room for its words, the plot keeps the time on hover.
			Tip(plot, locales.LastRequest(last))
			plot.Description(locales.ActivityDragHelp())
		}
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		state := ui.Local(plot, "brush", func() activityGesture { return activityGesture{} })
		// The handle itself must survive a build, just as the gesture does.
		// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
		bound := ui.Local(plot, "handle", func() ui.Handle { return ui.Handle{} })
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		plot.Bind(bound)
		// The way out of a range keeps its room whether or not one is
		// chosen: a brush must never move the bars under the pointer that
		// started it. The inline plot reserves it too, so its bars stay put
		// beside the toolbar's actions.
		clearWidth := float32(activityRangeWidth)
		clear := ui.Row().Style(s.Width(clearWidth), s.NoShrink(true), s.Align(s.Center))
		if inline && !compact {
			// The full toolbar plot gives its words the row: the way out sits
			// over the strip's end instead of taking a column of its own. The
			// compact plot keeps the clear button in the row so every bucket
			// stays under the pointer.
			// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Absolute is an attribute now: put s.Absolute(…) in the element's Style, given a signal or a function of the state
			clear.Absolute().Right(0).Top((HeightTabs - activityClearHeight) / 2)
		}
		clear.Children(func() {
			// TODO(mygo 1.0): SecondaryButton no longer takes a context: give the key to the element it makes with .Key
			clear := SecondaryButton(locales.ClearX()).Label(locales.ClearActivityRange()).
				Style(s.Height(activityClearHeight), s.Padding(0, KbdPaddingX, 0, KbdPaddingX), s.FontSize(Scaled(TextMeta)), s.NoShrink(true))
			if selected.To > selected.From {
				clear.OnClick(func() { *selected = ActivityRange{}; changed() })
			} else {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				clear.Disabled(true).Style(ui.LiveOpacity(0))
			}
		})
		n := len(buckets)
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		plot.HandleInput(func(ev ui.InputEvent) bool {
			if n == 0 {
				return false
			}
			before := *selected
			defer func() {
				if before != *selected {
					changed()
				}
			}()
			// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
			switch ev.Kind {
			case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp:
				// A canceled release ends the press without committing it:
				// put the range back where the press found it.
				if ev.Kind == ui.InputPointerUp && ev.Canceled && state.held {
					*selected, state.held = state.original, false
					return true
				}
				if ev.Button != 0 || ev.Kind != ui.InputPointerDown && !state.held {
					return false
				}
				r := bound.Bounds()
				x := max(0, min(float64(n), float64(ev.X/max(r.W, 1))*float64(n)))
				if ev.Kind == ui.InputPointerDown {
					state.held, state.edge = true, 0
					state.original = *selected
					state.anchor = min(n-1, int(x))
					if selected.To > selected.From {
						lo, hi := float32(selected.From)*r.W/float32(n), float32(selected.To)*r.W/float32(n)
						if math.Abs(float64(ev.X-lo)) <= 5 && math.Abs(float64(ev.X-lo)) <= math.Abs(float64(ev.X-hi)) {
							state.edge = -1
						} else if math.Abs(float64(ev.X-hi)) <= 5 {
							state.edge = 1
						}
					}
				}
				switch state.edge {
				case -1:
					selected.From = max(0, min(selected.To-1, int(math.Round(x))))
				case 1:
					selected.To = min(n, max(selected.From+1, int(math.Round(x))))
				default:
					at := min(n-1, int(x))
					*selected = ActivityRange{From: min(state.anchor, at), To: max(state.anchor, at) + 1}
				}
				if ev.Kind == ui.InputPointerUp {
					state.held = false
				}
				return true
			case ui.InputKeyDown:
				if ev.Key == ui.KeyEscape {
					*selected = ActivityRange{}
					state.held = false
					return true
				}
				if ev.Key != ui.KeyLeft && ev.Key != ui.KeyRight || ev.Mods != 0 && ev.Mods != ui.Shift {
					return false
				}
				step := 1
				if ev.Key == ui.KeyLeft {
					step = -1
				}
				if selected.To <= selected.From {
					*selected = ActivityRange{From: n - 1, To: n}
				} else if ev.Mods == ui.Shift {
					selected.To = min(n, max(selected.From+1, selected.To+step))
				} else if selected.From+step >= 0 && selected.To+step <= n {
					selected.From += step
					selected.To += step
				}
				return true
			}
			return false
		})
		rangeNow := *selected
		peak := 1
		for _, bucket := range buckets {
			total := 0
			for _, count := range bucket {
				total += count
			}
			peak = max(peak, total)
		}
		plot.Draw(func(p *ui.Painter, r ui.Rect) {
			if n == 0 {
				return
			}
			width := r.W / float32(n)
			active := rangeNow.To > rangeNow.From
			if active {
				// The chosen window is a face of its own under the bars, so a
				// range with little traffic in it still reads as chosen.
				p.Fill(ui.Rect{X: r.X + width*float32(rangeNow.From), Y: r.Y, W: width * float32(rangeNow.To-rangeNow.From), H: r.H}, palette.Accent, 0)
			}
			// Normal traffic is a neutral face, dark enough to read on the
			// canvas at a glance; redirects, client and server errors and
			// slow requests carry their signal color.
			inks := [5]s.Color{palette.MutedForeground, palette.Info, palette.Warning, palette.Danger, palette.Danger}
			for i, bucket := range buckets {
				total := 0
				for _, count := range bucket {
					total += count
				}
				if total == 0 {
					continue
				}
				// A single request still shows as a bar: the plot reads
				// "traffic arrived" before it reads how much. The shortest
				// mark is a readable bar, not a dot, and the bucket's height
				// is shared out by status so a mixed bucket keeps both inks.
				height := max(activityMinBar, (r.H-2)*float32(total)/float32(peak))
				height = min(height, r.H)
				bottom := r.Y + r.H
				for status, count := range bucket {
					if count == 0 {
						continue
					}
					part := max(1, height*float32(count)/float32(total))
					ink := inks[status]
					if active && (i < rangeNow.From || i >= rangeNow.To) {
						ink = ink.Alpha(float32(ink.A) / 255 * 0.3)
					}
					// A bucket is narrower than a point at five minutes a
					// plot, and a handful of requests can land in one of
					// them: keep the mark wide enough to read on its own,
					// centered in its bucket.
					w := max(1, min(activityMinBarWidth, width-1))
					p.Fill(ui.Rect{X: r.X + float32(i)*width + (width-w)/2, Y: bottom - part, W: w, H: part}, ink, 0)
					bottom -= part
				}
			}
			if active {
				for _, at := range []int{rangeNow.From, rangeNow.To} {
					x := r.X + width*float32(at)
					p.Line(x, r.Y, x, r.Y+r.H, 1, palette.Primary)
					p.Fill(ui.Rect{X: x - 2, Y: r.Y + 5, W: 4, H: r.H - 10}, palette.Primary, 1)
				}
			}
		})
		if !inline {
			ui.Text(last).Style(s.Font(FontMono), s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		} else if !compact {
			ui.Text(locales.LastRequest(last)).Style(s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		}
	})
	return strip
}

type activityGesture struct {
	held     bool
	anchor   int
	edge     int
	original ActivityRange
}

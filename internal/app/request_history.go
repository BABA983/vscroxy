package app

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

var historyStatuses = []string{"", "2xx", "3xx", "4xx", "5xx", "No response"}
var historySources = []string{"", "Capture-linked", "Authored"}

func (r experimentRecord) matchesHistory(status, source string) bool {
	if source == "Capture-linked" && r.Source == nil || source == "Authored" && r.Source != nil {
		return false
	}
	code := 0
	if r.Exchange != nil {
		code = r.Exchange.Status
	}
	if status == "No response" {
		return code == 0
	}
	return len(status) != 3 || status[1:] != "xx" || code/100 == int(status[0]-'0')
}

func historyFilters(status, source *ui.Signal[string]) {
	uikit.SelectLabels(status, historyStatuses, func(v string) string { return optionLabel(cmp.Or(v, "All statuses")) }).
		Label(locales.HistoryStatus()).Style(s.Width(s.Fill), s.Shrink(1), s.MinWidth(0))
	uikit.SelectLabels(source, historySources, func(v string) string { return optionLabel(cmp.Or(v, "All sources")) }).
		Label(locales.HistorySource()).Style(s.Width(s.Fill), s.Shrink(1), s.MinWidth(0))
}

func emptyHistory(status, source *string, hint string) {
	ui.Show(observeValue(func() bool { return *status != "" || *source != "" }), func() {
		uikit.Hint(locales.NoRunsMatchFilters())
		uikit.CompactButton(locales.ClearFilters(), resetIcon).OnClick(act(func() { *status, *source = "", "" }))
	}, func() {
		uikit.Hint(hint)
	})
}

// historyRecords are the retained runs of the request d edits, newest first:
// those sent from the library request it opened, in any session, and those
// sent from this document before it was saved. Never matched by URL.
func (a *app) historyRecords(d *requestDocument) []experimentRecord {
	var records []experimentRecord
	for _, r := range a.experiments.log.Records {
		if r.belongsTo(d.debugKey, d.assetID) && r.matchesHistory(d.historyStatus, d.historySource) {
			records = append(records, r)
		}
	}
	return records
}

// rightSidebarRuns lists what a saved request has produced: the retained runs
// it was sent as, newest first, with the status and source filters above them.
// Choosing a run shows it read-only in place of the response.
func (a *app) rightSidebarRuns() {
	d := a.requestDocument
	if d == nil {
		return
	}
	uikit.BodyStrong(locales.RequestHistory())
	// The filters are only worth their room once there are runs to narrow,
	// and they stay while a filter is set: a filter that hides everything
	// must stay in reach to be undone.
	ui.Show(derive(func() bool {
		return len(a.historyRecords(d)) > 0 || d.historyStatus != "" || d.historySource != ""
	}),

		func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(uikit.SpaceS)).Children(func() {
				status, source := bindField(&d.historyStatus), bindField(&d.historySource)
				historyFilters(status, source)
			})
		})
	ui.Show(derive(func() bool { return len(a.historyRecords(d)) == 0 }), func() {
		emptyHistory(&d.historyStatus, &d.historySource, locales.NotSentYet())
	})
	// The chosen run, the baseline and the runs themselves tint and mark the
	// rows, so a change to any makes the list anew; its rows hold no field
	// the reader types in.
	ui.DynamicOn(derive(func() string {
		var b strings.Builder
		fmt.Fprintf(&b, "%d:%d:%s:%s:", d.historyPick, a.experiments.log.Baseline, d.historyStatus, d.historySource)
		for _, r := range a.historyRecords(d) {
			fmt.Fprintf(&b, "%d:%t:%s;", r.ID, r.Favorite, r.Summary)
		}
		return b.String()
	}).Get,

		func(string) {
			records := a.historyRecords(d)
			ui.For(records, func(r experimentRecord) int { return r.ID }, func(r experimentRecord) {
				status, millis := 0, 0
				if f := r.Exchange; f != nil {
					status, millis = f.Status, f.Millis
				}
				row := uikit.ContextMenu(uikit.Tip(uikit.RowButton(locales.RunNumberLabel(r.ID)), r.displaySummary()),
					func(m *ui.Menu) { actionMenu(m, a.runCompareActions(runTarget(r))) })
				if r.ID == d.historyPick {
					uikit.Selected(row, observeValue(func() bool { return !a.windowBehind }).Get)
				}
				row.Children(func() {
					shown := "—"
					if status != 0 {
						shown = strconv.Itoa(status)
					}
					uikit.DataMeta(shown).Style(s.TextColor(uikit.P.StatusColor(status)), s.Width(28))
					uikit.Body(runTime(r.At)).Style(s.FontFeatures("tnum"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					if r.Favorite {
						uikit.BodyStrong("★").Style(s.TextColor(s.Palette.Warning))
					}
					if r.ID == a.experiments.log.Baseline {
						uikit.Tip(uikit.Glyph(pinIcon), locales.Baseline())
					}
					if status != 0 {
						uikit.Meta(fmt.Sprintf("%d ms", millis)).Style(s.FontFeatures("tnum"))
					}
				})
				row.OnClick(act(func() {
					d.selectRun(r.ID)
				}))
			})
		})
}

// rightSidebarExamples lists the examples saved with a request. Choosing one
// opens it in the request's Examples tab, where it can be edited, mocked or
// sent.
func (a *app) rightSidebarExamples() {
	d := a.requestDocument
	if d == nil {
		return
	}
	uikit.BodyStrong(locales.Examples())
	ui.Show(observeValue(func() bool { return len(d.examples) == 0 }), func() {
		uikit.Hint(locales.SendTheRequestThenSave())
	})
	// The chosen example is tinted, so the list is made anew when it changes.
	ui.DynamicOn(observeValue(func() [2]int { return [2]int{d.composeTab, d.example} }).Get, func([2]int) {
		ui.For(collectionValues(func() []request.Example { return d.examples }), func(e request.Example) string { return e.ID }, func(e request.Example) {
			row := uikit.RowButton(locales.OpenExampleNamed(e.Name))
			if d.composeTab == composeTabExamples && d.example >= 0 && d.example < len(d.examples) && d.examples[d.example].ID == e.ID {
				uikit.Selected(row, observeValue(func() bool { return !a.windowBehind }).Get)
			}
			row.Children(func() {
				uikit.DataMeta(strconv.Itoa(e.Status)).Style(s.TextColor(uikit.P.StatusColor(e.Status)), s.Width(28))
				uikit.Body(e.Name).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			})
			row.OnClick(act(func() {
				d.composeTab = composeTabExamples
				for i := range d.examples {
					if d.examples[i].ID == e.ID {
						d.example = i
						break
					}
				}
				d.exampleEditor = nil
			}))
		})
	})
}

type historyCursor struct{ pick, older, newer, baseline int }

// Walk only this document's filtered records. A zero newer ID brings
// the live pane back, including its unsent or failed state.
func (a *app) historyCursor(d *requestDocument) historyCursor {
	var c historyCursor
	for i := range a.experiments.log.Records {
		r := &a.experiments.log.Records[i]
		if !r.belongsTo(d.debugKey, d.assetID) {
			continue
		}
		if r.ID == a.experiments.log.Baseline {
			c.baseline = r.ID
		}
		if !r.matchesHistory(d.historyStatus, d.historySource) {
			continue
		}
		if d.historyPick == 0 {
			return historyCursor{older: r.ID}
		}
		if r.ID == d.historyPick {
			c.pick = r.ID
			c.older = 0
			continue
		}
		if c.pick == 0 {
			c.newer = r.ID
		}
		if c.older == 0 {
			c.older = r.ID
		}
	}
	if c.pick == 0 {
		c.newer, c.baseline = 0, 0
	}
	return c
}

func (d *requestDocument) selectRun(id int) { d.historyPick, d.historyReader = id, nil }

func (c historyCursor) buttons(d *requestDocument) {
	uikit.RowIconButton(locales.OlderRun(), locales.OlderRun(), lucide.ChevronLeft()).Disabled(c.older == 0).OnClick(act(func() { d.selectRun(c.older) }))
	if c.pick != 0 {
		uikit.RowIconButton(locales.NewerRun(), locales.NewerRun(), lucide.ChevronRight()).OnClick(act(func() { d.selectRun(c.newer) }))
	}
}

func (r experimentRecord) historyRequestText() string {
	f := r.compared("")
	body, notice := f.bodyPreview(false)
	if notice != "" && body != "" {
		body = "••••"
	} else {
		body = redactReproBody(body)
	}
	return f.method + " " + redactReproURL(f.url) + "\n" + redactReproHeaders(f.reqHeaders) + "\n\n" + body + notice
}

// historyResponse shows a retained run where the response goes, read-only,
// until the reader goes back to the latest response or sends again.
func (a *app) historyResponse(d *requestDocument, r *experimentRecord, c historyCursor) {
	showRequest := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Height(uikit.HeightTabs), s.Padding(0, uikit.SpaceM), s.Gap(uikit.SpaceM), s.Align(s.Center), s.BorderWidth(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			c.buttons(d)
			uikit.Body(locales.RunNumber(r.ID, runTime(r.At))).Style(s.FontWeight(500), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0), s.Grow(1))
			uikit.Meta(locales.ReadOnly())
			if f := r.Exchange; f != nil && f.Status != 0 {
				uikit.StatusPill(strconv.Itoa(f.Status), uikit.P.StatusColor(f.Status))
			}
			uikit.Tip(uikit.CompactButton(locales.OpenAsDraft(), requestIcon), locales.OpenThisRunAsA()).OnClick(act(func() {
				a.openRecord(*r)
			}))
		})
		ui.Row().Style(s.Padding(uikit.SpaceXS, uikit.SpaceL), s.Gap(uikit.SpaceS), s.Align(s.Center), s.Wrap(true)).Children(func() {
			uikit.Tip(uikit.CompactButton(locales.ShowLatestResponse(), backIcon), locales.BackToThisRequestS()).OnClick(act(func() {
				d.selectRun(0)
			}))
			uikit.Tip(uikit.CompactButton(locales.RunDetails(), infoIcon), locales.NotesBaselineAndComparisonIn()).OnClick(act(func() {
				a.openSendHistory(d)
				a.experiments.pick(r.ID)
			}))
			a.experiments.favoriteButton(r.ID)
			ui.Spacer()
			bodyToolButton(locales.FindInText(), locales.FindInText(), searchIcon, false, false, func() { d.historyReader.Run(editor.Find) })
		})
		ui.Row().Style(s.Padding(uikit.SpaceXS, uikit.SpaceL), s.Gap(uikit.SpaceS), s.Align(s.Center), s.Wrap(true)).Children(func() {
			uikit.CompactButton(func() string {
				if showRequest.Get() {
					return locales.Response()
				}
				return locales.Request()
			}, lucide.ArrowRightLeft()).OnClick(act(func() { showRequest.Set(!showRequest.Peek()) }))
			if c.baseline == r.ID {
				uikit.Badge(locales.Baseline(), s.Palette.TextMuted)
			} else {
				uikit.CompactButton(locales.SetBaseline(), pinIcon).OnClick(act(func() { a.experiments.setBaseline(r.ID) }))
			}
			other := c.baseline
			if other == 0 || other == r.ID {
				other = cmp.Or(c.older, c.newer)
			}
			if other != 0 {
				uikit.CompactButton(locales.CompareRuns()+fmt.Sprintf(" #%d", other), compareIcon).OnClick(act(func() {
					if left := a.experiments.record(other); left != nil {
						a.compareTwo(runTarget(*left), runTarget(*r))
					}
				}))
			}
			summary := r.displaySummary()
			uikit.Tip(uikit.Meta(summary).Style(s.MaxWidth(s.Fill), s.SingleLine(true), s.Ellipsis("…")), summary)
		})
		ui.DynamicOn(showRequest.Get, func(show bool) {
			var text, label string
			if show {
				text, label = r.historyRequestText(), locales.Request()
			} else {
				text, label = r.resultText(), locales.RunNumberResult(r.ID)
			}
			d.historyReader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: label,
				RenderFindBar: func(bar ui.Element, find *editor.FindBar) { a.bodyFindBar(bar, find, 0) }}
			requestCodeEditor(d.historyReader)
		})
	})
}

// runTime is when a run happened: the time today, the date before.
func runTime(at time.Time) string {
	at = at.Local()
	if y, m, day := time.Now().Date(); at.Year() == y && at.Month() == m && at.Day() == day {
		return at.Format("15:04:05")
	}
	return at.Format("01-02 15:04")
}

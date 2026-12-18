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
		uikit.CompactButton(locales.ClearFilters()).OnClick(act(func() { *status, *source = "", "" }))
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
func (a *app) rightSidebarRuns(t *ui.Theme) {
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
			ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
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
				row := uikit.ContextMenu(uikit.Tip(uikit.RowButton(locales.RunNumberLabel(r.ID)), r.Summary),
					func(m *ui.Menu) { actionMenu(m, a.runCompareActions(runTarget(r))) })
				if r.ID == d.historyPick {
					uikit.Selected(row, observeValue(func() bool { return !a.windowBehind }).Get)
				}
				row.Children(func() {
					shown := "—"
					if status != 0 {
						shown = strconv.Itoa(status)
					}
					uikit.DataMeta(shown).Style(s.TextColor(uikit.StatusColor(status, t)), s.Width(28))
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
					d.historyPick, d.historyReader = r.ID, nil
				}))
			})
		})
}

// rightSidebarExamples lists the examples saved with a request. Choosing one
// opens it in the request's Examples tab, where it can be edited, mocked or
// sent.
func (a *app) rightSidebarExamples(t *ui.Theme) {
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
				uikit.DataMeta(strconv.Itoa(e.Status)).Style(s.TextColor(uikit.StatusColor(e.Status, t)), s.Width(28))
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

// historyResponse shows a retained run where the response goes, read-only,
// until the reader goes back to the latest response or sends again.
func (a *app) historyResponse(t *ui.Theme, d *requestDocument, r *experimentRecord) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Height(uikit.HeightTabs), s.Padding(0, t.Space(uikit.SpaceM)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center), s.BorderWidth(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(t.Border)).Children(func() {
			uikit.Body(locales.RunNumber(r.ID, runTime(r.At))).Style(s.FontWeight(500), s.FontFeatures("tnum"), s.SingleLine(true))
			uikit.Meta(locales.ReadOnly()).Style(s.Grow(1))
			if f := r.Exchange; f != nil && f.Status != 0 {
				uikit.StatusPill(strconv.Itoa(f.Status), uikit.StatusColor(f.Status, t))
				uikit.Meta(fmt.Sprintf("%d ms", f.Millis)).Style(s.FontFeatures("tnum"))
				uikit.Meta(humanBytes(f.Bytes)).Style(s.FontFeatures("tnum"))
			}
			uikit.Tip(uikit.CompactButton(locales.OpenAsDraft()), locales.OpenThisRunAsA()).OnClick(act(func() {
				a.openRecord(*r)
			}))
		})
		ui.Row().Style(s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
			uikit.Tip(uikit.CompactButton(locales.ShowLatestResponse()), locales.BackToThisRequestS()).OnClick(act(func() {
				d.historyPick, d.historyReader = 0, nil
			}))
			uikit.Tip(uikit.CompactButton(locales.RunDetails()), locales.NotesBaselineAndComparisonIn()).OnClick(act(func() {
				a.openSendHistory(d)
				a.experiments.pick(r.ID)
			}))
			a.experiments.favoriteButton(r.ID)
			ui.Spacer()
			bodyToolButton(locales.FindInText(), locales.FindInText(), searchIcon, false, false, func() { d.historyReader.Run(editor.Find) })
		})
		if r.Outcome != "" || r.Summary != "" {
			uikit.Tip(uikit.Meta(r.Summary).Style(s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.SingleLine(true)), r.Summary)
		}
		if d.historyReader == nil {
			d.historyReader = &editor.State{Buffer: editor.NewBuffer(r.resultText()), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.RunNumberResult(r.ID),
				RenderFindBar: func(bar ui.Element, find *editor.FindBar) { a.bodyFindBar(bar, find, 0) }}
		}
		requestCodeEditor(d.historyReader)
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

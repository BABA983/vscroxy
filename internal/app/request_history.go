package app

import (
	"fmt"
	"strconv"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

var historyStatuses = []string{"All statuses", "2xx", "3xx", "4xx", "5xx", "No response"}
var historySources = []string{"All sources", "Capture-linked", "Authored"}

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

func historyFilters(status, source *string) {
	if *status == "" {
		*status = historyStatuses[0]
	}
	if *source == "" {
		*source = historySources[0]
	}
	uikit.SelectLabels(status, historyStatuses, optionLabel).Label(locales.HistoryStatus()).FillWidth().Shrink(1).MinWidth(0)
	uikit.SelectLabels(source, historySources, optionLabel).Label(locales.HistorySource()).FillWidth().Shrink(1).MinWidth(0)
}

// historyRecords are the retained runs of the request d edits, newest first:
// those sent from the library request it opened, in any session, and those
// sent from this document before it was saved. Never matched by URL.
func (a *app) historyRecords(d *requestDocument) []experimentRecord {
	var records []experimentRecord
	for _, r := range a.experiments.log.Records {
		if (d.assetID != "" && r.Draft.ID == d.assetID || r.DraftKey == d.debugKey) && r.matchesHistory(d.historyStatus, d.historySource) {
			records = append(records, r)
		}
	}
	return records
}

// rightSidebarRuns lists what a saved request has produced: the retained runs
// it was sent as, newest first, with the status and source filters above them.
// Choosing a run shows it read-only in place of the response.
func (a *app) rightSidebarRuns(t *ui.Theme) {
	c := ui.Current()
	d := a.requestDocument
	if d == nil {
		return
	}
	uikit.BodyStrong(locales.RequestHistory())
	records := a.historyRecords(d)
	// The filters are only worth their room once there are runs to narrow,
	// and they stay while a filter is set: a filter that hides everything
	// must stay in reach to be undone.
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(records) > 0 || d.historyStatus != "" || d.historySource != "" {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
			historyFilters(&d.historyStatus, &d.historySource)
		})
	}
	if len(records) == 0 {
		uikit.Hint(locales.NotSentYet())
		return
	}
	for _, r := range records {
		status, millis := 0, 0
		if f := r.Exchange; f != nil {
			status, millis = f.Status, f.Millis
		}
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		row := uikit.ContextMenu(uikit.Tip(uikit.RowButton(c.Key(strconv.Itoa(r.ID)), locales.RunNumberLabel(r.ID)), r.Summary),
			func(m *ui.Menu) { actionMenu(m, a.runCompareActions(runTarget(r))) })
		if r.ID == d.historyPick {
			uikit.Selected(row, !a.windowBehind)
		}
		row.Children(func() {
			shown := "—"
			if status != 0 {
				shown = strconv.Itoa(status)
			}
			uikit.DataMeta(shown).TextColor(uikit.StatusColor(status, t)).Width(28)
			uikit.Body(runTime(r.At)).FontFeatures("tnum").SingleLine().Grow(1).MinWidth(0)
			if r.ID == a.experiments.log.Baseline {
				uikit.Tip(uikit.Glyph(pinIcon), locales.Baseline())
			}
			if status != 0 {
				uikit.Meta(fmt.Sprintf("%d ms", millis)).FontFeatures("tnum")
			}
		})
		if row.Clicked() {
			d.historyPick, d.historyReader = r.ID, nil
		}
	}
}

// rightSidebarExamples lists the examples saved with a request. Choosing one
// opens it in the request's Examples tab, where it can be edited, mocked or
// sent.
func (a *app) rightSidebarExamples(t *ui.Theme) {
	c := ui.Current()
	d := a.requestDocument
	if d == nil {
		return
	}
	uikit.BodyStrong(locales.Examples())
	if len(d.examples) == 0 {
		uikit.Hint(locales.SendTheRequestThenSave())
		return
	}
	for i, e := range d.examples {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		row := uikit.RowButton(c.Key(e.ID), locales.OpenExampleNamed(e.Name))
		if d.composeTab == composeTabExamples && i == d.example {
			uikit.Selected(row, !a.windowBehind)
		}
		row.Children(func() {
			uikit.DataMeta(strconv.Itoa(e.Status)).TextColor(uikit.StatusColor(e.Status, t)).Width(28)
			uikit.Body(e.Name).SingleLine().Grow(1).MinWidth(0)
		})
		if row.Clicked() {
			d.composeTab, d.example, d.exampleEditor = composeTabExamples, i, nil
		}
	}
}

// historyResponse shows a retained run where the response goes, read-only,
// until the reader goes back to the latest response or sends again.
func (a *app) historyResponse(t *ui.Theme, d *requestDocument, r *experimentRecord) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Height(uikit.HeightTabs), s.Padding(0, t.Space(uikit.SpaceM)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center), s.BorderWidth(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(t.Border)).Children(func() {
			uikit.Body(locales.RunNumber(r.ID, runTime(r.At))).FontWeight(500).FontFeatures("tnum").SingleLine()
			uikit.Meta(locales.ReadOnly()).Grow(1)
			if f := r.Exchange; f != nil && f.Status != 0 {
				uikit.StatusPill(strconv.Itoa(f.Status), uikit.StatusColor(f.Status, t))
				uikit.Meta(fmt.Sprintf("%d ms", f.Millis)).FontFeatures("tnum")
				uikit.Meta(humanBytes(f.Bytes)).FontFeatures("tnum")
			}
			if uikit.Tip(uikit.CompactButton(locales.OpenAsDraft()), locales.OpenThisRunAsA()).Clicked() {
				a.openRecord(*r)
				return
			}
			if uikit.RowIconButton(locales.ShowLatestResponse(), locales.BackToThisRequestS(), closeIcon).Clicked() {
				d.historyPick, d.historyReader = 0, nil
			}
		})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))).Children(func() {
			if uikit.Tip(uikit.CompactButton(locales.RunDetails()), locales.NotesBaselineAndComparisonIn()).Clicked() {
				a.openSendHistory(d)
				a.experiments.pick(r.ID)
			}
		})
		if r.Outcome != "" || r.Summary != "" {
			uikit.Tip(uikit.Meta(r.Summary).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).SingleLine(), r.Summary)
		}
		if d.historyReader == nil {
			d.historyReader = &editor.State{Buffer: editor.NewBuffer(r.resultText()), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.RunNumberResult(r.ID)}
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

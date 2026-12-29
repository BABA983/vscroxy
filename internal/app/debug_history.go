package app

import (
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"slices"
	"strings"
	"uuid"

	"github.com/baba983/vscroxy/locales"
	style "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A source is an immutable, bounded capture snapshot. Its identity survives
// checkpoints and session files; a reused numeric ID or URL is not a link.
type debugSource struct {
	Key      string
	Exchange sessionFlow
}

func snapshotDebugFlow(f flow) sessionFlow {
	req, reqSize, reqErr := experimentPayload(f.reqBody, f.reqFile, f.reqSize, f.reqError)
	res, resSize, resErr := experimentPayload(f.resBody, f.resFile, f.resSize, f.resError)
	f.reqBody, f.reqFile, f.reqSize, f.reqError = string(req), "", reqSize, reqErr
	f.resBody, f.resFile, f.resSize, f.resError = string(res), "", resSize, resErr
	f.reqHeader, f.respHeader = f.reqHeader.Clone(), f.respHeader.Clone()
	f.reqTrailer, f.resTrailer = f.reqTrailer.Clone(), f.resTrailer.Clone()
	f.actions = slices.Clone(f.actions)
	return sessionFrom([]flow{f}, nil).Flows[0]
}

func (d *requestDocument) setDebugSource(source *debugSource) {
	d.origin, d.sourceFlow, d.source = source, 0, nil
	if source == nil || source.Exchange.ID == 0 {
		return
	}
	f := source.Exchange.flow()
	d.sourceFlow, d.source = f.id, &f
}

func (r *experimentRecord) keepWire(f flow) bool {
	if r.RunKey == "" || r.RunKey != f.debugRun || len(r.Wire) >= 16 || slices.ContainsFunc(r.Wire, func(w sessionFlow) bool { return w.DebugKey == f.debugKey }) {
		return false
	}
	// A checkpoint writer may still be reading the preceding slice.
	r.Wire = append(slices.Clone(r.Wire), snapshotDebugFlow(f))
	// A proxy-generated 502 is not an upstream HTTP error. Only the exact
	// run's connection evidence can distinguish it from a genuine 502.
	if f.conn.error != "" && (r.Outcome == "Response received" || r.Outcome == "HTTP error response" || r.Outcome == "Checks failed") {
		r.Outcome, r.Summary = "Network error", f.conn.errorStage+": "+f.conn.error
	}
	return true
}

func (a *app) openSendHistory(d *requestDocument) {
	if d.origin != nil && d.assetID == "" {
		a.openDebugHistory(d.origin)
		return
	}
	s := &a.experiments
	s.resetFilters()
	s.assetID = d.assetID
	s.scope, s.draftKey, s.open = nil, d.debugKey, true
	s.picked, s.reader, s.tab = 0, nil, 0
	for _, r := range s.log.Records {
		if s.includes(r) {
			s.pick(r.ID)
			break
		}
	}
	// A historical send opened as a new draft keeps its exact result link,
	// even though future sends belong to the new draft's history.
	if r := s.record(d.experimentID); r != nil && r.DraftKey != "" {
		s.draftKey = r.DraftKey
		s.pick(d.experimentID)
	}
}

func (a *app) openDebugHistory(source *debugSource) {
	if source == nil || source.Key == "" {
		return
	}
	s := &a.experiments
	s.resetFilters()
	s.draftKey, s.assetID = "", ""
	s.scope, s.open, s.picked = source, true, 0
	s.reader, s.sourceComparison = nil, captureAnalysis{}
	s.tab = 2
	for _, r := range s.log.Records {
		if r.Source != nil && r.Source.Key == source.Key {
			s.pick(r.ID)
			break
		}
	}
}

func (s *experimentWorkbench) resetFilters() {
	s.status, s.sourceFilter, s.query, s.favorites = "", "", "", false
}

func (r *experimentRecord) belongsTo(draftKey, assetID string) bool {
	return draftKey != "" && r.DraftKey == draftKey || assetID != "" && r.Draft.ID == assetID
}

func (s *experimentWorkbench) includes(r experimentRecord) bool {
	linked := s.scope == nil && (s.draftKey == "" && s.assetID == "" || r.belongsTo(s.draftKey, s.assetID)) ||
		s.scope != nil && r.Source != nil && r.Source.Key == s.scope.Key
	if !linked || s.favorites && !r.Favorite || !r.matchesHistory(s.status, s.sourceFilter) {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(s.query)); q != "" {
		for _, field := range []string{r.Draft.Name, r.Draft.Method, r.Draft.Protocol, r.Draft.URL, r.Draft.Collection, r.Environment, r.Note} {
			if strings.Contains(strings.ToLower(field), q) {
				return true
			}
		}
		return false
	}
	return true
}

func (a *app) debugDrafts() {
	x := &a.experiments
	ui.Show(observeValue(func() bool { return x.scope == nil }), func() {
		ui.Show(observeValue(func() bool { return x.draftKey != "" || x.assetID != "" }), func() {
			uikit.Meta(locales.OnlyRunsLinkedToThis())
			uikit.SecondaryButton(locales.ShowAllHistory(), sendHistoryIcon).OnClick(act(func() {
				x.draftKey, x.assetID = "", ""
			}))
		})
	}, func() {
		uikit.Body(derive(func() string { return locales.SourceSnapshot(x.scope.Exchange.ID) }).Get).Style(style.FontFeatures("tnum"), style.FontWeight(style.Weight(500)))
		uikit.Meta(locales.OnlyExplicitlyLinkedDraftsAnd())
		// The column's own padding does not reach a stretched control, so the
		// buttons keep the text's edges instead of the panel's.
		inset := uikit.SpaceXS
		uikit.SecondaryButton(locales.InspectSourceCapture(), eyeIcon).Style(style.Margin(0, inset)).
			Disabled(derive(func() bool { return a.sourceCaptureIndex() < 0 }).Get).
			OnClick(act(func() {
				if index := a.sourceCaptureIndex(); index >= 0 {
					x.open = false
					a.inspectCapture(a.flows[index].id)
				}
			}))
		ui.Show(derive(func() bool { return a.sourceCaptureIndex() < 0 }), func() {
			uikit.Meta(locales.OriginalCaptureUnavailableSnapshotRetained())
		})
		uikit.SecondaryButton(locales.ShowAllHistory(), sendHistoryIcon).Style(style.Margin(0, inset)).OnClick(act(func() {
			x.scope, x.draftKey = nil, ""
		}))
		// A section is a heading and its space, not a rule: the column is one
		// surface, and a line under a sentence reads as an underline on it.
		uikit.Body(locales.OpenDrafts()).Style(style.FontWeight(style.Weight(500)), style.Padding(uikit.SpaceS, 0, 0, 0))
		drafts := collectionValues(func() []*requestDocument {
			var linked []*requestDocument
			for _, d := range a.documents {
				if d.origin != nil && x.scope != nil && d.origin.Key == x.scope.Key {
					linked = append(linked, d)
				}
			}
			return linked
		})
		ui.Show(derive(func() bool { return len(drafts()) == 0 }), func() {
			uikit.Caption(locales.NoOpenDraftsForThis())
		})
		ui.For(drafts, func(d *requestDocument) *requestDocument { return d }, func(d *requestDocument) {
			uikit.Tip(uikit.SecondaryButton(d.title(), openIcon).Label(derive(func() string { return locales.OpenLinkedDraft(slices.Index(drafts(), d) + 1) }).Get).Value(d.title()), d.composeMethod+" "+d.composeURL).
				OnClick(act(func() {
					a.activateDocument(d)
					x.open = false
					d.urlInput.Focus()
				}))
		})
		uikit.Body(locales.History()).Style(style.FontWeight(style.Weight(500)), style.Padding(uikit.SpaceS, 0, 0, 0))
	})
}

// sourceCaptureIndex is the live capture a debug source came from, or -1 once
// it has left the list.
func (a *app) sourceCaptureIndex() int {
	x := &a.experiments
	if x.scope == nil {
		return -1
	}
	return slices.IndexFunc(a.flows, func(f flow) bool { return f.debugKey == x.scope.Key })
}

func (a *app) debugWire(r experimentRecord) {
	x := &a.experiments
	if len(r.Wire) == 0 {
		// A run without wire evidence shows its result and nothing about rule
		// outcomes: the missing evidence is not a fact worth a line of its own.
		return
	}
	options := make([]string, len(r.Wire))
	for i, wire := range r.Wire {
		options[i] = fmt.Sprintf("%d · %s · %s · %d · %s", i+1, locales.CaptureNumber(wire.ID), wire.Method, wire.Status, wire.URL)
	}
	x.wire = min(x.wire, len(options)-1)
	choice := ui.NewSignal(options[x.wire])
	ui.Watch(choice.Get, func(v, _ string) {
		if want := options[min(x.wire, len(options)-1)]; v != want {
			x.wire = max(slices.Index(options, v), 0)
			changed()
		}
	})
	uikit.Select(choice, options).Label(locales.RecordedWireExchange()).
		Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.Radius(uikit.RadiusControl))
	effects := derive(func() string {
		wire := r.Wire[min(x.wire, len(r.Wire)-1)]
		if len(wire.Actions) > 0 {
			return strings.Join(wire.Actions, " · ")
		}
		return locales.NoneRecordedOnExchange()
	}).Get

	// The line names what the rules did to the exchange; the tip repeats the
	// effects alone, without the sentence around them.
	uikit.Tip(uikit.Body(derive(func() string { return locales.RecordedInterventions(effects()) }).Get).Style(style.SingleLine(true)), effects)
	uikit.Meta(locales.WireEvidenceNotCurrentRules())
}

func (s *experimentWorkbench) compareSource(r experimentRecord, split *float32) {
	if r.Source == nil || r.Source.Exchange.ID == 0 {
		uikit.Body(locales.ThisRunHasNoRecorded())
		return
	}
	left, right := r.Source.Exchange.flow(), r.compared("")
	left.id, right.id = 1, 2
	s.sourceComparison.compareRows(left, right, [2]string{fmt.Sprintf("Source #%d · snapshot", r.Source.Exchange.ID), fmt.Sprintf("Experiment #%d", r.ID)}, split, nil, nil)
}

func newDebugSource(f flow) *debugSource {
	if f.debugKey == "" {
		f.debugKey = uuid.New().String()
	}
	return &debugSource{Key: f.debugKey, Exchange: snapshotDebugFlow(f)}
}

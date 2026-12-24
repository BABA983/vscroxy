package app

import (
	"cmp"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// sessionColors are the marks an exchange of a session can have.
var sessionColors = []string{"No color", "Red", "Orange", "Yellow", "Green", "Blue", "Purple"}

// sessionSaveAction saves the live capture as a session. It stays available
// wherever a session is offered, not only while the capture page is in front,
// and says why it is unavailable when there is nothing captured.
func (a *app) sessionSaveAction() action {
	return do("session.save", locales.SaveSession(), func() { a.saveSession() }).
		when(len(a.flows) > 0, locales.NoCapturedTrafficToSave())
}

// sessionStage is the one view the sessions page shows: nothing open, a
// session still loading, it and its exchanges, or the comparison of one of
// its exchanges with a base.
type sessionStage struct {
	key   string
	state int
}

const (
	sessionNone = iota
	sessionLoading
	sessionOpen
	sessionComparing
	sessionOverview
)

// sessionStageOf reports which view the sessions page shows and names the
// session it shows: the empty page and a loading session have no name of
// their own beyond the file they open.
func (a *app) sessionStageOf() sessionStage {
	s := &a.sessions
	item := s.current()
	if item == nil || !item.open {
		return sessionStage{}
	}
	if !item.loaded {
		return sessionStage{key: item.key, state: sessionLoading}
	}
	if s.comparing && s.left != nil && len(item.data.Flows) > 0 {
		return sessionStage{key: item.key, state: sessionComparing}
	}
	if item.overview {
		return sessionStage{key: item.key, state: sessionOverview}
	}
	return sessionStage{key: item.key, state: sessionOpen}
}

func (a *app) sessionsView(t *ui.Theme) {
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
		ui.DynamicOn(derive(a.sessionStageOf).Get, func(stage sessionStage) {
			s := &a.sessions
			switch stage.state {
			case sessionNone:
				a.sessionsEmpty(t)
			case sessionLoading:
				a.sessionsLoading(t)
			case sessionComparing:
				a.sessionsComparison(t, s.current())
			case sessionOverview:
				savedOverview(t, s.current())
			default:
				a.sessionsOpen(t, s.current())
			}
		})
	})
}

// sessionsEmpty offers the two things the page is for: opening a saved
// session and saving the capture as one.
func (a *app) sessionsEmpty(t *ui.Theme) {
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		uikit.EmptyState(locales.Sessions(), locales.OpenASessionFileOr(), func() {
			uikit.PrimaryButton(locales.OpenSession()).OnClick(act(func() { a.openSession() }))
			save := a.sessionSaveAction()
			uikit.Tip(uikit.SecondaryButton(save.label).Disabled(!save.enabled), save.hint()).
				OnClick(act(func() {
					if a.sessionSaveAction().enabled {
						a.saveSession()
					}
				}))
		})
	})
}

// sessionsLoading says a session is opening, or why it could not open.
func (a *app) sessionsLoading(t *ui.Theme) {
	item := a.sessions.current()
	if item == nil {
		return
	}
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Show(observeValue(func() bool { return item.saveErr != "" }).Get, func() {
			uikit.ErrorText(observeField(&item.saveErr).Get)
		}, func() {
			uikit.Hint(locales.OpeningSession())
		})
	})
}

// sessionsComparison shows the chosen exchange beside the comparison base.
func (a *app) sessionsComparison(t *ui.Theme, item *savedSession) {
	s := &a.sessions
	if item == nil || s.left == nil || len(item.data.Flows) == 0 {
		return
	}
	uikit.CompactButton(locales.BackToSession()).OnClick(act(func() { s.comparing = false }))
	left, right := *s.left, item.data.Flows[min(item.picked, len(item.data.Flows)-1)].flow()
	left.id, right.id = 1, 2
	s.comparison.compare(left, right, [2]string{s.leftLabel, item.data.Title}, &a.diffSplit, nil, nil)
}

func savedOverview(t *ui.Theme, item *savedSession) {
	ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceM))).Children(func() {
		uikit.CompactButton(locales.BackToSession()).OnClick(act(func() { item.overview = false }))
		uikit.BodyStrong(item.data.Title).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1))
		uikit.Meta(locales.HistoricalReadOnlyPayloads())
	})
	at := func(i int) flow {
		// Summaries don't need the payloads. Avoid decoding saved binary bodies.
		f := item.data.Flows[i]
		f.ReqSize = max(f.ReqSize, len(f.ReqBytes), len(f.ReqBody))
		f.ReqBytes, f.ResBytes = nil, nil
		row := f.flow()
		row.reqWire = f.ReqSize
		return row
	}
	selection := item.overviewState.bind()
	all := overviewRowsAt(len(item.data.Flows), at, overviewWindow{})
	ui.DynamicOn(selection.window.Get, func(w overviewWindow) {
		stats := all
		if !w.from.IsZero() {
			stats = overviewRowsAt(len(item.data.Flows), at, w)
		}
		// A saved capture number can also exist in Live. Stay in the saved reader.
		overviewBody(t, all, stats, selection, locales.OverviewScopeSession(all.captures), func(row overviewRequest) {
			item.picked, item.reveal, item.overview = row.index, false, false
			if !item.data.Flows[row.index].matches(item.data.Notes, item.query) {
				item.query = ""
			}
		})
	})
}

// sessionsOpen is a loaded session: its title and notes, its exchanges and
// the one chosen.
func (a *app) sessionsOpen(t *ui.Theme, item *savedSession) {
	s := &a.sessions
	if item == nil {
		return
	}
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.End)).Children(func() {
		// Labels above the fields: the title and the notes read as two
		// named fields, not as unlabelled boxes side by side.
		label := func(text string) {
			uikit.Meta(text).Style(style.SingleLine(true))
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			label(locales.Session())
			title := uikit.Input(bindField(&item.data.Title))
			title.Placeholder(locales.SessionTitle()).OnChange(func() { item.persist(a.invalidate) })
			title.Label(locales.SessionTitle())
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			label(locales.SessionNotes2())
			notes := uikit.Input(bindField(&item.data.Notes))
			notes.Placeholder(locales.SessionNotes()).OnChange(func() { item.persist(a.invalidate) })
			notes.Label(locales.SessionNotes2())
		})
		ui.Row().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
			uikit.Meta(locales.HistoricalReadOnlyPayloads())
			uikit.CompactButton(locales.ExportSession()).OnClick(act(func() {
				data, err := json.Marshal(item.data)
				if err != nil {
					s.problem = err.Error()
					return
				}
				a.reviewExport(locales.ExportSession2(), brand.Name+"-session.json", data, []string{locales.HistoryShareScope(strconv.Itoa(len(item.data.Flows)))})
			}))
			confirm := ui.NewSignal(false)
			uikit.Tip(uikit.CompactButton(locales.ReproBundle()).Label(locales.ReproBundleTip()), locales.ReproBundleTip()).
				OnClick(func() { confirm.Set(true) })
			uikit.ConfirmDialog(confirm, func() uikit.ConfirmOptions {
				return uikit.ConfirmOptions{
					Title: locales.ExportReproBundle(), Severity: uikit.SeverityWarning,
					Message: locales.HistoryShareScope(strconv.Itoa(len(item.data.Flows))) + "\n" + locales.ReproShareWarning(),
					Primary: locales.ExportReproBundle(), Cancel: locales.Cancel(),
					OnPrimary: act(func() { confirm.Set(false); a.exportReproBundle(item) }),
				}
			})
			uikit.MoreMenu(locales.SavedSession()+" · "+locales.More(), func(m *ui.Menu) {
				m.Item(locales.DeleteSession()).OnClick(act(func() { a.confirmDeleteSession(item) }))
			})
		})
	})
	ui.Show(observeValue(func() bool { return s.problem != "" }).Get, func() {
		uikit.ErrorText(observeField(&s.problem).Get).Style(style.Padding(t.Space(uikit.SpaceM)))
	})
	ui.Show(observeValue(func() bool { return item.saveErr != "" }).Get, func() {
		uikit.ErrorText(observeField(&item.saveErr).Get).Style(style.Padding(t.Space(uikit.SpaceM)))
	})
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		a.sessionExchanges(t, item)
		ui.Divider().Style(style.Width(1), style.Height(style.Fill))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
			ui.DynamicOn(derive(func() sessionDetailKey { return item.detailKey() }).Get, func(sessionDetailKey) {
				a.sessionDetail(t, item)
			})
		})
	})
}

// sessionDetailKey names what the chosen exchange shows: the session it
// belongs to, the exchange, the side of it, the part of that side, and
// whether credentials are revealed. The session is part of the key because
// two sessions read alike at their first exchange: without it, choosing
// another session kept the first one's detail, and its annotations landed
// in that session's file.
type sessionDetailKey struct {
	session         string
	flow, side, tab int
	reveal          bool
}

func (item *savedSession) detailKey() sessionDetailKey {
	return sessionDetailKey{session: item.key, flow: item.picked, side: item.side, tab: item.tab, reveal: item.reveal}
}

// sessionExchangeRows are the exchanges the query leaves, pinned first and
// otherwise in their recorded order.
func sessionExchangeRows(item *savedSession) []int {
	rows := make([]int, len(item.data.Flows))
	for i := range rows {
		rows[i] = i
	}
	slices.SortStableFunc(rows, func(i, j int) int {
		if item.data.Flows[i].Pinned == item.data.Flows[j].Pinned {
			return 0
		}
		if item.data.Flows[i].Pinned {
			return -1
		}
		return 1
	})
	return slices.DeleteFunc(rows, func(i int) bool { return !item.data.Flows[i].matches(item.data.Notes, item.query) })
}

// sessionExchanges is the session's search and its exchange list; the chosen
// exchange's places are the model's picked index.
func (a *app) sessionExchanges(t *ui.Theme, item *savedSession) {
	ui.Column().Style(style.Width(derive(func() float32 { return min(340, a.contentWidth()*0.36) }).Get), style.Height(style.Fill), style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		query := uikit.Input(bindField(&item.query))
		query.Placeholder(locales.UrlStatusOrNote()).Label(locales.SearchSession()).Style(style.Width(style.Fill))
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			uikit.Meta(derive(func() string { return locales.ExchangesCount(len(item.data.Flows)) }).Get)
			ui.Spacer()
			uikit.CompactButton(locales.SavedSessionOverview()).OnClick(act(func() { item.overview = true }))
		})
		uikit.DataList(collectionValues(func() []int { return sessionExchangeRows(item) }), func(i int) int { return i }, func(i int, row ui.ListRow) {
			a.sessionExchangeRow(t, item, i)
		}).Select(bindField(&item.picked)).Label(locales.SearchSession()).Style(style.Grow(1), style.MinHeight(0)).
			// Choosing another exchange hides the credentials again.
			OnChange(act(func() { item.reveal = false }))
		ui.Show(derive(func() bool { return len(sessionExchangeRows(item)) == 0 }).Get, func() {
			uikit.Hint(locales.NoMatchingExchanges())
		})
	})
}

// sessionExchangeRow is one exchange in the session's list: its method,
// status, URL and color, and the chosen one takes the selection look.
func (a *app) sessionExchangeRow(t *ui.Theme, item *savedSession, i int) {
	f := item.data.Flows[i]
	row := ui.Row().Key(strconv.Itoa(i)).Style(style.Height(uikit.HeightBar), style.Width(style.Fill), style.Padding(0, uikit.ControlPaddingXSmall),
		style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center), style.Radius(uikit.RadiusControl), style.TextColor(style.Palette.Text),
		style.Hover(style.Background(uikit.WashHover)), style.Pressed(style.Background(uikit.P.MutedPressed)))
	uikit.Tip(row, f.URL)
	row.Label(locales.ReadExchange(f.ID))
	row.Children(func() {
		ui.Show(derive(func() bool { return item.data.Flows[i].Pinned }).Get, func() {
			uikit.Glyph(pinIcon)
		})
		uikit.DataMeta(cmp.Or(f.Method, "—")).Style(style.Width(46), style.TextColor(uikit.P.MethodColor(f.Method)))
		status, ink := strconv.Itoa(f.Status), uikit.P.StatusColor(f.Status)
		if f.ConnectionError != "" {
			status, ink = locales.Failed(), style.Palette.Danger
		} else if f.Status == 0 {
			status = "—"
		}
		uikit.Caption(status).Style(style.Width(uikit.HeightBar), style.TextColor(ink))
		uikit.Meta(cmp.Or(f.URL, f.Path)).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		ui.Show(derive(func() bool {
			_, ok := highlightColor(item.data.Flows[i].Color)
			return ok
		}).Get,

			func() {
				uikit.Tip(ui.Box().Style(style.Width(8), style.Height(8), style.Radius(uikit.RadiusRound),
					style.Background(derive(func() style.Color {
						dot, _ := highlightColor(item.data.Flows[i].Color)
						return dot
					}).Get)), derive(func() string { return item.data.Flows[i].Color }).Get)
			})
	})
}

func (a *app) sessionDetail(t *ui.Theme, item *savedSession) {
	if len(item.data.Flows) == 0 {
		notes := uikit.Input(bindField(&item.data.Notes))
		notes.Placeholder(locales.SessionNotes()).Label(locales.SessionNotes2()).OnChange(func() { item.persist(a.invalidate) })
		uikit.EmptyState(locales.EmptySession(), locales.ThisSavedSessionContainsNo(), nil)
		return
	}
	f := &item.data.Flows[min(item.picked, len(item.data.Flows)-1)]
	s := &a.sessions
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		useAsLeft := func() {
			left := f.flow()
			s.left, s.leftLabel = &left, item.data.Title
			s.comparison = captureAnalysis{}
		}
		ui.Show(observeValue(func() bool { return s.left != nil }).Get, func() {
			uikit.PrimaryButton(locales.CompareWithBase()).OnClick(act(func() {
				s.comparing, s.comparison = true, captureAnalysis{}
			}))
			uikit.SecondaryButton(locales.SetAsComparisonBase()).OnClick(act(func() { useAsLeft() }))
		}, func() {
			uikit.PrimaryButton(locales.SetAsComparisonBase()).OnClick(act(func() { useAsLeft() }))
		})
		uikit.MoreMenu(locales.SessionActions(), func(m *ui.Menu) {
			label := locales.Pin()
			if f.Pinned {
				label = locales.Unpin()
			}
			m.Item(label).OnClick(act(func() {
				f.Pinned = !f.Pinned
				item.persist(a.invalidate)
			}))
			label = locales.RevealCredentials()
			if item.reveal {
				label = locales.HideCredentials()
			}
			m.Item(label).OnClick(act(func() { item.reveal = !item.reveal }))
		})
	})
	uikit.Tip(uikit.Meta(f.URL).Style(style.Padding(0, t.Space(uikit.SpaceM)), style.SingleLine(true)), f.URL)
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.End)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			uikit.Meta(locales.SessionExchangeNote()).Style(style.SingleLine(true))
			note := uikit.Input(bindField(&f.Note))
			note.Placeholder(locales.AddANote()).Label(locales.SessionExchangeNote()).OnChange(func() { item.persist(a.invalidate) })
		})
		ui.Column().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			uikit.MenuSelect(optionLabel(cmp.Or(f.Color, "No color")), func(m *ui.Menu) {
				for _, color := range sessionColors {
					m.Item(optionLabel(color)).OnClick(act(func() {
						f.Color = color
						if color == "No color" {
							f.Color = ""
						}
						item.persist(a.invalidate)
					}))
				}
			}).Label(locales.SessionColor()).Style(style.Width(90))
		})
	})
	// The exchange is the outer choice, as a request's own tabs are: Tabs
	// choose which side of the exchange is shown, and the sub-tabs inside it
	// choose the part of that side.
	uikit.TabStrip(func() {
		uikit.Tabs(bindField(&item.side), "", locales.Request(), locales.Response())
	}).Style(style.Width(style.Fill), style.Padding(0, t.Space(uikit.SpaceM)))
	ui.Divider()
	headers := locales.RequestHeadersLabel()
	if item.side == 1 {
		headers = locales.ResponseHeadersLabel()
	}
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Tabs(bindField(&item.tab), "Session exchange", headers, locales.Body(), locales.MessagesTab(), locales.Connection())
	})
	a.sessionPayload(item)
}

// sessionPayload is the chosen part of the chosen exchange, read-only.
func (a *app) sessionPayload(item *savedSession) {
	f := &item.data.Flows[min(item.picked, len(item.data.Flows)-1)]
	body, block, headers, trailers := f.ReqBody, f.ReqHeaders, f.ReqHeader, f.ReqTrailer
	if item.side == 1 {
		body, block, headers, trailers = f.ResBody, f.ResHeaders, f.RespHeader, f.ResTrailer
	}
	wire := f.flow()
	text := wire.body(item.side == 1)
	switch item.tab {
	case 0:
		var lines []string
		pairs := headerPairs(block, headers)
		pairs = append(pairs, headerPairs("", trailers)...)
		for _, pair := range pairs {
			value := pair.Value
			if !item.reveal && sensitiveHeader(pair.Name) {
				value = locales.MaskedValueShort()
			}
			lines = append(lines, pair.Name+": "+value)
		}
		text = strings.Join(lines, "\n")
		if text == "" {
			text = "No headers recorded"
		}
	case 2:
		var lines []string
		for _, fr := range item.data.Frames[f.ID] {
			payload := fr.Data
			if len(fr.Payload) > 0 {
				payload = fmt.Sprintf("%x", fr.Payload)
			}
			lines = append(lines, fmt.Sprintf("%s · %s · %s\n%s", fr.Direction, fr.Kind, fr.EventName, payload))
		}
		text = strings.Join(lines, "\n\n")
	case 3:
		text = wire.connectionDiagnostics()
	default:
		if body != "" {
			text = body
		}
	}
	if !utf8.ValidString(text) {
		text = hex.Dump([]byte(text))
	}
	item.reader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.SessionPayload()}
	requestCodeEditor(item.reader)
}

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

// sessionSaveAction saves the live capture as a session. It stays available
// wherever a session is offered, not only while the capture page is in front,
// and says why it is unavailable when there is nothing captured.
func (a *app) sessionSaveAction() action {
	return do("session.save", locales.SaveSession(), func() { a.saveSession() }).
		when(len(a.flows) > 0, locales.NoCapturedTrafficToSave())
}

func (a *app) sessionsView(t *ui.Theme) {
	c := ui.Current()
	s := &a.sessions
	item := s.current()
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if item == nil || !item.open {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				uikit.EmptyState(locales.Sessions(), locales.OpenASessionFileOr(), func() {
					if uikit.PrimaryButton(locales.OpenSession()).Clicked() {
						a.openSession()
					}
					save := a.sessionSaveAction()
					if uikit.Tip(uikit.SecondaryButton(save.label).Disabled(!save.enabled), save.hint()).Clicked() && save.enabled {
						save.run()
					}
				})
			})
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !item.loaded {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				if item.saveErr != "" {
					uikit.ErrorText(item.saveErr)
				} else {
					uikit.Hint(locales.OpeningSession())
				}
			})
			return
		}
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.End)).Children(func() {
			// Labels above the fields: the title and the notes read as two
			// named fields, not as unlabelled boxes side by side.
			label := func(text string) {
				uikit.Meta(text).SingleLine()
			}
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			title := ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS)))
			title.Children(func() {
				label(locales.Session())
				if uikit.Input(&item.data.Title).Label(locales.SessionTitle()).Placeholder(locales.SessionTitle()).Changed() {
					item.persist(a.invalidate)
				}
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			notes := ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS)))
			notes.Children(func() {
				label(locales.SessionNotes2())
				if uikit.Input(&item.data.Notes).Label(locales.SessionNotes2()).Placeholder(locales.SessionNotes()).Changed() {
					item.persist(a.invalidate)
				}
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
				uikit.Meta(locales.HistoricalReadOnlyPayloads())
				if uikit.CompactButton(locales.Delete2()).Clicked() {
					a.confirmDeleteSession(item)
				}
				if uikit.Tip(uikit.CompactButton(locales.ReproBundle()).Label(locales.ReproBundleTip()), locales.ReproBundleTip()).Clicked() {
					a.exportReproBundle(item)
				}
				if uikit.CompactButton(locales.ExportSession()).Clicked() {
					data, err := json.Marshal(item.data)
					if err != nil {
						s.problem = err.Error()
					} else {
						a.reviewExport(locales.ExportSession2(), brand.Name+"-session.json", data, nil)
					}
				}
			})
		})
		for _, problem := range []string{s.problem, item.saveErr} {
			if problem != "" {
				uikit.ErrorText(problem).Padding(t.Space(uikit.SpaceM))
			}
		}
		if s.comparing && s.left != nil && len(item.data.Flows) > 0 {
			if uikit.CompactButton(locales.BackToSession()).Clicked() {
				s.comparing = false
			}
			left, right := *s.left, item.data.Flows[item.picked].flow()
			left.id, right.id = 1, 2
			s.comparison.compare(left, right, [2]string{s.leftLabel, item.data.Title}, &a.diffSplit, nil, nil)
			return
		}
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			// TODO(mygo 1.0): .Width(min(340, a.contentWidth()*0.36)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(min(340, a.contentWidth()*0.36)), style.Height(style.Fill), style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Input(&item.query).Label(locales.SearchSession()).Placeholder(locales.UrlStatusOrNote()).FillWidth()
				uikit.Meta(locales.ExchangesCount(len(item.data.Flows)))
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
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
					matched := 0
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, i := range rows {
						f := item.data.Flows[i]
						if !f.matches(item.data.Notes, item.query) {
							continue
						}
						matched++
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						row := uikit.Tip(uikit.RowButton(c.Key(strconv.Itoa(i)), locales.ReadExchange(f.ID)).Height(uikit.HeightBar).FillWidth(), f.URL)
						if item.picked == i {
							uikit.Selected(row, !a.windowBehind)
						}
						row.Children(func() {
							if f.Pinned {
								uikit.Glyph(pinIcon)
							}
							uikit.DataMeta(cmp.Or(f.Method, "—")).Width(46).TextColor(uikit.MethodColor(f.Method, t))
							uikit.Caption(strconv.Itoa(f.Status)).Width(30).TextColor(uikit.StatusColor(f.Status, t))
							uikit.Meta(cmp.Or(f.URL, f.Path)).SingleLine().Grow(1).MinWidth(0)
							if dot, ok := highlightColor(f.Color); ok {
								// TODO(mygo 1.0): .Background(dot) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								uikit.Tip(ui.Box().Size(8, 8).Style(style.Radius(uikit.RadiusControl), style.Background(dot)), f.Color)
							}
						})
						if row.Clicked() {
							item.picked, item.reveal, item.reader = i, false, nil
						}
					}
					if matched == 0 {
						uikit.Hint(locales.NoMatchingExchanges())
					}
				})
			})
			ui.Divider().Style(style.Width(1), style.Height(style.Fill))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() { a.sessionDetail(t, item) })
		})
	})
}

func (a *app) sessionDetail(t *ui.Theme, item *savedSession) {
	if len(item.data.Flows) == 0 {
		if uikit.Input(&item.data.Notes).Label(locales.SessionNotes2()).Placeholder(locales.SessionNotes()).Changed() {
			item.persist(a.invalidate)
		}
		uikit.EmptyState(locales.EmptySession(), locales.ThisSavedSessionContainsNo(), nil)
		return
	}
	f := &item.data.Flows[item.picked]
	s := &a.sessions
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		useAsLeft := func() {
			left := f.flow()
			s.left, s.leftLabel = &left, item.data.Title
			s.comparison = captureAnalysis{}
		}
		if s.left != nil {
			if uikit.PrimaryButton(locales.CompareWithBase()).Clicked() {
				s.comparing, s.comparison = true, captureAnalysis{}
			}
			if uikit.SecondaryButton(locales.SetAsComparisonBase()).Clicked() {
				useAsLeft()
			}
		} else {
			if uikit.PrimaryButton(locales.SetAsComparisonBase()).Clicked() {
				useAsLeft()
			}
		}
		uikit.MoreMenu(locales.SessionActions(), func(m *ui.Menu) {
			label := locales.Pin()
			if f.Pinned {
				label = locales.Unpin()
			}
			if m.Item(label).Chosen() {
				f.Pinned = !f.Pinned
				item.persist(a.invalidate)
			}
			label = locales.RevealCredentials()
			if item.reveal {
				label = locales.HideCredentials()
			}
			if m.Item(label).Chosen() {
				item.reveal, item.reader = !item.reveal, nil
			}
		})
	})
	uikit.Tip(uikit.Meta(f.URL).Padding(0, t.Space(uikit.SpaceM)).SingleLine(), f.URL)
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.End)).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		note := ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceXS)))
		note.Children(func() {
			uikit.Meta(locales.SessionExchangeNote()).SingleLine()
			if uikit.Input(&f.Note).Label(locales.SessionExchangeNote()).Placeholder(locales.AddANote()).Changed() {
				item.persist(a.invalidate)
			}
		})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		color := ui.Column().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceXS)))
		color.Children(func() {
			uikit.MenuSelect(cmp.Or(f.Color, "No color"), func(m *ui.Menu) {
				for _, color := range []string{"No color", "Red", "Orange", "Yellow", "Green", "Blue", "Purple"} {
					if m.Item(color).Chosen() {
						f.Color = color
						if color == "No color" {
							f.Color = ""
						}
						item.persist(a.invalidate)
					}
				}
			}).Label(locales.SessionColor()).Width(90)
		})
	})
	// The exchange is the outer choice, as a request's own tabs are: Tabs
	// choose which side of the exchange is shown, and the sub-tabs inside it
	// choose the part of that side.
	side := item.side
	uikit.TabStrip(func() {
		uikit.Tabs(&item.side, "", locales.Request(), locales.Response())
	}).FillWidth().Padding(0, t.Space(uikit.SpaceM))
	if item.side != side {
		item.reader = nil
	}
	ui.Divider()
	headers := locales.RequestHeadersLabel()
	if item.side == 1 {
		headers = locales.ResponseHeadersLabel()
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	ui.Row().Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)).Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		if uikit.SubTabs(&item.tab, "Session exchange", headers, locales.Body(), locales.MessagesTab(), locales.Connection()).Changed() {
			item.reader = nil
		}
	})
	if item.reader == nil {
		body, block, headers, trailers := f.ReqBody, f.ReqHeaders, f.ReqHeader, f.ReqTrailer
		if item.side == 1 {
			body, block, headers, trailers = f.ResBody, f.ResHeaders, f.RespHeader, f.ResTrailer
		}
		wire := f.flow()
		text := wire.body(item.side == 1)
		if item.tab == 0 {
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
		} else if item.tab == 2 {
			var lines []string
			for _, fr := range item.data.Frames[f.ID] {
				payload := fr.Data
				if len(fr.Payload) > 0 {
					payload = fmt.Sprintf("%x", fr.Payload)
				}
				lines = append(lines, fmt.Sprintf("%s · %s · %s\n%s", fr.Direction, fr.Kind, fr.EventName, payload))
			}
			text = strings.Join(lines, "\n\n")
		} else if item.tab == 3 {
			text = wire.connectionDiagnostics()
		} else if body != "" {
			text = body
		}
		if !utf8.ValidString(text) {
			text = hex.Dump([]byte(text))
		}
		item.reader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.SessionPayload()}
	}
	requestCodeEditor(item.reader)
}

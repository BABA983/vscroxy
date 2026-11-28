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

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (a *app) sessionsView(c *ui.Context, t *ui.Theme) {
	s := &a.sessions
	item := s.current()
	ui.Column(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		ui.ScrollHorizontal(c).Height(uikit.HeightTabs).FillWidth().Children(func() {
			ui.Row(c).FillHeight().AlignItems(ui.Center).Children(func() {
				for _, doc := range s.items {
					if !doc.open {
						continue
					}
					ui.Row(c.Key(doc.key)).FillHeight().AlignItems(ui.Center).Children(func() {
						if uikit.ToolbarButton(c, locales.SessionNamed(doc.data.Title), locales.HistoricalSessionReadOnlyPayloads(), doc == item).Children(func() {
							uikit.Glyph(c, clockIcon)
							uikit.Body(c, doc.data.Title).SingleLine().MaxWidth(220)
						}).Clicked() {
							a.selectSession(doc.key)
						}
						if uikit.IconButton(c, locales.CloseSessionNamed(doc.data.Title), locales.CloseTabKeepTheSaved(), closeIcon).Clicked() {
							s.closeTab(doc.key)
						}
					})
				}
			})
		})
		ui.Divider(c)
		if item == nil || !item.open {
			ui.Column(c).Grow(1).Center().Children(func() {
				uikit.EmptyState(c, locales.Sessions(), locales.OpenASessionFileOr(), func() {
					if uikit.PrimaryButton(c, locales.OpenSession()).Clicked() {
						a.openSession()
					}
				})
			})
			return
		}
		if !item.loaded {
			ui.Column(c).Grow(1).Center().Children(func() {
				if item.saveErr != "" {
					uikit.ErrorText(c, item.saveErr)
				} else {
					uikit.Hint(c, locales.OpeningSession())
				}
			})
			return
		}
		ui.Row(c).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceL)).AlignItems(ui.End).Children(func() {
			// Labels above the fields: the title and the notes read as two
			// named fields, not as unlabelled boxes side by side.
			label := func(text string) {
				uikit.Meta(c, text).SingleLine()
			}
			title := ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(uikit.SpaceXS))
			title.Children(func() {
				label(locales.Session())
				if uikit.Input(c, &item.data.Title).Label(locales.SessionTitle()).Placeholder(locales.SessionTitle()).Changed() {
					item.persist(a.invalidate)
				}
			})
			notes := ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(uikit.SpaceXS))
			notes.Children(func() {
				label(locales.SessionNotes2())
				if uikit.Input(c, &item.data.Notes).Label(locales.SessionNotes2()).Placeholder(locales.SessionNotes()).Changed() {
					item.persist(a.invalidate)
				}
			})
			ui.Row(c).Shrink(0).Gap(t.Space(uikit.SpaceS)).AlignItems(ui.Center).Children(func() {
				uikit.Meta(c, locales.HistoricalReadOnlyPayloads())
				if uikit.CompactButton(c, locales.Delete2()).Clicked() {
					a.confirmDeleteSession(item)
				}
				if uikit.Tip(c, uikit.CompactButton(c, locales.ReproBundle()).Label(locales.ReproBundleTip()), locales.ReproBundleTip()).Clicked() {
					a.exportReproBundle(item)
				}
				if uikit.CompactButton(c, locales.ExportSession()).Clicked() {
					data, err := json.Marshal(item.data)
					if err != nil {
						s.problem = err.Error()
					} else {
						a.reviewExport(locales.ExportSession2(), "vscroxy-session.json", data, nil)
					}
				}
			})
		})
		for _, problem := range []string{s.problem, item.saveErr} {
			if problem != "" {
				uikit.ErrorText(c, problem).Padding(t.Space(uikit.SpaceM))
			}
		}
		if s.comparing && s.left != nil && len(item.data.Flows) > 0 {
			if uikit.CompactButton(c, locales.BackToSession()).Clicked() {
				s.comparing = false
			}
			left, right := *s.left, item.data.Flows[item.picked].flow()
			left.id, right.id = 1, 2
			s.comparison.compare(c, left, right, [2]string{s.leftLabel, item.data.Title}, &a.diffSplit, nil)
			return
		}
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(min(340, a.contentWidth(c)*0.36)).FillHeight().Padding(t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceXS)).Children(func() {
				uikit.Input(c, &item.query).Label(locales.SearchSession()).Placeholder(locales.UrlStatusOrNote()).FillWidth()
				uikit.Meta(c, locales.ExchangesCount(len(item.data.Flows)))
				ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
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
					for _, i := range rows {
						f := item.data.Flows[i]
						if !f.matches(item.data.Notes, item.query) {
							continue
						}
						matched++
						row := uikit.Tip(c, uikit.RowButton(c.Key(strconv.Itoa(i)), locales.ReadExchange(f.ID)).Height(uikit.HeightBar).FillWidth(), f.URL)
						if item.picked == i {
							uikit.Selected(c, row, !a.windowBehind)
						}
						row.Children(func() {
							if f.Pinned {
								uikit.Glyph(c, pinIcon)
							}
							uikit.DataMeta(c, cmp.Or(f.Method, "—")).Width(46).TextColor(uikit.MethodColor(f.Method, t))
							uikit.Caption(c, strconv.Itoa(f.Status)).Width(30).TextColor(uikit.StatusColor(f.Status, t))
							uikit.Meta(c, cmp.Or(f.URL, f.Path)).SingleLine().Grow(1).MinWidth(0)
							if dot, ok := highlightColor(f.Color); ok {
								uikit.Tip(c, ui.Box(c).Size(8, 8).Radius(uikit.RadiusControl).Background(dot), f.Color)
							}
						})
						if row.Clicked() {
							item.picked, item.reveal, item.reader = i, false, nil
						}
					}
					if matched == 0 {
						uikit.Hint(c, locales.NoMatchingExchanges())
					}
				})
			})
			ui.Divider(c).Width(1).FillHeight()
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() { a.sessionDetail(c, t, item) })
		})
	})
}

func (a *app) sessionDetail(c *ui.Context, t *ui.Theme, item *savedSession) {
	if len(item.data.Flows) == 0 {
		if uikit.Input(c, &item.data.Notes).Label(locales.SessionNotes2()).Placeholder(locales.SessionNotes()).Changed() {
			item.persist(a.invalidate)
		}
		uikit.EmptyState(c, locales.EmptySession(), locales.ThisSavedSessionContainsNo(), nil)
		return
	}
	f := &item.data.Flows[item.picked]
	s := &a.sessions
	ui.Row(c).Padding(t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
		useAsLeft := func() {
			left := f.flow()
			s.left, s.leftLabel = &left, item.data.Title
			s.comparison = captureAnalysis{}
		}
		if s.left != nil {
			if uikit.PrimaryButton(c, locales.CompareWithBase()).Clicked() {
				s.comparing, s.comparison = true, captureAnalysis{}
			}
			if uikit.SecondaryButton(c, locales.SetAsComparisonBase()).Clicked() {
				useAsLeft()
			}
		} else {
			if uikit.PrimaryButton(c, locales.SetAsComparisonBase()).Clicked() {
				useAsLeft()
			}
		}
		uikit.MoreMenu(c, locales.SessionActions(), func(m *ui.Menu) {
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
	uikit.Tip(c, uikit.Meta(c, f.URL).Padding(0, t.Space(uikit.SpaceM)).SingleLine(), f.URL)
	ui.Row(c).Padding(t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.End).Children(func() {
		note := ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(uikit.SpaceXS))
		note.Children(func() {
			uikit.Meta(c, locales.SessionExchangeNote()).SingleLine()
			if uikit.Input(c, &f.Note).Label(locales.SessionExchangeNote()).Placeholder(locales.AddANote()).Changed() {
				item.persist(a.invalidate)
			}
		})
		color := ui.Column(c).Shrink(0).Gap(t.Space(uikit.SpaceXS))
		color.Children(func() {
			uikit.MenuSelect(c, cmp.Or(f.Color, "No color"), func(m *ui.Menu) {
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
	uikit.TabStrip(c, func() {
		uikit.Tabs(c, &item.side, "", locales.Request(), locales.Response())
	}).FillWidth().Padding(0, t.Space(uikit.SpaceM))
	if item.side != side {
		item.reader = nil
	}
	ui.Divider(c)
	headers := locales.RequestHeadersLabel()
	if item.side == 1 {
		headers = locales.ResponseHeadersLabel()
	}
	ui.Row(c).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceM)).Children(func() {
		if uikit.SubTabs(c, &item.tab, "Session exchange", headers, locales.Body(), locales.MessagesTab(), locales.Connection()).Changed() {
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
	requestCodeEditor(c, item.reader)
}

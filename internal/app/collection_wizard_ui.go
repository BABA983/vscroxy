package app

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

func collectionSteps() []string {
	return []string{locales.Scope(), locales.Endpoints(), locales.Variables(), locales.Structure(), locales.Examples(), locales.Done()}
}

func (a *app) collectionWizardModal() {
	c := ui.Current()
	size := c.Size()
	w := &a.collectionUI
	open := observeField(&w.open)
	// A press outside must not discard six steps of draft edits: it puts the
	// dialog back, while Cancel, Create and Escape close it for good.
	ui.Watch(open.Get, func(v, _ bool) {
		if !v && w.open {
			open.Set(true)
		}
	})
	uikit.Modal(open, locales.CreateCollection2(), func() {
		steps := collectionSteps()
		cancel := act(func() { w.open = false })
		uikit.DialogColumn(1080).OverlayShortcut(0, ui.KeyEscape, cancel).Style(s.Height(func() float32 { return min(620, size.Get().Height-100) }),
			s.Gap(uikit.SpaceL)).Children(func() {
			uikit.DialogTitle(locales.CreateCollection2())
			// The steps above stay; the one on carries the accent.
			ui.Row().Style(s.Gap(uikit.SpaceM), s.Width(s.Fill)).Children(func() {
				for i, label := range steps {
					ui.Row().Key(label).Style(s.Grow(1), s.Gap(uikit.SpaceM), s.Height(36), s.Align(s.Center),
						s.Dynamic(func() s.Attr {
							if i == w.step {
								return s.BorderColor(s.Palette.Accent)
							}
							return s.BorderColor(s.Palette.Border)
						}), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Box().Style(s.Width(22), s.Height(22), s.Radius(uikit.RadiusRound), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Align(s.Center), s.Justify(s.Center),
							s.Dynamic(func() s.Attr {
								switch {
								case i < w.step:
									// Passed steps are the only green in the
									// wizard; the step you are on is ink.
									return s.Background(s.Palette.Success)
								case i == w.step:
									return s.Background(s.Palette.Accent)
								}
								return s.Background(s.Palette.Surface)
							})).Children(func() {
							uikit.Caption(func() string {
								if i < w.step {
									return "✓"
								}
								return strconv.Itoa(i + 1)
							}).Style(s.Dynamic(func() s.Attr {
								if i <= w.step {
									return s.TextColor(s.Palette.AccentText)
								}
								return s.TextColor(s.Palette.TextMuted)
							}))
						})
						uikit.Body(label).Style(s.SingleLine(true), s.Dynamic(func() s.Attr {
							if i == w.step {
								return s.TextColor(s.Palette.Accent)
							}
							return s.TextColor(s.Palette.TextMuted)
						}))
					})
				}
			})
			body := ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(uikit.SpaceXL), s.Align(s.Stretch))
			body.Disabled(observeValue(func() bool { return w.building != nil }).Get)
			body.Children(func() {
				// A step's editor is made as the step changes; its fields
				// are the draft's, so typing in one never remakes it.
				ui.DynamicOn(observeField(&w.step).Get, func(step int) {
					uikit.PaneScroll().Key("settings-"+strconv.Itoa(step)).Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Gap(uikit.SpaceL)).Children(func() {
						switch step {
						case 0:
							a.collectionScopeEditor()
						case 1:
							a.collectionEndpointsEditor()
						case 2:
							a.collectionVariablesEditor()
						case 3:
							a.collectionStructureEditor()
						case 4:
							a.collectionExamplesEditor()
						case 5:
							uikit.DialogTitle(locales.ReadyToCreate())
							n, examples := 0, 0
							for _, g := range w.groups {
								if g.include {
									n++
									for _, i := range g.flows {
										if w.examples[i] {
											examples++
										}
									}
								}
							}
							uikit.Body(locales.RequestsAndExamples(n, examples))
							uikit.Body(locales.CollectionLabel(cmp.Or(w.destination, w.name)))
							uikit.Body(locales.EnvironmentLabel(w.environmentLabel()))
							uikit.Checkbox(bindField(&w.generateAPI), locales.AlsoGenerateOpenApiDraft())
							uikit.Hint(locales.TheApiDraftOpensIn())
							uikit.Hint(locales.RequestsAndExamplesMayContain())
						}
					})
					a.collectionWizardPreview(step)
				})
			})
			ui.Show(observeValue(func() bool { return w.problem != "" }), func() {
				uikit.ErrorText(observeField(&w.problem).Get)
			})
			uikit.DialogFooter().Children(func() {
				uikit.Meta(derive(func() string {
					if w.building != nil {
						return locales.PreparingRequests()
					}
					return locales.NothingSavedUntilCreate()
				}).Get).Style(s.Grow(1))
				uikit.SecondaryButton(locales.Cancel()).OnClick(cancel)
				ui.DynamicOn(observeField(&w.step).Get, func(step int) {
					if step > 0 {
						uikit.SecondaryButton(locales.Back(), backIcon).Disabled(observeValue(func() bool { return w.building != nil }).Get).
							OnClick(act(func() {
								w.step--
								w.problem = ""
							}))
					}
					if step < 5 {
						uikit.PrimaryButton(locales.NextStep(steps[step+1]), lucide.ArrowRight()).
							Disabled(observeValue(func() bool { return len(w.groups) == 0 }).Get).
							OnClick(act(func() {
								w.step++
								w.problem = ""
							}))
						return
					}
					uikit.PrimaryButton(locales.Create(), plusIcon).Disabled(observeValue(func() bool { return w.building != nil }).Get).
						OnClick(act(a.createCollection))
				})
			})
		})
	})
}

// collectionWizardPreview draws the right half of a step: the scope's hosts,
// an endpoint's captured request, or the collection as it will be built.
func (a *app) collectionWizardPreview(step int) {
	w := &a.collectionUI
	ui.Column().Key("preview-"+strconv.Itoa(step)).Style(s.Basis(0), s.Grow(1.15), s.MinWidth(0), s.MinHeight(0),
		s.Padding(uikit.SpaceL), s.Gap(uikit.SpaceL), s.Background(uikit.P.Window),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(uikit.RadiusPanel)).Children(func() {
		if step == 3 || step == 5 {
			a.collectionWizardTree()
			return
		}
		if step == 0 {
			uikit.DialogTitle(locales.HostsInScope())
			uikit.PaneScroll().Style(s.Grow(1), s.MinHeight(0), s.Gap(uikit.SpaceM)).Children(func() {
				for _, h := range w.hosts {
					uikit.Mono(h.origin).Style(s.SingleLine(true))
				}
			})
			return
		}
		if len(w.groups) == 0 {
			uikit.Hint(locales.NoEndpointsInThisScope())
			return
		}
		// The chosen endpoint's preview follows the list's choice.
		ui.DynamicOn(derive(func() int { return min(w.active, len(w.groups)-1) }).Get, func(active int) {
			g := w.groups[active]
			uikit.DialogTitle(g.method+" "+g.template).Style(s.Font(uikit.FontMono), s.SingleLine(true))
			uikit.Meta(locales.OriginCapturedRequests(g.origin, len(g.flows))).Style(s.SingleLine(true))
			if step == 4 {
				uikit.PaneScroll().Style(s.Grow(1), s.MinHeight(0), s.Gap(uikit.SpaceM)).Children(func() {
					for _, i := range g.flows {
						f := w.flows[i]
						ui.Row().Key(i).Style(s.Gap(uikit.SpaceM), s.Height(uikit.HeightControl)).Children(func() {
							uikit.Tip(uikit.Mono(cmp.Or(f.path, f.url)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)), f.url)
							uikit.Mono(strconv.Itoa(f.status)).Style(s.TextColor(uikit.P.StatusColor(f.status)), s.Width(32))
							uikit.Meta(fmt.Sprintf("%d ms", f.millis)).Style(s.Width(52))
						})
					}
				})
				return
			}
			// Never read a spilled request just to paint a preview.
			f := w.latest(g)
			if f.reqFile != "" {
				uikit.Hint(locales.RequestBodyIsOnDisk())
				return
			}
			r, err := w.requestFor(g)
			if err != nil {
				uikit.Hint(err.Error())
				return
			}
			uikit.Meta(r.Name + " · " + r.Collection).Style(s.SingleLine(true))
			preview := r.Method + " " + r.URL + "\n\n" + r.Headers
			// Do not echo credentials even when Leave in requests is selected.
			for _, credential := range w.credentials {
				preview = strings.ReplaceAll(preview, credential.value, "••••")
			}
			uikit.PaneScroll().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				uikit.Mono(preview + "\n\n" + r.Body).Selectable()
				if body, notice := f.bodyPreview(true); body != "" {
					ui.Divider()
					uikit.Meta(locales.CapturedResponseDetail(f.status, cmp.Or(f.contentType(true), locales.UnknownType()))).Style(s.SingleLine(true))
					uikit.Mono(body + notice).Style(s.MaxLines(12)).Selectable()
				}
			})
			uikit.Meta(locales.EnvironmentLabel(w.environmentLabel()))
		})
	})
}

func (w *collectionWizard) environmentLabel() string {
	if w.environment == "New environment" {
		return w.environmentName
	}
	return w.environment
}

func (a *app) collectionScopeEditor() {
	w := &a.collectionUI
	uikit.DialogTitle(locales.ChooseScope())
	uikit.Body(locales.CapturedRequestsCount(len(w.flows)))
	uikit.Checkbox(bindField(&w.static), locales.ExcludeStaticResources())
	uikit.Checkbox(bindField(&w.tunnels), locales.ExcludeConnectTunnels())
	uikit.Checkbox(bindField(&w.failed), locales.ExcludeNetworkFailures())
	uikit.Hint(locales.Http4xxAnd5xxResponses())
	// The scope's counts follow the boxes, as regrouping rebuilds the groups.
	uikit.Body(derive(func() string {
		return locales.ScopeSummary(len(w.scope()), len(w.flows)-len(w.scope()), len(w.groups))
	}).Get)
}

func (a *app) collectionEndpointsEditor() {
	w := &a.collectionUI
	chosenGroup := func() *collectionEndpoint {
		if len(w.groups) == 0 {
			return nil
		}
		return w.groups[min(w.active, len(w.groups)-1)]
	}
	uikit.DialogTitle(locales.MergeEndpoints())
	uikit.Hint(locales.SameMethodHostAndPath())
	ui.For(collectionValues(func() []*collectionEndpoint { return w.groups }), func(g *collectionEndpoint) string { return g.id }, func(g *collectionEndpoint) {
		ui.Row().Style(s.Gap(uikit.SpaceM), s.Height(uikit.HeightControl)).Children(func() {
			uikit.Checkbox(bindField(&g.include), "").Label(locales.IncludeRequest(g.method, g.template))
			active := derive(func() bool { return chosenGroup() == g }).Get
			uikit.ToolbarButton(locales.EndpointNamed(g.method+" "+g.template), g.origin, active).
				Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				uikit.Mono(g.method).Style(s.TextColor(uikit.P.MethodColor(g.method)), s.Width(46))
				uikit.Mono(observeField(&g.template).Get).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				uikit.Meta(locales.TimesCount(len(g.flows)))
			}).OnClick(act(func() { w.active = slices.Index(w.groups, g) }))
		})
	})
	if len(w.groups) == 0 {
		return
	}
	// The template and its actions belong to the chosen endpoint.
	ui.DynamicOn(derive(func() *collectionEndpoint { return chosenGroup() }).Get, func(g *collectionEndpoint) {
		if g == nil {
			return
		}
		ui.Divider()
		uikit.Body(locales.PathTemplate())
		uikit.Input(bindField(&g.template)).Style(s.Font(uikit.FontMono)).Label(locales.PathTemplate())
		uikit.Hint(locales.UseIdForAWhole())
		ui.Row().Style(s.Gap(uikit.SpaceM), s.Wrap(true)).Children(func() {
			uikit.SecondaryButton(locales.Split(), lucide.Split()).Disabled(len(g.flows) < 2).OnClick(act(func() { w.split(w.active) }))
			uikit.MenuSelect(locales.MergeWith(), func(m *ui.Menu) {
				for i, other := range w.groups {
					if other != g && other.origin == g.origin && other.method == g.method {
						i := i
						m.Item(other.template).OnClick(act(func() {
							if err := w.merge(w.active, i); err != nil {
								w.problem = err.Error()
							}
						}))
					}
				}
			})
		})
	})
}

func (a *app) collectionVariablesEditor() {
	w := &a.collectionUI
	uikit.DialogTitle(locales.HostsEnvironment())
	uikit.SelectLabels(bindField(&w.environment), append([]string{"New environment"}, a.envNames()...), optionLabel).Label(locales.TargetEnvironment())
	ui.Show(observeValue(func() bool { return w.environment == "New environment" }), func() {
		uikit.Input(bindField(&w.environmentName)).Label(locales.NewEnvironmentName())
	})
	ui.DynamicOn(observeValue(func() int { return len(w.hosts) }).Get, func(count int) {
		for i := range w.hosts {
			h := &w.hosts[i]
			ui.Row().Key(h.origin).Style(s.Gap(uikit.SpaceM)).Children(func() {
				uikit.Input(bindField(&h.variable)).Style(s.Width(uikit.WidthPicker), s.Font(uikit.FontMono)).Label(locales.HostVariable(h.origin))
				uikit.Tip(uikit.Mono(h.origin).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0)), h.origin)
			})
		}
	})
	ui.Divider()
	uikit.DialogTitle(locales.Credentials())
	uikit.Hint(locales.MatchingAuthorizationIsInheritedFrom())
	// Each credential's fields are the draft's own, bound by index: typing
	// one never remakes the row.
	for i := range w.credentials {
		cred := &w.credentials[i]
		ui.Column().Key(i).Style(s.Gap(uikit.SpaceM), s.Padding(0, 0, uikit.SpaceM, 0)).Children(func() {
			uikit.Body(locales.CredentialSummary(cred.header, cred.count))
			uikit.Input(bindField(&cred.variable)).Style(s.Font(uikit.FontMono)).Label(locales.CredentialVariable(i + 1))
			uikit.SelectLabels(bindField(&cred.storage), []string{credentialCurrent, credentialVault, credentialKeep}, optionLabel).Label(locales.StoreCredential(i + 1))
			ui.Show(derive(func() bool { return w.credentials[i].storage == credentialKeep }), func() {
				uikit.Caption(locales.OriginalCredentialWillBeWritten()).Style(s.TextColor(s.Palette.Warning))
			})
		})
	}
	if len(w.credentials) == 0 {
		uikit.Meta(locales.NoAuthorizationCookieOrApi())
	}
	uikit.Hint(locales.CurrentValuesStayLocalAnd())
	ui.Divider()
	uikit.DialogTitle(locales.PathParameters())
	seen := map[string]bool{}
	for _, g := range w.groups {
		if !g.include {
			continue
		}
		u, _ := url.Parse(w.latest(g).url)
		actual := strings.Split(u.EscapedPath(), "/")
		for i, part := range strings.Split(g.template, "/") {
			if name, ok := strings.CutPrefix(part, ":"); ok && !seen[name] && i < len(actual) {
				uikit.Mono("{{" + name + "}} = " + actual[i]).Style(s.SingleLine(true))
				seen[name] = true
			}
		}
	}
	uikit.Hint(locales.SameNamedParametersShareAn())
}

func (a *app) collectionStructureEditor() {
	w := &a.collectionUI
	chosenGroup := func() *collectionEndpoint {
		if len(w.groups) == 0 {
			return nil
		}
		return w.groups[min(w.active, len(w.groups)-1)]
	}
	uikit.Body(locales.CollectionName())
	uikit.Input(bindField(&w.name)).Disabled(observeValue(func() bool { return w.destination != "" }).Get).Label(locales.CollectionName())
	uikit.Body(locales.SaveTo())
	uikit.MenuSelect(derive(func() string { return cmp.Or(w.destination, locales.NewCollectionMenu()) }).Get, func(m *ui.Menu) {
		m.Item(locales.NewCollectionMenu()).OnClick(act(func() { w.destination = "" }))
		for _, name := range a.collectionNames() {
			m.Item(name).OnClick(act(func() { w.destination = name }))
		}
	}).Label(locales.SaveTo())
	uikit.Body(locales.GroupBy())
	grouping := bindField(&w.grouping)
	ui.Watch(grouping.Get, func(v, prev int) {
		if v != prev {
			w.organize()
			changed()
		}
	})
	uikit.Segmented(grouping, locales.Host(), locales.PathPrefix(), locales.Flat())
	uikit.Hint(locales.DragOntoAFolderTo())
	if len(w.groups) == 0 {
		return
	}
	ui.DynamicOn(derive(func() *collectionEndpoint { return chosenGroup() }).Get, func(g *collectionEndpoint) {
		if g == nil {
			return
		}
		uikit.Body(locales.SelectedRequest())
		uikit.Mono(g.method + " " + g.template).Style(s.SingleLine(true))
		uikit.Input(bindField(&g.name)).Label(locales.RequestName())
		uikit.Input(bindField(&g.folder)).Placeholder(locales.CollectionRoot()).Label(locales.RequestFolder())
		ui.Row().Style(s.Gap(uikit.SpaceM)).Children(func() {
			uikit.SecondaryButton(locales.MoveUp(), lucide.ArrowUp()).Disabled(w.active == 0).OnClick(act(func() {
				i := w.active
				w.groups[i-1], w.groups[i] = w.groups[i], w.groups[i-1]
				w.active--
			}))
			uikit.SecondaryButton(locales.MoveDown(), lucide.ArrowDown()).Disabled(w.active == len(w.groups)-1).OnClick(act(func() {
				i := w.active
				w.groups[i+1], w.groups[i] = w.groups[i], w.groups[i+1]
				w.active++
			}))
		})
	})
}

func (a *app) collectionExamplesEditor() {
	w := &a.collectionUI
	uikit.DialogTitle(locales.ChooseExamples())
	uikit.Hint(locales.DefaultLatestSuccessfulResponseAnd())
	for index, g := range w.groups {
		if !g.include {
			continue
		}
		index, g := index, g
		ui.Column().Key(g.id).Style(s.Gap(uikit.SpaceM)).Children(func() {
			uikit.ToolbarButton(locales.ExamplesFor(g.name), g.template, observeValue(func() bool { return w.active == index }).Get).
				Style(s.Width(s.Fill)).Children(func() {
				uikit.Mono(observeValue(func() string { return g.method + " " + g.template }).Get).Style(s.SingleLine(true), s.MinWidth(0), s.Ellipsis("…"))
			}).Value(g.method + " " + g.template).OnClick(act(func() { w.active = index }))
			for _, i := range g.flows {
				f := w.flows[i]
				example := ui.NewSignal(w.examples[i])
				ui.Watch(example.Get, func(v, _ bool) {
					if w.examples[i] != v {
						w.examples[i] = v
						changed()
					}
				})
				uikit.Checkbox(example, locales.StatusTimePath(f.status, f.at.Format("15:04:05"), cmp.Or(f.path, "/"))).
					Label(locales.ExampleCapture(i)).
					Disabled(f.status < 200 || f.status > 599 || f.conn.error != "")
			}
		})
	}
}

// collectionWizardTree draws the collection as it will be built, with the
// endpoints grouped in their folders. A row dragged onto another folder or
// endpoint moves it there.
func (a *app) collectionWizardTree() {
	w := &a.collectionUI
	// Dragging an endpoint between folders is what this tree is for: the
	// move happens as the drop lands.
	move := func(id string, targetID, folder string) {
		from := slices.IndexFunc(w.groups, func(g *collectionEndpoint) bool { return g.id == id })
		if from < 0 {
			return
		}
		g := w.groups[from]
		g.folder = folder
		if targetID != "" {
			w.groups = slices.Delete(w.groups, from, from+1)
			to := slices.IndexFunc(w.groups, func(g *collectionEndpoint) bool { return g.id == targetID })
			w.groups = slices.Insert(w.groups, to, g)
		}
		w.active = slices.Index(w.groups, g)
	}
	// What the tree shows: a name, a folder or a group's examples changed
	// under it, so the tree is made anew; the fields being typed in are in
	// the other pane.
	signature := func() string {
		var b strings.Builder
		for _, g := range w.groups {
			if !g.include {
				continue
			}
			n := 0
			for _, j := range g.flows {
				if w.examples[j] {
					n++
				}
			}
			fmt.Fprintf(&b, "%s\x00%s\x00%s\x00%d\x01", g.id, g.name, g.folder, n)
		}
		fmt.Fprintf(&b, "%s\x00%s", w.destination, w.name)
		return b.String()
	}
	ui.DynamicOn(derive(signature).Get, func(string) {
		uikit.DialogTitle(cmp.Or(w.destination, w.name, locales.Collection()))
		folders := []string{""}
		for _, g := range w.groups {
			if g.include && !slices.Contains(folders, g.folder) {
				folders = append(folders, g.folder)
			}
		}
		uikit.PaneScroll().Style(s.Grow(1), s.MinHeight(0), s.Gap(uikit.SpaceXS)).Children(func() {
			for _, name := range folders {
				heading := ui.Row().Key("folder-"+name).Style(s.Gap(uikit.SpaceM), s.Height(uikit.HeightControl), s.Align(s.Center))
				hover := ui.NewSignal(false)
				heading.Style(s.Dynamic(func() s.Attr {
					if hover.Get() {
						return s.Background(uikit.WashHover)
					}
					return s.Attr{}
				}))
				heading.OnDragOver(func(string, bool) { hover.Set(true) })
				heading.OnDragMove(func(_ string, _ ui.Point) { hover.Set(true) })
				heading.OnDrop(func(id string, _ ui.Point) {
					hover.Set(false)
					act(func() { move(id, "", name) })()
				})
				heading.Children(func() {
					ui.Icon(lucide.Folder()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
					uikit.Body(cmp.Or(name, locales.CollectionRoot()))
				})
				for i, g := range w.groups {
					if !g.include || g.folder != name {
						continue
					}
					i, g := i, g
					row := uikit.ToolbarButton(locales.OrganizeNamed(g.name), g.method+" "+g.template, observeValue(func() bool { return i == w.active }).Get).
						Style(s.Width(s.Fill)).Drag(g.id)
					hover := ui.NewSignal(false)
					row.Style(s.Dynamic(func() s.Attr {
						if hover.Get() {
							return s.BorderWidth(2, 0, 0, 0)
						}
						return s.Attr{}
					}), s.Dynamic(func() s.Attr {
						if hover.Get() {
							return s.BorderColor(s.Palette.Accent)
						}
						return s.Attr{}
					}))
					row.OnDragOver(func(string, bool) { hover.Set(true) })
					row.OnDragMove(func(_ string, _ ui.Point) { hover.Set(true) })
					row.OnDrop(func(id string, _ ui.Point) {
						hover.Set(false)
						if id != g.id {
							act(func() { move(id, g.id, name) })()
						}
					})
					row.Children(func() {
						ui.Icon(lucide.GripVertical()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.NoShrink(true))
						uikit.Mono(g.method).Style(s.TextColor(uikit.P.MethodColor(g.method)), s.Width(46))
						uikit.Body(g.name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						n := 0
						for _, j := range g.flows {
							if w.examples[j] {
								n++
							}
						}
						uikit.Meta(locales.ExamplesCount(n))
					}).OnClick(act(func() { w.active = i }))
				}
			}
		})
	})
}

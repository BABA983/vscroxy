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

var collectionSteps = []string{"Scope", "Endpoints", "Variables", "Structure", "Examples", "Done"}

func (a *app) collectionWizardModal(t *ui.Theme) {
	c := ui.Current()
	w := &a.collectionUI
	if !w.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	dialog := uikit.Modal(&w.open, locales.CreateCollection2(), func() {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(0, ui.KeyEscape, func() { w.open = false })
		uikit.DialogColumn(1080).Height(min(620, height-100)).Gap(t.Space(uikit.SpaceL)).Children(func() {
			uikit.DialogTitle(locales.CreateCollection2())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Width(s.Fill)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, label := range collectionSteps {
					underline := t.Border
					if i == w.step {
						underline = t.Accent
					}
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .BorderColor(underline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Key(label).Style(s.Grow(1), s.Gap(t.Space(uikit.SpaceM)), s.Height(36), s.Align(s.Center), s.BorderColor(underline), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						mark := strconv.Itoa(i + 1)
						if i < w.step {
							mark = "✓"
						}
						color, background := t.TextMuted, t.Surface
						if i < w.step {
							// Passed steps are the only green in the wizard;
							// the step you are on is ink, like the accent.
							color, background = t.AccentText, uikit.Colors(t).Success
						} else if i == w.step {
							color, background = t.AccentText, t.Accent
						}
						// TODO(mygo 1.0): .Background(background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Size(22, 22).Style(s.Radius(11), s.Background(background), s.BorderWidth(1), s.BorderColor(t.Border), s.Align(s.Center), s.Justify(s.Center)).Children(func() { uikit.Caption(mark).TextColor(color) })
						text := uikit.Body(label).SingleLine()
						if i == w.step {
							text.TextColor(t.Accent).FontWeight(500)
						}
					})
				}
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceXL)), s.Align(s.Stretch)).Disabled(w.building != nil).Children(func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Key("settings-"+strconv.Itoa(w.step)).Style(s.Basis(0), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
					switch w.step {
					case 0:
						a.collectionScopeEditor(t)
					case 1:
						a.collectionEndpointsEditor(t)
					case 2:
						a.collectionVariablesEditor(t)
					case 3:
						a.collectionStructureEditor(t)
					case 4:
						a.collectionExamplesEditor(t)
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
						uikit.Checkbox(&w.generateAPI, locales.AlsoGenerateOpenApiDraft())
						uikit.Hint(locales.TheApiDraftOpensIn())
						uikit.Hint(locales.RequestsAndExamplesMayContain())
					}
				})
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(uikit.Colors(t).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Key("preview-"+strconv.Itoa(w.step)).Style(s.Basis(0), s.Grow(1.15), s.MinWidth(0), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceL)), s.Background(uikit.Colors(t).Window), s.BorderWidth(1), s.BorderColor(t.Border), s.Radius(uikit.RadiusPanel)).Children(func() {
					if w.step == 3 || w.step == 5 {
						a.collectionWizardTree(t)
						return
					}
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if w.step == 0 {
						uikit.DialogTitle(locales.HostsInScope())
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
							for _, h := range w.hosts {
								uikit.Mono(h.origin).SingleLine()
							}
						})
						return
					}
					if len(w.groups) == 0 {
						uikit.Hint(locales.NoEndpointsInThisScope())
						return
					}
					w.active = min(w.active, len(w.groups)-1)
					g := w.groups[w.active]
					uikit.DialogTitle(g.method + " " + g.template).Font(uikit.FontMono).SingleLine()
					uikit.Meta(locales.OriginCapturedRequests(g.origin, len(g.flows))).SingleLine()
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if w.step == 4 {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
							for _, i := range g.flows {
								f := w.flows[i]
								// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Row().Key(i).Style(s.Gap(t.Space(uikit.SpaceM)), s.Height(uikit.HeightControl)).Children(func() {
									uikit.Tip(uikit.Mono(cmp.Or(f.path, f.url)).Grow(1).MinWidth(0).SingleLine(), f.url)
									uikit.Mono(strconv.Itoa(f.status)).TextColor(uikit.StatusColor(f.status, t)).Width(32)
									uikit.Meta(fmt.Sprintf("%d ms", f.millis)).Width(52)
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
					uikit.Meta(r.Name + " · " + r.Collection).SingleLine()
					preview := r.Method + " " + r.URL + "\n\n" + r.Headers
					// Do not echo credentials even when Leave in requests is selected.
					for _, credential := range w.credentials {
						preview = strings.ReplaceAll(preview, credential.value, "••••")
					}
					ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
						uikit.Mono(preview + "\n\n" + r.Body).Selectable()
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if body, notice := f.bodyPreview(true); body != "" {
							ui.Divider()
							uikit.Meta(locales.CapturedResponseDetail(f.status, cmp.Or(f.contentType(true), locales.UnknownType()))).SingleLine()
							uikit.Mono(body + notice).Selectable().MaxLines(12)
						}
					})
					uikit.Meta(locales.EnvironmentLabel(w.environmentLabel()))
				})
			})
			if w.problem != "" {
				uikit.ErrorText(w.problem)
			}
			uikit.DialogFooter().Children(func() {
				message := locales.NothingSavedUntilCreate()
				if w.building != nil {
					message = locales.PreparingRequests()
				}
				uikit.Meta(message).Grow(1)
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { w.open = false })
				if w.step > 0 {
					uikit.SecondaryButton(locales.Back()).Disabled(w.building != nil).OnClick(func() { w.step--; w.problem = "" })
				}
				if w.step < 5 {
					uikit.PrimaryButton(locales.NextStep(collectionSteps[w.step+1])).Disabled(len(w.groups) == 0).OnClick(func() { w.step++; w.problem = "" })
				} else {
					uikit.PrimaryButton(locales.Create()).Disabled(w.building != nil).OnClick(a.createCollection)
				}
			})
		})
	})
	// Outside clicks must not discard six steps of draft edits. Escape still
	// cancels through the explicit command inside the dialog.
	if dialog.Dismissed() {
		w.open = true
	}
}

func (w *collectionWizard) environmentLabel() string {
	if w.environment == "New environment" {
		return w.environmentName
	}
	return w.environment
}

func (a *app) collectionScopeEditor(t *ui.Theme) {
	w := &a.collectionUI
	uikit.DialogTitle(locales.ChooseScope())
	uikit.Body(locales.CapturedRequestsCount(len(w.flows)))
	uikit.Checkbox(&w.static, locales.ExcludeStaticResources()).OnChange(w.regroup)
	uikit.Checkbox(&w.tunnels, locales.ExcludeConnectTunnels()).OnChange(w.regroup)
	uikit.Checkbox(&w.failed, locales.ExcludeNetworkFailures()).OnChange(w.regroup)
	uikit.Hint(locales.Http4xxAnd5xxResponses())
	uikit.Body(locales.ScopeSummary(len(w.scope()), len(w.flows)-len(w.scope()), len(w.groups)))
}

func (a *app) collectionEndpointsEditor(t *ui.Theme) {
	w := &a.collectionUI
	uikit.DialogTitle(locales.MergeEndpoints())
	uikit.Hint(locales.SameMethodHostAndPath())
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i, g := range w.groups {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key(g.id).Style(s.Gap(t.Space(uikit.SpaceM)), s.Height(uikit.HeightControl)).Children(func() {
			uikit.Checkbox(&g.include, "").Label(locales.IncludeRequest(g.method, g.template))
			uikit.ToolbarButton(locales.EndpointNamed(g.method+" "+g.template), g.origin, i == w.active).Grow(1).MinWidth(0).Children(func() {
				uikit.Mono(g.method).TextColor(uikit.MethodColor(g.method, t)).Width(46)
				uikit.Mono(g.template).Grow(1).MinWidth(0).SingleLine()
				uikit.Meta(locales.TimesCount(len(g.flows)))
			}).OnClick(func() { w.active = i })
		})
	}
	if len(w.groups) == 0 {
		return
	}
	g := w.groups[min(w.active, len(w.groups)-1)]
	ui.Divider()
	uikit.Body(locales.PathTemplate())
	uikit.Input(&g.template).Label(locales.PathTemplate()).Font(uikit.FontMono)
	uikit.Hint(locales.UseIdForAWhole())
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true)).Children(func() {
		uikit.SecondaryButton(locales.Split()).Disabled(len(g.flows) < 2).OnClick(func() { w.split(w.active) })
		uikit.MenuSelect(locales.MergeWith(), func(m *ui.Menu) {
			for i, other := range w.groups {
				if other != g && other.origin == g.origin && other.method == g.method {
					if m.Item(other.template).Chosen() {
						if err := w.merge(w.active, i); err != nil {
							w.problem = err.Error()
						}
						return
					}
				}
			}
		})
	})
}

func (a *app) collectionVariablesEditor(t *ui.Theme) {
	w := &a.collectionUI
	uikit.DialogTitle(locales.HostsEnvironment())
	uikit.SelectLabels(&w.environment, append([]string{"New environment"}, a.envNames()...), optionLabel).Label(locales.TargetEnvironment())
	if w.environment == "New environment" {
		uikit.Input(&w.environmentName).Label(locales.NewEnvironmentName())
	}
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i := range w.hosts {
		h := &w.hosts[i]
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Key(h.origin).Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Input(&h.variable).Label(locales.HostVariable(h.origin)).Width(uikit.WidthPicker).Font(uikit.FontMono)
			uikit.Tip(uikit.Mono(h.origin).SingleLine().Grow(1).MinWidth(0), h.origin)
		})
	}
	ui.Divider()
	uikit.DialogTitle(locales.Credentials())
	uikit.Hint(locales.MatchingAuthorizationIsInheritedFrom())
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i := range w.credentials {
		credential := &w.credentials[i]
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key(i).Style(s.Gap(t.Space(uikit.SpaceM)), s.Padding(0, 0, t.Space(uikit.SpaceM), 0)).Children(func() {
			uikit.Body(locales.CredentialSummary(credential.header, credential.count))
			uikit.Input(&credential.variable).Label(locales.CredentialVariable(i + 1)).Font(uikit.FontMono)
			uikit.SelectLabels(&credential.storage, []string{credentialCurrent, credentialVault, credentialKeep}, optionLabel).Label(locales.StoreCredential(i + 1))
			if credential.storage == credentialKeep {
				uikit.Caption(locales.OriginalCredentialWillBeWritten()).TextColor(t.Warning)
			}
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
				uikit.Mono("{{" + name + "}} = " + actual[i]).SingleLine()
				seen[name] = true
			}
		}
	}
	uikit.Hint(locales.SameNamedParametersShareAn())
}

func (a *app) collectionStructureEditor(t *ui.Theme) {
	w := &a.collectionUI
	uikit.Body(locales.CollectionName())
	uikit.Input(&w.name).Label(locales.CollectionName()).Disabled(w.destination != "")
	uikit.Body(locales.SaveTo())
	uikit.MenuSelect(cmp.Or(w.destination, locales.NewCollectionMenu()), func(m *ui.Menu) {
		if m.Item(locales.NewCollectionMenu()).Chosen() {
			w.destination = ""
		}
		for _, name := range a.collectionNames() {
			if m.Item(name).Chosen() {
				w.destination = name
			}
		}
	}).Label(locales.SaveTo())
	uikit.Body(locales.GroupBy())
	uikit.Segmented(&w.grouping, locales.Host(), locales.PathPrefix(), locales.Flat()).OnChange(w.organize)
	uikit.Hint(locales.DragOntoAFolderTo())
	if len(w.groups) == 0 {
		return
	}
	g := w.groups[min(w.active, len(w.groups)-1)]
	uikit.Body(locales.SelectedRequest())
	uikit.Mono(g.method + " " + g.template).SingleLine()
	uikit.Input(&g.name).Label(locales.RequestName())
	uikit.Input(&g.folder).Label(locales.RequestFolder()).Placeholder(locales.CollectionRoot())
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.SecondaryButton(locales.MoveUp()).Disabled(w.active == 0).OnClick(func() { i := w.active; w.groups[i-1], w.groups[i] = w.groups[i], w.groups[i-1]; w.active-- })
		uikit.SecondaryButton(locales.MoveDown()).Disabled(w.active == len(w.groups)-1).OnClick(func() { i := w.active; w.groups[i+1], w.groups[i] = w.groups[i], w.groups[i+1]; w.active++ })
	})
}

func (a *app) collectionExamplesEditor(t *ui.Theme) {
	c := ui.Current()
	w := &a.collectionUI
	uikit.DialogTitle(locales.ChooseExamples())
	uikit.Hint(locales.DefaultLatestSuccessfulResponseAnd())
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for index, g := range w.groups {
		if !g.include {
			continue
		}
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key(g.id).Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.ToolbarButton(locales.ExamplesFor(g.name), g.template, w.active == index).FillWidth().Children(func() { uikit.Mono(g.method + " " + g.template).SingleLine() }).OnClick(func() { w.active = index })
			for _, i := range g.flows {
				f := w.flows[i]
				selected := w.examples[i]
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				uikit.Checkbox(c.Key(i), &selected, locales.StatusTimePath(f.status, f.at.Format("15:04:05"), cmp.Or(f.path, "/"))).
					Label(locales.ExampleCapture(i)).Disabled(f.status < 200 || f.status > 599 || f.conn.error != "").OnClick(func() { w.examples[i] = selected })
			}
		})
	}
}

func (a *app) collectionWizardTree(t *ui.Theme) {
	c := ui.Current()
	w := &a.collectionUI
	uikit.DialogTitle(cmp.Or(w.destination, w.name, locales.Collection()))
	folders := []string{""}
	for _, g := range w.groups {
		if g.include && !slices.Contains(folders, g.folder) {
			folders = append(folders, g.folder)
		}
	}
	moveID, targetID, folder := "", "", ""
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		for _, name := range folders {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			heading := ui.Row().Key("folder-"+name).Style(s.Gap(t.Space(uikit.SpaceM)), s.Height(uikit.HeightControl), s.Align(s.Center))
			// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if _, over := ui.DragOver[string](heading); over {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				heading.Background(t.SurfaceHover)
			}
			// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if id, dropped := ui.Drop[string](heading); dropped {
				moveID, folder = id, name
			}
			heading.Children(func() {
				ui.Icon(lucide.Folder()).Size(uikit.IconInline, uikit.IconInline)
				uikit.Body(cmp.Or(name, locales.CollectionRoot()))
			})
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, g := range w.groups {
				if !g.include || g.folder != name {
					continue
				}
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				row := uikit.ToolbarButton(c.Key(g.id), locales.OrganizeNamed(g.name), g.method+" "+g.template, i == w.active).FillWidth().Drag(g.id)
				if _, over := ui.DragOver[string](row); over {
					row.BorderWidth(2, 0, 0, 0).BorderColor(t.Accent)
				}
				if id, dropped := ui.Drop[string](row); dropped {
					moveID, targetID, folder = id, g.id, name
				}
				row.Children(func() {
					uikit.Meta("⠿")
					uikit.Mono(g.method).TextColor(uikit.MethodColor(g.method, t)).Width(46)
					uikit.Body(g.name).Grow(1).MinWidth(0).SingleLine()
					n := 0
					for _, j := range g.flows {
						if w.examples[j] {
							n++
						}
					}
					uikit.Meta(locales.ExamplesCount(n))
				}).OnClick(func() { w.active = i })
			}
		}
	})
	if moveID != "" && moveID != targetID {
		from := slices.IndexFunc(w.groups, func(g *collectionEndpoint) bool { return g.id == moveID })
		if from >= 0 {
			g := w.groups[from]
			g.folder = folder
			if targetID != "" {
				w.groups = slices.Delete(w.groups, from, from+1)
				to := slices.IndexFunc(w.groups, func(g *collectionEndpoint) bool { return g.id == targetID })
				w.groups = slices.Insert(w.groups, to, g)
			}
			w.active = slices.Index(w.groups, g)
		}
	}
}

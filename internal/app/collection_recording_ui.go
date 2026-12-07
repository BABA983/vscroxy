package app

import (
	"cmp"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type collectionRecordingEditor struct {
	open, reviewed          bool
	collection, environment string
	hosts, apps, problem    string
}

func (a *app) openCollectionRecording(collection, host, process string) {
	w := &a.recordCollectionUI
	if s := a.collectionRecording; s != nil {
		*w = collectionRecordingEditor{open: true, collection: s.Collection, environment: s.Environment, hosts: strings.Join(s.Hosts, "\n"), apps: strings.Join(s.Apps, "\n")}
		if s.Active || s.Busy {
			return // opening another entry never changes a running scope
		}
	} else {
		*w = collectionRecordingEditor{open: true, collection: a.newCollectionName(locales.RecordedApi()), environment: a.activeEnv}
		if w.environment == "" && len(a.envs) > 0 {
			w.environment = a.envs[0].Name
		}
	}
	w.collection = cmp.Or(collection, w.collection)
	if host != "" || process != "" {
		w.hosts, w.apps = host, process
	}
}

func (a *app) collectionRecordingModal(t *ui.Theme) {
	w := &a.recordCollectionUI
	if !w.open {
		return
	}
	if s := a.collectionRecording; s != nil && (s.Active || s.Busy) {
		// Automation can start while this form is already open. Disabled
		// controls must show the actual scope, not an older local draft.
		w.collection, w.environment = s.Collection, s.Environment
		w.hosts, w.apps = strings.Join(s.Hosts, "\n"), strings.Join(s.Apps, "\n")
	}
	uikit.Modal(&w.open, locales.RecordIntoCollection2(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.RecordIntoCollection2())
			s := a.collectionRecording
			running := s != nil && (s.Active || s.Busy)
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.MinHeight(0), style.Shrink(1), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				if s != nil {
					state := locales.Stopped()
					if s.Active {
						state = locales.RecordingState()
					} else if s.Busy {
						state = locales.StoppingWaitingForBody()
					}
					uikit.Body(state + " · " + s.Collection).FontWeight(500)
					uikit.Meta(locales.RecordingSummary(s.Added, s.Updated, s.Skipped, s.Discarded, len(s.queue)))
					if s.Problem != "" {
						uikit.Callout(uikit.CalloutDanger, s.Problem, nil)
					}
					if !running {
						uikit.SecondaryButton(locales.ReviewRecordedTokenLinks()).Disabled(len(s.evidence) == 0).OnClick(func() {
							w.open = false
							a.openTokenLinks(s.evidence)
						})
					}
					uikit.Hint(locales.TokenLinkEvidenceIsBounded())
				}
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Gap(t.Space(uikit.SpaceL))).Disabled(running).Children(func() {
					ui.Field(locales.DestinationCollection(), func() {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
							uikit.Input(&w.collection).Label(locales.RecordingCollection()).Grow(1).MinWidth(0)
							uikit.MenuSelect(locales.ChooseExisting(), func(m *ui.Menu) {
								for _, name := range a.collectionNames() {
									if name != "" && m.Item(name).Chosen() {
										w.collection = name
									}
								}
							})
						})
					}).Description(locales.NewOrExistingCollectionFolder())
					ui.Field(locales.VariableEnvironment(), func() {
						uikit.Select(&w.environment, a.envNames()).Label(locales.RecordingEnvironment())
					}).Description(locales.ExistingEnvironmentRecordingDoesNot())
					if len(a.envs) == 0 {
						uikit.Hint(locales.CreateAnEnvironmentBeforeStarting())
					}
					uikit.SecondaryButton(locales.ManageEnvironments()).OnClick(func() { w.open = false; a.openVars() })
					ui.Field(locales.HostsOnePerLine(), func() {
						uikit.TextArea(&w.hosts).Label(locales.RecordingHosts()).Height(60).Placeholder("api.example.com\nlocalhost:3000")
					}).Description(locales.ExactHostnameAnyPortOr())
					ui.Field(locales.AppsOnePerLine(), func() {
						uikit.TextArea(&w.apps).Label(locales.RecordingApps()).Height(60).Placeholder(locales.Browser())
					}).Description(locales.ExactSidebarAppLabelsEmpty())
				})
				uikit.Hint(locales.NewAmbientHttpTrafficOnly())
				uikit.Hint(locales.AuthCookieApiKeyHeaders())
				if !running {
					uikit.Checkbox(&w.reviewed, locales.UnderstandCaptureSavedLocally())
				}
				if w.problem != "" {
					uikit.Callout(uikit.CalloutDanger, w.problem, nil)
				}
			})
			uikit.DialogFooter().Children(func() {
				uikit.Meta(locales.StopDiscardsUnsavedWorkSaved()).Grow(1).MinWidth(0)
				uikit.SecondaryButton(locales.Close()).OnClick(func() { w.open = false })
				if s != nil && s.Active {
					uikit.PrimaryButton(locales.StopCollectionRecording()).OnClick(func() { a.stopCollectionRecording("") })
				} else {
					uikit.PrimaryButton(locales.StartCollectionRecording()).Disabled(running || !w.reviewed || w.environment == "").OnClick(func() {
						err := a.startCollectionRecording(collectionRecordingConfig{Collection: cleanPath(w.collection), Environment: w.environment, Hosts: captureLines(w.hosts), Apps: captureLines(w.apps)})
						if err != nil {
							w.problem = err.Error()
							return
						}
						w.problem, w.open = "", false
						a.done(locales.RecordingInto(w.collection))
					})
				}
			})
		})
	})
}

// The always-visible tools strip also shows remote-started sessions. Closing a
// chip stops recording; dismissing an already stopped result never deletes data.
func captureLines(text string) []string {
	var values []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			values = append(values, line)
		}
	}
	return values
}

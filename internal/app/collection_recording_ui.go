package app

import (
	"cmp"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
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

func (a *app) collectionRecordingModal() {
	w := &a.recordCollectionUI
	open := bindField(&w.open)
	record := func() *collectionRecording { return a.collectionRecording }
	running := func() bool {
		s := record()
		return s != nil && (s.Active || s.Busy)
	}
	// Automation can start while this form is already open: the draft shows
	// the scope that runs, not an older local one.
	type recordingKey struct {
		recording *collectionRecording
		active    bool
		busy      bool
	}
	first := true
	ui.Watch(derive(func() recordingKey {
		s := record()
		return recordingKey{recording: s, active: s != nil && s.Active, busy: s != nil && s.Busy}
	}).Get,

		func(key, _ recordingKey) {
			if first {
				first = false
				return
			}
			if key.recording == nil || !key.active && !key.busy {
				return
			}
			w.collection, w.environment = key.recording.Collection, key.recording.Environment
			w.hosts, w.apps = strings.Join(key.recording.Hosts, "\n"), strings.Join(key.recording.Apps, "\n")
			changed()
		})
	uikit.Modal(open, locales.RecordIntoCollection2(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.RecordIntoCollection2())
			// A recording that starts or stops changes what the form offers,
			// never the traffic its counters report.
			ui.DynamicOn(derive(func() bool { return running() }).Get, func(isRunning bool) {
				s := record()
				// The form is taller than a short window: the scroll takes
				// the room the title and the footer leave, and the footer
				// stays in reach.
				size := ui.Current().Size()
				uikit.PaneScroll().Style(style.MinHeight(0), style.Grow(1), style.Shrink(1),
					style.MaxHeight(func() float32 { return max(160, size.Get().Height*0.55) }),
					style.Gap(uikit.SpaceL)).Children(func() {
					if s != nil {
						uikit.Body(derive(func() string {
							s := record()
							if s == nil {
								return locales.Stopped()
							}
							state := locales.Stopped()
							if s.Active {
								state = locales.RecordingState()
							} else if s.Busy {
								state = locales.StoppingWaitingForBody()
							}
							return state + " · " + s.Collection
						}).Get).Style(style.FontWeight(500))
						uikit.Meta(derive(func() string {
							s := record()
							if s == nil {
								return ""
							}
							return locales.RecordingSummary(s.Added, s.Updated, s.Skipped, s.Discarded, len(s.queue))
						}).Get)
						ui.Show(derive(func() bool { s := record(); return s != nil && s.Problem != "" }), func() {
							uikit.Callout(uikit.CalloutDanger, derive(func() string {
								if s := record(); s != nil {
									return s.Problem
								}
								return ""
							}).Get,

								nil)
						})
						if !isRunning {
							uikit.SecondaryButton(locales.ReviewRecordedTokenLinks(), eyeIcon).
								Disabled(derive(func() bool { s := record(); return s == nil || len(s.evidence) == 0 }).Get).
								OnClick(act(func() {
									w.open = false
									if s := record(); s != nil {
										a.openTokenLinks(s.evidence)
									}
								}))
						}
						uikit.Hint(locales.TokenLinkEvidenceIsBounded())
					}
					ui.Column().Style(style.Gap(uikit.SpaceL)).Disabled(isRunning).Children(func() {
						ui.Field(locales.DestinationCollection(), func() {
							ui.Row().Style(style.Gap(uikit.SpaceM)).Children(func() {
								uikit.Input(bindField(&w.collection)).Style(style.Grow(1), style.MinWidth(0)).Label(locales.RecordingCollection())
								uikit.MenuSelect(locales.ChooseExisting(), func(m *ui.Menu) {
									for _, name := range a.collectionNames() {
										if name != "" {
											name := name
											m.Item(name).OnClick(act(func() { w.collection = name }))
										}
									}
								})
							})
						}).Description(locales.NewOrExistingCollectionFolder())
						ui.Field(locales.VariableEnvironment(), func() {
							uikit.Select(bindField(&w.environment), a.envNames()).Label(locales.RecordingEnvironment())
						}).Description(locales.ExistingEnvironmentRecordingDoesNot())
						if len(a.envs) == 0 {
							uikit.Hint(locales.CreateAnEnvironmentBeforeStarting())
						}
						uikit.SecondaryButton(locales.ManageEnvironments(), settingsIcon).OnClick(act(func() {
							w.open = false
							a.openVars()
						}))
						ui.Field(locales.HostsOnePerLine(), func() {
							uikit.TextArea(bindField(&w.hosts), locales.RecordingHosts()).Placeholder("api.example.com\nlocalhost:3000").Style(style.Height(60))
						}).Description(locales.ExactHostnameAnyPortOr())
						ui.Field(locales.AppsOnePerLine(), func() {
							uikit.TextArea(bindField(&w.apps), locales.RecordingApps()).Placeholder(locales.Browser()).Style(style.Height(60))
						}).Description(locales.ExactSidebarAppLabelsEmpty())
					})
					uikit.Hint(locales.NewAmbientHttpTrafficOnly())
					uikit.Hint(locales.AuthCookieApiKeyHeaders())
					if !isRunning {
						uikit.Checkbox(bindField(&w.reviewed), locales.UnderstandCaptureSavedLocally())
					}
					ui.Show(observeValue(func() bool { return w.problem != "" }), func() {
						uikit.Callout(uikit.CalloutDanger, observeField(&w.problem).Get, nil)
					})
				})
				uikit.DialogFooter().Children(func() {
					uikit.Meta(locales.StopDiscardsUnsavedWorkSaved()).Style(style.Grow(1), style.MinWidth(0))
					uikit.SecondaryButton(locales.Close()).OnClick(act(func() { w.open = false }))
					if s != nil && s.Active {
						uikit.PrimaryButton(locales.StopCollectionRecording(), stopIcon).OnClick(act(func() { a.stopCollectionRecording("") }))
						return
					}
					uikit.PrimaryButton(locales.StartCollectionRecording(), lucide.CircleDot()).
						Disabled(derive(func() bool { return running() || !w.reviewed || w.environment == "" }).Get).
						OnClick(act(func() {
							err := a.startCollectionRecording(collectionRecordingConfig{Collection: cleanPath(w.collection), Environment: w.environment, Hosts: captureLines(w.hosts), Apps: captureLines(w.apps)})
							if err != nil {
								w.problem = err.Error()
								return
							}
							w.problem, w.open = "", false
							a.done(locales.RecordingInto(w.collection))
						}))
				})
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

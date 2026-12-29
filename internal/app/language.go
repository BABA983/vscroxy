package app

// The language of the app. English is the source language and the default;
// Simplified Chinese is the other one the catalogs carry. The setting says
// which language the app shows: "" follows the computer's languages, as
// MyGo's App.Locale resolves them, and a tag chooses one.
//
// MyGo keeps the choice too, so that its own controls and menus, the text
// engine and the windows all show the same language; the settings file is
// this app's record, which the Language menu reads and which is applied
// before the first window opens.

import (
	"slices"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// languages are the choices of Settings → General → Language, in order:
// following the computer, then the languages the catalogs carry.
var languages = []string{"", "en", "zh-Hans"}

// languageName is a language in itself, as a menu of languages names them
// ("English", "简体中文"), and System in the app's language.
func languageName(tag string) string {
	if tag == "" {
		return locales.System()
	}
	return i18n.Autonym(tag)
}

// languageNames are languageName for every choice.
func languageNames() []string {
	names := make([]string, len(languages))
	for i, tag := range languages {
		names[i] = languageName(tag)
	}
	return names
}

// languageSettings is Settings → General → Language.
func (a *app) languageSettings() {
	a.settingRow("general.language", locales.Language(), func() ui.Element {
		names := languageNames()
		choice := max(slices.Index(languages, a.language), 0)
		selected := ui.NewSignal(names[choice])
		// The select writes the name it chose; the stored setting is the tag.
		ui.Watch(selected.Get, func(name, before string) {
			if name == before {
				return
			}
			if i := slices.Index(names, name); i >= 0 && languages[i] != a.language {
				a.setLanguage(languages[i])
				changed()
			}
		})
		return uikit.Select(selected, names).Label(locales.Language()).Style(s.Width(uikit.WidthField))
	}, locales.LanguageDescription())
}

// setLanguage shows tag at once and keeps it for the next launches.
func (a *app) setLanguage(tag string) {
	a.language = tag
	a.bypassSettingsSave()
	if err := a.persistSettings(); err != nil {
		a.fail(locales.LanguageNotSaved(), err)
	}
	mygo.App.SetLocale(tag)
}

// stateLabel names a protocol session's state in the app's language. The
// state itself stays as the session records it, so comparisons keep working.
func stateLabel(state string) string {
	switch state {
	case "TLS client":
		return locales.ClientTLSStage()
	case "TLS upstream":
		return locales.UpstreamTLSStage()
	case "In":
		return locales.InText()
	case "RPC In":
		return "RPC " + locales.InText()
	case "RPC Out":
		return "RPC " + locales.Out()
	case "Out":
		return locales.Out()
	case "System":
		return locales.TimelineSystem()
	case "Stream":
		return locales.TimelineStream()
	case "Error":
		return locales.RunnerFailureError()
	case "Progress":
		return locales.TimelineProgress()
	case "Cache":
		return locales.TimelineCache()
	case "Log":
		return locales.TimelineLog()
	case "Subscribed":
		return locales.Subscribed()
	case "Unsubscribed":
		return locales.Unsubscribed()
	case "Response received":
		return locales.ResponseReceived()
	case "HTTP error response":
		return locales.HttpErrorResponse()
	case "Checks failed":
		return locales.RunnerFailureChecks()
	case "Network error":
		return locales.ReportNetwork()
	case "Cancelled":
		return locales.CancelledStatus()
	case "Skipped by script":
		return locales.SkippedByScript()
	case "Timed out":
		return locales.TimedOut()
	case "WebSocket completed":
		return locales.WebsocketCompleted()
	case "Not connected":
		return locales.NotConnected()
	case "Connected":
		return locales.Connected()
	case "Connecting":
		return locales.Connecting()
	case "Disconnecting":
		return locales.Disconnecting()
	case "Disconnected":
		return locales.Disconnected()
	case "Reconnecting":
		return locales.Reconnecting()
	case "Failed":
		return locales.Failed()
	case "Closed":
		return locales.Closed()
	case "Stopped":
		return locales.Stopped()
	case "Starting":
		return locales.Starting()
	case "Paused":
		return locales.PausedState()
	case "Active":
		return locales.Active()
	}
	return state
}

// watchLocale redraws what a language change does not redraw by itself: the
// menu's labels, which the app sets once, and the titles of its windows.
func (a *app) watchLocale() {
	mygo.App.OnLocaleChanged(func(string) {
		mygo.App.SetMenu(a.menu())
		// The tray's labels say themselves in the language the app shows.
		a.syncTray(true)
		if a.win != nil {
			// The view runs once; tick the model so what names the language again.
			a.invalidate()
		}
	})
}

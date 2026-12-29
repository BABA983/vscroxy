package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// transferSettings is what a send of d uses, including Checks' rule to inspect
// the original response instead of following it.
func (a *app) transferSettings(d *requestDocument) request.Settings {
	effective := a.inheritance(d.composeCollection).InheritSettings(d.settings)
	if d.checks != (request.Checks{}) {
		follow := false
		effective.FollowRedirects = &follow
	}
	return effective
}

// requestDocsEditor shows the request's Markdown description to read, or its
// source to edit. A request without one opens ready to write.
func (a *app) requestDocsEditor(d *requestDocument) {
	start := 0
	if strings.TrimSpace(d.description) == "" {
		start = 1
	}
	mode := ui.NewSignal(start)
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(uikit.SpaceM)).Children(func() {
		ui.Row().Children(func() { // as wide as its segments
			uikit.Segmented(mode, locales.Preview(), locales.Edit2()).Label(locales.Docs())
		})
		ui.DynamicOn(mode.Get, func(mode int) {
			if mode == 0 {
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					a.markdownView(observeField(&d.description).Get)
				})
				return
			}
			uikit.Meta(locales.MarkdownShownInTheCollection())
			uikit.TextArea(bindField(&d.description),
				locales.RequestDescription()).Placeholder(locales.WhatThisRequestDoesIts()).
				Style(style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl), style.Grow(1), style.MinHeight(0))
			uikit.Meta(locales.SavedWithTheRequestAnd())
		})
	})
}

// settingWatch runs set when the reader changes sig, never with the value the
// signal was made from: mounting a row must not pin an inherited setting.
func settingWatch[T comparable](sig *ui.Signal[T], set func(T)) {
	first := true
	ui.Watch(sig.Get, func(v, _ T) {
		if first {
			first = false
			return
		}
		set(v)
	})
}

// requestSettingsKey changes when a setting's value or the row set does. The
// three fields the reader types in (timeout, redirects, socket path) are not
// in it, so their rows keep the focus while they are edited.
func (a *app) requestSettingsKey(d *requestDocument) string {
	return settingsKey(d.settings)
}

// settingsKey is the part of a settings value the editor's rows show, but
// for the three the reader types in: timeout, redirects and socket path.
func settingsKey(v request.Settings) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%v|%v|%v|%v|%v|%v|%v|", v.HTTPVersion,
		v.VerifyTLS != nil && *v.VerifyTLS, v.FollowRedirects != nil && *v.FollowRedirects,
		v.FollowOriginalMethod != nil && *v.FollowOriginalMethod,
		v.KeepAuthorization != nil && *v.KeepAuthorization,
		v.RemoveReferer != nil && *v.RemoveReferer,
		v.StrictHTTP != nil && *v.StrictHTTP, v.DisableURLEncoding != nil && *v.DisableURLEncoding)
	fmt.Fprintf(&b, "%v|%v|%v|", v.DisableCookies != nil && *v.DisableCookies, v.DisabledTLSVersions != nil, v.CipherSuites != nil)
	if v.DisabledTLSVersions != nil {
		fmt.Fprintf(&b, "%v|", *v.DisabledTLSVersions)
	}
	if v.CipherSuites != nil {
		fmt.Fprintf(&b, "%v|", *v.CipherSuites)
	}
	return b.String()
}

// requestSettingsEditor edits the request's transport choices. Unset fields
// follow the collection and folder defaults, which each row names under its
// control; a request's own value offers Reset for that one field.
func (a *app) requestSettingsEditor(d *requestDocument) {
	inheritance := a.inheritance(d.composeCollection)
	type settingDefault struct {
		scope      string
		overridden bool
		reset      func()
	}
	defaultFor := func(set func(request.Settings) bool, clear func()) settingDefault {
		out := settingDefault{scope: locales.DefaultSettings(), reset: clear}
		for i, v := range slices.Backward(inheritance.Folders) {
			if set(v.Settings) {
				out.scope = locales.DefaultFolder()
				if i == 0 {
					out.scope = locales.DefaultCollection()
				}
				break
			}
		}
		out.overridden = set(d.settings)
		return out
	}
	switchRow := func(label string, value bool, set func(bool)) {
		on := ui.NewSignal(value)
		settingWatch(on, func(v bool) {
			set(v)
			changed()
		})
		uikit.Switch(on).Label(label)
	}
	settingRow := func(title, description string, control func(), inherited settingDefault) {
		uikit.PropertyRow(uikit.PropertyRowOptions{
			Title: title, Description: description, Control: control,
			Default: inherited.scope, Overridden: func() bool { return inherited.overridden },
			OnReset: act(inherited.reset),
		})
	}
	refreshNumbers := func() {
		next := inheritance.InheritSettings(d.settings)
		d.timeout, d.maxRedirects = next.Timeout().Seconds(), float64(next.RedirectLimit())
		d.timeoutText, d.maxRedirectsText = strconv.Itoa(int(d.timeout)), strconv.Itoa(int(d.maxRedirects))
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(uikit.SpaceL), style.Padding(uikit.SpaceM, uikit.SpaceL)).Children(func() {
		ui.DynamicOn(derive(func() string { return a.requestSettingsKey(d) }).Get, func(string) {
			effective := a.inheritance(d.composeCollection).InheritSettings(d.settings)
			if a.isWebSocket(d) {
				uikit.Hint(locales.WebsocketSendsUseTheirOwn())
			}
			settingRow(locales.HttpVersion(), locales.HttpVersionAutoHint(), func() {
				choice := ui.NewSignal(httpVersionChoice(effective.HTTPVersion))
				settingWatch(choice, func(v string) {
					d.settings.HTTPVersion = httpVersionFromChoice(v)
					changed()
				})
				uikit.Select(choice, httpVersionChoices()).Label(locales.HttpVersion()).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.HTTPVersion != "" }, func() { d.settings.HTTPVersion = "" }))
			settingRow(locales.TlsVerification(), locales.UsesTheSystemRootsAnd(), func() {
				switchRow(locales.VerifyTlsCertificate(), effective.Verifies(), d.setVerify)
			}, defaultFor(func(s request.Settings) bool { return s.VerifyTLS != nil }, func() { d.settings.VerifyTLS = nil }))
			settingRow(locales.Redirects(), locales.N3xxResponsesAreFollowedUnless(), func() {
				switchRow(locales.FollowRedirects(), effective.Follows(), d.setFollow)
			}, defaultFor(func(s request.Settings) bool { return s.FollowRedirects != nil }, func() { d.settings.FollowRedirects = nil }))
			settingRow(locales.FollowOriginalMethod(), locales.FollowOriginalMethodHint(), func() {
				switchRow(locales.FollowOriginalMethod(), effective.FollowsOriginalMethod(), d.setFollowOriginalMethod)
			}, defaultFor(func(s request.Settings) bool { return s.FollowOriginalMethod != nil }, func() { d.settings.FollowOriginalMethod = nil }))
			settingRow(locales.KeepAuthorizationOnRedirect(), locales.KeepAuthorizationOnRedirectHint(), func() {
				switchRow(locales.KeepAuthorizationOnRedirect(), effective.KeepsAuthorization(), d.setKeepAuthorization)
			}, defaultFor(func(s request.Settings) bool { return s.KeepAuthorization != nil }, func() { d.settings.KeepAuthorization = nil }))
			settingRow(locales.RemoveRefererOnRedirect(), locales.RemoveRefererOnRedirectHint(), func() {
				switchRow(locales.RemoveRefererOnRedirect(), effective.RemovesReferer(), d.setRemoveReferer)
			}, defaultFor(func(s request.Settings) bool { return s.RemoveReferer != nil }, func() { d.settings.RemoveReferer = nil }))
			strict := effective.StrictHTTP != nil && *effective.StrictHTTP
			settingRow(locales.EnableStrictHttpParser(), locales.EnableStrictHttpParserHint(), func() {
				switchRow(locales.EnableStrictHttpParser(), strict, d.setStrictHTTP)
			}, defaultFor(func(s request.Settings) bool { return s.StrictHTTP != nil }, func() { d.settings.StrictHTTP = nil }))
			settingRow(locales.EncodeUrlAutomatically(), locales.EncodeUrlAutomaticallyHint(), func() {
				switchRow(locales.EncodeUrlAutomatically(), effective.EncodesURL(), d.setURLEncoding)
			}, defaultFor(func(s request.Settings) bool { return s.DisableURLEncoding != nil }, func() { d.settings.DisableURLEncoding = nil }))
			settingRow(locales.SendCookiesFromTheJar(), locales.SendCookiesFromTheJarHint(), func() {
				switchRow(locales.SendCookiesFromTheJar(), effective.UsesCookies(), d.setCookies)
			}, defaultFor(func(s request.Settings) bool { return s.DisableCookies != nil }, func() { d.settings.DisableCookies = nil }))
			if effective.Follows() {
				settingRow(locales.MaximumRedirects(), locales.HttpSHops(), func() {
					numberText(&d.maxRedirectsText, d.maxRedirects)
					text, value := bindField(&d.maxRedirectsText), bindField(&d.maxRedirects)
					uikit.NumberField(text, value, 1, 50, 1, locales.Hops(), locales.MaximumRedirects(), "", func() {
						limit := int(value.Peek())
						d.settings.MaxRedirects = &limit
						changed()
					}).Style(style.Width(style.Fill))
				}, defaultFor(func(s request.Settings) bool { return s.MaxRedirects != nil }, func() {
					d.settings.MaxRedirects = nil
					refreshNumbers()
				}))
			}
			settingRow(locales.TlsProtocols(), locales.TlsProtocolsHint(), func() {
				uikit.MenuSelect(tlsProtocolsLabel(effective), tlsProtocolsMenu(&d.settings, effective)).Label(locales.ChooseTlsProtocols()).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.DisabledTLSVersions != nil }, func() { d.settings.DisabledTLSVersions = nil }))
			settingRow(locales.CipherSuites(), locales.CipherSuitesHint(), func() {
				uikit.MenuSelect(cipherSuitesLabel(effective), cipherSuitesMenu(&d.settings, effective)).Label(locales.ChooseCipherSuites()).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.CipherSuites != nil }, func() { d.settings.CipherSuites = nil }))
			settingRow(locales.Timeout(), locales.Seconds0WaitsWithNo(), func() {
				numberText(&d.timeoutText, d.timeout)
				text, value := bindField(&d.timeoutText), bindField(&d.timeout)
				uikit.NumberField(text, value, 0, 3600, 1, "s", locales.RequestTimeoutInSeconds(), "", func() {
					seconds := int(value.Peek())
					d.settings.TimeoutSeconds = &seconds
					changed()
				}).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.TimeoutSeconds != nil }, func() {
				d.settings.TimeoutSeconds = nil
				refreshNumbers()
			}))
			settingRow(locales.SocketPath(), locales.SocketPathHint(), func() {
				// The field starts at the inherited path, and pins it only once
				// the reader edits it.
				socket := ui.NewSignal(effective.SocketPath)
				settingWatch(socket, func(v string) {
					d.settings.SocketPath = strings.TrimSpace(v)
					changed()
				})
				uikit.Input(socket).Placeholder("/var/run/app.sock").Label(locales.SocketPath()).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.SocketPath != "" }, func() { d.settings.SocketPath = "" }))
			if !effective.Verifies() {
				ui.Row().Style(style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Radius(uikit.RadiusControl), style.Background(uikit.WashStatus(uikit.P.Warning)), style.Align(style.Start)).Children(func() {
					uikit.FirstLineIcon(warningIcon, uikit.IconInline, uikit.TextMeta, uikit.LineMeta).Style(style.TextColor(uikit.P.Warning))
					uikit.Caption(locales.CertificateVerificationIsOffThis()).Style(style.TextColor(uikit.P.Warning), style.Grow(1))
				})
			}
			if !d.settings.IsZero() {
				ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
					uikit.LinkButton(locales.UseCollectionDefaults(), resetIcon).OnClick(act(func() {
						d.resetSettings(a)
					}))
				})
			}
		})
	})
}

// setStrictHTTP pins whether the request's responses take a strict HTTP
// header parse.
func (d *requestDocument) setStrictHTTP(strict bool) {
	d.settings.StrictHTTP = &strict
}

// setFollow pins the request's redirect behavior; a cURL import keeps its
// method and Content-Type rules when it follows again.
func (d *requestDocument) setFollow(follow bool) {
	d.settings.FollowRedirects = &follow
}

// setVerify pins whether the request verifies the server certificate.
func (d *requestDocument) setVerify(verify bool) {
	value := verify
	d.settings.VerifyTLS = &value
}

// setURLEncoding pins whether the request escapes its query rows.
func (d *requestDocument) setURLEncoding(encode bool) {
	disable := !encode
	d.settings.DisableURLEncoding = &disable
}

// setCookies pins whether the request reads and writes the cookie jar.
func (d *requestDocument) setCookies(use bool) {
	disable := !use
	d.settings.DisableCookies = &disable
}

func (d *requestDocument) setFollowOriginalMethod(follow bool) {
	d.settings.FollowOriginalMethod = &follow
}

func (d *requestDocument) setKeepAuthorization(keep bool) {
	d.settings.KeepAuthorization = &keep
}

func (d *requestDocument) setRemoveReferer(remove bool) {
	d.settings.RemoveReferer = &remove
}

// tlsProtocolsLabel names the enabled protocols, or the inherited default.
func tlsProtocolsLabel(s request.Settings) string {
	if s.DisabledTLSVersions == nil {
		return locales.DefaultValue()
	}
	disabled := *s.DisabledTLSVersions
	var enabled []string
	for _, version := range request.SupportedTLSVersions() {
		if !slices.Contains(disabled, version) {
			enabled = append(enabled, locales.Tls()+" "+version)
		}
	}
	if len(enabled) == 0 {
		return locales.NoneSelected()
	}
	return strings.Join(enabled, ", ")
}

// tlsProtocolsMenu toggles the protocol versions a handshake may use. The
// last enabled version cannot be switched off.
func tlsProtocolsMenu(target *request.Settings, effective request.Settings) func(*ui.Menu) {
	return func(m *ui.Menu) {
		enabled := []string{"1.2", "1.3"} // Go's baseline when the setting is inherited.
		if effective.DisabledTLSVersions != nil {
			enabled = enabled[:0]
			for _, version := range request.SupportedTLSVersions() {
				if !slices.Contains(*effective.DisabledTLSVersions, version) {
					enabled = append(enabled, version)
				}
			}
		}
		for _, version := range request.SupportedTLSVersions() {
			checked := slices.Contains(enabled, version)
			item := m.Item(locales.Tls() + " " + version).Checked(checked)
			item.OnClick(act(func() {
				nextEnabled := slices.Clone(enabled)
				if checked {
					nextEnabled = slices.DeleteFunc(nextEnabled, func(value string) bool { return value == version })
				} else {
					nextEnabled = append(nextEnabled, version)
				}
				if len(nextEnabled) == 0 {
					return // At least one protocol must remain enabled.
				}
				var nextDisabled []string
				for _, name := range request.SupportedTLSVersions() {
					if !slices.Contains(nextEnabled, name) {
						nextDisabled = append(nextDisabled, name)
					}
				}
				target.DisabledTLSVersions = &nextDisabled
				changed()
			}))
		}
	}
}

// cipherSuitesLabel names the selected TLS 1.0–1.2 suites, or the default.
func cipherSuitesLabel(s request.Settings) string {
	if s.CipherSuites == nil {
		return locales.DefaultValue()
	}
	if len(*s.CipherSuites) == 0 {
		return locales.NoneSelected()
	}
	if len(*s.CipherSuites) == 1 {
		return (*s.CipherSuites)[0]
	}
	return locales.SelectedCount(len(*s.CipherSuites))
}

// cipherSuitesMenu toggles the TLS 1.0–1.2 suites a handshake may use. Clearing
// the last one returns to Go's default selection.
func cipherSuitesMenu(target *request.Settings, effective request.Settings) func(*ui.Menu) {
	return func(m *ui.Menu) {
		selected := []string(nil)
		if effective.CipherSuites != nil {
			selected = *effective.CipherSuites
		}
		m.Item(locales.DefaultValue()).Checked(effective.CipherSuites == nil).OnClick(act(func() {
			target.CipherSuites = nil
			changed()
		}))
		m.Separator()
		for _, name := range request.TLSCipherSuiteNames() {
			checked := slices.Contains(selected, name)
			item := m.Item(name).Checked(checked)
			item.OnClick(act(func() {
				next := slices.Clone(selected)
				if checked {
					next = slices.DeleteFunc(next, func(value string) bool { return value == name })
				} else {
					next = append(next, name)
				}
				if len(next) == 0 {
					target.CipherSuites = nil
				} else {
					target.CipherSuites = &next
				}
				changed()
			}))
		}
	}
}

// httpVersionChoices are the HTTP version choices, in display order.
func httpVersionChoices() []string {
	return []string{locales.HttpVersionAuto(), "HTTP/1.1", "HTTP/2"}
}

// httpVersionChoice names the stored version.
func httpVersionChoice(version string) string {
	switch version {
	case "1.1":
		return "HTTP/1.1"
	case "2":
		return "HTTP/2"
	}
	return locales.HttpVersionAuto()
}

// httpVersionFromChoice maps a choice back to the stored version.
func httpVersionFromChoice(choice string) string {
	switch choice {
	case "HTTP/1.1":
		return "1.1"
	case "HTTP/2":
		return "2"
	}
	return ""
}

// resetSettings returns the request to its inherited defaults.
func (d *requestDocument) resetSettings(a *app) {
	d.settings = request.Settings{}
	effective := a.inheritance(d.composeCollection).InheritSettings(d.settings)
	d.timeout, d.maxRedirects = effective.Timeout().Seconds(), float64(effective.RedirectLimit())
}

// folderSettingsEditor edits the transport defaults requests under a folder
// or collection inherit. Unset fields keep inheriting from above.
func (a *app) folderSettingsEditor(f *folderEditor) {
	ancestors := a.ancestorInheritance(f.draft.Path)
	type settingDefault struct {
		scope      string
		overridden bool
		reset      func()
	}
	defaultFor := func(set func(request.Settings) bool, clear func()) settingDefault {
		out := settingDefault{scope: locales.DefaultSettings(), reset: clear}
		for i, v := range slices.Backward(ancestors.Folders) {
			if set(v.Settings) {
				out.scope = locales.DefaultFolder()
				if i == 0 {
					out.scope = locales.DefaultCollection()
				}
				break
			}
		}
		out.overridden = set(f.settings)
		return out
	}
	switchRow := func(label string, value bool, set func(bool)) {
		on := ui.NewSignal(value)
		settingWatch(on, func(v bool) {
			set(v)
			changed()
		})
		uikit.Switch(on).Label(label)
	}
	settingRow := func(title, description string, control func(), inherited settingDefault) {
		uikit.PropertyRow(uikit.PropertyRowOptions{
			Title: title, Description: description, Control: control,
			Default: inherited.scope, Overridden: func() bool { return inherited.overridden },
			OnReset: act(inherited.reset),
		})
	}
	refreshNumbers := func() {
		next := ancestors.InheritSettings(f.settings)
		f.timeout, f.maxRedirects = next.Timeout().Seconds(), float64(next.RedirectLimit())
		f.timeoutText, f.maxRedirectsText = strconv.Itoa(int(f.timeout)), strconv.Itoa(int(f.maxRedirects))
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(uikit.SpaceL), style.Padding(uikit.SpaceM, uikit.SpaceL)).Children(func() {
		uikit.Meta(locales.RequestsUnderItInheritThese())
		ui.DynamicOn(derive(func() string { return settingsKey(f.settings) }).Get, func(string) {
			effective := ancestors.InheritSettings(f.settings)
			settingRow(locales.HttpVersion(), locales.HttpVersionAutoHint(), func() {
				choice := ui.NewSignal(httpVersionChoice(effective.HTTPVersion))
				settingWatch(choice, func(v string) {
					f.settings.HTTPVersion = httpVersionFromChoice(v)
					changed()
				})
				uikit.Select(choice, httpVersionChoices()).Label(locales.HttpVersion()).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.HTTPVersion != "" }, func() { f.settings.HTTPVersion = "" }))
			settingRow(locales.TlsVerification(), locales.UsesTheSystemRootsAnd(), func() {
				switchRow(locales.VerifyTlsCertificate(), effective.Verifies(), func(verify bool) {
					f.settings.VerifyTLS = &verify
				})
			}, defaultFor(func(s request.Settings) bool { return s.VerifyTLS != nil }, func() { f.settings.VerifyTLS = nil }))
			settingRow(locales.Redirects(), locales.N3xxResponsesAreFollowedUnless(), func() {
				switchRow(locales.FollowRedirects(), effective.Follows(), f.setFollow)
			}, defaultFor(func(s request.Settings) bool { return s.FollowRedirects != nil }, func() { f.settings.FollowRedirects = nil }))
			settingRow(locales.FollowOriginalMethod(), locales.FollowOriginalMethodHint(), func() {
				switchRow(locales.FollowOriginalMethod(), effective.FollowsOriginalMethod(), func(follow bool) {
					f.settings.FollowOriginalMethod = &follow
				})
			}, defaultFor(func(s request.Settings) bool { return s.FollowOriginalMethod != nil }, func() { f.settings.FollowOriginalMethod = nil }))
			settingRow(locales.KeepAuthorizationOnRedirect(), locales.KeepAuthorizationOnRedirectHint(), func() {
				switchRow(locales.KeepAuthorizationOnRedirect(), effective.KeepsAuthorization(), func(keep bool) {
					f.settings.KeepAuthorization = &keep
				})
			}, defaultFor(func(s request.Settings) bool { return s.KeepAuthorization != nil }, func() { f.settings.KeepAuthorization = nil }))
			settingRow(locales.RemoveRefererOnRedirect(), locales.RemoveRefererOnRedirectHint(), func() {
				switchRow(locales.RemoveRefererOnRedirect(), effective.RemovesReferer(), func(remove bool) {
					f.settings.RemoveReferer = &remove
				})
			}, defaultFor(func(s request.Settings) bool { return s.RemoveReferer != nil }, func() { f.settings.RemoveReferer = nil }))
			settingRow(locales.EnableStrictHttpParser(), locales.EnableStrictHttpParserHint(), func() {
				switchRow(locales.EnableStrictHttpParser(), effective.StrictHTTP != nil && *effective.StrictHTTP, func(strict bool) {
					f.settings.StrictHTTP = &strict
				})
			}, defaultFor(func(s request.Settings) bool { return s.StrictHTTP != nil }, func() { f.settings.StrictHTTP = nil }))
			settingRow(locales.EncodeUrlAutomatically(), locales.EncodeUrlAutomaticallyHint(), func() {
				switchRow(locales.EncodeUrlAutomatically(), effective.EncodesURL(), func(encode bool) {
					value := !encode
					f.settings.DisableURLEncoding = &value
				})
			}, defaultFor(func(s request.Settings) bool { return s.DisableURLEncoding != nil }, func() { f.settings.DisableURLEncoding = nil }))
			settingRow(locales.SendCookiesFromTheJar(), locales.SendCookiesFromTheJarHint(), func() {
				switchRow(locales.SendCookiesFromTheJar(), effective.UsesCookies(), func(use bool) {
					value := !use
					f.settings.DisableCookies = &value
				})
			}, defaultFor(func(s request.Settings) bool { return s.DisableCookies != nil }, func() { f.settings.DisableCookies = nil }))
			if effective.Follows() {
				settingRow(locales.MaximumRedirects(), locales.HttpSHops(), func() {
					numberText(&f.maxRedirectsText, f.maxRedirects)
					text, value := bindField(&f.maxRedirectsText), bindField(&f.maxRedirects)
					uikit.NumberField(text, value, 1, 50, 1, locales.Hops(), locales.FolderMaximumRedirects(), "", func() {
						limit := int(value.Peek())
						f.settings.MaxRedirects = &limit
						changed()
					}).Style(style.Width(style.Fill))
				}, defaultFor(func(s request.Settings) bool { return s.MaxRedirects != nil }, func() {
					f.settings.MaxRedirects = nil
					refreshNumbers()
				}))
			}
			settingRow(locales.TlsProtocols(), locales.TlsProtocolsHint(), func() {
				uikit.MenuSelect(tlsProtocolsLabel(effective), tlsProtocolsMenu(&f.settings, effective)).Label(locales.ChooseTlsProtocols()).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.DisabledTLSVersions != nil }, func() { f.settings.DisabledTLSVersions = nil }))
			settingRow(locales.CipherSuites(), locales.CipherSuitesHint(), func() {
				uikit.MenuSelect(cipherSuitesLabel(effective), cipherSuitesMenu(&f.settings, effective)).Label(locales.ChooseCipherSuites()).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.CipherSuites != nil }, func() { f.settings.CipherSuites = nil }))
			settingRow(locales.Timeout(), locales.Seconds0WaitsWithNo(), func() {
				numberText(&f.timeoutText, f.timeout)
				text, value := bindField(&f.timeoutText), bindField(&f.timeout)
				uikit.NumberField(text, value, 0, 3600, 1, "s", locales.FolderTimeoutInSeconds(), "", func() {
					seconds := int(value.Peek())
					f.settings.TimeoutSeconds = &seconds
					changed()
				}).Style(style.Width(style.Fill))
			}, defaultFor(func(s request.Settings) bool { return s.TimeoutSeconds != nil }, func() {
				f.settings.TimeoutSeconds = nil
				refreshNumbers()
			}))
			if !effective.Verifies() {
				ui.Row().Style(style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Radius(uikit.RadiusControl), style.Background(uikit.WashStatus(uikit.P.Warning)), style.Align(style.Start)).Children(func() {
					uikit.FirstLineIcon(warningIcon, uikit.IconInline, uikit.TextMeta, uikit.LineMeta).Style(style.TextColor(uikit.P.Warning))
					uikit.Caption(locales.CertificateVerificationIsOffFor()).Style(style.TextColor(uikit.P.Warning), style.Grow(1))
				})
			}
			if !f.settings.IsZero() {
				uikit.LinkButton(locales.ClearRequestDefaults(), clearIcon).OnClick(act(func() {
					f.settings = request.Settings{}
					refreshNumbers()
				}))
			}
		})
	})
}

// setFollow pins a folder's redirect behavior.
func (f *folderEditor) setFollow(follow bool) {
	f.settings.FollowRedirects = &follow
}

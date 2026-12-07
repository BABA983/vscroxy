package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"slices"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// codeDialog shows the draft as code in one language at a time.
type codeDialog struct {
	open     bool
	language string
	problem  string
	ntlm     bool
	view     *editor.State
}

// codeLanguages are cURL, which curl.go writes, then the snippet languages.
var codeLanguages = append([]string{"cURL", "cURL (CMD)"}, request.SnippetLanguages...)

// codeHints name the runtime or dependency a generated snippet needs.
var codeHints = map[string]string{
	"Swift (URLSession)":   "Swift 5+; FoundationNetworking supplies URLSession on Linux.",
	"Kotlin (OkHttp)":      "Kotlin 1.9+ with OkHttp 4.x.",
	"Java (java.net.http)": "Java 11+; save as Main.java.",
	"C# (HttpClient)":      "C# 10+ with .NET 6+.",
	"PHP (cURL)":           "PHP 8+ with the cURL extension.",
	"Ruby (Net::HTTP)":     "Ruby 3+.",
	"Rust (reqwest)":       "Rust 1.70+ with reqwest's blocking feature.",
}

// draftPrepared is the draft as cURL and code show it: its own or inherited
// auth and encoded body, with {{variables}} left as they are and no script
// run, so no secret is expanded into what is copied.
func (a *app) draftPrepared(d *requestDocument) (*request.Prepared, error) {
	r := d.draft()
	r.Auth, _ = a.inheritance(r.Collection).InheritAuth(r.Auth)
	if r.Auth.Type == request.AuthOAuth2 {
		// The token this session holds, as a send would use it.
		if in, cfg, err := a.oauthConfig(r.Auth, r.Collection); err == nil {
			tok, _ := in.Tokens.Peek(cfg)
			r.Auth.Token, r.Auth.OAuth2.HeaderPrefix = tok.Access, cfg.HeaderPrefix
		}
	}
	return r.Prepare(nil)
}

func (a *app) openCode() {
	a.code = codeDialog{open: true, language: a.code.language}
	if !slices.Contains(codeLanguages, a.code.language) {
		a.code.language = codeLanguages[0]
	}
}

// codeText is the draft in the dialog's language.
func (a *app) codeText(d *requestDocument) (string, error) {
	req, err := a.draftPrepared(d)
	if err != nil {
		return "", err
	}
	effective := a.transferSettings(d)
	return requestCopyTextPrepared(req, a.code.language, &effective)
}

func (a *app) codeModal(t *ui.Theme) {
	c := ui.Current()
	s, d := &a.code, a.requestDocument
	if !s.open || d == nil {
		s.open = false
		return
	}
	if s.view == nil {
		r := d.draft()
		r.Auth, _ = a.inheritance(r.Collection).InheritAuth(r.Auth)
		s.ntlm = r.Auth.Type == request.AuthNTLM
		text, err := a.codeText(d)
		s.problem = ""
		if err != nil {
			s.problem = err.Error()
		}
		buf := editor.NewBuffer(text)
		if language := codeLanguage(s.language); language != "" {
			buf.SetLanguage(editor.LanguageNamed(language))
		}
		s.view = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.CodeNamed(s.language)}
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, h := c.Size()
	uikit.Modal(&s.open, locales.Code(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(520, h-80)).Children(func() {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
				uikit.DialogTitle(locales.Code()).Grow(1)
				if uikit.Select(&s.language, codeLanguages).Label(locales.CodeLanguage()).Width(uikit.WidthFieldWide).Changed() {
					s.view = nil
				}
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.MinHeight(0), style.Shrink(1), style.MaxHeight(100), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.Hint(locales.VariablesStayAsWrittenAnd())
				if s.language == "JavaScript (fetch)" {
					uikit.Hint(locales.BrowserFetchFollowsBrowserCookie())
				}
				if s.language == "cURL (CMD)" {
					uikit.Hint(locales.PasteIntoInteractiveWindowsCmd())
				}
				if s.language != "cURL" && s.language != "cURL (CMD)" {
					uikit.Hint(locales.NativeSnippetsLeaveRedirectTimeout())
				}
				if s.ntlm {
					uikit.Hint(locales.NtlmCodeHint())
				}
				if hint := codeHints[s.language]; hint != "" {
					uikit.Hint(hint)
				}
				if s.problem != "" {
					uikit.Callout(uikit.CalloutDanger, s.problem, nil)
				}
			})
			if s.view != nil {
				requestCodeEditor(s.view)
			}
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					s.open = false
				}
				if uikit.PrimaryButton(locales.Copy()).Disabled(s.problem != "").Clicked() {
					// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
					c.Services().WriteClipboard(s.view.Buffer.String())
					a.done(locales.CopiedCode(s.language))
				}
			})
		})
	})
}

// codeLanguage is the highlighter for a code language, if the editor has one.
func codeLanguage(language string) string {
	switch language {
	case "JavaScript (fetch)", "Node.js (fetch)", "Node.js (axios)":
		return "JavaScript"
	case "Python (requests)":
		return "Python"
	case "Go (net/http)":
		return "Go"
	case "Swift (URLSession)":
		return "Swift"
	case "Kotlin (OkHttp)":
		return "Kotlin"
	case "Java (java.net.http)":
		return "Java"
	case "C# (HttpClient)":
		return "C#"
	case "PHP (cURL)":
		return "PHP"
	case "Ruby (Net::HTTP)":
		return "Ruby"
	case "Rust (reqwest)":
		return "Rust"
	case "cURL", "cURL (CMD)", "HTTPie":
		return "Shell"
	}
	return ""
}

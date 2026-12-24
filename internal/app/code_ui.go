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
	document *requestDocument
	open     bool
	language string
	problem  string
	ntlm     bool
	view     *editor.State
	// built is the language view shows, so choosing another makes it anew.
	built string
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
	return a.draftPreparedWith(d, nil)
}

func (a *app) openCode() {
	a.openCodeFor(a.requestDocument)
}

func (a *app) openCodeFor(d *requestDocument) {
	a.code = codeDialog{document: d, open: true, language: a.code.language}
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
	s := &a.code
	size := c.Size()
	uikit.Modal(bindField(&s.open), locales.Code(), func() {
		// The dialog is made as it opens, so it reads the document and the
		// language of that moment; choosing another language makes it anew.
		d := s.document
		ui.OnCleanup(func() {
			if !s.open {
				s.document = nil
			}
		})
		f, selected := a.current()
		if d == nil && !selected {
			return
		}
		ui.DynamicOn(observeField(&s.language).Get, func(language string) {
			if s.view == nil || s.built != language {
				s.built = language
				var text string
				var err error
				if d == nil {
					text, err = requestCopyText(f, language, nil)
				} else {
					r := d.draft()
					r.Auth, _ = a.inheritance(r.Collection).InheritAuth(r.Auth)
					s.ntlm = r.Auth.Type == request.AuthNTLM
					text, err = a.codeText(d)
				}
				s.problem = ""
				if err != nil {
					s.problem = err.Error()
				}
				buf := editor.NewBuffer(text)
				if l := codeLanguage(language); l != "" {
					buf.SetLanguage(editor.LanguageNamed(l))
				}
				s.view = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.CodeNamed(language)}
			}
			uikit.DialogColumn(uikit.DialogLarge).Style(style.Height(func() float32 { return min(520, size.Get().Height-80) })).Children(func() {
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
					uikit.DialogTitle(locales.Code()).Style(style.Grow(1))
					uikit.Select(bindField(&s.language), codeLanguages).Label(locales.CodeLanguage()).
						Style(style.Width(uikit.WidthFieldWide))
				})
				ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.MinHeight(0), style.Shrink(1), style.MaxHeight(100), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Hint(locales.VariablesStayAsWrittenAnd())
					if language == "JavaScript (fetch)" {
						uikit.Hint(locales.BrowserFetchFollowsBrowserCookie())
					}
					if language == "cURL (CMD)" {
						uikit.Hint(locales.PasteIntoInteractiveWindowsCmd())
					}
					if language != "cURL" && language != "cURL (CMD)" {
						uikit.Hint(locales.NativeSnippetsLeaveRedirectTimeout())
					}
					if s.ntlm {
						uikit.Hint(locales.NtlmCodeHint())
					}
					if hint := codeHints[language]; hint != "" {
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
					uikit.SecondaryButton(locales.Close()).OnClick(act(func() { s.open = false }))
					copyButton := uikit.PrimaryButton(locales.Copy()).OnClick(act(func() {
						c.WriteClipboard(s.view.Buffer.String())
						a.done(locales.CopiedCode(language))
					}))
					copyButton.Disabled(observeValue(func() bool { return s.problem != "" }).Get)
				})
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

package app

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// markdownOptions follows the window's current theme. Markdown's Theme is a
// concrete look, so it cannot be left on the app's zero Options when Light and
// Dark switch while the window is open. Descriptions can come from an imported
// collection, so their links go through the same confirmation as capture.
func markdownOptions(a *app, opts *markdown.Options) *markdown.Options {
	c := ui.Current()
	opts.Theme = uikit.MarkdownTheme(c.Theme())
	opts.OnLink = func(dest string) {
		if after, ok := strings.CutPrefix(dest, "#"); ok {
			opts.Anchor, opts.AnchorVersion = after, opts.AnchorVersion+1
			return
		}
		a.openCapturedLink(dest)
	}
	return opts
}

// openDocs shows the read-only documentation of a collection or folder.
func (a *app) openDocs(path string) {
	a.docsOpen, a.docsPath = true, path
	if a.docsSampleLang == nil {
		a.docsSampleLang = map[string]int{}
	}
}

// docsModal renders a collection's or folder's Markdown description and the
// requests under it: headers, body, auth with secrets hidden, examples and
// copyable code samples. The same content exports as Markdown or a
// self-contained HTML page.
func (a *app) docsModal(t *ui.Theme) {
	c := ui.Current()
	if !a.docsOpen {
		return
	}
	path := a.docsPath
	var description string
	for _, f := range a.folders {
		if f.Path == path {
			description = f.Description
			break
		}
	}
	entries := docEntries(a.requests, path)
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&a.docsOpen, locales.DocumentationPath(path), func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(680, height-80)).Children(func() {
			uikit.DialogTitle(locales.DocumentationPath(path))
			uikit.Meta(locales.ReadOnlyMarkdownFromThe())
			// TODO(mygo 1.0): .PaddingY(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingY(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceM), 0), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				if strings.TrimSpace(description) == "" {
					uikit.Hint(locales.NoDescriptionYet(docsLevel(path)))
				} else {
					markdown.View(description, markdownOptions(a, &a.docsMarkdown))
				}
				ui.Divider()
				uikit.Label(locales.RequestsCount(len(entries)))
				uikit.Hint(locales.DocumentationSecretsHidden())
				if len(entries) == 0 {
					uikit.Hint(locales.NoRequestsAreSavedUnder())
				}
				for _, entry := range entries {
					a.docsEntryView(t, entry)
				}
			})
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.ExportMarkdown()).Clicked() {
					a.exportDocs(path, description, entries, "md")
				}
				if uikit.SecondaryButton(locales.ExportHtml()).Clicked() {
					a.exportDocs(path, description, entries, "html")
				}
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					a.docsOpen = false
				}
			})
		})
	})
}

// docsEntryView is one request's entry in the documentation view.
func (a *app) docsEntryView(t *ui.Theme, entry docsEntry) {
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Padding(t.Space(uikit.SpaceM), 0), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			uikit.MethodLabel(entry.Method).MinWidth(38).Shrink(0).Height(16)
			uikit.Body(entry.Name).FontWeight(500).Grow(1)
			if entry.Collection != "" {
				uikit.Meta(entry.Collection)
			}
		})
		uikit.Mono(entry.URL).TextColor(t.TextMuted).Selectable()
		if strings.TrimSpace(entry.Description) != "" {
			markdown.View(entry.Description, markdownOptions(a, &a.docsMarkdown))
		}
		uikit.Meta(locales.Auth() + " · " + entry.Auth)
		if len(entry.Headers) > 0 {
			uikit.Label(locales.Headers())
			for _, header := range entry.Headers {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Start)).Children(func() {
					uikit.Mono(header.Name).TextColor(t.TextMuted).MinWidth(uikit.WidthNarrow).Shrink(0)
					uikit.Mono(header.Value).Selectable().Grow(1)
				})
			}
		}
		if entry.Body != "" || entry.BodyNote != "" {
			uikit.Label(locales.Body())
			if entry.BodyNote != "" {
				uikit.Hint(entry.BodyNote)
			}
			if entry.Body != "" {
				uikit.Mono(entry.Body).Selectable()
			}
		}
		if len(entry.Examples) > 0 {
			uikit.Label(locales.Examples())
			for _, example := range entry.Examples {
				label := example.Name
				if label == "" {
					label = statusText(example.Status)
				} else {
					label += " · " + statusText(example.Status)
				}
				uikit.Meta(label)
				for _, header := range example.Headers {
					uikit.Mono(header.Name + ": " + header.Value).TextColor(t.TextMuted).Selectable()
				}
				if example.Body != "" {
					uikit.Mono(example.Body).Selectable()
				}
			}
		}
		if len(entry.Samples) > 0 {
			uikit.Label(locales.CodeSamples())
			key := entry.Collection + "\x00" + entry.Name
			chosen := a.docsSampleLang[key]
			if chosen < 0 || chosen >= len(entry.Samples) {
				chosen = 0
			}
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Wrap(true)).Children(func() {
				for i, sample := range entry.Samples {
					button := uikit.ToolbarButton(sample.Language, sample.Language, i == chosen).Children(func() {
						uikit.Caption(sample.Language)
					})
					if button.Clicked() {
						a.docsSampleLang[key] = i
					}
				}
			})
			uikit.Mono(entry.Samples[chosen].Code).Selectable()
		}
	})
}

func statusText(status int) string {
	if status == 0 {
		return "—"
	}
	return strconv.Itoa(status)
}

// exportDocs writes the documentation to a file the user chooses.
func (a *app) exportDocs(path, description string, entries []docsEntry, format string) {
	var data []byte
	title := locales.ExportMarkdown()
	name := "documentation.md"
	if format == "html" {
		title = locales.ExportHtml()
		name = "documentation.html"
		page, err := docsHTMLFile(path, description, entries)
		if err != nil {
			a.fail(title, err)
			return
		}
		data = page
	} else {
		data = []byte(docsMarkdown(path, description, entries))
	}
	if base := filepath.Base(path); base != "." && base != "/" && base != "" {
		name = base + "." + format
	}
	go guarded(func() {
		target, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: name})
		if err != nil {
			a.fail(title, err)
			return
		}
		if target == "" {
			return
		}
		if err := store.WriteFile(target, data); err != nil {
			a.fail(title, err)
			return
		}
		a.done(locales.DocumentationSavedTo(target))
	})
}

// docsLevel names what a documentation path is.
func docsLevel(path string) string {
	if strings.Contains(path, "/") {
		return "folder"
	}
	return "collection"
}

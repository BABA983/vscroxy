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

// markdownView renders text and follows it and the window's theme. Markdown's
// Theme is a concrete look, so the view is made again when Light and Dark
// switch while the window is open. Descriptions can come from an imported
// collection, so their links go through the same confirmation as capture.
func (a *app) markdownView(text func() string) {
	type look struct {
		text  string
		theme *ui.Theme
	}
	c := ui.Current()
	ui.DynamicOn(func() look { return look{text(), c.Theme()} }, func(v look) {
		// The anchor the reader last followed: the view scrolls to it as it
		// changes, so a heading link in the text moves the page.
		anchor := ui.NewSignal("")
		markdown.View(v.text, &markdown.Options{
			Theme:  uikit.MarkdownTheme(v.theme),
			Anchor: anchor.Get,
			OnLink: func(dest string) bool {
				if after, ok := strings.CutPrefix(dest, "#"); ok {
					anchor.Set(after)
					return true
				}
				a.openCapturedLink(dest)
				return true
			},
		})
	})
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
func (a *app) docsModal() {
	c := ui.Current()
	open := bindField(&a.docsOpen)
	size := c.Size()
	uikit.Modal(open, derive(func() string { return locales.DocumentationPath(a.docsPath) }).Get, func() {
		// The modal outlives the path it shows: the view is made once, so
		// the folder whose documentation the menu asked for is read as the
		// dialog opens, not when the window was built.
		ui.DynamicOn(observeField(&a.docsPath).Get, func(path string) {
			var description string
			for _, f := range a.folders {
				if f.Path == path {
					description = f.Description
					break
				}
			}
			entries := docEntries(a.requests, path)
			uikit.DialogColumn(uikit.DialogLarge).Style(s.Height(func() float32 { return min(680, size.Get().Height-80) })).Children(func() {
				uikit.DialogTitle(locales.DocumentationPath(path))
				uikit.Meta(locales.ReadOnlyMarkdownFromThe())
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(uikit.SpaceM, 0, uikit.SpaceM, 0), s.Gap(uikit.SpaceL)).Children(func() {
					if strings.TrimSpace(description) == "" {
						uikit.Hint(locales.NoDescriptionYet(docsLevel(path)))
					} else {
						a.markdownView(func() string { return description })
					}
					ui.Divider()
					uikit.Label(locales.RequestsCount(len(entries)))
					uikit.Hint(locales.DocumentationSecretsHidden())
					if len(entries) == 0 {
						uikit.Hint(locales.NoRequestsAreSavedUnder())
					}
					for _, entry := range entries {
						a.docsEntryView(entry)
					}
				})
				uikit.DialogFooter().Children(func() {
					uikit.SecondaryButton(locales.ExportMarkdown(), exportIcon).OnClick(act(func() {
						a.exportDocs(path, description, entries, "md")
					}))
					uikit.SecondaryButton(locales.ExportHtml(), exportIcon).OnClick(act(func() {
						a.exportDocs(path, description, entries, "html")
					}))
					uikit.SecondaryButton(locales.Close()).OnClick(act(func() {
						a.docsOpen = false
					}))
				})
			})
		})
	})
}

// docsEntryView is one request's entry in the documentation view.
func (a *app) docsEntryView(entry docsEntry) {
	ui.Column().Style(s.Padding(uikit.SpaceM, 0), s.Gap(uikit.SpaceXS)).Children(func() {
		ui.Row().Style(s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
			uikit.MethodLabel(entry.Method).Style(s.MinWidth(38), s.NoShrink(true), s.Height(16))
			uikit.Body(entry.Name).Style(s.FontWeight(s.Weight(500)), s.Grow(1))
			if entry.Collection != "" {
				uikit.Meta(entry.Collection)
			}
		})
		uikit.Mono(entry.URL).Style(s.TextColor(s.Palette.TextMuted)).Selectable()
		if strings.TrimSpace(entry.Description) != "" {
			a.markdownView(func() string { return entry.Description })
		}
		uikit.Meta(locales.Auth() + " · " + entry.Auth)
		if len(entry.Headers) > 0 {
			uikit.Label(locales.RequestHeadersLabel())
			for _, header := range entry.Headers {
				ui.Row().Style(s.Gap(uikit.SpaceM), s.Align(s.Start)).Children(func() {
					uikit.Mono(header.Name).Style(s.TextColor(s.Palette.TextMuted), s.MinWidth(uikit.WidthNarrow), s.NoShrink(true))
					uikit.Mono(header.Value).Selectable().Style(s.Grow(1))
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
					uikit.Mono(header.Name + ": " + header.Value).Style(s.TextColor(s.Palette.TextMuted)).Selectable()
				}
				if example.Body != "" {
					uikit.Mono(example.Body).Selectable()
				}
			}
		}
		if len(entry.Samples) > 0 {
			uikit.Label(locales.CodeSamples())
			key := entry.Collection + "\x00" + entry.Name
			chosen := func() int {
				i := a.docsSampleLang[key]
				if i < 0 || i >= len(entry.Samples) {
					return 0
				}
				return i
			}
			ui.Row().Style(s.Gap(uikit.SpaceXS), s.Wrap(true)).Children(func() {
				for i, sample := range entry.Samples {
					uikit.ToolbarButton(sample.Language, sample.Language, derive(func() bool { return chosen() == i }).Get).Children(func() {
						uikit.Caption(sample.Language)
					}).OnClick(act(func() {
						a.docsSampleLang[key] = i
					}))
				}
			})
			uikit.Mono(derive(func() string { return entry.Samples[chosen()].Code }).Get).Selectable()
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

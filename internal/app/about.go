package app

// The About window: which vscroxy this is, and the licenses the package
// carries. The texts are the files mygo.json ships as resources; running from
// source finds them at the repository root instead.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	licenseName = "LICENSE"
	noticesName = "THIRD_PARTY_NOTICES.md"
)

// openAbout shows the window and reads the two documents once.
func (a *app) openAbout() {
	a.aboutOpen = true
	a.aboutTab = 0
	a.aboutLicense, a.aboutNotices = shippedText(licenseName), shippedText(noticesName)
}

// shippedText reads a document beside the app: the resources directory of a
// package, the executable's directory, or the repository when run from source.
func shippedText(name string) string {
	var candidates []string
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil && dir != "" {
		candidates = append(candidates, filepath.Join(dir, name))
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
	}
	candidates = append(candidates, name, filepath.Join("..", "..", name))
	for _, path := range candidates {
		if data, err := os.ReadFile(path); err == nil {
			return string(data)
		}
	}
	return ""
}

func (a *app) aboutModal(t *ui.Theme) {
	open, tab := bindField(&a.aboutOpen), bindField(&a.aboutTab)
	uikit.Modal(open, locales.AboutVscroxy(), func() {
		// A license reads at 60–75 characters a line, so the sheet is the
		// narrow tier: a wider one leaves the text running across the dialog.
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(locales.AboutVscroxy())
			uikit.Tabs(tab, "About "+brand.DisplayName, locales.License(), locales.ThirdPartyNotices())
			uikit.PaneScroll().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				// The two pages differ in what they show, so the chosen one
				// is made as the tab changes, not on every tick.
				ui.Show(func() bool { return tab.Get() == 1 }, func() {
					uikit.Meta(locales.AboutNoticesHint())
					if a.aboutNotices == "" {
						uikit.Hint(locales.AboutNoticesMissing())
					} else {
						markdown.View(withoutComments(a.aboutNotices), markdownOptions(a, &a.aboutMarkdown))
					}
				}, func() {
					row := func(label, value string) {
						uikit.FormRow(label, "", "", func() { uikit.Body(value) })
					}
					ui.Form(func() {
						row(locales.Version(), version.String())
						row(locales.Commit(), valueOrUnknown(version.CommitString()))
						row(locales.Platform(), version.Platform())
						row(locales.License(), "GPL-3.0")
					})
					uikit.Meta(locales.AboutLicenseLine())
					ui.Divider()
					if a.aboutLicense == "" {
						uikit.Hint(locales.AboutLicenseMissing())
					} else {
						markdown.View(a.aboutLicense, markdownOptions(a, &a.aboutMarkdown))
					}
				})
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Close()).OnClick(act(func() { a.aboutOpen = false }))
			})
		})
	})
}

// withoutComments drops HTML comment lines, such as the generator's markers,
// which the Markdown view would otherwise show as text.
func withoutComments(text string) string {
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "<!--") && strings.HasSuffix(trimmed, "-->") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func valueOrUnknown(value string) string {
	if value == "" {
		return locales.Unknown()
	}
	return value
}

package app

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// historyView is the local history of one collection file. The backup list
// comes from store, the chosen version is compared with the file as it is now,
// and a restore goes through the same versioned write the app uses for saves.
type historyView struct {
	open    bool
	title   string
	target  string
	entries []store.BackupEntry
	picked  int
	list    ui.ListState
	diff    *editor.DiffState
	shown   string
	confirm bool
}

// savedRequestPath finds the library file of r. The marshalled bytes identify
// it exactly, including the name escape and any same-name request's numbered
// suffix; the name path is only a fallback for a file edited outside the app.
func (a *app) savedRequestPath(r savedRequest) (string, error) {
	if a.library.root == "" {
		return "", errors.New("no library folder is open")
	}
	files, err := libraryFiles(a.requests, a.folders, a.library.folderOrder)
	if err != nil {
		return "", err
	}
	fileRequest := r.Request
	fileRequest.Collection = "" // the directory, not the JSON, holds it
	want, err := marshalFile(savedRequest{Request: fileRequest, Source: r.Source})
	if err != nil {
		return "", err
	}
	for name, data := range files {
		if strings.HasSuffix(name, requestFileSuffix) && bytes.Equal(data, want) {
			return filepath.Join(a.library.root, filepath.FromSlash(name)), nil
		}
	}
	name := path.Join(dirOf(r.Collection), escapeName(r.Name)+requestFileSuffix)
	return filepath.Join(a.library.root, filepath.FromSlash(name)), nil
}

func (a *app) folderFilePath(collection string) string {
	name := path.Join(dirOf(collection), folderFileName)
	return filepath.Join(a.library.root, filepath.FromSlash(name))
}

// openRequestHistory shows the versions of one saved request's file.
func (a *app) openRequestHistory(key string) {
	i := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.key() == key })
	if i < 0 {
		a.warn(locales.LocalHistoryMissing())
		return
	}
	target, err := a.savedRequestPath(a.requests[i])
	if err != nil {
		a.fail(locales.LocalHistory(), err)
		return
	}
	a.openLocalHistory(target, locales.LocalHistoryFor(a.requests[i].Name))
}

// openFolderHistory shows the versions of one collection's or folder's
// folder.json. Its path names the level in the collection tree.
func (a *app) openFolderHistory(collection string) {
	title := locales.LocalHistoryFor(collection)
	if collection == "" {
		title = locales.LocalHistoryFor(locales.SavedRequests())
	}
	a.openLocalHistory(a.folderFilePath(collection), title)
}

func (a *app) libraryBackupDir() string {
	if a.library.backupDir != "" {
		return a.library.backupDir
	}
	return a.backupDir
}

func (a *app) openLocalHistory(target, title string) {
	entries, err := store.ListBackups(a.libraryBackupDir(), target)
	if err != nil {
		a.fail(locales.LocalHistory(), err)
		return
	}
	a.history = historyView{open: true, title: title, target: target, entries: entries}
	a.history.list.Selected = &a.history.picked
	a.history.list.Key = func(i int) any { return a.history.entries[i].Path }
	a.history.list.Label = func(i int) string { return historyEntryLabel(a.history.entries[i]) }
	a.invalidate()
}

// historyEntryLabel gives a backup's time in the reader's own locale, with
// the same shape wherever the time appears.
func historyEntryLabel(entry store.BackupEntry) string {
	return locales.SavedAt(entry.At.Local().Format("2006-01-02 15:04:05"))
}

// historyEntryAge says how long ago a version was saved, as the list reads
// it: "just now", "12 min ago", "2 hours ago", "yesterday", "5 days ago".
// The list keeps the absolute time in the row's tip; a relative time is what
// tells one version from the next at a glance.
func historyEntryAge(at time.Time) string {
	at, now := at.Local(), time.Now()
	elapsed := now.Sub(at)
	switch {
	case elapsed < time.Minute:
		return locales.JustNow()
	case elapsed < 2*time.Hour:
		// Minutes cover the first two hours: "1 hours ago" reads badly, and
		// a version saved shortly before midnight is still "40 min ago".
		return locales.MinutesAgo(int(elapsed.Minutes()))
	case elapsed < 24*time.Hour:
		return locales.HoursAgo(int(elapsed.Hours()))
	case sameDay(at, now.AddDate(0, 0, -1)):
		return locales.Yesterday()
	default:
		days := int(elapsed.Hours() / 24)
		return locales.DaysAgo(max(days, 2))
	}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// restoreHistory replaces the current file with the chosen version. It
// backs up the current file first, so the restore is a new history entry and
// can be undone by restoring the entry it just made.
func (a *app) restoreHistory() {
	v := &a.history
	if v.picked < 0 || v.picked >= len(v.entries) {
		return
	}
	entry := v.entries[v.picked]
	data, err := os.ReadFile(entry.Path)
	if err != nil {
		a.fail(locales.LocalHistory(), err)
		return
	}
	if err := store.WriteFileVersioned(v.target, store.Collection, data, a.libraryBackupDir()); err != nil {
		a.fail(locales.RestoreVersion(), err)
		return
	}
	v.open = false
	a.loadRequestLibrary()
	a.refreshDocuments()
	a.done(locales.RestoredVersion(historyEntryLabel(entry)))
}

// historyModal lists the backups newest first, with a diff of the selected
// version against the file as it is now. Restoring takes one confirmation.
func (a *app) historyModal(t *ui.Theme) {
	c := ui.Current()
	v := &a.history
	if !v.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&v.open, v.title, func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(620, height-80)).Children(func() {
			uikit.DialogTitle(v.title)
			if v.confirm {
				if v.picked < 0 || v.picked >= len(v.entries) {
					v.confirm = false
					return
				}
				uikit.Hint(locales.RestoreVersionConfirm(historyEntryLabel(v.entries[v.picked])))
				uikit.Meta(locales.RestoreVersionDetail())
				uikit.DialogFooter().Children(func() {
					if uikit.SecondaryButton(locales.Cancel()).Clicked() {
						v.confirm = false
					}
					if uikit.PrimaryButton(locales.RestoreVersion()).Clicked() {
						a.restoreHistory()
					}
				})
				return
			}
			uikit.Meta(locales.LocalHistoryHint())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				a.historyList(t, v)
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					if v.picked >= 0 && v.picked < len(v.entries) {
						a.historyDiff(t, v)
					} else {
						uikit.Meta(locales.NoSavedVersions())
					}
				})
			})
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Cancel()).Clicked() {
					v.open = false
				}
				if uikit.PrimaryButton(locales.RestoreVersionEllipsis()).Disabled(len(v.entries) == 0).Clicked() {
					v.confirm = true
				}
			})
		})
	})
}

func (a *app) historyList(t *ui.Theme, v *historyView) {
	c := ui.Current()
	pick := *t
	pick.Accent, pick.AccentText = s.Color{}, t.Text
	pick.SurfaceHover = s.Color{}
	c.SetTheme(&pick)
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Rows is not in 1.0: see docs/ui/migration.md
	ui.List(&v.list, len(v.entries)).Label(locales.SavedVersions()).Style(s.Width(260), s.NoShrink(true), s.Height(s.Fill), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceHair))).Rows(func(row ui.ListRow) {
		c := row.Context
		c.SetTheme(t)
		entry := v.entries[row.Index]
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		line := ui.Row(c).Style(s.Height(uikit.HeightControl), s.Padding(0, t.Space(uikit.SpaceS)), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center), s.Radius(uikit.RadiusControl))
		if row.Selected() {
			uikit.Selected(c, line, true)
		}
		line.Children(func() {
			uikit.Body(c, historyEntryAge(entry.At)).Grow(1).MinWidth(0).SingleLine().FontFeatures("tnum")
		})
		uikit.Tip(c, line, historyEntryLabel(entry))
	})
	c.SetTheme(t)
}

// historyDiff compares the chosen backup with the file on disk. It is
// read-only: restoring is the only way to replace the current version.
func (a *app) historyDiff(t *ui.Theme, v *historyView) {
	entry := v.entries[v.picked]
	if v.diff == nil || v.shown != entry.Path {
		oldData, err := os.ReadFile(entry.Path)
		if err != nil {
			uikit.ErrorText(err.Error())
			return
		}
		current, err := os.ReadFile(v.target)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			uikit.ErrorText(err.Error())
			return
		}
		language := editor.LanguageFor(filepath.Base(v.target))
		old := editor.NewBuffer(string(oldData))
		currentBuffer := editor.NewBuffer(string(current))
		old.SetLanguage(language)
		currentBuffer.SetLanguage(language)
		v.diff = &editor.DiffState{Old: old, New: currentBuffer, Layout: editor.DiffSplit, SplitPercent: a.diffSplit, Wrap: true}
		v.shown = entry.Path
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceL)), s.Padding(0, 0, t.Space(uikit.SpaceXS), 0)).Children(func() {
		uikit.Caption(locales.SelectedVersion()).Grow(1)
		uikit.Caption(locales.CurrentVersion()).Grow(1)
	})
	v.diff.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	// A diff viewer has no focus query of its own in MyGo: its sides stay
	// quiet as a preview rather than showing caret marks nobody placed.
	v.diff.Theme = uikit.EditorThemeFor(t, false)
	// A change keeps one plain bar per side. MyGo's default indicators stripe
	// a deletion and fill an addition; a version's old and new sides read as
	// the same kind of mark in the danger and success inks instead.
	v.diff.Indicators = editor.DiffNoIndicators
	view := editor.DiffView(v.diff).Grow(1).MinHeight(0).FillWidth()
	diffBars(view, v.diff, t)
	a.diffSplit = v.diff.SplitPercent
}

// diffBars draws the solid change bars of a side-by-side history diff over
// its gutter edges: the deleted lines in danger, the added ones in success.
// It runs in the diff's own paint, so the bars scroll, wrap and fold with the
// lines the viewer laid out.
func diffBars(view ui.Element, d *editor.DiffState, t *ui.Theme) {
	view.DrawOver(func(p *ui.Painter, r ui.Rect) {
		scroll := float32(d.ScrollY())
		bar := func(side editor.DiffSide, start, end int, x float32, ink s.Color) {
			if start >= end {
				return
			}
			top := float32(d.LineTop(side, start)) - scroll
			bottom := float32(d.LineTop(side, end)) - scroll
			top, bottom = max(top, 0), min(bottom, r.H)
			if bottom <= top {
				return
			}
			p.Fill(ui.Rect{X: r.X + x, Y: r.Y + top, W: 4, H: bottom - top}, ink, 0)
		}
		for _, h := range d.Hunks() {
			bar(editor.DiffOld, h.OldStart, h.OldEnd, 0, t.Danger)
			bar(editor.DiffNew, h.NewStart, h.NewEnd, diffNewSideX(d, r.W), t.Success)
		}
	})
}

// diffNewSideX is where the new side's gutter starts in a split diff: the old
// side's share of the room, then the one-point divider. A unified diff, or
// one with no share, starts both sides at the same edge.
func diffNewSideX(d *editor.DiffState, width float32) float32 {
	if d.Layout == editor.DiffUnified {
		return 0
	}
	share := float32(0.5) // no stored share: the sides take halves
	if d.SplitPercent > 0 {
		share = min(d.SplitPercent, 100) / 100
	}
	return share*max(width-1, 0) + 1
}

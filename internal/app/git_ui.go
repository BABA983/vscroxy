package app

import (
	"errors"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// gitPanel is Tools → Git: the project folder's status, one file's diff and a
// commit of the selected files. Git runs off the UI thread; every result is
// checked against the folder, root and path it was started for, so a late
// answer cannot replace a newer one.
type gitPanel struct {
	dir      string
	root     string
	branch   string
	detached string
	files    []gitFile
	more     bool

	loaded  bool
	loading bool
	// problem is "missing-git", "not-a-repo", or git's own message.
	problem string

	chosen      string
	diff        string
	diffCut     bool
	diffBusy    bool
	diffProblem string

	// selected is the list's chosen file, keyed by path so a refresh keeps
	// the reader on the same change.
	selected   *ui.Signal[string]
	message    string
	committing bool
}

var gitIcon = lucide.GitBranch()

// resetGit forgets a project folder's panel, so the next draw reads the new
// one from scratch.
func (a *app) resetGit() {
	a.git = gitPanel{}
}

// refreshGit reads the working tree in the background and publishes it on the
// UI thread.
func (a *app) refreshGit() {
	dir := a.projectDir
	if dir == "" || a.git.loading {
		return
	}
	a.git.loading, a.git.problem = true, ""
	load := func() {
		tree, err := gitStatus(dir)
		apply := func() {
			// The Tools window is not the window Update repaints.
			defer a.invalidateTools()
			if a.projectDir != dir {
				return
			}
			a.git.loading = false
			if a.git.dir != dir {
				a.git = gitPanel{dir: dir, loading: false}
			}
			switch {
			case errors.Is(err, errGitMissing):
				a.git.problem, a.git.loaded = "missing-git", true
				return
			case errors.Is(err, errNotGitRepo):
				a.git.problem, a.git.loaded = "not-a-repo", true
				return
			case err != nil:
				a.git.problem, a.git.loaded = err.Error(), true
				return
			}
			chosen := map[string]bool{}
			for _, file := range a.git.files {
				if file.Selected {
					chosen[file.Path] = true
				}
			}
			for i := range tree.Files {
				tree.Files[i].Selected = chosen[tree.Files[i].Path]
			}
			a.git.root, a.git.branch, a.git.detached = tree.Root, tree.Branch, tree.Detached
			a.git.files, a.git.more, a.git.loaded, a.git.problem = tree.Files, tree.More, true, ""
			if a.git.chosen != "" && !slices.ContainsFunc(a.git.files, func(f gitFile) bool { return f.Path == a.git.chosen }) {
				a.git.chosen, a.git.diff, a.git.diffProblem = "", "", ""
			}
			if a.git.chosen == "" && len(a.git.files) > 0 {
				a.chooseGitFile(a.git.files[0].Path)
			} else if a.git.chosen != "" && !a.git.diffBusy {
				a.chooseGitFile(a.git.chosen)
			}
		}
		if a.win == nil {
			apply()
			return
		}
		a.win.Update(apply)
	}
	if a.win == nil {
		load()
		return
	}
	go guarded(func() { load() })
}

// chooseGitFile shows one file's diff. A result for another path, or for
// another repository root, is dropped.
func (a *app) chooseGitFile(path string) {
	index := slices.IndexFunc(a.git.files, func(f gitFile) bool { return f.Path == path })
	if index < 0 {
		return
	}
	if a.git.chosen != path {
		a.git.chosen, a.git.diff, a.git.diffCut = path, "", false
		a.git.diffProblem, a.git.diffBusy = "", true
	}
	file, root := a.git.files[index], a.git.root
	show := func() {
		text, cut, err := gitDiff(root, file)
		apply := func() {
			defer a.invalidateTools()
			if a.git.chosen != path || a.git.root != root {
				return
			}
			a.git.diffBusy = false
			if err != nil {
				a.git.diffProblem = err.Error()
				return
			}
			a.git.diff, a.git.diffCut, a.git.diffProblem = text, cut, ""
		}
		if a.win == nil {
			apply()
			return
		}
		a.win.Update(apply)
	}
	if a.win == nil {
		show()
		return
	}
	go guarded(func() { show() })
}

// commitGit commits the selected files with the message the page holds.
func (a *app) commitGit() {
	if a.git.committing || a.git.root == "" {
		return
	}
	var files []gitFile
	for _, file := range a.git.files {
		if file.Selected {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		a.warn(locales.GitSelectAtLeastOneFile())
		return
	}
	if strings.TrimSpace(a.git.message) == "" {
		a.warn(locales.GitEnterACommitMessage())
		return
	}
	root, message := a.git.root, a.git.message
	a.git.committing = true
	commit := func() {
		err := gitCommit(root, files, message)
		apply := func() {
			a.git.committing = false
			if err != nil {
				a.fail(locales.GitCommit(), err)
				return
			}
			a.git.message = ""
			a.done(locales.GitCommitted(len(files)))
			a.refreshGit()
		}
		if a.win == nil {
			apply()
			return
		}
		a.win.Update(apply)
	}
	if a.win == nil {
		commit()
		return
	}
	go guarded(func() { commit() })
}

// initGit makes the project folder a repository, then reads it again.
func (a *app) initGit() {
	dir := a.projectDir
	if dir == "" || a.git.loading {
		return
	}
	a.git.loading = true
	init := func() {
		err := gitInit(dir)
		apply := func() {
			a.git.loading = false
			if a.projectDir != dir {
				return
			}
			if err != nil {
				a.fail(locales.GitInitializeRepository(), err)
				return
			}
			a.resetGit()
			a.refreshGit()
		}
		if a.win == nil {
			apply()
			return
		}
		a.win.Update(apply)
	}
	if a.win == nil {
		init()
		return
	}
	go guarded(func() { init() })
}

// gitPage is Tools → Git.
func (a *app) gitPage(active bool) {
	ui.Show(observeValue(func() bool { return a.projectDir == "" }), func() {
		uikit.EmptyState(locales.GitNoProjectFolder(), locales.GitNoProjectFolderHint(), func() {
			uikit.SecondaryButton(locales.OpenSettings(), settingsIcon).OnClick(act(func() {
				a.openSettings(0)
			}))
		})
	}, func() {
		a.gitBody(active)
	})
}

// gitBody is the page of a folder: the changes and their commit message, and
// the chosen change's diff.
func (a *app) gitBody(active bool) {
	// The folder the page shows follows the project: a new one is read, as
	// the page used to notice on its next frame.
	ui.Watch(observeField(&a.projectDir).Get, func(dir, _ string) {
		if a.git.dir != dir && !a.git.loading {
			a.refreshGit()
		}
	})
	if a.git.dir != a.projectDir && !a.git.loading {
		a.refreshGit()
	}
	ui.Show(observeValue(func() bool { return a.git.problem == "missing-git" || a.git.problem == "not-a-repo" }), func() {
		a.gitProblem()
	}, func() {
		ui.Column().Style(s.Width(a.toolListWidth(330)), s.NoShrink(true), s.MinHeight(0), s.Padding(0, uikit.PanelPadding, uikit.PanelPadding, uikit.PanelPadding), s.Gap(uikit.SpaceM)).Children(func() {
			ui.Row().Style(s.Height(uikit.HeightPageRow), s.NoShrink(true), s.Gap(uikit.SpaceXS), s.Align(s.Center)).Children(func() {
				uikit.Heading(locales.Git()).Style(s.TextColor(s.Palette.Text), s.Grow(1))
				uikit.RowIconButton(locales.Refresh(), locales.Refresh(), lucide.RefreshCw()).
					Disabled(observeValue(func() bool { return a.git.loading }).Get).
					OnClick(act(a.refreshGit))
			})
			uikit.Meta(observeField(&a.projectDir).Get).Style(s.SingleLine(true))
			ui.Show(observeValue(func() bool { return a.git.loading && !a.git.loaded }), func() {
				uikit.Meta(locales.GitLoadingChanges())
			}, func() {
				ui.Show(observeValue(func() bool { return a.git.problem != "" }), func() {
					uikit.ErrorText(observeField(&a.git.problem).Get).Style(s.MaxLines(4))
				}, func() {
					ui.Show(observeValue(func() bool { return a.git.branch != "" }), func() {
						uikit.Meta(derive(func() string { return locales.GitOnBranch(a.git.branch) }).Get)
					}, func() {
						ui.Show(observeValue(func() bool { return a.git.detached != "" }), func() {
							uikit.Meta(derive(func() string { return locales.GitDetachedAt(a.git.detached) }).Get)
						})
					})
					ui.Show(observeValue(func() bool { return a.git.more }), func() {
						uikit.Meta(locales.GitOnlyTheFirstChangesAreShown(gitStatusLimit))
					})
					a.gitFileList(active)
					uikit.TextArea(bindField(&a.git.message), locales.GitCommitMessage()).Placeholder(locales.GitCommitMessageHint()).
						Key("git-commit-message").
						Style(s.Height(72)).
						Disabled(observeValue(func() bool { return a.git.committing }).Get)
					uikit.PrimaryButton(locales.GitCommitSelected(), lucide.GitCommitHorizontal()).
						Disabled(derive(func() bool { return a.git.committing || !a.gitHasSelection() }).Get).
						OnClick(act(a.commitGit))
				})
			})
		})
		ui.Divider()
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(0, uikit.PanelPadding, uikit.PanelPadding, uikit.PanelPadding), s.Gap(uikit.SpaceM)).Children(func() {
			ui.Show(derive(func() bool {
				_, ok := a.gitChosenFile()
				return !ok
			}),

				func() {
					uikit.EmptyState(locales.GitSelectAChangedFile(), locales.GitSelectAChangedFileHint(), func() {})
				}, func() {
					file, _ := a.gitChosenFile()
					ui.Row().Style(s.Height(uikit.HeightPageRow), s.NoShrink(true), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
						uikit.Caption(gitStatusLabel(file.Code)).Style(s.TextColor(gitStatusColor(file.Code)))
						uikit.DataBody(derive(func() string {
							chosen, _ := a.gitChosenFile()
							return chosen.Path
						}).Get).Style(s.TextColor(s.Palette.Text), s.Grow(1), s.SingleLine(true))
					})
					ui.Show(derive(func() bool {
						chosen, _ := a.gitChosenFile()
						return chosen.Orig != ""
					}),

						func() {
							uikit.Meta(derive(func() string {
								chosen, _ := a.gitChosenFile()
								return locales.GitRenamedFrom(chosen.Orig)
							}).Get).Style(s.Font(uikit.FontMono), s.SingleLine(true))
						})
					ui.Show(observeValue(func() bool { return a.git.diffProblem != "" }), func() {
						uikit.ErrorText(observeField(&a.git.diffProblem).Get).Style(s.MaxLines(4))
					}, func() {
						ui.Show(observeValue(func() bool { return a.git.diffBusy }), func() {
							uikit.Meta(locales.GitLoadingDiff())
						})
						ui.Show(observeValue(func() bool { return a.git.diffCut }), func() {
							uikit.Meta(locales.GitDiffIsCutAt1Mib())
						})
						ui.DynamicOn(observeField(&a.git.diff).Get, func(text string) {
							if diff := gitPatch(text); diff != nil {
								uikit.DiffView(diff).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
								return
							}
							uikit.TextArea(bindField(&a.git.diff), locales.GitDiff()).ReadOnly(true).
								Key("git-diff-"+file.Path).
								Style(s.Font(uikit.FontMono), s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
						})
					})
				})
		})
	})
}

// gitPatch is the diff of one file as added and removed lines, or nil for a
// text that holds none: a binary file, a change of mode alone, a note, or a
// diff cut in the middle.
func gitPatch(text string) *editor.DiffState {
	files, err := editor.ParsePatch(text)
	if err != nil || len(files) != 1 || len(files[0].Hunks) == 0 {
		return nil
	}
	diff := &editor.DiffState{Layout: editor.DiffUnified, Wrap: true,
		Font: editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}, Theme: uikit.EditorThemeFor(false)}
	diff.SetPatch(files[0])
	return diff
}

// gitProblem is the page without a repository: missing git, or a folder to
// initialize.
func (a *app) gitProblem() {
	title, hint := locales.GitNotInstalled(), locales.GitInstallGitAndRefresh()
	actions := func() {
		uikit.SecondaryButton(locales.Refresh(), refreshIcon).OnClick(act(a.refreshGit))
	}
	if a.git.problem == "not-a-repo" {
		title, hint = locales.GitThisFolderIsNotARepository(), locales.GitInitializeOneHereOrChoose()
		actions = func() {
			uikit.PrimaryButtonBusy(locales.GitInitializeRepository(), observeValue(func() bool { return a.git.loading }).Get, gitIcon).
				OnClick(act(a.initGit))
			uikit.SecondaryButton(locales.Refresh(), refreshIcon).OnClick(act(a.refreshGit))
		}
	}
	uikit.EmptyState(title, hint, actions)
}

// gitFileList is the changed files with a checkbox for each one to commit.
func (a *app) gitFileList(active bool) {
	files := collectionValues(func() []gitFile { return a.git.files })
	chosen := a.git.selection()
	uikit.DataList(files, func(f gitFile) string { return f.Path }, func(f gitFile, r ui.ListRow) {
		path := f.Path
		// The list shows no selection wash: the diff beside it names the
		// file, and a wash would fight the status marks.
		row := ui.Row().Style(s.Height(uikit.HeightControl), s.Padding(0, uikit.SpaceS), s.Gap(uikit.SpaceS), s.Align(s.Center), s.Radius(uikit.RadiusControl))
		row.Children(func() {
			uikit.Checkbox(gitFileChecked(a, path), "").Label(locales.GitSelectFile(path))
			uikit.DataMeta(gitLetter(f.Code)).Style(s.TextColor(gitStatusColor(f.Code)), s.Width(18))
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				uikit.Body(derive(func() string { return gitFilePath(a, path) }).Get).Style(s.TextColor(s.Palette.Text), s.SingleLine(true))
				ui.Show(derive(func() bool { return gitFileOrig(a, path) != "" }), func() {
					uikit.Meta(derive(func() string { return locales.GitRenamedFrom(gitFileOrig(a, path)) }).Get).Style(s.SingleLine(true))
				})
			})
		})
	}).Select(chosen).Label(locales.GitChangedFiles()).Style(s.Grow(1), s.MinHeight(0), s.Gap(uikit.SpaceHair))
	// The chosen row is the diff's file; a row the refresh dropped leaves the
	// diff on the last one it showed.
	ui.Watch(chosen.Get, func(path, _ string) {
		if path != "" && path != a.git.chosen {
			a.chooseGitFile(path)
			changed()
		}
	})
}

// selection is the list's chosen file, keyed by path; it is made on first use,
// so a command that moves the choice and the page that shows it share it.
func (g *gitPanel) selection() *ui.Signal[string] {
	if g.selected == nil {
		g.selected = ui.NewSignal(g.chosen)
	}
	return g.selected
}

// gitFileChecked is one row's commit checkbox: a signal over the file the
// row names, kept in step both ways, since a refresh replaces the slice the
// row was made from.
func gitFileChecked(a *app, path string) *ui.Signal[bool] {
	sel := ui.NewSignal(gitFileSelected(a, path))
	ui.Watch(sel.Get, func(v, _ bool) {
		if i := gitFileIndex(a, path); i >= 0 && a.git.files[i].Selected != v {
			a.git.files[i].Selected = v
			changed()
		}
	})
	ui.Watch(derive(func() bool { return gitFileSelected(a, path) }).Get, func(v, _ bool) {
		if v != sel.Peek() {
			sel.Set(v)
		}
	})
	return sel
}

// gitFileIndex is the row of the change at path, or -1 once it is gone.
func gitFileIndex(a *app, path string) int {
	return slices.IndexFunc(a.git.files, func(f gitFile) bool { return f.Path == path })
}

func gitFileSelected(a *app, path string) bool {
	if i := gitFileIndex(a, path); i >= 0 {
		return a.git.files[i].Selected
	}
	return false
}

func gitFileOrig(a *app, path string) string {
	if i := gitFileIndex(a, path); i >= 0 {
		return a.git.files[i].Orig
	}
	return ""
}

func gitFilePath(a *app, path string) string {
	if i := gitFileIndex(a, path); i >= 0 {
		return a.git.files[i].Path
	}
	return path
}

func (a *app) gitHasSelection() bool {
	return slices.ContainsFunc(a.git.files, func(f gitFile) bool { return f.Selected })
}

func (a *app) gitChosenFile() (gitFile, bool) {
	i := slices.IndexFunc(a.git.files, func(f gitFile) bool { return f.Path == a.git.chosen })
	if i < 0 {
		return gitFile{}, false
	}
	return a.git.files[i], true
}

// gitLetter is the one letter a row shows: the staged status when there is
// one, else the working tree's. Conflicts and untracked files have their own.
func gitLetter(code string) string {
	switch {
	case code == "??":
		return "U"
	case strings.ContainsRune(code, 'U') || code == "AA" || code == "DD":
		return "!"
	case code[0] != ' ':
		return string(code[0])
	default:
		return string(code[1])
	}
}

func gitStatusLabel(code string) string {
	switch {
	case code == "??":
		return locales.GitNewFile()
	case strings.ContainsRune(code, 'U') || code == "AA" || code == "DD":
		return locales.GitConflict()
	}
	letter := gitLetter(code)
	switch letter {
	case "A":
		return locales.GitAdded()
	case "C":
		return locales.GitCopied()
	case "D":
		return locales.GitDeleted()
	case "M":
		return locales.GitModified()
	case "R":
		return locales.GitRenamed()
	case "T":
		return locales.GitTypeChanged()
	default:
		return locales.ChangedLetter(letter)
	}
}

func gitStatusColor(code string) s.Color {
	switch {
	case code == "??" || gitLetter(code) == "A":
		return uikit.P.Success
	case gitLetter(code) == "D" || gitLetter(code) == "!":
		return uikit.P.Danger
	case gitLetter(code) == "R" || gitLetter(code) == "C":
		return uikit.P.Info
	default:
		return uikit.P.Warning
	}
}

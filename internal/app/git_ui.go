package app

import (
	"errors"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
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

	list       ui.ListState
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
	a.git.chosen, a.git.diff, a.git.diffCut = path, "", false
	a.git.diffProblem, a.git.diffBusy = "", true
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
			a.git.diff, a.git.diffCut = text, cut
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
func (a *app) gitPage(t *ui.Theme, top float32, active bool) {
	c := ui.Current()
	if a.projectDir == "" {
		uikit.EmptyState(locales.GitNoProjectFolder(), locales.GitNoProjectFolderHint(), func() {
			if uikit.SecondaryButton(locales.OpenSettings()).Clicked() {
				a.openSettings(0)
			}
		})
		return
	}
	if a.git.dir != a.projectDir && !a.git.loading {
		a.refreshGit()
	}
	if a.git.problem == "missing-git" || a.git.problem == "not-a-repo" {
		a.gitProblem(t)
		return
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(330), s.MinHeight(0), s.Padding(top, t.Space(uikit.SpaceL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
			uikit.Heading(locales.Git()).TextColor(t.Text).Grow(1)
			if uikit.RowIconButton(locales.Refresh(), locales.Refresh(), lucide.RefreshCw()).Disabled(a.git.loading).Clicked() {
				a.refreshGit()
			}
		})
		uikit.Meta(a.projectDir).SingleLine()
		if a.git.loading && !a.git.loaded {
			uikit.Meta(locales.GitLoadingChanges())
			return
		}
		if a.git.problem != "" {
			uikit.ErrorText(a.git.problem).MaxLines(4)
			return
		}
		switch {
		case a.git.branch != "":
			uikit.Meta(locales.GitOnBranch(a.git.branch))
		case a.git.detached != "":
			uikit.Meta(locales.GitDetachedAt(a.git.detached))
		}
		if a.git.more {
			uikit.Meta(locales.GitOnlyTheFirstChangesAreShown(gitStatusLimit))
		}
		a.gitFileList(t, active)
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key("git-commit-message")
		uikit.TextArea(&a.git.message).Label(locales.GitCommitMessage()).
			Placeholder(locales.GitCommitMessageHint()).Height(72).Disabled(a.git.committing)
		if uikit.PrimaryButton(locales.GitCommitSelected()).Disabled(a.git.committing || !a.gitHasSelection()).Clicked() {
			a.commitGit()
		}
	})
	ui.Divider()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(top, t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL), t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
		file, ok := a.gitChosenFile()
		if !ok {
			uikit.EmptyState(locales.GitSelectAChangedFile(), locales.GitSelectAChangedFileHint(), func() {})
			return
		}
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			uikit.Caption(gitStatusLabel(file.Code)).TextColor(gitStatusColor(t, file.Code))
			uikit.DataBody(file.Path).TextColor(t.Text).Grow(1).SingleLine()
		})
		if file.Orig != "" {
			uikit.Meta(locales.GitRenamedFrom(file.Orig)).Font(uikit.FontMono).SingleLine()
		}
		if a.git.diffProblem != "" {
			uikit.ErrorText(a.git.diffProblem).MaxLines(4)
			return
		}
		if a.git.diffBusy {
			uikit.Meta(locales.GitLoadingDiff())
		}
		if a.git.diffCut {
			uikit.Meta(locales.GitDiffIsCutAt1Mib())
		}
		c.Key("git-diff-" + file.Path)
		uikit.TextArea(&a.git.diff).ReadOnly(true).Font(uikit.FontMono).
			Label(locales.GitDiff()).Grow(1).MinHeight(0).FillWidth()
	})
}

// gitProblem is the page without a repository: missing git, or a folder to
// initialize.
func (a *app) gitProblem(t *ui.Theme) {
	title, hint := locales.GitNotInstalled(), locales.GitInstallGitAndRefresh()
	actions := func() {
		if uikit.SecondaryButton(locales.Refresh()).Clicked() {
			a.refreshGit()
		}
	}
	if a.git.problem == "not-a-repo" {
		title, hint = locales.GitThisFolderIsNotARepository(), locales.GitInitializeOneHereOrChoose()
		actions = func() {
			if uikit.PrimaryButtonBusy(locales.GitInitializeRepository(), a.git.loading).Clicked() {
				a.initGit()
			}
			if uikit.SecondaryButton(locales.Refresh()).Clicked() {
				a.refreshGit()
			}
		}
	}
	uikit.EmptyState(title, hint, actions)
}

// gitFileList is the changed files with a checkbox for each one to commit.
func (a *app) gitFileList(t *ui.Theme, active bool) {
	c := ui.Current()
	files := a.git.files
	choice := slices.IndexFunc(files, func(f gitFile) bool { return f.Path == a.git.chosen })
	a.git.list.Selected = &choice
	a.git.list.Key = func(i int) any { return files[i].Path }
	a.git.list.Label = func(i int) string { return files[i].Path }
	pick := *t
	pick.Accent, pick.AccentText = s.Color{}, t.Text
	pick.SurfaceHover = s.Color{}
	c.SetTheme(&pick)
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Rows is not in 1.0: see docs/ui/migration.md
	list := ui.List(&a.git.list, len(files)).Label(locales.GitChangedFiles()).Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceHair))).Rows(func(row ui.ListRow) {
		c := row.Context
		c.SetTheme(t)
		file := &a.git.files[row.Index]
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		r := ui.Row(c).Style(s.Height(uikit.HeightControl), s.Padding(0, t.Space(uikit.SpaceS)), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center), s.Radius(uikit.RadiusControl))
		if row.Selected() {
			uikit.Selected(c, r, active)
		}
		r.Children(func() {
			uikit.Checkbox(c, &file.Selected, "").Label(locales.GitSelectFile(file.Path))
			uikit.DataMeta(c, gitLetter(file.Code)).
				TextColor(gitStatusColor(t, file.Code)).Width(18)
			ui.Column(c).Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				uikit.Body(c, file.Path).TextColor(t.Text).SingleLine()
				if file.Orig != "" {
					uikit.Meta(c, locales.GitRenamedFrom(file.Orig)).SingleLine()
				}
			})
		})
	})
	c.SetTheme(t)
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	if list.Changed() && choice >= 0 && choice < len(files) && files[choice].Path != a.git.chosen {
		a.chooseGitFile(files[choice].Path)
	}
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

func gitStatusColor(t *ui.Theme, code string) s.Color {
	p := uikit.Colors(t)
	switch {
	case code == "??" || gitLetter(code) == "A":
		return p.Success
	case gitLetter(code) == "D" || gitLetter(code) == "!":
		return p.Danger
	case gitLetter(code) == "R" || gitLetter(code) == "C":
		return p.Info
	default:
		return p.Warning
	}
}

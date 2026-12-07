package app

import (
	"cmp"
	"errors"
	"github.com/baba983/vscroxy/internal/uikit"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/library"
	"github.com/baba983/vscroxy/internal/natural"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/vault"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// folderEditor edits one collection's or folder's settings as a draft:
// Cancel leaves the saved settings, and the requests using them, alone.
type folderEditor struct {
	open            bool
	draft           request.Folder
	variables       []variableRow
	name            string // the last part of draft.Path, as edited
	tab             int    // auth, scripts, variables, description, request defaults
	script          int    // pre-request, post-response
	pre, post       *editor.State
	preFor, postFor string
	problem         string
	// focus names the variable row to focus after the sidebar added it.
	focus string
	// settings are the request defaults this level sets; timeout and
	// maxRedirects are their inputs, seeded from the effective values.
	settings     request.Settings
	timeout      float64
	maxRedirects float64
	// timeoutText and maxRedirectsText are the defaults as typed.
	timeoutText      string
	maxRedirectsText string
	asapExpiryText   string
}

// inheritance is what a request filed under path takes from its collection,
// folders and the globals. Each level's Current values override its Initial
// values locally. The project's script permission belongs here too: load
// tests and local-control runs build their contexts from this function, not
// from sendContext. The vault joins it only for a send.
func (a *app) inheritance(path string) request.Context {
	folders := request.Chain(a.folders, path)
	for i := range folders {
		folders[i].Variables = a.folderVariables(folders[i].Path, folders[i].Variables)
	}
	return request.Context{Folders: folders, Globals: a.globalValues(), GlobalsInitial: maps.Clone(a.globals), Addons: a.addons.sources(),
		ProjectDir: a.projectDir, ScriptPermission: a.projectScriptPermission,
		Resolve: a.runResolver(), Responses: a.responseRefs}
}

// runResolver finds the requests a script calls with pm.execution.runRequest,
// among all saved requests. Folder values are resolved as a send sees them,
// and the snapshot stays put while a send or run is in flight.
func (a *app) runResolver() request.Resolver {
	requests := make([]request.Request, len(a.requests))
	for i, saved := range a.requests {
		requests[i] = saved.Request
	}
	folders := make([]request.Folder, len(a.folders))
	for i, f := range a.folders {
		f.Variables = a.folderVariables(f.Path, f.Variables)
		folders[i] = f
	}
	return library.Resolver(requests, folders)
}

// folderVariables resolves one level's Initial rows and local Current values.
// A Current name without an Initial row still defines a local variable.
func (a *app) folderVariables(path string, initial []request.Variable) []request.Variable {
	vars := slices.Clone(initial)
	current := a.folderCurrent[path]
	seen := map[string]bool{}
	for i := range vars {
		name := strings.TrimSpace(vars[i].Name)
		seen[name] = true
		vars[i].Current = current[name]
	}
	for _, name := range slices.Sorted(maps.Keys(current)) {
		if name == "" || seen[name] {
			continue
		}
		vars = append(vars, request.Variable{Name: name, Current: current[name], Local: true})
	}
	return vars
}

// ancestorInheritance is what a level takes from above it, without its own
// saved settings, so its editor can preview a draft.
func (a *app) ancestorInheritance(path string) request.Context {
	parent, _, found := strings.CutLast(path, "/")
	if !found {
		parent = ""
	}
	return a.inheritance(parent)
}

// openFolder edits the settings of the collection or folder at path.
func (a *app) openFolder(path string) {
	f := &a.folderUI
	*f = folderEditor{open: true, draft: request.Folder{Path: path}, name: path[strings.LastIndex(path, "/")+1:]}
	if i := slices.IndexFunc(a.folders, func(folder request.Folder) bool { return folder.Path == path }); i >= 0 {
		f.draft = a.folders[i]
		f.draft.Variables = slices.Clone(f.draft.Variables)
	}
	f.variables = a.folderVariableRows(path)
	f.draft.Auth.Type = cmp.Or(f.draft.Auth.Type, a.folderAuthTypes(path)[0])
	f.draft.Auth.Location = cmp.Or(f.draft.Auth.Location, "Header")
	f.settings = f.draft.Settings.Clone()
	effective := a.ancestorInheritance(path).InheritSettings(f.settings)
	f.timeout, f.maxRedirects = effective.Timeout().Seconds(), float64(effective.RedirectLimit())
	f.timeoutText, f.maxRedirectsText = strconv.Itoa(int(f.timeout)), strconv.Itoa(int(f.maxRedirects))
}

// applyWrites saves what scripts changed beyond the environment: globals,
// collection variables and vault secrets. Script writes are Current values:
// global and collection Initial values stay as their shared files have them.
// Each store saves once.
func (a *app) applyWrites(writes []request.Write) {
	if len(writes) == 0 {
		return
	}
	globals, folderCurrent, folderCredentials, secrets := maps.Clone(a.globalsCurrent), maps.Clone(a.folderCurrent), maps.Clone(a.folderCredentials), slices.Clone(a.vault.secrets)
	var touched [3]bool
	for _, w := range writes {
		switch w.Scope {
		case "global":
			if globals == nil {
				globals = map[string]string{}
			}
			if w.Unset {
				delete(globals, w.Name)
			} else {
				globals[w.Name] = w.Value
			}
			touched[0] = true
		case "collection":
			if folderCurrent == nil {
				folderCurrent = map[string]map[string]string{}
			}
			values := folderCurrent[w.Path]
			if values == nil {
				values = map[string]string{}
			} else {
				values = maps.Clone(values)
			}
			if w.Unset {
				delete(values, w.Name)
				if marked := folderCredentials[w.Path]; marked != nil {
					delete(marked, w.Name)
					if len(marked) == 0 {
						delete(folderCredentials, w.Path)
					}
				}
			} else {
				values[w.Name] = w.Value
			}
			if len(values) == 0 {
				delete(folderCurrent, w.Path)
			} else {
				folderCurrent[w.Path] = values
			}
			touched[1] = true
		case "vault":
			at := slices.IndexFunc(secrets, func(s vault.Secret) bool { return s.Name == w.Name })
			switch {
			case w.Unset && at >= 0:
				secrets = slices.Delete(secrets, at, at+1)
			case !w.Unset && at >= 0:
				secrets[at].Value = w.Value
			case !w.Unset:
				secrets = append(secrets, vault.Secret{Name: w.Name, Value: w.Value})
			}
			touched[2] = true
		}
	}
	var problems []string
	if touched[0] || touched[1] {
		if a.envsProblem != "" {
			problems = append(problems, "variables: "+a.envsProblem)
		} else {
			f := a.localEnvs()
			f.GlobalsCurrent, f.FolderCurrent, f.FolderCredentials = globals, folderCurrent, folderCredentials
			if err := a.saveEnvFile(f); err != nil {
				problems = append(problems, "variables: "+err.Error())
			} else {
				a.globalsCurrent, a.folderCurrent, a.folderCredentials = globals, folderCurrent, folderCredentials
			}
		}
	}
	if touched[2] {
		if !a.vault.loaded {
			problems = append(problems, "vault: it is locked")
		} else if err := a.writeVault(secrets); err != nil {
			problems = append(problems, "vault: "+err.Error())
		}
	}
	if len(problems) > 0 {
		a.warn(locales.ScriptChangesNotSaved(strings.Join(problems, "; ")))
	}
}

// folderSettingsActions offers the settings of every level a request filed
// under path lives in: its collection, then each folder down to path.
func (a *app) folderSettingsActions(path string) []action {
	var actions []action
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if part == "" {
			return actions
		}
		label := locales.CollectionSettingsNamed(part)
		if i > 0 {
			label = locales.FolderSettings(part)
		}
		actions = append(actions, do("collection.settings", label, func() { a.openFolder(strings.Join(parts[:i+1], "/")) }).in("edit"))
	}
	return append(actions,
		do("collection.export-postman", locales.ExportCollectionPostman(parts[0]), func() { a.exportPostman(parts[0]) }).in("copy"),
		do("collection.export-http", locales.ExportCollectionAsHttp(parts[0]), func() { a.exportHTTPCollection(parts[0]) }).in("copy"))
}

// settingsLabel names the settings of the level path is: its collection's
// for "Shop", its folder's for "Shop/Orders".
func settingsLabel(path string) string {
	if strings.Contains(path, "/") {
		return locales.FolderSettings2()
	}
	return locales.CollectionSettings()
}

// collectionRoot is the collection a path is in: "Shop" for "Shop/Orders".
func collectionRoot(path string) string {
	root, _, _ := strings.Cut(strings.Trim(path, "/"), "/")
	return root
}

// folderAuthTypes are a folder's choices: a folder inside a collection can
// inherit from above it, a collection has nothing above it.
func (a *app) folderAuthTypes(path string) []string {
	if strings.Contains(path, "/") {
		return append([]string{request.AuthInherit}, authTypes...)
	}
	return authTypes
}

// saveFolder keeps the draft, replacing the folder's saved settings. Its
// Initial values go to the library; its Current values stay in env.json.
func (a *app) saveFolder() {
	f := &a.folderUI
	vars, current, credentials, err := folderVariablesOf(f.variables)
	if err != nil {
		f.problem = err.Error()
		return
	}
	if name := strings.TrimSpace(f.name); name != f.draft.Path[strings.LastIndex(f.draft.Path, "/")+1:] {
		from := f.draft.Path
		if err := a.renameFolder(from, name); err != nil {
			f.problem = locales.NotRenamedWith(err.Error())
			return
		}
		f.draft.Path = from[:strings.LastIndex(from, "/")+1] + name
	}
	draft := f.draft
	draft.Settings = f.settings
	draft.Variables = vars
	if draft.Auth.Type == request.AuthInherit || draft.Auth.Type == "None" && !strings.Contains(draft.Path, "/") {
		draft.Auth = request.Auth{Type: draft.Auth.Type}
	}
	folders := slices.DeleteFunc(slices.Clone(a.folders), func(folder request.Folder) bool { return folder.Path == draft.Path })
	if err := a.writeFolders(append(folders, draft)); err != nil {
		f.problem = locales.SaveFailedWith(err.Error())
		return
	}
	next := maps.Clone(a.folderCurrent)
	if next == nil {
		next = map[string]map[string]string{}
	}
	if len(current) == 0 {
		delete(next, draft.Path)
	} else {
		next[draft.Path] = current
	}
	nextCredentials := maps.Clone(a.folderCredentials)
	if nextCredentials == nil {
		nextCredentials = map[string]map[string]bool{}
	}
	if len(credentials) == 0 {
		delete(nextCredentials, draft.Path)
	} else {
		nextCredentials[draft.Path] = credentials
	}
	envs := a.localEnvs()
	envs.FolderCurrent, envs.FolderCredentials = next, nextCredentials
	if err := a.saveEnvFile(envs); err != nil {
		f.problem = locales.SettingsSavedCurrentNotWith(err.Error())
		return
	}
	a.folderCurrent, a.folderCredentials = next, nextCredentials
	f.open = false
	a.done(locales.SavedSettingsFor(draft.Path))
}

// folderVariablesOf splits edited rows into the Initial rows the library
// carries and the Current values kept locally. A Current name with no Initial
// row stays local until the reader persists it.
func folderVariablesOf(rows []variableRow) ([]request.Variable, map[string]string, map[string]bool, error) {
	var vars []request.Variable
	current, credentials := map[string]string{}, map[string]bool{}
	seen := map[string]bool{}
	for _, r := range rows {
		name := strings.TrimSpace(r.Name)
		if name == "" && !r.HasInitial && !r.HasCurrent && r.Initial == "" && r.Current == "" {
			continue
		}
		if name == "" || strings.ContainsAny(name, "{}") {
			return nil, nil, nil, errors.New("variable names must be nonempty and contain no braces")
		}
		if seen[name] {
			return nil, nil, nil, errors.New("variable names must be unique")
		}
		seen[name] = true
		if r.HasInitial || !r.HasCurrent || r.Initial != "" || r.Disabled {
			vars = append(vars, request.Variable{Name: name, Initial: r.Initial, Disabled: r.Disabled})
		}
		if r.Credential {
			credentials[name] = true
		}
		if r.HasCurrent {
			current[name] = r.Current
		}
	}
	if len(credentials) == 0 {
		credentials = nil
	}
	return vars, current, credentials, nil
}

// writeFolders saves the collection and folder settings and makes them the
// ones in use. Existing manual order is kept; folders new to it are placed
// among their peers by natural name, so req2 comes before req10.
func (a *app) writeFolders(folders []request.Folder) error {
	rank := make(map[string]int)
	if len(a.library.folderOrder) > 0 {
		for i, f := range a.folders {
			rank[f.Path] = i
		}
	}
	slices.SortStableFunc(folders, func(x, y request.Folder) int {
		xRank, xKnown := rank[x.Path]
		yRank, yKnown := rank[y.Path]
		switch {
		case xKnown && yKnown:
			if xRank != yRank {
				return xRank - yRank
			}
		case xKnown:
			return -1
		case yKnown:
			return 1
		}
		return natural.Compare(x.Path, y.Path)
	})
	return a.writeLibrary(a.requests, folders)
}

// folderModal edits what a collection or folder gives its requests: the
// auth they inherit, the scripts around theirs and the variables they read.
func (a *app) folderModal(t *ui.Theme) {
	c := ui.Current()
	f := &a.folderUI
	if !f.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	kind := locales.Collection()
	if strings.Contains(f.draft.Path, "/") {
		kind = locales.FolderName()
	}
	uikit.Modal(&f.open, locales.KindPath(kind, f.draft.Path), func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(560, height-80)).Children(func() {
			uikit.DialogTitle(locales.KindPath(kind, f.draft.Path))
			uikit.Meta(locales.EveryRequestSavedUnderIt())
			ui.Form(func() {
				uikit.FormRow(locales.Name(), "", f.problem, func() {
					uikit.InputState(&f.name, f.problem != "").Label(locales.KindName(kind))
				})
			})
			uikit.Meta(locales.RenamingMovesItsRequestsFolders())
			uikit.Tabs(&f.tab, "", locales.Auth(), locales.Scripts(), locales.Variables(), locales.Description(), locales.RequestDefaults())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch f.tab {
				case 0:
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
						a.authFields(&f.draft.Auth, a.folderAuthTypes(f.draft.Path), f.draft.Path, &f.asapExpiryText)
					})
					uikit.Meta(locales.RequestsWhoseAuthIsInherit())
				case 1:
					uikit.SubTabs(&f.script, "Folder script", locales.PreRequest(), locales.PostResponse())
					uikit.Meta(locales.RunsBeforeTheRequestS())
					if f.script == 0 {
						authoredText(&f.draft.Pre, &f.pre, &f.preFor, locales.PreRequestScriptOf(kind), "JavaScript")
					} else {
						authoredText(&f.draft.Post, &f.post, &f.postFor, locales.PostResponseScriptOf(kind), "JavaScript")
					}
				case 2:
					uikit.Meta(locales.EnvironmentValuesOverrideTheseA())
					uikit.Hint(locales.InitialValuesAreSharedAnd2())
					a.variableTable(&f.variables, variableTableOptions{
						enable: true, scope: folderScope(f.draft.Path), reveal: a.variableRefs.reveal.name, focus: f.focus,
					})
					f.focus = ""
				case 3:
					uikit.TextArea(&f.draft.Description).Label(locales.Description()).Placeholder(locales.WhatTheseRequestsAreFor()).Font(uikit.FontMono).Radius(uikit.RadiusControl).Grow(1).MinHeight(0)
				case 4:
					a.folderSettingsEditor(f, t)
				}
			})
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Cancel()).Clicked() {
					f.open = false
				}
				if uikit.PrimaryButton(locales.Save()).Label(locales.SaveSettings()).Clicked() {
					a.saveFolder()
				}
			})
		})
	})
}

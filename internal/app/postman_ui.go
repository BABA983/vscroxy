package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// importReport lists what an import could not bring over.
type importReport struct {
	open         bool
	title, intro string
	lines        []string
	// review is the first imported request, the way into the collection the
	// report just wrote.
	review string
}

type localImport struct {
	paths  []string
	folder bool
}

func (a *app) chooseImport(folder bool, picked func(localImport)) {
	opts := mygo.OpenDialogOptions{Title: locales.ImportCollectionFolder2(), Directory: folder}
	if !folder {
		opts.Multiple = true
		opts.Title = locales.ImportText2()
		opts.Filters = []mygo.FileFilter{{Name: locales.FileAPIExports(), Extensions: []string{"json", "backup", "zip", "har", "yaml", "yml", "xml", "jmx", "http", "rest"}}}
	}
	go guarded(func() {
		paths, err := mygo.Dialog.Open(opts)
		if err != nil {
			a.fail(opts.Title, err)
			return
		}
		if len(paths) > 0 {
			a.publishProgress(func() { picked(localImport{paths: paths, folder: folder}) })
		}
	})
}

// readCollectionDir reads a Postman v3 or Bruno collection directory on a
// worker. Bruno wins when both
// markers are present: a Bruno folder can contain a .resources directory of
// its own.
func readCollectionDir(ctx context.Context, path string) (plan *importPlan, err error) {
	defer func() {
		if r := recover(); r != nil {
			// Do not put the panic value in the error: it is not request data
			// we want to record, and the type identifies the bug.
			plan, err = nil, errors.New(locales.ProblemImportStopped(fmt.Sprintf("%T", r)))
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch collectionDirKindOf(path) {
	case collectionDirV3:
		col, err := postman.ReadCollectionDir(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", locales.ImportPostmanCollection(), err)
		}
		return &importPlan{format: "Postman v3", postman: true, Collections: []imports.Collection{imports.Collection(col)}}, nil
	case collectionDirBruno:
		result, err := imports.ReadBrunoDir(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", locales.ImportBrunoCollection(), err)
		}
		return &importPlan{format: "Bruno", title: locales.ImportBrunoCollection(), Result: result}, nil
	default:
		return nil, errors.New(locales.ProblemNotPostmanOrBruno())
	}
}

// importData merges data into the library; the UI thread calls it.
func (a *app) importData(data []byte, path string) {
	p, err := readImport(data, path)
	if err != nil {
		if err.Error() == locales.ImportNotASupportedFile() {
			a.warn(err.Error())
		} else {
			a.fail(locales.ImportText2(), err)
		}
		return
	}
	a.applyImport(p, p.newRoot)
}

func (a *app) importGlobals(env postman.Environment) {
	if a.envsProblem != "" {
		a.warn(locales.ImportPostmanEnvironmentError(a.envsProblem))
		return
	}
	before, err := a.snapshotUndoState()
	if err != nil {
		a.fail(locales.ImportAction(), err)
		return
	}
	globals := maps.Clone(a.globals)
	title := locales.ImportedVariablesIntoGlobals(len(env.Values))
	if globals == nil {
		globals = map[string]string{}
	}
	maps.Copy(globals, env.Values)
	f := a.localEnvs()
	f.Globals = globals
	if err := a.saveEnvFile(f); err != nil {
		a.fail(locales.ImportPostmanEnvironment(), err)
		return
	}
	a.globals = globals
	a.finishLibraryImport(before, title, env.Warnings)
}

// importPostmanCollection merges a parsed Postman collection. The v2.1 file
// reader and the v3 directory reader produce the same shape; the UI thread
// calls it. Secret variables arrive as Current values and stay out of the
// library write.
func (a *app) importPostmanCollection(col postman.Collection) {
	before, err := a.snapshotUndoLibrary()
	if err != nil {
		a.fail(locales.ImportPostmanCollection(), err)
		return
	}
	incoming := make([]savedRequest, len(col.Requests))
	for i, r := range col.Requests {
		incoming[i] = savedRequest{Request: r}
	}
	folders := libraryFolders(col.Folders)
	replaced := replacedFolderPaths(a.requests, a.folders, folders, []imports.Collection{{Name: col.Name}})
	merged := mergeRequests(a.requests, incoming)
	if err := a.persistRequests(merged); err != nil {
		a.fail(locales.ImportPostmanCollection(), err)
		return
	}
	a.requests = merged
	settingsSaved := true
	if len(folders) > 0 {
		saved := slices.DeleteFunc(slices.Clone(a.folders), func(f request.Folder) bool {
			return slices.ContainsFunc(folders, func(in request.Folder) bool { return in.Path == f.Path })
		})
		if err := a.writeFolders(append(saved, folders...)); err != nil {
			settingsSaved = false
			col.Warnings = append(col.Warnings, locales.ProblemFolderSettings(err.Error()))
		}
	}
	if settingsSaved {
		a.applyImportedFolderCurrent(replaced, importedFolderLocals(col.Folders))
	}
	a.showRequestWorkspace()
	review := ""
	for _, r := range merged {
		if strings.HasPrefix(r.Collection, col.Name) {
			review = r.key()
			break
		}
	}
	a.finishLibraryImport(before, locales.ImportedCollection(col.Name, len(col.Requests)), col.Warnings, review)
}

// reportImport says what came in; when something was dropped it opens a
// dialog that lists it instead of a passing message.
func (a *app) reportImport(title string, warnings []string, review ...string) {
	if len(warnings) == 0 {
		a.done(title)
		return
	}
	r := importReport{open: true, title: title, lines: warnings,
		intro: locales.ImportedRemainder()}
	if len(review) > 0 {
		r.review = review[0]
	}
	a.importReport = r
	a.dialogs.arrive(dialogImportReport)
}

func (a *app) importReportModal(t *ui.Theme) {
	r := &a.importReport
	// The report is a snapshot taken when the import ends; the dialog lists
	// it each time it opens.
	uikit.Modal(bindField(&r.open), locales.ImportReview(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ImportReview())
			uikit.Hint(r.title)
			uikit.PaneScroll().Style(s.MinHeight(0), s.Shrink(1), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.Hint(r.intro)
				for _, line := range r.lines {
					// The bullet hangs: a wrapped line starts under the text, not the dot.
					ui.Row().Style(s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).Children(func() {
						uikit.Body("•")
						uikit.Body(line).Selectable().Style(s.Grow(1), s.MinWidth(0))
					})
				}
			})
			uikit.DialogFooter().Children(func() {
				if r.review != "" {
					uikit.PrimaryButton(locales.ReviewCollection()).OnClick(act(func() {
						r.open = false
						a.openSaved(r.review)
					}))
					uikit.SecondaryButton(locales.Done()).OnClick(act(func() { r.open = false }))
					return
				}
				uikit.PrimaryButton(locales.Ok()).OnClick(act(func() { r.open = false }))
			})
		})
	})
}

// exportPostman writes the collection named, its folders and their
// settings, as a Postman Collection v2.1 file the user picks.
func (a *app) exportPostman(name string) {
	var list []request.Request
	for _, r := range a.requests {
		list = append(list, r.Request)
	}
	data, warnings, err := postman.WriteCollection(name, list, slices.Clone(a.folders))
	if err != nil {
		a.fail(locales.ExportPostmanCollection(), err)
		return
	}
	a.reviewExport(locales.ExportPostmanCollection(), strings.ReplaceAll(name, "∕", "-")+".postman_collection.json", data, warnings)
}

// exportPostmanVariables writes the variables dialog's Initial values, as
// they are on screen, as a Postman environment or globals file. Current
// values are local and never exported.
func (a *app) exportPostmanVariables() {
	values := map[string]string{}
	for _, row := range a.varsRows {
		if name := strings.TrimSpace(row.Name); name != "" {
			values[name] = row.Initial
		}
	}
	name := "globals"
	if !a.varsGlobals {
		name = cmpOr(strings.TrimSpace(a.varsName), "default")
	}
	a.reviewVariables(name, values, a.varsGlobals)
}

func (a *app) reviewVariables(name string, values map[string]string, globals bool) {
	title, file := locales.ExportPostmanEnvironment(), cmpOr(cleanDownloadName(name), "environment")+".postman_environment.json"
	if globals {
		title, file = locales.ExportPostmanGlobals(), "workspace.postman_globals.json"
	}
	data, err := postman.WriteEnvironment(name, values, globals)
	if err != nil {
		a.fail(title, err)
		return
	}
	a.reviewExport(title, file, data, nil)
}

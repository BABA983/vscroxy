package app

import (
	"bytes"
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"uuid"

	"github.com/baba983/vscroxy/internal/httpfile"
	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/getkin/kin-openapi/openapi3"
)

// A plan owns its parsed data. Confirmation never reopens the source.
type importPlan struct {
	imports.Result
	format, title string
	postman       bool
	partial       bool
	preserveLocal bool
	globals       *postman.Environment
	newRoot       bool // Direct imports of API contracts and HAR always create a collection.
}

func readImport(data []byte, path string) (*importPlan, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	var header struct {
		Format string `json:"format"`
	}
	if json.Unmarshal(data, &header) == nil && header.Format == backupFormat {
		return readLibraryBackup(data)
	}
	name := ""
	if path != "" {
		name = collectionSegment(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	}
	p := &importPlan{}
	switch postman.Detect(data) {
	case postman.KindCollection:
		c, err := postman.ReadCollection(data)
		if err != nil {
			return nil, err
		}
		p.format, p.postman, p.title = "Postman", true, locales.ImportCenter()
		p.Collections = []imports.Collection{imports.Collection(c)}
		return p, nil
	case postman.KindEnvironment, postman.KindGlobals:
		e, err := postman.ReadEnvironment(data)
		if err != nil {
			return nil, err
		}
		p.format, p.title = "Postman", locales.ImportPostmanEnvironment()
		if len(e.Values) == 0 && len(e.Warnings) == 0 && strings.TrimSpace(e.Name) == "" {
			return nil, errors.New(locales.PasteCollectionEmpty())
		}
		if e.Globals {
			p.globals = &e
		} else {
			p.Environments = []imports.Environment{{Name: cmp.Or(strings.TrimSpace(e.Name), name, locales.ImportedEnvironment()), Values: e.Values, Warnings: e.Warnings}}
		}
		return p, nil
	}
	format, err := imports.DetectWithError(data)
	if err != nil {
		return nil, err
	}
	switch format {
	case imports.InsomniaV4, imports.InsomniaV5:
		p.format, p.title = "Insomnia", locales.ImportInsomnia()
		p.Result, err = imports.ReadInsomnia(data)
	case imports.HoppscotchCollection:
		p.format, p.title = "Hoppscotch", locales.ImportHoppscotchCollection()
		p.Result, err = imports.ReadHoppscotch(data)
	case imports.HoppscotchEnvironment:
		p.format, p.title = "Hoppscotch", locales.ImportHoppscotchEnvironment()
		p.Environments, err = imports.ReadHoppscotchEnvironment(data)
	case imports.ThunderClient:
		p.format, p.title = "Thunder Client", locales.ImportThunderClientCollection()
		p.Result, err = imports.ReadThunder(data)
	case imports.SoapUI:
		p.format, p.title = "SoapUI", locales.ImportSoapuiProject()
		p.Result, err = imports.ReadSoapUI(data)
	case imports.JMeter:
		p.format, p.title = "JMeter", locales.ImportJmeterTestPlan()
		p.Result, err = imports.ReadJMeter(data)
	default:
		var col imports.Collection
		switch {
		case format == imports.Swagger2 || isOpenAPI(data):
			var doc *openapi3.T
			var warnings []string
			prefix := ""
			if format == imports.Swagger2 {
				p.format, p.title, prefix = "Swagger 2", locales.ImportSwagger2(), "swagger2"
				doc, warnings, err = imports.ReadSwagger2(data)
			} else {
				p.format, p.title = "OpenAPI", locales.ImportOpenapi2()
				doc, err = parseOpenAPI(string(data))
			}
			if err != nil {
				return nil, err
			}
			name = cmp.Or(collectionSegment(doc.Info.Title), name, "OpenAPI")
			rows, base := openAPIRequests(doc, name, nil, prefix)
			if len(rows) == 0 {
				return nil, errors.New(locales.OpenapiCollectionTheDocumentHas())
			}
			col = documentCollection(name, rows, warnings)
			if base {
				col.Folders = []request.Folder{{Path: name, Variables: []request.Variable{{Name: "base_url"}}}}
			}
			p.newRoot = true
		case isHAR(data):
			p.format, p.title, p.newRoot = "HAR", locales.ImportHar2(), true
			col, err = harCollection(data, cmp.Or(name, "HAR"))
		default:
			trimmed := bytes.TrimSpace(data)
			if len(trimmed) == 0 || bytes.ContainsAny(trimmed[:1], "{[<") {
				return nil, errors.New(locales.ImportNotASupportedFile())
			}
			p.format, p.title = ".http", locales.ImportHttpFile()
			var doc httpfile.Document
			doc, err = httpfile.Parse(cmp.Or(name, "HTTP"), data)
			col = httpCollection(doc)
		}
		p.Collections = []imports.Collection{col}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.title, err)
	}
	return p, nil
}

// Resolve against the live library again on confirmation. A matching ID can
// update a request even when the source collection has changed its name.
func (a *app) importConflicts(p *importPlan, keep bool) []string {
	var conflicts []string
	collections, envs := a.collectionNames(), a.envNames()
	ids := map[string]string{}
	for _, r := range a.requests {
		if r.ID != "" {
			ids[r.ID] = r.Collection
		}
	}
	for i := range p.Collections {
		c := &p.Collections[i]
		name := availableImportName(collections, c.Name)
		collections = append(collections, name)
		if name != c.Name {
			conflicts = append(conflicts, c.Name+" → "+name)
		}
		for j := range c.Requests {
			r := &c.Requests[j]
			if old, found := ids[r.ID]; found {
				if collectionRoot(old) != c.Name || name == c.Name {
					conflicts = append(conflicts, locales.Request()+" · "+r.Name)
				}
				if keep {
					r.ID = uuid.New().String()
				}
			}
			if r.ID != "" {
				ids[r.ID] = r.Collection
			}
			if keep && name != c.Name {
				r.Collection = name + strings.TrimPrefix(r.Collection, c.Name)
			}
		}
		if keep && name != c.Name {
			for j, f := range c.Folders {
				c.Folders[j].Path = name + strings.TrimPrefix(f.Path, c.Name)
			}
			c.Name = name
		}
	}
	for i, e := range p.Environments {
		old := cmp.Or(strings.TrimSpace(e.Name), locales.ImportedEnvironment())
		name := availableImportName(envs, old)
		envs = append(envs, name)
		if name != old {
			conflicts = append(conflicts, old+" → "+name)
		}
		if keep {
			p.Environments[i].Name = name
		}
	}
	if p.globals != nil {
		for k := range p.globals.Values {
			_, initial := a.globals[k]
			_, current := a.globalsCurrent[k]
			if initial || current {
				conflicts = append(conflicts, k)
				if keep {
					delete(p.globals.Values, k)
				}
			}
		}
	}
	slices.Sort(conflicts)
	return conflicts
}

func (a *app) applyImport(p *importPlan, keep bool) {
	if keep {
		a.importConflicts(p, true)
	}
	switch {
	case p.globals != nil && len(p.Collections) == 0 && len(p.Environments) == 0:
		a.importGlobals(*p.globals)
	case p.postman && !p.partial:
		a.importPostmanCollection(postman.Collection(p.Collections[0]))
	default:
		a.mergeImportPlan(p)
	}
}

// Snapshot the actual writes, including a partial success. Do not rewrite an
// untouched variables file when undoing a request-only import.
func (a *app) finishLibraryImport(before undoState, title string, warnings []string, review ...string) {
	after, err := a.snapshotUndoState()
	if err != nil {
		a.fail(locales.Undo(), err)
		a.reportImport(title, warnings, review...)
		return
	}
	after.library = before.library
	before.vars = !reflect.DeepEqual(before.varsEnvFile(a.activeEnv), after.varsEnvFile(a.activeEnv))
	after.vars = before.vars
	handle := a.recordUndo(undoRecord{code: "library.import", label: locales.ImportAction(), before: before, after: after, notice: func(redo bool) {
		if redo {
			a.done(locales.ImportRedone())
		} else {
			a.done(locales.ImportUndone())
		}
	}})
	if handle != nil {
		a.undoNotice(title, handle)
		if len(warnings) == 0 {
			return
		}
	}
	a.reportImport(title, warnings, review...)
}

func variableCount(e imports.Environment) int {
	n := len(e.Values)
	for k := range e.Current {
		if _, ok := e.Values[k]; !ok {
			n++
		}
	}
	return n
}

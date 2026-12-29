package app

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/library"
	"github.com/baba983/vscroxy/internal/natural"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
)

// The request library is a directory tree, one directory per collection
// and folder, so a collection can live in Git and a rename moves everything
// in it:
//
//	collections/
//	  folder.json                  order of the requests outside a collection
//	  Shop/
//	    folder.json                the collection's settings and request order
//	    List products.request.json
//	    Orders/
//	      folder.json
//	      Get order.request.json
//
// A directory's name is the collection or folder name, escaped only where a
// file system forbids a character. A request file's name follows the
// request's name, which the file itself holds, with its ID.
const (
	requestFileSuffix = ".request.json"
	folderFileName    = "folder.json"
)

// libraryState is where the library lives and what this app last read from
// or wrote to each of its files. A file whose contents differ from that has
// been changed by someone else, so the app never overwrites or deletes it.
type libraryState struct {
	root      string
	known     map[string][]byte
	backupDir string
	// folderOrder is the saved order of a directory's child folders. A
	// directory absent from it has no manual order and sorts naturally.
	folderOrder map[string][]string
}

// folderFile is a directory's folder.json: the settings of the collection
// or folder it is, the order of the requests directly in it and the order
// of its subfolders.
type folderFile struct {
	request.Folder
	Order       []string `json:"order,omitempty"`
	FolderOrder []string `json:"folderOrder,omitempty"`
}

// libraryConflict is one file someone else changed while this app held a
// draft. Both sides are kept so the draft can be compared with the disk
// version, and an overwrite can still be refused later without losing it.
type libraryConflict struct {
	Name    string // slash-separated, relative to the library root
	Disk    []byte
	Draft   []byte
	Removed bool // the draft deletes this file
}

// libraryConflictError refuses a save that would replace an outside change.
// It unwraps to store.ErrChanged so the same notice handles guarded files,
// and carries the writes that can resolve it once the reader chooses.
type libraryConflictError struct {
	Files   []libraryConflict
	resolve func(edits map[string][]byte) error
}

func (e *libraryConflictError) Error() string {
	names := make([]string, len(e.Files))
	for i, file := range e.Files {
		names[i] = library.UnescapeName(file.Name)
	}
	return "collection files changed outside " + brand.DisplayName + "; your draft is kept: " + strings.Join(names, ", ")
}

func (e *libraryConflictError) Unwrap() error { return store.ErrChanged }

// cleanPath normalizes a collection path: segments trimmed, empty ones
// dropped. "" is outside any collection.
func cleanPath(p string) string {
	var parts []string
	for part := range strings.SplitSeq(p, "/") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "/")
}

// escapeName makes a collection, folder or request name a file name on
// every system, reversibly: characters a system forbids, %, a leading dot,
// trailing dots and spaces, and Windows device names become %XX.
func escapeName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		escape := c < 0x20 || c == 0x7f || strings.IndexByte(`%/\:*?"<>|`, c) >= 0 ||
			i == 0 && c == '.' || strings.Trim(name[i:], ". ") == "" && (c == '.' || c == ' ')
		if escape {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	s := b.String()
	stem, _, _ := strings.Cut(strings.ToUpper(s), ".")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		s = fmt.Sprintf("%%%02X", s[0]) + s[1:]
	}
	return s
}

// dirOf is the library directory, slash-separated, of a collection path.
func dirOf(collection string) string {
	if collection == "" {
		return ""
	}
	parts := strings.Split(collection, "/")
	for i, part := range parts {
		parts[i] = escapeName(part)
	}
	return strings.Join(parts, "/")
}

// readFolderOrder recovers the saved order of child folders from the
// folder.json files a restart read. A directory without folderOrder has no
// manual order and keeps sorting naturally.
func readFolderOrder(known map[string][]byte) map[string][]string {
	var orders map[string][]string
	for name, data := range known {
		if path.Base(name) != folderFileName {
			continue
		}
		data, err := store.Collection.Read(data)
		if err != nil {
			continue
		}
		var file struct {
			FolderOrder []string `json:"folderOrder,omitempty"`
		}
		if err := json.Unmarshal(data, &file); err != nil || len(file.FolderOrder) == 0 {
			continue
		}
		parent := strings.TrimSuffix(name, "/"+folderFileName)
		if parent == name {
			parent = ""
		}
		if orders == nil {
			orders = map[string][]string{}
		}
		orders[parent] = file.FolderOrder
	}
	return orders
}

// keepFolderOrder drops folders that are gone from a manual order and adds
// new ones by natural name, so a drag's order survives later saves while a
// folder added outside the app still appears.
func keepFolderOrder(order map[string][]string, requests []savedRequest, folders []request.Folder) map[string][]string {
	if len(order) == 0 {
		return nil
	}
	paths := libraryPathsOf(requests, folders)
	next := make(map[string][]string, len(order))
	for parent, old := range order {
		seen := map[string]bool{}
		names := make([]string, 0, len(old))
		for _, name := range old {
			if seen[name] || !paths[path.Join(parent, name)] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
		var extra []string
		for p := range paths {
			if parentPath(p) == parent && !seen[nameOfPath(p)] {
				extra = append(extra, nameOfPath(p))
			}
		}
		slices.SortStableFunc(extra, natural.Compare)
		if names = append(names, extra...); len(names) > 0 {
			next[parent] = names
		}
	}
	return next
}

// Collection files, including history and undo comparisons, carry only a
// link. Private experiment checkpoints still serialize the full source.
type sourceLink struct{ Key string }

func marshalFile(v any) ([]byte, error) {
	data, err := json.Marshal(v, jsontext.WithIndent("  "), json.WithMarshalers(json.MarshalFunc(func(s debugSource) ([]byte, error) {
		return json.Marshal(sourceLink{Key: s.Key})
	})))
	if err != nil {
		return nil, err
	}
	return store.Collection.Write(append(data, '\n'))
}

// libraryFiles lays requests and folders out as the files of the tree,
// keyed by slash-separated path relative to the root.
func libraryFiles(requests []savedRequest, folders []request.Folder, folderOrder map[string][]string) (map[string][]byte, error) {
	files := map[string][]byte{}
	settings := map[string]folderFile{}
	dirs := map[string]string{} // case-folded directory → collection path
	claim := func(collection string) error {
		for _, p := range pathPrefixes(collection) {
			key := strings.ToLower(dirOf(p))
			if other, ok := dirs[key]; ok && other != p {
				return errors.New(locales.ProblemLibraryCase(other, p))
			}
			dirs[key] = p
		}
		return nil
	}
	for _, f := range folders {
		f.Path = cleanPath(f.Path)
		if f.Path == "" {
			continue
		}
		if err := claim(f.Path); err != nil {
			return nil, err
		}
		settings[f.Path] = folderFile{Folder: f}
	}
	taken := map[string]bool{} // case-folded request file paths
	for _, r := range requests {
		collection := cleanPath(r.Collection)
		if err := claim(collection); err != nil {
			return nil, err
		}
		dir := dirOf(collection)
		stem := escapeName(cmp.Or(r.Name, "Untitled request"))
		for n := 2; taken[strings.ToLower(path.Join(dir, stem))]; n++ {
			stem = escapeName(fmt.Sprintf("%s (%d)", cmp.Or(r.Name, "Untitled request"), n))
		}
		taken[strings.ToLower(path.Join(dir, stem))] = true
		r.Collection = "" // where the file is says that
		data, err := marshalFile(r)
		if err != nil {
			return nil, err
		}
		files[path.Join(dir, stem+requestFileSuffix)] = data
		f := settings[collection]
		f.Order = append(f.Order, stem)
		settings[collection] = f
	}
	// A parent with a manual folder order writes it; one without simply
	// lets a reader sort its children by name.
	for parent, order := range folderOrder {
		if len(order) == 0 {
			continue
		}
		f := settings[parent]
		f.FolderOrder = slices.Clone(order)
		settings[parent] = f
	}
	for collection, f := range settings {
		f.Path = ""
		data, err := marshalFile(f)
		if err != nil {
			return nil, err
		}
		files[path.Join(dirOf(collection), folderFileName)] = data
	}
	return files, nil
}

// pathPrefixes are "A", "A/B" and "A/B/C" for "A/B/C".
func pathPrefixes(collection string) []string {
	var out []string
	for i, c := range collection {
		if c == '/' {
			out = append(out, collection[:i])
		}
	}
	if collection != "" {
		out = append(out, collection)
	}
	return out
}

// loadLibrary reads the tree at root. Files other than requests and
// folder.json, and names starting with a dot, are not the library's and
// are ignored. A missing root is an empty library.
func loadLibrary(root string) (requests []savedRequest, folders []request.Folder, known map[string][]byte, err error) {
	requests, folders, known, err = library.Read(root, func(data []byte, collection string) (savedRequest, error) {
		data, err := store.Collection.Read(data)
		if err != nil {
			return savedRequest{}, err
		}
		var r savedRequest
		err = json.Unmarshal(data, &r, json.WithUnmarshalers(json.UnmarshalFunc(func(data []byte, s *debugSource) error {
			var link sourceLink
			if err := json.Unmarshal(data, &link); err != nil {
				return err
			}
			s.Key = link.Key
			return nil
		})))
		r.Collection = collection
		return r, err
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if err := assignIDs(requests); err != nil {
		return nil, nil, nil, err
	}
	return requests, folders, known, nil
}

// Keys come from project files and must never be interpreted as paths.
func (a *app) sourcePath(key string) string {
	return filepath.Join(a.dataDir, "request-sources", fmt.Sprintf("%x.json", sha256.Sum256([]byte(key))))
}

// writeLibrary saves requests and folders as the tree and makes them the
// ones in use. Only files whose contents change are written, and files the
// library no longer has are deleted; either is refused, before anything is
// touched, when someone else changed that file since this app last read it.
func (a *app) writeLibrary(requests []savedRequest, folders []request.Folder) error {
	return a.writeLibraryWithOrder(requests, folders, a.library.folderOrder)
}

func (a *app) writeLibraryWithOrder(requests []savedRequest, folders []request.Folder, folderOrder map[string][]string) error {
	if a.requestsProblem != "" {
		return errors.New(locales.ProblemLibraryUntouched(a.requestsProblem))
	}
	requests, folders = slices.Clone(requests), slices.Clone(folders)
	requests = keepReferenceNames(a.requests, requests)
	for i := range requests {
		requests[i].Collection = cleanPath(requests[i].Collection)
		s := requests[i].Source
		if a.dataDir != "" && a.library.root != "" && s != nil && s.Key != "" && s.Exchange.ID != 0 {
			name := a.sourcePath(s.Key)
			if _, err := os.Stat(name); errors.Is(err, fs.ErrNotExist) {
				if err := writeSessionFile(name, sessionFile{Version: store.Version, Flows: []sessionFlow{s.Exchange}}); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
	}
	for i := range folders {
		folders[i].Path = cleanPath(folders[i].Path)
	}
	l := &a.library
	order := keepFolderOrder(folderOrder, requests, folders)
	if l.root != "" {
		files, err := libraryFiles(requests, folders, order)
		if err != nil {
			return err
		}
		if err := l.apply(files); err != nil {
			if conflict := new(libraryConflictError); errors.As(err, &conflict) {
				root := l.root
				conflict.resolve = func(edits map[string][]byte) error {
					if l.root != root {
						return errors.New(locales.ProjectChangedLibrary())
					}
					// The notice can be answered after other saves succeeded.
					// Write the library as it is now; only the refused files
					// take their bytes from the compare view.
					current, err := libraryFiles(a.requests, a.folders, order)
					if err != nil {
						return err
					}
					if l.known == nil {
						l.known = map[string][]byte{}
					}
					for _, file := range conflict.Files {
						// The outside versions become the new baseline: the
						// next guarded save compares against what was on disk.
						l.known[file.Name] = bytes.Clone(file.Disk)
						if file.Removed && len(edits[file.Name]) == 0 {
							delete(current, file.Name)
						} else {
							current[file.Name] = bytes.Clone(edits[file.Name])
						}
					}
					if err := l.apply(current); err != nil {
						return err
					}
					a.loadRequestLibrary()
					a.refreshDocuments()
					return nil
				}
			}
			return err
		}
	}
	a.requests, a.folders = requests, folders
	a.library.folderOrder = order
	a.requestGen++
	a.refreshCollectionMocks()
	return nil
}

// apply makes the tree hold exactly files, as far as this app owns it.
func (l *libraryState) apply(files map[string][]byte) error {
	if l.known == nil {
		l.known = map[string][]byte{}
	}
	var writes, deletes []string
	for name, data := range files {
		if old, ok := l.known[name]; !ok || !bytes.Equal(old, data) {
			writes = append(writes, name)
		}
	}
	for name := range l.known {
		if _, ok := files[name]; !ok {
			deletes = append(deletes, name)
		}
	}
	slices.Sort(writes)
	slices.Sort(deletes)
	var conflicts []libraryConflict
	for _, name := range append(slices.Clone(writes), deletes...) {
		disk, err := os.ReadFile(filepath.Join(l.root, filepath.FromSlash(name)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return err
		case !bytes.Equal(disk, l.known[name]):
			conflicts = append(conflicts, libraryConflict{Name: name, Disk: bytes.Clone(disk), Draft: bytes.Clone(files[name]), Removed: files[name] == nil})
		}
	}
	if len(conflicts) > 0 {
		return &libraryConflictError{Files: conflicts}
	}
	for _, name := range writes {
		target := filepath.Join(l.root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := store.WriteFileVersioned(target, store.Collection, files[name], l.backupDir); err != nil {
			return err
		}
		l.known[name] = files[name]
	}
	for _, name := range deletes {
		target := filepath.Join(l.root, filepath.FromSlash(name))
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		delete(l.known, name)
		// Remove the directories this left empty, never the root.
		for dir := filepath.Dir(target); dir != l.root && strings.HasPrefix(dir, l.root); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}
	return nil
}

// setProjectDir makes dir the project folder: the collections, environments,
// OpenAPI specs and addons are read from and saved to its .vscroxy directory,
// or to the data root when dir is empty. A missing folder is refused, so a
// typo cannot start a library somewhere unintended.
func (a *app) setProjectDir(dir string) {
	dir = strings.TrimSpace(dir)
	home, err := os.UserHomeDir()
	if err != nil {
		a.fail(locales.ProjectFolder(), err)
		return
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		dir = filepath.Join(home, rest)
	}
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			a.fail(locales.ProjectFolder(), errors.New(locales.ProblemNotFolder(dir)))
			return
		}
	}
	oldRoot := a.library.root
	hadCollections := len(a.requests)+len(a.folders) > 0
	if dir != a.projectDir {
		if len(a.requestSaveDocs) > 0 || slices.ContainsFunc(a.documents, func(d *requestDocument) bool { return d.savedKey != "" && (d.dirty() || d.composeWaiting) }) {
			a.projectInput = a.projectDir
			a.warn(locales.ProjectFinishRequests())
			return
		}
		for _, d := range slices.Clone(a.documents) {
			if d.savedKey != "" {
				a.closeDocument(d)
			}
		}
		a.dropUndo()
		a.lastCollection = ""
	}
	a.projectDir, a.projectInput = dir, dir
	a.resetGit()
	a.placeProjectFiles()
	a.loadRequestAssets()
	a.loadSavedAPIs()
	a.loadScripts()
	a.startProjectWatch()
	a.persistSettings()
	if a.requestsProblem != "" {
		a.warn(a.requestsProblem)
		return
	}
	if oldRoot != "" && oldRoot != a.library.root && hadCollections && len(a.library.known) == 0 {
		root := a.library.root
		valid := func() bool { return a.library.root == root && len(a.library.known) == 0 && a.requestsProblem == "" }
		a.notify(notice{level: noticeWarning, text: locales.ProjectEmptyLibrary(), detail: oldRoot, action: locales.ProjectCopyCollections(), valid: valid, run: func() {
			if !valid() || a.libraryChangedOnDisk() {
				a.warn(locales.ProjectChangedLibrary())
				return
			}
			requests, folders, known, err := loadLibrary(oldRoot)
			if err == nil {
				err = a.writeLibraryWithOrder(requests, folders, readFolderOrder(known))
			}
			if err != nil {
				a.fail(locales.ProjectCopyCollections(), err)
				return
			}
			a.loadRequestLibrary()
			a.done(locales.ReloadedRequests(len(a.requests), root))
		}})
		return
	}
	a.done(locales.ReloadedRequests(len(a.requests), a.library.root))
}

// placeProjectFiles points the library, the OpenAPI specs and the addons at
// the project folder's .vscroxy directory, or at the data root when no
// project folder is set.
func (a *app) placeProjectFiles() {
	root, err := datadir.Root()
	if err != nil {
		return
	}
	a.library.root = a.projectPath(filepath.Join(root, "collections"), "collections")
	a.apisPath = a.projectPath(filepath.Join(root, "apis.json"), "apis.json")
	a.addons.dir = a.projectPath(filepath.Join(root, "tools", "addons"), "addons")
}

// projectPath is where a project file lives: in the project folder's .vscroxy
// directory when one is set, otherwise at def.
func (a *app) projectPath(def, name string) string {
	if path := a.projectFile(name); path != "" {
		return path
	}
	return def
}

// loadRequestLibrary reads the library into the app.
func (a *app) loadRequestLibrary() {
	l := &a.library
	a.requestsProblem = ""
	requests, folders, known, err := loadLibrary(l.root)
	if err != nil {
		a.requests, a.folders, l.known = nil, nil, nil
		a.requestsProblem = fmt.Sprintf("%s (%s): %v", locales.Collections(), l.root, err)
		a.requestGen++
		// Running mocks keep the examples they last served; say why they
		// did not change instead of leaving a silent stale server.
		for path := range a.mocks {
			a.warn(locales.MockReloadFailed(path, a.requestsProblem))
		}
		return
	}
	if a.dataDir != "" {
		for _, r := range requests {
			if s := r.Source; s != nil && s.Key != "" {
				if file, err := readSessionFile(a.sourcePath(s.Key)); err == nil && len(file.Flows) == 1 {
					s.Exchange = file.Flows[0]
				}
			}
		}
	}
	a.requests, a.folders, l.known = requests, folders, known
	l.folderOrder = readFolderOrder(known)
	a.requestGen++
	a.refreshCollectionMocks()
}

// refreshDocuments shows what was just read in the tabs of saved requests
// that have no unsaved changes, so saving one cannot put back what changed
// on disk. A tab with changes keeps them; saving it replaces the file.
func (a *app) refreshDocuments() {
	kept := 0
	for _, d := range a.documents {
		if d.savedKey == "" || d.composeWaiting {
			continue
		}
		at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == d.assetID })
		if at < 0 {
			continue
		}
		var disk requestDocument // the editor's form of what was read
		disk.load(a, a.requests[at], a.requests[at].key())
		if reflect.DeepEqual(disk.baseline, d.baseline) {
			continue
		}
		if d.dirty() {
			// Editor undo may have already restored exactly what workspace
			// undo just wrote. Keep its redo stack and adopt the new baseline.
			if reflect.DeepEqual(d.value(), disk.baseline) {
				d.baseline = disk.baseline
				continue
			}
			kept++
			continue
		}
		d.load(a, a.requests[at], a.requests[at].key())
	}
	if kept > 0 {
		a.warn(locales.OpenTabsWarning(kept))
	}
}

// renameFolder renames the collection or folder at from, the last part of
// its path, to name: its settings, its requests and everything below it
// move together, and open tabs follow.
func (a *app) renameFolder(from, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "/") {
		return errors.New(locales.ProblemLibraryName())
	}
	to := name
	if at := strings.LastIndex(from, "/"); at >= 0 {
		to = from[:at+1] + name
	}
	return a.moveFolderTo(from, to, libraryDrag{}, false)
}

// moveFolderCurrent follows a rename, so a collection's or folder's local
// Current values stay with it instead of a stale path.
func (a *app) moveFolderCurrent(from, to string) {
	if len(a.folderCurrent) == 0 && len(a.folderCredentials) == 0 {
		return
	}
	under := func(p, root string) bool { return p == root || strings.HasPrefix(p, root+"/") }
	next := maps.Clone(a.folderCurrent)
	if next == nil {
		next = map[string]map[string]string{}
	}
	credentials := maps.Clone(a.folderCredentials)
	if credentials == nil {
		credentials = map[string]map[string]bool{}
	}
	for p, values := range a.folderCurrent {
		if under(p, from) {
			delete(next, p)
			next[to+strings.TrimPrefix(p, from)] = values
		}
	}
	for p, values := range a.folderCredentials {
		if under(p, from) {
			delete(credentials, p)
			credentials[to+strings.TrimPrefix(p, from)] = values
		}
	}
	if err := a.saveFolderCurrent(next, credentials); err != nil {
		a.fail(locales.Variables(), err)
	}
}

// dropFolderCurrent removes the local Current values of a deleted collection
// or folder, and of everything under it.
func (a *app) dropFolderCurrent(path string) {
	if len(a.folderCurrent) == 0 && len(a.folderCredentials) == 0 {
		return
	}
	next := maps.Clone(a.folderCurrent)
	if next == nil {
		next = map[string]map[string]string{}
	}
	credentials := maps.Clone(a.folderCredentials)
	if credentials == nil {
		credentials = map[string]map[string]bool{}
	}
	for p := range a.folderCurrent {
		if within(p, path) {
			delete(next, p)
		}
	}
	for p := range a.folderCredentials {
		if within(p, path) {
			delete(credentials, p)
		}
	}
	if err := a.saveFolderCurrent(next, credentials); err != nil {
		a.fail(locales.Variables(), err)
	}
}

// saveFolderCurrent keeps the library's Current values in env.json, which is
// the only place they are written.
func (a *app) saveFolderCurrent(next map[string]map[string]string, credentials map[string]map[string]bool) error {
	f := a.localEnvs()
	f.FolderCurrent, f.FolderCredentials = next, credentials
	if err := a.saveEnvFile(f); err != nil {
		return err
	}
	a.folderCurrent, a.folderCredentials = next, credentials
	return nil
}

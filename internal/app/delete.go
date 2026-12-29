package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/undo"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

// deletion identifies a request by key, a collection or folder by path,
// or a saved session. Only folders, collections and sessions need a dialog.
type deletion struct {
	open      bool
	key, path string
	session   string // a saved session's key
	name      string
	kind      string
	detail    string
}

// within says a request filed under collection lives at path or below it.
func within(collection, path string) bool {
	return collection == path || strings.HasPrefix(collection, path+"/")
}

func (a *app) deleteRequest(key, name string) bool {
	del := deletion{key: key, name: locales.RequestQuoted(name)}
	text := locales.DeletedQuoted(del.name)
	if slices.ContainsFunc(a.documents, func(d *requestDocument) bool { return d.savedKey == key && d.edited() }) {
		text = locales.DeletedRequestKeptEdits()
	}
	handle, err := a.deleteAssets(del)
	if err != nil {
		a.fail(locales.Delete(), err)
		return false
	}
	a.undoNotice(text, handle)
	return true
}

// confirmDeleteFolder asks before deleting the collection or folder at path
// with the requests and folders in it.
func (a *app) confirmDeleteFolder(path string) {
	n := 0
	for _, r := range a.requests {
		if within(r.Collection, path) {
			n++
		}
	}
	name, kind := locales.CollectionQuoted(path), locales.CollectionNoun()
	if strings.Contains(path, "/") {
		name, kind = locales.FolderQuoted(path), locales.FolderNoun()
	}
	a.deleting = deletion{open: true, path: path, name: name, kind: kind, detail: a.keepsEdited(locales.DeleteDetail(n), func(r savedRequest) bool { return within(r.Collection, path) })}
}

// keepsEdited adds to detail how many open requests of those gone names have
// unsaved edits: deleteAssets keeps them open.
func (a *app) keepsEdited(detail string, gone func(savedRequest) bool) string {
	n := 0
	for _, r := range a.requests {
		if gone(r) && slices.ContainsFunc(a.documents, func(d *requestDocument) bool { return d.savedKey == r.key() && d.edited() }) {
			n++
		}
	}
	if n == 0 {
		return detail
	}
	return locales.DeleteKeepsEdited(detail, n)
}

// edited says closing d would lose something.
func (d *requestDocument) edited() bool { return d.dirty() || d.composeWaiting }

// deleteAssets removes the named assets. Open tabs of deleted
// requests close when they hold nothing unsaved; edited ones stay open as
// new, unsaved requests.
func (a *app) deleteAssets(del deletion) (*undo.Handle, error) {
	before, err := a.snapshotUndoLibrary()
	if err != nil {
		return nil, err
	}
	gone := func(r savedRequest) bool {
		return del.key != "" && r.key() == del.key || del.path != "" && within(r.Collection, del.path)
	}
	var keys []string
	for _, r := range a.requests {
		if gone(r) {
			keys = append(keys, r.key())
		}
	}
	requests := slices.DeleteFunc(slices.Clone(a.requests), gone)
	folders := slices.Clone(a.folders)
	if del.path != "" {
		for i := range folders {
			if within(folders[i].Path, del.path) {
				folders[i].Path = ""
			}
		}
		folders = slices.DeleteFunc(folders, func(f request.Folder) bool { return f.Path == "" })
	}
	if err := a.writeLibrary(requests, folders); err != nil {
		return nil, err
	}
	if del.path != "" {
		a.dropFolderCurrent(del.path)
	}
	for _, d := range slices.Clone(a.documents) {
		if d.savedKey == "" || !slices.Contains(keys, d.savedKey) {
			continue
		}
		if d.edited() {
			d.detachAsset()
			continue
		}
		a.closeDocument(d)
	}
	a.playgroundFollowsLibrary()
	after, afterErr := a.snapshotUndoLibrary()
	if afterErr != nil {
		return nil, afterErr
	}
	code := "library.delete.request"
	if del.path != "" {
		code = "library.delete.folder"
	}
	label := locales.DeletedQuoted(del.name)
	handle := a.recordUndo(undoRecord{code: code, label: label, before: before, after: after})
	return handle, nil
}

// deleteModal confirms a deletion.
func (a *app) deleteModal() {
	del := &a.deleting
	open := bindField(&del.open)
	uikit.ConfirmDialog(open, func() uikit.ConfirmOptions {
		hint := locales.DeleteCanBeUndone(del.detail)
		if del.session != "" {
			hint = locales.DeleteCannotBeUndone(del.detail)
		}
		return uikit.ConfirmOptions{
			Title:         locales.DeleteConfirm(del.name),
			Message:       hint,
			Severity:      uikit.SeverityDanger,
			Primary:       locales.DeleteKind(del.kind),
			Cancel:        locales.Cancel(),
			PrimaryDanger: true,
			OnPrimary: act(func() {
				del.open = false
				deleteAll := a.deleteAssets
				if del.session != "" {
					deleteAll = func(del deletion) (*undo.Handle, error) {
						if err := a.sessions.remove(del.session); err != nil {
							return nil, err
						}
						id := tabID{kind: pageSession, key: "session:" + del.session}
						g := a.tabsGroup()
						g.closed = slices.DeleteFunc(g.closed, func(c closedTab) bool { return c.tab.id() == id })
						if g.drop(id) {
							a.applyActiveTab()
						}
						return nil, nil
					}
				}
				if handle, err := deleteAll(*del); err != nil {
					a.fail(locales.Delete(), err)
				} else if del.session == "" {
					a.undoNotice(locales.DeletedQuoted(del.name), handle)
				} else {
					a.done(locales.DeletedQuoted(del.name))
				}
			}),
		}
	})
}

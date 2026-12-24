package app

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type importDiff struct {
	added, updated, same, skipped []string
}

func (d *importDiff) item(name string, exists, same bool) {
	switch {
	case !exists:
		d.added = append(d.added, name)
	case same:
		d.same = append(d.same, name)
	default:
		d.updated = append(d.updated, name)
	}
}

// Resolve names and IDs on a fresh selection, just as confirmation does.
// The comparison retains labels only, never request bodies or variable values.
func (a *app) compareImport(tree *transferTree, keep bool) importDiff {
	p := tree.selection()
	var d importDiff
	var keys []string
	if p.globals != nil {
		keys = slices.Sorted(maps.Keys(p.globals.Values))
	}
	if keep {
		a.importConflicts(p, true)
	}
	for _, k := range keys {
		name := locales.Globals() + " / " + k
		if v, ok := p.globals.Values[k]; ok {
			old, exists := a.globals[k]
			d.item(name, exists, old == v)
		} else {
			d.skipped = append(d.skipped, name)
		}
	}
	for _, e := range p.Environments {
		i := slices.IndexFunc(a.envs, func(old environment) bool { return old.Name == e.Name })
		same := i >= 0 && containsValues(a.envs[i].Vars, e.Values) && containsValues(a.envs[i].Current, e.Current) && containsValues(a.envs[i].Credentials, e.Credentials)
		d.item(locales.Environment()+" / "+e.Name, i >= 0, same)
	}
	var incoming []savedRequest
	ids := map[string]bool{}
	for _, c := range p.Collections {
		for _, f := range libraryFolders(c.Folders) {
			i := slices.IndexFunc(a.folders, func(old request.Folder) bool { return old.Path == f.Path })
			d.item(locales.Folder()+" / "+f.Path, i >= 0, i >= 0 && reflect.DeepEqual(a.folders[i], f))
		}
		for _, r := range c.Requests {
			incoming = append(incoming, savedRequest{Request: r})
			ids[r.ID] = true
		}
	}
	for i, r := range mergeRequests(a.requests, incoming) {
		name := cmp.Or(r.Collection, locales.Unfiled()) + " / " + r.Name
		if i >= len(a.requests) {
			d.added = append(d.added, name)
			continue
		}
		old := a.requests[i]
		if !ids[r.ID] && !ids[""] {
			continue
		}
		same := reflect.DeepEqual(old, r)
		if same && !ids[r.ID] {
			continue
		}
		if !same {
			var fields []string
			if old.Method != r.Method {
				fields = append(fields, locales.Method())
			}
			if old.URL != r.URL {
				fields = append(fields, locales.Url())
			}
			if old.Headers != r.Headers || !reflect.DeepEqual(old.HeaderList, r.HeaderList) {
				fields = append(fields, locales.Headers())
			}
			if old.Body != r.Body || old.BodyFile != r.BodyFile || !reflect.DeepEqual(old.Form, r.Form) || !reflect.DeepEqual(old.GraphQL, r.GraphQL) {
				fields = append(fields, locales.Body())
			}
			if !reflect.DeepEqual(old.Auth, r.Auth) {
				fields = append(fields, locales.Auth())
			}
			if old.Pre != r.Pre || old.Post != r.Post {
				fields = append(fields, locales.Scripts())
			}
			if !reflect.DeepEqual(old.Checks, r.Checks) {
				fields = append(fields, locales.Checks())
			}
			if !reflect.DeepEqual(old.Settings, r.Settings) {
				fields = append(fields, locales.Settings())
			}
			if len(fields) > 0 {
				name += " · " + strings.Join(fields, " / ")
			}
		}
		d.item(name, true, same)
	}
	return d
}

func containsValues[T comparable](saved, incoming map[string]T) bool {
	for k, v := range incoming {
		if old, ok := saved[k]; !ok || old != v {
			return false
		}
	}
	return true
}

func (d importDiff) view(t *ui.Theme) {
	uikit.BodyStrong(locales.AddedUpdatedUnchanged(len(d.added), len(d.updated), len(d.same)))
	uikit.Hint(locales.TransferDiffHint())
	uikit.PaneScroll().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		group := func(label string, ink style.Color, names []string) {
			for _, name := range names {
				ui.Row().Style(style.Height(uikit.HeightRow), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Badge(label, ink)
					uikit.Tip(uikit.Body(name).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)), name)
				})
			}
		}
		group(locales.TransferUpdated(), style.Palette.Warning, d.updated)
		group(locales.GitAdded(), uikit.P.Success, d.added)
		group(locales.ReportSkipped(), style.Palette.TextMuted, d.skipped)
		group(locales.TransferSame(), style.Palette.TextMuted, d.same)
	})
}

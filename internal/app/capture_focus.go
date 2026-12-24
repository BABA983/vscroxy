package app

import (
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/graphql"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type focusKind int

const (
	focusApp focusKind = iota
	focusHost
	focusFolder
	focusPath
	focusEndpoint
	focusOperation
)

// Literal scopes are independent of the editable query and its AND/OR mode.
type focusStep struct {
	kind                focusKind
	value, host, method string
}

func (s focusStep) matches(f *flow) bool {
	switch s.kind {
	case focusApp:
		return f.process == s.value
	case focusHost:
		return f.host == s.value
	case focusOperation:
		return f.hasOperation(s.value)
	}
	if f.kind == "connect" || f.host != s.host {
		return false
	}
	if s.kind == focusFolder {
		return strings.HasPrefix(f.sourcePath(), s.value)
	}
	return f.sourcePath() == s.value && (s.kind != focusEndpoint || f.method == s.method)
}

func (v *captureView) inFocus(f *flow) bool {
	for _, s := range v.focus {
		if !s.matches(f) {
			return false
		}
	}
	return true
}

func (v *captureViews) focusesOperation() bool {
	for _, view := range v.groupViews() {
		if view != nil && slices.ContainsFunc(view.focus, func(s focusStep) bool { return s.kind == focusOperation }) {
			return true
		}
	}
	return false
}

func (s focusStep) label() string {
	switch s.kind {
	case focusApp:
		return locales.ChipApp(s.value)
	case focusHost:
		return locales.ChipHost(s.value)
	case focusFolder:
		return locales.PathPrefix() + " · " + s.host + s.value
	case focusPath:
		return locales.Path() + " · " + s.host + s.value
	case focusEndpoint:
		return s.method + " " + s.host + s.value
	default:
		return locales.FocusGraphQL(s.value)
	}
}

func (a *app) focusAction(s focusStep) action {
	return do("capture.focus", locales.CaptureFocus()+" · "+s.label(), func() {
		view := a.views.activeView()
		if view == nil || slices.Contains(view.focus, s) {
			return
		}
		view.focus = append(view.focus, s)
		a.applyFilter()
	})
}

func (a *app) focusMenu(f flow) action {
	var items []action
	add := func(s focusStep) {
		if s.value == "" {
			return
		}
		x := a.focusAction(s).as(s.label())
		if view := a.views.activeView(); view != nil && slices.Contains(view.focus, s) {
			x = x.checked(checkOn).when(false, "")
		}
		items = append(items, x)
	}
	add(focusStep{kind: focusApp, value: f.process})
	add(focusStep{kind: focusHost, value: f.host})
	if path := f.sourcePath(); f.kind != "connect" && f.host != "" && strings.HasPrefix(path, "/") {
		add(focusStep{kind: focusPath, host: f.host, value: path})
		if f.method != "" {
			add(focusStep{kind: focusEndpoint, method: f.method, host: f.host, value: path})
		}
	}
	for _, op := range f.focusOperations() {
		add(focusStep{kind: focusOperation, value: op.Name})
	}
	if len(items) == 0 {
		return action{}
	}
	return submenu(locales.CaptureFocus(), items...)
}

// Opening a menu must never read a spill file or interpret a partial preview.
func (f flow) focusOperations() []graphql.Operation {
	src := graphqlColumn.inspectionSource(f)
	if cell := f.columnData[graphqlColumn.id()]; cell != nil && cell.source == src && !cell.pending && cell.problem == "" {
		return cell.operations
	}
	b := src.body
	if b.file != "" || b.problem != "" || b.size > len(b.text) {
		return nil
	}
	ops, err := graphql.RequestOperations(src.method, src.url, src.contentType, b.text)
	if err != nil {
		return nil
	}
	return ops
}

func (a *app) trimFocus(n int) {
	view := a.views.activeView()
	if view == nil || n < 0 || n >= len(view.focus) {
		return
	}
	view.focus = view.focus[:n]
	view.fixedDepth = min(n, view.fixedDepth)
	a.applyFilter()
}

func (a *app) popFocus() {
	if view := a.views.activeView(); view != nil && len(view.focus) > view.fixedDepth {
		a.trimFocus(len(view.focus) - 1)
	}
}

func (a *app) promoteFocus() {
	v := &a.views
	from := v.activeView()
	v.capture(a)
	v.rememberScroll(from)
	steps := slices.Clone(from.focus)
	a.trimFocus(from.fixedDepth)
	v.capture(a)
	view := v.addView(a, from.savedFilter(), from.body)
	view.captureConditions = from.captureConditions
	view.traffic.mode = from.traffic.mode
	view.focus, view.fixedDepth = steps, len(steps)
	view.name = steps[len(steps)-1].label()
	if v.split {
		v.groups[v.focus] = view.id
		v.bindGroupFields(a, view)
	} else {
		v.bind(a)
	}
	v.applyFilter(a)
	v.restoreScroll(view, from)
}

func (a *app) focusBar(t *ui.Theme, group *captureView) {
	current := func() *captureView {
		if a.views.split {
			return group
		}
		return a.views.activeView()
	}
	ui.Show(derive(func() bool { v := current(); return v != nil && len(v.focus) > 0 }), func() {
		ui.Row().Style(style.Height(uikit.HeightControl), style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceS)), style.NoShrink(true)).Children(func() {
			temporary := derive(func() bool { v := current(); return v != nil && len(v.focus) > v.fixedDepth })
			ui.Show(temporary, func() {
				uikit.RowIconButton(locales.FocusBack(), locales.FocusBack(), backIcon).OnClick(a.groupAction(group, a.popFocus))
			})
			labels := collectionValues(func() []string {
				labels := []string{locales.CaptureFocus()}
				if v := current(); v != nil {
					host := ""
					for _, s := range v.focus {
						if s.kind == focusHost {
							host = s.value
						} else if s.host == host {
							s.host = ""
						}
						labels = append(labels, s.label())
					}
				}
				return labels
			})
			ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Align(style.Center)).Children(func() {
				ui.Breadcrumbs(labels, func(i int) { a.groupAction(group, func() { a.trimFocus(i) })() }).Label(locales.CaptureFocus()).Style(style.NoShrink(true))
				end := ui.Box().Style(style.Width(uikit.HairlineWidth), style.Height(uikit.HairlineWidth))
				ui.Watch(func() int { return len(labels()) }, func(_, _ int) { end.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true}) })
			})
			ui.Show(temporary, func() { uikit.CompactButton(locales.FocusIntoView()).OnClick(a.groupAction(group, a.promoteFocus)) })
			uikit.RowIconButton(locales.Clear(), locales.Clear(), closeIcon).OnClick(a.groupAction(group, func() { a.trimFocus(0) }))
		})
	})
}

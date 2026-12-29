package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

type transferNode struct {
	name, method string
	parent       *transferNode
	kids         []*transferNode
	checked      *ui.Signal[bool]
	selected     *ui.Signal[int]
	total        int
}

func (n *transferNode) add(name, method string) *transferNode {
	child := &transferNode{name: name, method: method, parent: n, checked: ui.NewSignal(true), selected: ui.NewSignal(1), total: 1}
	n.kids = append(n.kids, child)
	return child
}

func (n *transferNode) set(on bool) {
	n.checked.Set(on)
	for _, child := range n.kids {
		child.set(on)
	}
	if on {
		n.selected.Set(n.total)
	} else {
		n.selected.Set(0)
	}
}

func (n *transferNode) toggle() {
	old := n.selected.Peek()
	n.set(n.checked.Peek())
	delta := n.selected.Peek() - old
	for parent := n.parent; parent != nil; parent = parent.parent {
		parent.selected.Set(parent.selected.Peek() + delta)
		parent.checked.Set(parent.selected.Peek() == parent.total)
	}
}

type transferTree struct {
	plan     *importPlan
	root     transferNode
	requests map[*request.Request]*transferNode
	envs     []*transferNode
	globals  map[string]*transferNode
	expanded *ui.Set[*transferNode]
}

func newTransferTree(p *importPlan) *transferTree {
	s := &transferTree{plan: p, requests: map[*request.Request]*transferNode{}, globals: map[string]*transferNode{}, expanded: ui.NewSet[*transferNode]()}
	s.root = transferNode{checked: ui.NewSignal(true), selected: ui.NewSignal(0)}
	for _, c := range p.Collections {
		if len(c.Requests) == 0 {
			continue
		}
		root := s.root.add(cmp.Or(c.Name, locales.Unfiled()), "")
		folders := map[string]*transferNode{}
		for i := range c.Requests {
			r := &c.Requests[i]
			parent := root
			for _, path := range pathPrefixes(strings.TrimPrefix(r.Collection, c.Name+"/")) {
				if r.Collection == c.Name {
					break
				}
				if folders[path] == nil {
					folders[path] = parent.add(nameOfPath(path), "")
				}
				parent = folders[path]
			}
			s.requests[r] = parent.add(cmp.Or(redactHistoryURL(r.URL), r.Name), cmp.Or(r.Protocol, r.Method))
		}
	}
	if len(p.Environments) > 0 {
		root := s.root.add(locales.Environments(), "")
		for _, e := range p.Environments {
			s.envs = append(s.envs, root.add(locales.VariablesCount(e.Name, variableCount(e)), ""))
		}
	}
	if p.globals != nil && len(p.globals.Values) > 0 {
		root := s.root.add(locales.Globals(), "")
		for _, k := range slices.Sorted(maps.Keys(p.globals.Values)) {
			s.globals[k] = root.add(k, "")
		}
	}
	var initBranch func(*transferNode)
	initBranch = func(n *transferNode) {
		if len(n.kids) == 0 {
			return
		}
		n.total = 0
		for _, child := range n.kids {
			initBranch(child)
			n.total += child.total
		}
		n.selected.Set(n.total)
		if len(s.root.kids) <= 4 {
			s.expanded.Add(n)
		}
	}
	initBranch(&s.root)
	return s
}

// Walk source order, not tree order: runners depend on request order. Only
// ancestors of retained requests contribute inherited settings in a subset.
func (s *transferTree) selection() *importPlan {
	p := *s.plan
	p.Collections, p.Environments, p.globals = nil, nil, nil
	p.partial = s.root.selected.Peek() != s.root.total
	for _, c := range s.plan.Collections {
		out := imports.Collection{Name: c.Name, Warnings: c.Warnings}
		paths := map[string]bool{}
		for i, r := range c.Requests {
			if s.requests[&c.Requests[i]].checked.Peek() {
				out.Requests = append(out.Requests, r)
				for _, path := range pathPrefixes(r.Collection) {
					paths[path] = true
				}
			}
		}
		if len(out.Requests) == 0 {
			continue
		}
		for _, f := range c.Folders {
			if len(out.Requests) == len(c.Requests) || paths[f.Path] {
				out.Folders = append(out.Folders, f)
			}
		}
		p.Collections = append(p.Collections, out)
	}
	for i, e := range s.plan.Environments {
		if s.envs[i].checked.Peek() {
			p.Environments = append(p.Environments, e)
		}
	}
	if len(s.globals) > 0 {
		g := *s.plan.globals
		g.Values = map[string]string{}
		for k, n := range s.globals {
			if n.checked.Peek() {
				g.Values[k] = s.plan.globals.Values[k]
			}
		}
		if len(g.Values) > 0 {
			p.globals = &g
		}
	}
	return &p
}

func (s *transferTree) view() {
	ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceM)).Children(func() {
		uikit.BodyStrong(func() string { return locales.SelectedOfTotal(s.root.selected.Get(), s.root.total) })
		ui.Spacer()
		uikit.SecondaryButton(locales.PasteSelectAll(), selectAllIcon).OnClick(func() { s.root.set(true) })
		uikit.SecondaryButton(locales.ClearSelection(), clearSelectionIcon).OnClick(func() { s.root.set(false) })
	})
	if s.root.total == 0 {
		uikit.Hint(locales.PasteCollectionEmpty())
		ui.Spacer()
		return
	}
	ui.Tree(s.root.kids, func(n *transferNode) *transferNode { return n }, func(n *transferNode) []*transferNode { return n.kids }, func(n *transferNode, _ ui.TreeRow) {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(uikit.SpaceM)).Children(func() {
			uikit.Checkbox(n.checked, "").Label(strings.TrimSpace(n.method + " " + n.name)).OnChange(n.toggle)
			if len(n.kids) > 0 {
				ui.Icon(lucide.Folder()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(uikit.P.MutedForeground))
				uikit.BodyStrong(n.name).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1))
				uikit.Meta(func() string { return locales.SelectedOfTotal(n.selected.Get(), n.total) })
			} else {
				if n.method != "" {
					uikit.MethodLabel(n.method)
				}
				uikit.Tip(uikit.Body(n.name).Style(style.SingleLine(true), style.MinWidth(0), style.Grow(1)), n.name)
			}
		})
	}).Expanded(s.expanded).RowLabel(func(n *transferNode) string { return n.name }).Label(locales.TransferItems()).Style(style.Grow(1), style.MinHeight(0))
}

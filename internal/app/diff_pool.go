package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// diffPoolLimit keeps a pool readable and its comparison cheap; the table's
// selection can hold more, and a new pool takes the first captures.
const diffPoolLimit = 8

// openPool starts a pool from the selected captures, in table order.
func (s *captureAnalysis) openPool(selected []flow) {
	s.pool = s.pool[:0]
	for _, f := range selected {
		if len(s.pool) == diffPoolLimit {
			break
		}
		if !slices.Contains(s.pool, f.id) {
			s.pool = append(s.pool, f.id)
		}
	}
	s.poolLeft, s.poolRight, s.tab = "", "", 2
}

// addToPool appends captures the pool does not hold yet.
func (s *captureAnalysis) addToPool(selected []flow) {
	for _, f := range selected {
		if len(s.pool) == diffPoolLimit {
			return
		}
		if !slices.Contains(s.pool, f.id) {
			s.pool = append(s.pool, f.id)
		}
	}
}

// poolFlows resolves the pool's IDs against the captures still retained.
func (a *app) poolFlows() []flow {
	var flows []flow
	for _, id := range a.analysis.pool {
		if i := slices.IndexFunc(a.flows, func(f flow) bool { return f.id == id }); i >= 0 {
			flows = append(flows, a.flows[i])
		}
	}
	return flows
}

func poolLabel(f flow) string {
	return fmt.Sprintf("#%d %s %s", f.id, f.method, f.path)
}

// diffPool compares any two captures kept in the pool. The pool survives
// table selections and row changes until a new pool is started.
func (a *app) diffPool(selected []flow) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	s := &a.analysis
	pool := collectionValues(func() []flow { return a.poolFlows() })
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		uikit.Meta(derive(func() string { return locales.DiffPoolCount(len(pool())) }).Get).Style(style.Grow(1))
		uikit.SecondaryButton(locales.OpenInDiff()).OnClick(act(func() { a.openDiffTabPool() }))
		uikit.Tip(uikit.SecondaryButton(locales.AddToDiffPool()).Disabled(derive(func() bool { return len(pool()) == diffPoolLimit }).Get), locales.DiffPoolLimit(diffPoolLimit)).
			OnClick(act(func() { s.addToPool(selected) }))
		uikit.SecondaryButton(locales.ClearPool()).OnClick(act(func() {
			s.pool, s.poolLeft, s.poolRight = nil, "", ""
		}))
	})
	ui.Show(derive(func() bool { return len(pool()) < 2 }), func() {
		uikit.Hint(locales.DiffPoolNeedsTwo()).Style(style.Padding(t.Space(uikit.SpaceXL)))
	}, func() {
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.For(pool, func(f flow) int { return f.id }, func(f flow) {
				label := poolLabel(f)
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
					uikit.Caption(label).Style(style.TextColor(uikit.P.MutedForeground))
					uikit.RowIconButton(locales.RemoveFromPool(), locales.RemoveFromPool(), closeIcon).OnClick(act(func() {
						s.pool = slices.DeleteFunc(s.pool, func(id int) bool { return id == f.id })
						if s.poolLeft == label || s.poolRight == label {
							s.poolLeft, s.poolRight = "", ""
						}
					}))
				})
			})
		})
		labels := collectionValues(func() []string {
			flows := pool()
			out := make([]string, len(flows))
			for i, f := range flows {
				out[i] = poolLabel(f)
			}
			return out
		})
		// A side keeps its capture as the retained list changes under it: a
		// pick that left the pool falls back to the pool's first captures.
		side := func(field *string, pick int) *ui.Signal[string] {
			sig := ui.NewSignal(*field)
			ui.Watch(derive(func() string {
				labels := labels()
				if slices.Contains(labels, *field) {
					return *field
				}
				if len(labels) == 0 {
					return ""
				}
				return labels[min(pick, len(labels)-1)]
			}).Get,

				func(v, _ string) {
					if v != sig.Peek() {
						sig.Set(v)
					}
				})
			ui.Watch(sig.Get, func(v, _ string) {
				if *field != v {
					*field = v
					changed()
				}
			})
			return sig
		}
		left, right := side(&s.poolLeft, 0), side(&s.poolRight, 1)
		ui.Column().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			for _, row := range []struct {
				label string
				value *ui.Signal[string]
			}{{locales.LeftSide(), left}, {locales.RightSide(), right}} {
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Meta(row.label).Style(style.Width(70))
					uikit.SelectLabels(row.value, labels, optionLabel).Label(row.label).Style(style.Grow(1))
				})
			}
		})
		pair := derive(func() [2]int {
			flows := pool()
			li, ri := slices.Index(labels(), left.Get()), slices.Index(labels(), right.Get())
			if li < 0 || ri < 0 || li >= len(flows) || ri >= len(flows) {
				return [2]int{-1, -1}
			}
			return [2]int{flows[li].id, flows[ri].id}
		})

		ui.DynamicOn(pair.Get, func(pair [2]int) {
			if pair[0] < 0 {
				return
			}
			flows := pool()
			li := slices.IndexFunc(flows, func(f flow) bool { return f.id == pair[0] })
			ri := slices.IndexFunc(flows, func(f flow) bool { return f.id == pair[1] })
			if li < 0 || ri < 0 {
				return
			}
			a.compareCapturesWith(flows[li], flows[ri], nil)
		})
	})
}

// exportCaptureDiff writes the current inspector comparison as a unified
// diff file.
func (a *app) exportCaptureDiff(left, right flow) {
	a.exportDiff(left, right, a.analysis.part, a.analysis.content(left), a.analysis.content(right))
}

// exportDiff writes one comparison as a unified diff file. The workspace
// passes the texts it shows, so exporting never changes what the inspector
// compares.
func (a *app) exportDiff(left, right flow, part, oldText, newText string) {
	part = strings.ToLower(strings.ReplaceAll(part, " ", "-"))
	oldName := fmt.Sprintf("capture-%d-%s.txt", left.id, part)
	newName := fmt.Sprintf("capture-%d-%s.txt", right.id, part)
	data := captureDiff(oldName, newName, oldText, newText)
	if data == "" {
		a.inform(locales.CapturesHaveNoDifferences())
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       locales.ExportUnifiedDiff(),
		DefaultPath: fmt.Sprintf("capture-%d-%d.diff", left.id, right.id),
		Filters:     []mygo.FileFilter{{Name: locales.FileUnifiedDiff(), Extensions: []string{"diff"}}},
	})
	if err != nil || path == "" {
		return
	}
	if err := store.WriteFile(path, []byte(data)); err != nil {
		a.fail(locales.ExportUnifiedDiff(), err)
		return
	}
	a.done(locales.ExportedUnifiedDiff())
}

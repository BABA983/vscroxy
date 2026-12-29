package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type rewritePreview struct {
	history, running bool
	problem          string
	rows             []rewriteTrial
}

func (a *app) newRewritePreview() (*ui.Signal[*rewritePreview], func(bool)) {
	state := ui.NewSignal(&rewritePreview{})
	post := ui.Current().Post
	var cancel context.CancelFunc
	run := func(history bool) {
		if cancel != nil {
			cancel()
		}
		var flows []flow
		if history {
			flows = slices.Clone(a.flows)
		} else if f, ok := a.rewriteSample(); ok {
			flows = []flow{f}
		}
		if len(flows) == 0 {
			state.Set(&rewritePreview{history: history})
			return
		}
		draft := a.ruleUI.rewrite
		secrets := a.fieldSecrets()
		draft.when = slices.Clone(draft.when)
		draft.rows = slices.Clone(draft.rows)
		for i := range draft.rows {
			draft.rows[i].guard = slices.Clone(draft.rows[i].guard)
		}
		ctx, stop := context.WithCancel(context.Background())
		cancel = stop
		state.Set(&rewritePreview{history: history, running: true})
		go guarded(func() {
			if !history {
				select {
				case <-ctx.Done():
					return
				case <-time.After(100 * time.Millisecond):
				}
			}
			result := &rewritePreview{history: history}
			text, err := draft.document()
			if err == nil {
				var plan capture.Rewrite
				plan, err = capture.CompileRewrite(text)
				if err == nil && ctx.Err() == nil {
					result.rows = rewriteTrials(ctx, plan, flows, secrets)
				}
			}
			if ctx.Err() != nil {
				return
			}
			post(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					result.problem = rewriteProblem(err)
				}
				state.Set(result)
			})
		})
	}
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	type sample struct {
		session          uint64
		id, status, size int
		key              string
	}
	ui.Watch(observeValue(func() sample {
		f, _ := a.rewriteSample()
		return sample{f.session, f.id, f.status, f.resSize, f.debugKey}
	}).Get, func(_, _ sample) { run(false) })
	run(false)
	return state, run
}

func (r rewriteTrial) label() string {
	switch {
	case r.unknown:
		return locales.RewriteUnknown()
	case !r.matched:
		return locales.RewriteMiss()
	case r.result.Applied == 0:
		return locales.RewriteSkipped()
	default:
		return locales.RewriteChanged()
	}
}

func previewPanel(state *ui.Signal[*rewritePreview], run func(bool)) {
	ui.DynamicOn(state.Get, func(p *rewritePreview) {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(uikit.SpaceM)).Children(func() {
			if p.running {
				uikit.Meta(locales.RewriteRunning())
			} else {
				uikit.BodyStrong(locales.Preview())
			}
			ui.Spacer()
			if p.history {
				label, icon := locales.RewriteCurrent(), captureIcon
				if p.running {
					label, icon = locales.Cancel(), closeIcon
				}
				uikit.LinkButton(label, icon).OnClick(func() { run(false) })
			}
			if !p.history || !p.running {
				uikit.SecondaryButton(locales.RewriteHistory(), sendHistoryIcon).OnClick(func() { run(true) })
			}
		})
		uikit.Meta(locales.RewriteOffline())
		switch {
		case p.running:
			return
		case p.problem != "":
			uikit.Body(p.problem)
		case len(p.rows) == 0:
			if p.history {
				uikit.Meta(locales.RewriteEmpty())
			} else {
				uikit.Meta(locales.RewriteSample())
			}
		case !p.history:
			p.rows[0].detail()
		default:
			var matched, changed, skipped, unknown int
			for _, r := range p.rows {
				if r.matched {
					matched++
				}
				if r.result.Applied > 0 {
					changed++
				}
				if r.unknown {
					unknown++
				} else if r.matched && r.result.Skipped > 0 {
					skipped++
				}
			}
			uikit.BodyStrong(fmt.Sprintf("%s %d/%d · %s %d · %s %d · %s %d", locales.RewriteMatched(), matched, len(p.rows), locales.RewriteChanged(), changed, locales.RewriteSkipped(), skipped, locales.RewriteUnknown(), unknown))
			selected := ui.NewSignal(p.rows[0].id)
			label := func(r rewriteTrial) string { return fmt.Sprintf("#%d · %s", r.id, r.label()) }
			ui.List(p.rows, func(r rewriteTrial) int { return r.id }, func(r rewriteTrial, row ui.ListRow) {
				ui.Row().Style(style.Height(uikit.HeightRow), style.Align(style.Center), style.Padding(0, uikit.SpaceM)).Children(func() { uikit.Body(label(r)) })
			}).Select(selected).RowLabel(label).Label(locales.RewriteHistory()).Style(style.Width(style.Fill), style.Height(uikit.HeightRow*float32(min(4, len(p.rows)))))
			ui.DynamicOn(selected.Get, func(id int) {
				for _, r := range p.rows {
					if r.id == id {
						r.detail()
						return
					}
				}
			})
		}
	})
}

func rewriteReason(reason string) string {
	switch reason {
	case "body unavailable":
		return locales.RewriteBodyUnavailable()
	case "body too large":
		return locales.RewriteTooLarge()
	case "condition mismatch":
		return locales.RewriteConditionMiss()
	case "header missing":
		return locales.RewriteHeaderMissing()
	case "invalid JSON":
		return locales.RewriteInvalidJSON()
	case "JSON field missing":
		return locales.RewriteFieldMissing()
	case "":
		return locales.RewriteUnavailable()
	default:
		return reason
	}
}

func (r rewriteTrial) detail() {
	if r.unknown && len(r.result.Changes) == 0 || !r.matched {
		uikit.Body(fmt.Sprintf("#%d · %s", r.id, r.label()))
		if r.unknown {
			uikit.Meta(rewriteReason(r.reason))
		}
		return
	}
	v := r.result
	line := fmt.Sprintf("%s #%d · %s %d / %d", locales.Preview(), r.id, locales.RewriteHits(), v.Applied, v.Skipped)
	if v.Delay > 0 {
		line += " · " + v.Delay.String()
	}
	uikit.Body(line)
	request := false
	for _, c := range v.Changes {
		if c.Reason != "" {
			label := locales.RewriteSkipped()
			if unknownRewriteReason(c.Reason) {
				label = locales.RewriteUnknown()
			}
			uikit.Meta(c.Path + " · " + label + ": " + rewriteReason(c.Reason))
			continue
		}
		request = request || strings.HasPrefix(c.Path, "request.")
		uikit.Body(c.Path + "   " + c.Before + " → " + c.After).Style(style.Font(uikit.FontMono))
	}
	if len(v.Removed) > 0 {
		uikit.Meta(locales.RewriteRemoved() + ": " + strings.Join(v.Removed, ", "))
	}
	if request {
		uikit.Meta(locales.RewriteFuture())
	}
}

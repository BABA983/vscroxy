package app

import (
	"cmp"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Keep the comparison inputs separate from display strings. In particular,
// a script can put credentials in an arbitrary header or rewrite the path.
type previewRequest struct {
	method, target string
	headers        http.Header
	body           string
	complete       bool
}

func (p previewRequest) differences(before previewRequest) string {
	var changes []string
	if before.method != p.method {
		changes = append(changes, locales.Method()+" · "+locales.PreviewChanged())
	}
	if before.target != p.target {
		changes = append(changes, "URL · "+locales.PreviewChanged())
	}
	for _, name := range slices.Sorted(maps.Keys(before.headers)) {
		if _, ok := p.headers[name]; !ok {
			changes = append(changes, "− "+name)
		} else if !slices.Equal(before.headers[name], p.headers[name]) {
			changes = append(changes, "Δ "+name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p.headers)) {
		if _, ok := before.headers[name]; !ok {
			changes = append(changes, "+ "+name)
		}
	}
	if !p.complete || !before.complete {
		changes = append(changes, locales.PreviewNoBody())
	} else if before.body != p.body {
		changes = append(changes, locales.Body()+" · "+locales.PreviewChanged())
	}
	return cmp.Or(strings.Join(changes, "   "), locales.PreviewSame())
}

// Only repeat a path we can trace to the masked resolution. A script,
// redirect or older environment can put a secret anywhere in a new path.
func (p previewRequest) summary(resolved previewRequest, safeTarget string, size int) string {
	target := "•••"
	if p.target == resolved.target {
		target = safeTarget
	} else if u, err := url.Parse(p.target); err == nil && u.Host != "" {
		target = u.Scheme + "://" + u.Host + "/•••"
	}
	return p.method + " " + target + " · " + locales.RequestHeadersLabel() + " " + strconv.Itoa(len(p.headers)) + " · " + locales.Body() + " " + strconv.Itoa(size) + " B"
}

func previewTarget(raw string) string {
	base, _, _ := strings.Cut(raw, "#")
	base, query, _ := strings.Cut(base, "?")
	if scheme, rest, ok := strings.Cut(base, "://"); ok {
		authority, _, _ := strings.Cut(rest, "/")
		if _, host, ok := strings.CutLast(authority, "@"); ok {
			base = scheme + "://" + host + rest[len(authority):]
		}
	} else if strings.Contains(base, "@") {
		base = "•••"
	}
	if query != "" {
		base += "?•••"
	}
	return base
}

// A retained exchange survives clearing the live list. Never look up a
// capture by URL or numeric ID: another session can reuse both.
func (a *app) previewWire(d *requestDocument) (live, retained int) {
	if i := a.sentFlowIndex(d); i >= 0 {
		return i, -1
	}
	if d.sentRun != "" && d.experimentID != 0 {
		if r := a.experiments.record(d.experimentID); r != nil && r.RunKey == d.sentRun {
			for i, f := range slices.Backward(r.Wire) {
				if f.DebugRun == d.sentRun && f.Kind != "connect" {
					return -1, i
				}
			}
		}
	}
	return -1, -1
}

func (a *app) requestPreview(t *ui.Theme, d *requestDocument) {
	variables := a.observeDocumentVariables(d)
	send := d.observeSend()
	// Only look for a linked exchange when the capture list or send changes.
	type captureList struct {
		generation  uint64
		count, last int
	}
	list := observeValue(func() captureList {
		v := captureList{generation: a.captureGeneration, count: len(a.flows)}
		if v.count > 0 {
			v.last = a.flows[v.count-1].id
		}
		return v
	})
	type link struct{ live, retained int }
	index := ui.NewMemo(func() link {
		send.Get()
		list.Get()
		live, retained := a.previewWire(d)
		return link{live, retained}
	})
	ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		ui.Dynamic(func() {
			rows := variables()
			send.Get()
			wire := index.Get()
			r := d.readRequest()
			in := a.inheritance(r.Collection)
			values := in.Values(a.activeVars())
			expand := func(s string) string { return request.ExpandVars(s, values) }
			path := request.FillPath(r.URL, r.PathVariables)
			resolved := previewRequest{
				method: expand(r.Method), target: expand(path),
				headers:  request.ParseHeaderBlock(expand(r.Headers)),
				complete: r.BodyMode == "" || r.BodyMode == "None",
			}
			line := func(text string) { uikit.Caption(text).Style(style.Width(style.Fill)).Selectable() }
			uikit.BodyStrong(locales.PreviewDraft())
			line(r.Method + " " + previewTarget(r.URL))
			if names := slices.Sorted(maps.Keys(request.ParseHeaderBlock(r.Headers))); len(names) > 0 {
				line(locales.RequestHeadersLabel() + " · " + strings.Join(names, ", "))
			}
			if d.draftBodySize() != 0 {
				line(locales.Body() + " · " + d.bodyMode)
			}
			uikit.BodyStrong(locales.PreviewResolved())
			set := a.variableHintSet(r.Collection)
			// Path rows can introduce references absent from the authored URL.
			safe := maps.Clone(values)
			for name := range safe {
				if h, ok := set.hint(name); !ok || h.Sensitive {
					safe[name] = "•••"
				}
			}
			fields := slices.Clone(r.PathVariables)
			for i, field := range fields {
				if sensitiveVariable(field.Name) {
					fields[i].Value = "•••"
				}
			}
			safeTarget := previewTarget(request.ExpandVars(request.FillPath(r.URL, fields), safe))
			line(request.ExpandVars(r.Method, safe) + " " + safeTarget)
			if r.BodyMode == "" && r.Body != "" {
				resolved.body = expand(r.Body)
				line(locales.Body() + " · " + humanBytes(len(resolved.body)))
			}
			// Only repeat plain values already visible in the sanitized target.
			// A harmless-looking name may supply an auth field or cookie.
			for _, row := range rows {
				h, ok := set.hint(row.Name)
				if !ok {
					line(locales.ProblemUnresolvedVariable(row.Name))
					continue
				}
				text := "{{" + row.Name + "}} · " + h.source()
				if h.Sensitive || h.Dynamic || h.Vault || h.Value != "" && strings.Contains(safeTarget, h.Value) {
					text += " · " + h.display()
				}
				line(text)
			}
			previewInheritance(in, r, line)
			uikit.Meta(locales.PreviewOffline()).Style(style.Width(style.Fill))
			if generated := a.generatedHeaders(d); len(generated) > 0 {
				previewAutomaticHeaders(t, generated)
			}
			uikit.BodyStrong(locales.PreviewSent())
			if !d.sentSet {
				uikit.Meta(locales.NotSentYet())
				return
			}
			if d.composeWaiting {
				uikit.Meta(locales.Sending())
				return
			}
			if !d.sentAt.IsZero() {
				line(locales.LastAttempt(d.sentAt.Local().Format("15:04:05"), d.sent.Method))
			}
			a.sentPreview(d, resolved, safeTarget, wire.live, wire.retained)
		})
	})
}

func previewInheritance(in request.Context, r savedRequest, line func(string)) {
	auth, from := in.InheritAuth(r.Auth)
	line(locales.Auth() + " · " + cmp.Or(auth.Type, locales.None()) + " · " + cmp.Or(from, locales.Request()))
	for _, folder := range in.Folders {
		if folder.Pre != "" {
			line(locales.Scripts() + " · " + folder.Path)
		}
	}
	if r.Pre != "" {
		line(locales.Scripts() + " · " + locales.Request())
	}
	if timeout := in.InheritSettings(r.Settings).TimeoutSeconds; timeout != nil {
		source := locales.Request()
		if r.Settings.TimeoutSeconds == nil {
			for _, folder := range slices.Backward(in.Folders) {
				if folder.Settings.TimeoutSeconds != nil {
					source = folder.Path
					break
				}
			}
		}
		line(locales.Timeout() + " · " + strconv.Itoa(*timeout) + " s · " + source)
	}
}

func previewAutomaticHeaders(t *ui.Theme, generated []request.GeneratedHeader) {
	uikit.Meta(locales.PreviewAutomatic())
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		for _, header := range generated {
			text := header.Name
			if header.Source == request.GeneratedContentLength {
				text += " · " + locales.CalculatedWhenRequestIsSent()
			} else if header.Source != request.GeneratedHost {
				text += ": " + header.Value
			}
			uikit.Tip(uikit.DataMeta(text), autoHeaderHelp(header.Source))
		}
	})
}

func (a *app) sentPreview(d *requestDocument, resolved previewRequest, safeTarget string, live, retained int) {
	var client previewRequest
	if f := d.response; f != nil && f.URL != "" {
		client = previewRequest{f.Method, f.URL, f.RequestHeader, f.RequestBody, !f.RequestBodySummary && len(f.RequestBody) == f.RequestBodySize}
		uikit.Meta(locales.PreviewClient()).Style(style.Width(style.Fill))
		uikit.Caption(client.summary(resolved, safeTarget, f.RequestBodySize)).Style(style.Width(style.Fill)).Selectable()
		uikit.Caption(client.differences(resolved)).Style(style.Width(style.Fill)).Selectable()
	} else {
		uikit.Meta(locales.PreviewNoClient())
	}
	var f flow
	switch {
	case live >= 0:
		f = a.flows[live]
	case retained >= 0:
		f = a.experiments.record(d.experimentID).Wire[retained].flow()
	default:
		uikit.Meta(locales.PreviewNoCapture())
		return
	}
	wire := previewRequest{f.method, f.url, f.reqHeader, f.reqBody, f.reqFile == "" && f.reqError == "" && len(f.reqBody) == f.reqSize}
	if client.target != "" {
		uikit.Meta(locales.PreviewProxy()).Style(style.Width(style.Fill))
	} else {
		uikit.Meta(locales.Proxy())
	}
	uikit.Caption(wire.summary(resolved, safeTarget, f.reqSize)).Style(style.Width(style.Fill)).Selectable()
	if client.target != "" {
		uikit.Caption(wire.differences(client)).Style(style.Width(style.Fill)).Selectable()
	}
	label := locales.CaptureNumber(f.id)
	if retained >= 0 {
		label += " · " + locales.RecordedWireExchange()
	}
	uikit.LinkButton(label).Style(style.AlignSelf(style.Start)).OnClick(act(func() {
		if current, saved := a.previewWire(d); current >= 0 {
			a.inspectCapture(a.flows[current].id)
		} else if saved >= 0 {
			a.openSendHistory(d)
			a.experiments.pick(d.experimentID)
			a.experiments.wire = saved
		}
	}))
}

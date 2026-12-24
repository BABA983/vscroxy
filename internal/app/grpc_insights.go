package app

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// grpc-timeout uses case-sensitive units and allows up to eight digits.
// Large hour budgets exceed time.Duration, so keep the declared unit.
func grpcBudget(raw string) string {
	if raw == "" {
		return "—"
	}
	if len(raw) >= 2 && len(raw) <= 9 {
		unit := map[byte]string{'H': "h", 'M': "min", 'S': "s", 'm': "ms", 'u': "µs", 'n': "ns"}[raw[len(raw)-1]]
		if n, err := strconv.ParseUint(raw[:len(raw)-1], 10, 32); err == nil && unit != "" {
			return fmt.Sprintf("%d %s", n, unit)
		}
	}
	return locales.RpcInvalidTimeout()
}

func grpcInspectorHeader(f flow, page *ui.Signal[int]) {
	t := ui.Untrack(ui.Current().Theme)
	status := "—"
	if f.status > 0 {
		status = strconv.Itoa(f.status)
	}
	text := "HTTP " + status + " · " + grpcStatus(f)
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center), s.Wrap(true)).Children(func() {
		uikit.Segmented(page, locales.MessagesTab(), locales.ProtocolInsights()).Label(locales.ProtocolInsights())
		uikit.Tip(uikit.Caption(text).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")), text)
	})
}

func grpcFields(h http.Header) string {
	return cmp.Or(clamp(strings.Join(slices.Sorted(maps.Keys(h)), ", "), 240), "—")
}

func (p *protoInspector) grpcInsights(f flow, response bool) {
	t := ui.Untrack(ui.Current().Theme)
	side, h := locales.Request(), f.reqHeader
	if response {
		side, h = locales.Response(), f.respHeader
	}
	shape := locales.Unknown()
	if method, err := p.schema.method(f.path); err == nil {
		shape = grpcMethodKind(method)
	} else if len(p.result.messages) > 1 {
		shape = "Streaming"
	}
	source := "—"
	if f.resTrailer.Get("Grpc-Status") != "" {
		source = "Trailer"
	} else if f.respHeader.Get("Grpc-Status") != "" {
		source = locales.Headers()
	}
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Body("grpc-status · " + source + " · " + clamp(grpcStatus(f), 240))
			uikit.Hint(locales.RpcMetadata())
			uikit.Meta(locales.Request() + " · " + grpcFields(f.reqHeader) + "\n" + locales.Response() + " · " + grpcFields(f.respHeader) + "\nTrailer · " + grpcFields(f.resTrailer))
			ui.Divider()
			uikit.Body(locales.Deadline() + " · " + grpcBudget(f.reqHeader.Get("Grpc-Timeout")))
			uikit.Hint(locales.RpcBudget())
			uikit.Body(fmt.Sprintf("%s · %s · %s %d", shape, side, locales.RpcObserved(), len(p.result.messages)))
			uikit.Hint(locales.RpcShape())
			uikit.Body("grpc-encoding · " + cmp.Or(clamp(h.Get("Grpc-Encoding"), 60), "—"))
			uikit.Hint(locales.RpcCompression())
			if p.result.problem != "" {
				uikit.ErrorText(p.result.problem)
			}
			var sizes strings.Builder
			for i, m := range p.result.messages {
				flag := "0"
				if m.compressed {
					flag = "1 · gzip"
				}
				fmt.Fprintf(&sizes, "#%d · %s · %d B → %d B\n", i+1, flag, m.encoded, m.size)
			}
			uikit.DataMeta(sizes.String())
		})
	})
}

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// compareTarget names an exchange without holding a row or a body: a numeric
// capture ID, or a retained run ID. The scope keeps a run's origin distinct
// in a message even if a history is cleared and its IDs start over.
type compareTarget struct {
	kind  string // "flow" or "run"
	id    int
	scope string
}

func flowTarget(f flow) compareTarget { return compareTarget{kind: "flow", id: f.id} }

func runTarget(r experimentRecord) compareTarget {
	t := compareTarget{kind: "run", id: r.ID}
	switch {
	case r.Source != nil:
		t.scope = "source:" + r.Source.Key
	case r.DraftKey != "":
		t.scope = "draft:" + r.DraftKey
	case r.Draft.ID != "":
		t.scope = "asset:" + r.Draft.ID
	}
	return t
}

func (t compareTarget) valid() bool {
	return t.id > 0 && (t.kind == "flow" || t.kind == "run")
}

func (t compareTarget) same(other compareTarget) bool {
	return t.kind == other.kind && t.id == other.id && t.scope == other.scope
}

func (t compareTarget) label() string {
	if t.kind == "run" {
		return locales.RunNumberLabel(t.id)
	}
	return locales.CaptureNumber(t.id)
}

// compareBodySource holds only a bounded string header and a spill path. The
// bytes, their hash and the normalized text are made on a worker, never in a
// frame that also paints the traffic table.
type compareBodySource struct {
	inline      string
	file        string
	size        int
	contentType string
}

type compareSource struct {
	target                 compareTarget
	label, method, url     string
	status, millis         int
	reqHeaders, resHeaders string
	req, res               compareBodySource
}

// comparePart is one side of one section's diff. A summary replaces both
// texts for a binary or oversized body, so the two sides still line up.
type comparePart struct {
	raw, normalized string
	summary         string
	size            int
	hash            string
}

type compareExchange struct {
	target                 compareTarget
	label, method, url     string
	status, millis         int
	reqHeaders, resHeaders comparePart
	reqBody, resBody       comparePart
}

type comparePrepared struct {
	generation uint64
	sides      [2]compareExchange
}

// comparePartKind is the section being diffed. The localized name is derived
// when it is drawn, so changing language while the dialog is open cannot make
// the view lose track of its section.
type comparePartKind uint8

const (
	comparePartResponseBody comparePartKind = iota
	comparePartResponseHeaders
	comparePartRequestBody
	comparePartRequestHeaders
)

var comparePartOptions = [...]comparePartKind{
	comparePartResponseBody, comparePartResponseHeaders, comparePartRequestBody, comparePartRequestHeaders,
}

func (p comparePartKind) label() string {
	switch p {
	case comparePartResponseHeaders:
		return locales.ResponseHeaders()
	case comparePartRequestBody:
		return locales.RequestBody()
	case comparePartRequestHeaders:
		return locales.RequestHeaders()
	default:
		return locales.ResponseBody()
	}
}

// compareState is the two-command selection and the view reading its result.
// A generation drops a worker's answer when a newer pair was chosen meanwhile.
type compareState struct {
	selected    compareTarget
	open, ready bool
	mu          sync.Mutex
	generation  uint64
	pending     *comparePrepared
	sources     [2]compareSource
	sides       [2]compareExchange
	labels      [2]string
	part        comparePartKind
	raw         bool
	swapped     bool
	diff        *editor.DiffState
	diffKey     string
}

// nextGeneration invalidates any answer still in flight and returns the id
// the worker for the new pair must carry.
func (s *compareState) nextGeneration() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	s.pending = nil
	return s.generation
}

// publish keeps the current generation's answer in one slot. It cannot be
// dropped because a bounded channel was full: that would leave the dialog on
// Reading forever. An answer from a superseded pair is never published.
func (s *compareState) publish(result comparePrepared) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if result.generation == s.generation {
		latest := result
		s.pending = &latest
	}
}

func (s *compareState) take() (comparePrepared, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return comparePrepared{}, false
	}
	result := *s.pending
	s.pending = nil
	return result, true
}

// compareSourceOf copies what a comparison needs from a capture or a run. It
// never reads a spill file: the inline string headers are cheap to copy.
func (a *app) compareSourceOf(t compareTarget) (compareSource, bool) {
	s := compareSource{target: t, label: t.label()}
	if t.kind == "flow" {
		i := slices.IndexFunc(a.flows, func(f flow) bool { return f.id == t.id })
		if i < 0 {
			return compareSource{}, false
		}
		f := a.flows[i]
		s.method, s.url, s.status, s.millis = f.method, f.url, f.status, f.millis
		s.reqHeaders, s.resHeaders = f.reqHeaders, f.resHeaders
		s.req = compareBodySource{inline: f.reqBody, file: f.reqFile, size: f.reqSize,
			contentType: f.bodyContentType(false)}
		s.res = compareBodySource{inline: f.resBody, file: f.resFile, size: f.resSize,
			contentType: f.bodyContentType(true)}
		return s, true
	}
	if t.kind != "run" {
		return compareSource{}, false
	}
	r := a.experiments.record(t.id)
	if r == nil {
		return compareSource{}, false
	}
	s.method, s.url = r.Draft.Method, r.Draft.URL
	s.req = compareBodySource{inline: string(r.RequestBody), file: r.RequestBodyFile, contentType: "text/plain"}
	s.res = compareBodySource{inline: string(r.ResponseBody), file: r.ResponseBodyFile, contentType: "text/plain"}
	if e := r.Exchange; e != nil {
		s.method, s.url, s.status, s.millis = e.Method, e.URL, e.Status, e.Millis
		s.reqHeaders, s.resHeaders = request.HeaderBlock(e.RequestHeader), request.HeaderBlock(e.ResponseHeader)
		s.req.size, s.res.size = e.RequestBodySize, e.ResponseBodySize
		s.req.contentType, s.res.contentType = e.RequestHeader.Get("Content-Type"), e.ResponseHeader.Get("Content-Type")
	} else {
		s.req.size, s.res.size = len(r.RequestBody), len(r.ResponseBody)
	}
	s.url = redactReproURL(s.url)
	s.reqHeaders = redactReproHeaders(s.reqHeaders)
	return s, true
}

func (a *app) sourcePair(left, right compareTarget) ([2]compareSource, bool) {
	var pair [2]compareSource
	for i, t := range [2]compareTarget{left, right} {
		s, ok := a.compareSourceOf(t)
		if !ok {
			return pair, false
		}
		pair[i] = s
	}
	return pair, true
}

// selectForCompare holds one side until the second command arrives, as the
// workbench's Select for Compare holds a resource in its comparison state.
func (a *app) selectForCompare(t compareTarget) {
	if !t.valid() {
		return
	}
	a.compare.selected = t
	a.invalidate()
}

func (a *app) compareWithSelected(t compareTarget) {
	if !t.valid() {
		return
	}
	held := a.compare.selected
	if !held.valid() {
		a.warn(locales.SelectFirstExchangeForCompare())
		return
	}
	if held.same(t) {
		a.warn(locales.CompareNeedsTwoExchanges())
		return
	}
	a.startCompare(held, t)
}

func (a *app) compareTwo(left, right compareTarget) {
	if !left.valid() || !right.valid() || left.same(right) {
		return
	}
	a.startCompare(left, right)
}

func (a *app) startCompare(left, right compareTarget) {
	sources, ok := a.sourcePair(left, right)
	if !ok {
		a.warn(locales.CompareSideIsNoLongerAvailable())
		return
	}
	s := &a.compare
	gen := s.nextGeneration()
	s.open, s.ready = true, false
	s.sources = sources
	s.labels = [2]string{left.label(), right.label()}
	s.sides = [2]compareExchange{}
	s.part, s.raw, s.swapped = comparePartResponseBody, false, false
	s.diff, s.diffKey = nil, ""
	go guarded(func() {
		prepared := comparePrepared{generation: gen}
		for i, source := range sources {
			prepared.sides[i] = prepareCompareExchange(source)
		}
		s.publish(prepared)
		a.workerReady(compareReady)
	})
}

// prepareCompareExchange reads each body within the app's existing display
// bound and builds both diff forms in one pass over those bytes.
func prepareCompareExchange(s compareSource) compareExchange {
	out := compareExchange{target: s.target, label: s.label, method: s.method,
		url: s.url, status: s.status, millis: s.millis}
	out.reqHeaders = compareHeaders(s.reqHeaders)
	out.resHeaders = compareHeaders(s.resHeaders)
	out.reqBody = prepareCompareBody(s.req)
	out.resBody = prepareCompareBody(s.res)
	return out
}

func compareHeaders(block string) comparePart {
	// HeaderBlock canonicalizes names and sorts them, so a changed header
	// order or case is not a difference. Repeated values keep their order.
	normalized := request.HeaderBlock(request.ParseHeaderBlock(block))
	return comparePart{raw: block, normalized: normalized}
}

// Ignore per-trip metadata when choosing what to highlight, never in the diff itself.
func stableHeaders(h http.Header) string {
	h = h.Clone()
	for _, name := range []string{"Date", "Age", "Server-Timing", "X-Response-Time", "X-Request-Id", "X-Correlation-Id", "Traceparent", "Tracestate", "Cf-Ray", "X-Amzn-Trace-Id", "X-Vercel-Id"} {
		h.Del(name)
	}
	return request.HeaderBlock(h)
}

func firstDifference(left, right flow) comparePartKind {
	if left.resBody != right.resBody || left.resSize != right.resSize {
		return comparePartResponseBody
	}
	changed := func(a, b string) bool {
		return a != b && stableHeaders(request.ParseHeaderBlock(a)) != stableHeaders(request.ParseHeaderBlock(b))
	}
	switch {
	case changed(left.resHeaders, right.resHeaders):
		return comparePartResponseHeaders
	case left.reqBody != right.reqBody || left.reqSize != right.reqSize:
		return comparePartRequestBody
	case changed(left.reqHeaders, right.reqHeaders):
		return comparePartRequestHeaders
	case left.resHeaders != right.resHeaders:
		return comparePartResponseHeaders
	case left.reqHeaders != right.reqHeaders:
		return comparePartRequestHeaders
	}
	return comparePartResponseBody
}

// Leave a little context before the first differing character, even if the
// addresses share a long host, path or query. The tooltip keeps the full URL.
func compareAddress(address, other string) string {
	if address == other {
		return address
	}
	i := 0
	for i < len(address) && i < len(other) && address[i] == other[i] {
		i++
	}
	for i > 0 && i < len(address) && !utf8.RuneStart(address[i]) {
		i--
	}
	for range 9 {
		_, n := utf8.DecodeLastRuneInString(address[:i])
		i -= n
	}
	if i > 0 {
		return "…" + address[i:]
	}
	return address
}

func prepareCompareBody(src compareBodySource) comparePart {
	data, size, problem := readCompareBody(src)
	sum := sha256.Sum256(data)
	part := comparePart{size: size, hash: hex.EncodeToString(sum[:])[:12], raw: string(data), normalized: string(data)}
	switch {
	case problem != "":
		part.summary = locales.CompareBodyUnavailable(sizeName(size), part.hash, problem)
	case inspect.BinaryContentType(src.contentType) || !utf8.Valid(data):
		part.summary = locales.CompareBinaryBody(sizeName(size), part.hash)
	case size > maxBodyView || len(data) > maxBodyView:
		part.summary = locales.CompareLargeBody(sizeName(size), part.hash)
	default:
		if decoded, _, ok := inspect.DisplayText(src.contentType, data); ok {
			part.raw, part.normalized = decoded, decoded
		}
		part.normalized, _ = jsonc.NormalizedJSON(part.normalized)
	}
	// Pretty-printing can inflate a body. Keep both diff buffers, and the
	// copies editor.NewBuffer makes on the UI thread, inside the same bound.
	if part.summary == "" && len(part.normalized) > maxBodyView {
		part.summary = locales.CompareLargeBody(sizeName(size), part.hash)
	}
	if part.summary != "" {
		part.raw, part.normalized = part.summary, part.summary
	}
	return part
}

// readCompareBody reuses the display limit: spill files are read once, up to
// the same 8 MiB the reader shows, and an inline head is not copied again
// when its full size is already in memory.
func readCompareBody(src compareBodySource) ([]byte, int, string) {
	if src.file != "" {
		f, err := os.Open(src.file)
		if err != nil {
			return nil, src.size, err.Error()
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxBodyView+1))
		if err != nil {
			return nil, src.size, err.Error()
		}
		size := max(src.size, len(data))
		return data, size, ""
	}
	if src.size > len(src.inline) && src.size <= maxBodyView {
		// A short inline head with a larger recorded size is a partial
		// capture; the reader has the same bytes and says so through size.
		return []byte(src.inline), src.size, ""
	}
	return []byte(src.inline), max(src.size, len(src.inline)), ""
}

func sizeName(size int) string {
	if size == 0 {
		return "0 B"
	}
	return humanBytes(size)
}

// drainCompare publishes a finished pair on the UI thread. A result from an
// older pair is dropped rather than shown over the newer one's frame.
func (a *app) drainCompare() {
	s := &a.compare
	if result, ok := s.take(); ok && s.open && result.generation == s.generation {
		s.sides, s.ready = result.sides, true
		normalized := func(e compareExchange) flow {
			return flow{reqBody: e.reqBody.normalized, resBody: e.resBody.normalized,
				reqHeaders: e.reqHeaders.normalized, resHeaders: e.resHeaders.normalized}
		}
		s.part = firstDifference(normalized(s.sides[0]), normalized(s.sides[1]))
		s.diff, s.diffKey = nil, ""
		a.invalidate()
	}
}

// runCompareActions is the two-command pair on a run-history row. It uses
// the same ids and the same held side as the traffic table's row actions.
func (a *app) runCompareActions(t compareTarget) []action {
	held := a.compare.selected
	return []action{
		do("compare.select", locales.SelectForCompare(), func() { a.selectForCompare(t) }),
		do("compare.with-selected", locales.CompareWithSelected(), func() { a.compareWithSelected(t) }).
			when(held.valid() && !held.same(t), locales.SelectFirstExchangeForCompare()),
	}
}

// clearCompareSelection drops the held side. It is called when a capture is
// deleted or cleared, so Compare with Selected never names a row that is gone.
func (a *app) clearCompareSelection(t compareTarget) {
	if a.compare.selected.same(t) {
		a.compare.selected = compareTarget{}
	}
}

func (s *compareState) exchange(i int) compareExchange {
	if s.swapped {
		i = 1 - i
	}
	return s.sides[i]
}

func (s *compareState) partTexts(e compareExchange) (string, string) {
	switch s.part {
	case comparePartRequestHeaders:
		return e.reqHeaders.raw, e.reqHeaders.normalized
	case comparePartResponseHeaders:
		return e.resHeaders.raw, e.resHeaders.normalized
	case comparePartRequestBody:
		return e.reqBody.raw, e.reqBody.normalized
	default:
		return e.resBody.raw, e.resBody.normalized
	}
}

// compareModal is a read-only, side-by-side view of the two retained
// exchanges. It owns its buffers, so the traffic table's own diffs keep their
// scroll position while this dialog is open.
func (a *app) compareModal() {
	c := ui.Current()
	s := &a.compare
	size := c.Size()
	title := locales.CompareExchanges()
	uikit.Modal(bindField(&s.open), title, func() {
		uikit.DialogColumn(uikit.DialogLarge).Style(style.Height(func() float32 { return min(700, size.Get().Height-80) })).Children(func() {
			uikit.DialogTitle(title)
			// Reading the bodies is a wait; the diff takes the dialog once
			// both sides are here.
			ui.DynamicOn(observeField(&s.ready).Get, func(ready bool) {
				footer := func() {
					uikit.DialogFooter().Children(func() {
						uikit.PrimaryButton(locales.Close()).OnClick(act(func() {
							if s.diff != nil {
								a.diffSplit = s.diff.SplitPercent
							}
							s.open = false
						}))
					})
				}
				if !ready {
					uikit.Hint(locales.CompareReadingBodies()).Style(style.Padding(uikit.SpaceXL))
					footer()
					return
				}
				// The part, the face of the text and the sides decide what
				// the diff shows: another of either makes the view anew.
				key := func() string {
					left, right := s.sides[0], s.sides[1]
					layout := editor.DiffSplit
					if s.diff != nil {
						layout = s.diff.Layout
					}
					return strings.Join([]string{strconv.Itoa(int(s.part)), strconv.FormatBool(s.raw), left.target.label(),
						right.target.label(), strconv.FormatBool(s.swapped), strconv.Itoa(int(layout))}, "|")
				}
				ui.Row().Style(style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.DynamicOn(observeField(&s.part).Get, func(part comparePartKind) {
						uikit.MenuSelect(part.label(), func(m *ui.Menu) {
							for _, part := range comparePartOptions {
								m.Item(part.label()).OnClick(act(func() {
									s.part = part
								}))
							}
						}).Label(locales.CompareContent()).Style(style.Width(165), style.Height(uikit.HeightRow), style.Radius(uikit.RadiusControl))
					})
					ui.DynamicOn(observeField(&s.raw).Get, func(raw bool) {
						label, tip := locales.CompareNormalized(), locales.CompareNormalizedTip()
						if raw {
							label, tip = locales.CompareRaw(), locales.CompareRawTip()
						}
						uikit.Tip(uikit.SecondaryButton(label, formatIcon), tip).OnClick(act(func() { s.raw = !s.raw }))
					})
					swapSidesButton().OnClick(act(func() { s.swapped = !s.swapped }))
					diffLayoutSwitch(&s.diff)
				})
				ui.DynamicOn(derive(key).Get, func(key string) {
					ui.Row().Style(style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceL)).Children(func() {
						for i := range 2 {
							e := s.exchange(i)
							side := locales.LeftSide()
							if i == 1 {
								side = locales.RightSide()
							}
							address := compareAddress(e.url, s.exchange(1-i).url)
							uikit.Tip(uikit.Caption(locales.CompareExchangeLine(side, e.label, e.method, address,
								strconv.Itoa(e.status))).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(0)), e.url)
						}
					})
					left, right := s.exchange(0), s.exchange(1)
					oldRaw, oldNormalized := s.partTexts(left)
					newRaw, newNormalized := s.partTexts(right)
					oldText, newText := oldNormalized, newNormalized
					if s.raw {
						oldText, newText = oldRaw, newRaw
					}
					if oldText == newText {
						uikit.BodyStrong(locales.CompareIdentical()).Style(style.Padding(0, uikit.SpaceL))
					}
					layout := editor.DiffSplit
					percent := a.diffSplit
					if s.diff != nil {
						layout, percent = s.diff.Layout, s.diff.SplitPercent
					}
					s.diff = &editor.DiffState{Old: editor.NewBuffer(oldText), New: editor.NewBuffer(newText),
						Layout: layout, SplitPercent: percent, Wrap: true}
					s.diffKey = key
					s.diff.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
					s.diff.Theme = uikit.EditorThemeFor(false)
					uikit.DiffView(s.diff).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
					uikit.Meta(locales.CompareReadOnlyNote()).Style(style.Padding(0, uikit.SpaceL))
					footer()
				})
			})
		})
	})
}

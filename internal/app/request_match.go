package app

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// requestMatchState belongs to the capture header, not to its editable draft.
type requestMatchState struct {
	open   bool
	forID  int
	shown  bool // the Saved row is drawn this frame
	anchor ui.Handle
	gap    float32
}

// matchingRequests only reads saved templates and ordinary variable scopes.
// In particular it must not prepare/send requests, run scripts or open the vault.
func (a *app) matchingRequests(f flow) []savedRequest {
	return a.matchingRequestsWithVars(f, a.activeVars())
}

func (a *app) matchingRequestsWithVars(f flow, environment map[string]string) []savedRequest {
	if f.kind != "" || f.method == "CONNECT" {
		return nil
	}
	target, err := url.Parse(cmp.Or(f.url, f.scheme+"://"+f.host+cmp.Or(f.path, "/")))
	if err != nil || target.Hostname() == "" {
		return nil
	}
	var matches []savedRequest
	for _, r := range a.requests {
		vars := a.inheritance(r.Collection).Values(environment)
		method := strings.ToUpper(strings.TrimSpace(cmp.Or(request.ExpandVars(r.Method, vars), "GET")))
		if method != f.method {
			continue
		}
		template, path := matchTemplateURL(r.URL, vars)
		if template == nil || !strings.EqualFold(template.Scheme, target.Scheme) ||
			!strings.EqualFold(template.Hostname(), target.Hostname()) || matchPort(template) != matchPort(target) {
			continue
		}
		if matchPath(path, target.EscapedPath()) {
			matches = append(matches, r)
		}
	}
	return matches
}

// Resolve the origin (including a leading {{baseURL}} with a path prefix),
// but retain full path-segment parameters even if the environment defines id.
// Unknown origin variables are never host wildcards. Query and fragment do not
// participate; embedded path variables expand literally, not as partial globs.
func matchTemplateURL(raw string, vars map[string]string) (*url.URL, string) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{{") {
		if end := strings.Index(raw, "}}"); end >= 0 {
			prefix := raw[:end+2]
			raw = request.ExpandVars(prefix, vars) + raw[end+2:]
		}
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return nil, ""
	}
	authority, path := rest, ""
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority, path = rest[:i], rest[i:]
	}
	origin := request.ExpandVars(scheme+"://"+authority, vars)
	if strings.ContainsAny(origin, "{}") {
		return nil, ""
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return nil, ""
	}
	path, _, _ = strings.Cut(path, "?")
	path, _, _ = strings.Cut(path, "#")
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if !matchParameter(part) {
			parts[i] = request.ExpandVars(part, vars)
		}
	}
	return u, strings.Join(parts, "/")
}

func matchPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func matchParameter(segment string) bool {
	name := ""
	switch {
	case strings.HasPrefix(segment, "{{") && strings.HasSuffix(segment, "}}"):
		name = strings.TrimSpace(segment[2 : len(segment)-2])
	case strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}"):
		name = segment[1 : len(segment)-1]
	case strings.HasPrefix(segment, ":"):
		name = segment[1:]
	}
	return name != "" && strings.IndexFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.'
	}) < 0
}

func matchPath(template, actual string) bool {
	want, got := strings.Split(cmp.Or(template, "/"), "/"), strings.Split(cmp.Or(actual, "/"), "/")
	if len(want) != len(got) {
		return false
	}
	for i, part := range want {
		// Split before unescaping: an encoded slash is data in one segment,
		// never permission for a parameter to span multiple segments.
		parameter := matchParameter(part)
		part, err := url.PathUnescape(part)
		value, valueErr := url.PathUnescape(got[i])
		if err != nil || valueErr != nil || (parameter && value == "") || (!parameter && part != value) {
			return false
		}
	}
	return true
}

// capturedRequestLink draws the saved request a capture matched as a link of
// its own under the source. The capture's title stays the capture: a saved
// request answers what this traffic was, not where it came from.
func (a *app) capturedRequestLink(t *ui.Theme, f flow, d *requestDocument) bool {
	c := ui.Current()
	if a.matchUI.forID != f.id {
		a.matchUI = requestMatchState{forID: f.id}
	}
	matches := a.matchingRequests(f)
	if len(matches) == 0 {
		a.matchUI.open, a.matchUI.shown = false, false
		return false
	}
	a.matchUI.shown = true
	label := locales.SavedRequest(matches[0].Name)
	if len(matches) > 1 {
		label = locales.SavedRequestMatches(len(matches))
	}
	card := savedRequestCard(f, matches)
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	ui.Row().Style(s.Height(uikit.HeightRowAction), s.Width(s.Fill), s.Justify(s.Start), s.Padding(0, t.Space(uikit.SpaceL))).Bind(&a.capturedRowHandlesFor(d).savedRow).Children(func() {
		// The link is its own control: the card is the one hover surface, so
		// no plain tip repeats the label. A long saved name gives up its room
		// and ends in an ellipsis inside the row rather than running past the
		// pane, and the arrow keeps its 12 points.

		// Bare: a link has no chip face; its text is the control, and the card is its only tip.
		link := ui.ButtonBase().Label(label)
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		link.Height(uikit.HeightRowAction).Padding(0, 0).Gap(t.Space(uikit.SpaceXS)).
			Radius(uikit.RadiusInner).AlignItems(s.Center).Shrink(1).MinWidth(0)
		link.Children(func() {
			uikit.Small(label).TextColor(t.Accent).SingleLine().Shrink(1).MinWidth(0)
			// TODO(mygo 1.0): .TextColor(t.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(lucide.ArrowUpRight()).Size(12, 12).Style(s.TextColor(t.Accent), s.NoShrink(true))
		})
		anchor := uikit.CardTip(link, card)
		anchor.Bind(&a.matchUI.anchor)
		if len(matches) == 1 {
			if anchor.Clicked() {
				a.openSaved(matches[0].key())
			}
			return
		}
		anchor.OnClick(func() {
			a.matchUI.open = !a.matchUI.open
			a.matchUI.gap = t.Space(uikit.SpaceXS)
			// If MyGo must flip below the header, leave the existing URL/Send
			// row exposed. Read committed geometry in the action, not an element
			// from the previous build. The same gap is harmless above the header.
			if d := a.requestDocument; d != nil {
				bar := d.urlInput.Bounds()
				link := a.matchUI.anchor.Bounds()
				if bar.H > 0 && link.H > 0 {
					a.matchUI.gap = max(a.matchUI.gap, bar.Y+bar.H-link.Y-link.H+t.Space(uikit.SpaceL))
				}
			}
		})
		// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.matchUI.open in a *ui.Signal and pass it
		ui.PopoverBase(anchor, &a.matchUI.open, func(panel ui.Element) {
			// Above, left-aligned: the URL and Send controls below remain visible.
			// MyGo flips only when there is insufficient room above the anchor.
			// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
			width, height := c.Size()
			uikit.PopoverPanel(panel).AttachTo(anchor, s.AnchorTopLeft, s.AnchorBottomLeft).
				Margin(0, 0, a.matchUI.gap, 0).Padding(t.Space(uikit.SpaceL)).Width(min(400, width-32)).MaxHeight(height - 32).Gap(t.Space(uikit.SpaceM))
			uikit.Meta(locales.MatchesMethodFullPathSegments())
			// TODO(mygo 1.0): .MaxHeight(min(280, height-120)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.MaxHeight(min(280, height-120)), s.MinHeight(0)).Children(func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Gap(t.Space(uikit.SpaceL))).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, r := range matches {
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Key(r.key()).Style(s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							uikit.Body(r.Name)
							uikit.Tip(uikit.Meta(locales.CollectionPath(cmp.Or(r.Collection, locales.Unfiled()))).SingleLine(), r.Collection)
							uikit.Tip(uikit.Mono(cmp.Or(r.Method, "GET")+" "+r.URL).SingleLine(), r.URL)
							// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Wrap(true)).Children(func() {
								uikit.SecondaryButton(locales.OpenRequest()).Label(locales.OpenRequestNamed(r.Name)).OnClick(func() {
									a.matchUI.open = false
									a.openSaved(r.key())
								})
								uikit.SecondaryButton(locales.SaveResponseAsExample()).Label(locales.SaveResponseAsExampleNamed(r.Name)).
									Disabled(f.status == 0 || f.resError != "").OnClick(func() {
									if a.saveCapturedExample(f, r.key()) {
										a.matchUI.open = false
									}
								})
							})
						})
					}
				})
			})
		})
	})
	return true
}

// savedRequestCard is the hover card of the Saved link. One match is the
// saved request's name, its collection and its method, URL, and the capture's
// URL; several are one block each, apart by hairlines. A request's name is a
// title, never a row key: a key is one line in a fixed column.
func savedRequestCard(f flow, matches []savedRequest) uikit.HoverCard {
	collection := func(m savedRequest) string { return cmp.Or(m.Collection, locales.Unfiled()) }
	rows := func(m savedRequest) []uikit.HoverCardRow {
		return []uikit.HoverCardRow{
			{Key: locales.Method(), Value: strings.ToUpper(cmp.Or(m.Method, "GET"))},
			{Key: locales.Url(), Value: m.URL},
		}
	}
	if len(matches) == 1 {
		m := matches[0]
		return uikit.NewHoverCard(m.Name, collection(m), append(rows(m),
			uikit.HoverCardRow{Key: locales.Captured(), Value: f.url}))
	}
	card := uikit.HoverCard{}
	for _, m := range matches[:min(len(matches), 3)] {
		card.Blocks = append(card.Blocks, uikit.HoverCardBlock{Title: m.Name, Meta: collection(m), Rows: rows(m)})
	}
	return card
}

// saveCapturedExample never edits/sends the captured draft. It attaches the
// captured response to the saved template, keeping expanded capture secrets out
// of Example.Request, and uses the same body rules and guarded write as Save.
func (a *app) saveCapturedExample(f flow, key string) bool {
	if f.status == 0 {
		a.warn(locales.NoCapturedResponseToSave())
		return false
	}
	// Recheck against the current environment and library at action time.
	if !slices.ContainsFunc(a.matchingRequests(f), func(r savedRequest) bool { return r.key() == key }) {
		a.warn(locales.ThisRequestNoLongerMatches())
		return false
	}
	i := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.key() == key })
	r := a.requests[i]
	header := f.respHeader
	if header == nil {
		header = request.ParseHeaderBlock(f.resHeaders)
	}
	example, err := newExample(r, &capture.Flow{
		Status: f.status, ResponseHeader: header, ResponseBody: f.resBody,
		ResponseBodySize: f.resSize, ResponseBodyFile: f.resFile, ResponseBodyError: f.resError,
	}, r.Examples)
	if err != nil {
		a.fail(locales.SaveResponseAsExample(), err)
		return false
	}
	r.Examples = append(slices.Clone(r.Examples), example)
	list := slices.Clone(a.requests)
	list[i] = r
	if err := a.persistRequests(list); err != nil {
		a.fail(locales.SaveResponseAsExample(), err)
		return false
	}
	// Keep open editors in step without saving or overwriting unrelated edits.
	for _, d := range a.documents {
		if d.savedKey == key {
			d.examples = append(slices.Clone(d.examples), example)
			d.baseline.Examples = slices.Clone(r.Examples)
			d.exampleEditor = nil
		}
	}
	a.done(locales.SavedExample(example.Name))
	return true
}

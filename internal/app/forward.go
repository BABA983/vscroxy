package app

import (
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/rules"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// forwardEdit sends a captured request's address, or a folder around it, to
// another server: a Map Remote rule made from the capture.
type forwardEdit struct {
	open     bool
	tunnel   bool // the capture is a tunnel, whose requests are not visible
	source   flow
	scope    string // one of forwardScopes
	to       string // as typed: a port, a host or a URL
	keepHost bool
}

// forwardScopes are the parts of the site at u that can be forwarded, the
// whole host first and the one address last. Folders end in a slash.
func forwardScopes(u *url.URL) []string {
	path := "/" + strings.TrimPrefix(u.EscapedPath(), "/")
	var scopes []string
	for i, c := range path {
		if c == '/' {
			scopes = append(scopes, path[:i+1])
		}
	}
	if !strings.HasSuffix(path, "/") {
		scopes = append(scopes, path)
	}
	return scopes
}

// likelyScope is the part of the site at u that a target typed as to stands
// for: the folder with the target's own path, so that service/ goes to
// service/, or else the folder the address is in.
func likelyScope(u *url.URL, to string) string {
	scopes := forwardScopes(u)
	folders := slices.DeleteFunc(slices.Clone(scopes), func(scope string) bool { return !strings.HasSuffix(scope, "/") })
	if target, err := forwardTarget(to); err == nil {
		if path := strings.Trim(target.EscapedPath(), "/"); path != "" {
			for _, folder := range slices.Backward(folders) {
				if strings.HasSuffix(folder, "/"+path+"/") {
					return folder
				}
			}
		}
	}
	return folders[len(folders)-1]
}

// forwardTarget reads what a person types for a server: 3000, 3000/api,
// localhost:3000/api or a URL.
func forwardTarget(text string) (*url.URL, error) {
	text = strings.TrimSpace(text)
	if port, _, _ := strings.Cut(text, "/"); port != "" && strings.Trim(port, "0123456789") == "" {
		text = "localhost:" + text
	}
	if !strings.Contains(text, "://") {
		scheme := "https://"
		if u, err := url.Parse("http://" + text); err == nil {
			if host := u.Hostname(); host == "localhost" || strings.HasSuffix(host, ".localhost") || net.ParseIP(host) != nil {
				scheme = "http://"
			}
		}
		text = scheme + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New(locales.ForwardInvalid())
	}
	return u, nil
}

// shortTarget is a server's address as a person would type it.
func shortTarget(target string) string {
	if _, rest, ok := strings.Cut(target, "://"); ok {
		if u, err := forwardTarget(rest); err == nil && u.String() == target {
			return rest
		}
	}
	return target
}

// rule is the rule the dialog stands for, and the first captured address as
// it will be sent.
func (e *forwardEdit) rule() (r capture.Rule, sent string, err error) {
	from, err := url.Parse(e.source.url)
	if err != nil {
		return r, "", err
	}
	to, err := forwardTarget(e.to)
	if err != nil {
		return r, "", err
	}
	r = capture.Rule{Type: capture.RuleMapRemote, Target: to.Scheme + "://" + to.Host, KeepHost: e.keepHost, MatchMode: rules.URLWildcard, Match: from.Host + e.scope + "*"}
	if !strings.HasSuffix(e.scope, "/") {
		r.MatchMode, r.Match = rules.URLRegex, capture.CapturedPattern(e.source.url)
	}
	// A path stands in for the chosen folder; without one the path is kept.
	if path := to.EscapedPath(); path != "" {
		if strings.HasSuffix(e.scope, "/") {
			path = strings.TrimSuffix(path, "/") + "/"
		}
		r.PathFrom, r.PathTo = e.scope, path
	}
	u, err := r.RemoteURL(from)
	if err != nil {
		return r, "", err
	}
	if strings.HasSuffix(e.scope, "/") {
		u.RawQuery = ""
	}
	return r, u.String(), nil
}

// winningRule is the rule that answers or redirects a request like f's to
// address, or -1.
func (a *app) winningRule(f flow, address string) int {
	u, err := url.Parse(address)
	if err != nil {
		return -1
	}
	req := rules.Request{URL: address, Method: f.method, Host: u.Hostname(), App: f.process, Header: f.reqHeader}
	for _, p := range capture.PreviewRules(a.rules, req, false) {
		if p.Step > 0 && slices.Contains([]capture.RuleType{capture.RuleMapRemote, capture.RuleMapLocal, capture.RuleBlock, capture.RuleCodeMock}, a.rules[p.Index].Type) {
			return p.Index
		}
	}
	return -1
}

// forwardedBy is the rule that forwards requests like f, or -1.
func (a *app) forwardedBy(f flow) int {
	if i := a.winningRule(f, f.url); i >= 0 && a.rules[i].Type == capture.RuleMapRemote {
		return i
	}
	return -1
}

func (a *app) openForward(f flow) {
	if f.method == "CONNECT" {
		a.forward = forwardEdit{tunnel: true, source: f}
		return
	}
	u, err := url.Parse(f.url)
	if err != nil {
		return
	}
	scopes := forwardScopes(u)
	e := forwardEdit{open: true, source: f, scope: likelyScope(u, ""), keepHost: true}
	// Start from the rule that forwards the request, or one that did.
	saved := a.rules
	if i := a.forwardedBy(f); i >= 0 {
		saved = a.rules[i : i+1]
	}
	for _, r := range saved {
		if r.Type != capture.RuleMapRemote || r.MatchMode == "" {
			continue
		}
		for _, scope := range scopes {
			if made, _, err := (&forwardEdit{source: f, scope: scope, to: "1"}).rule(); err == nil && made.MatchMode == r.MatchMode && made.Match == r.Match {
				e.scope, e.to, e.keepHost = scope, strings.TrimPrefix(r.Target+r.PathTo, "http://"), r.KeepHost
			}
		}
	}
	a.forward = e
}

// saveForward replaces the rule that already forwards the same addresses, or
// puts a new one ahead of the first rule that would take all of them. A new
// one joins the scenario that is on, as does one for addresses that the
// scenario takes from a rule outside it.
func (a *app) saveForward() error {
	e := &a.forward
	r, _, err := e.rule()
	if err != nil {
		return err
	}
	next := slices.Clone(a.rules)
	r.Scenario = capture.ActiveScenario(a.rules)
	r.ScenarioActive = r.Scenario != ""
	probe := e.source.url
	if u, err := url.Parse(probe); err == nil && strings.HasSuffix(e.scope, "/") {
		// No narrower rule names this address, so one that takes it is wider.
		probe = u.Scheme + "://" + u.Host + e.scope + "any-address"
	}
	at := a.winningRule(e.source, probe)
	same := func(o capture.Rule) bool {
		return o.Type == r.Type && o.MatchMode == r.MatchMode && o.Match == r.Match && o.Method == "" && len(o.Apps) == 0 && len(o.When) == 0 && o.Operation == ""
	}
	i := slices.IndexFunc(next, func(o capture.Rule) bool { return o.Scenario == r.Scenario && same(o) })
	if i < 0 && at >= 0 && same(next[at]) {
		i = at
	}
	if i >= 0 {
		r.Name, r.Color, r.Scenario, r.ScenarioActive = next[i].Name, next[i].Color, next[i].Scenario, next[i].ScenarioActive
		next[i] = r
	} else {
		if at < 0 {
			at = len(next)
		}
		next = slices.Insert(next, at, r)
	}
	if err := capture.ValidateRules(next); err != nil {
		return err
	}
	if !a.applyRuleChanges(next) {
		return errors.New(a.ruleUI.problem)
	}
	e.open = false
	return nil
}

func (a *app) stopForward(f flow) {
	if i := a.forwardedBy(f); i >= 0 {
		a.switchRule(i, false)
	}
}

func (a *app) forwardModal() {
	open := bindField(&a.forward.open)
	uikit.Modal(open, locales.ForwardTitle(), func() {
		e := &a.forward
		u, err := url.Parse(e.source.url)
		if err != nil {
			return
		}
		scope, to, keepHost := bindField(&e.scope), bindField(&e.to), bindField(&e.keepHost)
		problem := ui.NewSignal("")
		// The folder follows what is typed until a person picks one.
		ui.Watch(to.Get, func(now, before string) {
			if scope.Peek() == likelyScope(u, before) {
				scope.Set(likelyScope(u, now))
			}
		})
		sent := ui.NewMemo(func() string {
			draft := forwardEdit{source: e.source, scope: scope.Get(), to: to.Get()}
			_, sent, err := draft.rule()
			if err != nil {
				return ""
			}
			return sent
		})
		save := act(func() {
			problem.Set("")
			if err := a.saveForward(); err != nil {
				problem.Set(err.Error())
			}
		})
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ForwardTitle())
			uikit.FormRow(locales.ForwardScope(), "", "", func() {
				uikit.SelectLabels(scope, forwardScopes(u), func(scope string) string {
					if strings.HasSuffix(scope, "/") {
						return u.Host + scope + "*"
					}
					return u.Host + u.RequestURI()
				}).Label(locales.ForwardScope()).Style(style.Width(style.Fill))
			})
			uikit.FormRow(locales.ForwardTo(), "", problem.Get, func() {
				in := uikit.Input(to)
				in.Label(locales.ForwardTo()).Placeholder(locales.ForwardHint()).Style(style.Width(style.Fill), style.Font(uikit.FontMono))
				in.OnSubmit(save)
				in.AutoFocus()
			})
			ui.Show(func() bool { return sent.Get() != "" }, func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(uikit.SpaceXS)).Children(func() {
					uikit.Meta(func() string {
						if strings.HasSuffix(scope.Get(), "/") {
							return u.Host + u.EscapedPath()
						}
						return u.Host + u.RequestURI()
					}).Style(style.Font(uikit.FontMono), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle()
					uikit.Meta(func() string { return "→ " + sent.Get() }).Style(style.Font(uikit.FontMono), style.TextColor(uikit.P.DiffAdded), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle()
				})
			})
			uikit.Tip(uikit.Checkbox(keepHost, locales.KeepOriginalHostHeader()), locales.ForwardKeepHostTip())
			uikit.DialogFooter().Children(func() {
				ui.Spacer()
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.SaveRule(), saveIcon).Disabled(func() bool { return sent.Get() == "" }).OnClick(save)
			})
		})
	})
}

// forwardTunnelModal says why a tunnel cannot be forwarded yet, and decrypts
// its host: only then do its requests show, each with a path to forward.
func (a *app) forwardTunnelModal() {
	open := bindField(&a.forward.tunnel)
	uikit.Modal(open, locales.ForwardTitle(), func() {
		host := decryptHostName(a.forward.source.host)
		decrypted := a.inspectionConfig().Decrypts(host)
		text, label, run := locales.ForwardEncrypted(host), locales.DecryptHost(host), func() { a.decryptHost(host) }
		icon := unlockIcon
		if decrypted {
			text, label, run = locales.ForwardDecrypted(host), locales.DropOpenConnections(), a.dropConnections
			icon = disconnectIcon
		}
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ForwardTitle())
			uikit.Body(text)
			uikit.Hint(locales.ForwardCertificate())
			uikit.DialogFooter().Children(func() {
				ui.Spacer()
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(label, icon).OnClick(act(func() {
					open.Set(false)
					run()
				}))
			})
		})
	})
}

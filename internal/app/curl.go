package app

import (
	"cmp"
	"encoding/base64"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/http/httpguts"
)

// curlSkip removes wire framing and hop-by-hop headers. Host is retained:
// virtual hosts need not match the URL's authority.
var curlSkip = map[string]bool{
	"connection":          true,
	"proxy-connection":    true,
	"content-length":      true,
	"transfer-encoding":   true,
	"keep-alive":          true,
	"te":                  true,
	"trailer":             true,
	"upgrade":             true,
	"proxy-authorization": true,
}

// curlCommandFor writes the flow's request as a curl command line, the way it
// would be run from a terminal. CMD uses curl.exe, never PowerShell's historical curl alias. Its command
// line and encoding limits are stricter than Bash's; refuse lossy output.
func curlCommandFor(f flow, cmd bool) (string, error) {
	return curlCommandWith(f, nil, cmd)
}

// curlCommandForSettings writes an authored request as curl, including its
// transfer settings; nil settings keep the captured exchange's plain command.
func curlCommandForSettings(f flow, settings request.Settings, cmd bool) (string, error) {
	return curlCommandWith(f, &settings, cmd)
}

func curlCommandWith(f flow, settings *request.Settings, cmd bool) (string, error) {
	body := ""
	var err error
	if f.bodyFile == "" && len(f.form) == 0 {
		if body, err = copyRequestBody(f); err != nil {
			return "", err
		}
	}
	headers := http.Header{}
	for key, values := range f.reqHeader {
		if !httpguts.ValidHeaderFieldName(key) {
			return "", errors.New(locales.ProblemCurlHeaderName(key))
		}
		for _, value := range values {
			if !httpguts.ValidHeaderFieldValue(value) {
				return "", errors.New(locales.ProblemCurlHeaderValue(key))
			}
			headers.Add(key, value)
		}
	}
	skip := maps.Clone(curlSkip)
	for _, value := range headers.Values("Connection") {
		for token := range strings.SplitSeq(value, ",") {
			skip[strings.ToLower(strings.TrimSpace(token))] = true
		}
	}
	// Capture stores decoded bodies but original wire headers. Drafts (id 0)
	// already contain the bytes their author intends to send.
	if f.id != 0 && headers.Get("Content-Encoding") != "" {
		for _, name := range []string{"content-encoding", "content-md5", "digest"} {
			skip[name] = true
		}
	}
	// Encode control bytes as well: terminals can translate literal CRs and
	// interpret escape sequences when a command is pasted, even inside quotes.
	stdinBody := f.bodyFile == "" && len(f.form) == 0 && (len(body)+3*strings.Count(body, "'")+2 > 32<<10 || !utf8.ValidString(body) || strings.IndexFunc(body, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	}) >= 0)
	quote := shellQuote
	if cmd {
		if stdinBody {
			return "", errors.New(locales.ProblemCurlCMDBody())
		}
		quote = cmdQuote
	}
	var b strings.Builder
	heredoc := strings.ToUpper(brand.Name) + "_BODY"
	if stdinBody {
		b.WriteString("base64 -d <<'" + heredoc + "' | ")
	}
	if cmd {
		b.WriteString("curl.exe -q --path-as-is")
	} else {
		b.WriteString("curl -q --path-as-is")
	}
	if strings.ContainsAny(f.url, "{}[]") {
		b.WriteString(" --globoff")
	}
	if settings != nil {
		// Only values the author set: cURL's own defaults fill the rest.
		if settings.FollowRedirects != nil && !*settings.FollowRedirects {
			// Manual: cURL stops at the first response without -L.
		} else if settings.FollowRedirects != nil || settings.MaxRedirects != nil || settings.RedirectMode == capture.RedirectCurl {
			b.WriteString(" -L")
		}
		if settings.MaxRedirects != nil && settings.Follows() {
			b.WriteString(" --max-redirs " + strconv.Itoa(*settings.MaxRedirects))
		}
		if settings.VerifyTLS != nil && !*settings.VerifyTLS {
			b.WriteString(" -k")
		}
		if settings.TimeoutSeconds != nil && *settings.TimeoutSeconds > 0 {
			b.WriteString(" --max-time " + strconv.Itoa(*settings.TimeoutSeconds))
		}
	}
	method := cmp.Or(strings.TrimSpace(f.method), "GET")
	hasBody := body != "" || f.bodyFile != "" || len(f.form) > 0 || method != "HEAD" && headers.Get("Content-Length") != ""
	if !httpguts.ValidHeaderFieldName(method) {
		return "", errors.New(locales.ProblemCurlMethod())
	}
	if method == "HEAD" {
		if body != "" {
			return "", errors.New(locales.ProblemCurlHead())
		}
		b.WriteString(" --head")
	} else if method != "GET" || hasBody {
		b.WriteString(" -X " + quote(method))
	}
	for _, key := range slices.Sorted(maps.Keys(headers)) {
		if skip[strings.ToLower(key)] {
			continue
		}
		for _, value := range headers[key] {
			if len(f.form) > 0 && strings.EqualFold(key, "Content-Type") {
				if value = request.CurlFormContentType(value); value == "" {
					continue
				}
			}
			line := key + ": " + value
			if value == "" {
				line = key + ";"
			}
			if len(line) > 32<<10 {
				return "", errors.New(locales.ProblemCurlHeaderSize())
			}
			b.WriteString(" -H " + quote(line))
		}
	}
	if headers.Get("Accept-Encoding") != "" && !skip["accept-encoding"] {
		b.WriteString(" --compressed")
	}
	for _, name := range []string{"Accept", "User-Agent", "Content-Type"} {
		if len(f.form) > 0 && name == "Content-Type" {
			continue
		}
		if len(headers.Values(name)) == 0 || skip[strings.ToLower(name)] {
			b.WriteString(" -H " + quote(name+":"))
		}
	}
	switch {
	case len(f.form) > 0:
		for _, arg := range request.CurlFormArguments(f.form) {
			b.WriteString(" " + arg.Flag + " " + quote(arg.Value))
		}
	case hasBody && f.bodyFile != "":
		b.WriteString(" --data-binary " + quote("@"+f.bodyFile))
	case hasBody && stdinBody:
		b.WriteString(" --data-binary @-")
	case hasBody:
		b.WriteString(" --data-raw " + quote(body))
	}
	if len(f.url) > 32<<10 || b.Len() > 128<<10 {
		return "", errors.New(locales.ProblemCurlArguments())
	}
	b.WriteString(" --url " + quote(f.url))
	if stdinBody {
		encoded := base64.StdEncoding.EncodeToString([]byte(body))
		for len(encoded) > 0 {
			n := min(len(encoded), 76)
			b.WriteString("\n" + encoded[:n])
			encoded = encoded[n:]
		}
		b.WriteString("\n" + heredoc + "\n")
	}
	if b.Len() > 16<<20 {
		return "", errors.New(locales.ProblemCurlSize())
	}
	if !utf8.ValidString(b.String()) || strings.ContainsRune(b.String(), 0) {
		return "", errors.New(locales.ProblemCurlText())
	}
	if cmd {
		// ! is expanded even inside quotes with delayed expansion enabled;
		// non-ASCII command text depends on the console's active code page.
		if len(b.String()) > 8000 || strings.ContainsFunc(b.String(), func(r rune) bool { return r > 126 || r == '!' || r < 32 && r != '\n' }) {
			return "", errors.New(locales.ProblemCurlCMDText())
		}
	}
	return b.String(), nil
}

// All request-copy formats use retained full bodies, never display previews.
func copyRequestBody(f flow) (string, error) {
	if f.kind == "connect" || f.kind == "ws" || len(f.reqTrailer) > 0 {
		return "", errors.New(locales.ProblemCurlKind())
	}
	if f.reqError != "" {
		return "", errors.New(locales.ProblemRequestBodyIncomplete())
	}
	if f.reqSize > 16<<20 {
		return "", errors.New(locales.ProblemRequestCopySize())
	}
	body := f.reqBody
	if f.reqFile != "" {
		file, err := os.Open(f.reqFile)
		if err != nil {
			return "", errors.New(locales.ProblemRequestBodyMissing())
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 16<<20+1))
		if err != nil {
			return "", errors.New(locales.ProblemRequestBodyRead())
		}
		body = string(data)
	}
	if len(body) > 16<<20 {
		return "", errors.New(locales.ProblemRequestCopySize())
	}
	if f.reqSize > len(body) {
		return "", errors.New(locales.ProblemRequestBodyTruncated())
	}
	return body, nil
}

// Adapted from Chromium DevTools generateCurlCommand's escapeStringWin.
// Quotes survive both cmd.exe and the Windows C runtime argument parser.
// See THIRD_PARTY_NOTICES.md. Intended for interactive CMD, not .bat files.
func cmdQuote(s string) string {
	var b strings.Builder
	b.WriteString(`^"`)
	s = strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`)
	for i, r := range s {
		switch {
		case r == '\n':
			b.WriteString("^\n\n")
		case r == '%':
			b.WriteString("^%")
			if i+1 < len(s) && (s[i+1] >= 'a' && s[i+1] <= 'z' || s[i+1] >= 'A' && s[i+1] <= 'Z' || s[i+1] >= '0' && s[i+1] <= '9' || s[i+1] == '_') {
				b.WriteByte('^')
			}
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(" _-:=+~'/.,?;*", r):
			b.WriteRune(r)
		default:
			b.WriteByte('^')
			b.WriteRune(r)
		}
	}
	b.WriteString(`^"`)
	return b.String()
}

// shellQuote quotes s for a POSIX shell, so a body with quotes survives.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// parseCurlImport reads one request from a Bash/POSIX curl command, Chrome's
// Copy as cURL (cmd) output, or Chrome's Copy as PowerShell output. It also
// returns what the command held but the request cannot: a cookie's
// domain/path, for example.
func parseCurlImport(source string) (savedRequest, []string, error) {
	r, warnings, err := imports.ParseCurl(source)
	return savedRequest{Request: r}, warnings, err
}

func (a *app) openCurlImport() {
	a.openImportSource(importCommands)
}

func (a *app) curlImportPanel(d *importDrafts) {
	problem := ui.NewSignal("")
	uikit.PaneScroll().Style(style.MinHeight(0), style.Grow(1), style.Shrink(1), style.Gap(uikit.SpaceM)).Children(func() {
		uikit.Hint(locales.PasteOneCurlCommandBash())
		uikit.FormRow(locales.CurlCommand(), "", problem.Get, func() {
			uikit.TextArea(d.curl, locales.CurlCommand()).Placeholder("curl 'https://api.example.com/projects'").
				OnChange(func() { problem.Set("") }).
				Style(style.Height(4*uikit.HeightRow), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl)).
				AutoFocus()
		})
	})
	ui.DynamicOn(d.curl.Get, func(source string) {
		requests, warnings, err := imports.ParseCurlCommands(source)
		if d.selectionSource != source {
			d.selectionSource = source
			d.selected = make([]*ui.Signal[bool], len(requests))
			for i := range d.selected {
				d.selected[i] = ui.NewSignal(true)
			}
		}
		selected := d.selected
		count := func() int {
			n := 0
			for _, s := range selected {
				if s.Get() {
					n++
				}
			}
			return n
		}
		if len(requests) > 0 {
			ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceS)).Children(func() {
				uikit.BodyStrong(func() string { return locales.RequestsSelected(count()) })
				ui.Spacer()
				if len(requests) > 1 {
					for i, label := range []string{locales.PasteSelectAll(), locales.ClearSelection()} {
						icon := []*ui.SVG{selectAllIcon, clearSelectionIcon}[i]
						uikit.SecondaryButton(label, icon).OnClick(func() {
							for _, s := range selected {
								s.Set(i == 0)
							}
						})
					}
				}
			})
			ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.MaxHeight(5*uikit.HeightRow), style.Shrink(1)).Children(func() {
				for _, w := range warnings {
					uikit.Small(w).Style(style.TextColor(style.Palette.Warning))
				}
				uikit.DataListIndexed(len(requests), func(i int) { pasteRequestRow(requests[i], selected[i]) }).Style(style.Width(style.Fill))
			})
		}
		uikit.DialogFooter().Children(func() {
			uikit.SecondaryButton(locales.Cancel()).OnClick(func() { d.open.Set(false) })
			uikit.PrimaryButton(locales.ImportRequest(), importIcon).
				Disabled(func() bool { return strings.TrimSpace(source) == "" || err == nil && count() == 0 }).
				OnClick(act(func() {
					if err != nil {
						problem.Set(strings.Join(append([]string{err.Error()}, warnings...), "; "))
						return
					}
					for i, r := range requests {
						if !selected[i].Peek() {
							continue
						}
						if len(requests) > 1 {
							if u, err := url.Parse(r.URL); err == nil {
								r.Name = cmp.Or(u.EscapedPath(), u.Hostname(), r.Name)
							}
						}
						a.addDocument(savedRequest{Request: r}, "")
					}
					d.open.Set(false)
					if count() == 1 && len(warnings) == 0 {
						a.done(locales.ImportedCurlAsAnUnsent())
						return
					}
					a.reportImport(locales.ImportedCurlRequests(count()), warnings)
				}))
		})
	})
}

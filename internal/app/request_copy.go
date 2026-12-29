package app

import (
	"context"
	"encoding/json/jsontext"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// secretHeaders are the headers whose values do not belong in a clipboard
// history, and the schemes whose text carries a credential.
var secretHeaders = []string{"authorization:", "proxy-authorization:", "cookie:", "set-cookie:", "x-api-key:", "x-auth-token:", "api-key:"}

// looksSecret reports whether copied text carries a credential.
func looksSecret(text string) bool {
	lower := strings.ToLower(text)
	for _, header := range secretHeaders {
		if strings.Contains(lower, header) {
			return true
		}
	}
	for _, marker := range []string{"-----begin private key-----", "access_token", "refresh_token", "client_secret", "\"token\":"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// Stable command IDs also feed the native menu and command palette.
type requestCopyFormat struct{ id, name, format string }

func (f requestCopyFormat) label() string {
	if f.id == "flow.copy-fetch" {
		return locales.FetchBrowser()
	}
	return f.name
}

var requestCopyFormats = []requestCopyFormat{
	{"flow.copy-curl", "cURL", "cURL"},
	{"flow.copy-curl-cmd", "cURL (CMD)", "cURL (CMD)"},
	{"flow.copy-powershell", "PowerShell", "PowerShell"},
	{"flow.copy-fetch", "", "JavaScript (fetch)"},
	{"flow.copy-node-fetch", "fetch (Node.js)", "Node.js (fetch)"},
	{"flow.copy-swift", "Swift", "Swift (URLSession)"},
	{"flow.copy-kotlin", "Kotlin", "Kotlin (OkHttp)"},
	{"flow.copy-java", "Java", "Java (java.net.http)"},
	{"flow.copy-csharp", "C#", "C# (HttpClient)"},
	{"flow.copy-php", "PHP", "PHP (cURL)"},
	{"flow.copy-ruby", "Ruby", "Ruby (Net::HTTP)"},
	{"flow.copy-rust", "Rust", "Rust (reqwest)"},
}

func (a *app) requestCopyActions(f flow, d *requestDocument) []action {
	var items []action
	for _, format := range requestCopyFormats {
		items = append(items, do(format.id, locales.CopyAsFormat(format.label()), func() { a.copyRequest(f, d, format.format) }).when(d != nil || f.kind == "" && f.url != "", inspectOne()))
	}
	return items
}

func copyAsMenu(items []action) action {
	items = append([]action(nil), items...)
	for i := range items {
		items[i].label = strings.TrimPrefix(items[i].label, locales.CopyAsFormat(""))
		if items[i].id == "flow.copy-curl" {
			items[i].label = "cURL (Bash)"
		}
		if items[i].id == "flow.copy-raw" {
			items[i].label = locales.RawHttp()
		}
	}
	return submenu(locales.CopyAs(), items...)
}

func (a *app) copyRequest(f flow, d *requestDocument, format string) {
	if d != nil {
		req, err := a.draftPrepared(d)
		if err != nil {
			a.fail(locales.CopyRequest(), err)
			return
		}
		effective := a.transferSettings(d)
		a.copyText(format, func() (string, error) { return requestCopyTextPrepared(req, format, &effective) })
		return
	}
	f.reqHeader, f.reqTrailer = f.reqHeader.Clone(), f.reqTrailer.Clone()
	a.copyText(format, func() (string, error) { return requestCopyText(f, format, nil) })
}

// requestCopyTextPrepared writes an already prepared draft. Passing Prepared
// directly keeps a Binary body's source path, which Snippet uses to generate
// a file reference instead of inlining bytes.
func requestCopyTextPrepared(req *request.Prepared, format string, settings *request.Settings) (string, error) {
	if format == "cURL" || format == "cURL (CMD)" {
		f := flow{method: req.Method, url: req.URL, reqHeader: req.Header, reqBody: req.Body, bodyFile: req.BodyFile}
		if req.BodyMode == "Multipart" {
			f.form = req.Form
		}
		if settings != nil {
			return curlCommandForSettings(f, *settings, format == "cURL (CMD)")
		}
		return curlCommandFor(f, format == "cURL (CMD)")
	}
	// An authored request keeps its structured body and its Binary source, so
	// the generator can name the file without reading it.
	headers := http.Header{}
	for name, values := range req.Header {
		for _, value := range values {
			headers.Add(name, value)
		}
	}
	for _, line := range headers.Values("Connection") {
		for name := range strings.SplitSeq(line, ",") {
			headers.Del(strings.TrimSpace(name))
		}
	}
	for name := range headers {
		if curlSkip[strings.ToLower(name)] {
			headers.Del(name)
		}
	}
	clean := *req
	clean.Header = headers
	return request.Snippet(format, &clean)
}

func requestCopyText(f flow, format string, settings *request.Settings) (string, error) {
	if format == "cURL" || format == "cURL (CMD)" {
		if settings != nil {
			return curlCommandForSettings(f, *settings, format == "cURL (CMD)")
		}
		return curlCommandFor(f, format == "cURL (CMD)")
	}
	body, err := copyRequestBody(f)
	if err != nil {
		return "", err
	}
	decoded := f.id != 0 && f.reqHeader.Get("Content-Encoding") != ""
	return requestSnippetText(f.method, f.url, body, "", f.reqHeader, decoded, format)
}

// requestSnippetText removes headers clients compute themselves and then
// writes the snippet. A captured decoded body also omits the stale encoding
// and digest headers.
func requestSnippetText(method, rawURL, body, bodyFile string, source http.Header, decoded bool, format string) (string, error) {
	headers := http.Header{}
	for _, name := range slices.Sorted(maps.Keys(source)) {
		for _, value := range source[name] {
			headers.Add(name, value)
		}
	}
	for _, line := range headers.Values("Connection") {
		for name := range strings.SplitSeq(line, ",") {
			headers.Del(strings.TrimSpace(name))
		}
	}
	for name := range headers {
		if curlSkip[strings.ToLower(name)] || decoded && (name == "Content-Encoding" || name == "Content-Md5" || name == "Digest") {
			delete(headers, name)
		}
	}
	return request.Snippet(format, &request.Prepared{Method: method, URL: rawURL, Header: headers, Body: body, BodyFile: bodyFile})
}

func (a *app) harCopyModal() {
	ui.Show(observeValue(func() bool { return len(a.pendingHARCopy) != 0 }).Get, func() {
		flows := a.pendingHARCopy
		uikit.ConfirmDialog(ui.NewSignal(true), func() uikit.ConfirmOptions {
			return uikit.ConfirmOptions{
				Title: locales.ConfirmFullHar(), Message: locales.FullHarWarning(), Severity: uikit.SeverityWarning,
				Primary: locales.CopyFullHar(), PrimaryDanger: true, Secondary: locales.CopySafeHar(), Cancel: locales.Cancel(),
				OnPrimary:   act(func() { a.pendingHARCopy = nil; a.copyHAR(flows, true) }),
				OnSecondary: act(func() { a.pendingHARCopy = nil; a.copyHAR(flows, false) }),
				OnCancel:    act(func() { a.pendingHARCopy = nil }),
			}
		})
	})
}

func (a *app) copyHAR(flows []flow, details bool) {
	work, err := harExportWork(flows, details)
	if err != nil {
		a.fail(locales.CopyHar(), err)
		return
	}
	label := locales.HarSanitized()
	if details {
		label = locales.HarWithSensitiveData()
	}
	a.copyText(label, func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		value, err := work(ctx)
		if err != nil {
			return "", err
		}
		return string(value.(jsontext.Value)), nil
	})
}

// No Context or editor state escapes to a worker. Only a successful export
// changes the clipboard; all OS clipboard writes return to the UI thread.
func (a *app) copyText(label string, generate func() (string, error)) {
	clipboard, win := ui.Current().Clipboard(), a.win
	work := func() {
		text, err := generate()
		finish := func() {
			if err != nil {
				a.fail(locales.CopyFormat(label), err)
				return
			}
			if looksSecret(text) {
				// A clipboard manager keeps its history out of a concealed
				// write: an authorization header or a token does not belong
				// there.
				_ = mygo.Clipboard.Write(transfer.TextData(text), mygo.ClipboardOptions{Concealed: true})
			} else {
				clipboard.SetText(text)
			}
			a.done(locales.CopiedFormat(label))
		}
		if win == nil {
			finish()
		} else {
			win.Update(finish)
		}
	}
	if win == nil {
		work()
	} else {
		go guarded(func() { work() })
	}
}

package app

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// These options describe fields, not guesses about which strings are secrets.
// The zero value deliberately leaves every field intact.
type exportOptions struct {
	Headers, Query, Auth, Variables bool
	Bodies, ScriptsNotes            bool
}

func safeExportOptions() exportOptions {
	return exportOptions{Headers: true, Query: true, Auth: true, Variables: true, Bodies: true, ScriptsNotes: true}
}

type exportReview struct {
	open, unredacted, reviewed bool
	title, file                string
	data                       []byte
	warnings                   []string
	options                    exportOptions
	har                        *[3]harRange
	scope                      harScope
	csv                        *captureTable
	archive                    []shareFile
	// text redacts a non-JSON export, such as .http. nil uses redactExport.
	text func([]byte, exportOptions) ([]byte, error)
}

// reviewExport is called on the UI thread, with already-marshaled bytes. It
// owns a copy; changing options or exporting never edits the source document.
func (a *app) reviewExport(title, file string, data []byte, warnings []string) {
	a.exportUI = exportReview{open: true, title: title, file: file, data: bytes.Clone(data),
		warnings: slices.Clone(warnings), options: safeExportOptions()}
}

// reviewCSV keeps the table's cells and applies the redaction scopes when the
// user saves, so changing an option never rewrites the captured traffic.
func (a *app) reviewCSV(title, file string, table captureTable, warnings []string) {
	a.exportUI = exportReview{open: true, title: title, file: file,
		warnings: slices.Clone(warnings), options: safeExportOptions(), csv: &table}
}

func (s *exportReview) harPicker() {
	uikit.BodyStrong(locales.HarSnapshot())
	choice := bindField(&s.scope)
	labels := [...]string{harAll: locales.All(), harFiltered: locales.Filtered(), harChosen: locales.Selection()}
	uikit.RadioGroup(func() {
		for _, scope := range []harScope{harChosen, harFiltered, harAll} {
			count := len(s.har[scope].entries)
			uikit.Radio(choice, scope, labels[scope]+" · "+strconv.Itoa(count)).Disabled(count == 0)
		}
	}).Style(style.Gap(uikit.SpaceXL), style.Wrap(true))
	ui.DynamicOn(choice.Get, func(scope harScope) {
		if len(s.har[scope].entries) == 0 {
			uikit.ErrorText(locales.HarNoHttp())
		} else if n := s.har[scope].outside; n > 0 {
			uikit.Caption(locales.HarOutsideFilter(strconv.Itoa(n))).Style(style.TextColor(style.Palette.Warning))
		}
	})
}

func (s *exportReview) rawValues() bool {
	o := s.options
	if s.har != nil {
		// HAR has no collection variables or scripts.
		o.Variables, o.ScriptsNotes = false, false
	}
	return s.unredacted || o == (exportOptions{})
}

func (s *exportReview) canPreview() bool {
	size := len(s.data)
	if s.har != nil {
		size = s.har[s.scope].size
	}
	return !s.unredacted && s.options == safeExportOptions() && size <= 2<<20
}

func (s *exportReview) saveLabel() string {
	if s.har == nil {
		return locales.SaveExport()
	}
	n := strconv.Itoa(len(s.har[s.scope].entries))
	switch {
	case s.rawValues():
		return locales.HarSaveRaw(n)
	case s.options != safeExportOptions():
		return locales.HarSaveCustom(n)
	default:
		return locales.HarSaveSafe(n)
	}
}

func (a *app) exportModal() {
	c := ui.Current()
	s := &a.exportUI
	open := bindField(&s.open)
	uikit.Modal(open, observeField(&s.title).Get, func() {
		if s.open {
			c.CloseToast("")
		}
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(s.title)
			uikit.PaneScroll().Style(style.MinHeight(0), style.Shrink(1), style.Gap(uikit.SpaceM)).Children(func() {
				if s.har != nil {
					s.harPicker()
				} else {
					label := filepath.Base(s.file)
					if s.csv == nil && s.archive == nil {
						label += " · " + locales.ExportOriginal(humanBytes(len(s.data)))
					}
					uikit.BodyStrong(label).Style(style.SingleLine(true))
					uikit.Hint(locales.RedactTheExportedCopyYour())
				}
				uikit.Checkbox(bindField(&s.unredacted), locales.ExportUnredacted()).Key("export-unredacted")
				adjust := ui.NewSignal(s.har == nil)
				if s.har != nil {
					ui.Show(observeValue(func() bool { return !s.unredacted }).Get, func() {
						uikit.Checkbox(adjust, locales.HarAdjustFields())
					})
				}
				ui.Show(derive(func() bool { return !s.unredacted && adjust.Get() }), func() {
					headersLabel := locales.HeadersAndTrailers()
					headersTip := locales.ReplaceHeadersExceptTypeAccept()
					if s.csv != nil {
						headersLabel = locales.HeaderColumns()
						headersTip = locales.ReplaceHeaderCellsExceptTypeAccept()
					}
					uikit.Tip(uikit.Checkbox(bindField(&s.options.Headers), headersLabel), headersTip).Key("export-headers")
					uikit.Tip(uikit.Checkbox(bindField(&s.options.Query), locales.UrlQueryValues()), locales.ReplaceAllQueryValuesIncluding()).Key("export-query")
					authTip := locales.RemoveStructuredAuthUrlUserinfo()
					if s.har != nil {
						authTip = locales.HarAuthHint()
					}
					uikit.Tip(uikit.Checkbox(bindField(&s.options.Auth), locales.AuthorizationAndUrlCredentials()), authTip).Key("export-auth")
					if s.csv == nil && s.har == nil {
						uikit.Tip(uikit.Checkbox(bindField(&s.options.Variables), locales.CollectionFolderEnvironmentVariables()), locales.ReplaceEveryVariableValueIncluding()).Key("export-variables")
					}
					bodyLabel, bodyTip := locales.BodiesAndStreamMessages(), locales.RemoveBodiesAndStreams()
					if s.csv != nil {
						bodyLabel, bodyTip = locales.BodyDerivedColumns(), locales.ReplaceBodyJSONCells()
					}
					uikit.Tip(uikit.Checkbox(bindField(&s.options.Bodies), bodyLabel), bodyTip).Key("export-bodies")
					if s.csv == nil && s.har == nil {
						uikit.Tip(uikit.Checkbox(bindField(&s.options.ScriptsNotes), locales.ScriptsChecksPrivateNotes()), locales.RemoveScriptsIncludingExportedChecks()).Key("export-notes")
					}
				})
				ui.DynamicOn(derive(func() string {
					switch {
					case s.rawValues():
						return locales.ExportRawWarning()
					case s.har != nil && s.options == safeExportOptions():
						return locales.HarRedactionHint()
					default:
						return locales.FieldBasedRedactionIsNot()
					}
				}).Get,

					func(message string) {
						uikit.Tip(uikit.Callout(uikit.CalloutWarning, message, nil), locales.PathsHostsNamesParameterNames())
					})
				for _, warning := range s.warnings {
					uikit.Body("• " + warning)
				}
				if s.csv != nil {
					uikit.Meta(locales.CsvUsesTheTableS())
				} else if s.archive != nil {
					for _, f := range s.archive {
						uikit.Meta(f.name)
					}
				} else {
					ui.Show(derive(s.canPreview).Get, func() {
						show := ui.NewSignal(false)
						uikit.Checkbox(show, locales.ExportPreview())
						ui.DynamicOn(observeValue(func() harScope { return s.scope }).Get, func(_ harScope) {
							ui.Show(show.Get, func() {
								data, err := s.marshal()
								if err != nil {
									uikit.ErrorText(err.Error())
									return
								}
								if len(data) > 64<<10 {
									data = data[:64<<10]
									uikit.Meta(locales.ExportPreviewLimit())
								}
								uikit.TextArea(ui.NewSignal(strings.ToValidUTF8(string(data), "")), locales.Preview()).ReadOnly(true).Style(style.Height(5*uikit.HeightRow), style.Font(uikit.FontMono))
							})
						})
					}, func() { uikit.Meta(locales.ExportPreviewScope()) })
				}
			})
			ui.DynamicOn(derive(func() bool { return s.har != nil && s.rawValues() }).Get, func(raw bool) {
				label := locales.UnderstandExportScope()
				if raw {
					label = locales.ExportRawConsent()
				}
				uikit.Checkbox(bindField(&s.reviewed), label).Key("export-review")
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() {
					s.open = false
				}))
				ui.DynamicOn(derive(s.saveLabel).Get, func(label string) {
					uikit.PrimaryButton(label, exportIcon).Disabled(derive(func() bool { return !s.reviewed || s.har != nil && len(s.har[s.scope].entries) == 0 }).Get).OnClick(act(func() {
						job := *s
						if job.har != nil && job.scope == harChosen {
							job.file = brand.Name + "-chosen.har"
						}
						s.open = false
						go guarded(func() { a.writeReviewedExport(job) })
					}))
				})
			})
		})
	})
	// The save worker owns its copy. Don't retain the entire capture after dismissal.
	ui.Watch(open.Get, func(show, _ bool) {
		if !show {
			s.har = nil
		}
	})
	// Changing either the selected records or the redaction invalidates consent.
	type scope struct {
		options exportOptions
		raw     bool
		rangeID harScope
	}
	ui.Watch(observeValue(func() scope { return scope{s.options, s.unredacted, s.scope} }).Get, func(_, _ scope) {
		if s.reviewed {
			s.reviewed = false
			changed()
		}
	})
}

const csvExportRowLimit = 10_000

// visibleFlows is the current view's rows in table order, without a selection.
func (a *app) visibleFlows() []flow {
	flows := make([]flow, 0, len(a.visible))
	for _, i := range a.visible {
		if i >= 0 && i < len(a.flows) {
			flows = append(flows, a.flows[i])
		}
	}
	return flows
}

func (a *app) exportCSV() {
	a.exportCSVFlows(a.visibleFlows(), brand.Name+".csv")
}

func (a *app) exportChosenCSV() {
	flows := a.selectedFlows()
	if len(flows) == 0 {
		a.warn(locales.ExportCsvNoRequestChosen())
		return
	}
	a.exportCSVFlows(flows, brand.Name+"-chosen.csv")
}

func (a *app) exportCSVFlows(flows []flow, file string) {
	if len(flows) == 0 {
		a.warn(locales.ExportCsvNoRequestsTo())
		return
	}
	if len(flows) > csvExportRowLimit {
		a.fail(locales.ExportCsv2(), errors.New(locales.ProblemCSVCount(csvExportRowLimit)))
		return
	}
	table, warnings := a.snapshotCaptureTable(flows)
	a.reviewCSV(locales.ExportCsv2(), file, table, warnings)
}

func (job *exportReview) marshal() ([]byte, error) {
	options := job.options
	if job.unredacted {
		options = exportOptions{}
	}
	switch {
	case job.har != nil:
		entries := job.har[job.scope].entries
		doc := harFromFlows(nil)
		doc.Log.Entries = make([]harEntry, len(entries))
		for i, data := range entries {
			if err := json.Unmarshal(data, &doc.Log.Entries[i]); err != nil {
				return nil, err
			}
		}
		if options != (exportOptions{}) {
			redactHAR(&doc, options)
		}
		return json.Marshal(doc)
	case job.archive != nil:
		return shareArchive(job.archive, options)
	case job.csv != nil:
		return job.csv.csv(options)
	case job.text != nil:
		return job.text(job.data, options)
	default:
		return redactExport(job.data, options)
	}
}

func (a *app) writeReviewedExport(job exportReview) {
	data, err := job.marshal()
	if err != nil {
		a.fail(job.title, err)
		return
	}
	a.saveTransfer(job.title, job.file, data)
}

func (a *app) saveTransfer(title, file string, data []byte) {
	ext := strings.TrimPrefix(filepath.Ext(file), ".")
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: file,
		Filters: []mygo.FileFilter{{Name: locales.Export(), Extensions: []string{ext}}}})
	if err != nil {
		a.fail(title, err)
		return
	}
	if path == "" {
		return
	}
	if err := store.WriteFile(path, data); err != nil {
		a.fail(title, err)
		return
	}
	a.done(locales.ExportedTo(path))
}

// saveResponseBody takes a snapshot before opening the dialog: another send
// or selection must not change which response is saved. I/O stays off the UI.
func (a *app) saveResponseBody(r capture.Flow) {
	win := a.win
	if win == nil {
		return
	}
	go guarded(func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: locales.SaveResponseBody(), DefaultPath: "response.bin",
		})
		if err == nil && path == "" {
			return
		}
		if err == nil {
			err = writeResponseBody(path, r)
		}
		if err != nil {
			a.fail(locales.SaveResponseBody(), err)
			return
		}
		a.done(locales.SavedResponseBodyTo(path))
	})
}

// saveResponseDownload saves a just-received response as "Send and Download"
// does, under the name its Content-Disposition or URL gives it. The dialog owns
// the bytes it was handed, so a later send cannot change which response is
// saved.
func (a *app) saveResponseDownload(r capture.Flow) {
	win := a.win
	if win == nil {
		return
	}
	name := responseDownloadName(r)
	go guarded(func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: locales.SaveResponseBody(), DefaultPath: name,
		})
		if err == nil && path == "" {
			return
		}
		if err == nil {
			err = writeResponseBody(path, r)
		}
		if err != nil {
			a.fail(locales.SaveResponseBody(), err)
			return
		}
		a.done(locales.SavedResponseBodyTo(path))
	})
}

// responseDownloadName is the file name a downloaded response starts with:
// Content-Disposition's filename when it has one, else the URL's last path
// segment, plus the extension its content type implies when the name has none.
func responseDownloadName(r capture.Flow) string {
	header := r.ResponseHeader
	if header == nil && r.ResponseHeaders != "" {
		header = request.ParseHeaderBlock(r.ResponseHeaders)
	}
	contentType := ""
	if header != nil {
		contentType = header.Get("Content-Type")
		if _, params, err := mime.ParseMediaType(header.Get("Content-Disposition")); err == nil {
			if name := cleanDownloadName(params["filename"]); name != "" {
				return withDownloadExt(name, contentType)
			}
		}
	}
	name := "response"
	if u, err := url.Parse(r.URL); err == nil {
		segment := path.Base(strings.TrimSuffix(u.EscapedPath(), "/"))
		if decoded, err := url.PathUnescape(segment); err == nil {
			segment = decoded
		}
		if clean := cleanDownloadName(segment); clean != "" && clean != "." && clean != "/" {
			name = clean
		}
	}
	return withDownloadExt(name, contentType)
}

// cleanDownloadName keeps a header or URL value to one safe file name: no
// directory separators, controls, or surrounding space, and never a path that
// climbs out of the save dialog's folder.
func cleanDownloadName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r == 0 || unicode.IsControl(r) {
			return '-'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" || name == "-" || name == "." || name == ".." {
		return ""
	}
	return name
}

// downloadExts names the extension a content type usually implies. mime's own
// list is alphabetical and would make a text/plain download .asc.
var downloadExts = map[string]string{
	"application/json":   ".json",
	"application/pdf":    ".pdf",
	"application/xml":    ".xml",
	"application/zip":    ".zip",
	"application/gzip":   ".gz",
	"application/x-gzip": ".gz",
	"text/csv":           ".csv",
	"text/html":          ".html",
	"text/css":           ".css",
	"text/javascript":    ".js",
	"text/markdown":      ".md",
	"text/plain":         ".txt",
	"text/xml":           ".xml",
	"image/gif":          ".gif",
	"image/jpeg":         ".jpg",
	"image/png":          ".png",
	"image/svg+xml":      ".svg",
	"image/webp":         ".webp",
	"audio/mpeg":         ".mp3",
	"video/mp4":          ".mp4",
}

// withDownloadExt gives name the extension the content type implies, unless
// the name already carries one. A type without a known extension is .bin.
func withDownloadExt(name, contentType string) string {
	if filepath.Ext(name) != "" {
		return name
	}
	ext := ".bin"
	if mediaType, _, err := mime.ParseMediaType(contentType); err == nil {
		mediaType = strings.ToLower(mediaType)
		switch {
		case downloadExts[mediaType] != "":
			ext = downloadExts[mediaType]
		case strings.HasSuffix(mediaType, "+json"):
			ext = ".json"
		case strings.HasSuffix(mediaType, "+xml"):
			ext = ".xml"
		default:
			if exts, err := mime.ExtensionsByType(mediaType); err == nil && len(exts) > 0 {
				ext = exts[0]
			}
		}
	}
	if ext == "" {
		ext = ".bin"
	}
	return name + ext
}

// writeResponseBody saves the retained, decoded payload, never its formatted
// preview or warning text. An incomplete source cannot replace an old file.
func writeResponseBody(path string, r capture.Flow) error {
	if r.Status == 0 {
		return errors.New(locales.ProblemNoResponse())
	}
	if r.ResponseBodyError != "" {
		return errors.New(locales.ProblemResponseBodyReason(r.ResponseBodyError))
	}
	if r.ResponseBodyFile == "" {
		if r.ResponseBodySize > 0 && r.ResponseBodySize != len(r.ResponseBody) {
			return errors.New(locales.ProblemResponseBodyRetained(len(r.ResponseBody), r.ResponseBodySize))
		}
		return store.WriteFile(path, []byte(r.ResponseBody))
	}
	file, err := os.Open(r.ResponseBodyFile)
	if err != nil {
		return fmt.Errorf("%s: %w", locales.ProblemResponseBodyUnavailable(), err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || r.ResponseBodySize > 0 && info.Size() != int64(r.ResponseBodySize) {
		return errors.New(locales.ProblemResponseBodyFile())
	}
	return store.Write(path, func(w io.Writer) error {
		n, err := io.Copy(w, io.LimitReader(file, info.Size()+1))
		if err != nil {
			return err
		}
		if n != info.Size() {
			return errors.New(locales.ProblemResponseBodyChanged())
		}
		return nil
	})
}

const exportReplacement = "[REDACTED]"

// redactExport accepts only formats generated by this app. HAR and sessions
// reject unknown members rather than silently retaining future payload fields.
// An explicit all-off export is byte-for-byte identical, including formatting.
func redactExport(data []byte, options exportOptions) ([]byte, error) {
	if options == (exportOptions{}) {
		return bytes.Clone(data), nil
	}
	var probe struct {
		Log     jsontext.Value `json:"log"`
		Flows   jsontext.Value `json:"flows"`
		Version int            `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, err
	}
	var value any
	switch postman.Detect(data) {
	case postman.KindCollection, postman.KindEnvironment, postman.KindGlobals:
		var doc exportPostmanNode
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		doc.redact(options)
		value = doc
	default:
		switch {
		case probe.Log != nil:
			var doc harFile
			if err := json.Unmarshal(data, &doc, json.RejectUnknownMembers(true)); err != nil {
				return nil, err
			}
			redactHAR(&doc, options)
			value = doc
		case probe.Flows != nil && probe.Version == 1:
			var doc sessionFile
			if err := json.Unmarshal(data, &doc, json.RejectUnknownMembers(true)); err != nil {
				return nil, err
			}
			redactSession(&doc, options)
			value = doc
		default:
			return nil, errors.New(locales.ProblemExportFormat())
		}
	}
	out, err := json.Marshal(value, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// Postman's exported nodes share auth, variables, events and descriptions at
// collection, folder and request levels. Unchanged metadata stays verbatim;
// there is no recursive search-and-replace in arbitrary JSON or script text.
type exportPostmanNode struct {
	Info            *exportPostmanNode    `json:"info,omitempty"`
	Item            []exportPostmanNode   `json:"item,omitzero"`
	Request         *exportPostmanRequest `json:"request,omitempty"`
	OriginalRequest *exportPostmanRequest `json:"originalRequest,omitempty"`
	Response        []exportPostmanNode   `json:"response,omitempty"`
	Auth            jsontext.Value        `json:"auth,omitempty"`
	Event           jsontext.Value        `json:"event,omitempty"`
	Description     jsontext.Value        `json:"description,omitempty"`
	Variable        []exportPostmanValue  `json:"variable,omitempty"`
	Values          []exportPostmanValue  `json:"values,omitzero"`
	Header          []exportPostmanValue  `json:"header,omitzero"`
	Cookie          jsontext.Value        `json:"cookie,omitempty"`
	Body            jsontext.Value        `json:"body,omitempty"`
	Rest            jsontext.Value        `json:",embed"`
}

type exportPostmanValue struct {
	Key         string         `json:"key"`
	Value       jsontext.Value `json:"value"`
	Description string         `json:"description,omitempty"`
	Rest        jsontext.Value `json:",embed"`
}

type exportPostmanRequest struct {
	Header []exportPostmanValue `json:"header"`
	URL    exportPostmanURL     `json:"url"`
	Auth   jsontext.Value       `json:"auth,omitempty"`
	Body   jsontext.Value       `json:"body,omitempty"`
	Rest   jsontext.Value       `json:",embed"`
}

type exportPostmanURL struct {
	Raw      string               `json:"raw"`
	Host     []string             `json:"host,omitempty"`
	Query    []exportPostmanValue `json:"query,omitempty"`
	Hash     string               `json:"hash,omitempty"`
	Variable []exportPostmanValue `json:"variable,omitempty"`
	Rest     jsontext.Value       `json:",embed"`
}

func (n *exportPostmanNode) redact(o exportOptions) {
	if n.Info != nil {
		n.Info.redact(o)
	}
	for i := range n.Item {
		n.Item[i].redact(o)
	}
	for i := range n.Response {
		n.Response[i].redact(o)
	}
	for _, r := range []*exportPostmanRequest{n.Request, n.OriginalRequest} {
		if r == nil {
			continue
		}
		redactPostmanHeaders(r.Header, o)
		r.URL.Raw = redactExportURL(r.URL.Raw, o)
		if o.Query {
			redactPostmanValues(r.URL.Query)
		}
		if o.Variables {
			redactPostmanValues(r.URL.Variable)
		}
		if o.ScriptsNotes {
			clearPostmanNotes(r.Header, r.URL.Query, r.URL.Variable)
		}
		if o.Auth {
			if r.Auth != nil { // absent auth inherits, and the parents are redacted too
				r.Auth = jsontext.Value(`{"type":"noauth"}`)
			}
			r.URL.Hash = ""
			// writeURL also places userinfo in its structured host parts.
			host := strings.Join(r.URL.Host, ".")
			if _, tail, ok := strings.CutLast(host, "@"); ok {
				r.URL.Host = strings.Split(tail, ".")
			}
		}
		if o.Bodies {
			r.Body = nil
		}
	}
	if o.Auth && n.Auth != nil {
		n.Auth = jsontext.Value(`{"type":"noauth"}`)
	}
	if o.Variables {
		redactPostmanValues(n.Variable)
		redactPostmanValues(n.Values)
	}
	redactPostmanHeaders(n.Header, o)
	if o.Headers {
		n.Cookie = nil
	}
	if o.Bodies {
		n.Body = nil
	}
	if o.ScriptsNotes {
		n.Event, n.Description = nil, nil
		clearPostmanNotes(n.Header, n.Variable, n.Values)
	}
}

func clearPostmanNotes(groups ...[]exportPostmanValue) {
	for _, values := range groups {
		for i := range values {
			values[i].Description = ""
		}
	}
}

func redactPostmanValues(values []exportPostmanValue) {
	for i := range values {
		values[i].Value = jsontext.Value(`"` + exportReplacement + `"`)
	}
}

func redactPostmanHeaders(values []exportPostmanValue, o exportOptions) {
	if !o.Headers {
		return
	}
	for i := range values {
		if !exportPublicHeader(values[i].Key) {
			values[i].Value = jsontext.Value(`"` + exportReplacement + `"`)
		}
	}
}

func exportPublicHeader(name string) bool {
	return strings.EqualFold(name, "Content-Type") || strings.EqualFold(name, "Accept")
}

// Work on the URL's syntactic fields, preserving raw paths and {{templates}}.
// Parsing via net/url would reject templated authorities or escape braces.
func redactExportURL(raw string, o exportOptions) string {
	base, fragment, hasFragment := strings.Cut(raw, "#")
	base, query, hasQuery := strings.Cut(base, "?")
	if o.Auth {
		prefix, authority := "", base
		if rest, ok := strings.CutPrefix(base, "//"); ok {
			prefix, authority = "//", rest
		} else if scheme, rest, ok := strings.Cut(base, "://"); ok {
			prefix, authority = scheme+"://", rest
		}
		host, path, slash := strings.Cut(authority, "/")
		if _, tail, ok := strings.CutLast(host, "@"); ok {
			host = tail
		}
		base = prefix + host
		if slash {
			base += "/" + path
		}
		hasFragment = false
	}
	if hasQuery {
		if o.Query && query != "" {
			var parts []string
			for part := range strings.SplitSeq(query, "&") {
				key, _, _ := strings.Cut(part, "=")
				parts = append(parts, key+"=REDACTED")
			}
			query = strings.Join(parts, "&")
		}
		base += "?" + query
	}
	if hasFragment {
		base += "#" + fragment
	}
	return base
}

func exportURLHeader(name string) bool {
	return strings.EqualFold(name, "Location") || strings.EqualFold(name, "Content-Location") || strings.EqualFold(name, "Referer")
}

func redactHAR(doc *harFile, o exportOptions) {
	for i := range doc.Log.Entries {
		e := &doc.Log.Entries[i]
		e.Request.URL = redactExportURL(e.Request.URL, o)
		e.Response.RedirectURL = redactExportURL(e.Response.RedirectURL, o)
		if o.Query {
			for j := range e.Request.QueryString {
				e.Request.QueryString[j].Value = exportReplacement
			}
		}
		for _, headers := range [][]harNameValue{e.Request.Headers, e.Response.Headers} {
			for j := range headers {
				name := strings.TrimSpace(headers[j].Name)
				if o.Headers && !exportPublicHeader(name) || o.Auth && request.IsSensitiveHeader(name) {
					headers[j].Value = exportReplacement
				} else if exportURLHeader(name) {
					headers[j].Value = redactExportURL(headers[j].Value, o)
				}
			}
		}
		if o.Headers || o.Auth {
			e.Request.Cookies, e.Response.Cookies = nil, nil
		}
		if o.Bodies {
			e.Request.PostData = nil
			e.Response.Content.Text, e.Response.Content.Encoding, e.Response.Content.Comment = "", "", ""
		}
	}
}

func redactSession(doc *sessionFile, o exportOptions) {
	if o.ScriptsNotes {
		doc.Title, doc.Notes = "", ""
	}
	for i := range doc.Flows {
		f := &doc.Flows[i]
		f.URL, f.Path = redactExportURL(f.URL, o), redactExportURL(f.Path, o)
		if o.Auth {
			f.Host = redactExportURL(f.Host, o)
		}
		f.ReqHeaders = redactExportHeaderBlock(f.ReqHeaders, o)
		f.ResHeaders = redactExportHeaderBlock(f.ResHeaders, o)
		if o.Headers {
			for _, headers := range []http.Header{f.ReqHeader, f.RespHeader, f.ReqTrailer, f.ResTrailer} {
				for name, values := range headers {
					if !exportPublicHeader(name) {
						for j := range values {
							values[j] = exportReplacement
						}
					}
				}
			}
		}
		if o.Bodies {
			f.ReqBody, f.ResBody = "", ""
			f.ReqBytes, f.ResBytes = nil, nil
		}
		if o.ScriptsNotes {
			f.Note, f.ConnectionLog, f.ConnectionError, f.ReqError, f.ResError = "", "", "", "", ""
			f.Actions, f.DebugKey, f.DebugRun = nil, "", ""
			f.Remote, f.HostsMapped, f.HostProfile = "", "", ""
		}
	}
	if o.Bodies {
		// Includes text previews, binary payloads, SSE event IDs and names.
		doc.Frames = nil
	}
}

func redactExportHeaderBlock(block string, o exportOptions) string {
	if !o.Headers && !o.Query && !o.Auth {
		return block
	}
	var lines []string
	for i, line := range strings.Split(strings.ReplaceAll(block, "\r\n", "\n"), "\n") {
		if i == 0 {
			parts := strings.Fields(line)
			if len(parts) == 3 && strings.HasPrefix(parts[2], "HTTP/") {
				lines = append(lines, parts[0]+" "+redactExportURL(parts[1], o)+" "+parts[2])
				continue
			}
			if strings.HasPrefix(line, "HTTP/") {
				lines = append(lines, line)
				continue
			}
		}
		if !o.Headers {
			lines = append(lines, line)
			continue
		}
		name, _, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != name || name == "" {
			continue // Never retain folded or malformed header payloads.
		}
		if exportPublicHeader(name) {
			lines = append(lines, line)
		} else {
			lines = append(lines, name+": "+exportReplacement)
		}
	}
	return strings.Join(lines, "\n")
}

// saveMultipartPart writes one part of a multipart body to a file the reader
// chooses. The body is read and parsed off the UI thread from its immutable
// snapshot; a partial part is never written.
func (a *app) saveMultipartPart(source inspectionBody, contentType string, index int) {
	win := a.win
	if win == nil {
		return
	}
	go guarded(func() {
		text, err := source.read(context.Background())
		if err != nil {
			a.fail(locales.SavePart(), err)
			return
		}
		data, name, err := inspect.MultipartPartBytes(contentType, []byte(text), index)
		if err != nil {
			a.fail(locales.SavePart(), err)
			return
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: locales.SavePart(), DefaultPath: name})
		if err == nil && path == "" {
			return
		}
		if err == nil {
			err = store.WriteFile(path, data)
		}
		if err != nil {
			a.fail(locales.SavePart(), err)
			return
		}
		a.done(locales.SavedPart())
	})
}

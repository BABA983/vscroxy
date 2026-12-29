package app

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/graphql"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/playground"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// requestDocument owns both the editable draft and the last send. Neither is
// borrowed from the selected capture row or another request tab.
type requestDocument struct {
	id       int    // Tab identity within this window, including Reopen.
	debugKey string // Working copy identity across checkpoints and sends.
	assetID  string // Library identity, assigned on first save.
	savedKey string
	baseline savedRequest
	// The retained run shown read-only in place of the response (0 for the
	// document's own response), its reader, and the runs list's filters.
	historyPick       int
	historyReader     *editor.State
	historyStatus     string
	historySource     string
	origin            *debugSource
	sourceFlow        int
	experimentID      int
	source            *flow
	comparison        captureAnalysis
	sourceAPI         string
	composeName       string
	composeCollection string
	composeMethod     string
	composeURL        string
	methodText        *ui.Signal[string]
	urlText           *ui.Signal[string]
	// methodBefore is the method from before its field was edited, which
	// Escape puts back. methodEditing says an edit began, and methodPicked
	// that the arrows, rather than typing, chose the option Enter applies.
	methodBefore   string
	methodEditing  bool
	methodPicked   bool
	protocol       string
	wsMessages     []request.WebSocketMessage
	wsWait         float64 // milliseconds between a message and its replies
	grpcConfig     request.GRPCConfig
	grpcUI         *grpcDocument
	graphqlUI      *graphqlDocument
	socketIOConfig request.SocketIOConfig
	socketIOUI     *socketIODocument
	mqttConfig     request.MQTTConfig
	mqttUI         *mqttDocument
	mcpConfig      request.MCPConfig
	mcpUI          *mcpDocument
	composeHeaders string
	composeBody    string
	// jsonCrumbs holds the authored body's breadcrumb path, recalculated
	// only when its caret or editor version changes.
	jsonCrumbs jsonBreadcrumbs
	// headerRows is the header table. composeHeaders stays the Key: Value
	// block for scripts, cURL and the bulk editor, written from the enabled
	// rows. Both representations are updated before a command can read them.
	headerRows []request.Field
	headerBulk bool
	// headerWarn is the confirmation shown before the block displays
	// credentials in plain text.
	headerWarn bool
	// The block cannot represent descriptions or disabled rows.
	headerBeforeBulk []request.Field
	bulkEditor       *editor.State
	bulkFor          string
	auth             request.Auth
	authKind         *ui.Signal[string]
	headerText       *ui.Signal[string]
	tabState         *ui.Signal[requestTabState]
	startAvailable   *ui.Signal[bool]
	sentDiff         *ui.Signal[bool]
	variableChanges  *ui.Signal[struct{}]
	formChanges      *ui.Signal[struct{}]
	queryChanges     *ui.Signal[struct{}]
	bodyMode         string
	bodyFile         string
	graphql          request.GraphQLBody
	graphqlTab       int
	queryEditor      *editor.State
	queryFor         string
	varsEditor       *editor.State
	varsFor          string
	formFields       []request.Field
	queryRows        []request.Field
	queryBeforeURL   []request.Field
	querySource      string
	// fieldTablePane is the row table's last laid-out width. The Description
	// column hides from this measured width, so moving the request/response
	// divider changes it without waiting for the window to resize.
	fieldTablePane ui.Element
	// fieldTableWidth remembers that width while no table is laid out, as on
	// the Binary body mode: the first frame after switching back uses the
	// same budget instead of the window's width, so a column cannot appear
	// for one frame and then stay until the pointer moves.
	fieldTableWidth float32
	// pathRows are the values of the URL's :name segments, in URL order.
	pathRows    []request.Field
	queryError  string
	composePre  string
	composePost string
	checks      request.Checks
	// checksStatus is the Checks tab's Expected status field: Add check asks
	// it for the keyboard on the frame the tab opens. checksFocus carries that
	// request until the field exists.
	checksStatus ui.Element
	checksFocus  bool
	// description is the request's Markdown documentation; settings are its
	// transport choices. timeout and maxRedirects are the settings tab's
	// inputs, seeded from the effective values.
	description  string
	settings     request.Settings
	timeout      float64
	maxRedirects float64
	// timeoutText and maxRedirectsText are those inputs as typed; the rest
	// hold the request's other narrow number fields the same way.
	timeoutText      string
	maxRedirectsText string
	graphqlWaitText  string
	wsWaitText       string
	asapExpiryText   string
	tokenSources     []request.TokenSource
	// examples are the draft's kept responses; example is the one shown,
	// exampleView its Body, Headers or Request view.
	examples      []request.Example
	example       int
	exampleView   int
	exampleEditor *editor.State
	// exampleShown is the text exampleEditor was built from, so an edit is
	// the difference from it, not the display's formatting.
	exampleShown string
	// exampleStatusText and exampleDelayText are the Examples tab's status
	// and mock delay fields as typed.
	exampleStatusText string
	exampleDelayText  string
	composeTab        int
	scriptTab         int
	composeResult     string
	composeWaiting    bool
	sendCancel        context.CancelFunc
	sendDone          chan struct{}
	sendCancelling    bool
	sendOutcome       string
	sendRead          *mountedRequestSend
	// downloadAfterSend saves the response body once a "Send and Download"
	// completes, with the name its headers and URL imply.
	downloadAfterSend bool
	// sendFailure is the last send's error, classified for the response
	// pane's explanation and its certificate or Console actions.
	sendFailure                 *sendFailure
	sendDetails                 bool
	sentRun                     string
	bodyEditor                  *editor.State
	bodyText, preText, postText *ui.Signal[string]
	// bodyRead is how the Body view reads the draft's bytes: 0 edits them,
	// the rest are the read-only representations draftBodyFormats lists.
	bodyRead     int
	preEditor    *editor.State
	postEditor   *editor.State
	composeTests []request.TestResult
	// checksFilter is which kinds of check the Checks tab lists. It resets to
	// All on every send and is never saved.
	checksFilter     int
	composeReplies   []string
	composeExchanges []request.WebSocketExchange
	console          []request.ConsoleMessage
	response         *capture.Flow
	// responseTab is the response tab the reader chose. Comparing with the
	// source capture is not a tab: it replaces the whole response area and
	// returns to the tab kept here.
	responseTab    int
	comparing      bool
	responseView   int
	responseEditor *editor.State
	// responseB64 and responseBase64List keep the Base64 representation and
	// its scroll while this response is shown; neither is saved.
	responseB64 base64BodyCache
	// responseImageBody, responseImageBmp and responseImageErr cache the
	// preview of an image response; none is saved.
	responseImageBody string
	responseImageBmp  *ui.Bitmap
	responseImageErr  string
	cookieReveal      bool
	headerReveal      bool
	headerSearch      string
	headerJump        insightJump
	structured        structuredInspector
	// sent is exactly what the last send carried, so the screen can say
	// whether the draft on it is the one that produced the response.
	sent            savedRequest
	sentAt          time.Time
	sentSet         bool
	lastAttemptOpen bool
	// split pins the debugging screen's two panes side by side or stacked.
	// Nil follows the width, as it always has; the title bar's layout button
	// sets it for this request tab.
	split          *bool
	requestPercent float32
	// splitSeen is the share the editor last laid out, so a divider the reader
	// moved is never moved back by the app.
	splitSeen float32
	// splitTouched is set once the reader drags the divider.
	splitTouched bool
	urlInput     ui.Element
	urlField     *ui.TextInputElement
	// urlFocus asks the first URL field built to take the keyboard: a tab
	// activated before its editor exists has nowhere to focus yet.
	urlFocus bool
	// unicodeFocus holds the fields a pre-send character warning can open.
	// They are created on demand and kept as long as the document.
	unicodeFocus map[string]*ui.Element
}

// requestResult is handed back to the UI thread; workers never mutate tabs,
// editor buffers or environments while a frame is reading them.
type requestResult struct {
	document    *requestDocument
	run         string
	summary     string
	outcome     string
	err         error
	response    *capture.Flow
	tests       []request.TestResult
	replies     []string
	exchanges   []request.WebSocketExchange
	grpc        *grpcSession
	console     []request.ConsoleMessage
	environment string
	varsBefore  map[string]string
	vars        map[string]string
	writes      []request.Write
	experiment  *experimentRecord
}

// The protocol editors mutate rows in place. Neither the library on load nor
// a baseline, send or checkpoint on read may share those rows with the editor.
func (r *savedRequest) cloneEditorRows() {
	r.GRPC.Messages = slices.Clone(r.GRPC.Messages)
	r.SocketIO.Messages = slices.Clone(r.SocketIO.Messages)
	r.MCP.Env = slices.Clone(r.MCP.Env)
	m := &r.MQTT
	m.Properties.UserProperties = slices.Clone(m.Properties.UserProperties)
	m.Will.Properties.UserProperties = slices.Clone(m.Will.Properties.UserProperties)
	m.Topics = slices.Clone(m.Topics)
	for i := range m.Topics {
		m.Topics[i].UserProperties = slices.Clone(m.Topics[i].UserProperties)
	}
	m.Messages = slices.Clone(m.Messages)
	for i := range m.Messages {
		p := &m.Messages[i].Properties
		p.UserProperties = slices.Clone(p.UserProperties)
	}
	if r.Checks.Snapshot != nil {
		s := *r.Checks.Snapshot
		s.Vary = slices.Clone(s.Vary)
		r.Checks.Snapshot = &s
	}
}

func (d *requestDocument) value() savedRequest {
	r := d.readRequest()
	r.Form = slices.Clone(r.Form)
	r.Settings = r.Settings.Clone()
	r.Examples = slices.Clone(r.Examples)
	r.TokenSources = slices.Clone(r.TokenSources)
	r.cloneEditorRows()
	return r
}

// readRequest borrows editor rows for synchronous comparisons. Use value
// for anything retained beyond the read, including the saved baseline.
func (d *requestDocument) readRequest() savedRequest {
	r := savedRequest{
		ID: d.assetID, Source: d.origin,
		Name: d.composeName, Collection: d.composeCollection,
		Method: d.composeMethod, URL: d.composeURL, PathVariables: pathRowsFor(d.composeURL, d.pathRows),
		QueryDescriptions: queryDescriptionsFor(d.composeURL, d.queryRows), Headers: d.composeHeaders,
		Protocol: d.protocol, GRPC: d.grpcConfig, WebSocket: d.webSocketConfig(), SocketIO: d.socketIOConfig, MQTT: d.mqttConfig, MCP: d.mcpConfig,
		Body: d.composeBody, Pre: d.composePre, Post: d.composePost,
		Auth: d.auth, BodyMode: d.bodyMode, BodyFile: d.bodyFile, Form: d.formFields,
		GraphQL: d.graphql,
		Checks:  d.checks, Settings: d.settings, HeaderList: headerRowsKept(d.headerRows),
		Description: d.description,
		Examples:    d.examples, TokenSources: d.tokenSources,
	}
	if len(d.headerRows) > 0 {
		r.Headers = headerRowsText(d.headerRows)
	}
	if r.Auth.Type == "None" {
		r.Auth = request.Auth{}
	}
	if r.BodyMode == "Raw" {
		r.BodyMode = ""
	}
	return r
}

// draft is what a send carries: the request without its examples, which
// stay with the request rather than with every attempt.
func (d *requestDocument) draft() savedRequest {
	r := d.value()
	r.Examples = nil
	return r
}

func (d *requestDocument) changedSinceSend() bool {
	// Saving assigns an ID and a name. Moving collections can change inherited values.
	if d.textDiffers(&d.sent) {
		return true
	}
	draft := d.readRequest()
	draft.Examples = nil
	draft.ID, draft.Name = d.sent.ID, d.sent.Name
	return !reflect.DeepEqual(draft, d.sent)
}

// While typing, a difference in a verbatim field settles both comparisons
// without parsing the URL or cloning the editor rows. On undo still compare
// the full normalized request: rows can change in place without a text edit.
func (d *requestDocument) textDiffers(r *savedRequest) bool {
	return d.composeURL != r.URL || d.composeBody != r.Body || d.composePre != r.Pre ||
		d.composePost != r.Post || d.graphql != r.GraphQL
}

func (d *requestDocument) dirty() bool {
	return d.textDiffers(&d.baseline) || !reflect.DeepEqual(d.readRequest(), d.baseline)
}

func (d *requestDocument) matchesDraft(key string) bool {
	return key != "" && d.debugKey == key
}

// Prefer an exact working copy over the library tab. A recovered conflict
// can already be detached. A name-based in-memory key is not an asset ID.
func (a *app) findWorkingCopy(key, savedKey string) *requestDocument {
	var saved *requestDocument
	for _, d := range a.documents {
		if d.matchesDraft(key) {
			return d
		}
		if savedKey != "" && d.savedKey == savedKey && d.assetID != "" {
			saved = d
		}
	}
	return saved
}

func (d *requestDocument) detachAsset() {
	d.savedKey, d.assetID = "", ""
}

// A document can be loaded, renamed or saved without a mounted editor.
// Allocate the text channels only when a view needs them. Programmatic edits
// commit the model first, so the input's Watch never echoes them as typing.
func (d *requestDocument) setURL(value string) {
	d.composeURL = value
	if d.querySource != value {
		d.syncQueryRows()
	}
	if d.urlText != nil {
		d.urlText.Set(value)
	}
}

func (d *requestDocument) setMethod(value string) {
	d.composeMethod = value
	if d.methodText != nil {
		d.methodText.Set(value)
	}
}

func (d *requestDocument) setAuthType(kind string) {
	d.auth.Type = kind
	if d.authKind != nil {
		d.authKind.Set(kind)
	}
}

func (d *requestDocument) bindAuthType() *ui.Signal[string] {
	if d.authKind == nil {
		d.authKind = ui.NewSignal(d.auth.Type)
	}
	ui.Watch(d.authKind.Get, func(kind, _ string) {
		if kind != d.auth.Type {
			d.setAuthType(kind)
			changed()
		}
	})
	return d.authKind
}

func (d *requestDocument) setFormFields(rows []request.Field) {
	d.formFields = append(d.formFields[:0], rows...)
	d.commitFormFields()
}

func (d *requestDocument) commitFormFields() {
	if d.formChanges != nil {
		d.formChanges.Notify()
	}
}

func (d *requestDocument) observeURL() ui.Reader[string] {
	if d.urlText == nil {
		d.urlText = ui.NewSignal(d.composeURL)
	}
	return d.urlText
}

func (d *requestDocument) observeMethod() ui.Reader[string] {
	if d.methodText == nil {
		d.methodText = ui.NewSignal(d.composeMethod)
	}
	return d.methodText
}

func (d *requestDocument) acceptSaved(r savedRequest) {
	d.savedKey, d.assetID = r.key(), r.ID
	d.composeName, d.composeCollection = r.Name, r.Collection
	d.setMethod(r.Method)
	d.setURL(r.URL)
	d.baseline = d.value()
}

// Only the send's identity and progress cross into the view. The response,
// checks and transcript stay on the document and are replaced as one result.
type requestSendState struct {
	waiting, cancelling, sent     bool
	run, outcome                  string
	response                      *capture.Flow
	body, replies, console, tests int
}

func (d *requestDocument) sendState() requestSendState {
	s := requestSendState{waiting: d.composeWaiting, cancelling: d.sendCancelling, sent: d.sentSet,
		run: d.sentRun, outcome: d.sendOutcome, response: d.response,
		replies: len(d.composeReplies), console: len(d.console), tests: len(d.composeTests)}
	if d.response != nil {
		s.body = len(d.response.ResponseBody)
	}
	return s
}

// The bar and pane can mount independently, including in a detached window.
// A closed tab is shallow-copied for Reopen; it must not inherit the original
// document's readers, even if it reopens before the view unmounts.
type mountedRequestSend struct {
	state   *ui.Signal[requestSendState]
	readers int
}

func (d *requestDocument) observeSend() ui.Reader[requestSendState] {
	m := d.sendRead
	if m == nil {
		m = &mountedRequestSend{state: ui.NewSignal(d.sendState())}
		d.sendRead = m
	}
	m.readers++
	ui.OnCleanup(func() {
		m.readers--
		if m.readers == 0 {
			d.sendRead = nil
		}
	})
	return m.state
}

func (d *requestDocument) publishSend() {
	if m := d.sendRead; m != nil {
		m.state.Set(d.sendState())
	}
}

func (d *requestDocument) cancelSend() {
	if d.composeWaiting && d.sendCancel != nil && !d.sendCancelling {
		d.sendCancelling = true
		d.publishSend()
		d.sendCancel()
	}
}

func (d *requestDocument) title() string {
	if d.usesCaptureName() && d.composeURL != d.source.url {
		return locales.TitleDraft(requestPath(d.composeURL))
	}
	return cmp.Or(d.composeName, locales.UntitledRequest())
}

func (d *requestDocument) usesCaptureName() bool {
	return d.source != nil && d.savedKey == "" && (d.composeName == "" || d.composeName == d.source.path || d.composeName == d.source.url)
}

// draftTarget is a label for the authored URL, not a resolved or redirected
// request. Keep duplicate query values, but never show userinfo or fragments.
func draftTarget(raw, relativeTo string) string {
	raw, _, _ = strings.Cut(raw, "#")
	base, query, _ := strings.Cut(raw, "?")
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		path := strings.TrimPrefix(base, urlOrigin(base))
		base = u.Scheme + "://" + u.Host + path
		if other, err := url.Parse(relativeTo); err == nil && other.Host == u.Host && other.Scheme == u.Scheme {
			base = cmp.Or(path, "/")
		}
	} else {
		base = requestPath(base)
	}
	if query != "" {
		base += "?" + redactHistoryPairs(query, "•••")
	}
	return base
}

func (a *app) addDocument(r savedRequest, key string) {
	d := a.newDocument(r, key)
	a.openRequestTab(d, tabOpen{})
}

// newDocument is a document for r that no tab or capture holds yet.
func (a *app) newDocument(r savedRequest, key string) *requestDocument {
	a.nextDocument++
	d := &requestDocument{
		id: a.nextDocument, debugKey: uuid.New().String(),
		composeTab: composeTabFor(r), baseline: savedRequest{Method: "GET", URL: "https://"},
	}
	d.load(a, r, key)
	return d
}

// load puts r in the editor; a key says it is that saved asset, which is
// then the baseline its unsaved changes are measured against.
func (d *requestDocument) load(a *app, r savedRequest, key string) {
	// A live capture reuses a document for different flows. Neither those
	// flows nor distinct saved assets may share editor history. replaceDraft
	// edits the same resource, even when it has no saved key yet.
	if key == "" || key != d.savedKey {
		d.bodyEditor, d.preEditor, d.postEditor = nil, nil, nil
		d.queryEditor, d.queryFor = nil, ""
		d.varsEditor, d.varsFor = nil, ""
		d.bulkEditor, d.bulkFor = nil, ""
		d.exampleEditor, d.exampleShown = nil, ""
	}
	d.loadFields(a, r, key)
	if key != "" {
		d.baseline = d.value()
	}
}

func (a *app) resetProtocol(d *requestDocument) {
	a.stopDocumentWorkers(d)
	d.grpcUI, d.graphqlUI, d.socketIOUI, d.mqttUI = nil, nil, nil, nil
	if d.mcpUI != nil {
		a.stopMCPDocument(d.mcpUI)
		d.mcpUI = nil
	}
}

// An edit or checkpoint supplies its own baseline, unlike a library load.
func (d *requestDocument) loadFields(a *app, r savedRequest, key string) {
	a.resetProtocol(d)
	if key == "" {
		d.clearExchange()
		d.historyReader, d.historyStatus, d.historySource = nil, "", ""
		d.headerBulk, d.headerWarn, d.headerBeforeBulk = false, false, nil
		d.methodBefore, d.methodEditing, d.methodPicked = "", false, false
		d.scriptTab, d.checksFilter, d.responseView = 0, 0, 0
		d.responseB64 = base64BodyCache{}
		d.responseImageBody, d.responseImageBmp, d.responseImageErr = "", nil, ""
	}
	r.cloneEditorRows()
	d.savedKey, d.assetID = key, r.ID
	d.composeName, d.composeCollection = r.Name, r.Collection
	d.setMethod(cmp.Or(r.Method, "GET"))
	d.querySource = r.URL // load the saved descriptions below, not the old rows
	d.setURL(r.URL)
	d.protocol, d.grpcConfig = r.Protocol, r.GRPC
	d.socketIOConfig = r.SocketIO
	d.mqttConfig = r.MQTT
	d.mcpConfig = r.MCP
	d.bodyTextField().replace(r.Body)
	d.wsMessages, d.wsWait = slices.Clone(r.WebSocket.Messages), float64(r.WebSocket.Wait().Milliseconds())
	d.wsWaitText = strconv.Itoa(int(d.wsWait))
	if len(d.wsMessages) == 0 && r.Body != "" && request.IsWebSocket(r.URL) {
		// A request saved before the message list existed keeps its one message.
		d.wsMessages = []request.WebSocketMessage{{Payload: r.Body}}
	}
	// Reuse the row slices: a reused live document keeps each row's address,
	// so the variable handles keyed by those addresses survive a reload and
	// do not bind a new MyGo handle for every selected flow.
	d.loadHeaders(r.Headers, r.HeaderList)
	d.scriptText(false).replace(r.Pre)
	d.scriptText(true).replace(r.Post)
	d.checks = r.Checks
	d.description, d.settings = r.Description, r.Settings.Clone()
	effective := a.inheritance(r.Collection).InheritSettings(r.Settings)
	d.timeout, d.maxRedirects = effective.Timeout().Seconds(), float64(effective.RedirectLimit())
	d.timeoutText, d.maxRedirectsText = strconv.Itoa(int(d.timeout)), strconv.Itoa(int(d.maxRedirects))
	d.graphqlWaitText = ""
	d.asapExpiryText = ""
	d.tokenSources = slices.Clone(r.TokenSources)
	d.examples, d.example, d.exampleEditor = slices.Clone(r.Examples), 0, nil
	d.auth, d.bodyMode = r.Auth, cmp.Or(r.BodyMode, "Raw")
	d.setFormFields(r.Form)
	d.bodyFile = r.BodyFile
	d.pathRows = append(d.pathRows[:0], r.PathVariables...)
	d.queryBeforeURL = nil
	d.queryError = ""
	if rows, err := parseQueryRows(d.composeURL); err == nil {
		for i := range rows {
			if i < len(r.QueryDescriptions) {
				rows[i].Description = r.QueryDescriptions[i]
			}
		}
		d.queryRows = append(d.queryRows[:0], rows...)
	} else {
		d.queryRows, d.queryError = nil, err.Error()
	}
	if d.queryChanges != nil {
		d.queryChanges.Notify()
	}
	d.graphql = r.GraphQL
	d.setAuthType(cmp.Or(d.auth.Type, "None"))
	d.auth.Location = cmp.Or(d.auth.Location, "Header")
	d.setDebugSource(r.Source)
}

// Replacing the editor contents is an edit, even on a saved request.
func (d *requestDocument) replaceDraft(a *app, r savedRequest) {
	d.loadFields(a, r, d.savedKey)
	d.composeTab = composeTabFor(r)
}

// A request pane's views. The row fills from requestPaneViews' order, keeping
// as many as fit; the rest open from More, so a pane keeps one row of them.
const (
	composeTabHeaders = iota
	composeTabParams
	composeTabBody
	composeTabAuth
	composeTabRaw
	composeTabScripts
	composeTabChecks
	composeTabExamples
	composeTabDocs
	composeTabSettings
	// composeTabOriginal reads the captured request a draft came from, in
	// the capture's readers. Only a capture that was edited has it.
	composeTabOriginal
	composeTabCookies
	composeTabPreview
)

// composeTabFor opens the tab a request is usually edited in: its body when
// it has one, its headers otherwise.
func composeTabFor(r savedRequest) int {
	if strings.HasPrefix(r.ID, playground.IDPrefix+"learn-") && r.Description != "" {
		return composeTabDocs
	}
	if r.Body != "" || r.BodyMode != "" && r.BodyMode != "Raw" && r.BodyMode != "None" {
		return composeTabBody
	}
	return composeTabHeaders
}

// stopDocuments stops every protocol session a request tab owns. Quit calls
// it before the window goes away, so a stdio server or HTTP stream does not
// outlive the app.
func (a *app) stopDocuments() {
	var mcpSessions []*mcpSession
	seen := map[*mcpSession]bool{}
	addMCP := func(s *mcpSession) {
		if s != nil && !seen[s] {
			seen[s] = true
			mcpSessions = append(mcpSessions, s)
		}
	}
	for _, d := range a.documentsAndDrafts() {
		a.stopDocumentWorkers(d)
		if d.mcpUI != nil {
			addMCP(d.mcpUI.session)
		}
	}
	for _, s := range a.closingMCPSessions() {
		addMCP(s)
	}
	var closing sync.WaitGroup
	for _, s := range mcpSessions {
		closing.Go(func() {
			s.closeNow(mcpCloseTimeout)
		})
	}
	waitDocumentWorkers(a.closingWorkers, time.Second)
	a.closingWorkers = nil
	closing.Wait()
}

// stopMCPDocument starts a detached document's close off the UI thread and
// keeps the session visible to stopDocuments until it finishes.
func (a *app) stopMCPDocument(u *mcpDocument) {
	if u == nil || u.session == nil {
		return
	}
	s := u.session
	a.mcpClosingMu.Lock()
	if a.mcpClosing == nil {
		a.mcpClosing = map[*mcpSession]struct{}{}
	}
	a.mcpClosing[s] = struct{}{}
	a.mcpClosingMu.Unlock()
	go guarded(func() {
		s.closeNow(mcpCloseTimeout)
		a.mcpClosingMu.Lock()
		delete(a.mcpClosing, s)
		a.mcpClosingMu.Unlock()
	})
}

func (a *app) closingMCPSessions() []*mcpSession {
	a.mcpClosingMu.Lock()
	defer a.mcpClosingMu.Unlock()
	return slices.Collect(maps.Keys(a.mcpClosing))
}

func (a *app) closeDocument(d *requestDocument) {
	if d == nil {
		return
	}
	// Forced close can bypass the busy-tab guard. The pending download
	// belongs to this attempt, never to a reopened copy of the draft.
	d.downloadAfterSend = false
	g := a.tabsGroup()
	id := requestTabID(d)
	if g.indexOf(id) < 0 {
		a.tabDocuments[id] = d
		if !slices.Contains(a.documents, d) {
			a.documents = append(a.documents, d)
		}
		g.add(requestTabDescriptor(d))
	}
	a.closeTab(id, true)
}

// forgetDocument stops a document's sessions and takes it out of the open
// registry. The tab model has already closed its tab; remembering the copy
// for Reopen is the caller's job.
func (a *app) forgetDocument(d *requestDocument) {
	at := slices.Index(a.documents, d)
	if at < 0 {
		return
	}
	a.stopDocumentWorkers(d)
	if d.mcpUI != nil {
		a.stopMCPDocument(d.mcpUI)
	}
	if a.mcpConsent.d == d {
		if a.attention != nil {
			a.attention.clear(consentAttentionID(a.mcpConsent.shape))
		}
		a.mcpConsent = mcpConsentState{}
	}
	a.documents = slices.Delete(a.documents, at, at+1)
	id := requestTabID(d)
	delete(a.tabDocuments, id)
	if a.flowDrafts[d.sourceFlow] == d {
		a.removeFlowDraft(d.sourceFlow)
	}
	delete(a.capturedRows, d.debugKey)
	if a.live == d {
		a.live, a.liveFor = nil, 0
	}
	a.clearDocumentProblems(d)
	if a.requestDocument == d {
		a.requestDocument = nil
		a.requestChoice = ""
	}
}

// Capture and the open drafts are one cycle: the positional step commands
// step through the request documents and back to the live traffic. Workspace
// shortcuts stay independent, so Cmd/Ctrl+1–4 never unexpectedly select a
// draft tab.
func (a *app) cycleDocument(step int) {
	index := 0
	if !a.page.capture() {
		index = slices.Index(a.documents, a.requestDocument) + 1
	}
	index = (index + step + len(a.documents) + 1) % (len(a.documents) + 1)
	if index == 0 {
		a.activateDocument(nil)
		return
	}
	a.activateDocument(a.documents[index-1])
}

// requestTitleEdit is an open request's name being edited on its breadcrumb.
// The draft stays here until Enter or leaving the field, so Escape can leave
// the saved name untouched.
type requestTitleEdit struct {
	id      int
	name    string
	focused bool
}

// startRequestRename turns the breadcrumb's request name into an input in
// place, as Postman does, rather than opening the rename dialog. Another open
// request's title is committed first, so a click does not discard its draft.
func (a *app) startRequestRename(d *requestDocument) {
	if d == nil {
		return
	}
	if a.titleEdit.id != 0 && a.titleEdit.id != d.id {
		a.commitRequestRename()
	}
	a.titleEdit = requestTitleEdit{id: d.id, name: d.composeName}
	a.invalidate()
}

// cancelRequestRename closes the inline title editor without changing the name.
func (a *app) cancelRequestRename(id int) {
	if a.titleEdit.id != id {
		return
	}
	a.titleEdit = requestTitleEdit{}
	a.invalidate()
}

// commitRequestRename writes the name typed on the breadcrumb into the draft.
// An empty or unchanged name just closes; the file is written by Save, as any
// other draft edit is.
func (a *app) commitRequestRename() {
	st := &a.titleEdit
	if st.id == 0 {
		return
	}
	id, name := st.id, strings.TrimSpace(st.name)
	*st = requestTitleEdit{}
	var d *requestDocument
	for _, candidate := range a.documents {
		if candidate.id == id {
			d = candidate
			break
		}
	}
	if d != nil && name != "" && name != d.composeName {
		d.composeName = name
	}
	a.invalidate()
}

// requestTitle draws the breadcrumb's request name: read-only until clicked,
// then the inline editor. The collection prefix is not part of the name and
// stays put while the name changes.
func (a *app) requestTitle(d *requestDocument) {
	ui.Show(observeValue(func() bool { return a.titleEdit.id == d.id }).Get, func() {
		name := bindField(&a.titleEdit.name)
		// Bare: the inline rename is the breadcrumb itself, at row height and with a focused field's edge, not the kit's field face.
		input := ui.TextInput(name)
		input.Label(locales.RenameRequest())
		input.AutoFocus()
		input.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape {
				act(func() { a.cancelRequestRename(d.id) })()
				return true
			}
			return false
		})
		input.OnSubmit(act(func() { a.commitRequestRename() }))
		input.OnFocus(act1(func(on bool) {
			if on {
				a.titleEdit.focused = true
				return
			}
			if a.titleEdit.focused {
				a.commitRequestRename()
			}
		}))
		input.Style(style.Height(uikit.HeightControl), style.Grow(1), style.MinWidth(0), style.FontSize(uikit.Scaled(uikit.TextBody)), style.Padding(0, uikit.SpaceS), style.Radius(uikit.RadiusControl), style.Background(uikit.P.Background), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(uikit.P.Ring), style.Focused(style.BorderColor(uikit.P.Ring)))
	}, func() {
		button := uikit.ToolbarButton(locales.RenameRequest(), locales.RenameRequest(), false).
			Style(style.Height(uikit.HeightControl), style.Padding(0, uikit.SpaceXS), style.Grow(1), style.MinWidth(0), style.Justify(style.Start))
		// The document tab's dot and the sidebar's Unsaved group already say a
		// draft differs; the breadcrumb names the request alone. The name is the
		// row's one flexible part: a long one ends in an ellipsis and makes room
		// for Save and ⋯ instead of pushing them past the pane's edge. Its ink is
		// the window's own, not the muted face a ToolbarButton draws by default:
		// the name is the strongest text on the row, above the muted path.
		button.Children(func() {
			title := derive(func() string {
				if d.usesCaptureName() {
					d.observeURL().Get()
				}
				return d.title()
			})
			button.Value(title.Get)
			uikit.Body(title.Get).Style(style.FontWeight(uikit.WeightMedium), style.TextColor(style.Palette.Text), style.SingleLine(true), style.MinWidth(0), style.Grow(1))
		})
		button.OnClick(act(func() { a.startRequestRename(d) }))
	})
}

// collectionBreadcrumb draws the open request's collection as the path back to
// it in the sidebar: every segment is a link to its folder, the chevrons tell
// them apart, so the segments, chevrons and name share one line and one
// centre rather than a small line sitting beside a large one.
func (a *app) collectionBreadcrumb(path string) {
	ui.Row().Style(style.Gap(uikit.SpaceXS), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
		chevron := func() {
			ui.Icon(lucide.ChevronRight()).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
		}
		for i, prefix := range pathPrefixes(path) {
			if i > 0 {
				chevron()
			}
			name := prefix
			if _, last, found := strings.CutLast(prefix, "/"); found {
				name = last
			}
			// The label is the folder's whole path, which is what a reader
			// follows, while the row shows the one segment there is room for.
			segment := uikit.Body(name).Label(prefix).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Hover(style.TextColor(style.Palette.Text)))
			segment.Focusable().Role(ui.RoleLink).Style(style.Cursor(style.CursorPointer)).OnClick(act(func() { a.revealCollection(prefix) }))
		}
		chevron()
	})
}

// documentHeader names the one request on screen as a breadcrumb — its
// collection, then its name, which edits in place — with its actions. The
// environment it sends in is at the document strip's end. Other open requests
// are in the sidebar: saved ones in their collection, new ones under Unsaved.
func (a *app) documentHeader() {
	// The header follows the open document: another one is another crumb and
	// another name field.
	ui.DynamicOn(derive(func() int {
		if a.requestDocument == nil {
			return 0
		}
		return a.requestDocument.id
	}).Get, func(int) {
		d := a.requestDocument
		// The page's first row: its icons lie on the lines the tab above and
		// the address below start and end on.
		ui.Row().Style(style.Height(uikit.HeightPageRow), style.NoShrink(true), style.Padding(0, uikit.PageIconInset), style.Gap(uikit.SpaceXS), style.Align(style.Center), style.Background(uikit.P.Background)).Children(func() {
			if d != nil {
				uikit.RowIconButton(locales.RevealInSidebar(), locales.RevealInSidebar(), lucide.LocateFixed()).OnClick(act(func() { a.revealDocumentInSidebar(d) }))
				// While the name is renamed in place, the collection prefix gives
				// its room to the field: a 220-point request column is not wide
				// enough for both, and the field is what the reader is editing.
				if d.composeCollection != "" && a.titleEdit.id != d.id {
					a.collectionBreadcrumb(d.composeCollection)
				}
				a.requestTitle(d)
				a.unresolvedVariables(d)
				ui.Show(derive(func() bool {
					d.observeURL().Get()
					return d.protocol == "" && !a.isWebSocket(d)
				}), func() {
					previous := composeTabHeaders
					label := derive(func() string {
						if d.composeTab == composeTabPreview {
							return locales.EditRequest()
						}
						return locales.RequestPreview()
					})
					toggle := act(func() {
						if d.composeTab == composeTabPreview {
							d.composeTab = previous
						} else {
							previous, d.composeTab = d.composeTab, composeTabPreview
						}
					})
					ui.DynamicOn(label.Get, func(name string) {
						icon := lucide.Eye()
						if d.composeTab == composeTabPreview {
							icon = lucide.Pencil()
						}
						uikit.RowIconButton(name, name, icon).OnClick(toggle)
					})
				})
				// The tab's own × closes the request; the header does not repeat it.
				// The actions keep their size while the name gives up its room.
				a.requestDocumentActions(d).Style(style.NoShrink(true))
			}
		})
	})
}

// composeView is the debugging screen: the request as it will be sent on top,
// what came back below, and the provenance of both always visible.
func (a *app) composeView() {
	ui.DynamicOn(derive(func() int {
		if a.requestDocument == nil {
			return 0
		}
		return a.requestDocument.id
	}).Get, func(int) {
		d := a.requestDocument
		if d == nil {
			uikit.EmptyState(locales.OpenASavedRequestOr(), locales.KeepDraftsVariablesAndResponses(), func() {
				ui.Row().Style(style.Gap(uikit.SpaceM), style.Wrap(true), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
					uikit.PrimaryButton(locales.CreateRequest(), plusIcon).OnClick(act(func() { a.openCompose() }))
					uikit.SecondaryButton(locales.PasteCurl(), pasteIcon).OnClick(act(func() { a.openCurlImport() }))
					uikit.SecondaryButton(locales.OpenPlayground(), playgroundIcon).OnClick(act(func() { a.openPlayground() }))
				})
			})
			return
		}
		a.composeDocument(d)
	})
}

// composeDocument is one request's debugging screen: its bar, and the editor
// over the response.
func (a *app) composeDocument(d *requestDocument) {
	ui.Column().Key(d.id).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
		a.requestBar(d, nil)
		if d.requestPercent == 0 {
			d.requestPercent = a.draftShare()
		}
		// A share the reader set is theirs; the app only moves the divider it
		// still owns.
		if d.splitSeen != 0 && d.requestPercent != d.splitSeen {
			d.splitTouched = true
		}
		d.splitSeen = d.requestPercent
		percent := bindField(&d.requestPercent)
		// Watch applies once as it is made, with no value before: that first
		// run is the share the split starts at, not a drag.
		last := percent.Peek()
		ui.Watch(percent.Get, func(v, was float32) {
			if v == was || v == last {
				last = v
				return
			}
			last = v
			d.splitTouched, d.splitSeen = true, v
		})
		// The request tab shows the capture it came from, so its row can
		// offer the way back once the draft differs from it.
		source := flow{}
		if d.source != nil {
			source = *d.source
		}
		request := func() { a.requestEditor(d, source, &d.composeTab) }
		response := func() {
			// The split is made once: the run the reader picks in the
			// history must remake the pane it reads, not the one the first
			// build chose.
			ui.DynamicOn(derive(func() historyCursor { return a.historyCursor(d) }).Get, func(cursor historyCursor) {
				if r := a.experiments.record(cursor.pick); r != nil {
					a.historyResponse(d, r, cursor)
					return
				}
				a.requestResponse(d)
			})
		}
		area := func() {
			if d.comparing {
				ui.Column().Style(style.Grow(1)).Children(func() { a.requestResponse(d) })
				return
			}
			// The same rule as the inspector's panes: side by side while there is
			// room for both, stacked in a narrow column.
			if a.requestSidesStacked() {
				// The panes keep enough to work in, the request over the
				// response's share. A column too short for both, as over an
				// open bottom panel, scrolls, and shows what a send brings.
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.BorderWidth(uikit.HairlineWidth, 0, 0, 0), style.BorderColor(uikit.P.Border)).Children(func() {
					uikit.FillScroll(ui.ScrollView().Label(locales.RequestInspector()), 0, func() {
						split := uikit.SplitVerticalPercent(percent, request, response)
						split.Reset(a.draftShare()).Limits(ui.SplitLimits{FirstMin: requestPaneMinHeight, SecondMin: responsePaneMinHeight}).
							Style(uikit.FillHeight(requestPaneMinHeight + uikit.HeightPageRow + fillTextHeight))
						ui.Watch(observeValue(func() bool { return d.composeWaiting }).Get, func(waiting, was bool) {
							if was && !waiting {
								split.SecondPane.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
							}
						})
					})
				})
				return
			}
			// Side by side, the divider runs up to a rule under the URL bar, so
			// it meets a line instead of stopping in the air.
			a.panelSplit(percent, a.draftShare(), request, response, false).Element.
				Style(style.Grow(1), style.BorderWidth(uikit.HairlineWidth, 0, 0, 0), style.BorderColor(uikit.P.Border))
		}
		ui.DynamicOn(derive(func() composeAreaKey {
			return composeAreaKey{comparing: d.comparing, stacked: a.requestSidesStacked(), protocol: d.protocol}
		}).Get, func(composeAreaKey) { area() })
	})
}

// composeAreaKey names how the debugging screen lays its two panes: the
// comparison taking the area, or the editor over the response while the
// column is narrow.
type composeAreaKey struct {
	comparing bool
	stacked   bool
	protocol  string
}

// responseFormatsOf is what the response body can be read as, and the format
// its Content-Type names, which the first entry resolves to.
func responseFormatsOf(d *requestDocument) ([]string, string) {
	formats := append([]string(nil), responseFormats...)
	detected := inspect.BodyFormat(d.response.ResponseHeader.Get("Content-Type"))
	if detected != "" {
		formats = append(formats, detected)
	}
	if d.responseView >= len(formats) {
		d.responseView, d.responseEditor = 0, nil
	}
	return formats, detected
}

// responseFormatActions are the response body's representations and the query,
// for a menu the pane's row already has. The menu reads as three groups: how
// the body is read, its text forms, and its bytes. A format the Content-Type
// names follows them, so the detected reading is never mistaken for one of the
// fixed ones.
func (a *app) responseFormatActions(d *requestDocument) []action {
	formats, _ := responseFormatsOf(d)
	items := make([]action, 0, len(formats)+1)
	for i, name := range formats {
		items = append(items, do("response.format", name, func() {
			d.responseView, d.responseEditor = i, nil
		}).checked(checkbox(i == d.responseView)).in(responseFormatGroup(name)).withIcon(responseFormatIcon(name)))
	}
	return append(items, do("response.query", locales.QueryJson(), func() {
		r := d.response
		a.openJSONQuery(inspectionBody{r.ResponseBody, r.ResponseBodyFile, r.ResponseBodyError, r.ResponseBodySize})
	}).in("format-query").withIcon(lucide.TextSearch()))
}

// responseFormatGroup is the menu group a format's item belongs to, which is
// what draws the line between the readings and the text and byte forms.
func responseFormatGroup(name string) string {
	switch name {
	case "Auto":
		return "format-auto"
	case "Pretty", "Preview":
		return "format-read"
	case "Raw":
		return "format-text"
	case "Hex", "Base64":
		return "format-bytes"
	}
	return "format-detected"
}

// responseFormatIcon is the 14-point glyph by a format's item. Raw's ends read
// as the whole body, so it takes the text-align icon lucide calls
// TextAlignStart, the icon AlignLeft is now.
func responseFormatIcon(name string) *ui.SVG {
	switch name {
	case "Auto":
		return lucide.Sparkles()
	case "Pretty":
		return lucide.Braces()
	case "Preview":
		return lucide.Eye()
	case "Raw":
		return lucide.TextAlignStart()
	case "Hex":
		return lucide.Binary()
	case "Base64":
		return lucide.FileCode()
	}
	return lucide.Code()
}

// responseArrived gives the first response the room it needs, unless the reader
// has set the divider themselves.
// responseBodyMissing reports a response that carried no bytes, which the body
// area says in words instead of opening an empty editor.
func (d *requestDocument) responseBodyMissing() bool {
	r := d.response
	if r == nil {
		return false
	}
	return emptyResponseBody(d.sent.Method, r.Status, r.ResponseBody, r.ResponseBodyFile, r.ResponseBodySize)
}

func (d *requestDocument) responseArrived() {
	d.responseShown()
	if d.splitTouched {
		return
	}
	d.requestPercent, d.splitSeen = responsePercent, responsePercent
}

// responseShown puts a response on screen without its arrival taking the
// divider: a preview, a saved run, or a fixture. A response that comes back
// from a send arrives (responseArrived) and gives the reader its room.
func (d *requestDocument) responseShown() {
	d.cookieReveal, d.headerReveal = false, false
	d.headerSearch, d.headerJump = "", insightJump{}
	d.publishSend()
}

// headerWarnModal asks before the Key: Value block puts every credential on
// the screen: the table masks them one by one, the block cannot.
func (a *app) headerWarnModal() {
	// The prompt belongs to the document on screen: a view runs once, so it
	// is made again as the document changes rather than only while open.
	ui.DynamicOn(observeValue(func() *requestDocument { return a.requestDocument }).Get, func(d *requestDocument) {
		if d == nil {
			return
		}
		uikit.ConfirmDialog(bindField(&d.headerWarn), func() uikit.ConfirmOptions {
			return uikit.ConfirmOptions{
				Title:    locales.BulkEditShowsCredentials(),
				Message:  locales.TheKeyValueBlockWrites(),
				Detail:   locales.SwitchingModesDoesNotSend(),
				Severity: uikit.SeverityWarning,
				Primary:  locales.ShowValues(),
				Cancel:   locales.Cancel(),
				OnPrimary: act(func() {
					d.headerWarn = false
					toggleHeaderMode(d)
				}),
				OnCancel: act(func() { d.headerWarn = false }),
			}
		})
	})
}

// requestRenameModal edits the document's name and collection, so neither
// needs a permanent input on the breadcrumb.
func (a *app) requestRenameModal() {
	title := func() string {
		if a.saveAfterRename {
			return locales.SaveToCollection()
		}
		return locales.RenameRequest()
	}
	uikit.Modal(bindField(&a.renameOpen), title, func() {
		d := a.requestDocument
		if d == nil {
			return
		}
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(title())
			check := ui.NewSignal(false)
			status := ""
			var paths []string
			name, collection := bindField(&d.composeName), bindField(&d.composeCollection)
			if a.saveAfterRename && d.source != nil {
				// A suggested name must not rename the draft on Cancel.
				path := requestPath(d.composeURL)
				suggested := d.composeName
				if d.usesCaptureName() {
					suggested = path
				}
				paths = a.collectionPaths()
				destination := d.composeCollection
				if destination == "" && d.savedKey == "" && slices.Contains(paths, a.lastCollection) {
					destination = a.lastCollection
				}
				name, collection = ui.NewSignal(suggested), ui.NewSignal(destination)
				target := d.composeMethod + " " + draftTarget(d.composeURL, "")
				uikit.Tip(uikit.Mono(target).Style(style.SingleLine(true), style.Ellipsis("…")), target)
				uikit.Hint(locales.CapturedNumber(d.source.id) + " · " + locales.SaveCapturedDraftHint())
				if d.sentSet && !d.composeWaiting && d.sendFailure == nil && d.response != nil && d.response.Status > 0 && d.checks.Status == "" {
					if d.changedSinceSend() {
						last := locales.LastSend() + " · " + d.sent.Method + " " + draftTarget(d.sent.URL, d.composeURL) + " · " + strconv.Itoa(d.response.Status)
						uikit.Tip(uikit.Caption(last).Style(style.SingleLine(true), style.Ellipsis("…")), last)
						uikit.Hint(locales.DraftCheckUnavailable())
					} else {
						status = strconv.Itoa(d.response.Status)
					}
				}
			}
			uikit.Input(name).Placeholder(locales.UntitledRequest()).Label(locales.Name()).
				Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.Padding(0, uikit.SpaceM), style.Radius(uikit.RadiusControl))
			if a.saveAfterRename && d.source != nil {
				ui.Autocomplete(collection, paths).Placeholder(locales.Collection()).Label(locales.Collection()).Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.FontSize(uikit.Scaled(uikit.TextBody)))
			} else {
				uikit.Input(collection).Placeholder(locales.Collection()).Label(locales.Collection()).
					Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.Padding(0, uikit.SpaceM), style.Radius(uikit.RadiusControl))
				uikit.Meta(locales.TheCollectionGroupsSavedRequests())
			}
			if status != "" {
				uikit.Checkbox(check, locales.SaveDraftStatusCheck(status))
			}
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { a.renameOpen = false }))
				ui.Show(observeField(&a.saveAfterRename).Get, func() {
					uikit.PrimaryButton(locales.Save()).OnClick(act(func() {
						oldName, oldCollection, oldStatus := d.composeName, d.composeCollection, d.checks.Status
						d.composeName, d.composeCollection = name.Peek(), collection.Peek()
						if check.Peek() {
							d.checks.Status = status
						}
						if a.saveDocument(d) {
							a.renameOpen = false
						} else {
							d.composeName, d.composeCollection, d.checks.Status = oldName, oldCollection, oldStatus
						}
					}))
				}, func() {
					uikit.PrimaryButton(locales.Done()).OnClick(act(func() { a.renameOpen = false }))
				})
			})
		})
	})
}

// requestDocumentActions never scrolls away with a long document tab strip.
func (a *app) requestDocumentActions(d *requestDocument) ui.Element {
	return ui.Row().Key(d.id).Style(style.NoShrink(true), style.Gap(uikit.SpaceXS), style.Align(style.Center)).Children(func() {
		// Keep the URL field stationary as the first edit hides the templates.
		start := ui.NewSignal(a.composeStartAvailable(d))
		d.startAvailable = start
		ui.OnCleanup(func() {
			if d.startAvailable == start {
				d.startAvailable = nil
			}
		})
		ui.Show(start.Get, func() {
			a.startFromMenu(d)
		})
		if d.sourceAPI != "" {
			source := uikit.ToolbarButton(locales.SourceApi(), locales.OpenTheApiThisRequest(), false).Children(func() {
				ui.Icon(apiIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.Accent))
				uikit.Body(locales.SourceApi()).Style(style.TextColor(style.Palette.Accent))
			})
			source.OnClick(act(func() { a.openAPITab(d.sourceAPI) }))
		}
		ui.Show(derive(func() bool { return a.flowDrafts[d.sourceFlow] == d && d.savedKey == "" }), func() {
			a.actionButton("request.save", locales.SaveToCollection())
		}, func() {
			a.actionButton("request.save", locales.Save())
		})
		uikit.MoreMenu(locales.RequestOptions(), func(m *ui.Menu) { actionMenu(m, a.documentActions(d)) })
	})
}

// duplicateDocument opens a copy of a request as a new unsaved one.
func (a *app) duplicateDocument(d *requestDocument) {
	if d == nil {
		return
	}
	before := a.snapshotDraftsUndo()
	r := d.value()
	r.ID, r.Name = "", uniqueRequestName(a.requests, r.Name+" copy")
	a.addDocument(r, "")
	after := a.snapshotDraftsUndo()
	a.recordUndo(undoRecord{code: "draft.duplicate", label: locales.DuplicateAsNewRequest(),
		before: before, after: after})
}

// documentActions are an open request's, beside Save. Shared commands come
// from the registry, built for this tab rather than the active document, so
// their shortcut and enabled state cannot drift from the menu item's.
func (a *app) documentActions(d *requestDocument) []action {
	x := commandContext{a: a, requestCommandState: a.requestCommands(d)}
	x.bindVariableTarget()
	return []action{
		x.action("request.duplicate"),
		do("request.copy-curl", locales.CopyAsCurl(), func() { a.copyRequest(flow{}, d, "cURL") }),
		x.action("request.export-http"),
		copyAsMenu(a.requestCopyActions(flow{}, d)),
		x.action("request.code"),
		do("request.history", locales.History(), func() { a.openSendHistory(d) }),
		x.action("collection.settings").as(settingsLabel(d.composeCollection)).in("context"),
		x.action("environment.manage").in("context"),
		do("request.variables", locales.RequestVariables(), func() { a.showRightSidebarVariables() }).in("context"),
		x.action("editor.action.rename").in("context"),
		x.action("editor.action.goToReferences").in("context"),
		x.action("vault.open").in("context"),
		x.action("request.close-others").in("tabs"),
		x.action("request.close-saved").in("tabs"),
		x.action("request.reopen-closed").in("tabs"),
	}
}

// unresolvedVariables warns, among the actions of the request's name, of the
// names it uses that nothing defines, and opens the list of them. It is there
// only while one is missing, in a row that keeps its height either way: typing
// {{name}} does not move the editor below.
func (a *app) unresolvedVariables(d *requestDocument) {
	type missing struct {
		count int
		names string
	}
	variables := a.observeDocumentVariables(d)
	ui.DynamicOn(ui.NewMemo(func() missing {
		var names []string
		for _, row := range variables() {
			if row.Missing || row.Source == "Missing" {
				names = append(names, row.Name)
			}
		}
		return missing{len(names), strings.Join(names, ", ")}
	}).Get, func(m missing) {
		if m.count == 0 {
			return
		}
		text := locales.VariablesUnresolved(m.count, m.names)
		uikit.ToolbarButton(text, text, false).
			Style(style.Height(uikit.HeightRowAction), style.Padding(0, uikit.SpaceXS), style.Gap(uikit.SpaceXS), style.Radius(uikit.RadiusInner), style.NoShrink(true)).
			OnClick(act(func() { a.showRightSidebarVariables() })).
			Children(func() {
				ui.Icon(warningIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.Warning))
				uikit.Small(strconv.Itoa(m.count)).Style(style.TextColor(style.Palette.Warning))
			})
	})
}

// showRightSidebarVariables opens the request's third column on Variables,
// where an unresolved name can be read and added.
func (a *app) showRightSidebarVariables() {
	a.rightSidebar.open, a.rightSidebar.tab = true, rightVariables
	a.rightSidebar.chosen = true
}

// showRightSidebarRuns opens the same column on the request's runs, where a
// retained response can be read or compared.
func (a *app) showRightSidebarRuns() {
	a.rightSidebar.open, a.rightSidebar.tab = true, rightRuns
	a.rightSidebar.chosen = true
}

func (a *app) variableRows(rows []request.ResolvedVariable, reveal *bool, target func(request.ResolvedVariable) *variableTarget) {
	shown := bindField(reveal)
	uikit.Checkbox(shown, locales.RevealPlaintextValues())
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(uikit.SpaceM)).Children(func() {
		ui.Show(observeValue(func() bool { return len(rows) == 0 }).Get, func() {
			uikit.Meta(locales.NoReferencedVariablesInThis())
		})
		for _, row := range rows {
			ui.Row().Style(style.Gap(uikit.SpaceM)).Children(func() {
				uikit.DataMeta(row.Name).Style(style.Width(uikit.WidthPicker))
				value := derive(func() string {
					if row.Missing {
						return "Unresolved"
					}
					if shown.Peek() {
						if row.Value == "" {
							return locales.EmptyValue()
						}
						return row.Value
					}
					return "••••••"
				}).Get

				ink := style.Palette.Text
				if row.Missing {
					ink = style.Palette.Warning
				}
				uikit.Caption(value).Style(style.TextColor(ink), style.Grow(1)).Selectable()
				uikit.Meta(row.Source).Style(style.Width(180))
				if target != nil {
					a.variableRowActions(*target(row), row.Name)
				}
			})
		}
	})
}

// draftPercent is the share of the debugging screen the request editor gets
// while nothing has come back: the design's 5:6. A column split needs more of
// the height for the editor than a row split needs of the width, so stacked
// panes start at draftStackedPercent. A response pulls either to
// responsePercent, which leaves the reader the wider half.
const (
	draftPercent        = splitShare
	draftStackedPercent = 55
	responsePercent     = 35
)

// editorWidth is the room the editor has: the content less the history
// column a saved request shows beside it.
func (a *app) editorWidth() float32 {
	return a.contentWidth()
}

// requestSidesStacked reports whether the debugging screen stacks its two
// panes. A request tab may pin either layout; otherwise it follows the room,
// as the capture inspector does.
func (a *app) requestSidesStacked() bool {
	if d := a.requestDocument; d != nil && d.split != nil {
		return !*d.split
	}
	return a.sidesStacked()
}

// editorPaneWidthAt is how wide one pane of the editor was laid out, from the
// frame before, or the share it expects before the first layout.
func (a *app) editorPaneWidthAt(h ui.Element, share float32) float32 {
	if r := h.Bounds(); r.W > 0 {
		return r.W
	}
	if a.requestSidesStacked() {
		return a.editorWidth()
	}
	return a.editorWidth() * share / 100
}

// draftShare is where the editor's divider starts in this layout.
func (a *app) draftShare() float32 {
	if a.requestSidesStacked() {
		return draftStackedPercent
	}
	return draftPercent
}

// doubledScheme is a full URL typed after another scheme.
var doubledScheme = regexp.MustCompile(`^[a-z]+://([a-z]+://)`)

// requestMethods are the methods the editor offers; any other is typed.
var requestMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

// requestBar is the line a person edits and sends: method, URL, and the one
// prominent action.
func protocolDefaultURL(protocol, current string) string {
	if current != "https://" {
		return current
	}
	switch protocol {
	case "MQTT":
		return "mqtts://"
	case "WebSocket":
		return "wss://"
	default:
		return current
	}
}

// protocolConnectionState is where a live protocol document stands: the
// session's own word, and whether it is connected. A document that has not
// connected yet has no state and is not connected.
func (a *app) protocolConnectionState(d *requestDocument) (string, bool) {
	switch d.protocol {
	case "MQTT":
		if u := d.mqttUI; u != nil && u.session != nil {
			u.session.mu.Lock()
			state := u.session.state
			u.session.mu.Unlock()
			return stateLabel(state), state == "Connected"
		}
	case "Socket.IO":
		if u := d.socketIOUI; u != nil && u.session != nil {
			u.session.mu.Lock()
			state := u.session.state
			u.session.mu.Unlock()
			return stateLabel(state), state == "Connected"
		}
	case "MCP":
		if u := d.mcpUI; u != nil && u.session != nil {
			u.session.mu.Lock()
			state, connected := u.session.state, u.session.connected
			u.session.mu.Unlock()
			return stateLabel(state), connected
		}
	case "gRPC":
		if g := d.grpcUI; g != nil && g.executing {
			return locales.Sending(), false
		} else if g != nil && g.session != nil {
			g.session.mu.Lock()
			state := g.session.state
			g.session.mu.Unlock()
			return stateLabel(state), state == "Calling"
		}
	}
	return "", false
}

// requestURLNeedsHost reports a URL that cannot go anywhere yet: empty, or
// only a scheme such as https://. A malformed URL with more in it still takes
// the ordinary setup error, so the reader sees what is wrong with it.
func requestURLNeedsHost(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	return u.Scheme != "" && u.Host == "" && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.Opaque == ""
}

// composeStartAvailable reports a brand-new draft with nothing in it, the one
// state a template may fill. Compare with the draft New request makes,
// ignoring the tab's name and collection. Any other
// edit makes the menu go away rather than replacing what the reader wrote.
func (a *app) composeStartAvailable(d *requestDocument) bool {
	if d == nil || d.protocol != "" || d.savedKey != "" || d.sourceFlow != 0 || d.composeWaiting ||
		!requestURLNeedsHost(d.composeURL) || requestBodyHasContent(d) {
		return false
	}
	a.composeStartOnce.Do(func() {
		base := &requestDocument{}
		base.load(a, savedRequest{Method: "GET", URL: "https://", Auth: request.Auth{Type: request.AuthInherit}}, "")
		a.composeStartBase = base.value()
	})
	base := a.composeStartBase
	base.Name, base.Collection = d.composeName, d.composeCollection
	return reflect.DeepEqual(d.value(), base)
}

// composeTemplate is one of the Start from choices.
type composeTemplate int

const (
	composeTemplateGetQuery composeTemplate = iota
	composeTemplatePostJSON
	composeTemplatePostForm
	composeTemplateWebSocket
)

// composeTemplateRequest is the draft a template writes. The URL is a sample
// address the reader replaces; the method, headers and body are already the
// shape the template names.
func composeTemplateRequest(kind composeTemplate) savedRequest {
	switch kind {
	case composeTemplatePostJSON:
		return savedRequest{
			Method: http.MethodPost, URL: "https://api.example.com/items",
			Headers: "Content-Type: application/json\nAccept: application/json",
			Body:    "{\n  \"name\": \"example\"\n}", BodyMode: "Raw"}
	case composeTemplatePostForm:
		return savedRequest{
			Method: http.MethodPost, URL: "https://api.example.com/items",
			Headers: "Content-Type: application/x-www-form-urlencoded\nAccept: application/json",
			Form:    []request.Field{{Name: "name", Value: "example"}}, BodyMode: "URL encoded"}
	case composeTemplateWebSocket:
		return savedRequest{Method: http.MethodGet, URL: "wss://ws.example.com/socket", BodyMode: "None"}
	default:
		return savedRequest{
			Method: http.MethodGet, URL: "https://api.example.com/items?limit=10",
			Headers: "Accept: application/json", BodyMode: "None"}
	}
}

// applyComposeTemplate fills the draft's method, URL, headers and body, and
// nothing else: its tab, name and collection stay where they were.
func (a *app) applyComposeTemplate(d *requestDocument, kind composeTemplate) {
	r := d.value()
	t := composeTemplateRequest(kind)
	r.Method, r.URL = t.Method, t.URL
	r.Headers, r.HeaderList = t.Headers, nil
	r.Body, r.BodyMode, r.BodyFile = t.Body, t.BodyMode, ""
	r.Form = slices.Clone(t.Form)
	d.replaceDraft(a, r)
	if kind == composeTemplateGetQuery {
		d.composeTab = composeTabParams
	}
}

// fillDraftFromCurl puts a parsed cURL command in the draft, as pasting one
// into the URL field does, but keeps this tab's name and collection.
func (a *app) fillDraftFromCurl(d *requestDocument, r request.Request) {
	next := d.value()
	next.Method = cmp.Or(r.Method, "GET")
	next.URL = r.URL
	next.PathVariables = slices.Clone(r.PathVariables)
	next.Headers = r.Headers
	next.HeaderList = slices.Clone(r.HeaderList)
	next.Body = r.Body
	next.BodyMode = r.BodyMode
	next.BodyFile = r.BodyFile
	next.Form = slices.Clone(r.Form)
	next.Auth = r.Auth
	next.Settings = r.Settings
	d.replaceDraft(a, next)
}

// pasteCurlIntoDraft reads the clipboard and fills the draft with what the
// existing cURL importer reads; a command it cannot read is reported as it is.
func (a *app) pasteCurlIntoDraft(d *requestDocument) {
	c := ui.Current()
	source := c.Clipboard().Text()
	if strings.TrimSpace(source) == "" {
		a.warn(locales.ClipboardEmpty())
		return
	}
	parsed, _, err := parseCurlImport(source)
	if err != nil {
		// The parser's message can quote a value from the command, so it is
		// shown but not logged with the rest of the failures.
		a.notify(notice{level: noticeError, text: locales.PasteCurl(), detail: err.Error()})
		return
	}
	a.fillDraftFromCurl(d, parsed.Request)
	a.done(locales.CurlPasteFilledRequest())
}

// startFromMenu offers the shapes a new request usually starts with, and the
// clipboard's cURL command. It is drawn only while composeStartAvailable says
// the draft is untouched.
func (a *app) startFromMenu(d *requestDocument) {
	b := uikit.ToolbarButton(locales.StartFrom(), locales.StartFrom(), false).
		Style(style.Height(uikit.HeightRow), style.Padding(0, uikit.SpaceXS), style.Gap(uikit.SpaceHair), style.NoShrink(true))
	b.Children(func() {
		uikit.Body(locales.StartFrom()).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		ui.Icon(chevronIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted))
	})
	uikit.PopoverMenuButton(b, func(m *ui.Menu) {
		for _, item := range []struct {
			kind  composeTemplate
			label string
		}{
			{composeTemplateGetQuery, locales.StartFromGetQuery()},
			{composeTemplatePostJSON, locales.StartFromPostJSON()},
			{composeTemplatePostForm, locales.StartFromPostForm()},
			{composeTemplateWebSocket, locales.StartFromWebSocket()},
		} {
			kind := item.kind
			m.Item(item.label).OnClick(act(func() { a.applyComposeTemplate(d, kind) }))
		}
		m.Separator()
		m.Item(locales.PasteCurl()).OnClick(act(func() { a.pasteCurlIntoDraft(d) }))
	})
}

// requestBar is the method, URL and Send; more adds what follows Send.
func (a *app) requestBar(d *requestDocument, more func()) ui.Element {
	return ui.Row().Style(style.Height(uikit.HeightPageRow), style.NoShrink(true), style.Padding(0, uikit.PanelPadding), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
		send := d.observeSend()
		urlText := d.observeURL()
		// Connections still publish their progress through their protocol UIs.
		type connectionState struct {
			protocol            string
			waiting, cancelling bool
			state               string
			connected           bool
		}
		connection := observeValue(func() connectionState {
			if d.protocol == "" {
				return connectionState{}
			}
			conn := connectionState{protocol: d.protocol, waiting: d.composeWaiting, cancelling: d.sendCancelling}
			if conn.waiting {
				conn.state, conn.connected = a.protocolConnectionState(d)
			}
			return conn
		})
		field := ui.Row().Style(style.Grow(1), style.Height(uikit.HeightControl), style.Align(style.Center), style.MinWidth(0))
		field.Disabled(func() bool { return connection.Get().waiting })
		uikit.FieldFace(field).Children(func() {
			if a.page.capture() {
				uikit.MethodLabel(d.observeMethod().Get).Style(style.Padding(0, uikit.SpaceM), style.MaxWidth(uikit.WidthNumber), style.NoShrink(true))
			} else {
				// The target is a protocol's menu or the method's field: the
				// shape follows the document, not a binding.
				ui.DynamicOn(func() string { return connection.Get().protocol }, func(string) {
					a.requestTargetControl(d)
				})
			}
			ui.Box().Style(style.Width(uikit.HairlineWidth), style.Height(uikit.HeightBadge), style.Background(uikit.EdgeField))
			ui.Show(observeValue(func() bool { return d.protocol == "MCP" && d.mcpConfig.Transport == request.MCPTransportStdio }).Get, func() {
				ui.Row().Style(style.Grow(1), style.Height(uikit.HeightRow), style.Align(style.Center), style.Padding(0, uikit.SpaceM)).Children(func() {
					uikit.Meta(locales.StdioCommand(cmp.Or(d.mcpConfig.Command, locales.LocalCommand()))).Style(style.Font(uikit.FontMono), style.SingleLine(true))
				})
			}, func() {
				placeholder := locales.EnterUrlOrPasteCurl()
				if d.protocol == "MQTT" {
					placeholder = "mqtts://broker.example.com:8883"
				}
				if d.protocol == "Socket.IO" {
					placeholder = "https://host/socket.io"
				}
				a.takeURLPaste(d)
				// Bare: the URL bar is one face with the method and Send beside it, which the kit's field face does not cover.
				ui.Watch(urlText.Get, func(value, _ string) {
					if value != d.composeURL {
						// A full URL typed after the scheme a new request starts
						// with replaces that scheme.
						d.setURL(doubledScheme.ReplaceAllString(value, "$1"))
						currentUpdates().publishChange(d)
					}
				})
				input := ui.TextInputBase(d.urlText)
				input.Placeholder(placeholder).OnPaste(func(text string) bool { return a.pasteURLImport(d, text) })
				// A tab activated before its editor exists asks the first URL
				// field for the keyboard. A capture's editor beside the live
				// list is not a tab: it must not take the keys from the search
				// field or a dialog when its inspector first shows.
				input.Ref(&d.urlInput)
				d.urlField = input
				ui.OnCleanup(func() {
					if d.urlField == input {
						d.urlField = nil
					}
				})
				if d.urlFocus && a.page == pageRequest && a.requestDocument == d {
					d.urlFocus = false
					input.AutoFocus()
				}
				a.fieldMarks(func(r func() []ui.TextRange) { input.TextRanges(r) }, input.Element,
					urlText.Get, observeField(&d.composeCollection).Get, false)
				input.Style(style.Grow(1), style.MinWidth(0), style.Height(uikit.HeightRow), style.Font(uikit.FontMono)).Label(locales.Url())
				uikit.TextInset(input.Element, uikit.SpaceM)
				start, end := input.TextSelection()
				a.urlPasteSelection = [2]int{start, end}
				caret := [2]int{start, end}
				a.syncVariableCompletion(input, "URL", &d.composeURL, nil)
				a.variablePopover(input, "URL", &d.composeURL, a.variableHintSet(d.composeCollection), func(k ui.TextKey) bool {
					return a.urlHistory.textKey(k, caret)
				}, nil)
				input.OnFocus(func(bool) { input.Repaint() })
				input.OnKeyUp(func(ui.KeyEvent) bool {
					a.trackInputQuickFix(d, problemFieldURL, &d.composeURL, input)
					return false
				})
				input.OnChange(func() { a.trackInputQuickFix(d, problemFieldURL, &d.composeURL, input) })
				// The field's own text drives the completion as it is typed:
				// the caret enters and leaves a {{token}} without a key.
				ui.Watch(urlText.Get, func(_, _ string) {
					input.Repaint()
					// A Params edit also changes the URL, but only the focused
					// address bar can own an open completion.
					if !input.Focused() {
						return
					}
					a.syncVariableCompletion(input, "URL", &d.composeURL, nil)
					a.publishCompletion()
				})
				input.DrawOver(func(p *ui.Painter, r ui.Rect) {
					// The right band TextInset keeps clear for the caret, which
					// this overlay owns now.
					if band := uikit.SpaceM; band > 0 {
						p.Fill(ui.Rect{X: r.X + r.W - band, Y: r.Y, W: band, H: r.H}, uikit.P.Background, 0)
					}
					// Paint chips only at rest. The same native input always owns
					// selection, undo, clipboard and IME; editing shows styled text.
					if input.Focused() || d.composeURL == "" {
						return
					}
					// Cover only the text room: the input runs to the
					// field's right edge, and a fill over its whole box
					// painted out that side of the field's border.
					r.X, r.W = r.X+uikit.SpaceM, max(0, r.W-2*uikit.SpaceM)
					p.Fill(r, uikit.P.Background, 0)
					p.Clip(r, 0, func() {
						set := a.variableHintSet(d.composeCollection)
						marks := variableMarksWith(set, d.composeURL)
						text := d.composeURL
						if len(marks) == 0 {
							// The host is the part that says where the
							// request goes, so a narrow field keeps it and
							// elides the end of the path.
							text = urlEllipsized(d.composeURL, r.W)
						}
						spans := urlSpans(text, marks)
						st := style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody))
						// One unbounded line, clipped by the room: a width
						// here would wrap a long URL onto a second line
						// the field's height then cuts in half.
						if layout := ui.ShapeRichText(spans, st, 0); layout.Height > 0 {
							p.RichText(r.X, r.Y+(r.H-layout.Height)/2, 0, spans...)
						}
					})
				})
				a.unicodeMarker("request-url", d.composeURL, false)
				a.bindQuickFixShortcut(&d.urlInput)
				a.trackInputQuickFix(d, problemFieldURL, &d.composeURL, input)
				a.quickFixContextMenu(input.Element, &d.composeURL)
			})
		})
		// A live protocol says whether it is connected beside the address,
		// and leaves the primary action to the tab that does something with
		// the connection: Publish, Emit event or Call tool. A disabled
		// "Active" button only repeated the status and took that place.
		ui.DynamicOn(connection.Get, func(conn connectionState) {
			if conn.waiting {
				state, connected := conn.state, conn.connected
				if state == "" {
					state = stateLabel("Connecting")
				}
				dot := style.Palette.TextMuted
				if connected {
					dot = style.Palette.Success
				}
				ui.Row().Style(style.NoShrink(true), style.Gap(uikit.SpaceS), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(uikit.RadiusRound), style.Background(dot), style.NoShrink(true))
					uikit.Small(state).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
				return
			}
			sendLabel, startIcon := locales.Send(), sendIcon
			if d.protocol == "Socket.IO" || d.protocol == "MQTT" || d.protocol == "MCP" {
				sendLabel, startIcon = locales.Connect(), connectIcon
			}
			// A capture's inspector beside the list keeps its width for the URL:
			// a narrower Send, and while sending only Cancel in its place (the
			// response says it is sending).
			narrow := a.page.capture() && a.inspectorWidth() < 600
			sendWidth := float32(80)
			if narrow {
				sendWidth = 64
			}
			if d.protocol == "" {
				type sendState struct{ waiting, needsHost bool }
				ui.DynamicOn(func() sendState {
					return sendState{send.Get().waiting, requestURLNeedsHost(urlText.Get())}
				}, func(state sendState) {
					x := commandContext{a: a, requestCommandState: a.requestCommands(d)}
					x.waiting, x.needsHost = state.waiting, state.needsHost
					x.sendSplitButton(sendWidth)
				})
			} else {
				x := commandContext{a: a, requestCommandState: a.requestCommands(d)}
				start := x.action("request.send")
				text, keys := start.tip()
				button := uikit.PrimaryButton(sendLabel, startIcon).Style(style.MinWidth(sendWidth), style.NoShrink(true))
				button.Disabled(!start.enabled).OnClick(act(start.run))
				uikit.TipKeys(button, text, keys...)
			}
		})
		type cancelState struct{ waiting, cancelling bool }
		ui.DynamicOn(func() cancelState {
			if conn := connection.Get(); conn.protocol != "" {
				return cancelState{conn.waiting, conn.cancelling}
			}
			s := send.Get()
			return cancelState{s.waiting, s.cancelling}
		}, func(state cancelState) {
			if !state.waiting {
				return
			}
			narrow := a.page.capture() && a.inspectorWidth() < 600
			cancelWidth := float32(96)
			if narrow {
				cancelWidth = 76
			}
			label, cancelIcon := locales.Cancel(), closeIcon
			if d.protocol == "Socket.IO" || d.protocol == "MQTT" || d.protocol == "MCP" {
				label, cancelIcon = locales.Disconnect(), disconnectIcon
			}
			if state.cancelling && !narrow {
				label = locales.Cancelling()
			}
			x := commandContext{a: a, requestCommandState: a.requestCommands(d)}
			stop := x.action("request.cancel-send")
			name := label
			if label == locales.Cancel() {
				name = locales.CancelSend() // Says what it cancels, beside a dialog's Cancel.
			}
			cancel := uikit.SecondaryButton(label, cancelIcon).Label(name).Style(style.MinWidth(cancelWidth), style.NoShrink(true))
			cancel.Disabled(!stop.enabled).OnClick(act(stop.run))
			uikit.Tip(cancel, locales.StopWaitingCancellingDoesNot())
		})
		if more != nil {
			more()
		}
	})
}

// sendSplitButton is Send with a 24-point chevron for the one action that
// follows it: send, then save the response body. The main segment keeps the
// Send command's label, state and shortcut; the 1-point rule between them is
// the button's text colour at 30%, as Postman's split Send.
func (x *commandContext) sendSplitButton(width float32) {
	send := x.action("request.send")
	download := x.action("request.send-download")
	label := locales.Send()
	if x.waiting {
		label = locales.Sending()
	}
	ui.Row().Style(style.Height(uikit.HeightControl), style.NoShrink(true), style.Align(style.Stretch)).Children(func() {
		text, keys := send.tip()
		if send.reason != "" {
			text, keys = send.reason, nil
		}
		main := uikit.PrimaryButton(label, sendIcon).Style(style.MinWidth(width), style.NoShrink(true), style.Radius(uikit.RadiusControl, 0, 0, uikit.RadiusControl))
		main.Disabled(!send.enabled)
		main.OnClick(act(send.run))
		uikit.TipKeys(main, text, keys...)
		ui.Box().Style(style.Width(uikit.HairlineWidth), style.Background(uikit.EdgeOnPrimary), style.NoShrink(true))
		arrow := uikit.PrimaryButton("").Label(locales.MoreSendOptions()).
			Style(style.Width(24), style.NoShrink(true), style.Padding(0), style.Radius(0, uikit.RadiusControl, uikit.RadiusControl, 0), style.Justify(style.Center), style.Align(style.Center)).
			Children(func() {
				ui.Icon(chevronIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.AccentText))
			})
		arrow.Disabled(!download.enabled)
		uikit.Tip(arrow, locales.SendAndDownload())
		uikit.PopoverMenuButton(arrow, func(m *ui.Menu) {
			actionMenu(m, []action{download})
		}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideBottom, Align: style.End}})
	})
}

// requestProtocols are the protocols a request document can speak, in the
// order the control before the URL lists them. HTTP is the empty protocol.
var requestProtocols = []string{"HTTP", "gRPC", "Socket.IO", "MQTT", "MCP"}

// switchProtocol makes the document speak another protocol. The session the
// old one owned stops, so a completed protocol job never drains into the next
// one: config stays saved, runtime state does not.
func (a *app) switchProtocol(d *requestDocument, protocol string) {
	a.resetProtocol(d)
	d.protocol = protocol
	if protocol == "HTTP" {
		d.protocol = ""
	}
	d.setURL(protocolDefaultURL(protocol, d.composeURL))
	d.publishSend()
}

// requestTargetControl is the one dropdown before the URL. An HTTP request
// shows its method there; a document that speaks another protocol shows that
// protocol. The protocols sit at the foot of the method's list, so no
// protocol is out of reach from the method.
func (a *app) requestTargetControl(d *requestDocument) {
	if d.protocol != "" {
		a.requestProtocolButton(d)
		return
	}
	a.requestMethodCombo(d)
}

// requestTargetButton is requestProtocolButton's button: a word, its chevron,
// and the menu that changes it.
func requestTargetButton(name, tip, word string, ink style.Color, menu func(*ui.Menu)) ui.Element {
	b := uikit.ToolbarButton(name, tip, false).
		Style(style.Height(uikit.HeightRow), style.Padding(0, uikit.SpaceXS), style.Gap(uikit.SpaceHair), style.NoShrink(true))
	b.Children(func() {
		uikit.BodyStrong(word).Style(style.TextColor(ink), style.SingleLine(true))
		ui.Icon(chevronIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted))
	})
	uikit.PopoverMenuButton(b, menu)
	return b
}

// methodChoice is one row of the method list: a built-in method, or one the
// person typed before. custom marks the rows the trash removes.
type methodChoice struct {
	name   string
	custom bool
}

// methodChoices are the methods the list shows for filter: the built-ins in
// their order, then the remembered customs, each matching the filter.
func methodChoices(filter string, custom []string) []methodChoice {
	filter = strings.ToUpper(strings.TrimSpace(filter))
	out := make([]methodChoice, 0, len(requestMethods)+len(custom))
	for _, method := range requestMethods {
		if strings.Contains(method, filter) {
			out = append(out, methodChoice{name: method})
		}
	}
	for _, method := range custom {
		if strings.Contains(method, filter) {
			out = append(out, methodChoice{name: method, custom: true})
		}
	}
	return out
}

// requestMethodCombo is the method's control: a field naming the method, with
// the list of methods under its chevron. The field itself takes a method the
// list lacks: typing filters the list, and Enter, leaving the field or a click
// applies what is there, remembering a method the built-ins lack. Escape puts
// back the method from before the edit. The field follows the shown
// method's width between GET's and the longest built-in's.
func (a *app) requestMethodCombo(d *requestDocument) ui.Element {
	ui.Watch(d.observeMethod().Get, func(value, _ string) {
		if value != d.composeMethod {
			d.setMethod(value)
			currentUpdates().publishChange(d)
		}
	})
	method := d.methodText
	cb := uikit.ComboboxBase(method)
	in := cb.Input
	in.AutoComplete(ui.AutoCompleteList)
	in.Label(locales.Method())
	// A typed method is the request's method in capitals, as Postman writes
	// it; the list follows the filtered text.
	in.OnChange(func() {
		typed := strings.ToUpper(strings.TrimSpace(method.Peek()))
		if typed != method.Peek() {
			method.Set(typed)
		}
	})
	commit := act(func() { a.applyMethod(d, method, cb) })
	in.OnKey(func(k ui.KeyEvent) bool {
		switch {
		case k.Mods != 0:
			return false
		case k.Key == ui.KeyEnter:
			commit()
			return true
		case k.Key == ui.KeyEscape:
			// Escape belongs to the field while its list shows or its text
			// changed; otherwise it goes on to close what holds the bar.
			if !cb.Open() && !d.methodEditing {
				return false
			}
			if d.methodEditing {
				method.Set(d.methodBefore)
			}
			d.methodEditing, d.methodPicked = false, false
			cb.Close()
			return true
		}
		return false
	})
	in.OnFocusLeave(commit)
	in.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown, ui.InputKeyDown, ui.InputText, ui.InputCompose, ui.InputCommand:
			if !d.methodEditing {
				d.methodBefore, d.methodEditing = d.composeMethod, true
			}
		}
		switch ev.Kind {
		case ui.InputKeyDown:
			if ev.Mods == 0 && (ev.Key == ui.KeyDown || ev.Key == ui.KeyUp) {
				// An arrow picks an option; Enter then applies that one.
				d.methodPicked = true
				return
			}
			// Any other key edits the text, which Enter applies instead.
			d.methodPicked = false
		case ui.InputText, ui.InputCompose, ui.InputCommand:
			// Typed or pasted text is the method Enter applies, not the
			// option the arrows last picked.
			d.methodPicked = false
		}
	})
	a.methodPopup(d, cb, method)
	// The field is as wide as the method it shows (GET at the floor, the
	// longest built-in at the cap; wider typed methods scroll inside):
	// a fixed OPTIONS-wide field left a long empty run after POST.
	width := ui.NewMemo(func() float32 {
		m := strings.ToUpper(strings.TrimSpace(method.Get()))
		if m == "" {
			m = "GET"
		}

		pads := 2*uikit.SpaceS + uikit.SpaceHair + uikit.IconInline
		size := uikit.Scaled(uikit.TextBody)
		floor := paneTextWidth("GET", size, uikit.WeightMedium) + pads
		capWidth := paneTextWidth("OPTIONS", size, uikit.WeightMedium) + pads
		return min(max(paneTextWidth(m, size, uikit.WeightMedium)+pads, floor), capWidth)
	}).Get

	// No hover face on the segment: Postman shows none there (only the
	// field's own border), and a hover fill here painted a stray block
	// beside the method in the real renderer.
	// The whole segment is the press target, not only the text: in the
	// real renderer a press on the field's blank middle (past the text,
	// before the chevron) lands on this row, not in the native-backed
	// input, and the combobox's own click never fires. Opening here
	// covers every part of the segment alike.
	return ui.Row().Style(style.Position(style.Relative), style.Width(width), style.Height(uikit.HeightRow), style.NoShrink(true), style.Align(style.Center),
		style.Radius(uikit.RadiusControl)).OnClick(act(func() {
		in.Focus()
		cb.SetOpen(true)
	})).Children(func() {
		// Bare: the method and the URL share one field face, and the method's
		// colour follows the method rather than a fixed ink.
		in.FocusRing(false).Style(style.Width(width), style.MinWidth(0), style.Height(uikit.HeightRow),
			style.PaddingStart(uikit.SpaceS),
			style.PaddingEnd(uikit.SpaceS+uikit.IconInline+uikit.SpaceHair),
			style.FontWeight(uikit.WeightMedium),
			style.TextColor(func() style.Color { return uikit.P.MethodColor(method.Get()) }),
			style.BorderWidth(0), style.Radius(uikit.RadiusControl))
		// The chevron opens the list itself: a press through it does not
		// reach the field's click in the real renderer, however much
		// PassThrough promises in the tester.
		ui.Icon(chevronIcon).Style(style.Position(style.Absolute), style.Right(uikit.SpaceS), style.Top((uikit.HeightRow-uikit.IconInline)/2),
			style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted)).
			OnClick(act(func() {
				in.Focus()
				cb.SetOpen(true)
			}))
	})
}

// methodPopupMaxHeight bounds the method list's panel: the built-ins, the
// hint and the protocols fit inside it; remembered methods beyond it scroll.
const methodPopupMaxHeight = 400

// methodPopup fills the method field's list: the built-in methods, the methods
// typed before, a hint for a new one, and the protocols at the foot. Typing
// filters the methods and leaves the hint, so a new method is always a keystroke
// and Enter away.
func (a *app) methodPopup(d *requestDocument, cb *ui.ComboboxParts, method *ui.Signal[string]) {
	uikit.ComboboxPopup(cb, func(panel ui.Element) {
		// Opening the list is the start of an edit: Escape puts back what
		// the field showed before it, even if nothing was typed.
		if !d.methodEditing {
			d.methodBefore, d.methodEditing = d.composeMethod, true
		}
		// No horizontal padding on the panel: the scroll view sits inside
		// it, and padding there held its bar a visible gap off the panel's
		// right edge. The column carries the inset instead.
		panel.Style(style.Padding(0), style.Gap(0))
		// The remembered methods can run to dozens: bound the panel and
		// scroll inside it, as the quick pick bounds its list, instead
		// of an ever-taller list under the field.
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(methodPopupMaxHeight)).ScrollbarStyle(uikit.SmallScrollbar).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(uikit.SpaceXS, 0)).Children(func() {
				ui.For(collectionValues(func() []methodChoice { return methodChoices(cb.Filter(), a.customMethods) }),
					func(choice methodChoice) string { return choice.name },
					func(choice methodChoice) {
						row := cb.Item(choice.name).Label(choice.name).Group().Style(
							style.Height(uikit.MenuRowHeight), style.Padding(0, uikit.SpaceM),
							style.Gap(uikit.SpaceS), style.Radius(uikit.RadiusInner), style.Align(style.Center),
							style.Checked(style.Background(uikit.P.Accent)),
							style.Hover(style.Background(uikit.P.MutedHover)))
						row.Children(func() {
							uikit.MethodLabel(choice.name).Style(style.Grow(1), style.SingleLine(true))
							if choice.custom {
								// A custom method is the list's to forget; a built-in
								// method is not. The trash keeps its room at rest, so
								// the methods do not shift as the pointer crosses them.
								remove := uikit.RowIconButton(locales.RemoveMethodNamed(choice.name), locales.RemoveMethodNamed(choice.name), clearIcon)
								remove.Style(style.Opacity(0), style.GroupHover(style.Opacity(1)), style.GroupFocusWithin(style.Opacity(1)))
								remove.OnClick(act(func() { a.forgetCustomMethod(choice.name) }))
							}
						})
						row.OnClick(act(func() { a.applyMethodValue(d, cb, choice.name) }))
					})
				// The rule belongs to the methods above the hint: with no match it
				// would be a line under nothing.
				ui.Show(derive(func() bool { return len(methodChoices(cb.Filter(), a.customMethods)) > 0 }).Get, func() {
					ui.Box().Style(style.Width(style.Fill), style.Height(uikit.HairlineWidth),
						style.Margin(uikit.SpaceXS, uikit.SpaceS), style.Background(style.Palette.Border))
				})
				ui.Row().Style(style.Height(uikit.MenuRowHeight), style.Padding(0, uikit.SpaceM), style.Align(style.Center)).Children(func() {
					uikit.Hint(locales.TypeANewMethod()).Style(style.SingleLine(true))
				})
				// The protocols stay in the method list, the bar's only dropdown: a
				// click here changes the document's protocol as the old method
				// menu's did.
				ui.Show(derive(func() bool { return !cb.Filtering() }).Get, func() {
					ui.Box().Style(style.Width(style.Fill), style.Height(uikit.HairlineWidth),
						style.Margin(uikit.SpaceS, uikit.SpaceS), style.Background(style.Palette.Border))
					ui.Row().Style(style.Height(uikit.MenuRowHeight), style.Padding(0, uikit.SpaceM), style.Align(style.Center)).Children(func() {
						uikit.Meta(locales.Protocol())
					})
					for _, protocol := range requestProtocols {
						if protocol == "HTTP" {
							continue
						}
						choice := protocol
						row := cb.Item(choice).Label(choice).Style(
							style.Height(uikit.MenuRowHeight), style.Padding(0, uikit.SpaceM),
							style.Radius(uikit.RadiusInner), style.Align(style.Center),
							style.Checked(style.Background(uikit.P.Accent)),
							style.Hover(style.Background(uikit.P.MutedHover)))
						row.Children(func() { uikit.Body(choice).Style(style.SingleLine(true)) })
						row.OnClick(act(func() {
							// Choosing a protocol is not typing a method: put the
							// method back, then switch the document.
							method.Set(d.methodBefore)
							d.methodEditing, d.methodPicked = false, false
							cb.Close()
							a.switchProtocol(d, choice)
						}))
					}
				})
				// An empty result still shows the hint, so the panel stays visible
				// with only the hint in it.
				cb.Empty(func() {})
			})
		})
	})
}

// applyMethod applies what the method field holds, or the option the arrows
// picked, and remembers a method the built-ins lack.
func (a *app) applyMethod(d *requestDocument, method *ui.Signal[string], cb *ui.ComboboxParts) {
	value := strings.ToUpper(strings.TrimSpace(method.Peek()))
	if d.methodPicked {
		if picked, ok := cb.Highlighted(); ok {
			value = picked
		}
	}
	a.applyMethodValue(d, cb, value)
}

// applyMethodValue writes value to the field and the request, remembers it if
// the built-in list lacks it, and closes the list.
func (a *app) applyMethodValue(d *requestDocument, cb *ui.ComboboxParts, value string) {
	value = strings.ToUpper(strings.TrimSpace(value))
	d.setMethod(value)
	if value != "" && !slices.Contains(requestMethods, value) {
		a.rememberCustomMethod(value)
	}
	d.methodBefore, d.methodEditing, d.methodPicked = value, false, false
	cb.Close()
}

// requestProtocolButton is the button a document that is not HTTP shows: it
// names the protocol it speaks, and its menu switches it, HTTP included.
func (a *app) requestProtocolButton(d *requestDocument) {
	b := requestTargetButton(locales.RequestProtocol(), locales.RequestProtocol(), d.protocol, style.Palette.Text, func(m *ui.Menu) {
		for _, protocol := range requestProtocols {
			m.Item(protocol).Radio(d.protocol == protocol).OnClick(act(func() { a.switchProtocol(d, protocol) }))
		}
	})
	b.Disabled(d.composeWaiting || d.grpcUI != nil && d.grpcUI.loading != nil)
}

// urlEllipsized cuts a URL to width while its field is at rest. A field that
// elided the middle hid the host, the one part that says where the request
// goes; this keeps the scheme and the whole host and elides the end of the
// path and query instead. A field too narrow for the host elides the start of
// the host, keeping its last labels (the TLD) and the start of the path. The
// caller measures with the same face the field draws.
func urlEllipsized(raw string, width float32) string {
	return elideURL(raw, width, func(s string) float32 {
		layout := ui.ShapeText(s, style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody)), 0)
		return layout.Width
	})
}

// elideURL is urlEllipsized with its measurement handed in, so the rule can be
// read and tested without a window.
func elideURL(raw string, width float32, measure func(string) float32) string {
	const ellipsis = "…"
	if width <= 0 || measure(raw) <= width {
		return raw
	}
	if measure(ellipsis) >= width {
		return ellipsis
	}
	head, host, rest := splitURLHead(raw)
	if host == "" {
		return ellipsisSuffix(raw, width, measure)
	}
	// The scheme and the whole host first; the path and query give way.
	if base := head + host; measure(base+ellipsis) <= width {
		return base + pathPrefix(rest, width-measure(base+ellipsis), measure) + ellipsis
	}
	// The host alone does not fit: keep its end at a label boundary, which
	// keeps the TLD, and the start of the path. Break after the ellipsis
	// that stands for the elided start.
	labels := strings.Split(host, ".")
	first := ""
	if rest != "" {
		first = string([]rune(rest)[0])
	}
	for from := 1; from < len(labels); from++ {
		suffix := strings.Join(labels[from:], ".")
		base := head + ellipsis + suffix
		// Leave room for the first rune of the path, so the card shows where
		// the request goes rather than only where it is served from.
		if measure(base+ellipsis+first) > width {
			continue
		}
		return base + pathPrefix(rest, width-measure(base+ellipsis), measure) + ellipsis
	}
	return ellipsisSuffix(raw, width, measure)
}

// splitURLHead splits raw into its scheme, its authority and the rest: the
// path, query and fragment.
func splitURLHead(raw string) (head, host, rest string) {
	after := 0
	if at := strings.Index(raw, "://"); at >= 0 {
		head, after = raw[:at+3], at+3
	}
	end := len(raw)
	for i := after; i < len(raw); i++ {
		if c := raw[i]; c == '/' || c == '?' || c == '#' {
			end = i
			break
		}
	}
	return head, raw[after:end], raw[end:]
}

// pathPrefix is the longest rune prefix of rest that fits in width.
func pathPrefix(rest string, width float32, measure func(string) float32) string {
	if rest == "" || width <= 0 {
		return ""
	}
	runes := []rune(rest)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if measure(string(runes[:mid])) <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo])
}

// ellipsisSuffix keeps the start of raw and ends it with an ellipsis.
func ellipsisSuffix(raw string, width float32, measure func(string) float32) string {
	return pathPrefix(raw, width-measure("…"), measure) + "…"
}

// urlSpans styles references, never expands them or reads their secret values.
func urlSpans(raw string, marks []variableMark) []ui.Span {
	plain := func(text string) ui.Span {
		return ui.Span{Text: text, Style: style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody), style.TextColor(style.Palette.Text))}
	}
	var spans []ui.Span
	at := 0
	for _, mark := range marks {
		if mark.Ref.Start > at {
			spans = append(spans, plain(raw[at:mark.Ref.Start]))
		}
		color := style.Palette.Accent
		if !mark.Defined {
			color = style.Palette.Danger
		}
		spans = append(spans, ui.Span{Text: raw[mark.Ref.Start:mark.Ref.End], Style: style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody),
			style.TextColor(color), style.FontWeight(500), style.Background(uikit.WashStatus(color)), style.Radius(uikit.RadiusControl))})
		at = mark.Ref.End
	}
	if at < len(raw) {
		spans = append(spans, plain(raw[at:]))
	}
	return spans
}

// formatRequestJSON indents an authored JSONC body with VS Code's formatter.
// ParseTree gates the Format tool: unlike the old strict JSON check, comments
// and trailing commas stay in the editor document, and the target's EOL is
// preserved.
func formatRequestJSON(text string) (string, error) {
	if _, errs := jsonc.ParseTree(text); len(errs) != 0 {
		return "", errors.New(jsonStopLine(text, errs))
	}
	options := jsonc.FormattingOptions{TabSize: 2, InsertSpaces: true, EOL: jsonc.GetEOL(jsonc.FormattingOptions{}, text)}
	return jsonc.ApplyEdits(text, jsonc.Format(text, nil, options))
}

// bodyToolsKey names the Body tab's controls: the body mode, and the
// GraphQL sub-tab whose text Format and its view read.
type bodyToolsKey struct {
	mode       string
	graphqlTab int
}

// requestEditor is the draft's own body: parameters, auth, headers, body and
// scripts, each a tab of the same document.
// requestEditor edits the request's parts; original, when set, reads the
// captured request it came from in its own tab.
func (a *app) requestEditor(d *requestDocument, f flow, selected *int) {
	if d.protocol == "Socket.IO" {
		a.socketIOEditor(d)
		return
	}
	if d.protocol == "MQTT" {
		a.mqttEditor(d)
		return
	}
	if d.protocol == "gRPC" {
		a.grpcEditor(d)
		return
	}
	if d.protocol == "MCP" {
		a.mcpEditor(d)
		return
	}
	if *selected == composeTabOriginal && !a.edited(f.id) {
		*selected = composeTabHeaders
	}
	// The body type is radios while they fit on one line, as Postman has it,
	// and one select when they do not. The view select for Raw follows it on
	// the same row, with Format at the row's end.
	// The estimate starts from the model, not the pane handle: on a page
	// that just opened the handle is the previous page's pane, and its width
	// would remake the pane (and every editor in it) a frame later.
	width := a.editorWidth()
	if !a.requestSidesStacked() {
		// The inspector shows a document without the compose screen's
		// divider; it starts at the editor's own share.
		share := a.draftShare()
		if d != nil && d.requestPercent > 0 {
			share = d.requestPercent
		}
		width = width * share / 100
	}
	bodyTools := func(width float32) {
		// The type row is radios while its choices fit on one line, as
		// Postman shows them; a narrow pane takes one select instead of a
		// wrapped second row.
		formats := a.draftBodyFormats(d)
		shown := formats[min(max(d.bodyRead, 0), len(formats)-1)]
		radiosWidth := float32(0)
		for i, kind := range bodyTypes {
			if i > 0 {
				radiosWidth += uikit.SpaceS
			}
			radiosWidth += uikit.IconInline + uikit.SpaceS + paneTextWidth(optionLabel(kind), uikit.TextSmall, 400)
		}
		// The row also holds Raw's view select and Format. Radios that fit
		// but leave those two clipped are not a fit: the whole row must fit.
		toolsWidth := uikit.SpaceM + paneTextWidth(locales.Format(), uikit.TextMeta, 400) +
			uikit.IconInline + uikit.SpaceXS + 2*uikit.SpaceM
		if d.bodyMode == "Raw" {
			toolsWidth += 2*uikit.SpaceM + paneTextWidth(locales.ReadBodyAs()+": "+shown, uikit.TextBody, 400) + 2*uikit.SpaceS
			toolsWidth += uikit.SpaceM + paneTextWidth(draftBodyFormat(d), uikit.TextBody, 400) + 2*uikit.SpaceM
		}
		radiosFit := width <= 0 || radiosWidth+toolsWidth <= width-2*uikit.SpaceL
		typeRow := func() {
			if !radiosFit {
				// A narrow pane gives the modes one borderless select, like
				// the response's Pretty: the radio row would not fit whole,
				// and a filled field would be the one heavy control here.
				uikit.ToolbarSelect(optionLabel(d.bodyMode), func(m *ui.Menu) {
					for _, kind := range bodyTypes {
						m.Item(optionLabel(kind)).Checked(d.bodyMode == kind).OnClick(act(func() {
							if d.bodyMode != kind {
								d.bodyMode = kind
							}
						}))
					}
				}).Label(locales.RequestBodyType())
				return
			}
			mode := bindField(&d.bodyMode)
			uikit.RadioGroup(func() {
				for _, kind := range bodyTypes {
					uikit.CompactRadio(mode, kind, optionLabel(kind))
				}
			}).Style(style.Gap(uikit.SpaceS)).Label(locales.RequestBodyType()).Style(style.NoShrink(true))
		}
		// Reading the bytes is a view of the same draft: the formats a
		// capture's readers used to offer, without leaving the Body tab.
		bodyFormat := func() {
			if d.bodyMode != "Raw" {
				return
			}
			headers := observeField(&d.composeHeaders)
			ui.DynamicOn(func() string {
				headers.Get()
				return draftBodyFormat(d)
			}, func(shown string) {
				uikit.Tip(uikit.ToolbarSelect(shown, func(m *ui.Menu) {
					for _, name := range []string{locales.Json(), locales.Text(), locales.Xml()} {
						m.Item(name).Checked(shown == name).OnClick(act(func() { a.setDraftBodyFormat(d, name) }))
					}
				}).Label(locales.ContentType()), locales.ContentType())
			})
		}
		reader := func() {
			if d.bodyMode != "Raw" {
				return
			}
			ui.DynamicOn(derive(func() string { return formats[min(max(d.bodyRead, 0), len(formats)-1)] }).Get, func(shown string) {
				uikit.Tip(uikit.ToolbarSelect(locales.ReadBodyAs()+": "+shown, func(m *ui.Menu) {
					for i, name := range formats {
						m.Item(name).Checked(i == d.bodyRead).OnClick(act(func() { d.bodyRead = i }))
					}
				}).Label(locales.ReadBodyAs()), locales.ReadBodyAsHelp())
			})
		}
		// The Format action and the text it formats follow the GraphQL tab
		// too: they are computed inside the row's own key, or a tab switch
		// would keep formatting the query while Variables shows.
		format := func(key bodyToolsKey) {
			text := &d.composeBody
			formatLabel := locales.FormatBody()
			formatHelp := locales.FormatBodyHelp()
			canFormat := key.mode == "Raw"
			if key.mode == "GraphQL" && key.graphqlTab == 1 {
				text = &d.graphql.Variables
				formatLabel, canFormat = locales.FormatGraphqlVariables(), true
			}
			query := key.mode == "GraphQL" && key.graphqlTab == 0
			if query {
				formatLabel, formatHelp = locales.FormatGraphQLQuery(), locales.FormatTheGraphqlDocumentWithout()
			}
			ui.Row().Disabled(!query && !canFormat).Children(func() {
				button := uikit.ToolbarButton(formatLabel, formatHelp, false).Children(func() {
					ui.Icon(formatIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
					// The narrow row has no room for the word; the tip has it.
					if radiosFit {
						uikit.Caption(locales.Format())
					}
				})
				button.OnClick(act(func() {
					if query {
						value, err := graphql.Format(d.graphql.Query)
						if err != nil {
							a.fail(locales.FormatGraphqlQuery(), err)
							return
						}
						d.graphql.Query, d.queryFor = value, ""
						return
					}
					// The text as it is now: the button is made once, the
					// editor is not.
					formatted, err := formatRequestJSON(*text)
					if err != nil {
						a.fail(formatLabel, err)
						return
					}
					if key.mode == "Raw" {
						d.bodyTextField().replace(formatted)
					} else if formatted != *text {
						d.graphql.Variables, d.varsFor = formatted, ""
					}
				}))
			})
		}
		// Raw keeps its view select immediately after the type control, and
		// Format closes the row: the same order Postman's Body row has, with
		// 4 between the controls as a toolbar keeps.
		ui.DynamicOn(observeValue(func() bodyToolsKey { return bodyToolsKey{mode: d.bodyMode, graphqlTab: d.graphqlTab} }).Get, func(key bodyToolsKey) {
			mode := key.mode
			// A select brings its own inset; a radio's mark is on the line itself.
			start := uikit.SpaceXS
			if radiosFit {
				start = uikit.PanelPadding
			}
			ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightTabs), style.NoShrink(true), style.Padding(0, uikit.SpaceXS, 0, start), style.Gap(uikit.SpaceXS), style.Align(style.Center)).Children(func() {
				typeRow()
				if mode != "None" {
					bodyFormat()
					reader()
					format(key)
				}
			})
		})
	}
	pane := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Ref(&a.editorReqPane)
	paneSize := a.workbench.layoutSize(pane.Size())
	pane.Children(func() {
		type editorTab struct {
			index     int
			protocol  string
			webSocket bool
		}
		tab := derive(func() editorTab {
			if *selected == composeTabBody || *selected == composeTabPreview {
				d.observeURL().Get()
			}
			current := *selected
			if current == composeTabPreview && a.isWebSocket(d) {
				current = composeTabHeaders
			}
			return editorTab{current, d.protocol, current == composeTabBody && a.isWebSocket(d)}
		})
		type tabInputs struct {
			url, headers, auth                      string
			body, scripts, settings, docs, original bool
			checks                                  request.Checks
			examples                                int
		}
		if d.headerText == nil {
			d.headerText = ui.NewSignal(d.composeHeaders)
		}
		if d.formChanges == nil {
			d.formChanges = ui.NewSignal(struct{}{})
		}
		send := d.observeSend()
		inputs := derive(func() tabInputs {
			if d.source != nil {
				send.Get()
				if d.tabState != nil {
					d.tabState.Get()
				}
			}
			d.headerText.Get()
			d.bodyTextField().observe().Get()
			d.formChanges.Get()
			return tabInputs{d.observeURL().Get(), requestHeaderCount(d, f), d.auth.Type,
				requestBodyHasContent(d), strings.TrimSpace(d.scriptText(false).observe().Get()) != "" || strings.TrimSpace(d.scriptText(true).observe().Get()) != "",
				!d.settings.IsZero(), strings.TrimSpace(d.description) != "", a.edited(f.id), d.checks, len(d.examples)}
		})
		views := ui.NewMemoFunc(func() []paneView {
			inputs.Get()
			return a.requestPaneViews(d, f)
		}, slices.Equal[[]paneView])
		// Fit the row to the measured pane once the divider settles.
		key, measured := paneWidth(paneSize, width)
		ui.DynamicOn(key, func(int) {
			width := measured()
			// The row follows the tab and the draft: a tab with actions of
			// its own (Body's format) adds More, and a view that appears as
			// the draft changes (Original, Scripts' dot) is a new row. The
			// editors below keep their own key, so the row remaking never
			// rebuilds them.
			ui.Dynamic(func() {
				state := tab.Get()
				items := views.Get()
				if state.index == composeTabPreview {
					items = slices.Insert(slices.Clone(items), 4, paneView{composeTabPreview, locales.RequestPreview(), "", false})
				}
				a.requestPaneHeader(selected, d, items, paneTools{format: -1, width: width})
			})
			// The pane follows the tab and the protocol: a protocol swaps
			// the whole editor for its own.
			ui.DynamicOn(tab.Get, func(state editorTab) {
				tab := state.index
				if tab == composeTabBody && !state.webSocket {
					bodyTools(width)
				}
				// Settings is one Scroll of its own: it keeps the pane's padding
				// inside, so its scroll bar sits at the pane's edge as VS Code's
				// does, rather than a side padding away from the divider.
				if tab == composeTabSettings {
					ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
						a.requestSettingsEditor(d)
					})
					return
				}
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM)).Children(func() {
					switch tab {
					case composeTabParams:
						a.paramsEditor(d)
					case composeTabPreview:
						a.requestPreview(d)
					case composeTabHeaders:
						a.headerEditor(d)
					case composeTabAuth:
						a.authEditor(d)
					case composeTabBody:
						if state.webSocket {
							a.webSocketMessagesEditor(d)
						} else {
							a.requestBodyEditor(d)
						}
					case composeTabScripts:
						a.requestScriptsEditor(d)
					case composeTabChecks:
						a.checksEditor(d)
					case composeTabExamples:
						a.examplesEditor(d)
					case composeTabDocs:
						a.requestDocsEditor(d)
					case composeTabOriginal:
						a.headersSide(f, 1, nil, false)
					case composeTabCookies:
						a.cookieView(f.reqHeader, false, &a.inspect.reveal[1], func() { a.saveFlowCookies(f) }, width)
					}
				})
			})
		})
		// The response pane's own row says how the draft relates to the last
		// attempt, so the request pane does not repeat it under the editor.
	})
}

// requestResponse is what came back: the result first, then the body with
// its own format, headers, cookies and timing, tied to the send that produced
// it.
func (a *app) requestResponse(d *requestDocument) {
	if d.protocol == "Socket.IO" {
		a.socketIOResponse(d)
		return
	}
	if d.protocol == "MQTT" {
		a.mqttResponse(d)
		return
	}
	if d.protocol == "gRPC" {
		a.grpcResponse(d)
		return
	}
	if d.protocol == "MCP" {
		a.mcpResponse(d)
		return
	}
	pane := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Ref(&a.editorRespPane)
	paneSize := a.workbench.layoutSize(pane.Size())
	pane.Children(func() {
		// The header fits the settled width, not each pointer position.
		widthKey, measured := paneWidth(paneSize, a.editorPaneWidthAt(pane, 100-d.requestPercent))
		send := d.observeSend()
		view := observeValue(func() responseViewKey {
			return responseViewKey{tab: d.responseTab, format: d.responseView, comparing: d.comparing,
				lastOpen: d.lastAttemptOpen, history: d.historyPick, noWrap: a.bodyNoWrap[0]}
		})
		ui.DynamicOn(func() responsePaneKey {
			return responsePaneKeyOf(send.Get(), view.Get(), widthKey())
		}, func(responsePaneKey) {
			if d.responseTab != resViewInsights {
				d.headerJump = insightJump{}
			}
			a.requestResponsePane(d, measured())
		})
	})
}

// responsePaneKey names what the response pane shows: the tab, whether the
// response is being compared or is still awaited, and the response itself, so
// the pane is made again when one arrives and kept as it is read otherwise.
type responsePaneKey struct {
	requestSendState
	responseViewKey
	width int
}

type responseViewKey struct {
	tab       int
	format    int
	noWrap    bool
	comparing bool
	lastOpen  bool
	history   int
}

func responsePaneKeyOf(send requestSendState, view responseViewKey, width int) responsePaneKey {
	// Asking to cancel changes the button, not the in-flight timer or reader.
	send.cancelling = false
	return responsePaneKey{send, view, width}
}

// requestResponsePane is what came back: the result first, then the body with
// its own format, headers, cookies and timing, tied to the send that produced
// it.
func (a *app) requestResponsePane(d *requestDocument, width float32) {
	outcome, detail := d.sendOutcome, d.composeResult
	if r := a.experiments.record(d.experimentID); r != nil && r.RunKey == d.sentRun && r.Outcome == "Network error" {
		outcome, detail = r.Outcome, r.Summary
	}
	ui.Show(derive(func() bool {
		d.observeURL().Get()
		return a.showsResponseCheckHint(d)
	}).Get, func() {
		a.responseCheckHint(d, width)
	})
	// Nothing came back yet, so the row says nothing about a response:
	// the pane's tabs already name what it would show.
	sum := responseSummary{}
	if r := d.response; r != nil {
		sum = sentSummaryOf(r, outcome)
	}
	if d.composeWaiting {
		sum.title = locales.Sending()
	}
	// The pane's actions that are not among the body's five tools wait
	// in ⋯; history stays on the bar as its own icon.
	var leftOut []action
	if d.source != nil && d.response != nil && !d.comparing {
		leftOut = append(leftOut, do("response.compare", locales.CompareWithSource(), func() { d.comparing = true }))
	}
	if d.response != nil {
		leftOut = append(leftOut, do("response.decode", locales.DecodeDialog(), func() {
			a.openDecoder(d.responseEditor, d.response.ResponseBody)
		}))
	}
	// A request's runs live in the right sidebar with Variables, Code and
	// Info, so the response keeps its full width. The icon is the way
	// there; without a send or a saved request there is nothing to read,
	// so it stays disabled rather than opening an empty list.
	history := do("response.history", locales.OpenRequestHistory(), func() { a.showRightSidebarRuns() }).
		when(d.assetID != "" || d.origin != nil || d.experimentID != 0, locales.NotSentYet())
	drawHistory := func(room *paneRoom) {
		if cursor := a.historyCursor(d); cursor.older != 0 && !d.comparing && !d.composeWaiting {
			if room.fits(uikit.HeightControlSmall) {
				cursor.buttons(d)
			} else {
				leftOut = append(leftOut, do("response.older", locales.OlderRun(), func() { d.selectRun(cursor.older) }))
			}
		}
		if !room.fits(uikit.HeightControlSmall) {
			leftOut = append(leftOut, history)
			return
		}
		b := uikit.ToolbarButton(history.label, history.label, false).
			Style(style.Width(uikit.HeightControlSmall), style.Height(uikit.HeightControlSmall), style.Padding(0),
				style.Radius(uikit.RadiusInner), style.Justify(style.Center), style.Align(style.Center))
		b.Disabled(!history.enabled)
		b.Children(func() { ui.Icon(sendHistoryIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline)) })
		b.OnClick(act(func() {
			if history.enabled {
				history.run()
			}
		}))
	}
	var view func(bool)
	var body func()
	if d.responseTab == resViewBody && d.response != nil && !d.composeWaiting && !d.responseBodyMissing() {
		view = func(compact bool) { a.responseViewMenu(d, compact) }
		body = func() { a.editorResponseBodyTools(d) }
	}
	// A body past the retained limit is a preview of a larger one. The
	// last-attempt row below carries the note when there is one; without
	// a send the header does, beside the status.
	previewLimited := d.response != nil && d.response.ResponseBodySize > maxBodyView
	sum.limited = previewLimited && !d.sentSet
	if len(d.composeTests) > 0 {
		passed, failed, skipped := d.checkCounts()
		sum.checks = fmt.Sprintf("%d/%d", passed, len(d.composeTests))
		sum.checksPassed = failed == 0 && skipped == 0
		sum.checksFailed = failed > 0
	}
	var saveResponse []action
	if d.response != nil {
		saveResponse = a.saveResponseActions(d, outcome)
	}
	tab := d.responseTab
	a.responsePaneHeader(&d.responseTab, sum,
		a.responseViews(&d.responseTab, d.response != nil,
			d.response != nil || len(d.composeReplies) > 0 || len(d.console) > 0),
		paneTools{format: -1, width: width, draw: drawHistory, view: view, body: body, saveResponse: saveResponse,
			saveResponseBuild: func() []action { return a.saveResponseActions(d, outcome) },
			overflow:          func(items []action) []action { return append(leftOut, items...) }})
	// Choosing a view leaves the comparison: it belongs to the response,
	// not to a tab.
	if d.comparing && d.responseTab != tab {
		d.comparing = false
	}
	var topic, lesson, change string
	var compare func()
	if !a.hideInsightHints && !d.comparing {
		change, compare = a.sendHint(d)
		if d.responseTab == resViewBody {
			topic, lesson = responseLesson(d.response)
		}
	}
	if d.experimentID != 0 && !d.composeWaiting {
		run := locales.RecordedRun(d.experimentID)
		if !d.sentAt.IsZero() {
			run += " · " + d.sentAt.Local().Format("15:04:05")
		}
		// Without a lesson row, share the run line instead of pushing the body down.
		ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightRow)).Children(func() {
			uikit.Tip(uikit.Meta(run).Style(style.Padding(0, uikit.SpaceL), style.SingleLine(true)),
				locales.RetainedResultFromThisExperiment())
			if lesson == "" && change != "" {
				hintButton(change, locales.CompareTwo()+" · "+change, lucide.GitCompare(), compare)
			}
		})
	}
	if !d.composeWaiting && outcome == "Checks failed" && sum.checksFailed {
		if d.responseTab == resViewTests {
			uikit.Caption(locales.RunnerFailureChecks()).Style(style.TextColor(style.Palette.Danger), style.Padding(uikit.SpaceXS, uikit.SpaceL))
		} else {
			uikit.LinkButton(locales.RunnerFailureChecks(), checkFailIcon).Style(style.TextColor(style.Palette.Danger), style.AlignSelf(style.Start)).OnClick(act(func() {
				d.comparing, d.responseTab, d.checksFilter = false, resViewTests, checksFailed
			}))
		}
	} else if !d.composeWaiting && outcome != "" && outcome != "Response received" {
		label := outcome
		switch outcome {
		case "Network error":
			label = locales.ReportNetwork()
		case "Timed out":
			label = locales.Timeout()
		case "Cancelled":
			label = locales.CancelledStatus()
		}
		if next, run := d.httpNextStep(); outcome == "HTTP error response" && run != nil {
			ui.Row().Style(style.Width(style.Fill), style.Padding(0, uikit.SpaceL), style.Align(style.Center), style.Gap(uikit.SpaceM)).Children(func() {
				meaning := statusMeaning(d.response.Status)
				uikit.Tip(uikit.Caption(meaning).Style(style.TextColor(style.Palette.Warning), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.Ellipsis("…")), meaning)
				uikit.LinkButton(next, openIcon).OnClick(act(run))
			})
		} else {
			uikit.Caption(label).Style(style.TextColor(style.Palette.Warning), style.Padding(uikit.SpaceXS, uikit.SpaceL))
		}
	}
	// One row says how the response relates to the draft: the last
	// attempt opens from the left; the draft's state and a truncated body
	// are short marks at the right, each with the whole sentence in its
	// tip. Three stacked lines spent the body's room on provenance.
	if d.sentSet && d.sent.Method != "" {
		ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
			label := derive(func() string {
				return locales.LastSend() + " · " + d.sent.Method + " " + draftTarget(d.sent.URL, d.observeURL().Get())
			}).Get

			// The face fits inside the row, and its chevron stands on the
			// line the rows above and the details below start at.
			open := d.lastAttemptOpen
			arrow := lucide.ChevronRight()
			if open {
				arrow = lucide.ChevronDown()
			}
			attempt := uikit.ToolbarButton(locales.LastSendDetails(), locales.ShowTheFullDraftUrl(), false).Value(label).Expanded(open).
				Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Height(uikit.HeightControlSmall), style.Radius(uikit.RadiusInner),
					style.Padding(0, uikit.SpaceXS), style.MarginStart(-uikit.SpaceXS), style.Gap(uikit.SpaceS)).Children(func() {
				ui.Icon(arrow).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.NoShrink(true))
				uikit.Caption(label).Style(style.SingleLine(true), style.MinWidth(0), style.Ellipsis("…"))
			})
			attempt.OnClick(act(func() { d.lastAttemptOpen = !d.lastAttemptOpen }))
			diff := ui.NewSignal(d.changedSinceSend())
			d.sentDiff = diff
			ui.OnCleanup(func() {
				if d.sentDiff == diff {
					d.sentDiff = nil
				}
			})
			ui.Show(diff.Get, func() {
				uikit.Caption(locales.DraftChangedNotSent()).Style(style.TextColor(style.Palette.Warning))
			}, func() {
				if !d.composeWaiting {
					uikit.Tip(uikit.Meta(locales.DraftMatchesLastAttempt()),
						locales.TheDraftSnapshotMatchesVariables())
				}
			})
			if previewLimited {
				uikit.Tip(uikit.Caption(locales.PreviewLimited()).Style(style.TextColor(style.Palette.TextMuted)),
					locales.PreviewLimitedTo8Mib())
			}
		})
	}
	rest := func() {
		if outcome == "Cancelled" && (d.response != nil || len(d.composeReplies) > 0 || d.responseTab == resViewConsole) {
			ui.Column().Style(style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM)).Children(func() { a.cancelledResult(d) })
		} else if outcome == "Network error" && d.response != nil || outcome == request.StagePostResponseScript || outcome == "Timed out" && d.response != nil {
			a.sendFailureLine(d, outcome, detail)
		}
		if d.response == nil && len(d.composeReplies) == 0 && len(d.console) == 0 {
			// Nothing has come back yet: the empty state says what to do, and
			// the tabs wait for something to read.
			a.responseBody(d, width)
			return
		}
		if d.comparing {
			a.responseBody(d, width)
			a.responseProvenance(d)
			return
		}
		if lesson != "" {
			responseHint(lesson, func() {
				d.headerJump = insightJump{topic: topic, back: func() { d.responseTab = resViewBody }}
				d.responseTab = resViewInsights
			}, change, compare)
		}
		a.responseBody(d, width)
	}
	if !d.sentSet || d.sent.Method == "" || !d.lastAttemptOpen {
		rest()
		return
	}
	// The details may be taller than a short pane: they scroll with the body
	// instead of squeezing it to nothing.
	uikit.FillScroll(ui.ScrollView(), 0, func() {
		ui.Column().Style(style.Padding(uikit.SpaceM, uikit.SpaceL), style.MarginTop(uikit.SpaceXS), style.Gap(uikit.SpaceM), style.Background(uikit.P.Window)).Children(func() {
			uikit.Meta(locales.LastAttempt(d.sentAt.Local().Format("15:04:05"), d.sent.Method))
			ui.Row().Style(style.Gap(uikit.SpaceXS), style.Align(style.Start)).Children(func() {
				uikit.Body(d.sent.Method + " " + d.sent.URL).Label(locales.LastSentDraftUrl()).Selectable().Style(style.Shrink(1))
				a.unicodeMarker("last-sent-url", d.sent.URL, false)
			})
			uikit.Meta(locales.DraftSnapshotVariablesScriptsRedirects())
			if d.response != nil {
				uikit.Meta(locales.ResponseFromTime(d.response.At.Local().Format("15:04:05")))
			}
		})
		ui.Column().Style(uikit.FillHeight(fillListHeight)).Children(rest)
	})
}

func (a *app) cancelledResult(d *requestDocument) {
	uikit.Body(locales.WaitingCancelledTheServerMay()).Style(style.TextColor(style.Palette.Text))
	ui.Collapsible("Technical details", bindField(&d.sendDetails), func() {
		uikit.Meta(d.composeResult).Selectable().Style(style.Width(style.Fill))
	})
}

// sendFailureOf is the classified error the response pane explains. A
// retained experiment keeps only the error's text, so that is classified
// again when the document has no typed failure of its own.
func (a *app) sendFailureOf(d *requestDocument) *sendFailure {
	if d.sendFailure != nil {
		return d.sendFailure
	}
	if strings.TrimSpace(d.composeResult) == "" {
		return nil
	}
	f := &sendFailure{kind: classifySendErrorText(d.composeResult), raw: d.composeResult}
	if u, err := url.Parse(d.sent.URL); err == nil {
		f.host = cleanSendHost(u.Hostname())
	}
	return f
}

// sendFailurePanel answers a send that never got a response: what could not be
// reached, the certificate exception when that is the cause, and the Console
// for the exchange in full.
func (a *app) sendFailurePanel(d *requestDocument) {
	f := a.sendFailureOf(d)
	if f == nil {
		uikit.Body(d.sendOutcome).Style(style.TextColor(style.Palette.Warning))
		uikit.Body(d.composeResult).Style(style.TextColor(style.Palette.Text)).Selectable().Style(style.Width(style.Fill))
		return
	}
	// A transport failure has no message of its own worth showing; the
	// classifier's sentence does. A script or request setup failure names the
	// cause, and the sentence would hide it.
	transport := d.sendOutcome == "Network error" || d.sendOutcome == "Timed out"
	text := f.sentence()
	if !transport && strings.TrimSpace(d.composeResult) != "" {
		text = d.composeResult
	}
	ui.Column().Style(style.MaxWidth(560), style.Width(style.Fill), style.Gap(uikit.SpaceM)).Children(func() {
		if !transport && d.sendOutcome != "" {
			uikit.Body(d.sendOutcome).Style(style.TextColor(style.Palette.Warning))
		}
		uikit.Tip(uikit.Callout(uikit.CalloutDanger, text, nil), f.raw).Style(style.Width(style.Fill))
		ui.Row().Style(style.Wrap(true), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
			switchable := func() bool { return f.tls() && f.host != "" }
			ui.Show(derive(func() bool { return switchable() && !a.inspectionConfig().AllowsUntrusted(f.host) }), func() {
				uikit.SecondaryButton(locales.AllowUntrustedCertificateFor(f.host), lucide.ShieldAlert()).OnClick(act(func() { a.allowUntrustedHost(f.host) }))
			})
			ui.Show(derive(func() bool {
				return transport && !requestURLNeedsHost(d.observeURL().Get()) && (!switchable() || a.inspectionConfig().AllowsUntrusted(f.host))
			}),

				func() {
					uikit.SecondaryButton(locales.SendAgain(), sendIcon).OnClick(act(func() { a.sendComposed() }))
				})
			a.sendFailureActions(d, f)
		})
	})
}

// sendFailureLine is the same explanation where a response arrived but the
// send still did not finish, as a failed post-response script does. The
// response stays below it, so this is one line rather than a card.
func (a *app) sendFailureLine(d *requestDocument, outcome, detail string) {
	f := a.sendFailureOf(d)
	text, tip := cmp.Or(detail, outcome), strings.TrimSpace(outcome+": "+detail)
	if f != nil && f.kind != sendErrorOther {
		text = f.sentence()
	}
	if f != nil {
		tip = f.raw
	}
	uikit.Tip(uikit.Callout(uikit.CalloutDanger, text, func() {
		a.sendFailureActions(d, f)
	}), tip).Style(style.Padding(uikit.SpaceM, uikit.SpaceL)).Style(style.Width(style.Fill))
}

// sendFailureActions are the actions every failed send offers: the Console
// that keeps the error and what its scripts printed, and the error itself on
// the clipboard.
func (a *app) sendFailureActions(d *requestDocument, f *sendFailure) {
	if f != nil && (d.sendOutcome == "Network error" || d.sendOutcome == "Timed out") {
		switch {
		case f.kind == sendErrorDNS:
			uikit.LinkButton(locales.CheckRequestHost(), globeIcon).OnClick(act(d.checkTarget))
		case f.tls():
			uikit.LinkButton(locales.ReviewRequestTLS(), lockIcon).OnClick(act(func() { d.composeTab = composeTabSettings }))
		case f.kind == sendErrorTimeout:
			uikit.LinkButton(locales.ReviewRequestTimeout(), clockIcon).OnClick(act(func() { d.composeTab = composeTabSettings }))
		}
	}
	uikit.SecondaryButton(locales.OpenConsole(), terminalIcon).OnClick(act(func() {
		d.comparing = false
		d.responseTab = resViewConsole
	}))
	if f != nil {
		uikit.RowIconButton(locales.CopyError(), locales.CopyError(), copyIcon).OnClick(act(func() {
			ui.Current().WriteClipboard(f.raw)
		}))
	}
}

func (d *requestDocument) checkTarget() {
	d.composeTab = composeTabParams
	d.urlInput.Focus()
}

func (d *requestDocument) httpNextStep() (string, func()) {
	if d.response == nil {
		return "", nil
	}
	switch d.response.Status {
	case 401:
		return locales.CheckRequestCredentials(), func() { d.composeTab = composeTabAuth }
	case 403:
		return locales.CheckRequestPermissions(), func() { d.composeTab = composeTabAuth }
	case 404:
		return locales.CheckRequestPath(), d.checkTarget
	case 415:
		return locales.CheckRequestType(), func() { d.composeTab = composeTabHeaders }
	case 429:
		return locales.CheckRetryAfter(), func() { d.comparing, d.responseTab = false, resViewHeaders }
	case 500:
		return locales.InspectServerTiming(), func() { d.comparing, d.responseTab = false, resViewTiming }
	}
	return "", nil
}

// responseProvenance says when the response arrived and whether the capture it
// came from was rewritten by sending it again.
func (a *app) responseProvenance(d *requestDocument) {
	if d.response == nil || d.sentSet && !d.comparing {
		return
	}
	provenance := locales.ResponseFromTime(d.response.At.Local().Format("15:04:05"))
	uikit.Tip(uikit.Meta(provenance).Style(style.Padding(uikit.SpaceM, uikit.SpaceL)),
		locales.RedirectsCookiesAndProxyRules())
}

// responseBody shows the chosen view of the last response.
func (a *app) responseBody(d *requestDocument, width float32) {
	if d.responseTab == resViewConsole {
		runConsole(d.console)
		return
	}
	if d.response == nil && len(d.composeReplies) == 0 {
		if !d.composeWaiting && d.sendOutcome == "" {
			a.responseNextSteps(d)
			return
		}
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(uikit.SpaceXL), style.Gap(uikit.SpaceXS)).Children(func() {
				if d.composeWaiting {
					uikit.Spinner(locales.WaitingForRequestResult())
					if !d.sentAt.IsZero() {
						c := ui.Current()
						elapsed := ui.NewSignal("")
						var tick, cancel func()
						tick = func() {
							elapsed.Set(locales.ClientElapsedTime(c.Now().Sub(d.sentAt).Truncate(time.Second).String()))
							cancel = c.After(time.Second, tick)
						}
						tick()
						ui.OnCleanup(func() { cancel() })
						uikit.Meta(elapsed.Get)
					}
					if budget := a.sendBudget(d.sent); budget > 0 {
						uikit.Hint(locales.WaitingResponseTimeout(int(budget.Seconds())))
					} else {
						uikit.Hint(locales.WaitingForResponseNoRequest())
					}
				} else if d.sendOutcome == "Cancelled" {
					a.cancelledResult(d)
				} else {
					a.sendFailurePanel(d)
				}
				if d.composeWaiting || d.sendOutcome == "Timed out" {
					uikit.Meta(locales.CancellingDoesNotUndoServer())
				}
			})
		})
		return
	}
	if d.comparing {
		a.responseCompare(d)
		return
	}
	switch d.responseTab {
	case resViewBody:
		var responseFocus ui.Element
		outline := outlineTarget{key: "draft:response", kind: outlineJSON,
			crumbs: &a.responseCrumbs, focus: func() { responseFocus.Focus() }}
		body := strings.Join(d.composeReplies, "\n\n")
		if len(d.composeExchanges) > 0 {
			body = webSocketTranscript(d.composeExchanges)
		}
		if d.response != nil {
			body = d.response.ResponseBody
		}
		if d.responseBodyMissing() {
			emptyBodyHint()
			return
		}
		if r := d.response; r != nil && d.responseBinary() && !d.responseStructured() && !d.responseAutoPreview() &&
			d.responseFormat() != "Hex" && d.responseFormat() != "Base64" && d.responseFormat() != "Preview" {
			a.responseHex(d, body)
			return
		}
		if d.responseStructured() {
			r := d.response
			d.structured.view(a, inspectionBody{r.ResponseBody, r.ResponseBodyFile, r.ResponseBodyError, r.ResponseBodySize}, r.ResponseHeader.Get("Content-Type"), !a.bodyNoWrap[0])
			return
		}
		if d.responseView == 0 && d.responseAutoPreview() {
			a.responsePreview(d, body)
			return
		}
		switch d.responseFormat() {
		case "Hex":
			a.responseHex(d, body)
		case "Base64":
			a.responseBase64(d, body)
		case "Preview":
			a.responsePreview(d, body)
		default:
			if d.responseEditor == nil {
				value := jsontext.Value(body)
				isJSON := d.responseFormat() != "Raw" && value.Indent(jsontext.WithIndent("  ")) == nil
				if isJSON {
					body = string(value)
				}
				buf := editor.NewBuffer(body)
				if isJSON {
					buf.SetLanguage(editor.LanguageNamed("json"))
				}
				d.responseEditor = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, Label: locales.ResponseBody(),
					RenderFindBar: func(bar ui.Element, find *editor.FindBar) { a.bodyFindBar(bar, find, 0) }}
			}
			d.responseEditor.SoftWrap = !a.bodyNoWrap[0]
			a.bodyMenu(d.responseEditor, outline.crumbs, outline.key, jsonCrumbSource{}, sourceResponseJSON, d, nil)
			a.outlineEditor(d.responseEditor, outline, func() {
				requestCodeEditor(d.responseEditor, &responseFocus)
			})
		}
	case resViewContract:
		if d.response == nil {
			uikit.Hint(locales.NoResponseYet()).Style(style.Padding(uikit.SpaceL))
			return
		}
		a.contractView(fmt.Sprintf("send:%d:%s:%d", d.response.ID, d.response.URL, d.response.Status), a.captureExchange(d.response))
	case resViewInsights:
		a.responseInsights(d.response, width, d.headerJump)
	case resViewHeaders:
		if d.response == nil {
			uikit.Hint(locales.NoResponseYet()).Style(style.Padding(uikit.SpaceL))
			return
		}
		headers := d.response.ResponseHeader
		query := ui.NewSignal(d.headerSearch)
		d.headerSearch = ""
		links := responseLinks(d.response, func(target insightJump) {
			d.headerSearch = query.Peek()
			d.headerJump = target
			d.headerJump.back = func() { d.responseTab = resViewHeaders }
			d.responseTab = resViewInsights
		})
		reveal := bindField(&d.headerReveal)
		matches := func() http.Header {
			return matchingHeaders(headers, query.Get(), reveal.Get())
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Row().Style(style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
				uikit.SearchField(query, locales.SearchResponseHeaders(), locales.SearchResponseHeaders()).Style(style.Grow(1), style.MinWidth(0))
				uikit.Meta(func() string { return locales.ResponseHeadersCount(headerLineCount(matches())) }).Style(style.FontFeatures("tnum"))
				uikit.RowIconButton(locales.ProtocolInsights(), locales.ProtocolInsights(), layersIcon).OnClick(act(func() { d.responseTab = resViewInsights }))
				if hasSensitiveHeader(headers) {
					ui.DynamicOn(reveal.Get, func(shown bool) {
						label, name, visibilityIcon := locales.Reveal(), locales.RevealCredentials(), eyeIcon
						if shown {
							label, name, visibilityIcon = locales.Hide(), locales.HideCredentials(), hideIcon
						}
						uikit.Tip(uikit.CompactButton(label, visibilityIcon).Label(name), locales.CredentialsAreMaskedSoA()).
							OnClick(func() { reveal.Set(!shown) })
					})
				}
			})
			ui.Dynamic(func() {
				rows, shown := matches(), reveal.Get()
				if len(rows) == 0 {
					note := locales.NoMatches()
					if query.Get() == "" {
						note = locales.NoHeadersRecorded()
					}
					uikit.Hint(note).Style(style.Padding(uikit.SpaceL))
					return
				}
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
					a.headerTable(rows, headerContext{status: d.response.Status}, shown, "sent-response", sourceResponseHeader, links)
				})
			})
		})
	case resViewCookies:
		a.responseCookies(d)
	case resViewTiming:
		ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM)).Children(func() {
			if d.response == nil {
				uikit.Hint(locales.NoResponseYet())
				return
			}
			index := a.sentFlowIndex(d)
			ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceM)).Children(func() {
				total := locales.ClientElapsedTime(responseDuration(d.response.Millis))
				if index < 0 {
					total = locales.TotalMsBytes(d.response.Millis, humanBytes(d.response.Bytes))
				}
				uikit.Meta(total).Style(style.Grow(1))
				uikit.CompactButton(locales.InspectTimingInCapture(), captureIcon).Disabled(index < 0).OnClick(act(func() {
					i := a.sentFlowIndex(d)
					if i < 0 {
						return
					}
					a.inspectCapture(a.flows[i].id)
					a.syncDetail()
					a.inspect.pane, a.inspect.ready = inspectorSplit, true
					a.inspect.tab[1] = resViewTiming
				}))
			})
			if index < 0 {
				uikit.Meta(locales.ThisSendSWireCapture())
				uikit.PaneScroll().Style(style.Grow(1), style.MinHeight(0), style.Gap(uikit.SpaceXS)).Children(func() {
					serverTiming(d.response.ResponseHeader, d.response.ResponseTrailer)
				})
			} else {
				a.timingView(a.flows[index])
			}
		})
	case resViewTests:
		a.checksView(d)
	}
}

func (a *app) responseNextSteps(d *requestDocument) {
	viewport := ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Align(style.Center), style.Padding(uikit.SpaceM))
	size := viewport.Size()
	viewport.Children(func() {
		ui.Column().Style(style.MinHeight(func() float32 { return max(0, size.Get().Height-2*uikit.SpaceM) }),
			style.Width(style.Fill), style.MaxWidth(uikit.WidthWide+2*uikit.SpaceM), style.Justify(style.Center), style.Gap(uikit.SpaceXS)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceM), style.Padding(0, uikit.SpaceM, uikit.SpaceXS, uikit.SpaceM)).Children(func() {
				uikit.BodyStrong(locales.RequestActions())
				ui.Box().Style(style.Grow(1), style.Height(uikit.HairlineWidth), style.Background(style.Palette.Border))
			})
			step := func(label string, icon *ui.SVG, id string) {
				uikit.NextStepRow(label, icon, keybindingOf(id).String()).OnClick(func() { a.runAction(id) })
			}
			ui.Show(derive(func() bool {
				return a.page == pageRequest && d.protocol == "" && requestURLNeedsHost(d.observeURL().Get())
			}), func() {
				step(locales.FocusRequestURL(), lucide.Link2(), "view.primary")
				step(locales.ImportCenter(), lucide.FileUp(), "collection.import")
			}, func() {
				step(locales.ResponseEmptySend(), sendIcon, "request.send")
				uikit.NextStepRow(locales.ResponseEmptySendCheck(), checkIcon, "").OnClick(act(func() {
					a.sendComposed()
					d.composeTab = composeTabChecks
				}))
			})
			step(locales.ResponseEmptyCapture(), captureIcon, "go.live")
		})
	})
}

// showsResponseCheckHint reports whether a successful saved HTTP send has no
// checks or post-response tests yet, and the person has not dismissed the
// hint for that request this session.
func (a *app) showsResponseCheckHint(d *requestDocument) bool {
	if d == nil || d.savedKey == "" || d.protocol != "" ||
		d.composeWaiting || !d.sentSet || d.response == nil || d.sendFailure != nil || a.isWebSocket(d) {
		return false
	}
	if d.response.Status == 0 || d.checks != (request.Checks{}) || len(d.composeTests) > 0 {
		return false
	}
	return !a.checkHintDismissed[d.savedKey]
}

// responseCheckHint is the one next step after such a send: add a status check
// for the response, keep it as an example, or dismiss the line.
func (a *app) responseCheckHint(d *requestDocument, width float32) {
	// The row takes the pane's measured width: inside a Show, a Fill width
	// has no parent width to fill and would lay the line out at nothing.
	ui.Row().Style(style.Width(width), style.Height(uikit.HeightRow), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceS), style.Align(style.Center)).Children(func() {
		uikit.Body(locales.AddCheckForResponse()).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		uikit.LinkButton(locales.AddCheck(), plusIcon).OnClick(act(func() {
			d.composeTab = composeTabChecks
			if d.response.Status != 0 {
				d.checks.Status = strconv.Itoa(d.response.Status)
			}
			// The new check, not the response result: the field is what the
			// person came here to fill in. The Checks tab builds it next frame.
			d.checksFocus = true
		}))
		uikit.LinkButton(locales.SaveAsExample(), exampleIcon).OnClick(act(func() { a.saveExample(d) }))
		uikit.RowIconButton(locales.DismissNotification(), locales.DismissNotification(), closeIcon).OnClick(act(func() {
			if a.checkHintDismissed == nil {
				a.checkHintDismissed = map[string]bool{}
			}
			a.checkHintDismissed[d.savedKey] = true
		}))
	})
}

// The Checks tab's filters: all results, then one kind on its own.
const (
	checksAll = iota
	checksPassed
	checksFailed
	checksSkipped
)

func (d *requestDocument) checkCounts() (passed, failed, skipped int) {
	for _, result := range d.composeTests {
		switch {
		case result.Skipped:
			skipped++
		case result.Pass:
			passed++
		default:
			failed++
		}
	}
	return passed, failed, skipped
}

func (a *app) checksView(d *requestDocument) {
	passed, failed, skipped := d.checkCounts()
	labels := []string{
		locales.AllChecks(len(d.composeTests)),
		locales.PassedChecks(passed),
		locales.FailedChecks(failed),
	}
	if skipped > 0 {
		labels = append(labels, locales.SkippedChecks(skipped))
	}
	if d.checksFilter >= len(labels) {
		d.checksFilter = checksAll
	}
	filter := bindField(&d.checksFilter)
	query := ui.NewSignal("")
	ui.Row().Style(style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center), style.Wrap(true)).Children(func() {
		uikit.SearchField(query, locales.SearchCheckResults(), locales.SearchCheckResults()).Style(style.Grow(1), style.Basis(uikit.WidthNarrow), style.MinWidth(0))
		uikit.LinkButton(locales.EditChecks(), editIcon).OnClick(act(func() { d.composeTab = composeTabChecks }))
		uikit.LinkButton(locales.PostResponseScript(), scriptsIcon).OnClick(act(func() {
			d.composeTab, d.scriptTab = composeTabScripts, 1
		}))
	})
	ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
		uikit.TabStrip(func() { uikit.Tabs(filter, "", labels...) }).Style(style.Grow(1), style.Height(style.Fill))
		if failed > 0 {
			uikit.Tip(uikit.CompactButton(locales.SendAgain(), sendIcon).Style(style.Height(uikit.HeightControl)), locales.RerunFailedChecksTip()).
				OnClick(act(func() { a.rerunFailedChecks() }))
		}
	})
	ui.Dynamic(func() {
		kind, q := filter.Get(), strings.ToLower(strings.TrimSpace(query.Get()))
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM)).Children(func() {
			if len(d.composeTests) == 0 {
				uikit.Hint(locales.NoAssertionsAddResponseChecks())
				return
			}
			shown := 0
			for _, result := range d.composeTests {
				if !checksFilterShows(kind, result) || q != "" && !strings.Contains(strings.ToLower(result.Name), q) && !strings.Contains(strings.ToLower(result.Error), q) {
					continue
				}
				testResultRow(result, a.openTestDiff)
				shown++
			}
			if shown == 0 {
				if q != "" {
					uikit.Hint(locales.NoMatches())
					return
				}
				switch kind {
				case checksPassed:
					uikit.Hint(locales.NoPassedChecks())
				case checksFailed:
					uikit.Hint(locales.NoFailedChecks())
				case checksSkipped:
					uikit.Hint(locales.NoSkippedChecks())
				}
			}
		})
	})
}

// checksFilterShows reports whether one assertion belongs under a filter.
// Skipped results are their own kind, so they are neither passed nor failed.
func checksFilterShows(filter int, result request.TestResult) bool {
	switch filter {
	case checksPassed:
		return result.Pass && !result.Skipped
	case checksFailed:
		return !result.Pass && !result.Skipped
	case checksSkipped:
		return result.Skipped
	default:
		return true
	}
}

// rerunFailedChecks sends the request again after a failed assertion. Every
// assertion of that send is shown: one that passed before can fail now, and
// a results panel must never hide it.
func (a *app) rerunFailedChecks() {
	d := a.requestDocument
	if d == nil || d.composeWaiting {
		return
	}
	if slices.ContainsFunc(d.composeTests, func(test request.TestResult) bool { return !test.Pass && !test.Skipped }) {
		a.sendComposed()
	}
}

// testResultRow is one assertion: its mark and name, and why a failed one
// failed beneath. A failed assertion with a diff offers the comparison.
func testResultRow(result request.TestResult, showDiff func(request.TestResult)) {
	mark, color := "✓", style.Palette.Success
	switch {
	case result.Skipped:
		mark, color = "–", style.Palette.TextMuted
	case !result.Pass:
		mark, color = "✗", style.Palette.Danger
	}
	name := mark + " " + result.Name
	if result.Skipped {
		name = locales.SkippedNamed(name)
	}
	ui.Column().Style(style.Gap(uikit.SpaceHair)).Children(func() {
		ui.Row().Style(style.Gap(uikit.SpaceS), style.Align(style.Center)).Children(func() {
			uikit.Body(name).Style(style.TextColor(color)).Style(style.Grow(1)).Style(style.MinWidth(0))
			if !result.Pass && result.HasDiff && showDiff != nil {
				uikit.LinkButton(locales.ShowDiff(), compareIcon).OnClick(act(func() { showDiff(result) }))
			}
		})
		if !result.Pass && !result.Skipped && (result.Expected != "" || result.Actual != "") {
			actual := result.Actual
			if actual == "" {
				// A diff means both sides exist, so an empty side is a real
				// empty value. Only an error without a comparison means the
				// value was not there.
				if result.Error != "" && !result.HasDiff {
					actual = locales.MissingValue()
				} else {
					actual = `""`
				}
			}
			uikit.Meta(locales.ExpectedReceived(oneLine(result.Expected), oneLine(actual))).
				Style(style.Padding(0, 0, 0, uikit.SpaceL), style.SingleLine(true))
		}
		if result.Error != "" {
			uikit.Meta(result.Error).Style(style.Padding(0, 0, 0, uikit.SpaceL)).Selectable()
		}
	})
}

func runConsole(entries []request.ConsoleMessage) {
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceM)).Children(func() {
		if len(entries) == 0 {
			uikit.Hint(locales.NoOutputCallConsoleLog())
		}
		for _, entry := range entries {
			color := style.Palette.Text
			if entry.Kind == "error" {
				color = style.Palette.Danger
			}
			uikit.DataBody(entry.Phase + " · " + entry.Kind + " · " + entry.Text).Style(style.TextColor(color)).Selectable().Style(style.Width(style.Fill))
		}
	})
}

// responseCompare fills the response area with the last send beside the
// capture it came from, and puts the response tabs back when it closes.
func (a *app) responseCompare(d *requestDocument) {
	ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
		back := uikit.ToolbarButton(locales.BackToResponse(), locales.BackToTheResponse(), false).
			Style(style.Height(uikit.HeightControlSmall), style.Radius(uikit.RadiusInner), style.Padding(0, uikit.SpaceXS), style.MarginStart(-uikit.SpaceXS), style.Gap(uikit.SpaceXS)).Children(func() {
			ui.Icon(backIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
			uikit.Caption(locales.BackToResponse())
		})
		back.OnClick(act(func() { d.comparing = false }))
		uikit.Meta(locales.ComparingWithTheSourceCapture())
	})
	if d.source == nil || d.response == nil {
		uikit.Hint(locales.TheSourceCaptureIsNo()).Style(style.Padding(uikit.SpaceL))
		return
	}
	r := d.response
	right := flow{method: r.Method, path: r.URL, url: r.URL, status: r.Status, millis: r.Millis,
		reqBody: r.RequestBody, reqSize: r.RequestBodySize, reqHeaders: request.HeaderBlock(r.RequestHeader),
		resBody: r.ResponseBody, resSize: r.ResponseBodySize, resBinary: r.ResponseBodyBinary, resHeaders: request.HeaderBlock(r.ResponseHeader)}
	if r.RequestBodySize > len(r.RequestBody) {
		right.reqError = locales.PreviewLimitedTo8Mib2()
	}
	if r.ResponseBodySize > len(r.ResponseBody) {
		right.resError = locales.PreviewLimitedTo8Mib2()
	}
	uikit.Meta(locales.LastSendClientRequestAnd()).Style(style.Padding(uikit.SpaceXS, uikit.SpaceL))
	d.comparison.compare(*d.source, right, [2]string{locales.CaptureNumber(d.sourceFlow), locales.LastSent()}, &a.diffSplit, nil, nil)
}

// responseCookies lists what the response asked the client to store.
func (a *app) responseCookies(d *requestDocument) {
	if d.response == nil {
		uikit.Hint(locales.NoResponseYet()).Style(style.Padding(uikit.SpaceL))
		return
	}
	a.cookieView(d.response.ResponseHeader, true, &d.cookieReveal, nil, a.editorPaneWidthAt(a.editorRespPane, 100-d.requestPercent))
}

// responseFormat names the response body's selected representation.
func (d *requestDocument) responseFormat() string {
	// A cancelled or failed subscription can have partial replies without
	// an HTTP response. Its transcript is already text.
	if d.response == nil {
		return "Raw"
	}
	formats, _ := responseFormatsOf(d)
	if d.responseView < 0 || d.responseView >= len(formats) {
		return formats[0]
	}
	return formats[d.responseView]
}

// responseStructured reports whether the response is read by the structured
// inspector: Auto with a detected format, or that format chosen explicitly.
func (d *requestDocument) responseStructured() bool {
	r := d.response
	if r == nil {
		return false
	}
	detected := inspect.BodyFormat(r.ResponseHeader.Get("Content-Type"))
	if detected == "" {
		return false
	}
	return d.responseView == 0 || d.responseFormat() == detected
}

// responseAutoPreview reports whether Auto shows an image response as its
// picture: an image content type whose bytes were decoded and are present.
func (d *requestDocument) responseAutoPreview() bool {
	r := d.response
	if r == nil || d.responseView != 0 || r.ResponseBodyBinary || r.ResponseBody == "" {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.ResponseHeader.Get("Content-Type"))), "image/")
}

// responsePreview shows an image response as a picture, or says why this body
// has no preview and offers the text and hex views.
func (a *app) responsePreview(d *requestDocument, body string) {
	r := d.response
	if r == nil {
		return
	}
	if d.responseBinary() {
		a.responseBinaryHeader(d, body)
	}
	ct := r.ResponseHeader.Get("Content-Type")
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(ct)), "image/") {
		if d.responseImageBody != body {
			d.responseImageBody, d.responseImageErr, d.responseImageBmp = body, "", nil
			bmp, err := decodePreviewImage([]byte(body))
			if err != nil {
				if tooLarge, ok := errors.AsType[imageTooLargeError](err); ok {
					d.responseImageErr = locales.ImagePreviewTooLarge(tooLarge.width, tooLarge.height, previewImagePixels>>20)
				} else {
					d.responseImageErr = locales.CannotDecodeImage(err.Error())
				}
			} else {
				d.responseImageBmp = bmp
			}
		}
		a.imagePreviewView(d.responseImageBmp, d.responseImageErr,
			func() { d.responseView = responseFormatIndex("Pretty") },
			func() { d.responseView = responseFormatIndex("Hex") })
		return
	}
	uikit.Hint(locales.NoPreviewFor(cmp.Or(ct, "this body"))).Style(style.Padding(uikit.SpaceXL))
	uikit.SecondaryButton(locales.ShowAsText(), lucide.FileText()).Style(style.Margin(0, uikit.SpaceL)).OnClick(act(func() {
		d.responseView = responseFormatIndex("Pretty")
	}))
	uikit.SecondaryButton(locales.ShowAsHex(), lucide.Binary()).Style(style.Margin(0, uikit.SpaceL)).OnClick(act(func() {
		d.responseView = responseFormatIndex("Hex")
	}))
}

// responseFormatIndex is a response format's place in the menu, for the views
// that switch to it.
func responseFormatIndex(name string) int {
	if at := slices.Index(responseFormats, name); at >= 0 {
		return at
	}
	return 0
}

// responseBinary reports whether the last response's bytes are not text the
// viewer may format: a binary content type, bytes that are not valid UTF-8,
// NULs, or a response whose Content-Encoding could not be undone.
func (d *requestDocument) responseBinary() bool {
	r := d.response
	if r == nil {
		return false
	}
	return r.ResponseBodyBinary || inspect.BinaryContentType(r.ResponseHeader.Get("Content-Type")) ||
		!utf8.ValidString(r.ResponseBody) || strings.ContainsRune(r.ResponseBody, 0)
}

// responseHex fills the response body with a hex dump, with the binary summary
// above it so the reader knows what the bytes are and can save them.
func (a *app) responseHex(d *requestDocument, body string) {
	if r := d.response; r != nil && d.responseBinary() {
		a.responseBinaryHeader(d, body)
	}
	rows := hexRows(body, "")
	if len(rows) == 0 {
		uikit.Hint(locales.EmptyBody()).Style(style.Padding(uikit.SpaceL))
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		for _, i := range rows {
			uikit.DataMeta(hexLine(body, i)).Style(style.TextColor(style.Palette.Text),
				style.Padding(uikit.SpaceXS, uikit.SpaceL), style.SingleLine(true))
		}
	})
}

// responseBase64 fills the response body with its exact bytes as Base64,
// available for text and binary bodies alike.
func (a *app) responseBase64(d *requestDocument, body string) {
	if r := d.response; r != nil && d.responseBinary() {
		a.responseBinaryHeader(d, body)
	}
	text := base64Text(&d.responseB64, body)
	rows := base64Rows(text)
	if rows == 0 {
		uikit.Hint(locales.EmptyBody()).Style(style.Padding(uikit.SpaceL))
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		for i := range rows {
			uikit.DataMeta(base64Line(text, i)).Style(style.TextColor(style.Palette.Text),
				style.Padding(uikit.SpaceXS, uikit.SpaceL), style.SingleLine(true))
		}
	})
}

// responseBinaryHeader names a binary response: its size and content type, the
// encoding that was not undone when that is why, and the exact bytes' save
// action.
func (a *app) responseBinaryHeader(d *requestDocument, body string) {
	r := d.response
	if r == nil {
		return
	}
	size := max(r.ResponseBodySize, len(body))
	contentType := cmp.Or(r.ResponseHeader.Get("Content-Type"), locales.BinaryBodyUnknownContentType())
	ui.Row().Style(style.Align(style.Center), style.Gap(uikit.SpaceM), style.Padding(uikit.SpaceXS, uikit.SpaceL, uikit.SpaceS)).Children(func() {
		uikit.Meta(locales.BinaryBodySummary(size, contentType)).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1))
		ui.Spacer()
		uikit.CompactButton(locales.SaveBody(), saveIcon).OnClick(act(func() { a.saveResponseBody(*r) }))
	})
	if r.ResponseBodyBinary {
		if encoding := r.ResponseHeader.Get("Content-Encoding"); encoding != "" {
			uikit.Hint(locales.BinaryBodyEncodingUndecoded(encoding)).
				Style(style.Padding(0, uikit.SpaceL, uikit.SpaceS))
		}
	}
}

// Only a run key links this send's final wire hop, never its URL or source ID.
func (a *app) sentFlowIndex(d *requestDocument) int {
	if d.sentRun != "" {
		for i, v := range slices.Backward(a.flows) {
			if v.debugRun == d.sentRun && v.kind != "connect" {
				return i
			}
		}
	}
	return -1
}

// webSocketConfig is the saved message list of a ws/wss request; an HTTP
// request keeps none.
func (d *requestDocument) webSocketConfig() request.WebSocketConfig {
	if request.IsWebSocket(d.composeURL) {
		return request.WebSocketConfig{Messages: slices.Clone(d.wsMessages), WaitMS: int(d.wsWait)}
	}
	// A URL whose scheme comes from a variable, as {{wsUrl}}/echo, may be a
	// WebSocket the document cannot tell from here; keep what its message
	// editor holds. An HTTP document's editor holds nothing.
	if strings.HasPrefix(d.composeURL, "{{") && (len(d.wsMessages) > 0 || int(d.wsWait) != int(request.DefaultWebSocketWait.Milliseconds())) {
		return request.WebSocketConfig{Messages: slices.Clone(d.wsMessages), WaitMS: int(d.wsWait)}
	}
	return request.WebSocketConfig{}
}

// isWebSocket says whether d sends as a WebSocket: its URL has a ws:// or
// wss:// scheme as written, or once the variables it starts with resolve.
func (a *app) isWebSocket(d *requestDocument) bool {
	if d == nil || request.IsWebSocket(d.composeURL) {
		return d != nil
	}
	if !strings.HasPrefix(d.composeURL, "{{") {
		return false
	}
	return request.IsWebSocket(request.ExpandVars(d.composeURL, a.inheritance(d.composeCollection).Values(a.activeVars())))
}

// webSocketTranscript shows a ws send as what was sent and heard, one block per
// message. Replies keep their order, and a message with none shows alone.
func webSocketTranscript(exchanges []request.WebSocketExchange) string {
	var b strings.Builder
	for i, exchange := range exchanges {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("→ ")
		if encoding := exchange.Message.Encoding; encoding != "" && !strings.EqualFold(encoding, "Text") {
			b.WriteString("[" + encoding + "] ")
		}
		b.WriteString(exchange.Message.Payload)
		for _, reply := range exchange.Replies {
			b.WriteString("\n← " + reply)
		}
	}
	return b.String()
}

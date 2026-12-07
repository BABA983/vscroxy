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
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// requestDocument owns both the editable draft and the last send. Neither is
// borrowed from the selected capture row or another request tab.
type requestDocument struct {
	id       int
	debugKey string
	// The retained run shown read-only in place of the response (0 for the
	// document's own response), its reader, and the runs list's filters.
	historyPick       int
	historyReader     *editor.State
	historyStatus     string
	historySource     string
	origin            *debugSource
	assetID           string
	savedKey          string
	baseline          savedRequest
	sourceFlow        int
	experimentID      int
	source            *flow
	comparison        captureAnalysis
	sourceAPI         string
	composeName       string
	composeCollection string
	composeMethod     string
	composeURL        string
	// methodCustom shows the method as its own short field, after Custom… in
	// its menu; methodFocus hands it the focus once, on the frame it appears.
	methodCustom bool
	methodFocus  bool
	// methodTyped is the text typed in the method menu's custom field. It
	// offers Use “X” until X is applied or the menu is reopened.
	methodTyped    string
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
	// problemBodyGen changes when code replaces composeBody outside the body
	// editor, so the Problems panel can skip an unchanged scan of a large body.
	problemBodyGen uint64
	// headerRows is the header table. composeHeaders stays the Key: Value
	// block for scripts, cURL and the bulk editor, written from the enabled
	// rows; headerFor is the block the rows were last built from.
	headerRows []request.Field
	headerFor  string
	headerBulk bool
	// headerWarn is the confirmation shown before the block displays
	// credentials in plain text.
	headerWarn bool
	// headerOff are the switched-off rows while the bulk editor shows the
	// block, which has no way to say a row is disabled.
	headerOff   []request.Field
	bulkEditor  *editor.State
	bulkFor     string
	auth        request.Auth
	bodyMode    string
	bodyFile    string
	graphql     request.GraphQLBody
	graphqlTab  int
	queryEditor *editor.State
	queryFor    string
	varsEditor  *editor.State
	varsFor     string
	formFields  []request.Field
	queryRows   []request.Field
	querySource string
	// fieldTablePane is the row table's last laid-out width. The Description
	// column hides from this measured width, so moving the request/response
	// divider changes it without waiting for the window to resize.
	fieldTablePane ui.Handle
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
	// it for the keyboard on the frame the tab opens.
	checksStatus ui.Handle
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
	sendCancelling    bool
	sendOutcome       string
	// downloadAfterSend saves the response body once a "Send and Download"
	// completes, with the name its headers and URL imply.
	downloadAfterSend bool
	// sendFailure is the last send's error, classified for the response
	// pane's explanation and its certificate or Console actions.
	sendFailure *sendFailure
	sendDetails bool
	sentRun     string
	// bodyEditor is the raw request body's editor. bodyFor is the text it
	// last held, so an import or a restored draft resets it while typing
	// never does. The scripts use the same reader, each with its own state.
	bodyEditor *editor.State
	bodyFor    string
	// bodyRead is how the Body view reads the draft's bytes: 0 edits them,
	// the rest are the read-only representations draftBodyFormats lists.
	bodyRead     int
	preEditor    *editor.State
	preFor       string
	postEditor   *editor.State
	postFor      string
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
	responseList   ui.ListState
	// responseB64 and responseBase64List keep the Base64 representation and
	// its scroll while this response is shown; neither is saved.
	responseB64        base64BodyCache
	responseBase64List ui.ListState
	// responseImageBody, responseImageBmp and responseImageErr cache the
	// preview of an image response; none is saved.
	responseImageBody string
	responseImageBmp  *ui.Bitmap
	responseImageErr  string
	cookieReveal      bool
	headerReveal      bool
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
	urlInput     ui.Handle
	// unicodeFocus holds the handles of fields a pre-send character warning
	// can open. They are created on demand and bound on each frame.
	unicodeFocus map[string]*ui.Handle
}

// requestResult is handed back to the UI thread; workers never mutate tabs,
// editor buffers or environments while a frame is reading them.
type requestResult struct {
	document    *requestDocument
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

func (d *requestDocument) value() savedRequest {
	r := savedRequest{
		ID: d.assetID, Source: d.origin,
		Name: d.composeName, Collection: d.composeCollection,
		Method: d.composeMethod, URL: d.composeURL, PathVariables: pathRowsFor(d.composeURL, d.pathRows),
		QueryDescriptions: queryDescriptionsFor(d.composeURL, d.queryRows), Headers: d.composeHeaders,
		Protocol: d.protocol, GRPC: d.grpcConfig, WebSocket: d.webSocketConfig(), SocketIO: d.socketIOConfig, MQTT: d.mqttConfig, MCP: d.mcpConfig,
		Body: d.composeBody, Pre: d.composePre, Post: d.composePost,
		Auth: d.auth, BodyMode: d.bodyMode, BodyFile: d.bodyFile, Form: slices.Clone(d.formFields),
		GraphQL: d.graphql,
		Checks:  d.checks, Settings: d.settings.Clone(), HeaderList: headerRowsKept(d.headerRows),
		Description: d.description,
		Examples:    slices.Clone(d.examples), TokenSources: slices.Clone(d.tokenSources),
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

func (d *requestDocument) dirty() bool { return !reflect.DeepEqual(d.value(), d.baseline) }

func (d *requestDocument) cancelSend() {
	if d.composeWaiting && d.sendCancel != nil && !d.sendCancelling {
		d.sendCancelling = true
		d.sendCancel()
	}
}

func (d *requestDocument) title() string {
	return cmp.Or(d.composeName, locales.UntitledRequest())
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
	d.structured.stop()
	if d.grpcUI != nil {
		d.grpcUI.stop()
		d.grpcUI = nil
	}
	d.stopGraphQL()
	d.graphqlUI = nil
	if d.socketIOUI != nil {
		d.socketIOUI.stop()
		d.socketIOUI = nil
	}
	if d.mqttUI != nil {
		d.mqttUI.stop()
		d.mqttUI = nil
	}
	if d.mcpUI != nil {
		a.stopMCPDocument(d.mcpUI)
		d.mcpUI = nil
	}
	if key == "" {
		// A live capture's document is loaded again for each flow it shows.
		// Nothing from the previous exchange may survive, and its editor
		// states must not carry that capture's text or undo history.
		d.clearExchange()
		d.bodyEditor, d.bodyFor = nil, ""
		d.preEditor, d.preFor = nil, ""
		d.postEditor, d.postFor = nil, ""
		d.queryEditor, d.queryFor = nil, ""
		d.varsEditor, d.varsFor = nil, ""
		d.bulkEditor, d.bulkFor = nil, ""
		d.exampleEditor, d.exampleShown = nil, ""
		d.historyReader, d.historyStatus, d.historySource = nil, "", ""
		d.headerBulk, d.headerWarn, d.headerOff = false, false, nil
		d.methodCustom, d.methodTyped = false, ""
		d.scriptTab, d.checksFilter, d.responseView = 0, 0, 0
		// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
		d.responseB64, d.responseBase64List = base64BodyCache{}, ui.ListState{}
		d.responseImageBody, d.responseImageBmp, d.responseImageErr = "", nil, ""
	}
	d.savedKey, d.assetID = key, r.ID
	d.composeName, d.composeCollection = r.Name, r.Collection
	d.composeMethod, d.composeURL = cmp.Or(r.Method, "GET"), r.URL
	d.protocol, d.grpcConfig = r.Protocol, r.GRPC
	d.socketIOConfig = r.SocketIO
	d.mqttConfig = r.MQTT
	d.mcpConfig = r.MCP
	d.composeHeaders, d.composeBody = r.Headers, r.Body
	d.problemBodyGen++
	d.wsMessages, d.wsWait = slices.Clone(r.WebSocket.Messages), float64(r.WebSocket.Wait().Milliseconds())
	d.wsWaitText = strconv.Itoa(int(d.wsWait))
	if len(d.wsMessages) == 0 && r.Body != "" && request.IsWebSocket(r.URL) {
		// A request saved before the message list existed keeps its one message.
		d.wsMessages = []request.WebSocketMessage{{Payload: r.Body}}
	}
	// Reuse the row slices: a reused live document keeps each row's address,
	// so the variable handles keyed by those addresses survive a reload and
	// do not bind a new MyGo handle for every selected flow.
	d.headerRows, d.headerFor = append(d.headerRows[:0], r.HeaderList...), ""
	d.composePre, d.composePost, d.checks = r.Pre, r.Post, r.Checks
	d.description, d.settings = r.Description, r.Settings.Clone()
	effective := a.inheritance(r.Collection).InheritSettings(r.Settings)
	d.timeout, d.maxRedirects = effective.Timeout().Seconds(), float64(effective.RedirectLimit())
	d.timeoutText, d.maxRedirectsText = strconv.Itoa(int(d.timeout)), strconv.Itoa(int(d.maxRedirects))
	d.graphqlWaitText = ""
	d.asapExpiryText = ""
	d.tokenSources = slices.Clone(r.TokenSources)
	d.examples, d.example, d.exampleEditor = slices.Clone(r.Examples), 0, nil
	d.auth, d.bodyMode = r.Auth, cmp.Or(r.BodyMode, "Raw")
	d.formFields = append(d.formFields[:0], r.Form...)
	d.bodyFile = r.BodyFile
	d.pathRows = append(d.pathRows[:0], r.PathVariables...)
	if rows, err := queryRowsFor(d.composeURL, nil); err == nil {
		for i := range rows {
			if i < len(r.QueryDescriptions) {
				rows[i].Description = r.QueryDescriptions[i]
			}
		}
		d.queryRows, d.querySource = append(d.queryRows[:0], rows...), d.composeURL
	}
	d.graphql = r.GraphQL
	if len(d.headerRows) == 0 && d.composeHeaders != "" {
		// Parse before the baseline is taken: a reused row slice is empty but
		// not nil, and parsing on the first frame would look like an edit.
		rows := parseHeaderRows(d.composeHeaders)
		d.headerRows = append(d.headerRows[:0], rows...)
		d.headerFor = d.composeHeaders
	}
	d.auth.Type = cmp.Or(d.auth.Type, "None")
	d.auth.Location = cmp.Or(d.auth.Location, "Header")
	d.setDebugSource(r.Source)
	if key != "" {
		d.baseline = d.value()
	}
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
)

// composeTabFor opens the tab a request is usually edited in: its body when
// it has one, its headers otherwise.
func composeTabFor(r savedRequest) int {
	if r.Body != "" || r.BodyMode != "" && r.BodyMode != "Raw" && r.BodyMode != "None" {
		return composeTabBody
	}
	return composeTabHeaders
}

// stopDocuments stops every protocol session a request tab owns. Quit calls
// it before the window goes away, so a stdio server or HTTP stream does not
// outlive the app.
func (a *app) stopDocuments() {
	var mqttSessions []*mqttSession
	var mcpSessions []*mcpSession
	seen := map[*mcpSession]bool{}
	addMCP := func(s *mcpSession) {
		if s != nil && !seen[s] {
			seen[s] = true
			mcpSessions = append(mcpSessions, s)
		}
	}
	for _, d := range a.documents {
		d.cancelSend()
		d.structured.stop()
		if d.grpcUI != nil {
			d.grpcUI.stop()
		}
		if d.socketIOUI != nil {
			d.socketIOUI.stop()
		}
		if d.mcpUI != nil {
			addMCP(d.mcpUI.session)
		}
		if d.mqttUI != nil {
			d.mqttUI.stop()
			if d.mqttUI.session != nil {
				mqttSessions = append(mqttSessions, d.mqttUI.session)
			}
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
	waitMQTTSessions(mqttSessions, time.Second)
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
	d.structured.stop()
	if d.grpcUI != nil {
		d.grpcUI.stop()
	}
	d.stopGraphQL()
	if d.socketIOUI != nil {
		d.socketIOUI.stop()
	}
	if d.mqttUI != nil {
		d.mqttUI.stop()
	}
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
	if d.sourceFlow != 0 {
		delete(a.flowDrafts, d.sourceFlow)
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
	id             int
	name           string
	focus, focused bool
	// refocus repeats the focus one frame later: a tree-row shortcut can
	// have a focus change queued behind the one that opens this input.
	refocus bool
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
	a.titleEdit = requestTitleEdit{id: d.id, name: d.composeName, focus: true}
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
func (a *app) requestTitle(t *ui.Theme, d *requestDocument) {
	c := ui.Current()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.titleEdit.id == d.id {
		// Bare: the inline rename is the breadcrumb itself, at row height and with the accent edge, not the kit's field face.
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.titleEdit.name in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(t.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(t.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		input := ui.TextInput(&a.titleEdit.name).
			Label(locales.RenameRequest()).
			Style(style.Height(uikit.HeightSecondary), style.Grow(1), style.MinWidth(0), style.FontSize(uikit.Scaled(uikit.TextBody)), style.Padding(0, t.Space(uikit.SpaceS)), style.Radius(uikit.RadiusControl), style.Background(t.Background), style.BorderWidth(uikit.HairlineWidth), style.BorderColor(t.Accent)).FocusRing(false)

		switch {
		case a.titleEdit.focus:
			// Focus, not AutoFocus: the title row reuses its controls, so
			// AutoFocus (new elements only) can leave the rename unfocused
			// and the next frame commits it.
			// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
			input.Focus()
			a.titleEdit.focus, a.titleEdit.refocus = false, true
			// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
			c.AnimationFrame()
		case a.titleEdit.refocus:
			// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
			input.Focus()
			a.titleEdit.refocus = false
		}
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		input.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
				a.cancelRequestRename(d.id)
				return true
			}
			return false
		})
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		switch {
		case input.Submitted():
			a.commitRequestRename()
		case input.Focused() || input.FocusWithin():
			a.titleEdit.focused = true
		case a.titleEdit.focused:
			a.commitRequestRename()
		}
		return
	}
	button := uikit.ToolbarButton(locales.RenameRequest(), locales.RenameRequest(), false).
		Height(uikit.HeightSecondary).Padding(0, t.Space(uikit.SpaceXS)).Grow(1).MinWidth(0).Justify(style.Start)
	// The document tab's dot and the sidebar's Unsaved group already say a
	// draft differs; the breadcrumb names the request alone. The name is the
	// row's one flexible part: a long one ends in an ellipsis and makes room
	// for Save and ⋯ instead of pushing them past the pane's edge. Its ink is
	// the window's own, not the muted face a ToolbarButton draws by default:
	// the name is the strongest text on the row, above the muted path.
	button.Children(func() {
		uikit.Body(d.title()).FontWeight(uikit.WeightMedium).TextColor(t.Text).SingleLine().MinWidth(0).Grow(1)
	})
	if button.Clicked() {
		a.startRequestRename(d)
	}
}

// collectionBreadcrumb draws the open request's collection as the path back to
// it in the sidebar: every segment is a link to its folder, the chevrons
// between them only separate, and the last one leads on to the request's name.
// The path gives way first when the row is narrow — it shrinks and ends in an
// ellipsis — so the name and the actions keep their room.
func (a *app) collectionBreadcrumb(t *ui.Theme, path string) {
	// The path is the name's size, as in Postman: only colour and weight set
	// them apart, so the segments, chevrons and name share one line and one
	// centre rather than a small line sitting beside a large one.
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
		chevron := func() {
			// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(lucide.ChevronRight()).Size(12, 12).Style(style.NoShrink(true), style.TextColor(t.TextMuted))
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
			segment := uikit.Body(name).TextColor(t.TextMuted).Label(prefix).SingleLine().Shrink(1).MinWidth(0).
				Focusable().Role(ui.RoleLink).Cursor(style.CursorPointer).OnClick(func() { a.revealCollection(prefix) })
			if segment.Hovered() {
				segment.TextColor(t.Text)
			}
		}
		chevron()
	})
}

// documentHeader names the one request on screen as a breadcrumb — its
// collection, then its name, which edits in place — with its actions. The
// environment it sends in is at the document strip's end. Other open requests
// are in the sidebar: saved ones in their collection, new ones under Unsaved.
func (a *app) documentHeader(t *ui.Theme) {
	d := a.requestDocument
	// The editor's first row is the panel's, as the capture screen's filter
	// bar is: chrome only frames the window, never a line inside the panel.
	// Every control in it is the Save button's height, so the crumb and the
	// actions share one centre line. The row keeps a grid step above them,
	// away from the tab strip's rule, and only a hair below: the URL bar's
	// own top padding makes the gap down to it the same step.
	top, bottom := t.Space(uikit.SpaceM), t.Space(uikit.SpaceHair)
	// TODO(mygo 1.0): .Height(uikit.HeightControl + top + bottom) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(t.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(uikit.HeightControl+top+bottom), style.Padding(top, t.Space(uikit.SpaceL), bottom, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center), style.Background(t.Background)).Children(func() {
		if d != nil {
			// While the name is renamed in place, the collection prefix gives
			// its room to the field: a 220-point request column is not wide
			// enough for both, and the field is what the reader is editing.
			if d.composeCollection != "" && a.titleEdit.id != d.id {
				a.collectionBreadcrumb(t, d.composeCollection)
			}
			a.requestTitle(t, d)
		}
		if d != nil {
			// The tab's own × closes the request; the header does not repeat it.
			// The actions keep their size while the name gives up its room.
			a.requestDocumentActions(t, d).Style(style.NoShrink(true))
		}
	})
}

// composeView is the debugging screen: the request as it will be sent on top,
// what came back below, and the provenance of both always visible.
func (a *app) composeView(t *ui.Theme) {
	c := ui.Current()
	d := a.requestDocument
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d == nil {
		uikit.EmptyState(locales.OpenASavedRequestOr(), locales.KeepDraftsVariablesAndResponses(), func() {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
				if uikit.PrimaryButton(locales.CreateRequest()).Clicked() {
					a.openCompose()
				}
				if uikit.SecondaryButton(locales.PasteCurl()).Clicked() {
					a.openCurlImport()
				}
				if uikit.SecondaryButton(locales.OpenPlayground()).Clicked() {
					a.openPlayground()
				}
			})
		})
		return
	}
	a.protoOwner = -1
	if a.draftShowsProtobuf(d) {
		a.protoOwner = 1
	}
	ui.Column().Key(d.id).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
		a.requestBar(t, d, nil, true)
		a.requestVariablesPanel(t, d)
		area := func() {
			if d.comparing {
				ui.Column().Style(style.Grow(1)).Children(func() { a.requestResponse(t, d) })
				return
			}
			if d.requestPercent == 0 {
				d.requestPercent = a.draftShare()
			}
			// A share the reader set is theirs; the app only moves the divider it
			// still owns.
			if d.splitSeen != 0 && d.requestPercent != d.splitSeen {
				d.splitTouched = true
			}
			d.splitSeen = d.requestPercent
			request := func() { a.requestEditor(t, d, flow{}, &d.composeTab) }
			response := func() {
				if r := a.experiments.record(d.historyPick); r != nil {
					a.historyResponse(t, d, r)
					return
				}
				a.requestResponse(t, d)
			}
			// The same rule as the inspector's panes: side by side while there is
			// room for both, stacked in a narrow column.
			if a.requestSidesStacked() {
				split := func() {
					a.stackedSplitKey("request-editor", &d.requestPercent, a.draftShare(), &a.editorReqPane, &a.editorRespPane, request, response)
				}
				// A zoomed window too short for both panes scrolls the page
				// rather than squeezing the request editor to its tab row.
				if h := a.editorSplit.Bounds().H; c.Zoom() > 1 && h > 0 && h < requestPaneMinHeight+responsePaneMinHeight {
					// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
					ui.ScrollView().Key("request-editor-scroll").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).
						Label(locales.RequestInspector()).Bind(&a.editorSplit).Children(func() {
						ui.Column().Key("request-editor-page").Style(style.Width(style.Fill), style.Height(requestPaneMinHeight+responsePaneMinHeight)).Children(split)
					})
					return
				}
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Bind(&a.editorSplit).Children(func() {
					// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
					uikit.SplitVerticalPercent(c.Key("request-editor"), &d.requestPercent, request, response).SplitReset(a.draftShare()).Grow(1)
				})
				return
			}
			// Side by side, the divider runs up to a rule under the URL bar, so
			// it meets a line instead of stopping in the air.
			uikit.SplitPercent(c.Key("request-editor"), &d.requestPercent, request, response).SplitReset(a.draftShare()).Grow(1).
				Border(0, t.Border).BorderWidth(1, 0, 0, 0)
		}
		area()
	})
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
			// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
			d.responseView, d.responseEditor, d.responseList = i, nil, ui.ListState{}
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
	d.cookieReveal = false
	if d.splitTouched {
		return
	}
	d.requestPercent, d.splitSeen = responsePercent, responsePercent
}

// headerWarnModal asks before the Key: Value block puts every credential on
// the screen: the table masks them one by one, the block cannot.
func (a *app) headerWarnModal(t *ui.Theme) {
	d := a.requestDocument
	if d == nil || !d.headerWarn {
		return
	}
	if result := uikit.ConfirmDialog(&d.headerWarn, uikit.ConfirmOptions{
		Title:    locales.BulkEditShowsCredentials(),
		Message:  locales.TheKeyValueBlockWrites(),
		Detail:   locales.SwitchingModesDoesNotSend(),
		Severity: uikit.SeverityWarning,
		Primary:  locales.ShowValues(),
		Cancel:   locales.Cancel(),
	}); result != uikit.ConfirmNone {
		d.headerWarn = false
		if result == uikit.ConfirmPrimary {
			toggleHeaderMode(d)
		}
	}
}

// requestRenameModal edits the document's name and collection, so neither
// needs a permanent input on the breadcrumb.
func (a *app) requestRenameModal(t *ui.Theme) {
	d := a.requestDocument
	if !a.renameOpen || d == nil {
		return
	}
	title := locales.RenameRequest()
	if a.saveAfterRename {
		title = locales.SaveToCollection()
	}
	uikit.Modal(&a.renameOpen, title, func() {
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(title)
			uikit.Input(&d.composeName).Label(locales.Name()).Placeholder(locales.UntitledRequest()).FillWidth().
				Height(uikit.HeightRow).Padding(0, t.Space(uikit.SpaceM)).Radius(uikit.RadiusControl)
			uikit.Input(&d.composeCollection).Label(locales.Collection()).Placeholder(locales.Collection()).FillWidth().
				Height(uikit.HeightRow).Padding(0, t.Space(uikit.SpaceM)).Radius(uikit.RadiusControl)
			uikit.Meta(locales.TheCollectionGroupsSavedRequests())
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Cancel()).Clicked() {
					a.renameOpen = false
				}
				if a.saveAfterRename {
					if uikit.PrimaryButton(locales.Save()).Clicked() && a.saveComposed() {
						a.renameOpen = false
					}
					return
				}
				if uikit.PrimaryButton(locales.Done()).Clicked() {
					a.renameOpen = false
				}
			})
		})
	})
}

// requestDocumentActions never scrolls away with a long document tab strip.
func (a *app) requestDocumentActions(t *ui.Theme, d *requestDocument) ui.Element {
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Key(d.id).Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
		if d.sourceAPI != "" {
			if uikit.ToolbarButton(locales.SourceApi(), locales.OpenTheApiThisRequest(), false).Children(func() {
				uikit.Body(locales.SourceApi()).TextColor(t.Accent)
			}).Clicked() {
				a.openAPITab(d.sourceAPI)
			}
		}
		a.actionButton("request.save", locales.Save())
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
	global := a.actionsFor(d)
	return []action{
		pick(global, "request.duplicate"),
		do("request.copy-curl", locales.CopyAsCurl(), func() { a.copyRequest(flow{}, d, "cURL") }),
		pick(global, "request.export-http"),
		copyAsMenu(a.requestCopyActions(flow{}, d)),
		pick(global, "request.code"),
		do("request.history", locales.History(), func() { a.openSendHistory(d) }),
		pick(global, "collection.settings").as(settingsLabel(d.composeCollection)).in("context"),
		pick(global, "environment.manage").in("context"),
		do("request.variables", locales.RequestVariables(), func() { a.showRightSidebarVariables() }).in("context"),
		pick(global, "editor.action.rename").in("context"),
		pick(global, "editor.action.goToReferences").in("context"),
		pick(global, "vault.open").in("context"),
		pick(global, "request.close-others").in("tabs"),
		pick(global, "request.close-saved").in("tabs"),
		pick(global, "request.reopen-closed").in("tabs"),
	}
}

func (a *app) requestVariablesPanel(t *ui.Theme, d *requestDocument) {
	vars := a.activeVars()
	r := d.value()
	in := a.inheritance(r.Collection)
	rows := r.ResolveVariables(in, vars, nil)
	missing := 0
	for _, row := range rows {
		if row.Missing || row.Source == "Missing" {
			missing++
		}
	}
	// The right sidebar's Variables view already lists what the request uses;
	// this line repeats only the one fact worth interrupting for. When every
	// name resolves it takes no room at all.
	if missing == 0 {
		return
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
		chip := uikit.CompactButton(locales.VariablesUnresolved(missing)).Label(locales.RequestVariables()).
			TextColor(t.Warning)
		if chip.Clicked() {
			a.showRightSidebarVariables()
		}
	})
}

// showRightSidebarVariables opens the request's third column on Variables,
// where an unresolved name can be read and added.
func (a *app) showRightSidebarVariables() {
	a.rightSidebar.open, a.rightSidebar.tab = true, rightVariables
	a.rightSidebar.chosen, a.rightSidebar.splitReady = true, false
}

// showRightSidebarRuns opens the same column on the request's runs, where a
// retained response can be read or compared.
func (a *app) showRightSidebarRuns() {
	a.rightSidebar.open, a.rightSidebar.tab = true, rightRuns
	a.rightSidebar.chosen, a.rightSidebar.splitReady = true, false
}

func (a *app) variableRows(rows []request.ResolvedVariable, reveal *bool, target func(request.ResolvedVariable) *variableTarget) {
	c := ui.Current()
	t := c.Theme()
	uikit.Checkbox(reveal, locales.RevealPlaintextValues())
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		if len(rows) == 0 {
			uikit.Meta(locales.NoReferencedVariablesInThis())
		}
		for _, row := range rows {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.DataMeta(row.Name).Width(uikit.WidthPicker)
				value, color := "••••••", style.Palette.Text
				if row.Missing {
					value, color = "Unresolved", style.Palette.Warning
				} else if *reveal {
					value = row.Value
					if value == "" {
						value = locales.EmptyValue()
					}
				}
				uikit.Caption(value).TextColor(color).Grow(1).Selectable()
				uikit.Meta(row.Source).Width(180)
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

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// editorPaneWidthAt is how wide one pane of the editor was laid out, from the
// frame before, or the share it expects before the first layout.
func (a *app) editorPaneWidthAt(h *ui.Handle, share float32) float32 {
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

// requestMethods are the methods the editor offers; any other is typed.
var requestMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

// requestMethodWidth is the room the method dropdown's field takes: its
// longest method and its own padding, so the chevron sits right after the word
// as Postman's does. A typed method wider than this scrolls inside the field.
func requestMethodWidth() float32 {
	c := ui.Current()
	return paneTextWidth("OPTIONS", uikit.TextBody, 500) + 2*c.Theme().Space(uikit.SpaceS)
}

// requestBar is the line a person edits and sends: method, URL, and the one
// prominent action.
// requestBar is the method, URL and Send; more adds what follows Send.
// protocolDefaultURL gives a new protocol a URL that its editor can use,
// but only while the URL is still the untouched https:// a new request
// starts with.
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
			state := u.session.snapshot().state
			return stateLabel(state), state == "Connected"
		}
	case "Socket.IO":
		if u := d.socketIOUI; u != nil && u.session != nil {
			state := u.session.snapshot().state
			return stateLabel(state), state == "Connected"
		}
	case "MCP":
		if u := d.mcpUI; u != nil && u.session != nil {
			s := u.session.snapshot()
			return stateLabel(s.state), s.connected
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
// state a template may fill. A new request carries AuthInherit, so dirty()
// alone would call it edited from the first frame; compare it with the draft
// New request makes instead, ignoring the tab's name and collection. Any other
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
	d.load(a, r, d.savedKey)
	d.composeTab = composeTabFor(r)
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
	d.load(a, next, d.savedKey)
	d.composeTab = composeTabFor(next)
}

// pasteCurlIntoDraft reads the clipboard and fills the draft with what the
// existing cURL importer reads; a command it cannot read is reported as it is.
func (a *app) pasteCurlIntoDraft(d *requestDocument) {
	c := ui.Current()
	// TODO(mygo 1.0): c.ReadClipboard is gone: c.Clipboard().Text() (Data for other formats)
	source := c.ReadClipboard()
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
func (a *app) startFromMenu(t *ui.Theme, d *requestDocument) {
	b := uikit.ToolbarButton(locales.StartFrom(), locales.StartFrom(), false).Height(uikit.HeightRow).
		Padding(0, t.Space(uikit.SpaceXS)).Gap(t.Space(uikit.SpaceHair)).Shrink(0)
	b.Children(func() {
		uikit.Body(locales.StartFrom()).TextColor(t.TextMuted).SingleLine()
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(chevronIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.TextMuted))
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
			if m.Item(item.label).Chosen() {
				a.applyComposeTemplate(d, kind)
			}
		}
		m.Separator()
		if m.Item(locales.PasteCurl()).Chosen() {
			a.pasteCurlIntoDraft(d)
		}
	})
}

// requestBar is the method, URL and Send; more adds what follows Send. compact
// draws it at the pane header's height for the request editor, whose crumb sits
// directly above it; the capture inspector keeps its taller bar. It returns the
// row, so a caller can set the rhythm it keeps with the rows around it.
func (a *app) requestBar(t *ui.Theme, d *requestDocument, more func(), compact bool) ui.Element {
	height := float32(48)
	if compact {
		height = uikit.HeightBar
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(style.Height(height), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		field := ui.Row().Style(style.Grow(1), style.Height(uikit.HeightControl), style.Align(style.Center), style.MinWidth(0))
		field.Disabled(d.protocol != "" && d.composeWaiting)
		uikit.FieldFace(field, field.FocusWithin()).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if !a.page.capture() {
				a.requestTargetControl(t, d)
				// The method and the URL are one field, told apart by a rule
				// that reads on the well: the panel hairline disappears there.
				// TODO(mygo 1.0): .Background(t.TextMuted.Alpha(0.35)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(1), style.Height(18), style.Background(t.TextMuted.Alpha(0.35)))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if d.protocol == "MCP" && d.mcpConfig.Transport == request.MCPTransportStdio {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Grow(1), style.Height(uikit.HeightRow), style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceM))).Children(func() {
					uikit.Meta(locales.StdioCommand(cmp.Or(d.mcpConfig.Command, locales.LocalCommand()))).Font(uikit.FontMono).SingleLine()
				})
				return
			}
			placeholder := locales.EnterUrlOrPasteCurl()
			if d.protocol == "MQTT" {
				placeholder = "mqtts://broker.example.com:8883"
			}
			if d.protocol == "Socket.IO" {
				placeholder = "https://host/socket.io"
			}
			a.takeURLPaste(d)
			// Bare: the URL bar is one face with the method and Send beside it, which the kit's field face does not cover.
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep d.composeURL in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			input := uikit.TextInset(ui.TextInputBase(&d.composeURL).
				Placeholder(placeholder).OnPaste(func(text string) bool {
				return a.pasteURLImport(d, text)
			}).Bind(&d.urlInput).Style(style.Grow(1), style.MinWidth(0), style.Height(uikit.HeightRow), style.Font(uikit.FontMono)).Label(locales.Url()),

				t.Space(uikit.SpaceM))
			start, end := input.TextSelection()
			a.urlPasteSelection = [2]int{start, end}
			caret := [2]int{start, end}
			var set variableSet
			var marks []variableMark
			if strings.Contains(d.composeURL, "{{") {
				set = a.variableHintSet(d.composeCollection)
				marks = variableMarksWith(set, d.composeURL)
			}
			for _, mark := range marks {
				color := t.Accent
				if !mark.Defined {
					color = t.Danger
				}
				input.TextRanges(ui.TextRange{Start: mark.Start, End: mark.End, Color: color, Weight: 500})
			}
			a.variableTooltip(input, marks, false, set, d.composeCollection)
			a.syncVariableCompletion(input, "URL", &d.composeURL, nil)
			a.variablePopover(input, "URL", &d.composeURL, set, func(k ui.TextKey) bool {
				return a.urlHistory.textKey(k, caret)
			}, nil)
			spans := urlSpans(d.composeURL, t, marks)
			hasVariables := len(marks) > 0
			if !input.Focused() && d.composeURL != "" {
				// Paint chips only at rest. The same native input always owns
				// selection, undo, clipboard and IME; editing shows styled text.
				input.DrawOver(func(p *ui.Painter, r ui.Rect) {
					// Cover only the text room: the input runs to the
					// field's right edge, and a fill over its whole box
					// painted out that side of the field's border.
					r.X, r.W = r.X+t.Space(uikit.SpaceM), max(0, r.W-2*t.Space(uikit.SpaceM))
					p.Fill(r, t.Background, 0)
					p.Clip(r, 0, func() {
						if !hasVariables {
							// The host is the part that says where the
							// request goes, so a narrow field keeps it and
							// elides the end of the path.
							text := urlEllipsized(d.composeURL, r.W)
							if _, h := p.MeasureText(0, ui.Span{Text: text, Style: style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody))}); h > 0 {
								p.RichText(r.X, r.Y+(r.H-h)/2, 0, ui.Span{Text: text, Style: style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody), style.TextColor(t.Text))})
							}
							return
						}
						_, h := p.MeasureText(0, spans...)
						p.RichText(r.X, r.Y+(r.H-h)/2, 0, spans...)
					})
				})
			}
			a.unicodeMarker("request-url", d.composeURL, false)
			a.unicodeInputMarks(input, d.composeURL, false)
			a.bindQuickFixShortcut(&d.urlInput)
			a.trackInputQuickFix(d, problemFieldURL, &d.composeURL, input)
			a.quickFixContextMenu(input, &d.composeURL)
		})
		if a.composeStartAvailable(d) {
			a.startFromMenu(t, d)
		}
		// A live protocol says whether it is connected beside the address,
		// and leaves the primary action to the tab that does something with
		// the connection: Publish, Emit event or Call tool. A disabled
		// "Active" button only repeated the status and took that place.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.protocol != "" && d.composeWaiting {
			state, connected := a.protocolConnectionState(d)
			if state == "" {
				state = stateLabel("Connecting")
			}
			dot := t.TextMuted
			if connected {
				dot = t.Success
			}
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.NoShrink(true), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): .Background(dot) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Size(7, 7).Style(style.Radius(uikit.RadiusControl), style.Background(dot), style.NoShrink(true))
				uikit.Small(state).TextColor(t.TextMuted).SingleLine()
			})
		} else {
			sendLabel := locales.Send()
			if d.composeWaiting {
				sendLabel = locales.Sending()
			}
			if d.protocol == "Socket.IO" || d.protocol == "MQTT" || d.protocol == "MCP" {
				sendLabel = locales.Connect()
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
				a.sendSplitButton(d, sendLabel, sendWidth)
			} else {
				a.primaryActionButton("request.send", sendLabel).Style(style.Width(sendWidth), style.NoShrink(true))
			}
		}
		if d.composeWaiting {
			narrow := a.page.capture() && a.inspectorWidth() < 600
			cancelWidth := float32(96)
			if narrow {
				cancelWidth = 76
			}
			label := locales.Cancel()
			if d.protocol == "Socket.IO" || d.protocol == "MQTT" || d.protocol == "MCP" {
				label = locales.Disconnect()
			}
			if d.sendCancelling && !narrow {
				label = locales.Cancelling()
			}
			cancel := a.actionButton("request.cancel-send", label).Label(locales.CancelSend()).Style(style.Width(cancelWidth), style.NoShrink(true))
			uikit.Tip(cancel, locales.StopWaitingCancellingDoesNot())
		}
		if more != nil {
			more()
		}
	})
}

// sendSplitButton is Send with a 24-point chevron for the one action that
// follows it: send, then save the response body. The main segment keeps the
// Send command's label, state and shortcut; the 1-point rule between them is
// the button's text colour at 30%, as Postman's split Send.
func (a *app) sendSplitButton(d *requestDocument, label string, width float32) {
	send := pick(a.actions(), "request.send")
	if send.id == "" {
		return
	}
	download := pick(a.actions(), "request.send-download")
	// A draft with no host cannot send; say that on the button instead of
	// letting the click fail after the fact. Other malformed URLs keep the
	// setup error, which names what is wrong with them.
	needsHost := d != nil && d.protocol == "" && requestURLNeedsHost(d.composeURL)
	ui.Row().Style(style.Height(uikit.HeightControl), style.NoShrink(true), style.Align(style.Stretch)).Children(func() {
		text, keys := send.tip()
		if needsHost {
			text, keys = locales.SendNeedsHost(), nil
		}
		main := uikit.TipKeys(uikit.PrimaryButton(label).Disabled(!send.enabled || needsHost).Width(width).Shrink(0).
			Radius(uikit.RadiusControl, 0, 0, uikit.RadiusControl), text, keys...)
		if main.Clicked() {
			send.run()
		}
		// TODO(mygo 1.0): .Background(style.Palette.AccentText.Alpha(0.3)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(uikit.HairlineWidth), style.Background(style.Palette.AccentText.Alpha(0.3)), style.NoShrink(true))
		arrow := uikit.PrimaryButton("").Label(locales.MoreSendOptions()).Width(24).Shrink(0).
			Padding(0).Radius(0, uikit.RadiusControl, uikit.RadiusControl, 0).Justify(style.Center).AlignItems(style.Center).
			Children(func() {
				ui.Icon(chevronIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(style.Palette.AccentText))
			})
		uikit.Tip(arrow, locales.SendAndDownload())
		if download.id != "" {
			uikit.PopoverMenuButton(arrow, func(m *ui.Menu) {
				actionMenu(m, []action{download})
			}, ui.PopoverMenuButtonOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
		}
	})
}

// requestProtocols are the protocols a request document can speak, in the
// order the control before the URL lists them. HTTP is the empty protocol.
var requestProtocols = []string{"HTTP", "gRPC", "Socket.IO", "MQTT", "MCP"}

// switchProtocol makes the document speak another protocol. The session the
// old one owned stops, so a completed protocol job never drains into the next
// one: config stays saved, runtime state does not.
func (a *app) switchProtocol(d *requestDocument, protocol string) {
	if d.grpcUI != nil {
		d.grpcUI.stop()
		d.grpcUI = nil
	}
	if d.socketIOUI != nil {
		d.socketIOUI.stop()
		d.socketIOUI = nil
	}
	if d.mqttUI != nil {
		d.mqttUI.stop()
		d.mqttUI = nil
	}
	if d.mcpUI != nil {
		a.stopMCPDocument(d.mcpUI)
		d.mcpUI = nil
	}
	d.protocol = protocol
	if protocol == "HTTP" {
		d.protocol = ""
	}
	d.composeURL = protocolDefaultURL(protocol, d.composeURL)
}

// requestTargetControl is the one dropdown before the URL. An HTTP request
// shows its method there; a document that speaks another protocol shows that
// protocol; both are the same button, so the bar reads the same either way.
// The protocols sit in the method's menu, so no protocol is out of reach.
func (a *app) requestTargetControl(t *ui.Theme, d *requestDocument) {
	switch {
	case d.methodCustom:
		a.requestMethodInput(t, d)
	case d.protocol != "":
		a.requestProtocolButton(t, d)
	default:
		a.requestMethodButton(t, d)
	}
}

// requestTargetButton is the button both request targets share: a word, its
// chevron, and the menu that changes it. It is as wide as its word, so the URL
// starts right after it, as Postman's method does.
func requestTargetButton(t *ui.Theme, name, tip, word string, ink style.Color, menu func(*ui.Menu)) ui.Element {
	b := uikit.ToolbarButton(name, tip, false).Height(uikit.HeightRow).
		Padding(0, t.Space(uikit.SpaceXS)).Gap(t.Space(uikit.SpaceHair)).Shrink(0)
	b.Children(func() {
		uikit.BodyStrong(word).TextColor(ink).SingleLine()
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(chevronIcon).Size(uikit.IconInline, uikit.IconInline).Style(style.TextColor(t.TextMuted))
	})
	uikit.PopoverMenuButton(b, menu)
	return b
}

// requestMethodButton is the method's dropdown: the methods, the protocols
// under them, and Custom… for a method the list lacks. The button also takes
// typing: a letter starts the method field with that letter, and a method the
// list does not hold offers "Use 'X'" beside it.
func (a *app) requestMethodButton(t *ui.Theme, d *requestDocument) {
	b := requestTargetButton(t, locales.Method(), locales.CommonMethods(), d.composeMethod,
		uikit.MethodColor(d.composeMethod, t), func(m *ui.Menu) {
			// The menu holds a field as well as the list: typing a method
			// Postman lacks offers Use “X”, and applies it without leaving
			// the dropdown first.
			m.Item(locales.Method()).Content(func(x ui.MenuItemContent) {
				in := uikit.Input(x.Context, &d.methodTyped).Label(locales.Method()).
					Height(uikit.HeightControl).Font(uikit.FontMono)
				if in.Changed() {
					d.methodTyped = strings.ToUpper(strings.TrimSpace(d.methodTyped))
					x.Context.Invalidate()
				}
			})
			if typed := strings.ToUpper(strings.TrimSpace(d.methodTyped)); typed != "" && !slices.Contains(requestMethods, typed) {
				if m.Item(locales.UseMethod(typed)).Chosen() {
					d.composeMethod, d.methodTyped = typed, ""
				}
			}
			for _, method := range requestMethods {
				if m.Item(method).Radio(d.composeMethod == method).Chosen() {
					d.composeMethod = method
				}
			}
			m.Separator()
			m.Submenu(locales.Protocol(), func(m *ui.Menu) {
				for _, protocol := range requestProtocols {
					if m.Item(protocol).Radio(cmp.Or(d.protocol, "HTTP") == protocol).Chosen() {
						a.switchProtocol(d, protocol)
					}
				}
			})
			m.Separator()
			if m.Item(locales.CustomMethod()).Chosen() {
				d.methodCustom, d.methodFocus = true, true
			}
		})
	b.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown || ev.Mods != 0 || ev.Repeat {
			return
		}
		if r, ok := methodKeyRune(ev.Key); ok {
			d.composeMethod, d.methodCustom, d.methodFocus = string(r), true, true
		}
	})
}

// methodKeyRune is a US letter or digit pressed without a modifier, as the
// method field's first character.
func methodKeyRune(key ui.Key) (rune, bool) {
	if key >= ui.KeyA && key <= ui.KeyZ {
		return 'A' + rune(key-ui.KeyA), true
	}
	if key >= ui.Key0 && key <= ui.Key9 {
		return '0' + rune(key-ui.Key0), true
	}
	return 0, false
}

// requestMethodInput is the method's own short field, shown after Custom… is
// chosen or a letter is typed on the method button: a method the menu lacks is
// typed, and Enter, leaving the field or "Use 'X'" puts the button back.
func (a *app) requestMethodInput(t *ui.Theme, d *requestDocument) {
	// Bare: the method's width follows its text, which the kit's fixed-width fields do not do.
	// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep d.composeMethod in a *ui.Signal and pass it
	// TODO(mygo 1.0): .Width(requestMethodWidth()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(uikit.MethodColor(d.composeMethod, t)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	in := ui.TextInputBase(&d.composeMethod).Style(style.Width(requestMethodWidth()), style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceXS)), style.FontWeight(500), style.TextColor(uikit.MethodColor(d.composeMethod, t)), style.BorderWidth(0), style.BorderColor(t.Border)).Label(locales.Method())

	if d.methodFocus {
		// TODO(mygo 1.0): .Focus() gives the focus once and returns nothing in 1.0 (called every frame, it kept it): in a view, .AutoFocus(); from a handler, el.Focus()
		in.Focus()
		d.methodFocus = false
	} else if !in.Focused() {
		d.methodCustom = false
	}
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	if in.Changed() {
		d.composeMethod = strings.ToUpper(strings.TrimSpace(d.composeMethod))
	}
	// TODO(mygo 1.0): this handler changes d.methodCustom, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	in.OnSubmit(func() {
		d.methodCustom = false
	})
	if !slices.Contains(requestMethods, d.composeMethod) && d.composeMethod != "" {
		if uikit.SecondaryButton(locales.UseMethod(d.composeMethod)).Clicked() {
			d.methodCustom = false
			d.urlInput.Focus()
		}
	}
}

// requestProtocolButton is the same button for a document that is not HTTP:
// it names the protocol it speaks, and its menu switches it, HTTP included.
func (a *app) requestProtocolButton(t *ui.Theme, d *requestDocument) {
	b := requestTargetButton(t, locales.RequestProtocol(), locales.RequestProtocol(), d.protocol, t.Text, func(m *ui.Menu) {
		for _, protocol := range requestProtocols {
			if m.Item(protocol).Radio(d.protocol == protocol).Chosen() {
				a.switchProtocol(d, protocol)
			}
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
	c := ui.Current()
	return elideURL(raw, width, func(s string) float32 {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		w, _ := c.MeasureText(0, ui.Span{Text: s, Style: style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody))})
		return w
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
func urlSpans(raw string, t *ui.Theme, marks []variableMark) []ui.Span {
	plain := func(text string) ui.Span {
		return ui.Span{Text: text, Style: style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody), style.TextColor(t.Text))}
	}
	var spans []ui.Span
	at := 0
	for _, mark := range marks {
		if mark.Ref.Start > at {
			spans = append(spans, plain(raw[at:mark.Ref.Start]))
		}
		color := t.Accent
		if !mark.Defined {
			color = t.Danger
		}
		spans = append(spans, ui.Span{Text: raw[mark.Ref.Start:mark.Ref.End], Style: style.Of(style.Font(uikit.FontMono), style.FontSize(uikit.TextBody),
			style.TextColor(color), style.FontWeight(500), style.Background(color.Alpha(0.12)), style.Radius(uikit.RadiusControl))})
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
func formatRequestJSON(text string) (string, bool) {
	if _, errs := jsonc.ParseTree(text); len(errs) != 0 {
		return "", false
	}
	options := jsonc.FormattingOptions{TabSize: 2, InsertSpaces: true, EOL: jsonc.GetEOL(jsonc.FormattingOptions{}, text)}
	formatted, err := jsonc.ApplyEdits(text, jsonc.Format(text, nil, options))
	if err != nil {
		return "", false
	}
	return formatted, true
}

// requestEditor is the draft's own body: parameters, auth, headers, body and
// scripts, each a tab of the same document.
// requestEditor edits the request's parts; original, when set, reads the
// captured request it came from in its own tab.
func (a *app) requestEditor(t *ui.Theme, d *requestDocument, f flow, selected *int) {
	c := ui.Current()
	if d.protocol == "Socket.IO" {
		a.socketIOEditor(t, d)
		return
	}
	if d.protocol == "MQTT" {
		a.mqttEditor(t, d)
		return
	}
	if d.protocol == "gRPC" {
		a.grpcEditor(t, d)
		return
	}
	if d.protocol == "MCP" {
		a.mcpEditor(t, d)
		return
	}
	if *selected == composeTabOriginal && !a.edited(f.id) {
		*selected = composeTabHeaders
	}
	// The body type is radios while they fit on one line, as Postman has it,
	// and one select when they do not. The view select for Raw follows it on
	// the same row, with Format at the row's end.
	width := a.editorPaneWidthAt(&a.editorReqPane, draftPercent)
	bodyTools := func() {
		// The type row is radios while its choices fit on one line, as
		// Postman shows them; a narrow pane takes one select instead of a
		// wrapped second row.
		formats := a.draftBodyFormats(d)
		shown := formats[min(max(d.bodyRead, 0), len(formats)-1)]
		radiosWidth := float32(0)
		for i, kind := range bodyTypes {
			if i > 0 {
				radiosWidth += t.Space(uikit.SpaceS)
			}
			radiosWidth += uikit.IconInline + t.Space(uikit.SpaceS) + paneTextWidth(optionLabel(kind), uikit.TextSmall, 400)
		}
		// The row also holds Raw's view select and Format. Radios that fit
		// but leave those two clipped are not a fit: the whole row must fit.
		toolsWidth := t.Space(uikit.SpaceM) + paneTextWidth(locales.Format(), uikit.TextMeta, 400) +
			uikit.IconInline + t.Space(uikit.SpaceXS) + 2*t.Space(uikit.SpaceM)
		if d.bodyMode == "Raw" {
			toolsWidth += 2*t.Space(uikit.SpaceM) + paneTextWidth(locales.ReadBodyAs()+": "+shown, uikit.TextBody, 400) + 2*t.Space(uikit.SpaceS)
			toolsWidth += t.Space(uikit.SpaceM) + paneTextWidth(draftBodyFormat(d), uikit.TextBody, 400) + 2*t.Space(uikit.SpaceM)
		}
		radiosFit := width <= 0 || radiosWidth+toolsWidth <= width-2*t.Space(uikit.SpaceL)
		typeRow := func() {
			if !radiosFit {
				// A narrow pane gives the modes one borderless select, like
				// the response's Pretty: the radio row would not fit whole,
				// and a filled field would be the one heavy control here.
				uikit.ToolbarSelect(optionLabel(d.bodyMode), func(m *ui.Menu) {
					for _, kind := range bodyTypes {
						if m.Item(optionLabel(kind)).Checked(d.bodyMode == kind).Chosen() && d.bodyMode != kind {
							d.bodyMode = kind
							// The table below changes with the mode, and its
							// column budget is read from the previous frame.
							// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
							c.Invalidate()
						}
					}
				}).Label(locales.RequestBodyType())
				return
			}
			before := d.bodyMode
			uikit.RadioGroup(func() {
				for _, kind := range bodyTypes {
					uikit.CompactRadio(&d.bodyMode, kind, optionLabel(kind))
				}
			}).Row().Gap(t.Space(uikit.SpaceS)).Label(locales.RequestBodyType()).Shrink(0)
			if d.bodyMode != before {
				// The table below changes with the mode, and its column
				// budget is read from the previous frame. Ask for that frame
				// now instead of waiting for the pointer to move.
				c.Invalidate()
			}
		}
		// Reading the bytes is a view of the same draft: the formats a
		// capture's readers used to offer, without leaving the Body tab.
		bodyFormat := func() {
			if d.bodyMode != "Raw" {
				return
			}
			shown := draftBodyFormat(d)
			uikit.Tip(uikit.ToolbarSelect(shown, func(m *ui.Menu) {
				for _, name := range []string{locales.Json(), locales.Text(), locales.Xml()} {
					if m.Item(name).Checked(shown == name).Chosen() {
						a.setDraftBodyFormat(d, name)
					}
				}
			}).Label(locales.ContentType()), locales.ContentType())
		}
		reader := func() {
			if d.bodyMode != "Raw" {
				return
			}
			uikit.Tip(uikit.ToolbarSelect(locales.ReadBodyAs()+": "+shown, func(m *ui.Menu) {
				for i, name := range formats {
					if m.Item(name).Checked(i == d.bodyRead).Chosen() {
						d.bodyRead = i
					}
				}
			}).Label(locales.ReadBodyAs()), locales.ReadBodyAsHelp())
		}
		text, seen := &d.composeBody, &d.bodyFor
		formatLabel := locales.FormatBody()
		formatHelp := locales.FormatBodyHelp()
		canFormat := d.bodyMode == "Raw"
		if d.bodyMode == "GraphQL" && d.graphqlTab == 1 {
			text, seen = &d.graphql.Variables, &d.varsFor
			formatLabel, canFormat = locales.FormatGraphqlVariables(), true
		}
		formatted, isJSON := formatRequestJSON(*text)
		query := d.bodyMode == "GraphQL" && d.graphqlTab == 0
		if query {
			formatLabel, formatHelp = locales.FormatGraphQLQuery(), locales.FormatTheGraphqlDocumentWithout()
		}
		format := func() {
			ui.Row().Disabled(!query && (!isJSON || !canFormat)).Children(func() {
				clicked := uikit.ToolbarButton(formatLabel, formatHelp, false).Children(func() {
					ui.Icon(formatIcon).Size(uikit.IconInline, uikit.IconInline)
					uikit.Caption(locales.Format())
				}).Clicked()
				if clicked {
					if query {
						value, err := graphql.Format(d.graphql.Query)
						if err != nil {
							a.fail(locales.FormatGraphqlQuery(), err)
							return
						}
						d.graphql.Query, d.queryFor = value, ""
						return
					}
					// Rebuild the editor rather than writing its old buffer back.
					*text, *seen = formatted, ""
				}
			})
		}
		// Raw keeps its view select immediately after the type control, and
		// Format closes the row: the same order Postman's Body row has, with
		// 4 between the controls as a toolbar keeps.
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightControl), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
			typeRow()
			if d.bodyMode != "None" {
				bodyFormat()
				reader()
				format()
			}
		})
	}
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	pane := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Bind(&a.editorReqPane)
	// A zoomed window keeps the editor's table room even when the split
	// around it is short; at 100% the pane takes the share it always did.
	if c.Zoom() > 1 {
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		pane.MinHeight(requestPaneMinHeight)
	} else {
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		pane.MinHeight(0)
	}
	pane.Children(func() {
		a.requestPaneHeader(t, selected, d, f, paneTools{format: -1, width: width})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if *selected == composeTabBody && !a.isWebSocket(d) {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(bodyTools)
		}
		// Settings is one Scroll of its own: it keeps the pane's padding
		// inside, so its scroll bar sits at the pane's edge as VS Code's
		// does, rather than a side padding away from the divider.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if *selected == composeTabSettings {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				a.requestSettingsEditor(d, t)
			})
		} else {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				switch *selected {
				case composeTabParams:
					a.paramsEditor(d, t)
				case composeTabHeaders:
					a.headerEditor(d, t)
				case composeTabAuth:
					a.authEditor(d, t)
				case composeTabBody:
					a.requestBodyEditor(d, t)
				case composeTabScripts:
					a.requestScriptsEditor(d, t)
				case composeTabChecks:
					a.checksEditor(d, t, width)
				case composeTabExamples:
					a.examplesEditor(d, t)
				case composeTabDocs:
					a.requestDocsEditor(d, t)
				case composeTabOriginal:
					a.headersSide(f, 1)
				case composeTabCookies:
					a.cookieView(f.reqHeader, false, &a.inspect.reveal[1], func() { a.saveFlowCookies(f) }, width)
				}
			})
		}
		// The response pane's own row says how the draft relates to the last
		// attempt, so the request pane does not repeat it under the editor.
	})
}

// requestResponse is what came back: the result first, then the body with
// its own format, headers, cookies and timing, tied to the send that produced
// it.
func (a *app) requestResponse(t *ui.Theme, d *requestDocument) {
	if d.protocol == "Socket.IO" {
		a.socketIOResponse(t, d)
		return
	}
	if d.protocol == "MQTT" {
		a.mqttResponse(t, d)
		return
	}
	if d.protocol == "gRPC" {
		a.grpcResponse(t, d)
		return
	}
	if d.protocol == "MCP" {
		a.mcpResponse(t, d)
		return
	}
	outcome, detail := d.sendOutcome, d.composeResult
	if r := a.experiments.record(d.experimentID); r != nil && r.RunKey == d.sentRun && r.Outcome == "Network error" {
		outcome, detail = r.Outcome, r.Summary
	}
	width := a.editorPaneWidthAt(&a.editorRespPane, 100-draftPercent)
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Bind(&a.editorRespPane).Children(func() {
		if a.showsResponseCheckHint(d) {
			a.responseCheckHint(t, d)
		}
		// Nothing came back yet, so the row says nothing about a response:
		// the pane's tabs already name what it would show.
		sum := responseSummary{}
		if r := d.response; r != nil {
			sum = sentSummaryOf(t, r, outcome)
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
			if !room.fits(uikit.HeightControlSmall) {
				leftOut = append(leftOut, history)
				return
			}
			b := uikit.ToolbarButton(history.label, history.label, false).
				Size(uikit.HeightControlSmall, uikit.HeightControlSmall).Padding(0).
				Radius(uikit.RadiusInner).Justify(style.Center).AlignItems(style.Center)
			if !history.enabled {
				b.Disabled(true)
			}
			b.Children(func() { ui.Icon(sendHistoryIcon).Size(uikit.IconInline, uikit.IconInline) })
			if b.Clicked() && history.enabled {
				history.run()
			}
		}
		var view func(bool)
		var body func()
		if d.responseTab == resViewBody && d.response != nil && !d.composeWaiting && !d.responseBodyMissing() {
			view = func(compact bool) { a.responseViewMenu(d, compact) }
			body = func() { a.editorResponseBodyTools(d) }
		}
		if d.composeWaiting {
			uikit.Hint(locales.Sending())
		}
		// A body past the retained limit is a preview of a larger one. The
		// last-attempt row below carries the note when there is one; without
		// a send the header does, beside the status.
		previewLimited := d.response != nil && d.response.ResponseBodySize > maxBodyView
		sum.limited = previewLimited && !d.sentSet
		sum.checks = checksLabel(d)
		passed := 0
		for _, check := range d.composeTests {
			if check.Pass {
				passed++
			}
		}
		sum.checksPassed = len(d.composeTests) > 0 && passed == len(d.composeTests)
		sum.checksFailed = slices.ContainsFunc(d.composeTests, func(check request.TestResult) bool { return !check.Pass && !check.Skipped })
		var saveResponse []action
		if d.response != nil {
			saveResponse = a.saveResponseActions(d, outcome)
		}
		tab := d.responseTab
		a.responsePaneHeader(t, &d.responseTab, sum,
			a.responseViews(&d.responseTab, d.response != nil,
				d.response != nil || len(d.composeReplies) > 0 || len(d.console) > 0),
			paneTools{format: -1, width: width, draw: drawHistory, view: view, body: body, saveResponse: saveResponse,
				overflow: func(items []action) []action { return append(leftOut, items...) }})
		// Choosing a view leaves the comparison: it belongs to the response,
		// not to a tab.
		if d.comparing && d.responseTab != tab {
			d.comparing = false
		}
		if d.experimentID != 0 && !d.composeWaiting {
			uikit.Tip(uikit.Meta(locales.RecordedRun(d.experimentID)).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)),
				locales.RetainedResultFromThisExperiment())
		}
		if !d.composeWaiting && outcome != "" && outcome != "Response received" {
			uikit.Caption(outcome).TextColor(t.Warning).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))
		}
		// One row says how the response relates to the draft: the last
		// attempt opens from the left; the draft's state and a truncated body
		// are short marks at the right, each with the whole sentence in its
		// tip. Three stacked lines spent the body's room on provenance.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.sentSet && d.sent.Method != "" {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				path := d.sent.URL
				if u, err := url.Parse(path); err == nil && u.Host != "" {
					path = cmp.Or(u.EscapedPath(), "/")
				}
				label := locales.LastAttempt(d.sentAt.Local().Format("15:04:05"), d.sent.Method+" "+path)
				if uikit.ToolbarButton(locales.LastSendDetails(), locales.ShowTheFullDraftUrl(), false).Grow(1).MinWidth(0).
					Justify(style.Start).Children(func() {
					arrow := "›"
					if d.lastAttemptOpen {
						arrow = "⌄"
					}
					uikit.Heading(arrow)
					uikit.Caption(label).SingleLine()
				}).Clicked() {
					d.lastAttemptOpen = !d.lastAttemptOpen
				}
				if !reflect.DeepEqual(d.draft(), d.sent) {
					uikit.Caption(locales.DraftChangedNotSent()).TextColor(t.Warning)
				} else if !d.composeWaiting {
					uikit.Tip(uikit.Meta(locales.DraftMatchesLastAttempt()),
						locales.TheDraftSnapshotMatchesVariables())
				}
				if previewLimited {
					uikit.Tip(uikit.Caption(locales.PreviewLimited()).TextColor(t.TextMuted),
						locales.PreviewLimitedTo8Mib())
				}
			})
			if d.lastAttemptOpen {
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(uikit.Colors(t).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Background(uikit.Colors(t).Window)).Children(func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Start)).Children(func() {
						uikit.Body(d.sent.Method + " " + d.sent.URL).Label(locales.LastSentDraftUrl()).Selectable().Shrink(1)
						a.unicodeMarker("last-sent-url", d.sent.URL, false)
					})
					uikit.Meta(locales.DraftSnapshotVariablesScriptsRedirects())
					if d.response != nil {
						uikit.Meta(locales.ResponseFromTime(d.response.At.Local().Format("15:04:05")))
					}
				})
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if outcome == "Cancelled" && (d.response != nil || len(d.composeReplies) > 0 || d.responseTab == resViewConsole) {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() { a.cancelledResult(t, d) })
		} else if outcome == "Network error" && d.response != nil || outcome == request.StagePostResponseScript || outcome == "Timed out" && d.response != nil {
			a.sendFailureLine(t, d, outcome, detail)
		}
		if d.response == nil && len(d.composeReplies) == 0 && len(d.console) == 0 {
			// Nothing has come back yet: the empty state says what to do, and
			// the tabs wait for something to read.
			a.responseBody(t, d)
			return
		}
		if d.comparing {
			a.responseBody(t, d)
			a.responseProvenance(t, d)
			return
		}
		a.responseBody(t, d)
	})
}

func (a *app) cancelledResult(t *ui.Theme, d *requestDocument) {
	uikit.Body(locales.WaitingCancelledTheServerMay()).TextColor(t.Text)
	// TODO(mygo 1.0): ui.Collapsible takes a signal in 1.0, not a pointer: keep d.sendDetails in a *ui.Signal and pass it
	ui.Collapsible("Technical details", &d.sendDetails, func() {
		uikit.Meta(d.composeResult).Selectable().FillWidth()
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
func (a *app) sendFailurePanel(t *ui.Theme, d *requestDocument) {
	c := ui.Current()
	f := a.sendFailureOf(d)
	if f == nil {
		uikit.Body(d.sendOutcome).TextColor(t.Warning)
		uikit.Body(d.composeResult).TextColor(t.Text).Selectable().FillWidth()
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
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.MaxWidth(560), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		if !transport && d.sendOutcome != "" {
			uikit.Body(d.sendOutcome).TextColor(t.Warning)
		}
		uikit.Tip(uikit.Callout(uikit.CalloutDanger, text, nil), f.raw).FillWidth()
		allowed := f.tls() && f.host != "" && a.inspectionConfig().AllowsUntrusted(f.host)
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Wrap(true), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			switch {
			case f.tls() && f.host != "" && !allowed:
				if uikit.SecondaryButton(locales.AllowUntrustedCertificateFor(f.host)).Clicked() {
					a.allowUntrustedHost(f.host)
					// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
					c.Invalidate()
				}
			case f.tls() && f.host != "":
				if uikit.PrimaryButton(locales.SendAgain()).Clicked() {
					a.sendComposed()
					c.Invalidate()
				}
			}
			a.sendFailureActions(d, f)
		})
	})
}

// sendFailureLine is the same explanation where a response arrived but the
// send still did not finish, as a failed post-response script does. The
// response stays below it, so this is one line rather than a card.
func (a *app) sendFailureLine(t *ui.Theme, d *requestDocument, outcome, detail string) {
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
	}), tip).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)).FillWidth()
}

// sendFailureActions are the actions every failed send offers: the Console
// that keeps the error and what its scripts printed, and the error itself on
// the clipboard.
func (a *app) sendFailureActions(d *requestDocument, f *sendFailure) {
	c := ui.Current()
	if uikit.SecondaryButton(locales.OpenConsole()).Clicked() {
		d.comparing = false
		d.responseTab = resViewConsole
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	if f != nil && uikit.RowIconButton(locales.CopyError(), locales.CopyError(), copyIcon).Clicked() {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.Services().WriteClipboard(f.raw)
	}
}

// responseProvenance says when the response arrived and whether the capture it
// came from was rewritten by sending it again.
func (a *app) responseProvenance(t *ui.Theme, d *requestDocument) {
	if d.response == nil || d.sentSet && !d.comparing {
		return
	}
	provenance := locales.ResponseFromTime(d.response.At.Local().Format("15:04:05"))
	uikit.Tip(uikit.Meta(provenance).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)),
		locales.RedirectsCookiesAndProxyRules())
}

// responseBody shows the chosen view of the last response.
func (a *app) responseBody(t *ui.Theme, d *requestDocument) {
	if d.responseTab == resViewConsole {
		runConsole(d.console)
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if d.response == nil && len(d.composeReplies) == 0 {
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			if !d.composeWaiting && d.sendOutcome == "" {
				// Nothing has run yet: Postman shows the three actions
				// alone, with no icon, heading or description repeating
				// what they say.
				a.responseNextSteps(t)
				return
			}
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(t.Space(uikit.SpaceXL)), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				if d.composeWaiting {
					uikit.Spinner(locales.WaitingForRequestResult())
					if budget := a.sendBudget(d.draft()); budget > 0 {
						uikit.Hint(locales.WaitingResponseTimeout(int(budget.Seconds())))
					} else {
						uikit.Hint(locales.WaitingForResponseNoRequest())
					}
				} else if d.sendOutcome == "Cancelled" {
					a.cancelledResult(t, d)
				} else {
					a.sendFailurePanel(t, d)
				}
				if d.composeWaiting || d.sendOutcome == "Timed out" {
					uikit.Meta(locales.CancellingDoesNotUndoServer())
				}
			})
		})
		return
	}
	if d.comparing {
		a.responseCompare(t, d)
		return
	}
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch d.responseTab {
	case resViewBody:
		// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
		var responseFocus ui.Handle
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
			emptyBodyHint(t)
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
		if d.responseEditor != nil {
			d.responseEditor.SoftWrap = !a.bodyNoWrap[0]
		}
		switch d.responseFormat() {
		case "Raw":
			if d.responseEditor == nil {
				buf := editor.NewBuffer(body)
				d.responseEditor = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.ResponseBody()}
			}
			a.bodyMenu(d.responseEditor, outline.crumbs, outline.key, jsonCrumbSource{})
			a.outlineEditor(d.responseEditor, outline, func() {
				requestCodeEditor(d.responseEditor, &responseFocus)
			})
		case "Hex":
			a.responseHex(d, body)
		case "Base64":
			a.responseBase64(d, body)
		case "Preview":
			a.responsePreview(d, body)
		default:
			if d.responseEditor == nil {
				value := jsontext.Value(body)
				isJSON := value.Indent(jsontext.WithIndent("  ")) == nil
				if isJSON {
					body = string(value)
				}
				buf := editor.NewBuffer(body)
				if isJSON {
					buf.SetLanguage(editor.LanguageNamed("json"))
				}
				d.responseEditor = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, Label: locales.ResponseBody()}
			}
			a.bodyMenu(d.responseEditor, outline.crumbs, outline.key, jsonCrumbSource{})
			a.outlineEditor(d.responseEditor, outline, func() {
				requestCodeEditor(d.responseEditor, &responseFocus)
			})
		}
	case resViewContract:
		if d.response == nil {
			uikit.Hint(locales.NoResponseYet()).Padding(t.Space(uikit.SpaceL))
			return
		}
		a.contractView(t, fmt.Sprintf("send:%d:%s:%d", d.response.ID, d.response.URL, d.response.Status), a.captureExchange(d.response))
	case resViewHeaders:
		if d.response == nil {
			uikit.Hint(locales.NoResponseYet()).Padding(t.Space(uikit.SpaceL))
			return
		}
		headers := d.response.ResponseHeader
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				uikit.Meta(locales.ResponseHeadersCount(headerLineCount(headers))).FontFeatures("tnum").Grow(1)
				if hasSensitiveHeader(headers) {
					label := locales.Reveal()
					if d.headerReveal {
						label = locales.Hide()
					}
					if uikit.Tip(uikit.CompactButton(label).Label(locales.RevealCredentials()), locales.CredentialsAreMaskedSoA()).Clicked() {
						d.headerReveal = !d.headerReveal
					}
				}
			})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				a.headerTable(headers, d.headerReveal, "sent-response", nil)
			})
		})
	case resViewCookies:
		a.responseCookies(t, d)
	case resViewTiming:
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			if d.response == nil {
				uikit.Hint(locales.NoResponseYet())
				return
			}
			index := a.sentFlowIndex(d)
			// A linked capture's timing view carries the total in its own
			// header; the line above it is only for a send without one.
			if index < 0 {
				uikit.Body(locales.TotalMsBytes(d.response.Millis, humanBytes(d.response.Bytes)))
			}
			if uikit.CompactButton(locales.InspectTimingInCapture()).Disabled(index < 0).Clicked() {
				if index >= 0 {
					a.inspectCapture(a.flows[index].id)
					a.syncDetail()
					a.inspect.pane, a.inspect.ready = inspectorSplit, true
					a.inspect.tab[1] = resViewTiming
				}
			}
			if index < 0 {
				uikit.Meta(locales.ThisSendSWireCapture())
			} else {
				a.timingView(a.flows[index])
			}
		})
	case resViewTests:
		a.checksView(t, d)
	}
}

// responseNextSteps is the response pane before anything has run: the three
// actions a person takes from here, alone. Postman shows no icon or heading
// above them, so the actions are the whole empty state.
func (a *app) responseNextSteps(t *ui.Theme) {
	c := ui.Current()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.Space3XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.Space3XL), 0, 0, 0), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		step := func(label string, icon *ui.SVG, run func()) {
			b := uikit.NextStepRow(label, icon)
			if b.Clicked() {
				run()
				// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
				c.Invalidate()
			}
		}
		step(locales.ResponseEmptySend(), sendIcon, func() { a.sendComposed() })
		step(locales.ResponseEmptySendCheck(), checkIcon, func() {
			a.sendComposed()
			if doc := a.requestDocument; doc != nil {
				doc.composeTab = composeTabChecks
			}
		})
		step(locales.ResponseEmptyCapture(), captureIcon, func() {
			a.openPageTab(pageLive, tabOpen{})
		})
	})
}

// showsResponseCheckHint reports whether a successful saved HTTP send has no
// checks or post-response tests yet, and the person has not dismissed the
// hint for that request this session.
func (a *app) showsResponseCheckHint(d *requestDocument) bool {
	if d == nil || d.savedKey == "" || d.protocol != "" || a.isWebSocket(d) ||
		d.composeWaiting || !d.sentSet || d.response == nil || d.sendFailure != nil {
		return false
	}
	if d.response.Status == 0 || d.checks != (request.Checks{}) || len(d.composeTests) > 0 {
		return false
	}
	return !a.checkHintDismissed[d.savedKey]
}

// responseCheckHint is the one next step after such a send: add a status check
// for the response, keep it as an example, or dismiss the line.
func (a *app) responseCheckHint(t *ui.Theme, d *requestDocument) {
	c := ui.Current()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
		uikit.Body(locales.AddCheckForResponse()).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
		if uikit.LinkButton(locales.AddCheck()).Clicked() {
			d.composeTab = composeTabChecks
			if d.response.Status != 0 {
				d.checks.Status = strconv.Itoa(d.response.Status)
			}
			// The new check, not the response result: the field is what the
			// person came here to fill in. A request made before its first
			// binding waits for the Checks tab to build it.
			d.checksStatus.Focus()
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
		if uikit.LinkButton(locales.SaveAsExample()).Clicked() {
			a.saveExample(d)
			c.Invalidate()
		}
		if uikit.RowIconButton(locales.DismissNotification(), locales.DismissNotification(), closeIcon).Clicked() {
			if a.checkHintDismissed == nil {
				a.checkHintDismissed = map[string]bool{}
			}
			a.checkHintDismissed[d.savedKey] = true
			c.Invalidate()
		}
	})
}

// The Checks tab's filters: all results, then one kind on its own.
const (
	checksAll = iota
	checksPassed
	checksFailed
	checksSkipped
)

// checksView is the Checks tab: the counts as a filter above the results, and
// the rerun action beside them. The filter is a view of the last send, so it
// resets with the next one.
func (a *app) checksView(t *ui.Theme, d *requestDocument) {
	passed, failed, skipped := 0, 0, 0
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
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Segmented(&d.checksFilter, labels...).Label(locales.Checks())
		ui.Spacer()
		if failed > 0 {
			if uikit.Tip(uikit.CompactButton(locales.RerunFailed()).Height(uikit.HeightControl), locales.RerunFailedChecksTip()).Clicked() {
				a.rerunFailedChecks()
			}
		}
	})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		if len(d.composeTests) == 0 {
			uikit.Hint(locales.NoAssertionsAddResponseChecks())
			return
		}
		shown := 0
		for _, result := range d.composeTests {
			if !checksFilterShows(d.checksFilter, result) {
				continue
			}
			testResultRow(result, a.openTestDiff)
			shown++
		}
		if shown == 0 {
			switch d.checksFilter {
			case checksPassed:
				uikit.Hint(locales.NoPassedChecks())
			case checksFailed:
				uikit.Hint(locales.NoFailedChecks())
			case checksSkipped:
				uikit.Hint(locales.NoSkippedChecks())
			}
		}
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
	c := ui.Current()
	t := c.Theme()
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
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Gap(t.Space(uikit.SpaceHair))).Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
			uikit.Body(name).TextColor(color).Grow(1).MinWidth(0)
			if !result.Pass && result.HasDiff && showDiff != nil {
				if uikit.LinkButton(locales.ShowDiff()).Clicked() {
					showDiff(result)
				}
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
				Padding(0, 0, 0, t.Space(uikit.SpaceL)).SingleLine()
		}
		if result.Error != "" {
			uikit.Meta(result.Error).Padding(0, 0, 0, t.Space(uikit.SpaceL)).Selectable()
		}
	})
}

func runConsole(entries []request.ConsoleMessage) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		if len(entries) == 0 {
			uikit.Hint(locales.NoOutputCallConsoleLog())
		}
		for _, entry := range entries {
			color := style.Palette.Text
			if entry.Kind == "error" {
				color = style.Palette.Danger
			}
			uikit.DataBody(entry.Phase + " · " + entry.Kind + " · " + entry.Text).TextColor(color).Selectable().FillWidth()
		}
	})
}

// responseCompare fills the response area with the last send beside the
// capture it came from, and puts the response tabs back when it closes.
func (a *app) responseCompare(t *ui.Theme, d *requestDocument) {
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if uikit.ToolbarButton(locales.BackToResponse(), locales.BackToTheResponse(), false).Gap(t.Space(uikit.SpaceXS)).Children(func() {
			ui.Icon(backIcon).Size(uikit.IconInline, uikit.IconInline)
			uikit.Caption(locales.BackToResponse())
		}).Clicked() {
			d.comparing = false
		}
		uikit.Meta(locales.ComparingWithTheSourceCapture())
	})
	if d.source == nil || d.response == nil {
		uikit.Hint(locales.TheSourceCaptureIsNo()).Padding(t.Space(uikit.SpaceL))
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
	uikit.Meta(locales.LastSendClientRequestAnd()).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))
	d.comparison.compare(*d.source, right, [2]string{fmt.Sprintf("Source #%d", d.sourceFlow), "Last send"}, &a.diffSplit, nil, nil)
}

// responseCookies lists what the response asked the client to store.
func (a *app) responseCookies(t *ui.Theme, d *requestDocument) {
	if d.response == nil {
		uikit.Hint(locales.NoResponseYet()).Padding(t.Space(uikit.SpaceL))
		return
	}
	a.cookieView(d.response.ResponseHeader, true, &d.cookieReveal, nil, a.editorPaneWidthAt(&a.editorRespPane, 100-draftPercent))
}

// responseFormat names the response body's selected representation.
func (d *requestDocument) responseFormat() string {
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
	c := ui.Current()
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
	uikit.Hint(locales.NoPreviewFor(cmp.Or(ct, "this body"))).Padding(c.Theme().Space(uikit.SpaceXL))
	if uikit.SecondaryButton(locales.ShowAsText()).Margin(0, c.Theme().Space(uikit.SpaceL)).Clicked() {
		d.responseView = responseFormatIndex("Pretty")
	}
	if uikit.SecondaryButton(locales.ShowAsHex()).Margin(0, c.Theme().Space(uikit.SpaceL)).Clicked() {
		d.responseView = responseFormatIndex("Hex")
	}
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
	c := ui.Current()
	if r := d.response; r != nil && d.responseBinary() {
		a.responseBinaryHeader(d, body)
	}
	rows := hexRows(body, "")
	if len(rows) == 0 {
		uikit.Hint(locales.EmptyBody()).Padding(c.Theme().Space(uikit.SpaceL))
		return
	}
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	ui.List(&d.responseList, len(rows), func(i int) {
		uikit.DataMeta(hexLine(body, rows[i])).TextColor(style.Palette.Text).Padding(c.Theme().Space(uikit.SpaceXS), c.Theme().Space(uikit.SpaceL)).SingleLine()
	}).Style(style.Grow(1))
}

// responseBase64 fills the response body with its exact bytes as Base64,
// available for text and binary bodies alike.
func (a *app) responseBase64(d *requestDocument, body string) {
	c := ui.Current()
	if r := d.response; r != nil && d.responseBinary() {
		a.responseBinaryHeader(d, body)
	}
	text := base64Text(&d.responseB64, body)
	rows := base64Rows(text)
	if rows == 0 {
		uikit.Hint(locales.EmptyBody()).Padding(c.Theme().Space(uikit.SpaceL))
		return
	}
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	ui.List(&d.responseBase64List, rows, func(i int) {
		uikit.DataMeta(base64Line(text, i)).TextColor(style.Palette.Text).
			Padding(c.Theme().Space(uikit.SpaceXS), c.Theme().Space(uikit.SpaceL)).SingleLine()
	}).Style(style.Grow(1))
}

// responseBinaryHeader names a binary response: its size and content type, the
// encoding that was not undone when that is why, and the exact bytes' save
// action.
func (a *app) responseBinaryHeader(d *requestDocument, body string) {
	c := ui.Current()
	r := d.response
	if r == nil {
		return
	}
	t := c.Theme()
	size := max(r.ResponseBodySize, len(body))
	contentType := cmp.Or(r.ResponseHeader.Get("Content-Type"), locales.BinaryBodyUnknownContentType())
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM))).
		Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL), t.Space(uikit.SpaceS)).Children(func() {
		uikit.Meta(locales.BinaryBodySummary(size, contentType)).TextColor(style.Palette.TextMuted).SingleLine().Shrink(1)
		ui.Spacer()
		if uikit.CompactButton(locales.SaveBody()).Clicked() {
			a.saveResponseBody(*r)
		}
	})
	if r.ResponseBodyBinary {
		if encoding := r.ResponseHeader.Get("Content-Encoding"); encoding != "" {
			uikit.Hint(locales.BinaryBodyEncodingUndecoded(encoding)).
				Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceS))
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

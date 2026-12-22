package app

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/baba983/vscroxy/internal/appicon"
	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/linkedmap"
	"github.com/baba983/vscroxy/internal/markers"
	"github.com/baba983/vscroxy/internal/playground"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/internal/undo"
	"github.com/baba983/vscroxy/internal/upstream"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/baba983/vscroxy/internal/watchdog"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"golang.org/x/net/http/httpguts"
)

// page is what the content area shows for the sidebar's one choice.
type page int

const (
	pageLive        page = iota // live traffic, under a view or quick filter
	pageSession                 // historical session tabs
	pageRequest                 // a request document from the collections
	pageAPI                     // an API contract
	pageRuns                    // the run records, which take the window
	pageDiagnostics             // connection diagnostics
	pageOverview                // session or selection overview
	pageDiff                    // the full-width comparison workspace
	pageSettings                // Settings and the debugging tools, as a tab
	pageRunReport               // the collection runner's session reports
)

// capture reports whether the page reads captured traffic.
func (p page) capture() bool { return p == pageLive }

// The main window's default size. A first launch fits it to the primary
// display's work area, leaving mainWindowMargin for the desktop; the minimum
// is the smallest window the screens are laid out for. MyGo fits a window
// restored from StateKey to its display itself.
const (
	mainWindowWidth     = 1280
	mainWindowHeight    = 800
	mainWindowMinWidth  = 960
	mainWindowMinHeight = 600
	mainWindowMargin    = 80
)

// fitMainWindow fits the main window's default to a work area. A display
// that does not report one leaves the default.
func fitMainWindow(width, height, workWidth, workHeight int) (int, int) {
	if workWidth <= 0 || workHeight <= 0 {
		return width, height
	}
	return min(width, max(mainWindowMinWidth, workWidth-mainWindowMargin)),
		min(height, max(mainWindowMinHeight, workHeight-mainWindowMargin))
}

func mainWindowBounds() (int, int) {
	area := mygo.Screen.PrimaryDisplay().WorkArea
	return fitMainWindow(mainWindowWidth, mainWindowHeight, area.Width, area.Height)
}

// appSignal is the channel a test installs through watchApp. Construction
// starts workers before a test can install it, so workers load it from other
// goroutines: publish it with CompareAndSwap instead of assigning the field.
type appSignal struct {
	ch chan struct{}
}

// app is the state the window shows; view reads it and the controls write it.
type app struct {
	// changed is a test hook: workers pulse it when they ask the UI to redraw,
	// so tests can wait for the state change instead of polling the clock.
	changed atomic.Pointer[appSignal]

	flows   []flow
	visible []int
	// Filters and retention rewrite visible indices in place, including
	// changes that keep the same length and backing array.
	rowOrderVersion uint64
	// A cleared list waits for the next request without restarting setup.
	captureCleared bool
	// hasDecryptedHTTPS says the capture holds an HTTPS/WSS exchange the
	// proxy decrypted. It is updated once when a flow arrives, is deleted,
	// or a capture is restored; the Live banner reads it without walking
	// the capture on every change.
	hasDecryptedHTTPS bool
	domains           []domain
	clients           []domain
	// clientApps are each app's executables. tally keeps what all of these
	// are listed from (tally.go), so a build never walks every flow.
	clientApps map[string][]capture.SSLApp
	tally      tally

	// The draft stays editable while a complete condition previews results.
	compiled      compiledSearch
	query         string
	queryMode     searchMode
	queryProblem  string
	searchProblem string
	// queryCaret is where the caret goes in the field once it shows a
	// text set from elsewhere: a completion or a chip turned back into text.
	queryCaret *int
	// queryOpen is whether the field's autocomplete showed in the last
	// build, to tell Down opening it from Down meant for the requests.
	queryOpen bool
	// filterHistory holds the applied traffic filters, newest last.
	filterHistory inputHistory
	filterLast    string // the text Enter or blur last put in the history
	// customMethods are the methods typed in the method field that the
	// built-in list lacks, oldest first.
	customMethods []string
	// guide shows the setup guide in place of the traffic list (guide.go).
	guide bool
	// guideExpanded shows the full step list under the compact guide banner.
	guideExpanded bool
	// firstRun is what firstLaunch answered at construction, before any
	// settings write. The guide and the Playground seed read this one
	// answer, so they cannot disagree later in the launch.
	firstRun bool
	// playground is the Playground collection's local server, started
	// when that collection is loaded or opened (playground.go).
	playground *playground.Server
	filter     string
	chip       int
	// search is the capture search field, kept to tell where the keyboard is.
	search ui.Element
	// searchAll is the Search view: one query over saved requests,
	// environments and captured flows. Its worker never holds a UI element.
	searchAll globalSearch
	// requestConsole is the bottom Console of the request workspace: sent
	// requests and the lines their scripts printed. It is memory only.
	requestConsole consolePanel
	clearOpen      bool
	pendingHARCopy []flow

	// Capture filters and the request library have independent selections.
	// Each workspace has two sections, chosen in its sidebar: live traffic or
	// an investigation, and request documents or API contracts.
	page          page
	sidebarChoice string
	// sidebarMode is which half of the sidebar shows: the traffic or the
	// collections. It follows the active tab when that changes, and the
	// switch at the sidebar's top flips it without touching the tabs.
	sidebarMode    int
	sidebarFollows tabID
	requestChoice  string
	// treeFocus is a request row that should take the keyboard after a click
	// opened its preview without moving focus.
	treeFocus string
	// treeFocusID is the tree row a rebuild must put the keyboard back on:
	// a fold or an unfold makes the rows anew, so the row that asked keeps
	// its focus by name.
	treeFocusID   string
	treeRevealID  string
	treeRevealGen int
	requestQuery  string
	// folderRename is the collection or folder being renamed in place, with
	// its draft name. A path that is empty means no row is editing.
	folderRename folderRenameState
	// titleEdit is the open request's name being edited on its breadcrumb,
	// with its draft name. An empty id means no title is editing.
	titleEdit requestTitleEdit
	// requestGen changes with the library, so the command palette rebuilds
	// its request index only when the requests do.
	requestGen   int
	requestIndex requestSearchIndex
	// pendingMove is the drop a tree row queued during the view pass; the
	// next pass applies it, as a menu action that removes rows does.
	pendingMove *libraryMove
	moveTo      moveToState
	// paletteAssets caches scored and sorted resource candidates for one
	// query/library/variables/history key. Repeated palette frames with an
	// unchanged query are lookups, not rescans of the request library.
	paletteAssets *linkedmap.LRUCache[paletteAssetCacheKey, paletteAssetResult]
	// fuzzyLists holds scored name-list hits by owner, query and generation.
	fuzzyLists *linkedmap.LRUCache[fuzzyListKey, fuzzyListCacheValue]
	renameOpen bool
	// saveAfterRename makes the rename dialog Save to collection.
	saveAfterRename bool
	// requestSavePending counts the builds left before a request Save runs.
	// A click or shortcut arrives before the text just typed has been
	// published to the bound fields, so Save waits for that build instead of
	// reading a field that still holds the text from one keystroke ago.
	requestSavePending int
	// requestSaveDocs are the documents a pending Save belongs to. A switch
	// in the same input batch may make another document open, and the save
	// must still write the one whose Save was asked for.
	requestSaveDocs []*requestDocument
	settingsOpen    bool
	settingsTab     int
	// captureSettings opens Settings → Capture for a notice action; it is a
	// field so the retention path does not make settingsRegistry's
	// initialization cycle through openSettings.
	openCaptureSettings func()
	settingsQuery       string
	// settingsGen changes when a setting is saved; settingsIndex caches the
	// localized search rows until the language or this generation changes.
	settingsGen          int
	settingsIndex        settingsSearchIndex
	settingsSearchHandle ui.Element
	// settingsResultFocus is the first result row, and settingsFocusResults
	// asks the next build for its focus: Down in the search field moves the
	// keyboard into the results.
	settingsResultFocus  ui.Element
	settingsFocusResults bool
	// dismissedNotices are the stable ids of notices the person chose not
	// to see again. They are local and saved by id, never by text.
	dismissedNotices []string
	// settingsFocusSearch is a request token: zero leaves focus alone, each
	// increment asks the search field for focus again.
	settingsFocusSearch uint64
	// logLevel is the live setting that currentSettings saves. It stays
	// separate from saved.LogLevel until the write succeeds.
	logLevel string
	// logLevelPickerOpen is the palette's Set Log Level dialog; the level
	// is a draft until Done, then it changes the open log and settings.json.
	logLevelPickerOpen bool
	logLevelPicker     string
	// settingsChoice is the category list's id for settingsTab, which the list
	// chooses by.
	settingsChoice string
	// inspectorWin is the detached inspector window while it is open;
	// inspectorDetached keeps the main window from drawing the same panes.
	// inspectorInWindow is true only while that window draws them, so the
	// inspector measures its own width rather than the main window's.
	inspectorWin      *mygo.Window
	inspectorDetached bool
	inspectorFocused  bool
	inspectorInWindow bool
	// toolsOpen is whether Settings shows a debugging tool's page rather
	// than a settings category, and toolsPage which one: "rules", "hosts"...
	toolsOpen bool
	toolsPage string
	// toolsMenuAction is a menu command chosen while a tool was in front.
	toolsMenuAction string
	// launchPort is the saved setting this run started with: a different
	// saved value waits for a restart.
	launchPort       int
	importOpen       bool
	exportCenterOpen bool
	importSource     int
	// progressDialog is the Dialog location's modal. The id keeps a finishing
	// task from closing a newer dialog's modal.
	progressDialogOpen bool
	progressDialogID   uint64
	// docsOpen shows a collection's or folder's read-only documentation;
	// docsPath is what it covers. docsMarkdown keeps the view's parse.
	docsOpen       bool
	docsPath       string
	docsMarkdown   markdown.Options
	docsSampleLang map[string]int
	contractCache  *linkedmap.LRUCache[string, contractResult]
	// aboutOpen shows the About window; aboutTab picks its licenses page.
	// aboutLicense and aboutNotices are the texts the package ships.
	aboutOpen     bool
	aboutTab      int
	aboutLicense  string
	aboutNotices  string
	aboutMarkdown markdown.Options
	deviceUI      deviceSetup
	clientUI      clientSetup
	diagnostics   captureDiagnostics

	apis            []*apiDocument
	apisPath        string
	apiChoice       string
	apiGenerateOpen bool
	apiCollection   string

	// chosen are the rows chosen for a bulk action, by flow id.
	chosen *ui.Set[int]
	// compare holds the two-command selection and the read-only diff view,
	// independent of the traffic table's own selection and diffs.
	compare          compareState
	overviewScope    overviewScope
	overviewCache    overviewCache
	overviewState    overviewState
	deviceAskMu      sync.Mutex
	deviceAskPending *deviceAskRequest
	deviceAskOpen    bool
	// picked bridges the table's row-index API; pickedID survives row rebuilds.
	picked   int
	pickedID int
	// undo is the in-memory undo/redo service. Every operation pushes an
	// element there, and a notice keeps the element's handle so its Undo acts
	// on that operation. Nothing here is persisted; a restart starts empty.
	undoService    *undo.Service
	undoSuppressed int
	// bulkUndo is the last Clear or multi-row Delete's Undo snapshot and what
	// it keeps alive: its rows count against the capture limits with the live
	// ones, and a newer bulk deletion releases it. See deleteFlows.
	bulkUndo bulkUndoState
	// undoApplyCount counts state applications by undo elements. A grouped
	// operation applies its whole state once, not once per resource.
	undoApplyCount int
	// pendingFlowDelete waits for the next view pass: the row menu is built
	// while the table is building, so removing rows in its action would leave
	// the table drawing rows that no longer exist.
	pendingFlowDelete []flow
	tab               int

	// sort is the column the table is sorted by, and sortApplied what the
	// rows were sorted with, so a header click sorts on the next change.
	sort        ui.SortOrder
	sortApplied ui.SortOrder

	sidebarWidth         float32
	tablePercent         float32
	protobufTablePercent float32
	// captureSearchKey and detailKeySuffix keep the mirrored widgets' ids
	// apart while each capture group is built in turn.
	captureSearchKey string
	detailKeySuffix  string
	workbench        desktopWorkbench
	// tabPicker is the document strip's searchable open-tab list.
	tabPicker tabPickerState
	// rightSidebar is the request workspace's third column.
	rightSidebar rightSidebarState
	// checkHintDismissed holds saved request keys whose post-send Add check
	// hint was dismissed. It lasts for this session only.
	checkHintDismissed map[string]bool

	totalBytes int64

	// sourcesApps lists the capture's apps in the sidebar's Sources rather
	// than its hosts, which a fresh app lists first; sourcesAll shows the
	// list whole rather than its five busiest.
	sourcesApps                  bool
	sourcesAll                   bool
	pathsHost                    string
	sourcePaths                  []domain
	expandedClient               string
	relatedHosts, relatedClients []domain
	favoriteDomains              []string
	// regions are the sidebar's foldable regions and whether each is open,
	// built on first use from shutRegions, which settings carries.
	regions     map[string]*ui.Signal[bool]
	shutRegions []string
	// paneHeights are the sidebar's middle regions' body heights, built on
	// first use from savedHeights, which settings carries.
	paneHeights  map[string]*ui.Signal[float32]
	savedHeights map[string]float32
	// windowWidth is the window's width as it last changed: the sidebar gives
	// way when there is no room beside it.
	windowWidth float32
	// The four panes remember the width they were laid out at, so a pane's
	// row can decide what fits instead of guessing a share of the window.
	inspectorReqPane, inspectorRespPane ui.Element
	editorReqPane, editorRespPane       ui.Element
	// capturedRows are the header, Saved and URL rows of each captured
	// document, by document identity: a split capture view draws several
	// documents in one frame, so the rows cannot share one handle. A reused
	// live document keeps its rows, so selecting a flow does not add a
	// MyGo handle binding. A test reads the rhythm the header keeps from them.
	capturedRows map[string]*capturedRowHandles
	// cookieBar is the one-row toolbar above a cookie table.
	cookieBar ui.Element
	// Captured requests as documents (captured_document.go): the drafts of
	// edited or sent captures by flow ID and one reusable untouched editor.
	flowDrafts map[int]*requestDocument
	inlineFlow int // Keep an in-place edit visible only until the reader leaves it.
	live       *requestDocument
	liveFor    int
	// collectionOpen keeps each saved collection's section open or shut,
	// by name, the empty name for the requests outside one.
	collectionOpen collectionFolds
	dirtyRequests  *ui.Set[string]
	// exampleOpen keeps a saved request's Examples branch open, by request
	// key. It is session-only.
	exampleOpen map[string]*ui.Signal[bool]
	// conflict holds a refused library save: the disk version, the draft,
	// and the editor buffer the draft side of the diff keeps editing.
	conflict *saveConflict
	// variableRename is the name prompt and the bulk-edit review; variableRefs
	// is the References view. Neither holds a build-time UI element.
	variableRename variableRenameState
	variableRefs   variableReferencesState
	// history is the local history of one request or folder file.
	history historyView

	// icons caches the app icon per process name; a nil entry means the
	// process has none.
	icons map[string]ui.ImageSource
	// iconLookup asks the desktop for an app's icon; nil is the desktop's own.
	iconLookup func(string) ([]byte, bool)

	// captureTable is the traffic table the view last made: its focus tells
	// whether the keys belong to the list, and it is what reveals a row.
	captureTable      ui.Element
	mountedRows       map[int]*mountedCaptureRow
	captureGeneration uint64
	// detailFor is the flow the detail panes were built from, so the text and
	// the diff buffers are rebuilt only when the choice changes.
	detailFor    int
	body         string
	reqBody      string
	diff         *editor.DiffState
	diffSplit    float32
	diffBaseline bool
	// testDiff holds the failed assertion's two sides while its read-only
	// comparison is open, independent of a captured response's diff.
	testDiff      *editor.DiffState
	testDiffOpen  bool
	testDiffName  string
	testDiffSplit float32
	analysis      captureAnalysis
	replayUI      replaySetup
	bulkSaveUI    collectionSave // saves the chosen rows into a collection
	// lastCollection is the collection the last save this session used, so
	// the next Save as request starts there rather than at the root.
	lastCollection     string
	collectionUI       collectionWizard
	recordCollectionUI collectionRecordingEditor
	tokenLinks         *tokenLinkPreview
	matchUI            requestMatchState
	frames             map[int][]frame
	messageUI          messagePanel
	frameLost          atomic.Int64

	// inspect is the inspector's own view, so the request and the response
	// keep independent tabs and body representations while both are on
	// screen, and the exchange-wide views stay one click away.
	inspect                     inspectorState
	decoder                     quickDecoder
	jsonQuery                   jsonQueryInspector
	treeQuery                   [2]jsonQueryInspector
	queries                     []savedQuery
	queriesPath, queriesProblem string

	// The body panes are indexed the way the rest of the inspector is: 0 is
	// the response, 1 the request. Readers survive leaving Capture to edit or
	// compare a request.
	bodyMode [2]int
	// bodyFormatByType remembers an explicit format per media type, so the
	// next body of the same type opens the way this one was read.
	bodyFormatByType map[string]string
	bodyQuery        [2]string
	headerScroll     [2]*ui.ScrollState
	bodyText         [2]*editor.State
	// bodyDisplayCache holds the one decoded view of each side's raw body.
	bodyDisplayCache [2]bodyDisplayCache
	// bodyPrettyFor is the body the pretty reader holds, so a draft's changed
	// bytes never show in an older reader.
	bodyPrettyFor [2]string
	bodyReader    [2]ui.Element
	// bodyFind is each body pane's find bar; bodyNoWrap turns off soft wrap
	// for a response body, which starts wrapped.
	bodyFind   [2]bodyFindState
	bodyNoWrap [2]bool
	// showAutoHeaders opens the Headers tab's generated rows. It is app-wide
	// and memory only, and starts collapsed.
	showAutoHeaders bool
	// showFieldContentTypes opens the multipart table's per-part Content type
	// column. It is app-wide and memory only, and starts hidden as Postman's
	// optional column does.
	showFieldContentTypes bool
	// jsonCrumbs holds the path at each pane's caret. The answer is reused
	// while neither the caret nor the reader's text version changes.
	jsonCrumbs     [2]jsonBreadcrumbs
	activeJSONPath activeJSONPath
	// showJSONPath draws the breadcrumb bar above a JSON body. The path and
	// the body menu work whether or not it is on.
	showJSONPath bool
	// responseCrumbs caches the tree the sent response's Outline reads; its
	// breadcrumb bar is not drawn, but the parse belongs to this one editor.
	responseCrumbs jsonBreadcrumbs
	outline        outlineUI
	bodyNotice     [2]string
	jsonScroll     [2]*ui.ScrollState
	hexScroll      [2]*ui.ScrollState
	base64Scroll   [2]*ui.ScrollState
	bodyB64        [2]base64BodyCache
	// The wire text and its reader are built once per exchange, not per frame.
	rawText   [2]string
	rawEditor [2]*editor.State

	// The parsed and decoded previews are cached per side, so two visible
	// panes do not rebuild each other's tree on every frame.
	htmlDoc [2]*richtext.Document
	htmlFor [2]string
	// Formatted code, Markdown and merged streams are built once per body.
	formattedCode [2]*editor.State
	codeFor       [2]string
	markdownDoc   [2]*richtext.Document
	markdownFor   [2]string
	mergedText    [2]*editor.State
	mergedFor     [2]string
	imageBmp      [2]*ui.Bitmap
	imageFor      [2]string
	imageErr      [2]string
	jsonTrees     [2]jsonTreeResult
	jsonExpanded  [2]map[nodeID]bool
	// jsonExpandRev counts the changes to jsonExpanded, which remake the
	// tree's rows: closing one node and opening another keeps its size.
	jsonExpandRev [2]int
	jsonReader    [2]jsonReader
	protoFor      [2]string
	protoOK       [2]bool
	// protoOwner is the side whose shared protobuf reader is live now.
	protoOwner                        int
	protobuf                          protoInspector
	protoTypes                        []protoTypeRule
	protoTypesPath, protoTypesProblem string
	structured                        [2]structuredInspector

	// newRows counts traffic that arrived while the list was paused, so the
	// footer can offer to resume following without moving the reader.
	newRows       int
	autoSelect    bool
	autoSelecting bool
	lastPicked    int

	// recordingPaused keeps the proxy forwarding without keeping ambient
	// traffic; unrecorded holds what it let pass, so their messages are not
	// kept either. lastFlow is when capture last delivered anything, for
	// the activity strip's clock.
	recordingPaused     bool
	unrecorded          map[int]bool
	lastFlow            atomic.Int64
	collectionRecording *collectionRecording

	srv              *capture.Server
	collecting       bool
	captureReadyOnce sync.Once
	win              *mygo.Window
	// uiContext is the main window's context once its view runs, for
	// workers to post model ticks to (invalidate).
	uiContext atomic.Pointer[ui.Context]
	updates   workspaceUpdates
	// tickPosted coalesces the ticks workers ask for into one.
	tickPosted   atomic.Bool
	readyWorkers atomic.Uint32
	// tray is the menu bar icon and its menu; nil when the platform has no
	// tray library. anim draws its cat frames; trayAnimation is the live
	// "Animate the menu bar cat" setting.
	tray          trayUI
	trayAnim      trayAnimator
	trayAnimation bool
	// titleWindow is the main window through a seam tests can count; the
	// title and the edited flag are published only when they change.
	titleWindow  titleWindow
	windowTitle  string
	windowEdited bool
	titleSynced  bool
	dialogs      dialogQueue
	control      *desktopControl
	caPath       string
	certificate  certificateSetup
	// certBannerOff puts away the capture screen's certificate banner for
	// this run: it is a statement of the state, not a dialog to answer.
	certBannerOff bool
	systemProxy   proxySetup
	// sleep holds one idle-sleep assertion for active runs; resumeWatch
	// rechecks the system proxy when the machine wakes.
	sleep       sleepGuard
	resumeWatch resumeWatch
	// lifecycle owns graceful cleanup. The hooks let tests drive quit without
	// starting MyGo's native event loop; nil means use the real MyGo calls.
	lifecycle *lifecycle.Lifecycle
	// startupLifetime owns the watchdog started by the first frame and is
	// released by the shutdown joiner in installShutdown.
	startupLifetime *lifecycle.DisposableStore
	uiWatchdog      *watchdog.Watchdog
	firstFrameOnce  sync.Once
	watchdogArmed   bool
	startup         *startupRunner
	// sessionStore owns what belongs to one loaded capture: its body
	// searches, message search and protobuf inspector. replaceSession
	// disposes the whole store, then starts the next one.
	sessionStore *lifecycle.DisposableStore
	quitOnMain   func(func())
	quitApp      func()
	relaunchApp  func()
	quitError    func(error)
	rulesPath    string
	files        map[string]*store.File // see file
	scripts      scriptStore
	addons       scriptStore
	addonsShown  bool // the Scripts page shows the addons
	rules        []capture.Rule
	ruleUI       ruleEditor
	rewriteOpen  bool
	valueEdit    valueEdit
	jsonEdit     jsonEdit
	forward      forwardEdit
	valueRules   map[string]capture.RewriteDocument // rewrite rules parsed, by their text
	bodyPointer  bodyPointer
	configImport configImport
	scenarioUI   scenarioUI
	throttle     capture.Throttle
	network      networkWorkbench
	upstream     string // the active configuration's summary, for the chip
	// upstreamCfg is the active configuration without passwords; the sealed
	// passwords are in upstreamSecrets. upstreamUI is the Settings draft.
	upstreamCfg     upstream.Settings
	upstreamSecrets map[string]string
	upstreamProblem string
	upstreamLoading bool
	upstreamPending chan upstreamLoadResult
	upstreamEpoch   atomic.Uint64
	upstreamRetry   upstreamRetry
	upstreamUI      upstreamEditor
	errText         string
	dropped         int64
	scriptErrs      int64

	// ssl keeps the active domain/executable rules and an isolated editor
	// draft. Cancelling the editor never changes active inspection.
	sslPath      string
	sslAll       bool
	sslHosts     string
	sslExclude   string
	sslUntrusted string
	sslApps      []capture.SSLApp
	sslOpen      bool
	sslDraft     *capture.SSLConfig
	sslList      *ui.Signal[int]
	sslRules     sslRulesEditor

	// appearance is "light", "dark", or empty to follow the system; dark is
	// what it resolved to.
	appearance string
	dark       bool
	// zoom is the window's content zoom, one of zoomLevels; zero has never
	// been set and shows at 100%, as a settings file from before zoom reads.
	zoom float32
	// language is "en" or "zh-Hans", or empty to follow the computer's
	// languages (see language.go).
	language string
	// windowBehind is whether another window is in front of this one;
	// its selections then turn gray.
	windowBehind bool

	// dataDir is the root of every private file this app owns, including
	// the log. It comes from the shared resolver, never from each caller's
	// idea of home.
	dataDir string
	// settings are what the window keeps between launches, besides its
	// bounds, which MyGo saves with the window's StateKey.
	settingsPath     string
	androidProxyPath string
	// backupDir keeps the last copies of the files the app replaces, so an
	// upgrade or a mistaken save never loses what was there.
	backupDir string
	// trustedLinkHosts are local approvals to open links from content
	// without asking again. Keys name one scheme, host and port.
	trustedLinkHosts []string
	// project trust is a local decision per project folder. A worker can be
	// waiting for an answer while frames keep drawing, so the pending asks
	// and the saved lists share one lock.
	trustMu           sync.Mutex
	trustedProjects   []string
	untrustedProjects []string
	trustPending      map[string]chan struct{}
	trustQueue        []string // undecided folders, in the order they asked
	trustAskDir       string   // the folder the current prompt is about
	trustAskOpen      bool
	trustManageOpen   bool
	// trustChecks counts sends whose project scripts were allowed and
	// trustPrompts the times a project had to be asked; tests use them as
	// seams for which scripts ran and how often a person was interrupted.
	trustChecks  atomic.Int64
	trustPrompts atomic.Int64
	// linkPrompt is the pending confirmation for one untrusted destination.
	linkPrompt linkPrompt
	// updateCheck allows the silent launch-time background check. An
	// explicit check still runs when this is off.
	updateCheck bool
	// updater is MyGo's signed updater. Tests replace it to offer an install
	// without a release or a writable app; nil uses mygo.Updater.
	updater updateSource
	// foundUpdate is the newer version the last check offered. The tray shows
	// it, and the notice's action installs it.
	foundUpdate *appUpdate
	// updateInstalling keeps a second Install click from starting a second
	// download over the first.
	updateInstalling bool
	// updateRun is the install the update dialog shows (update_dialog.go).
	updateRun updateRun
	// relaunchAfterQuit is set once an update is installed: the normal quit
	// lifecycle releases the system proxy first, then the app starts again.
	relaunchAfterQuit bool
	// resetAfterQuit is a confirmed factory reset: once that quit has saved
	// everything, the data root is marked and the relaunch moves it aside.
	resetAfterQuit bool
	// factoryResetOpen asks before a factory reset.
	factoryResetOpen bool
	// lastRunVersion is the last version this settings file saw at startup;
	// empty on a first install. It decides whether to post a what's-new
	// notice, and is saved with the rest of settings after the post.
	lastRunVersion string
	// settingsReadable says settings.json parsed at startup, so recording
	// the version cannot replace a file we could not read.
	settingsReadable bool
	// manualCheckInFlight keeps a second Check for updates click from starting
	// another release lookup while the first one is still running.
	manualCheckInFlight atomic.Bool
	// attention plays the accessibility signals for pauses, prompts and
	// finished runs; its mode is the saved "Attention signals" setting.
	attention *attentionService
	// mcpConsents are local approvals for stdio commands, keyed by a hash of
	// the document and its expanded command shape. They never enter a
	// collection file.
	mcpConsentsPath    string
	mcpConsentsKeyPath string
	mcpConsentsKey     []byte
	mcpConsents        map[string]mcpConsentApproval
	mcpConsent         mcpConsentState
	// mcpClosing holds sessions from closed tabs or replaced protocol
	// documents until their bounded background close finishes. Quit waits for
	// them as well as for the documents that are still open.
	mcpClosingMu     sync.Mutex
	mcpClosing       map[*mcpSession]struct{}
	saved            settings
	columnsDirty     bool // the app changed the table's layout itself
	builds           int  // model ticks, which tests count to see a change
	lastSave         time.Time
	settingsSaver    *async.RunOnceScheduler
	settingsOnce     sync.Once
	settingsClock    async.Clock // tests inject a fake clock here
	clock            async.Clock // injectable clock for the app's timers; nil means real time
	columns          ui.TableLayout
	proxyPort        int
	proxyPortInput   string
	proxyPortProblem string
	// systemProxyBypass is written when the system proxy is enabled. Set is
	// false when the OS list should be kept instead. systemProxyOn is the
	// user's intent across launches: a quit releases the OS proxy but leaves
	// this on, and the next launch takes it over once capture listens.
	systemProxyBypass     []string
	systemProxyBypassSet  bool
	systemProxyBypassText string
	systemProxyOn         bool
	// certificates are the client certificates and extra roots shared by
	// sends and captured upstream TLS; certificateUI is the Settings draft.
	certificates  certs.Settings
	certificateUI certificateEditor
	certProblem   string
	// SOCKS5 is configured for the next launch, like the HTTP port. The
	// draft fields are what the settings page edits; the persisted fields
	// are what currentSettings writes and the launch snapshot compares.
	socksOn        bool
	socksPort      int
	socksAuth      bool
	socksUsername  string
	socksPassword  string
	socksProblem   string
	socksOnDraft   bool
	socksPortInput string
	socksAuthDraft bool
	socksUserDraft string
	socksPassDraft string
	launchSOCKS    socksEntry
	// reverses are the saved reverse proxy entries; reverseDraft is the
	// add or edit dialog.
	reverses       []reverseProxySetting
	reverseDraft   reverseProxyDraft
	reverseProblem string

	// ignore keeps noise out of the table without stopping it at the proxy.
	ignorePath string
	ignoreText string
	ignoreOpen bool

	// profiles are the Host profiles: hosts the proxy dials elsewhere, so a
	// device's traffic reaches another machine as if the name pointed there.
	profiles hostsState

	// dnsRule is the dialog a flow opens to map its host: the app that sent
	// it is known there, so nobody has to spell an app's name.
	dnsRuleOpen    bool
	dnsRuleHost    string
	dnsRuleAddr    string
	dnsRuleScope   string
	dnsRuleApps    []string
	dnsRuleProfile string

	// keyLogPath is the file the TLS secrets go to, which Wireshark reads.
	keyLogPath  string
	keyLogOpen  bool
	keyLogInput string

	// projectDir is the project folder whose .vscroxy directory holds the
	// shared files, and projectInput is its Settings field. The watch polls
	// that folder; projectPending says a change waits on unsaved edits.
	projectDir       string
	projectInput     string
	projectWatchStop chan struct{}
	projectPending   atomic.Bool
	// git is Tools → Git: the project folder's working tree, the file whose
	// diff shows and the commit draft.
	git gitPanel

	// Connection overlays belong to the inspected request, not the list.
	connOpen bool

	// customColumns are the columns the user added to the table,
	// hiddenColumns the default ones they took out and shownColumns the
	// optional ones they put in; the filter fields narrow what it shows
	// beyond the search box.
	customColumns []customColumn
	columnRead    columnReader
	hiddenColumns []string
	shownColumns  []string
	filterStatus  string
	filterHeader  string
	filterBody    string
	filterTriage  captureTriage
	// textExprs holds the compiled text conditions of the filters, by field and text.
	textExprs    *linkedmap.LRUCache[string, textExpr]
	filterAny    bool
	activity     activityRange
	activityRows []int // matching rows before the time brush, for its full context
	// activityCounts caches the strip's buckets until the rows, its end or
	// the brush change.
	activityCounts activityCache
	views          captureViews
	// restoreLastSession is the live "Restore last session" setting. Its
	// saved pointer is nil when the setting was never written, which means on.
	restoreLastSession bool
	// lastSessionRestore tracks the lazy read of the saved capture. The
	// worker owns file and err until done closes; the UI applies them once.
	lastSessionRestore *lastSessionRestore
	// pendingInspector waits for saved capture loads before deciding whether
	// the inspector's exchange survived the restart.
	pendingInspector *lastSessionState
	columnOpen       bool
	columnDraft      customColumn

	// mark edits the note one or more flows are marked with; the color and
	// strikethrough are one-step menu actions.
	markOpen bool
	markIDs  []annotationTarget
	markNote string
	// shortcutsOpen shows the registry's keybindings, grouped by category.
	shortcutsOpen bool

	// ignoreApps does the same by app, for a browser's background traffic.
	ignoreAppsPath string
	ignoreAppsText string
	ignoreAppsOpen bool

	// allow narrows the table to listed hosts and apps while allowOn,
	// without stopping the rest at the proxy.
	allowOn                  bool
	allowPath, allowAppsPath string
	allowText, allowAppsText string
	allowOpen, allowAppsOpen bool

	// historyLimit and historySizeMB (MB) bound the retained send history;
	// zero uses the defaults. flowLimit, memoryLimit (MB) and diskLimit (GB)
	// bound what the table
	// keeps, zero for the defaults.
	flowLimit, memoryLimit, diskLimit int
	// retentionNoticed keeps the first trim notice to one per run.
	retentionNoticed            bool
	historyLimit, historySizeMB int

	// requests are the saved requests, the Compose direction's kept half,
	// and history what Compose sent.
	requests        []savedRequest
	library         libraryState
	requestsProblem string
	// responseRefs holds the latest response of each request in this session,
	// for {{response "..."}} expansion. It is never written to disk.
	responseRefs *request.Responses
	// folders are the collections' and folders' own settings, by path.
	folders     []request.Folder
	folderUI    folderEditor
	deleting    deletion
	code        codeDialog
	vault       vaultState
	experiments experimentWorkbench
	socket      websocketWorkbench
	sse         sseWorkbench
	sessions    sessionWorkspace

	// The active document is embedded so the editor's fields always belong
	// to that tab. Workers return results to their originating document.
	*requestDocument
	documents      []*requestDocument
	closingWorkers []<-chan struct{}
	nextDocument   int
	// composeStartBase is the value New request makes before any edit. It
	// is built once, not on every frame an empty draft is open.
	composeStartBase savedRequest
	composeStartOnce sync.Once
	// tabs is the strip's model: the open tabs, their order, the active one,
	// preview and pinned state, MRU and the reopen order. The fields around
	// it follow the active tab rather than holding a second copy of it.
	tabs     *tabState
	tabsPath string // where the open tabs are kept across launches
	// tabDocuments maps an open request tab to its document. closedDocs keeps
	// the document copies the model's descriptor-only reopen stack does not.
	tabDocuments map[tabID]*requestDocument
	closedDocs   map[tabID]closedDocument
	// markers is the VS Code-style MarkerService behind the Problems panel.
	markers  *markers.Service
	problems problemsState
	// bottom is the window's one bottom panel: Problems and Console are its
	// tabs, and closing it closes them both. The chosen tab is memory only.
	bottom bottomPanelState
	// mruPending is the quick switch's current pick, held until Ctrl is
	// released or something else happens; repeated Ctrl+Tabs then walk the
	// same order instead of reordering it on every Tab.
	mruPending      bool
	closingDocument *requestDocument
	closingQueue    []*requestDocument
	closingReturnTo *requestDocument
	// quitAfterDocuments is set while Quit runs the dirty-document prompts;
	// answering them then starts the shutdown, and cancelling restores the
	// document that was active before the prompts.
	quitAfterDocuments bool
	quitReturnTo       *requestDocument
	requestResults     []requestResult
	importReport       importReport
	// urlPaste is a cURL command pasted into the URL field, applied on the
	// next build; urlPasteUndo is the accepted action, restored on the build
	// after it. urlPasteSelection is the input's selection at paste time.
	urlPaste          *urlPasteEdit
	urlPasteUndo      *urlPasteEdit
	urlPasteSelection [2]int
	urlHistory        inputHistory
	// tokens are the OAuth 2.0 access tokens, kept sealed by oauthTokens.
	tokens            request.Tokens
	oauthTokens       oauthTokenStore
	oauth             oauthState
	runner            collectionRunner
	loadRunner        collectionLoadRunner
	mocks             map[string]*collectionMock // running collection mock servers, by path
	cookies           *cookieStore
	cookiesPath       string
	cookiePersistence bool
	// localControl is the saved choice to run the local automation endpoint;
	// controlPath is its discovery file in the data root. controlLastUsed is
	// the last authenticated command, in memory only.
	localControl    bool
	controlPath     string
	controlLastUsed time.Time
	// agents is the AI agents page's snippet choices; they shape one
	// generated snippet and are never persisted.
	agents   agentsPanel
	cookieUI cookieManager
	exportUI exportReview

	// envs are the variables a request uses as {{name}}, one set in use.
	envsPath    string
	envsProblem string
	// varsFocus names the variable row the Variables dialog should focus
	// after the sidebar added it.
	varsFocus string
	envs      []environment
	activeEnv string
	// envSelectOpen is shared by the tab bar's picker and the ⌥E command.
	envSelectOpen  bool
	globals        map[string]string
	globalsCurrent map[string]string
	envLook        envQuickLook
	// openAtLogin is the OS's login-item state, read when Settings opens.
	// It is never written to settings.json.
	openAtLogin bool
	// cliTool is the command-line tool's installed link, and pendingCLI the
	// administrator task's result waiting for the UI thread.
	cliTool    cliInstallState
	pendingCLI *cliInstallOutcome
	// folderCurrent holds collection and folder Current values by path and
	// name; their Initial values live in the library. folderCredentials marks
	// the ones that came from a credential slot.
	folderCurrent     map[string]map[string]string
	folderCredentials map[string]map[string]bool
	varsGlobals       bool // the Variables dialog edits the globals
	varsOpen          bool
	varsName          string
	varsChoice        string
	varsRows          []variableRow
	varsProblem       string
	varsDeleteOpen    bool
	varsDeleteName    string
	varsComplete      variableCompletion
	completionState   *ui.Signal[variableCompletion]
	variableHandles   map[*string]*variableInput

	breakOn   bool
	bp        *capture.Breakpoint
	bpOpen    bool
	bpMethod  string
	bpURL     string
	bpStatus  string
	bpBody    string
	bpHeaders string
	bpAbort   string
	// bpReplaceFile is a file whose exact bytes replace the body at the next
	// continue. bpBodySeen notices later text edits so they win instead.
	bpReplaceFile string
	bpReplaceSize int64
	bpBodySeen    string
	// The templates saved at breakpoints; bpTemplate names the one applied
	// at this pause, bpSaving shows the name field, bpNote what went wrong.
	bpTemplatesPath string
	bpTemplates     []bpTemplate
	bpTemplate      string
	bpSaving        bool
	bpName          string
	bpNote          string
	// bpQuery and bpForm are the query and a form body as rows, the form
	// shown as rows when bpFormRows. bpRawMode shows the message as text in
	// bpRaw; bpRawNote says why that text does not read yet.
	bpQuery    []request.Field
	bpForm     []request.Field
	bpFormRows bool
	bpRawMode  bool
	bpRaw      string
	bpRawNote  string
	// bpWait is the label the wait select shows; breakWaitSeconds is how long
	// an unanswered pause lasts, zero for the default.
	bpWait           string
	breakWaitSeconds int

	// mu guards what the capture goroutine hands to the view: the flows not
	// yet drained, and a startup error.
	mu            sync.Mutex
	pending       []capture.Flow
	pendingFrames []capture.FrameEvent
	bps           []capture.Breakpoint
	err           error
	notices       []notice
	// noticeUI is the notification center's in-memory state, guarded by mu.
	noticeUI      noticeCenter
	message       string // the last notice as one line
	replayResults []replayResult
}

type replayResult struct {
	source flow
	reply  capture.Flow
}

type domain struct {
	name string
	n    int
}

func newApp() *app {
	a := &app{
		responseRefs:  &request.Responses{},
		filter:        "all",
		sidebarChoice: "all",
		icons:         make(map[string]ui.ImageSource),
		sidebarWidth:  220,
		// The first frame is laid out before the window has a width; a
		// usual one starts the width-keyed panes at their shapes rather
		// than remaking them from zero.
		windowWidth:    1280,
		tablePercent:   44,
		rightSidebar:   rightSidebarState{width: 280},
		collectionOpen: make(map[string]*ui.Signal[bool]),
		chosen:         ui.NewSet[int](),
		sslList:        ui.NewSignal(0),
		// The body panes' scrolls exist before the first exchange shows.
		headerScroll: [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()},
		jsonScroll:   [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()},
		hexScroll:    [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()},
		base64Scroll: [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()},
		// A flow is numbered when it starts and arrives when it ends, so
		// arrival order puts 6 above 5. The number is the start order: the
		// table reads by it, and the # column says so with its arrow.
		sort:               ui.SortOrder{Column: "id"},
		detailFor:          -1,
		frames:             make(map[int][]frame),
		throttle:           capture.Presets[0],
		autoSelect:         true,
		updateCheck:        true,
		restoreLastSession: true,
		trayAnimation:      true,
		workbench:          desktopWorkbench{layout: "right"},
		startup:            newStartupRunner(),
	}
	a.attention = newAttentionService(a, liveAttentionChannels{win: func() *mygo.Window { return a.win }})
	// The engine reads SSLKEYLOGFILE on its first handshake, so a key log the
	// settings ask for has to be in the environment before it starts.
	if root, err := datadir.Root(); err == nil {
		a.dataDir = root
		a.settingsPath = filepath.Join(root, "settings.json")
		a.androidProxyPath = filepath.Join(root, "android-proxy.json")
		a.backupDir = filepath.Join(root, "backups")
		// A first launch. The log opened before this already made the
		// directory, so the settings file is what tells the two apart.
		a.firstRun = firstLaunch(a.settingsPath)
		if a.firstRun {
			a.guide = true
		}
		a.caPath = capture.CACertPath(root)
		a.rulesPath = filepath.Join(root, "rules.json")
		a.network.path = filepath.Join(root, "network-presets.json")
		a.bpTemplatesPath = filepath.Join(root, "breakpoint-templates.json")
		a.sslPath = filepath.Join(root, "ssl.json")
		a.library.root = filepath.Join(root, "collections")
		a.library.backupDir = a.backupDir
		a.ignorePath = filepath.Join(root, "ignore.txt")
		a.ignoreAppsPath = filepath.Join(root, "ignore-apps.txt")
		a.allowPath = filepath.Join(root, "allow.txt")
		a.allowAppsPath = filepath.Join(root, "allow-apps.txt")
		a.profiles.dir = filepath.Join(root, "tools", "hosts")
		a.scripts.dir = filepath.Join(root, "tools", "scripts")
		a.addons.dir, a.addons.addon = filepath.Join(root, "tools", "addons"), true
		a.envsPath = filepath.Join(root, "env.json")
		a.cookiesPath = filepath.Join(root, "cookies.json")
		a.mcpConsentsPath = filepath.Join(root, "mcp-consents.json")
		a.mcpConsentsKeyPath = filepath.Join(root, "mcp-consents.key")
		a.mcpConsentsKey, _ = loadOrCreateMCPConsentKey(a.mcpConsentsKeyPath)
		if len(a.mcpConsentsKey) != mcpConsentKeySize {
			a.mcpConsentsKey = newMCPConsentKey()
		}
		a.mcpConsents, _ = loadMCPConsents(a.mcpConsentsPath)
		a.vault.path = filepath.Join(root, "vault.json")
		a.controlPath = filepath.Join(root, "control.json")
		a.vault.keyPath = filepath.Join(root, "vault.key")
		a.oauthTokens.path = filepath.Join(root, "oauth-tokens.json")
		a.tokens.SetSave(a.saveOAuthTokens)
		if saved, err := loadSettings(a.settingsPath); err != nil {
			a.errText = err.Error()
		} else {
			a.saved, a.proxyPort, a.vault.scripts = saved, saved.ProxyPort, saved.VaultScripts
			a.settingsReadable = true
			a.restoreLastSession = saved.RestoreLastSession == nil || *saved.RestoreLastSession
			a.trayAnimation = saved.TrayAnimation == nil || *saved.TrayAnimation
			a.logLevel = saved.LogLevel
			a.urlHistory.load(saved.URLHistory)
			a.filterHistory.load(saved.FilterHistory)
			a.customMethods = normalizeCustomMethods(saved.CustomMethods)
			a.trustedLinkHosts = slices.Clone(saved.TrustedLinkHosts)
			a.trustedProjects, a.untrustedProjects = normalizeTrustPaths(saved.TrustedProjects), normalizeTrustPaths(saved.UntrustedProjects)
			a.attention.setMode(saved.AttentionSignals)
			a.updateCheck = !saved.DisableUpdateCheck
			a.lastRunVersion = saved.LastRunVersion
			a.dismissedNotices = slices.Clone(saved.DismissedNotices)
			a.language = saved.Language
			a.certificates = saved.Certificates.Normalize()
			a.saved.Certificates = a.certificates
			a.upstreamCfg = saved.Upstream.Normalize()
			a.saved.Upstream = a.upstreamCfg
			a.systemProxyBypass = slices.Clone(saved.SystemProxyBypass)
			a.systemProxyBypassSet = saved.SystemProxyBypassSet
			a.systemProxyBypassText = strings.Join(a.systemProxyBypass, "\n")
			a.systemProxyOn = saved.SystemProxyOn
			a.cookiePersistence = saved.CookiePersistence
			a.localControl = saved.LocalControl
			a.launchPort = saved.ProxyPort
			a.socksOn, a.socksPort, a.socksAuth = saved.SOCKSOn, saved.SOCKSPort, saved.SOCKSAuth
			a.socksUsername, a.socksPassword = saved.SOCKSUsername, saved.SOCKSPassword
			a.breakWaitSeconds = saved.BreakWait
			a.resetSOCKSDrafts()
			a.launchSOCKS = a.socksEntry()
			a.reverses = slices.Clone(saved.ReverseProxies)
			a.allowOn = saved.AllowList
			a.flowLimit, a.memoryLimit, a.diskLimit = saved.FlowLimit, saved.MemoryLimit, saved.DiskLimit
			a.historyLimit, a.historySizeMB = saved.HistoryLimit, saved.HistorySizeMB
			a.guide = a.guide || saved.Guide
			if saved.ProjectDir != "" {
				a.projectDir, a.projectInput = saved.ProjectDir, saved.ProjectDir
				a.library.root = filepath.Join(saved.ProjectDir, brand.DataDirName, "collections")
			}
			if saved.ProxyPort != 0 {
				a.proxyPortInput = strconv.Itoa(saved.ProxyPort)
			}
			if saved.KeyLogPath != "" {
				_ = os.Setenv("SSLKEYLOGFILE", saved.KeyLogPath)
				a.keyLogPath = saved.KeyLogPath
			}
		}
		markStartup(markSettingsLoaded)
	}
	if a.settingsPath != "" {
		var problems []string
		// Sealed passphrases must be available before validation: a saved
		// PKCS#12 certificate cannot be checked with an empty password.
		if secrets, err := certs.SecretStoreFor(a.settingsPath).Load(); err != nil {
			problems = append(problems, err.Error())
			a.certificates.SecretsProblem = err.Error()
		} else {
			a.certificates.Secrets = secrets
		}
		if err := a.certificates.Validate(); err != nil {
			problems = append(problems, err.Error())
		}
		if len(problems) > 0 {
			a.certProblem = strings.Join(problems, "; ")
		}
		if secrets, err := upstream.SecretStoreFor(a.settingsPath).Load(); err != nil {
			a.upstreamProblem = err.Error()
		} else {
			a.upstreamSecrets = secrets
		}
		markStartup(markSecretsLoaded)
	}
	addr, err := a.saved.proxyAddr()
	var srv *capture.Server
	if err == nil {
		// The CA directory is the parent of the public certificate the rest
		// of the app trusts and serves to clients.
		caDir := ""
		if a.caPath != "" {
			caDir = filepath.Dir(a.caPath)
		}
		srv, err = capture.New(addr, caDir)
	}
	if err != nil {
		// Keep local assets usable, but never present examples as captured data.
		a.errText = err.Error()
	} else {
		a.srv = srv
		srv.SetCertificates(a.certificates)
		if err := a.applySigningCA(); err != nil {
			a.certProblem = err.Error()
		}
		srv.SetBreakWait(a.breakWait())
		a.upstreamPending = make(chan upstreamLoadResult, 1)
		if a.upstreamCfg.Enabled() {
			// A PAC URL may be slow or unreachable. Requests fail closed while
			// it loads, and the result reaches the UI through the next change.
			a.upstreamProblem = locales.UpstreamConfigurationIsLoading()
			a.upstreamLoading = true
			placeholder := srv.SetUpstreamUnavailable(a.upstreamCfg, errors.New("upstream configuration is loading"))
			cfg, secrets := a.upstreamCfg.Clone(), maps.Clone(a.upstreamSecrets)
			epoch := a.upstreamEpoch.Load()
			go guarded(func() {
				applied, err := srv.SetUpstreamConfigFailClosed(placeholder, cfg, secrets)
				a.upstreamPending <- upstreamLoadResult{epoch: epoch, applied: applied, err: err, settings: cfg, secrets: secrets}
				a.workerReady(upstreamReady)
			})
		} else if err := srv.SetUpstreamConfig(a.upstreamCfg, a.upstreamSecrets); err != nil {
			a.upstreamProblem = err.Error()
		} else {
			a.upstream = a.upstreamCfg.Summary()
		}
		if cfg, err := a.socksConfig(); err != nil {
			a.socksProblem = err.Error()
		} else if err := srv.SetSOCKS(cfg); err != nil {
			a.socksProblem = err.Error()
		}
		if err := srv.SetReverseProxies(a.reverseConfigs()); err != nil {
			a.reverseProblem = err.Error()
		}
		a.reloadConfig()
	}
	markStartup(markCaptureServerReady)
	a.loadRequestAssets()
	a.seedPlaygroundOnFirstLaunch()
	// The Playground's server starts with the rest of the after-first-frame
	// work: the window is up, and tests that build an app without a native
	// main loop do not leave a listener behind.
	a.startup.register(startupAfterFirstFrame, startupStep{id: "playground.startServer", run: a.startPlaygroundForLoadedLibrary})
	markStartup(markRequestAssetsLoaded)
	a.loadCookies()
	markStartup(markCookiesLoaded)
	if a.settingsPath != "" {
		saved := a.saved
		a.appearance = saved.Appearance
		a.zoom = saved.Zoom
		a.restorePanelLayout(saved)
		if saved.SidebarWidth > 0 {
			a.sidebarWidth = saved.SidebarWidth
		}
		if saved.TablePercent > 0 {
			a.tablePercent = saved.TablePercent
		}
		a.workbench.layout = inspectorLayout(saved.InspectorLayout)
		a.workbench.captureSplit, a.workbench.captureFocus = saved.CaptureSplit, saved.CaptureFocus
		a.workbench.captureGroups = slices.Clone(saved.CaptureGroups)
		a.workbench.sidebarHidden = saved.SidebarHidden
		a.rightSidebar.open = saved.RightSidebar
		if saved.RightSidebarWidth > 0 {
			a.rightSidebar.width = clampRightSidebar(saved.RightSidebarWidth)
		}
		a.showJSONPath = saved.ShowJSONPath
		a.regions, a.shutRegions = nil, slices.Clone(saved.SidebarClosed)
		a.favoriteDomains = slices.Clone(saved.FavoriteDomains)
		a.paneHeights, a.savedHeights = nil, maps.Clone(saved.SidebarPaneHeights)
		if saved.SideTablePercent > 0 {
			a.workbench.sidePercent = saved.SideTablePercent
		}
		if saved.DiffSplit > 0 {
			a.diffSplit = saved.DiffSplit
		}
		a.setColumns(saved.Columns.layout())
		a.customColumns, a.hiddenColumns = slices.Clone(saved.CustomColumns), saved.HiddenColumns
		a.shownColumns = slices.Clone(saved.ShownColumns)
	}
	a.placeProjectFiles()
	a.loadSavedAPIs()
	if a.dataDir != "" {
		a.tabsPath = filepath.Join(a.dataDir, tabsFile)
		a.restoreTabs()
	}
	a.recount()
	a.applyFilter()
	if a.dataDir != "" {
		a.views.init(a, filepath.Join(a.dataDir, "views.json"))
		if a.views.groups[0] == 0 {
			a.views.groups[0] = a.views.views[0].id
		}
		if a.workbench.captureSplit {
			a.views.restoreWorkbench(a, a.workbench.captureGroups, a.workbench.captureFocus)
		}
		a.protobuf.init(filepath.Join(a.dataDir, "protobuf.pb"))
		a.protoTypesPath = filepath.Join(a.dataDir, "protobuf-types.json")
		a.loadProtoTypeRules()
		a.queriesPath = queryPath(a.dataDir)
		a.loadQueries()
		a.loadExperiments(filepath.Join(a.dataDir, "experiments.json"))
		a.loadRunReports(filepath.Join(a.dataDir, "run-reports.json"))
		markStartup(markExperimentsLoaded)
		if err := a.sessions.load(filepath.Join(a.dataDir, "sessions")); err != nil {
			a.sessions.problem = err.Error()
			a.fail(locales.Sessions(), err)
		}
		a.prepareLastSessionRestore()
		markStartup(markSessionsLoaded)
	}
	a.loadAndroidProxyRecords()
	// Whether this system trusts the CA decides whether HTTPS reads as
	// traffic or as tunnels: the capture screen's banner says so, so the
	// check starts with the app rather than with the first tunnel clicked.
	a.checkCertificate(false)
	go guarded(func() { cleanupClientDirs() })
	a.lifecycle = &lifecycle.Lifecycle{}
	a.startupLifetime = lifecycle.NewDisposableStore()
	a.initProblems()
	a.startupLifetime.Add(a.problems.subscription)
	a.startupLifetime.Add(lifecycle.ToDisposable(a.markers.Dispose))
	a.sessionStore = newCaptureSessionStore(a)
	markStartup(markAppConstructed)
	return a
}

// A failed read protects that asset until the user repairs or moves the file
// aside and explicitly retries. A missing file is a valid empty asset.
func (a *app) loadRequestAssets() {
	a.loadRequestLibrary()
	a.refreshDocuments()
	a.loadEnvsState()
}

// loadEnvsState reads the environments and variables in use from their files.
func (a *app) loadEnvsState() {
	if f, err := a.loadEnvFile(); err != nil {
		a.envsProblem = locales.VariablesProblem(a.envsPath, fmt.Sprint(err))
	} else {
		a.envs, a.activeEnv, a.globals, a.globalsCurrent, a.folderCurrent, a.folderCredentials, a.envsProblem = f.Envs, f.Active, f.Globals, f.GlobalsCurrent, f.FolderCurrent, f.FolderCredentials, ""
	}
}

// startCapture listens and hands captured flows to the view.
// reloadConfig reads the rules and the script and hands them to the proxy.
// It runs on the main thread, from startup or the Reload button.
func (a *app) reloadConfig() {
	unreadable := func(path string, err error) {
		a.fail(locales.FileNotRead(path), err)
	}
	if a.network.path != "" {
		a.loadNetworkPresets()
	}
	if a.srv != nil {
		a.loadHosts()
	}
	if a.ignoreAppsPath != "" && a.srv != nil {
		apps, err := a.readList(a.ignoreAppsPath)
		if err != nil {
			unreadable(a.ignoreAppsPath, err)
		} else {
			a.srv.SetIgnoreApps(apps)
			a.ignoreAppsText = strings.Join(apps, "\n")
		}
	}
	if a.ignorePath != "" && a.srv != nil {
		patterns, err := a.readList(a.ignorePath)
		if err != nil {
			unreadable(a.ignorePath, err)
		} else {
			a.srv.SetIgnore(patterns)
			a.ignoreText = strings.Join(patterns, "\n")
		}
	}
	if a.srv != nil {
		for _, l := range []struct {
			path string
			text *string
		}{{a.allowPath, &a.allowText}, {a.allowAppsPath, &a.allowAppsText}} {
			if l.path == "" {
				continue
			}
			if lines, err := a.readList(l.path); err != nil {
				unreadable(l.path, err)
			} else {
				*l.text = strings.Join(lines, "\n")
			}
		}
		a.applyAllow()
	}
	if a.sslPath != "" && a.srv != nil {
		cfg, err := a.readSSL()
		if err != nil {
			unreadable(a.sslPath, err)
		} else {
			a.srv.SetSSL(cfg)
			a.sslAll = cfg.All
			a.sslHosts = strings.Join(cfg.Hosts, "\n")
			a.sslExclude = strings.Join(cfg.Exclude, "\n")
			a.sslUntrusted = strings.Join(cfg.AllowUntrusted, "\n")
			a.sslApps = slices.Clone(cfg.Apps)
		}
	}
	if a.rulesPath != "" {
		rules, err := a.readRules()
		if err != nil {
			unreadable(a.rulesPath, err)
		} else {
			a.rules = rules
			if a.srv != nil {
				a.srv.SetRules(rules)
			}
		}
	}
	if a.bpTemplatesPath != "" {
		if list, err := a.readBreakTemplates(); err != nil {
			unreadable(a.bpTemplatesPath, err)
		} else {
			a.bpTemplates = list
		}
	}
	a.loadScripts()
}

// changeSignal returns the test signal, or nil before a test installs one.
func (a *app) changeSignal() chan struct{} {
	if s := a.changed.Load(); s != nil {
		return s.ch
	}
	return nil
}

// invalidate asks for a frame, so what a goroutine changed shows.
func (a *app) invalidate() {
	// Queue the UI work before waking a Tester that will drain it in Frame.
	if c := a.uiContext.Load(); c != nil && a.tickPosted.CompareAndSwap(false, true) {
		c.Post(func() {
			a.tickPosted.Store(false)
			changed()
		})
	}
	a.wakeTester()
}

func (a *app) wakeTester() {
	if changed := a.changeSignal(); changed != nil {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
}

// syncNativeAppearance makes the desktop's own chrome follow the app's
// Light, Dark or System choice: native title bars, menus and sheets.
func (a *app) syncNativeAppearance() {
	if a.win == nil {
		return // the native theme waits for the first window
	}
	switch a.appearance {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// clamp shortens a label where its full text is available separately.
func clamp(msg string, max int) string {
	r := []rune(msg)
	if len(r) <= max {
		return msg
	}
	return string(r[:max-1]) + "…"
}

func (a *app) revealCA() {
	if a.caPath == "" {
		a.warn(locales.CertificateNoPathKnown())
		return
	}
	path := a.caPath
	go guarded(func() {
		if err := system.RevealCA(path); err != nil {
			a.fail(locales.RevealCertificate(), err)
		}
	})
}

// replayFlow sends the flow's request again through the proxy, so the result
// is captured like any other exchange. The scheduler records the inspectable
// result for a one-request, one-repeat send; larger batches keep their own
// summary instead of a toast per send.
func (a *app) replayFlow(ctx context.Context, f flow, record bool) (capture.Flow, error) {
	if a.srv == nil || !a.srv.Running() || f.url == "" {
		return capture.Flow{}, fmt.Errorf("capture proxy is not available")
	}
	reply, err := a.srv.Replay(ctx, capture.Flow{
		ID:              f.id,
		Method:          f.method,
		Scheme:          f.scheme,
		Host:            f.host,
		Path:            f.path,
		URL:             f.url,
		RequestHeader:   f.reqHeader,
		RequestBody:     f.reqBody,
		RequestBodyFile: f.reqFile,
		Conn:            capture.ConnInfo{Proto: f.conn.proto},
	})
	if err != nil {
		return capture.Flow{}, err
	}
	if record {
		a.mu.Lock()
		a.replayResults = append(a.replayResults, replayResult{source: f, reply: reply})
		a.mu.Unlock()
	}
	a.invalidate()
	return reply, nil
}

// stopCapture closes the listener and releases the system proxy if this
// session set it. Start brings the same server back; the collectors keep
// reading its channels across the switch.
func (a *app) stopCapture() {
	if a.srv == nil || !a.srv.Running() {
		return
	}
	if a.systemProxy.owned() {
		if err := a.systemProxy.change(false, "", a.writeSystemProxy); err != nil {
			a.fail(locales.StopCapture(), err)
			return
		}
	}
	if err := a.srv.Stop(); err != nil {
		a.fail(locales.StopCapture(), err)
		return
	}
	applog.For("capture").Debug("capture stopped")
	a.setRecordingPaused(false)
	a.newRows = 0
	a.invalidate()
}

func (a *app) startCapture() {
	if a.srv == nil {
		return
	}
	if err := a.srv.Start(); err != nil {
		a.mu.Lock()
		a.err = err
		a.mu.Unlock()
		a.invalidate()
		return
	}
	a.captureReadyOnce.Do(func() { markStartup(markCaptureReady) })
	applog.For("capture").Debug("capture started")
	// The tray lists the address the listener really took, and the system
	// proxy the user left on points at that address, a fallback port included.
	a.onMain(func() {
		a.syncTray(true)
		a.resumeSystemProxy()
	})
	if err := a.srv.SOCKSError(); err != nil {
		a.warn(locales.SocksNotListening(err.Error()))
	}
	for _, st := range a.srv.ReverseProxyStatus() {
		if st.Error != "" {
			a.warn(locales.ReverseProxyError(st.Error))
		}
	}
	a.invalidate()
	if a.collecting {
		// Stop closed the socket; the collectors are still reading the
		// server's channels and will see the restarted listener's flows.
		return
	}
	a.collecting = true
	go guarded(func() { a.collectBreakpoints() })
	go guarded(func() { a.collectFrames() })
	done := make(chan struct{})
	defer close(done)
	rateDone := done
	go guarded(func() { a.tickActivity(rateDone) })
	for f := range a.srv.Flows() {
		a.lastFlow.Store(time.Now().Unix())
		a.mu.Lock()
		a.pending = append(a.pending, f)
		a.mu.Unlock()
		a.noteTrayTraffic()
		// The rows are the model: ask for the tick that shows them.
		a.invalidate()
	}
}

// collectFrames queues the WebSocket messages and SSE events.
func (a *app) collectFrames() {
	frames, state := a.srv.Frames(), a.srv.StateChanged()
	for {
		select {
		case ev, ok := <-frames:
			if !ok {
				return
			}
			a.mu.Lock()
			if len(a.pendingFrames) < 1024 {
				a.pendingFrames = append(a.pendingFrames, ev)
			} else {
				a.frameLost.Add(1)
			}
			a.mu.Unlock()
		case <-state:
			// A stream can end without sending another message.
		}
		a.invalidate()
	}
}

// collectBreakpoints queues the exchanges the proxy paused for the UI.
func (a *app) collectBreakpoints() {
	for bp := range a.srv.Breakpoints() {
		a.queueBreakpoint(bp)
	}
}

// queueBreakpoint is the arrival path for a paused exchange, also used by
// tests: queue it for the modal and ask for the user's attention if the
// window is not in front.
func (a *app) queueBreakpoint(bp capture.Breakpoint) {
	a.mu.Lock()
	a.bps = append(a.bps, bp)
	a.mu.Unlock()
	item := breakpointAttention(bp.Method, bp.URL)
	item.id = breakpointAttentionID(bp.ID)
	if a.attention != nil {
		a.attention.play(item)
	}
	if a.win != nil {
		// The window may be hidden and drawing nothing; the cat still
		// pounces. Its pose ends when this pause is answered or expires.
		a.win.Update(a.updateTrayAnimation)
		if done := bp.Done; done != nil {
			go guarded(func() {
				<-done
				// The pause is answered or expired: settle the dialog and
				// the cat even if no traffic moves the window.
				a.win.Update(func() {
					a.updateTrayAnimation()
					a.invalidate()
				})
			})
		}
	}
	a.invalidate()
}

// showBreakpoint puts a paused exchange in the editor. The queue's next
// breakpoint and a notification's exact target both come through here.
func (a *app) showBreakpoint(bp *capture.Breakpoint) {
	a.bp = bp
	a.bpOpen = true
	a.bpMethod, a.bpURL = bp.Method, bp.URL
	a.bpStatus = ""
	if bp.Status > 0 {
		a.bpStatus = strconv.Itoa(bp.Status)
	}
	a.bpBody = bp.Body
	a.bpHeaders = request.HeaderBlock(bp.Header)
	a.bpReplaceFile, a.bpReplaceSize, a.bpBodySeen = "", 0, a.bpBody
	a.bpAbort = "502 Bad Gateway"
	a.bpTemplate, a.bpSaving, a.bpNote = "", false, ""
	a.bpRawMode, a.bpRawNote = false, ""
	if a.bpWait == "" {
		a.bpWait = breakWaitLabel(a.waitSeconds())
	}
	a.splitTables()
	a.dialogs.arrive(dialogBreakpoint)
}

// resolveBreak answers the paused exchange and lets the proxy go on. drop
// closes the client's connection without an answer.
func (a *app) resolveBreak(abort, original, drop bool) {
	bp := a.bp
	if bp == nil {
		return
	}
	a.syncRaw()
	a.syncBreakpointBodyFile()
	if !abort && !original && !drop && a.breakpointError() != "" {
		return
	}
	if a.attention != nil {
		a.attention.clear(breakpointAttentionID(bp.ID))
	}
	if a.srv != nil {
		status := 0
		if bp.Phase == capture.PhaseResponse {
			status, _ = strconv.Atoi(strings.TrimSpace(a.bpStatus))
		}
		abortCode, _, _ := strings.Cut(a.bpAbort, " ")
		abortStatus, _ := strconv.Atoi(abortCode)
		body := a.composedBody()
		replacement := a.bpReplaceFile
		keepBody := replacement == "" && (bp.BodyReadOnly || body == bp.Body)
		resumed := a.srv.Resume(bp.ID, capture.Decision{
			Abort:       abort,
			AbortStatus: abortStatus,
			Original:    original,
			Drop:        drop,
			Method:      a.bpMethod,
			URL:         a.composedURL(),
			Status:      status,
			Body:        body,
			Header:      request.ParseHeaderBlock(a.bpHeaders),
			BodyFile:    replacement,
			KeepBody:    keepBody,
		})
		if !resumed {
			a.bp, a.bpOpen = nil, false
			a.updateTrayAnimation()
			a.inform(locales.BreakpointExpiredTheExchangeIs())
			return
		}
	}
	a.bp = nil
	a.bpOpen = false
	a.updateTrayAnimation()
	if drop {
		a.inform(locales.BreakpointDropped(bp.Method, bp.URL))
		return
	}
	if abort {
		if bp.Phase == capture.PhaseMessage {
			a.inform(locales.DroppedWebsocketMessageConnectionRemains())
			return
		}
		a.inform(locales.BreakpointAborted(bp.Method, bp.URL))
		return
	}
	if original {
		a.done(locales.BreakpointContinuedOriginal(bp.Method, bp.URL))
		return
	}
	a.done(locales.BreakpointContinued(bp.Method, bp.URL))
}

// Validate before parsing so a malformed line cannot silently delete a header.
func (a *app) breakpointError() string {
	if a.bp == nil {
		return ""
	}
	if a.bpRawMode && a.bpRawNote != "" {
		return a.bpRawNote
	}
	if a.bp.Phase == capture.PhaseMessage {
		if a.bp.BodyReadOnly {
			return ""
		}
		data := []byte(a.bpBody)
		if a.bp.MessageType == "binary" {
			var err error
			data, err = base64.StdEncoding.Strict().DecodeString(a.bpBody)
			if err != nil || base64.StdEncoding.EncodeToString(data) != a.bpBody {
				return locales.EnterCanonicalBase64()
			}
		} else if !utf8.Valid(data) {
			return locales.TextMessageUTF8()
		}
		if len(data) > capture.MaxBreakpointMessage {
			return locales.MessageEditLimit()
		}
		return ""
	}
	if a.bp.Phase == capture.PhaseResponse {
		n, err := strconv.Atoi(strings.TrimSpace(a.bpStatus))
		if err != nil || n < 200 || n > 599 {
			return locales.EnterFinalStatus()
		}
	} else {
		if !httpguts.ValidHeaderFieldName(a.bpMethod) {
			return locales.EnterValidHTTPMethod()
		}
		u, err := url.Parse(a.bpURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return locales.EnterAbsoluteHTTPURL()
		}
	}
	for i, line := range strings.Split(a.bpHeaders, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || !httpguts.ValidHeaderFieldName(strings.TrimSpace(key)) || !httpguts.ValidHeaderFieldValue(value) {
			return locales.HeaderLineInvalid(i + 1)
		}
	}
	return ""
}

// drain moves the flows the capture goroutine collected into the table.
func (a *app) drain() {
	a.drainSessionHistory()
	a.mu.Lock()
	pending := a.pending
	a.pending = nil
	results := a.requestResults
	a.requestResults = nil
	cli := a.pendingCLI
	a.pendingCLI = nil
	err := a.err
	a.mu.Unlock()
	a.finishCLIOutcome(cli)
	if len(pending) > 0 && a.toolsPage != "hosts" {
		a.invalidateTools() // for the rules' hit counts
	}
	for _, result := range results {
		d := result.document
		// A closed or superseded send no longer owns the response, the
		// environment writes or the pending download, even if already queued.
		if !d.composeWaiting || result.run != d.sentRun {
			continue
		}
		d.composeWaiting = false
		d.sendCancel, d.sendCancelling = nil, false
		d.sendOutcome = result.outcome
		d.sendFailure = newSendFailure(result.err, d.sent.URL)
		d.composeResult = result.summary
		d.composeTests = result.tests
		if len(d.composeTests) == 0 && d.responseTab == resViewTests {
			// The previous send's Checks page has nothing to show now.
			d.responseTab = resViewBody
		}
		a.applySendProblems(result)
		d.composeReplies = result.replies
		d.composeExchanges = result.exchanges
		d.console = result.console
		a.consoleSend(d, result)
		if result.grpc != nil {
			g := d.grpcState()
			g.session, g.unary = result.grpc, false
		}
		if result.outcome == "Cancelled" {
			d.responseTab = resViewBody
		} else if result.response == nil && result.err == nil && len(result.console) > 0 {
			// A send that failed explains itself in the response pane; its
			// Console is a click away, so output does not hide the failure.
			d.responseTab = resViewConsole
		}
		d.experimentID = 0
		if result.response != nil {
			first := d.response == nil
			d.response = result.response
			d.responseEditor = nil
			d.comparison.diffPart = "" // even an identical URL is a new send
			// The first response is what the reader came for; a divider they
			// set themselves stays where they put it.
			if first {
				d.responseArrived()
			}
		}
		if d.downloadAfterSend {
			// A failed or cancelled send keeps its explanation on screen and
			// opens no dialog; only a response that arrived is downloaded.
			d.downloadAfterSend = false
			if result.response != nil && result.response.Status != 0 && result.err == nil && result.outcome != "Cancelled" {
				a.saveResponseDownload(*result.response)
			}
		}
		if result.vars != nil && !maps.Equal(result.varsBefore, result.vars) {
			a.applyVars(result.environment, result.varsBefore, result.vars, result.writes...)
		}
		a.applyWrites(result.writes)
		if result.experiment != nil {
			for _, f := range a.flows {
				if f.live {
					result.experiment.keepWire(f)
				}
			}
			if err := a.experiments.log.retain(*result.experiment, a.experimentLimits()); err != nil {
				a.experiments.problem = locales.ExperimentNotRetained(err.Error())
			} else {
				d.experimentID = a.experiments.log.NextID
				a.experiments.persist()
			}
		}
		d.publishSend()
	}

	if err != nil {
		a.errText = err.Error()
		a.err = nil
	}
	a.mu.Lock()
	pendingFrames := a.pendingFrames
	a.pendingFrames = nil
	a.mu.Unlock()
	for _, ev := range pendingFrames {
		if !a.unrecorded[ev.FlowID] {
			a.addFrame(ev)
		}
	}
	if a.bp == nil {
		a.mu.Lock()
		var next *capture.Breakpoint
		for len(a.bps) > 0 {
			bp := a.bps[0]
			a.bps = a.bps[1:]
			select {
			case <-bp.Done:
				if a.attention != nil {
					a.attention.clear(breakpointAttentionID(bp.ID))
				}
				continue
			default:
			}
			next = &bp
			break
		}
		a.mu.Unlock()
		if next != nil {
			a.showBreakpoint(next)
		}
	}
	if a.recordingPaused {
		a.stopCollectionRecording(locales.CaptureWasPausedStartCollection())
	}
	if s := a.collectionRecording; s != nil && s.Active && a.srv.Dropped() != s.dropped {
		a.stopCollectionRecording(locales.CaptureDroppedTrafficReduceLoad())
	}
	if pending = a.record(pending); len(pending) == 0 {
		return
	}
	// New traffic is selected and scrolled to while Auto-select is on. A
	// draft being edited keeps the reader where they are: the arrivals are
	// counted on the footer instead of replacing the row under the cursor.
	editing := a.requestDocument != nil && a.requestDocument.dirty()
	paused := !a.autoSelect || editing
	// Code that replaced a.flows without recounting leaves the tally and the
	// rows stale: rebuild both rather than merge into them.
	stale := a.tallyStale()
	if stale {
		a.recount()
	}
	start := len(a.flows)
	for _, f := range pending {
		kind := f.Kind
		if kind == "http" {
			kind = ""
		}
		a.flows = append(a.flows, flow{
			id:          f.ID,
			debugKey:    uuid.New().String(),
			debugRun:    f.DebugRun,
			live:        true,
			replayOf:    f.ReplayOf,
			actions:     f.Actions,
			originals:   f.Originals,
			method:      f.Method,
			scheme:      f.Scheme,
			host:        f.Host,
			path:        f.Path,
			url:         f.URL,
			status:      f.Status,
			bytes:       f.Bytes,
			millis:      f.Millis,
			reqHeaders:  f.RequestHeaders,
			resHeaders:  f.ResponseHeaders,
			reqBody:     f.RequestBody,
			reqFile:     f.RequestBodyFile,
			reqSize:     f.RequestBodySize,
			reqWire:     f.RequestBodyWireSize,
			reqError:    f.RequestBodyError,
			resBody:     f.ResponseBody,
			resFile:     f.ResponseBodyFile,
			resSize:     f.ResponseBodySize,
			resBinary:   f.ResponseBodyBinary,
			resError:    f.ResponseBodyError,
			reqHeader:   f.RequestHeader,
			respHeader:  f.ResponseHeader,
			reqTrailer:  f.RequestTrailer,
			resTrailer:  f.ResponseTrailer,
			resProto:    f.ResponseProto,
			at:          f.At,
			kind:        kind,
			color:       f.Color,
			strike:      f.Strike,
			process:     f.Process,
			processPath: f.ProcessPath,
			dns:         f.DNSMapped,
			hostProfile: f.HostProfile,
			conn: conn{
				proto:      f.Conn.Proto,
				client:     f.Conn.Client,
				proxy:      f.Conn.Proxy,
				server:     f.Conn.Server,
				remote:     f.Conn.Remote,
				resolved:   f.Conn.Resolved,
				lookupMs:   f.Conn.LookupMs,
				tls:        f.Conn.TLS,
				cipher:     f.Conn.Cipher,
				certCN:     f.Conn.CertCN,
				issuer:     f.Conn.Issuer,
				certUntil:  f.Conn.CertUntil,
				flows:      f.Conn.Flows,
				reused:     f.Conn.Reused,
				dnsFresh:   f.Conn.DNSFresh,
				log:        f.Conn.Log,
				error:      f.Conn.Error,
				errorStage: f.Conn.ErrorStage,
			},
			wait:     f.Wait,
			download: f.Download,
			timing:   f.Timing,
		})
		a.noteDecryptedHTTPS(a.flows[len(a.flows)-1])
	}
	checkpoint := a.experiments.log
	wireChanged := false
	for _, f := range a.flows[len(a.flows)-len(pending):] {
		a.totalBytes += int64(f.bytes)
		if f.debugRun == "" {
			continue
		}
		for i := range checkpoint.Records {
			record := checkpoint.Records[i]
			if record.keepWire(f) {
				if !wireChanged {
					checkpoint.Records = slices.Clone(checkpoint.Records)
				}
				checkpoint.Records[i] = record
				wireChanged = true
			}
		}
	}
	if wireChanged {
		if _, err := encodeExperiments(checkpoint, a.experimentLimits()); err != nil {
			a.experiments.problem = locales.WireEvidenceNotRetained(err.Error())
		} else {
			a.experiments.log = checkpoint
			a.experiments.persist()
		}
	}
	for i := start; i < len(a.flows); i++ {
		a.count(&a.flows[i], 1)
	}
	a.recordCollection(a.flows[start:])
	end := len(a.flows)
	from, past := a.trimFlows()
	var arrived []int
	for i := max(start, past); i < end; i++ {
		arrived = append(arrived, i-from)
	}
	a.listCounts()
	if stale {
		a.applyFilter()
	} else {
		a.showArrivals(arrived)
	}
	switch {
	case len(pending) > 0 && a.autoSelect && !editing:
		a.selectNewest()
	case paused:
		a.newRows += len(pending)
	default:
		a.newRows = 0
	}
	if a.srv != nil {
		a.dropped = a.srv.Dropped()
		a.scriptErrs = a.srv.ScriptErrors()
	}
}

// applyFilter rebuilds the visible rows from the search text and the sidebar
// choice, and keeps the choice on a row that still shows. A second capture
// group reads the same stores, so it gets its own pass with its own conditions.
func (a *app) applyFilter() {
	a.applyFilterRows()
	a.views.refreshGroups(a)
}

// applyFilterRows is the pass over the rows with the app's current mirrored
// fields. It never asks other groups to refresh, so a group can borrow the
// fields for one pass without looping.
func (a *app) applyFilterRows() {
	a.rowOrderVersion++
	a.columnRead.dirty = true
	if a.tallyStale() {
		a.recount()
	}
	match := a.captureSearch()
	a.visible = a.visible[:0]
	for i := range a.flows {
		f := &a.flows[i]
		if f.debugKey == "" {
			f.debugKey = uuid.New().String()
		}
		if a.shows(f, match) {
			a.visible = append(a.visible, i)
		}
	}
	a.sortVisible()
	a.views.narrow(a)
	a.activityRows = append(a.activityRows[:0], a.visible...)
	a.activityCounts.valid = false
	if a.activity.active() {
		a.visible = slices.DeleteFunc(a.visible, a.outsideActivity)
	}
	a.views.rows = len(a.visible)
	a.views.rememberMatch(a)
	a.restoreSelection()
}

// showArrivals adds the rows among rows, new flows, that pass the filters,
// merged into the table in its order, without walking the rows it has.
func (a *app) showArrivals(rows []int) {
	a.showArrivalRows(slices.Clone(rows))
	a.views.mergeArrivals(a, rows)
}

func (a *app) showArrivalRows(rows []int) {
	a.columnRead.dirty = true
	match := a.captureSearch()
	fresh := rows[:0]
	for _, at := range rows {
		if a.shows(&a.flows[at], match) {
			fresh = append(fresh, at)
		}
	}
	fresh = a.views.narrowView(a, a.views.activeView(), fresh)
	if len(fresh) == 0 {
		return
	}
	a.mergeVisibleRows(fresh)
}

// Fresh rows have passed the group's filters but not its time brush.
func (a *app) mergeVisibleRows(fresh []int) {
	slices.SortFunc(fresh, a.rowOrder())
	a.activityRows = a.mergeRows(a.activityRows, fresh)
	a.activityCounts.valid = false
	if a.activity.active() {
		fresh = slices.DeleteFunc(fresh, a.outsideActivity)
	}
	a.visible = a.mergeRows(a.visible, fresh)
	a.rowOrderVersion++
	a.views.rows = len(a.visible)
	a.views.rememberMatch(a)
	a.restoreSelection()
}

// mergeRows merges fresh, in table order, into rows, in table order.
func (a *app) mergeRows(rows, fresh []int) []int {
	order := a.rowOrder()
	if len(fresh) == 0 || len(rows) == 0 || order(rows[len(rows)-1], fresh[0]) < 0 {
		return append(rows, fresh...) // new traffic usually sorts last
	}
	if len(fresh) == 1 {
		at, _ := slices.BinarySearchFunc(rows, fresh[0], order)
		return slices.Insert(rows, at, fresh[0])
	}
	merged := make([]int, 0, len(rows)+len(fresh))
	i, j := 0, 0
	for i < len(rows) && j < len(fresh) {
		if order(fresh[j], rows[i]) < 0 {
			merged = append(merged, fresh[j])
			j++
		} else {
			merged = append(merged, rows[i])
			i++
		}
	}
	return append(append(merged, rows[i:]...), fresh[j:]...)
}

// outsideActivity reports whether the flow at a row is outside the time the
// activity strip selects.
func (a *app) outsideActivity(at int) bool {
	from, to := a.activity.bounds()
	t := a.flows[at].at
	return t.Before(from) || !t.Before(to)
}

// shows reports whether a flow passes the sidebar choice, the compiled search
// and the capture conditions, all but a view's body condition.
func (a *app) shows(f *flow, match func(host, path string) bool) bool {
	switch {
	case !matchesChip(f, a.chip), !a.compiled.shortcuts.matches(f),
		a.filter == "pinned" && !f.pinned,
		a.filter == "errors" && !f.failed(),
		a.filter == "slow" && f.millis < slowMillis:
		return false
	}
	if host, ok := strings.CutPrefix(a.filter, "host:"); ok && f.host != host {
		return false
	}
	if client, ok := strings.CutPrefix(a.filter, "client:"); ok && f.process != client {
		return false
	}
	// A tree branch is a scope, even when content conditions use OR.
	if view := a.views.activeView(); view != nil && !view.inFocus(f) {
		return false
	}
	if folder := a.filterTriage.Folder; folder != "" {
		host, _, _ := strings.Cut(folder, "/")
		if f.kind == "connect" || f.host != host || !strings.HasPrefix(f.sourcePath(), folder[len(host):]) {
			return false
		}
	}
	if endpoint := a.filterTriage.Endpoint; endpoint != "" && (f.kind == "connect" || f.host+f.sourcePath() != endpoint) {
		return false
	}
	if !match(f.host, f.path) {
		return false
	}
	if expr := a.compiled.expr; expr != nil && (!needsCaptureBody(expr) || a.views.activeView() == nil) {
		if ok, err := expr.Match(exchangeOf(f)); err != nil || !ok {
			return false
		}
	}
	matched, active := a.matchesContent(f)
	// An OR body alternative can match a row the immediate fields don't.
	// narrow keeps only proven matches and schedules unknown full-body reads.
	return matched || a.filterAny && (!active || a.views.activeView().hasBodyFilter())
}

// restoreSelection maps the stable choice to the table's current row index.
func (a *app) restoreSelection() {
	// Resolve the identity only after all filters and sorting have finished.
	// If focus disappeared, keep the selection before falling back to a neighbour.
	for row, at := range a.visible {
		if a.flows[at].id == a.pickedID {
			a.picked = row
			return
		}
	}
	if a.chosen != nil && a.chosen.Len() > 1 {
		for row, at := range a.visible {
			if id := a.flows[at].id; a.chosen.Has(id) {
				a.picked, a.pickedID = row, id
				return
			}
		}
	}
	a.pickedID = 0
	a.picked = min(max(a.picked, 0), len(a.visible)-1)
	if f, ok := a.current(); ok {
		a.pickedID = f.id
	}
}

// current is the flow the detail panes show, if any.
func (a *app) current() (flow, bool) {
	if len(a.visible) == 0 || a.picked < 0 || a.picked >= len(a.visible) {
		return flow{}, false
	}
	// A binding may read the list halfway through a change that removes
	// flows, before the visible indexes follow.
	i := a.visible[a.picked]
	if i >= len(a.flows) {
		return flow{}, false
	}
	return a.flows[i], true
}

// pruneChosen drops chosen ids the table no longer shows. The usual one or
// few chosen rows scan the visible indexes; only a wide choice builds one set,
// because a 100,000-row map for one chosen row was rebuilt on every change.
func (a *app) pruneChosen() {
	if a.chosen.Len() <= 8 {
		for _, id := range a.chosen.Keys() {
			found := false
			for _, at := range a.visible {
				if a.flows[at].id == id {
					found = true
					break
				}
			}
			if !found {
				a.chosen.Delete(id)
			}
		}
		return
	}
	visibleIDs := make(map[int]bool, len(a.visible))
	for _, at := range a.visible {
		visibleIDs[a.flows[at].id] = true
	}
	for _, id := range a.chosen.Keys() {
		if !visibleIDs[id] {
			a.chosen.Delete(id)
		}
	}
}

// choosePicked puts the row the inspector shows in the table's choice. MyGo
// paints a table's chosen rows from the selection set it is given, not from
// the row the keys move from, so a picked row outside that set was drawn like
// every other one. The app moves the row itself when the first request
// arrives, an import or a link lands on one, or a filter leaves a neighbour
// in its place; choosing it is what a click on it does, so the row a person
// is reading is the row they see marked. A choice the user widened stays as
// it is: only a row missing from it is added back, replacing the others, as a
// click on that row would.
func (a *app) choosePicked() {
	f, ok := a.current()
	if !ok || a.chosen.Has(f.id) {
		return
	}
	a.chosen.Replace(f.id)
}

// previousResponse is the last response for the same method and URL, the
// other side of the diff. An empty response is still a valid baseline.
func (a *app) previousResponse() (string, bool) {
	if len(a.visible) == 0 || a.picked < 0 || a.picked >= len(a.visible) {
		return "", false
	}
	at := a.visible[a.picked]
	f := a.flows[at]
	for i := at - 1; i >= 0; i-- {
		prev := a.flows[i]
		if prev.method == f.method && prev.scheme == f.scheme && prev.host == f.host && prev.path == f.path && prev.status > 0 {
			return prev.body(true), true
		}
	}
	return "", false
}

// syncDetail rebuilds the text and the diff when the choice moves.
func (a *app) syncDetail() {
	f, ok := a.current()
	if !ok {
		a.detailFor = -1
		a.connOpen = false
		a.protobuf.stop()
		a.structured[0].stop()
		a.structured[1].stop()
		return
	}
	if a.detailFor == f.id {
		return
	}
	a.structured[0].stop()
	a.structured[1].stop()
	a.detailFor = f.id
	a.connOpen = false
	if f.kind == "" && a.inspect.pane == inspectorMessages {
		a.inspect.pane = inspectorSplit
	}
	if f.kind == "connect" {
		if f.conn.error != "" {
			a.tab = 1 // open the failure evidence, not tunnel-only setup instructions
		}
	} else if a.tab != 0 {
		a.tab = 0
	}
	if (f.kind == "ws" || f.kind == "sse") && a.inspect.pane == inspectorSplit {
		a.inspect.pane = inspectorMessages
	}
	if f.kind != "ws" && f.kind != "sse" && a.inspect.pane == inspectorMessages {
		a.inspect.pane = inspectorSplit
	}
	a.body, a.bodyNotice[0] = f.bodyPreview(true)
	a.reqBody, a.bodyNotice[1] = f.bodyPreview(false)
	a.rawText[0], a.rawText[1] = rawMessage(f, 0), rawMessage(f, 1)
	a.rawEditor = [2]*editor.State{}
	a.inspect.reveal = [2]bool{}
	a.bodyMode, a.bodyQuery = [2]int{}, [2]string{}
	// The outline indexes editors by pointer. Discard the previous capture's
	// entries with its readers, or following traffic retains every body.
	for _, view := range a.bodyText {
		if a.outline.panels[view] == a.outline.active {
			a.outline.active = nil
		}
		delete(a.outline.panels, view)
	}
	// Each pane's scroll starts again with the exchange it shows, as its
	// text does: a state bound to another list shows it from the top.
	a.headerScroll, a.bodyText = [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()}, [2]*editor.State{}
	a.jsonScroll, a.hexScroll = [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()}, [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()}
	a.base64Scroll = [2]*ui.ScrollState{ui.NewScrollState(), ui.NewScrollState()}
	a.bodyB64 = [2]base64BodyCache{}
	a.resetJSONReaders()
	a.protoFor, a.htmlFor, a.imageFor = [2]string{}, [2]string{}, [2]string{}
	a.jsonTrees, a.protoOK = [2]jsonTreeResult{}, [2]bool{}
	a.protoOwner = -1
	a.htmlDoc, a.imageBmp, a.imageErr = [2]*richtext.Document{}, [2]*ui.Bitmap{}, [2]string{}
	a.protobuf.stop()
	previous, baseline := a.previousResponse()
	a.diffBaseline = baseline
	a.diff = &editor.DiffState{
		Old:          editor.NewBuffer(previous),
		New:          editor.NewBuffer(a.body + a.bodyNotice[0]),
		Layout:       editor.DiffSplit,
		SplitPercent: a.diffSplit,
	}
	a.diff.Old.SetLanguage(editor.LanguageFor("response.json"))
	a.diff.New.SetLanguage(editor.LanguageFor("response.json"))
}

// applyTheme gives the window the app's theme: the desktop's preferences at
// the text size and contrast they ask for, the accent the app's own (the
// desktop's would repaint every primary action), and the appearance the app
// chose or, with none, the system's.
func (a *app) applyTheme(c *ui.Context, light, dark *ui.Theme) {
	switch a.appearance {
	case "light":
		c.SetTheme(light)
	case "dark":
		c.SetTheme(dark)
	default:
		// Both, and the window follows the system's appearance.
		c.SetThemes(light, dark)
	}
}

// view builds the window once. The gallery supplies its own text scale.
func (a *app) view() {
	c := ui.Current()
	ui.Effect(func() { uikit.SetTextScale(c.Preferences().TextScale) })
	a.windowContent()
}

// The gallery supplies its own text scale instead of following the desktop.
func (a *app) windowContent() {
	c := ui.Current()
	a.workbench.resizing = ui.NewSignal(false)
	a.dirtyRequests = ui.NewSet[string]()
	a.uiContext.Store(c)
	a.updates.mount(a)
	ui.OnCleanup(func() { a.uiContext.CompareAndSwap(c, nil) })
	if a.chosen == nil {
		// An app made without newApp, as a test's, still has a selection
		// for the tables to keep.
		a.chosen = ui.NewSet[int]()
	}
	// A table changes the chosen rows itself, without a handler of ours, and
	// what the actions allow follows them, so a change to the set ticks the
	// model. The set is followed again whenever the model swaps it.
	type chosenRows struct {
		set  *ui.Set[int]
		keys []int
	}
	selection := observeField(&a.chosen)
	ui.WatchFunc(func() chosenRows {
		set := selection.Get()
		keys := set.Keys()
		slices.Sort(keys)
		return chosenRows{set, keys}
	}, func(_, prev chosenRows) {
		if prev.set == nil {
			// Settle the initial selection before building the table. Like a
			// row click, this can write the set, so it belongs in apply.
			a.settleWorkspace()
			return
		}
		// Posted, not ticked here: the set may change halfway through a
		// change of the model, as rows are deleted.
		a.invalidate()
	}, func(x, y chosenRows) bool {
		return x.set == y.set && slices.Equal(x.keys, y.keys)
	})
	// Install the initial theme before the tree reads it. Only preferences
	// and the user's appearance choice can change that pair.
	themeFor := func(prefs ui.Preferences, dark bool) *ui.Theme {
		base := uikit.Theme(dark)
		t := base.WithPreferences(prefs)
		// The accent stays ours: the desktop's would repaint every primary
		// action.
		t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = base.Accent, base.AccentHover, base.AccentPressed, base.AccentText
		return t
	}
	themes := ui.NewMemoFunc(func() [2]*ui.Theme {
		prefs := c.Preferences()
		return [2]*ui.Theme{themeFor(prefs, false), themeFor(prefs, true)}
	}, func(x, y [2]*ui.Theme) bool { return x == y })
	appearance := observeField(&a.appearance)
	ui.Effect(func() {
		appearance.Get()
		pair := themes.Get()
		a.applyTheme(c, pair[0], pair[1])
	})
	// What the appearance resolved to, and the width parts of the shell
	// decide by: the model holds both, so a change ticks it.
	a.dark, a.windowWidth = ui.Untrack(c.Theme).Dark, c.Size().Peek().Width
	type shellFit struct {
		dark  bool
		width float32
	}
	ui.Watch(func() shellFit { return shellFit{c.Theme().Dark, c.Size().Get().Width} }, func(v, prev shellFit) {
		a.dark, a.windowWidth = v.dark, v.width
		if prev != (shellFit{}) {
			changed()
		}
	})
	c.SetMenuPresentation(ui.PopoverMenus)
	t := ui.Untrack(c.Theme)
	a.actionShortcuts()
	// The window is one chrome surface: the title bar, the sidebar and the
	// footer are the same color, and the screen floats on top of them as a
	// raised canvas panel. The root paints chrome itself: a clear root let
	// the desktop's wallpaper through the title bar and the gutters between
	// the cards.
	main := func() {
		ui.Column().Disabled(a.bottomPanel().maximized.Get).DimDisabled(false).Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.mainColumn(t)
			a.panelSpace(false)
		})
	}
	// The third column belongs to a request tab, as VS Code's secondary side
	// bar belongs to its editor.
	content := func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
			ui.Show(derive(func() bool { return a.rightSidebarShown() }), func() {
				a.rightSidebarSplit(main)
			}, main)
		})
	}
	// The sidebar stays beside every screen until the window is too narrow
	// or a screen takes the window; the choice is followed, so a resize or a
	// hidden sidebar moves it without remaking the content.
	sidebarShown := derive(a.sidebarShown)
	windowColumn := ui.Column().Ref(&a.workbench.content).Focusable().Role(ui.RoleMain).Label(locales.MainWindow()).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(uikit.P.Window))
	// LIVE with traffic gives the keys to its list: the tick that runs with
	// the first frame asks for it, and an AutoFocus here would take them back
	// as the same frame lays out, leaving the arrows and Enter dead until a
	// click. Every other screen starts in the window's own column.
	if a.page != pageLive || len(a.visible) == 0 {
		windowColumn.AutoFocus()
	}
	windowColumn.ObserveInput(a.observeMRUInput).Children(func() {
		// One title bar across the window on every system, as VS Code and
		// Postman have: macOS's traffic lights sit at its start.
		a.shell(t)
		a.panelHost(func() {
			// Only the sidebar's own part comes and goes: the content keeps
			// its widgets, and the focus in them, as the sidebar toggles.
			ui.Show(sidebarShown, func() {
				ui.Column().Style(style.Width(a.workbench.leftSize.Live.Get), style.NoShrink(true), style.Height(style.Fill)).Children(func() { a.sidebar() })
				a.sidebarGutter()
			})
			content()
			ui.Show(sidebarShown, func() { a.sidebarGrip(t) })
		})
		a.footer(t)
	})
	// The center and the toasts share the window's bottom-right corner,
	// under the footer's bell: while the center is open it shows every
	// notice, so the toasts give way, as VS Code's do. A tool's editor in
	// Settings has its Save bar at the bottom right, where toasts stack:
	// they go above it.
	ui.DynamicOn(derive(func() float32 {
		if a.page == pageSettings && a.toolsOpen {
			return uikit.HeightBar + t.Space(uikit.SpaceM)
		}
		return 0
	}).Get, uikit.ToastsAbove)
	a.commandPalette()
	a.windowDialogs(t)
	// Settle changes made while building the window.
	c.Post(changed)
}

func (a *app) windowDialogs(t *ui.Theme) {
	uikit.ConfirmDialog(bindField(&a.clearOpen), func() uikit.ConfirmOptions {
		return uikit.ConfirmOptions{
			Title:         locales.ClearCapturedRequests(),
			Message:       locales.UnpinnedRequestsWillBeRemoved(),
			Severity:      uikit.SeverityDanger,
			Primary:       locales.ClearUnpinnedRequests(),
			Cancel:        locales.Cancel(),
			PrimaryDanger: true,
			OnPrimary: act(func() {
				a.clearOpen = false
				a.clearCaptured()
			}),
		}
	})
	a.factoryResetConfirm()
	a.updateDialog()
	a.searchReplaceConfirm()
	a.workspaceTrustModal(t)
	a.cliInstallModal()
	a.logLevelModal()
	a.sslModal(t)
	a.captureRewriteModal(t)
	a.valueEditPopover(t)
	a.jsonEditModal(t)
	a.forwardModal(t)
	a.forwardTunnelModal(t)
	a.scenarioSaveModal(t)
	a.configImportDialog(t)
	a.progressDialog(t)
	a.dnsRuleModal(t)
	a.hostListModal(t, bindField(&a.ignoreAppsOpen), locales.IgnoredApps2(),
		locales.AppsWhoseFlowsStayOut(),
		a.ignoreAppsPath, bindField(&a.ignoreAppsText), func(apps []string) {
			if a.srv != nil {
				a.srv.SetIgnoreApps(apps)
			}
		})
	a.hostListModal(t, bindField(&a.ignoreOpen), locales.IgnoredHosts2(),
		locales.HostsWhoseFlowsStayOut(),
		a.ignorePath, bindField(&a.ignoreText), func(patterns []string) {
			if a.srv != nil {
				a.srv.SetIgnore(patterns)
			}
		})
	a.hostListModal(t, bindField(&a.allowOpen), locales.AllowedHosts(),
		locales.WhileTheAllowListIs2(),
		a.allowPath, bindField(&a.allowText), func([]string) { a.applyAllow() })
	a.hostListModal(t, bindField(&a.allowAppsOpen), locales.AllowedApps(),
		locales.WhileTheAllowListIs(),
		a.allowAppsPath, bindField(&a.allowAppsText), func([]string) { a.applyAllow() })
	a.varsModal(t)
	a.moveToModal()
	a.folderModal(t)
	a.renameModal(t)
	a.referencesModal(t)
	a.searchPreviewModal(t)
	a.historyModal(t)
	a.docsModal(t)
	// A link in an imported description can be clicked while Documentation
	// is open, so its confirmation has to draw above that modal.
	a.linkModal()
	a.aboutModal(t)
	a.deleteModal(t)
	a.codeModal(t)
	a.vaultModal(t)
	a.markModal(t)
	a.shortcutsModal(t)
	a.views.modals(t, a)
	a.columnModal(t)
	a.networkModal(t)
	a.keyLogModal(t)
	a.reverseProxyModal(t)
	a.closeRequestModal()
	a.apiGenerationModal(t)
	a.importCenterModal(t)
	a.exportCenterModal(t)
	a.devicesModal(t)
	a.clientSetupModal(t)
	a.experimentsModal(t)
	a.socketModal(t)
	a.sseModal(t)
	a.requestRenameModal(t)
	a.headerWarnModal(t)
	a.runnerModal(t)
	a.testDiffModal(t)
	a.compareModal(t)
	a.loadRunnerModal(t)
	a.cookiesModal(t)
	a.decoderModal()
	a.jsonQueryModal()
	a.exportModal(t)
	a.harCopyModal()
	a.replayModal(t)
	a.collectionSaveModal(t)
	a.collectionWizardModal(t)
	a.collectionRecordingModal(t)
	a.tokenLinksModal(t)
	a.protobuf.modal(a)
	// Last of the dialogs: an event-driven prompt, especially a breakpoint
	// holding traffic, must never draw beneath a modal the reader opened.
	a.autoDialogs()
}

func (a *app) settleRequestEdit(d *requestDocument) {
	a.builds++
	a.publishCompletion()
	a.syncDocumentProblems(d, false, nil)
	dirty := a.syncRequestTab(a.tabsGroup(), d)
	if d.savedKey != "" {
		a.dirtyRequests.Set(d.savedKey, dirty)
	}
	a.syncRequestMenu(d)
	a.checkpointExperiments()
	a.syncTitle()
}

// Resolve pending input and worker results before exposing selection and
// editor state to bindings. Checkpoints must see the settled documents.
func (a *app) settleWorkspace() {
	c := a.uiContext.Load()
	a.syncWindow(c)
	a.applyPendingUpdates()
	a.syncCaptureSelection(c)
	a.syncWorkspaceEditors()
	a.checkpointWorkspace()
	a.publishCompletion()
}

func (a *app) syncWindow(c *ui.Context) {
	if a.zoom > 0 {
		// The window's content takes the zoom the app saved; a zoom the app
		// never chose keeps what the window has, as a Tester's does.
		if c != nil {
			c.SetZoom(a.zoom)
		}
	}
	a.firstFrame()
	a.checkpointLastSession()
	if c != nil && a.mruPending && c.Modifiers()&ui.Ctrl == 0 {
		a.commitMRUPick()
	}
	if c != nil {
		// Screen readers hear every signal, whether or not the window was in
		// front. Announcements are drained once so no tick repeats them.
		for _, text := range a.attention.drainAnnouncements() {
			c.Announce(text)
		}
		// A notification center or a pause owns the corner the toasts share,
		// and a breakpoint's footer must stay clear.
		if a.notificationOpen() || a.bp != nil {
			c.CloseToast("")
		}
	}
}

func (a *app) applyPendingUpdates() {
	a.settleBreakpoint()
	if len(a.pendingFlowDelete) > 0 {
		pending := a.pendingFlowDelete
		a.pendingFlowDelete = nil
		a.deleteFlows(pending)
	}
	a.builds++
	// A dragged diff divider tells no one; the next tick keeps where it
	// was left, for the settings and the next comparison.
	if a.diff != nil && a.diff.SplitPercent > 0 {
		a.diffSplit = a.diff.SplitPercent
	}
	// The inspector's detail follows the choice: a capture that arrives or a
	// row a test picks between frames must read the same as a click's.
	a.syncDetail()
	// The guide completes from what the app observes, which changes on a
	// tick that does not reshape the screen.
	if a.guide {
		a.advanceGuide()
	}
	a.applyPendingMove()
	a.drain()
	ready := a.readyWorkers.Swap(0)
	if ready&searchReady != 0 {
		a.drainSearch()
	}
	if ready&compareReady != 0 {
		a.drainCompare()
	}
	a.syncProblems()
	if !a.problems.fixMenuOpen {
		// The focused field records the caret target as the view builds.
		a.problems.caret, a.problems.caretFixes = nil, nil
		a.problems.variableCaret = nil
	}
	a.applyProblemLocation()
	a.pruneURLPaste()
	// A row the reader picked by hand is theirs: Auto-select steps aside.
	// A missing row normalizes to -1; that is the list being empty, not the
	// reader taking over. Only a move between two real rows is a manual pick.
	if a.picked >= 0 && a.lastPicked >= 0 && a.picked != a.lastPicked && !a.autoSelecting {
		a.autoSelect = false
	}
	a.lastPicked = a.picked
	a.applyWorkerResults(ready)
	a.scripts.setEnv(a.globals, a.activeVars(), a.addons.sources())
	a.checkProxyTarget()
	a.showNotices()
	a.mu.Lock()
	replays := a.replayResults
	a.replayResults = nil
	a.mu.Unlock()
	for _, result := range replays {
		a.notify(notice{text: locales.ReplayedCapture(result.source.id, result.source.method, result.source.path, result.reply.Status), action: locales.InspectReplay(), run: func() {
			// The response belongs to this exact send, not the next capture of
			// the same URL. Never move the reader until they ask to inspect it.
			if d := a.editCapture(result.source); d != nil {
				d.response = &result.reply
				d.responseArrived()
			}
		}})
	}
}

func (a *app) syncCaptureSelection(c *ui.Context) {
	// A row click lands after the last tick's group fields. Resolve its
	// stable id before a focus change can rebuild that group.
	a.views.reconcileSelection(a)
	// A click or Tab into the other group's list moves the keyboard there,
	// just as clicking a VS Code editor group does. Do it before the filter
	// sync so the edits that follow belong to the group in focus.
	if a.views.split {
		for group, id := range a.views.groups {
			if view := a.views.viewByID(id); view != nil && view.list.FocusWithin() {
				a.views.focusCaptureGroup(a, group)
				break
			}
		}
	}
	if a.sort != a.sortApplied {
		a.sortApplied = a.sort
		a.applyFilter()
	}
	a.syncColumnValues()
	a.views.sync(a)
	// The run reader follows its filters the same way, before the page reads
	// the choice.
	a.syncExperimentSelection()
	// Bulk actions must never include requests hidden by this view's filters.
	if a.chosen.Len() > 0 {
		a.pruneChosen()
		// In a split the group owns the choice; carry the pruning back to it
		// so a draw pass cannot restore a row the filters now hide.
		if a.views.split {
			// Prune in place: the table that draws the group holds this set,
			// and swapping it would leave the table on a set whose rows are
			// no longer the view's choice.
			if view := a.views.activeView(); view != nil && view.chosen != nil {
				view.chosen.Replace(a.chosen.PeekKeys()...)
			}
		}
	}
	a.choosePicked()
	// The inspector is built once, so the sync that led its frame runs here,
	// before anything draws: a row click lands after the last tick's choice.
	a.syncDetail()
	// The panes are made once; this picks the one that reads protobuf now.
	a.syncProtobufOwner()
	// The keys belong to the traffic list when LIVE opens: the window's own
	// column takes the focus first, so the arrows, Home, End and Enter did
	// nothing until the list was clicked. It is asked once per visit, not
	// every frame, so that Tab can leave the list for the sidebar and the
	// title bar.
	list := a.captureTable
	if a.views.split {
		// Each group keeps its own list: the one the keyboard should be in
		// is the focused group's.
		if view := a.views.activeView(); view != nil && view.list.Valid() {
			list = view.list
		}
	}
	if a.page == pageLive {
		if list.Valid() && len(a.visible) > 0 {
			switch {
			case list.FocusWithin():
				a.workbench.listFocusAsked = true
			case !a.workbench.listFocusAsked && !(a.search.Valid() && a.search.Focused()) &&
				!a.dialogShown() && (c == nil || !c.FocusTakesText()):
				// The first frame's focus is cleared as it finishes: ask for
				// the list's once the frame has laid it out. The visit asked
				// then, so a click before the focus lands is not taken back.
				// A field or a dialog with the keys keeps them.
				a.workbench.listFocusAsked = true
				list.AutoFocus()
			}
		}
	} else {
		a.workbench.listFocusAsked = false
	}
}

func (a *app) syncWorkspaceEditors() {
	a.syncTabs()
	// The sidebar lists what the active tab shows: a request tab gives the
	// tree its column back, as it did when every frame asked.
	a.followActiveTab()
	a.syncSections()
	a.syncDocument()
	a.nativeMenuActions()
	// The target editor exists now: selecting a Search result can reveal it.
	a.revealSearchMatch()
	a.revealVariableMatch()
}

func (a *app) checkpointWorkspace() {
	a.persistSettings()
	a.checkpointExperiments()
	a.checkpointSessions()
	a.checkpointInspectorRestore()
	// A click may have chosen a row in a group after its draw pass; carry
	// that choice back into the app before saving the view's state.
	a.views.reconcileSelection(a)
	a.views.capture(a)
	a.syncTitle()
	// A request Save waits for the fields above to publish the text typed
	// before the click that asked for it.
	a.saveRequestFrame()
}

// mainColumn is everything beside the sidebar: the content panel.
func (a *app) mainColumn(t *ui.Theme) {
	a.panel(t)
}

// sidebarGutter is the space between the sidebar card and the content card:
// the shell shows through it, and the pointer drags its divider to resize the
// sidebar.
const (
	sidebarGutter float32 = 2
	sidebarGrip   float32 = 8
)

func (a *app) sidebarGutter() {
	// The gutter is the shell's own surface: on macOS the window's root is
	// clear, so a gap that paints nothing shows the desktop instead.
	ui.Box().Style(style.Width(sidebarGutter), style.NoShrink(true), style.Height(style.Fill), style.Background(uikit.P.Window))
}

// sidebarGrip is the handle that resizes the sidebar, and the line that shows
// where the gutter is. The handle spans 8 DIPs over both cards, so the pointer
// finds it without aiming at the 2 DIPs of gutter; the line is invisible at
// rest and the text color at 32% while the pointer is over the handle or drags
// it. It comes after the content in the row so it takes the pointer over it.
func (a *app) sidebarGrip(t *ui.Theme) {
	hovered, held := ui.NewSignal(false), ui.NewSignal(false)
	size := a.workbench.leftSize
	var fromX, fromWidth float32
	handle := ui.Box().Style(style.Position(style.Absolute), style.Left(func() float32 { return size.Live.Get() - sidebarGrip/2 }),
		style.Width(sidebarGrip), style.Top(0), style.Bottom(0), style.Cursor(style.CursorResizeEW))
	a.bottom.join(&panelSeam{
		size:     size,
		position: func() ui.Rect { r := handle.Bounds(); r.X = size.Live.Peek() + sidebarGutter/2; return r },
		start: func() func(float32) {
			initial := a.sidebarWidth
			return func(dx float32) { size.Live.Set(clampSidebar(initial + dx)) }
		},
		reset: func() { a.sidebarWidth = 220 },
	})
	finish := func(end func()) {
		if held.Peek() {
			held.Set(false)
			end()
			a.workbench.resizing.Set(false)
		}
	}
	ui.OnCleanup(func() { finish(size.Cancel) })
	handle.KeepFocus().OnHover(hovered.Set)
	handle.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				// A double click puts the sidebar back to its usual width.
				a.sidebarWidth = 220
				held.Set(false)
				changed()
				return
			}
			fromX, fromWidth = ev.Window.X, a.sidebarWidth
			size.Begin()
			a.workbench.resizing.Set(true)
			held.Set(true)
		case ui.PointerMove:
			if !held.Peek() {
				return
			}
			size.Live.Set(clampSidebar(fromWidth + ev.Window.X - fromX))
		case ui.PointerRelease:
			finish(size.Commit)
		case ui.PointerCancel:
			finish(size.Cancel)
		}
	})
	handle.Children(func() {
		// The line lights at once under the pointer or while dragged, and
		// goes out at once: the attribute is switched, not painted over, so
		// nothing of the last frame is left in place. It starts below the
		// document tab strip: lit through that band it looked like a stray
		// tick crossing the tabs, while the handle itself still takes the
		// pointer over the whole height.
		ui.Box().Style(style.Position(style.Absolute), style.Left((sidebarGrip-sidebarGutter)/2), style.Width(sidebarGutter), style.Top(uikit.HeightTabs), style.Bottom(0),
			style.When(func() bool { return held.Get() || hovered.Get() }, style.Background(uikit.P.Foreground.Alpha(0.32))))
	})
}

// clampSidebar keeps the sidebar between a size it can be read at and one that
// leaves the content most of the window.
func clampSidebar(w float32) float32 {
	return min(max(w, 180), 520)
}

// panel is the raised content surface: every screen floats on it as one
// canvas panel, rounded and edged, inset from the window's chrome on the
// right, and on the left too while the sidebar is away. It runs flush under
// the title bar and above the footer, so the shell reads as one frame.
func (a *app) panel(t *ui.Theme) {
	size := ui.Current().Size()
	// A row of three: the gutter, the panel, and the gutter at the window's
	// right edge. Padding on the panel itself would join its own size and
	// push it past the edge.
	// The content is a card on the shell: no edge and no shadow, told apart
	// by its surface alone, as the sidebar beside it is.
	ui.Row().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
		// The shell runs down the panel's left side only while the sidebar
		// is away, which a narrow window makes it.
		ui.Box().Style(style.Width(derive(func() float32 {
			size.Get()
			if a.sidebarShown() {
				return 0
			}
			return t.Space(uikit.SpaceM)
		}).Get), style.NoShrink(true), style.Height(style.Fill))
		// The content card meets the window's right edge, so only the corners
		// that face the shell are round: the left ones once the sidebar is
		// gone, and the right ones while the third column is beside it.
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Background(uikit.P.Background), style.Overflow(style.Clip),
			style.Dynamic(derive(func() style.Attr {
				size.Get()
				radii := [4]float32{uikit.RadiusPanel, 0, 0, uikit.RadiusPanel}
				if !a.sidebarShown() {
					radii[0], radii[3] = uikit.RadiusPanel, uikit.RadiusPanel
				}
				if a.rightSidebarShown() {
					radii[1], radii[2] = uikit.RadiusPanel, uikit.RadiusPanel
				}
				return style.Radius(radii[0], radii[1], radii[2], radii[3])
			}).Get)).Children(func() {
			ui.Show(observeValue(func() bool { return a.srv == nil && a.errText != "" }), func() {
				uikit.Callout(uikit.CalloutDanger, locales.ProxyUnavailable(a.errText), nil).Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)))
			})
			ui.Show(observeValue(func() bool { return a.requestsProblem != "" || a.envsProblem != "" }), func() {
				ui.Column().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
					uikit.Callout(uikit.CalloutDanger, locales.LocalAssetsProtectedSavingDisabled(), func() {
						uikit.SecondaryButton(locales.ReloadLocalAssets()).OnClick(act(a.loadRequestAssets))
					})
					for _, problem := range []string{a.requestsProblem, a.envsProblem} {
						if problem != "" {
							uikit.ErrorText(problem)
						}
					}
					uikit.Meta(locales.OriginalFilesLeftUntouchedRepair())
				})
			})
			// The content follows its own page, so the column around it
			// stays while a screen changes inside it.
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() { a.desktopContent() })
		})
	})
}

// keyedDialogButton is a dialog button that names its key in a Kbd cap, the
// way menus and command rows show shortcuts. MyGo gives the button its own
// label for assistive technology.
func keyedDialogButton(primary bool, label string, key shortcut) ui.Element {
	c := ui.Current()
	var b ui.Element
	if primary {
		b = uikit.PrimaryButton("")
	} else {
		b = uikit.SecondaryButton("")
	}
	b = b.Label(label).KeyShortcuts(key.mods, key.key)
	b.Style(style.Gap(ui.Untrack(c.Theme).Space(uikit.SpaceXS)))
	b.Children(func() {
		ui.Text(label).Style(style.SingleLine(true))
		uikit.Kbd(key.keycap())
	})
	return b
}

// dialogShown reports whether a modal the app opens on its own has the
// window. The traffic list asks for the keys as LIVE opens; a pause, a
// consent or a picker already in front keeps them instead.
func (a *app) dialogShown() bool {
	return a.bpOpen || a.trustAskOpen || a.conflict != nil && a.conflict.open ||
		a.importReport.open || a.mcpConsent.open || a.deviceAskWaiting() || a.tabPicker.open
}

// settleBreakpoint puts away a pause the proxy answered, expired or dropped
// before the reader did: its dialog goes and its cat stops pouncing.
func (a *app) settleBreakpoint() {
	if a.bp == nil {
		return
	}
	// Resolve competing edits before publishing either field to the view.
	a.syncBreakpointBodyFile()
	select {
	case <-a.bp.Done:
		if a.attention != nil {
			a.attention.clear(breakpointAttentionID(a.bp.ID))
		}
		a.bp, a.bpOpen = nil, false
		a.updateTrayAnimation()
	default:
	}
}

// breakpointModal edits the request the proxy paused, and lets it continue.
// showBreakpoint opens it with the paused exchange; Escape and a press outside
// only put the dialog back, since neither answers a live request.
func (a *app) breakpointModal(t *ui.Theme) {
	c := ui.Current()
	// Reject dismissal before the dialog unmounts and loses its field focus.
	open := ui.NewSignal(a.bpOpen)
	ui.Watch(observeField(&a.bpOpen).Get, func(v, _ bool) {
		if open.Peek() != v {
			open.Set(v)
		}
	})
	ui.Watch(open.Get, func(on, _ bool) {
		if on || a.bp == nil {
			return
		}
		select {
		case <-a.bp.Done:
		default:
			open.Set(true)
		}
	})
	title := derive(a.breakpointTitle).Get
	uikit.Modal(open, title, func() {
		// A pause that replaces an answered one while the dialog shows is a
		// new exchange, with its own fields: the body follows its id.
		ui.DynamicOn(derive(func() int {
			if a.bp == nil {
				return 0
			}
			return a.bp.ID
		}).Get, func(int) {
			a.breakpointBody(t, c)
		})
	})
}

// breakpointTitle names the pause: a request, a response or a message.
func (a *app) breakpointTitle() string {
	switch {
	case a.bp == nil:
		return locales.BreakpointRequestPaused()
	case a.bp.Phase == capture.PhaseMessage:
		return locales.BreakpointWebSocketPaused()
	case a.bp.Phase == capture.PhaseResponse:
		return locales.BreakpointResponsePaused()
	}
	return locales.BreakpointRequestPaused()
}

// breakpointBody is the pause dialog's content: the exchange's fields and
// the actions that answer it.
func (a *app) breakpointBody(t *ui.Theme, c *ui.Context) {
	if a.bp == nil {
		return
	}
	message := a.bp.Phase == capture.PhaseMessage
	applyKey, originalKey, dropKey := shortcut{ui.Cmd, ui.KeyEnter}, shortcut{ui.Cmd, ui.KeyPeriod}, shortcut{ui.Cmd, ui.KeyBackslash}
	column := uikit.DialogColumn(uikit.DialogLarge).Focusable().AutoFocus()
	column.Style(style.Height(func() float32 { return min(640, c.Size().Get().Height-80) }))
	// The dialog keeps the keyboard, so the window's Cmd/Ctrl+. capture
	// toggle waits while this is open. These three keys belong to the
	// pause; Cmd/Ctrl+Enter validates before it applies, as the button.
	column.OnShortcut(applyKey.mods, applyKey.key, act(func() { a.resolveBreak(false, false, false) }))
	column.OnShortcut(originalKey.mods, originalKey.key, act(func() { a.resolveBreak(false, true, false) }))
	// Drop is the button only an exchange has; the pause asks as the key
	// arrives, since the next pause may be a message in the same dialog.
	column.OnShortcut(dropKey.mods, dropKey.key, act(func() {
		if a.bp != nil && a.bp.Phase != capture.PhaseMessage {
			a.resolveBreak(false, false, true)
		}
	}))
	column.Children(func() {
		uikit.DialogTitle(a.breakpointTitle())
		a.mu.Lock()
		waiting := len(a.bps) + 1
		a.mu.Unlock()
		ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			if message {
				uikit.Meta(locales.PausedMessages(waiting))
			} else {
				uikit.Meta(locales.PausedExchanges(waiting)).Style(style.Grow(1), style.MinWidth(0))
				a.breakTemplates(t, a.breakpointError() == "")
			}
		})
		if !message {
			ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				view := locales.Raw()
				if a.bpRawMode {
					view = locales.FieldsView()
				}
				uikit.SecondaryButton(view).OnClick(act(a.toggleRaw))
				ui.Row().Style(style.Grow(1))
				uikit.Meta(locales.BreakWaitLabel())
				wait := ui.NewSignal(a.bpWait)
				uikit.Select(wait, breakWaitLabels()).Style(style.Width(190)).Label(locales.BreakWaitLabel()).OnChange(func() {
					a.bpWait = wait.Peek()
					a.setBreakWait()
				})
			})
		}
		ui.Show(observeValue(func() bool { return a.bpNote != "" }), func() {
			uikit.Hint(observeField(&a.bpNote).Get)
		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
			if message {
				direction := locales.ServerToClient()
				if a.bp.Direction == "out" {
					direction = locales.ClientToServer()
				}
				uikit.Body(direction + " · " + a.bp.MessageType)
				uikit.Tip(uikit.Hint(a.bp.URL).Style(style.SingleLine(true)), a.bp.URL)
				if a.bp.BodyReadOnly {
					uikit.Hint(locales.MessageExceedsTheEditorLimit())
				} else {
					uikit.Meta(locales.Utf8TextOrCanonical())
					payloadArea(bindField(&a.bpBody), locales.MessagePayload()).Style(style.Height(240), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
				}
				return
			}
			// The raw text and the fields are two edits of one pause: the
			// switch remakes the edit, which is a click, never typing.
			ui.Show(observeField(&a.bpRawMode), func() {
				raw := ui.NewSignal(a.bpRaw)
				payloadArea(raw, locales.RawMessage()).Style(style.Height(340), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
				ui.Watch(raw.Get, func(text, _ string) {
					a.bpRaw = text
					a.syncRaw()
				})
				if a.bp.BodyReadOnly {
					uikit.Hint(locales.BinaryUndecodableOrLargeBody())
					a.breakpointFileActions()
				}
			}, func() {
				if a.bp.Phase == capture.PhaseResponse {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						uikit.Input(bindField(&a.bpStatus)).Style(style.Width(90)).Label(locales.Status())
						uikit.Hint(a.bp.URL).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					})
				} else {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						uikit.Input(bindField(&a.bpMethod)).Style(style.Width(90)).Label(locales.Method())
						uikit.Input(bindField(&a.bpURL)).Style(style.Grow(1), style.MinWidth(0)).Label(locales.Url())
					})
				}
				if a.bp.Phase == capture.PhaseRequest {
					uikit.Meta(locales.QueryParameters())
					a.requestFieldsEditor(&a.bpQuery, fieldsOptions{key: "breakpoint-query"}, locales.Parameter())
					uikit.Meta(locales.UncheckedRowsStayHereAnd())
				}
				uikit.Meta(locales.HeadersOneNameValuePer())
				uikit.TextArea(bindField(&a.bpHeaders), locales.BreakpointHeaders()).Style(style.Height(130), style.Radius(uikit.RadiusControl))
				if a.bp.BodyReadOnly {
					if a.bp.BodySize > capture.MaxBreakpointBody {
						size := fmt.Sprintf("%.1f", float64(a.bp.BodySize)/(1<<20))
						uikit.Hint(locales.BodyOverEditorLimit(size, capture.MaxBreakpointBody/(1<<20)))
					} else {
						uikit.Hint(locales.BinaryBodyKept())
					}
					a.breakpointFileActions()
				} else if a.bpFormRows {
					uikit.Meta(locales.FormFields())
					a.requestFieldsEditor(&a.bpForm, fieldsOptions{key: "breakpoint-form"}, locales.Parameter())
					uikit.Meta(locales.UncheckedRowsStayHereAnd())
				} else {
					payloadArea(bindField(&a.bpBody), locales.Body()).Style(style.Height(160), style.Radius(uikit.RadiusControl))
					uikit.Meta(locales.BodyEditsUseDecodedBytes())
				}
			})
		})
		ui.Show(derive(func() bool { return a.breakpointError() != "" }), func() {
			uikit.ErrorText(derive(func() string { return a.breakpointError() }).Get)
		})
		uikit.DialogFooter().Children(func() {
			abortLabel := locales.DropMessage()
			if !message {
				abort := ui.NewSignal(a.bpAbort)
				uikit.Select(abort, []string{"502 Bad Gateway", "429 Too Many Requests", "503 Service Unavailable"}).Style(style.Width(uikit.WidthFieldWide)).Label(locales.AbortStatus()).OnChange(func() {
					a.bpAbort = abort.Peek()
				})
				abortLabel = locales.AbortBreakpoint()
			}
			uikit.SecondaryButton(abortLabel).OnClick(act(func() { a.resolveBreak(true, false, false) }))
			if !message {
				keyedDialogButton(false, locales.DropConnection(), dropKey).OnClick(act(func() { a.resolveBreak(false, false, true) }))
			}
			keyedDialogButton(false, locales.ContinueOriginal(), originalKey).OnClick(act(func() { a.resolveBreak(false, true, false) }))
			keyedDialogButton(true, locales.ApplyContinue(), applyKey).Disabled(derive(func() bool { return a.breakpointError() != "" }).Get).OnClick(act(func() { a.resolveBreak(false, false, false) }))
		})
	})
}

// clearCaptured runs only after confirmation. Pinned exchanges, including
// their streaming messages, remain available for inspection. It takes the
// same row path as Delete, so the clear is one undo step and its spills are
// released with that step.
func (a *app) clearCaptured() {
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()
	var unpinned []flow
	for _, f := range a.flows {
		if !f.pinned {
			unpinned = append(unpinned, f)
		}
	}
	if len(unpinned) == 0 {
		return
	}
	a.overviewState = overviewState{}
	a.deleteFlows(unpinned)
}

// goTo shows what a sidebar choice names: an investigation, an API
// contract, or a LIVE scope of the traffic. Saved requests are tree items
// that open themselves.
func (a *app) goTo(choice string) {
	if id, ok := strings.CutPrefix(choice, "session:"); ok {
		a.selectSession(id)
		return
	}
	if id, ok := strings.CutPrefix(choice, "contract:"); ok {
		a.openAPITab(id)
		return
	}
	if choice == "diagnostics" {
		a.openDiagnostics(nil, a.diagnostics.client)
		return
	}
	if choice == "overview" {
		a.openOverview()
		return
	}
	a.openPageTab(pageLive, tabOpen{})
	if host, ok := strings.CutPrefix(choice, "related-host:"); ok {
		a.filterTriage.Client = textToken(a.expandedClient)
		choice = "host:" + host
	} else if client, ok := strings.CutPrefix(choice, "related-client:"); ok {
		a.filterTriage.Client = textToken(client)
		choice = "host:" + a.pathsHost
	}
	if host, ok := strings.CutPrefix(choice, "host:"); ok {
		a.filterTriage.Folder = ""
		a.filterTriage.Endpoint = ""
		a.filterTriage.Host = host
	} else if folder, ok := strings.CutPrefix(choice, "folder:"); ok {
		a.filterTriage.Host, a.filterTriage.Endpoint = "", ""
		a.filterTriage.Folder = folder
	} else if endpoint, ok := strings.CutPrefix(choice, "endpoint:"); ok {
		a.filterTriage.Folder = ""
		a.filterTriage.Host = ""
		a.filterTriage.Endpoint = endpoint
	} else if client, ok := strings.CutPrefix(choice, "client:"); ok {
		a.filterTriage.Client = textToken(client)
	} else {
		a.filter = cmp.Or(choice, "all")
	}
	a.applyFilter()
}

// sidebarRegions are the sidebar's foldable regions, in the order they appear.
var sidebarRegions = []string{"traffic", "sources", "sessions", "collections"}

// regionOpen is the state one region of the sidebar folds by, created on first
// use from what settings remembered: every region starts open.
func (a *app) regionOpen(id string) *ui.Signal[bool] {
	if a.regions == nil {
		a.regions = make(map[string]*ui.Signal[bool], len(sidebarRegions))
		for _, shut := range a.shutRegions {
			a.regions[shut] = ui.NewSignal(false)
		}
	}
	if open, ok := a.regions[id]; ok {
		return open
	}
	open := ui.NewSignal(true)
	a.regions[id] = open
	return open
}

// closedRegions lists the regions folded away, in the order they appear, for
// settings to remember.
func (a *app) closedRegions() []string {
	var closed []string
	for _, id := range sidebarRegions {
		if open, ok := a.regions[id]; ok && !open.Peek() {
			closed = append(closed, id)
		}
	}
	return closed
}

// paneHeight is one middle region's body height, created on first use from
// what settings kept, or the room its content asks for.
func (a *app) paneHeight(id string, def float32) *ui.Signal[float32] {
	if a.paneHeights == nil {
		a.paneHeights = make(map[string]*ui.Signal[float32], 3)
	}
	if h, ok := a.paneHeights[id]; ok {
		return h
	}
	if saved, ok := a.savedHeights[id]; ok && saved > 0 {
		def = saved
	}
	h := ui.NewSignal(def)
	a.paneHeights[id] = h
	return h
}

// paneHeightValues are the middle's heights as settings writes them.
func (a *app) paneHeightValues() map[string]float32 {
	values := make(map[string]float32, len(a.paneHeights))
	for id, h := range a.paneHeights {
		values[id] = h.Peek()
	}
	return values
}

// Reserve the first page and its Show All row. Expanded branches scroll.
func sourcesBodyHeight(windowHeight float32) float32 {
	if windowHeight > 0 && windowHeight < 700 {
		return 3 * uikit.HeightRow
	}
	return (sourcesShown + 1) * uikit.HeightRow
}

// Reserve both file actions even before the first save.
func (a *app) sessionsBodyHeight(windowHeight float32) float32 {
	n := min(len(a.sessions.items), 6) + 2
	if windowHeight > 0 && windowHeight < 700 {
		n = min(n, 2)
	}
	return float32(n) * uikit.HeightRow
}

// sourcesShown is how many hosts or apps the sidebar's Sources lists before
// its last row offers the rest.
const sourcesShown = 5

// The sidebar's Sources switch, in the order it reads: the apps, then the
// hosts. A fresh app lists the hosts, as the design does.
const (
	sourcesApp = iota
	sourcesHost
)

// sidebar is the window's one source list: TRAFFIC fixed at the top, the
// foldable Sources, Sessions and Collections in the middle, and the tools at
// the bottom. Its one choice is what the content area shows; syncSections
// keeps it in step. The middle takes the room the fixed parts leave, so a
// long list of hosts never pushes the collections or the footer off the
// window.
func (a *app) sidebar() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	// The sidebar is part of the shell, not a card on it: it paints chrome, the
	// same surface as the title bar above it and the footer below, so the
	// brand's row and the sidebar meet without a seam. Its list and rows
	// name palette roles rather than MyGo's Surface, so the shell's surface
	// shows through them as it did when the theme was swapped around them.
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(uikit.P.Window)).Children(func() {
		a.sidebarModeSwitch(t)
		// Search has the sidebar to itself, Collections has it too: no
		// heading repeats the switch, and the tree takes the whole height.
		ui.DynamicOn(observeField(&a.sidebarMode).Get, func(mode int) {
			switch mode {
			case sidebarSearch:
				ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() { a.searchView(t) })
			case sidebarCollections:
				ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() { a.collectionsPane(t) })
			default:
				a.trafficRegion(t)
				a.sidebarPanes(t)
			}
		})
	})
}

// The sidebar's halves, in the order its switch reads.
const (
	sidebarTraffic = iota
	sidebarCollections
	sidebarSearch
)

// sidebarModeFor is the half that lists what a tab of this kind shows, and
// false for a tab that leaves the sidebar alone. Live is where closing the
// last tab lands, so it does not take the tree away from someone who just
// closed a request; the switch is one click.
func sidebarModeFor(kind page) (int, bool) {
	switch kind {
	case pageRequest, pageAPI:
		return sidebarCollections, true
	case pageSession:
		return sidebarTraffic, true
	}
	return 0, false
}

// followActiveTab turns the sidebar to the half the active tab belongs to
// when the active tab changes. Between changes the reader's own choice
// stands.
func (a *app) followActiveTab() {
	if id := a.tabsGroup().active(); id != a.sidebarFollows {
		a.sidebarFollows = id
		if mode, ok := sidebarModeFor(id.kind); ok {
			a.sidebarMode = mode
		}
	}
}

// sidebarModeSwitch is the sidebar's top: Traffic, Collections or Search,
// with the half's own actions beside it, so no heading below repeats the
// switch. It only changes the list; the open tabs stay.
func (a *app) sidebarModeSwitch(t *ui.Theme) {
	// The row is as tall as the tab strip beside it, so the switch and the
	// tabs share one line across the window.
	ui.Row().Style(style.NoShrink(true), style.Height(uikit.HeightTabs), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceL))).Children(func() {
		// Icons, as Postman's sidebar and VS Code's activity bar switch
		// places: three words would fill a narrow sidebar on their own. Each
		// tip names the place and the shortcut that goes there.
		actions := a.actions()
		keys := func(id string) []string { _, k := pick(actions, id).tip(); return k }
		uikit.ModeSwitch(bindField(&a.sidebarMode),
			uikit.ModeItem{Icon: captureIcon, Label: locales.Traffic(), Keys: keys("go.live")},
			uikit.ModeItem{Icon: collectionsIcon, Label: locales.Collections(), Keys: keys("go.collections")},
			uikit.ModeItem{Icon: searchIcon, Label: locales.Search2(), Keys: keys("search.focus")},
		).Label(locales.SidebarShows())
	})
}

// trafficRegion is the fixed top of the sidebar: the scopes the traffic list
// narrows to and the views saved over them. It does not scroll with the
// regions below, and its heading folds it to one row.
func (a *app) trafficRegion(t *ui.Theme) {
	// Traffic is fixed chrome: every scope and view stays in place, and a
	// short window takes its room from the middle rather than cutting the
	// scopes or scrolling them away. The switch above names it, so it has
	// no heading of its own.
	uikit.SidebarList("traffic-region", locales.Traffic(), bindField(&a.sidebarChoice), act1(a.goTo), func() {
		// The region ends in space, not a rule: the pane below opens with
		// its own heading margin, and the shell reads as one surface from
		// the title bar to the footer.
		ui.Column().Key("traffic-region").Style(style.Gap(0), style.NoShrink(true)).Children(func() {
			a.trafficRows()
			a.views.sidebar(t, a)
		})
	}).Style(style.Padding(t.Space(uikit.SpaceXS), 0))
}

// sidebarPanes are the Traffic half's foldable regions, in the order they
// read: where the capture came from and the sessions kept from it. Each
// keeps the height its content asks for; the last open one takes the room
// the other leaves.
func (a *app) sidebarPanes(t *ui.Theme) {
	c := ui.Current()
	size := c.Size()
	// The default heights are read once, as the regions are made: a window
	// that grows or shrinks keeps the heights the reader has.
	searchHeight := uikit.HeightRow + 2*t.Space(uikit.SpaceXS)
	sources := sourcesBodyHeight(size.Peek().Height) + searchHeight
	sessions := a.sessionsBodyHeight(size.Peek().Height) + searchHeight
	panes := []uikit.SidebarPane{
		{
			ID: "sources", Title: locales.Sources(), Open: a.regionOpen("sources"),
			Height: a.paneHeight("sources", sources), Default: sources, Min: searchHeight + uikit.HeightRow,
			Trailing: func() { a.sourcesSwitch(t) },
			Body:     func() { a.sourcesPane(t) },
		},
		{
			ID: "sessions", Title: locales.Sessions(), Open: a.regionOpen("sessions"),
			Height: a.paneHeight("sessions", sessions), Default: sessions, Min: searchHeight + uikit.HeightRow,
			Body: func() { a.sessionsPane(t) },
		},
	}
	// The scroll is the middle's viewport: its height is what the fixed
	// traffic and footer leave. The stack takes it as it is laid out, so the
	// last open region fills exactly the room there is.
	viewport := ui.NewSignal(float32(0))
	stack := uikit.SidebarPanes("sidebar-panes", viewport.Get, panes)
	stackSize := stack.Size()
	ui.Watch(stackSize.Get, func(size, _ ui.Size) { viewport.Set(size.Height) })
}

func captureSidebarSearch(t *ui.Theme, query *ui.Signal[string], label, clearLabel string) ui.Element {
	field, input := uikit.PaneSearchFieldInput(query, label, label, true)
	field.Style(style.NoShrink(true), style.Margin(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.PaddingEnd(uikit.RowActionInset))
	clearQuery := func() { query.Set(""); input.Focus() }
	input.OnShortcut(0, ui.KeyEscape, clearQuery)
	field.Children(func() {
		ui.Show(func() bool { return query.Get() != "" }, func() {
			uikit.RowIconButton(clearLabel, clearLabel, closeIcon).OnClick(clearQuery)
		})
	})
	return input
}

// sourcesPane is the Sources list inside its region. The list scrolls within
// the region, and the region grows with the room the other regions leave.
func (a *app) sourcesPane(t *ui.Theme) {
	query := ui.NewSignal("")
	ui.Watch(observeField(&a.sourcesApps).Get, func(bool, bool) { query.Set("") })
	input := captureSidebarSearch(t, query, locales.SearchSources(), locales.ClearSourceSearch())
	input.OnShortcut(0, ui.KeyEnter, func() {
		if strings.TrimSpace(query.Peek()) == "" {
			return
		}
		if matches := a.sourceMatches(query.Peek()); len(matches) > 0 {
			prefix := "host:"
			if a.sourcesApps {
				prefix = "client:"
			}
			a.goTo(prefix + matches[0].name)
			changed()
		}
	})
	uikit.SidebarList("sources-region", locales.Sources(), bindField(&a.sidebarChoice), act1(a.goTo), func() {
		bar := uikit.OverlayScrollbar(t)
		list := ui.ScrollView().ScrollbarStyle(bar).Style(style.Grow(1), style.MinHeight(0), style.PaddingStart(t.Space(uikit.SpaceM)), style.PaddingEnd(bar.TrackWidth)).Children(func() { a.sourcesRows(t, query) })
		ui.Watch(query.Get, func(string, string) { list.ScrollTo(0, 0) })
		ui.Watch(observeField(&a.sourcesApps).Get, func(bool, bool) { list.ScrollTo(0, 0) })
	}).Style(style.Grow(1), style.MinHeight(0))
}

// sessionsPane is the sessions kept beyond live traffic, inside its region.
func (a *app) sessionsPane(t *ui.Theme) {
	query := ui.NewSignal("")
	ui.Show(observeValue(func() bool { return len(a.sessions.items) > 0 }).Get, func() {
		input := captureSidebarSearch(t, query, locales.SearchSessions(), locales.ClearSessionSearch())
		input.OnShortcut(0, ui.KeyEnter, act(func() {
			requests, history := a.sessions.groups(query.Peek())
			if len(requests) > 0 {
				a.selectSession(requests[0].key)
			} else if len(history) > 0 {
				a.selectSession(history[0].key)
			}
		}))
	})
	uikit.SidebarList("sessions-region", locales.Sessions(), bindField(&a.sidebarChoice), act1(a.goTo), func() {
		list := ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() { a.sessionsRows(t, query) })
		ui.Watch(query.Get, func(string, string) { list.ScrollTo(0, 0) })
		ui.Watch(observeValue(func() int { return len(a.sessions.items) }).Get, func(n, prev int) {
			if n > prev || n == 0 {
				query.Set("")
				list.ScrollTo(0, 0)
			}
		})
	}).Style(style.Grow(1), style.MinHeight(0))
}

// collectionsHeadingActions keeps import next to the new request action.
func (a *app) collectionsHeadingActions() {
	uikit.RowIconButton(locales.ImportCenter(), locales.ImportCenter(), lucide.FileUp()).OnClick(act(a.openImportCenter))
	uikit.RowIconButton(locales.ExportCenter(), locales.ExportCenter(), lucide.FileDown()).OnClick(act(func() { a.exportCenterOpen = true }))
	uikit.MoreMenu(locales.CollectionOptions(), a.collectionsMenu)
	// With nothing saved yet the tree's own row is the way to a request:
	// one entry rather than two.
	ui.Show(observeValue(func() bool { return len(a.requests) > 0 || len(a.folders) > 0 }), func() {
		uikit.RowIconButton(locales.NewRequest(), locales.NewRequest(), plusIcon).OnClick(act(a.openCompose))
	})
}

// collectionsPane is the saved requests and the API contracts inside their
// region: the search stays above the tree, and the tree scrolls in the room
// the region has, which is all of the middle once the two above it fold.
func (a *app) collectionsPane(t *ui.Theme) {
	uikit.SidebarList("collections-region", locales.Collections(), bindField(&a.sidebarChoice), act1(a.goTo), func() {
		var nav *treeNav
		// The search and the tree's own actions share one row above the
		// tree, so a three-way sidebar switch keeps its whole labels and
		// what is typed still is not scrolled away with the rows.
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS)), style.Margin(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
			query := bindField(&a.requestQuery)
			field, input := uikit.PaneSearchFieldInput(query, locales.SearchCollections(), locales.Search(), true)
			field.Style(style.Grow(1), style.MinWidth(0))
			clearQuery := func() { query.Set(""); input.Focus() }
			input.OnShortcut(0, ui.KeyEscape, clearQuery)
			input.OnShortcut(0, ui.KeyEnter, func() {
				if strings.TrimSpace(query.Peek()) != "" && nav != nil {
					for _, row := range nav.rows {
						if strings.HasPrefix(row.id, "request:") {
							row.enter()
							changed()
							return
						}
					}
				}
			})
			ui.Show(func() bool { return query.Get() != "" }, func() {
				uikit.RowIconButton(locales.ClearFilters(), locales.ClearFilters(), closeIcon).OnClick(clearQuery)
			}, func() {
				ui.Show(observeValue(func() bool { return len(a.requests)+len(a.folders)+len(a.documents) > 0 }), func() {
					uikit.RowIconButton(locales.CollapseAll(), locales.CollapseAll(), lucide.ChevronsDownUp()).OnClick(act(func() {
						for _, open := range a.collectionOpen {
							open.Set(false)
						}
						for _, open := range a.exampleOpen {
							open.Set(false)
						}
					}))
				})
			})
			a.collectionsHeadingActions()
		})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			empty := observeValue(func() bool {
				return len(a.requests) == 0 && len(a.folders) == 0 && len(a.documents) == 0 && strings.TrimSpace(a.requestQuery) == ""
			})

			// The contracts the search keeps, in the same tree beside the
			// saved requests.
			query := observeValue(func() string { return strings.TrimSpace(a.requestQuery) })
			contracts := observeValue(func() string {
				var key strings.Builder
				for _, d := range a.apis {
					fmt.Fprintf(&key, "%s\x00%s\x00", d.spec.ID, d.title())
				}
				return key.String()
			})
			hits := ui.NewMemoFunc(func() []fuzzyListHit {
				return a.fuzzyList(query.Get(), "collections-contracts", contracts.Get(), len(a.apis), func(i int) fuzzyListItem {
					return fuzzyListItem{label: a.apis[i].title()}
				}, false)
			}, nil).Get
			ui.Show(empty, func() {
				nav = nil
				a.collectionsEmptyState(t)
			}, func() {
				// Search results start expanded and can be folded independently.
				ui.DynamicOn(query.Get, func(query string) {
					folds := a.collectionOpen
					if query != "" {
						folds = make(collectionFolds)
					}
					state := derive(a.collectionTreeState)
					ui.DynamicOn(func() collectionTreeInput {
						in := state.Get()
						in.folds = a.collectionFoldKey(folds)
						in.contracts = len(hits())
						return in
					}, func(in collectionTreeInput) {
						nav = a.collectionTreeRows(in.contracts, folds)
					})
				})
			})
			// A save takes the contract's name from its document, so the
			// row is remade with it: its label is set once with the row.
			ui.For(hits, func(hit fuzzyListHit) string {
				d := a.apis[hit.index]
				return d.spec.ID + "\x00" + d.title()
			}, func(hit fuzzyListHit) {
				d := a.apis[hit.index]
				menu := func(m *ui.Menu) { actionMenu(m, a.apiActions(d)) }
				id := "contract:" + d.spec.ID
				uikit.ContextMenu(uikit.SidebarItem(id, apiIcon, d.title(), observeValue(func() bool { return a.sidebarChoice == id }).Get, observeValue(func() bool { return !a.windowBehind }).Get).Label(locales.ApiTitle(d.title())), menu).Children(func() {
					ui.Show(derive(func() bool { return d.dirty() }), func() {
						ui.Box().Style(style.Width(5), style.Height(5), style.Radius(uikit.RadiusControl), style.Background(uikit.P.Accent)).Label(locales.UnsavedApi())
					})
				})
			})
		})
	}).Style(style.Grow(1), style.MinHeight(0))
}

// collectionsEmptyState is the Collections sidebar with nothing saved: one
// sentence and the four ways to get a request, kept compact for the column.
func (a *app) collectionsEmptyState(t *ui.Theme) {
	ui.Column().Style(style.Padding(t.Space(uikit.SpaceXL), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		uikit.Body(locales.NoSavedRequestsYet()).Style(style.TextColor(uikit.P.MutedForeground))
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Start)).Children(func() {
			uikit.PrimaryButton(locales.NewRequest()).OnClick(act(a.openCompose))
			uikit.LinkButton(locales.ImportText()).OnClick(act(a.openImportCenter))
			uikit.LinkButton(locales.PasteCurl()).OnClick(act(a.openCurlImport))
			uikit.LinkButton(locales.OpenPlayground()).OnClick(act(a.openPlayground))
		})
	})
}

// sessionsRows are the sessions kept beyond live traffic, each opening the
// requests it holds, and the way to open a session file. They are rows of the
// traffic region's list, so the keys move through them with the rest.
func (a *app) sessionsRows(t *ui.Theme, query *ui.Signal[string]) {
	type sessionGroups struct{ requests, history []*savedSession }
	groups := derive(func() *sessionGroups {
		requests, history := a.sessions.groups(query.Get())
		return &sessionGroups{requests, history}
	})

	for _, group := range []struct {
		request bool
		label   string
		icon    *ui.SVG
	}{{true, locales.SavedExchanges(), lucide.Bookmark()}, {false, locales.SessionHistory(), clockIcon}} {
		matches := func() []*savedSession {
			if group.request {
				return groups.Get().requests
			}
			return groups.Get().history
		}
		ui.Show(func() bool { return len(matches()) > 0 }, func() {
			uikit.Caption(group.label).Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)))
			ui.For(matches, func(s *savedSession) string { return s.key + "\x00" + s.data.Title }, func(s *savedSession) {
				id := "session:" + s.key
				title := cmp.Or(s.data.Title, locales.Session())
				chosen := observeValue(func() bool { return a.page == pageSession && a.sessions.active == s.key }).Get
				row := uikit.SidebarItem(id, group.icon, title, chosen, observeValue(func() bool { return !a.windowBehind }).Get)
				uikit.Tip(row, strings.TrimSpace(title+"\n"+s.savedAt()))
				uikit.ContextMenu(row, func(m *ui.Menu) {
					actionMenu(m, []action{do("session.delete", locales.DeleteSession(), func() { a.confirmDeleteSession(s) }).in("danger")})
				}).Children(func() {
					if !group.request {
						uikit.Meta(strconv.Itoa(s.count)).Style(style.FontFeatures("tnum"))
					}
				})
			})
		})
	}
	ui.Show(func() bool {
		g := groups.Get()
		return strings.TrimSpace(query.Get()) != "" && len(g.requests)+len(g.history) == 0
	}, func() { uikit.Hint(locales.NoMatches()).Style(style.Padding(t.Space(uikit.SpaceL))) })
	ui.Divider()
	uikit.SidebarButton(locales.OpenSession(), locales.OpenHistoricalSessionFilesWithout(), clockIcon, false).Style(style.TextColor(uikit.P.MutedForeground)).OnClick(act(a.openSession))
	ui.DynamicOn(observeValue(func() bool { return len(a.flows) > 0 }).Get, func(enabled bool) {
		save := a.sessionSaveAction()
		uikit.SidebarButton(save.label, save.hint()+"\n"+locales.SessionPrivacy(), saveIcon, false).Style(style.TextColor(uikit.P.MutedForeground)).Disabled(!enabled).OnClick(act(save.run))
	})
	uikit.Meta(locales.SessionPrivacy()).Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)))
}

// trafficRows are the scopes the traffic list narrows to, each with what it
// counts.
func (a *app) trafficRows() {
	rows := []struct {
		id    string
		icon  *ui.SVG
		label string
		count func() int
	}{
		{"all", trafficIcon, locales.AllRequests(), func() int { return len(a.flows) }},
		{"errors", errorIcon, locales.Errors(), func() int { return a.tally.errors }},
		{"slow", captureIcon, locales.Slow(), func() int { return a.tally.slow }},
		{"pinned", pinIcon, locales.Pinned(), func() int { return a.tally.pinned }},
		{"overview", overviewIcon, locales.Overview(), nil},
	}
	for _, row := range rows {
		item := uikit.SidebarItem(row.id, row.icon, row.label, observeValue(func() bool { return a.sidebarChoice == row.id }).Get, observeValue(func() bool { return !a.windowBehind }).Get)
		if row.id == "pinned" {
			uikit.Tip(item, locales.PinScope())
		}
		item.Children(func() {
			if row.count == nil {
				return
			}
			// A count of nothing says nothing: the row is its name.
			ui.Show(derive(func() bool { return row.count() > 0 }), func() {
				uikit.Meta(derive(func() string { return fmt.Sprint(row.count()) }).Get).Style(style.FontFeatures("tnum"))
			})
		})
	}
}

// sourcesSwitch picks which of the capture's two lists Sources shows.
func (a *app) sourcesSwitch(t *ui.Theme) {
	initial := sourcesApp
	if !a.sourcesApps {
		initial = sourcesHost
	}
	mode := ui.NewSignal(initial)
	uikit.Segmented(mode, locales.Apps(), locales.Domains()).Style(style.Height(t.Space(uikit.SpaceXXL))).OnChange(func() {
		a.sourcesApps = mode.Peek() == sourcesApp
		changed()
	})
}

// Search all sources, including those below the collapsed list's cutoff.
func (a *app) sourceMatches(query string) []domain {
	list := a.domains
	if a.sourcesApps {
		list = a.clients
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		// Keep search (including Enter's first match) in traffic order.
		if !a.sourcesApps && len(a.favoriteDomains) > 0 {
			var ordered []domain
			seen := make(map[string]bool, len(a.favoriteDomains))
			for _, host := range a.favoriteDomains {
				if n := a.tally.hosts[host]; n > 0 && !seen[host] {
					seen[host] = true
					ordered = append(ordered, domain{name: host, n: n})
				}
			}
			for _, d := range list {
				if !seen[d.name] {
					ordered = append(ordered, d)
				}
				if !a.sourcesAll && len(ordered) >= sourcesShown {
					break
				}
			}
			list = ordered
		}
		if !a.sourcesAll && len(list) > sourcesShown {
			return list[:sourcesShown]
		}
		return list
	}
	var matches []domain
	for _, d := range list {
		if strings.Contains(strings.ToLower(d.name), q) {
			matches = append(matches, d)
		}
	}
	return matches
}

// sources lists the apps or the hosts of the capture, the busiest first, with
// one row to show the rest: the switch in the heading chooses which list.
func (a *app) sourcesRows(t *ui.Theme, query *ui.Signal[string]) {
	ui.Show(derive(a.filtersActive).Get, func() {
		uikit.Meta(locales.SourceCountScope()).Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)))
	})
	rows := collectionValues(func() []domain { return a.sourceMatches(query.Get()) })
	ui.Show(func() bool { return len(rows()) == 0 }, func() {
		uikit.Hint(func() string {
			if strings.TrimSpace(query.Get()) != "" {
				return locales.NoMatchingSources()
			}
			return locales.AppsAndDomainsShowHere()
		}).Style(style.LineHeight(uikit.LineMeta), style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)))
	})
	// A host's count changes with live traffic. Keep its path search and
	// disclosures mounted; hostRow reads the count from the tally directly.
	ui.ForStore(rows, func(d domain) string {
		// The kind is part of the key: an app and a host of one name are
		// two different rows, made by two different builders.
		if a.sourcesApps {
			return "app:" + d.name
		}
		return "host:" + d.name
	}, func(item *ui.Store[domain]) {
		d := item.Peek()
		apps := a.sourcesApps
		branch, toggle := &a.pathsHost, a.toggleSourcePaths
		show, hide := locales.ExpandSourcePaths, locales.CollapseSourcePaths
		if apps {
			branch, toggle = &a.expandedClient, a.toggleSourceDomains
			show, hide = locales.ExpandSourceDomains, locales.CollapseSourceDomains
		}
		expanded := observeValue(func() bool { return *branch == d.name }).Get
		ui.Row().Style(style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.DynamicOn(expanded, func(open bool) {
				label, icon := show(d.name), statusMoreIcon
				if open {
					label, icon = hide(d.name), chevronIcon
				}
				uikit.RowIconButton(label, label, icon).OnClick(act(func() { toggle(d.name) }))
			})
			if apps {
				ui.DynamicOn(item.Get, a.clientRow)
			} else {
				a.hostRow(d)
				a.favoriteDomainButton(d.name)
			}
		})
		ui.Show(expanded, func() {
			ui.Row().Style(style.NoShrink(true), style.Align(style.Stretch), style.MarginStart(uikit.HeightRowAction+t.Space(uikit.SpaceXL))).Children(func() {
				ui.Box().Style(style.Width(uikit.HairlineWidth), style.Background(uikit.P.Border))
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					a.relatedSourceRows(t, apps, d.name)
					if !apps {
						a.sourcePathRows(t, d.name)
					}
				})
			})
		})
	})
	ui.Show(derive(func() bool {
		n := len(a.domains)
		if a.sourcesApps {
			n = len(a.clients)
		}
		return strings.TrimSpace(query.Get()) == "" && n > sourcesShown
	}),

		func() {
			a.sourcesAllRow()
		})
}

func (a *app) favoriteDomainButton(host string) {
	ui.DynamicOn(derive(func() bool { return slices.Contains(a.favoriteDomains, host) }).Get, func(saved bool) {
		label := locales.FavoriteDomain(host)
		if saved {
			label = locales.UnfavoriteDomain(host)
		}
		uikit.RowIconButton(label, label, lucide.Star()).Checked(saved).Style(style.TextColor(uikit.P.Faint),
			style.When(saved, style.TextColor(uikit.P.Foreground), style.Background(uikit.P.MutedHover)), style.Hover(style.TextColor(uikit.P.Foreground))).OnClick(act(func() {
			if saved {
				a.favoriteDomains = slices.DeleteFunc(a.favoriteDomains, func(s string) bool { return s == host })
			} else {
				a.favoriteDomains = slices.Insert(a.favoriteDomains, 0, host)
			}
		}))
	})
}

func (a *app) relatedSourceRows(t *ui.Theme, apps bool, parent string) {
	rows, counts := &a.relatedClients, &a.tally.relatedClients
	prefix, icon, more := "related-client:", appIcon, locales.MoreRelatedApps()
	if apps {
		rows, counts = &a.relatedHosts, &a.tally.relatedHosts
		prefix, icon, more = "related-host:", globeIcon, locales.MoreRelatedDomains()
		ui.Show(observeValue(func() bool { return len(*rows) == 0 }).Get, func() {
			uikit.Hint(locales.NoRelatedDomains()).Style(style.MarginStart(t.Space(uikit.SpaceL)))
		})
	}
	const page = 5
	limit := ui.NewSignal(page)
	ui.For(collectionValues(func() []domain { return (*rows)[:min(limit.Get(), len(*rows))] }), func(d domain) string { return d.name }, func(d domain) {
		host, client := parent, d.name
		if apps {
			host, client = d.name, parent
		}
		chosen := derive(func() bool { return a.filterTriage.Host == host && a.filterTriage.Client == textToken(client) }).Get
		row := uikit.SidebarItem(prefix+d.name, icon, d.name, chosen, observeValue(func() bool { return !a.windowBehind }).Get)
		uikit.ContextMenu(row, func(m *ui.Menu) {
			actionMenu(m, []action{a.focusAction(focusStep{kind: focusApp, value: client}), a.focusAction(focusStep{kind: focusHost, value: host})})
		})
		uikit.Tip(row.Level(2), client+" → "+host).Children(func() {
			uikit.Meta(derive(func() string { return strconv.Itoa((*counts)[d.name]) }).Get).Style(style.FontFeatures("tnum"))
		})
	})
	ui.Show(derive(func() bool { return len(*rows) > limit.Get() }).Get, func() {
		uikit.LinkButton(more).OnClick(func() { limit.Set(limit.Peek() + page) })
	})
}

func (a *app) sourcePathRows(t *ui.Theme, host string) {
	const page = 8
	query := ui.NewSignal("")
	limit := ui.NewSignal(page)
	treeLimit := page
	ui.Watch(query.Get, func(next, prev string) {
		if strings.TrimSpace(prev) == "" {
			treeLimit = limit.Peek()
		}
		if strings.TrimSpace(next) == "" {
			limit.Set(treeLimit)
		} else {
			limit.Set(page)
		}
	})
	expanded := ui.NewSet[string]()
	// listCounts reuses its slice. Keep a snapshot so unrelated model
	// ticks don't rebuild the tree or rescan the query.
	var snapshot []domain
	data := projection(func() []domain {
		if !slices.Equal(snapshot, a.sourcePaths) {
			snapshot = slices.Clone(a.sourcePaths)
		}
		return snapshot
	}, slices.Equal[[]domain])

	tree := ui.NewMemo(func() *sourcePathNode { return sourcePathTree(data.Get()) })
	paths := ui.NewMemoFunc(func() []sourcePathRow {
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		n := limit.Get()
		if q == "" {
			return tree.Get().rows(n+1, expanded.Has)
		}
		var rows []sourcePathRow
		for _, d := range data.Get() {
			if strings.Contains(strings.ToLower(d.name), q) {
				rows = append(rows, sourcePathRow{domain: d, label: d.name})
				if len(rows) > n { // One extra match tells us whether to show More.
					break
				}
			}
		}
		return rows
	}, slices.Equal[[]sourcePathRow])
	ui.Show(derive(func() bool { return len(a.sourcePaths) > page || query.Get() != "" }).Get, func() {
		input := captureSidebarSearch(t, query, locales.SearchSourcePaths(), locales.ClearSourceSearch())
		input.OnShortcut(0, ui.KeyEnter, func() {
			if rows := paths.Get(); len(rows) > 0 && strings.TrimSpace(query.Peek()) != "" {
				a.goTo("endpoint:" + host + rows[0].name)
				changed()
			}
		})
	})
	ui.Show(func() bool { return len(paths.Get()) == 0 }, func() {
		uikit.Hint(func() string {
			if strings.TrimSpace(query.Get()) != "" {
				return locales.NoMatchingPaths()
			}
			return locales.NoHttpEndpointsYet()
		}).Style(style.MarginStart(t.Space(uikit.SpaceL)))
	})
	ui.For(func() []sourcePathRow {
		rows := paths.Get()
		return rows[:min(limit.Get(), len(rows))]
	}, func(d sourcePathRow) string {
		if d.folder {
			return "dir:" + d.name
		}
		return d.name
	}, func(d sourcePathRow) {
		endpoint := host + d.name
		var row ui.Element
		if d.folder {
			row = sourcePathFolder(t, d, func() {
				// Expanding the last row must reveal children, not just turn the arrow.
				n := limit.Peek()
				if rows := paths.Get(); !d.open && len(rows) >= n && rows[n-1] == d {
					limit.Set(n + page)
				}
				expanded.Toggle(d.name)
			})
		} else {
			chosen := observeValue(func() bool { return a.filterTriage.Endpoint == endpoint }).Get
			row = uikit.SidebarPath("endpoint:"+endpoint, d.label, chosen, observeValue(func() bool { return !a.windowBehind }).Get)
		}
		uikit.ContextMenu(row, func(m *ui.Menu) {
			kind := focusPath
			if d.folder {
				kind = focusFolder
			}
			actionMenu(m, []action{a.focusAction(focusStep{kind: kind, host: host, value: d.name})})
		})
		indent := float32(1+min(d.depth, 4)) * t.Space(uikit.SpaceS)
		uikit.Tip(row.Level(2+d.depth).Style(style.MarginStart(indent)), endpoint).Children(func() {
			if d.folder {
				ui.DynamicOn(observeValue(func() bool { return a.filterTriage.Folder == endpoint }).Get, func(active bool) {
					label, icon := locales.FilterFolder(endpoint), filterIcon
					if active {
						label, icon = locales.RemoveFolderFilter(endpoint), closeIcon
					}
					uikit.RowIconButton(label, label, icon).OnClick(act(func() {
						if active {
							a.filterTriage.Folder = ""
							a.applyFilter()
						} else {
							a.goTo("folder:" + endpoint)
						}
					}))
				})
			}
			uikit.Meta(strconv.Itoa(d.n)).Style(style.FontFeatures("tnum"), style.NoShrink(true))
		})
	})
	ui.Show(func() bool { return len(paths.Get()) > limit.Get() }, func() {
		uikit.LinkButton(locales.MoreSourcePaths()).OnClick(func() { limit.Set(limit.Peek() + page) })
	})
}

// hostRow is one host of the capture: a click narrows the traffic to it, and
// its menu makes a collection, a recording or a DNS mapping from it.
func (a *app) hostRow(d domain) {
	id := "host:" + d.name
	chosen := derive(func() bool { return a.filterTriage.Host == textToken(d.name) }).Get
	row := uikit.SidebarItem(id, globeIcon, d.name, chosen, observeValue(func() bool { return !a.windowBehind }).Get)
	tip := func() string {
		if chosen() {
			return d.name + " · " + locales.HostFilterIsActiveRemove()
		}
		return d.name
	}
	uikit.ContextMenu(uikit.Tip(row.Style(style.Grow(1), style.MinWidth(0)), tip), func(m *ui.Menu) {
		actionMenu(m, []action{
			a.focusAction(focusStep{kind: focusHost, value: d.name}).in("open"),
			a.decryptHostAction(d.name),
			do("collection.from-host", locales.CreateCollection(), func() { a.openCollectionWizard(a.collectionScope(d.name, "")) }).in("edit"),
			do("collection.record-host", locales.RecordIntoCollection(), func() { a.openCollectionRecording("", d.name, "") }).in("edit"),
			do("dns.map-host", locales.MapThisHost(), func() { a.openDNSRule(hostOnly(d.name), "") }).in("edit"),
		})
	}).Children(func() {
		uikit.Meta(derive(func() string { return strconv.Itoa(a.tally.hosts[d.name]) }).Get).Style(style.FontFeatures("tnum"))
	})
}

// firstAppPath is the executable the icon comes from: the first app the
// capture named that still has a path, so a helper with no path of its own
// does not hide the host app behind it.
func firstAppPath(apps []capture.SSLApp) string {
	for _, app := range apps {
		if app.Path != "" {
			return app.Path
		}
	}
	return ""
}

// clientRow is one app of the capture, with the marks that say whether the
// traffic is narrowed to it and whether its executables are inspected.
func (a *app) clientRow(d domain) {
	apps := a.capturedApps(d.name)
	id := "client:" + d.name
	chosen := derive(func() bool { return a.filterTriage.Client == textToken(d.name) }).Get
	active := observeValue(func() bool { return !a.windowBehind }).Get
	// An app has its own icon: the row shows it where a host has its dot.
	row := ui.Element{}
	if len(apps) > 0 {
		if src, ok := a.clientIcon(d.name, firstAppPath(apps)); ok {
			row = uikit.SidebarItemImage(id, src, d.name, chosen, active)
		}
	}
	if !row.Valid() {
		// An app with no resolvable icon keeps a generic window rather than
		// an anonymous dot; a dot says nothing about what the row is.
		row = uikit.SidebarItem(id, appIcon, d.name, chosen, active)
	}
	tip := func() string {
		if chosen() {
			return d.name + " · " + locales.AppFilterIsActiveRemove()
		}
		return d.name
	}
	uikit.ContextMenu(uikit.Tip(row.Style(style.Grow(1), style.MinWidth(0)), tip), func(m *ui.Menu) { actionMenu(m, a.clientActions(d.name, apps)) }).
		Children(func() {
			// An exact executable rule marks the row as inspected.
			if slices.ContainsFunc(apps, func(app capture.SSLApp) bool { return a.appInspectionEnabled(app.Path) }) {
				uikit.Tip(ui.Icon(lockIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline)), locales.AnExactExecutableRuleIs())
			}
			uikit.Meta(derive(func() string { return strconv.Itoa(a.tally.clients[d.name]) }).Get).Style(style.FontFeatures("tnum"))
		})
}

// sourcesAllRow opens the rest of the Sources list, or puts it away again.
// The row stays mounted while the list grows, so its label and arrow follow
// the state that the click changes.
func (a *app) sourcesAllRow() {
	type allRowKey struct{ all, apps bool }
	ui.DynamicOn(observeValue(func() allRowKey { return allRowKey{a.sourcesAll, a.sourcesApps} }).Get, func(k allRowKey) {
		label, icon := locales.ShowAllDomains(), statusMoreIcon
		if k.apps {
			label = locales.ShowAllApps()
		}
		if k.all {
			label, icon = locales.ShowFewer(), chevronIcon
		}
		uikit.SidebarButton(label, label, icon, false).Style(style.TextColor(uikit.P.MutedForeground)).OnClick(act(func() { a.sourcesAll = !a.sourcesAll }))
	})
}

// clientActions are a sidebar app's: HTTPS inspection of its executables
// and mapping hosts for it.
func (a *app) clientActions(name string, apps []capture.SSLApp) []action {
	var actions []action
	if len(apps) == 1 {
		actions = a.appInspectionActions(apps[0])
	} else {
		var executables []action
		if len(apps) == 0 {
			executables = append(executables, note(locales.LocalExecutableIdentityUnavailable()))
		}
		for _, app := range apps {
			executables = append(executables, submenu(app.Path, a.appInspectionActions(app)...))
		}
		actions = append(actions, submenu(locales.HttpsInspectionByExecutable(), executables...))
	}
	return append(append([]action{
		a.focusAction(focusStep{kind: focusApp, value: name}).in("open"),
		do("https.rules", locales.ViewHttpsRules(), func() { a.sslOpen = true }).in("open"),
	}, actions...),
		do("collection.from-app", locales.CreateCollection(), func() { a.openCollectionWizard(a.collectionScope("", name)) }).in("edit"),
		do("collection.record-app", locales.RecordIntoCollection(), func() { a.openCollectionRecording("", "", name) }).in("edit"),
		do("dns.map-client", locales.MapHostFor(name), func() { a.openDNSRule("", name) }).in("edit"),
	)
}

func (a *app) collectionsMenu(m *ui.Menu) { actionMenu(m, a.collectionsActions()) }

// collectionsActions are the Collections header's: importing, the tools that
// run requests, API contracts, and the stores requests draw on.
func (a *app) collectionsActions() []action {
	return []action{
		do("collection.import", locales.ImportText(), a.openImportCenter),
		do("collection.export", locales.ExportCenter(), func() { a.exportCenterOpen = true }),
		do("collection.record", locales.RecordIntoCollection(), func() { a.openCollectionRecording("", "", "") }).in("run"),
		do("environment.manage", locales.Environments(), a.openVars).in("run"),
		do("history.show", locales.RunsPage(), a.showRunRecords).in("run"),
		do("runner.open", locales.Runner(), a.openRunner).in("run"),
		do("runner.report", locales.RunReport(), a.openRunReport).in("run"),
		do("api.new", locales.NewApiContract(), func() {
			a.newAPI()
		}).in("api"),
		do("api.import-openapi", locales.ImportOpenapi(), a.importOpenAPI).in("api"),
		do("api.generate", locales.GenerateApiFromCollection(), a.openAPIGeneration).
			when(len(a.requests) > 0, locales.SaveARequestToA()).in("api"),
	}
}

// showRunRecords shows every run record in the content area.
func (a *app) showRunRecords() {
	a.experiments.scope, a.experiments.draftKey, a.experiments.assetID = nil, "", ""
	a.experiments.resetFilters()
	a.openPageTab(pageRuns, tabOpen{})
}

// captureCard is the rich tip of a captured row: the request line as its
// title, what came back as one line of meta, and the full address and the
// client below it. The table's columns cut a long URL; the card does not.
func captureCard(f flow) uikit.HoverCard {
	title := f.method + " " + cmp.Or(f.path, "/")
	if f.kind == "connect" {
		title = "CONNECT " + f.host
	}
	var meta []string
	switch {
	case f.conn.error != "":
		meta = append(meta, locales.Failed())
	case f.kind == "connect" && f.status > 0:
		meta = append(meta, locales.Tunnel())
	case f.status > 0:
		meta = append(meta, strings.TrimSpace(strconv.Itoa(f.status)+" "+http.StatusText(f.status)))
	default:
		meta = append(meta, locales.NoResponse())
	}
	if f.millis > 0 {
		meta = append(meta, fmt.Sprintf("%d ms", f.millis))
	}
	if f.bytes > 0 {
		meta = append(meta, humanBytes(f.bytes))
	}
	rows := []uikit.HoverCardRow{{Key: "URL", Value: f.url}}
	if f.host != "" {
		rows = append(rows, uikit.HoverCardRow{Key: "Host", Value: f.host})
	}
	if f.process != "" {
		rows = append(rows, uikit.HoverCardRow{Key: locales.Client(), Value: f.process})
	}
	if f.conn.error != "" {
		message := f.conn.error
		if f.conn.errorStage != "" {
			message = f.conn.errorStage + ": " + message
		}
		rows = append(rows, uikit.HoverCardRow{Key: locales.ProblemError(), Value: message})
	}
	return uikit.NewHoverCard(title, strings.Join(meta, " · "), rows)
}

type emptyCaptureKey struct {
	count                                          int
	problem, note, detail, addr, err               string
	failure, restore, running, unavailable, paused bool
	cleared, guide                                 bool
}

func (a *app) emptyCaptureState(view *captureView) emptyCaptureKey {
	key := emptyCaptureKey{count: len(a.flows), problem: cmp.Or(a.queryProblem, a.searchProblem), err: a.errText, cleared: a.captureCleared, guide: a.guide,
		unavailable: a.srv == nil, running: a.srv != nil && a.srv.Running(), paused: a.recordingPaused}
	if key.running {
		key.addr = a.srv.Addr()
	}
	if a.views.split {
		key.problem = cmp.Or(view.queryProblem, view.searchProblem)
		key.restore = view.canRestoreMatch(view.captureConditions)
	} else {
		view = a.views.activeView()
		key.restore = view.canRestoreMatch(conditionsOf(a))
	}
	if view != nil {
		key.note, key.failure = bodySearchStatus([]*captureView{view})
		key.detail = bodySearchDetail([]*captureView{view})
	}
	return key
}

// tableFor draws the list of one capture group. In a split the group's own
// rows decide between the list and its empty state, even when the app's
// mirror belongs to the other group.
func (a *app) tableFor(view *captureView, region ui.Reader[ui.Size]) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.Show(derive(func() bool {
		if a.views.split {
			return len(view.visible) == 0
		}
		return len(a.visible) == 0
	}),

		func() {
			a.emptyCapture(t, view)
		}, func() {
			a.trafficTableFor(t, view, region)
		})
}

// Each group can be much narrower than the window, especially in a split.
func capturePrompt(t *ui.Theme, title, hint string, actions func()) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		uikit.Heading(title).Style(style.TextAlign(style.Center))
		if hint != "" {
			uikit.Hint(hint).Style(style.TextAlign(style.Center))
		}
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Justify(style.Center)).Children(actions)
	})
}

// emptyCapture says why the list has no rows and offers what can change that.
// It is made again only as its reasons change: a tick that changes none of
// them, as the search field's blur under a press on one of its buttons,
// must not take the button away before the press is released.
func (a *app) emptyCapture(t *ui.Theme, view *captureView) {
	ui.DynamicOn(derive(func() emptyCaptureKey { return a.emptyCaptureState(view) }).Get, func(key emptyCaptureKey) {
		if key.count > 0 || key.problem != "" {
			note, failure := key.note, key.failure
			title := locales.NoMatchingRequests()
			hint := locales.HiddenByFilters(key.count)
			if note != "" {
				title, hint = locales.SearchingBodiesTitle(), locales.ResultsNotFinal()
				if failure {
					title, hint = locales.NoMatchesSearchable(), locales.SearchSomeBodiesIncomplete()
				}
			}
			if key.problem != "" {
				title, hint = locales.InvalidSearchPattern(), key.problem
			}
			capturePrompt(t, title, hint, func() {
				if note != "" {
					color := style.Palette.TextMuted
					if failure {
						color = style.Palette.Warning
					}
					uikit.Tip(uikit.Body(note).Style(style.TextColor(color)), key.detail)
				}
				// Prefer repairing the query, then the last useful scope. A search
				// still reading bodies should not encourage clearing its filters.
				button := uikit.PrimaryButton
				if key.problem != "" {
					button(locales.EditCaptureSearch()).OnClick(a.groupAction(view, func() { a.search.Focus() }))
					button = uikit.SecondaryButton
				}
				if (note == "" || failure) && key.restore {
					button(locales.RestoreMatchingFilters()).OnClick(a.groupAction(view, func() { a.views.restoreMatch(a) }))
					button = uikit.SecondaryButton
				}
				if note != "" {
					button = uikit.SecondaryButton
				}
				button(locales.ShowAllRequests()).OnClick(a.groupAction(view, func() { a.views.resetFilters(a) }))
				uikit.SecondaryButton(locales.EditFilters()).OnClick(a.groupAction(view, a.openFilter))
			})
			return
		}
		if key.running && key.paused {
			capturePrompt(t, locales.RecordingPaused(), locales.PausedCaptureHint(), func() {
				uikit.PrimaryButton(locales.ResumeCapture()).OnClick(act(func() { a.setRecordingPaused(false) }))
			})
			return
		}
		if key.unavailable && key.err != "" {
			// The callout above keeps the startup error in full. The empty
			// state says what it means and offers the one way forward that
			// can still work: the diagnostics page.
			uikit.EmptyState(locales.ProxyCouldntStart(), "", func() {
				ui.Column().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					uikit.Tip(uikit.Mono(a.errText).Style(style.FontSize(uikit.Scaled(uikit.TextMeta)), style.SingleLine(true), style.MaxWidth(560), style.Ellipsis("…")), a.errText)
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Justify(style.Center)).Children(func() {
						uikit.PrimaryButton(locales.DiagnoseCapture()).OnClick(act(func() { a.openDiagnostics(nil, diagnoseMac) }))
						uikit.Tip(uikit.SecondaryButton(locales.SetUpAClient()), locales.CopyAProcessScopedProxy()).OnClick(act(a.openClientSetup))
					})
				})
			})
			return
		}
		if !key.running {
			capturePrompt(t, locales.CaptureIsStopped(), "", func() {
				uikit.PrimaryButton(locales.StartCapture()).Disabled(key.unavailable).OnClick(func() {
					go guarded(func() { a.startCapture() })
				})
				uikit.Tip(uikit.SecondaryButton(locales.SetUpAClient()), locales.CopyAProcessScopedProxy()).OnClick(act(a.openClientSetup))
			})
			return
		}
		title, hint := locales.ConnectClientToCapture(), locales.ListeningNoRequests(key.addr)
		setup := uikit.PrimaryButton
		if key.cleared {
			title, hint = locales.WaitingAfterClear(), locales.ListeningAddr(key.addr)
			setup = uikit.SecondaryButton
		}
		capturePrompt(t, title, hint, func() {
			uikit.Tip(setup(locales.SetUpAClient()), locales.CopyAProcessScopedProxy()).OnClick(act(a.openClientSetup))
			uikit.SecondaryButton(locales.OpenPlayground()).OnClick(act(a.openPlayground))
			if key.cleared && key.guide {
				uikit.LinkButton(locales.ShowSetupGuide()).OnClick(act(a.openGuide))
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Wrap(true)).Children(func() {
				uikit.Meta(locales.RequestStillMissing())
				uikit.LinkButton(locales.DiagnoseCapture()).OnClick(act(func() { a.openDiagnostics(nil, diagnoseMac) }))
			})
		})
	})
}

// trafficTableKey is what the table is made for: the room that decides
// which columns fit, and the columns the header menu added, hid or brought
// back.
type trafficTableKey struct {
	fit   int
	shape string
	mode  trafficMode
	owner *captureView
}

// trafficTableFor draws the traffic table of one capture group, whose view it
// keeps through the width-triggered rebuilds below.
func (a *app) trafficTableFor(t *ui.Theme, view *captureView, region ui.Reader[ui.Size]) {
	c := ui.Current()
	size := c.Size()
	room := func(w float32) float32 {
		// The sidebar steps aside in a narrow window, as sidebarShown says:
		// subtracting it anyway measured room the list never had.
		if a.sidebarShown() {
			w -= a.sidebarWidth + 6
		}
		if a.workbench.sideBySide {
			w = w * a.workbench.sidePercent / 100
		}
		return w
	}
	// Each group's region survives rebuilding its rows. Only rebuild when
	// the measured width crosses a column or density boundary.
	region = a.workbench.layoutSize(region)
	fit := func() int {
		width := region.Get().Width
		if width <= 1 {
			width = room(size.Get().Width)
		}
		fit := 0
		for _, threshold := range columnRoom {
			if width >= uikit.Scaled(float32(threshold)) {
				fit = max(fit, threshold)
			}
		}
		if width >= uikit.Scaled(800) {
			return max(fit, 800)
		}
		if width >= uikit.Scaled(560) {
			return max(fit, 560)
		}
		return fit
	}
	// The columns the header menu adds, hides or brings back are the table's
	// shape, not a value in it: making it again is how a column appears or
	// goes. Order and widths are the layout signal's, below, so they need no
	// rebuild.
	shape := func() string {
		var b strings.Builder
		for _, cc := range a.customColumns {
			b.WriteString(cc.id())
			b.WriteByte(0)
		}
		b.WriteByte(1)
		for _, id := range a.hiddenColumns {
			b.WriteString(id)
			b.WriteByte(0)
		}
		b.WriteByte(1)
		for _, id := range a.shownColumns {
			b.WriteString(id)
			b.WriteByte(0)
		}
		return b.String()
	}
	current := func() *captureView {
		if a.views.split {
			return view
		}
		return a.views.activeView()
	}
	ui.DynamicOn(derive(func() trafficTableKey {
		owner := current()
		if owner != nil && owner.traffic.mode != (trafficMode{}) {
			return trafficTableKey{owner: owner, mode: owner.traffic.mode, fit: fit()}
		}
		return trafficTableKey{fit: fit(), shape: shape()}
	}).Get, func(key trafficTableKey) {
		a.trafficTableAt(t, key.fit, current())
	})
}

// trafficTableAt builds the table with the columns the room at build time
// leaves.
func (a *app) trafficTableAt(t *ui.Theme, width int, view *captureView) {
	cols := []ui.TableColumn{
		// The number names the row, so it keeps the left edge: the marker
		// for a chosen row sits on it and no column can take its place.
		{ID: "id", Title: "#", Width: 48, Fixed: true, Sortable: true},
		{ID: "ssl", Title: locales.Ssl(), Width: 40},
		{ID: "status", Title: locales.Status(), Width: 72, Sortable: true},
		{ID: "method", Title: locales.Method(), Width: 80, Sortable: true},
		{ID: "host", Title: locales.Host(), Width: 160, Sortable: true},
		// Leave a readable path after the markers and cell padding.
		{ID: "url", Title: locales.Path(), MinWidth: uikit.WidthNarrow, Sortable: true},
		{ID: "client", Title: locales.Client(), Width: 120, Sortable: true},
		{ID: "remote", Title: locales.RemoteIp(), Width: 124, Sortable: true},
		{ID: "duration", Title: locales.Duration(), Width: 92, Align: style.End, Sortable: true},
		{ID: "latency", Title: locales.Latency(), Width: 84, Align: style.End, Sortable: true},
		{ID: "reqtime", Title: locales.RequestTime(), Width: 100, Align: style.End, Sortable: true},
		{ID: "restime", Title: locales.ResponseTime(), Width: 112, Align: style.End, Sortable: true},
		{ID: "size", Title: locales.Size(), Width: 78, Align: style.End, Sortable: true},
		{ID: "ressize", Title: locales.SizeDecoded(), Width: 130, Align: style.End, Sortable: true},
		{ID: "reqwire", Title: locales.RequestSize(), Width: 110, Align: style.End, Sortable: true},
		{ID: "reqsize", Title: locales.RequestSizeDecoded(), Width: 170, Align: style.End, Sortable: true},
		{ID: "comment", Title: locales.Comment(), Width: 160, Sortable: true},
		{ID: "tools", Title: "", Width: 30},
		{ID: "captured", Title: locales.Time(), Width: 84, Sortable: true},
	}
	// Keep a readable path between host and client. Admit one secondary
	// column at a time, leaving about 210 points for the path at full size.
	cols = slices.DeleteFunc(cols, func(col ui.TableColumn) bool {
		if !a.columnShown(col.ID) {
			return true
		}
		return width < columnRoom[col.ID] && !slices.Contains(a.shownColumns, col.ID)
	})
	// A wider text needs wider columns: the widths above are the ones the
	// usual size needs, and everything that fits or does not fit is measured in
	// the same units as the text.
	for i := range cols {
		if width < 800 {
			switch cols[i].ID {
			case "status":
				cols[i].Width = 64
			case "method":
				cols[i].Width = 72
			case "host":
				cols[i].Width = 116
				if width < 560 {
					cols[i].Width = 104
				}
			case "client":
				cols[i].Width = 92
			case "duration":
				cols[i].Width = 80
			}
		}
		if cols[i].Width > 0 {
			cols[i].Width = uikit.Scaled(cols[i].Width)
		}
		if cols[i].MinWidth > 0 {
			cols[i].MinWidth = uikit.Scaled(cols[i].MinWidth)
		}
	}
	for _, cc := range a.customColumns {
		if !a.columnShown(cc.id()) {
			continue
		}
		w := float32(150)
		if cc.derived() {
			w = 240
		}
		cols = append(cols, ui.TableColumn{ID: cc.id(), Title: cc.title(), Width: w, Sortable: true})
	}
	// One column takes the room the others leave, so the rows end at the
	// list's edge whatever is shown: the address does, and when it is hidden
	// the last column that can give does.
	if !slices.ContainsFunc(cols, func(col ui.TableColumn) bool { return col.Width == 0 && !col.Fixed }) {
		for i := len(cols) - 1; i >= 0; i-- {
			if !cols[i].Fixed {
				cols[i].Width = 0
				break
			}
		}
	}
	remoteShown := slices.ContainsFunc(cols, func(col ui.TableColumn) bool { return col.ID == "remote" })
	inlineHost := a.columnShown("host") && !slices.ContainsFunc(cols, func(col ui.TableColumn) bool { return col.ID == "host" })
	cols = append(cols, ui.TableColumn{Title: "", ID: "filler", Width: 14, Fixed: true})
	// The table chooses by flow id, so the choice survives a sort or a filter;
	// the app keeps the row it is on, which follows the id both ways. In a
	// split each group owns its choice and order rather than the app's mirror.
	row, id, sortPtr := &a.picked, &a.pickedID, &a.sort
	// The rows a table shows are its group's own: in a split the app's mirror
	// belongs to whichever group was built last, and the table's bindings run
	// after that pass.
	visible := func() []int { return a.visible }
	chosen := a.chosen
	if a.views.split && view != nil {
		row, id, sortPtr = &view.picked, &view.pickedID, &view.sort
		visible = func() []int { return view.visible }
		if view.chosen != nil {
			chosen = view.chosen
		}
	}
	picked := ui.NewSignal(*id)
	ui.Watch(observeValue(func() int { return *id }).Get, func(v, _ int) { picked.Set(v) })
	ui.Watch(picked.Get, func(v, _ int) {
		if *id == v || v < 0 {
			return
		}
		*id = v
		*row = -1
		for i, at := range visible() {
			if at >= 0 && at < len(a.flows) && a.flows[at].id == v {
				*row = i
				break
			}
		}
		changed()
	})
	if view != nil && view.traffic.mode != (trafficMode{}) {
		a.trafficList(t, view, visible, picked, chosen, width)
		return
	}
	// Order and widths are the table's, kept in a signal: the user's drags
	// and sorts write it, and the app writes the layout it saved.
	layout := ui.NewSignalFunc(a.columns, ui.TableLayout.Equal)
	ui.WatchFunc(collectionValues(func() ui.TableLayout { return a.columns }), func(l, _ ui.TableLayout) {
		if !l.Equal(layout.Peek()) {
			layout.Set(l)
		}
	}, ui.TableLayout.Equal)
	// Keep the selected exchange distinct from hover even when keyboard
	// focus moves to the inspector. Leave the status ink readable on both.
	selectionTheme := uikit.ListTheme(t, true)
	pal := uikit.Colors(t)
	selectionTheme.SurfacePressed = pal.Foreground.Alpha(0.06)
	selectionTheme.SurfaceHover = pal.Foreground.Alpha(0.04)
	// Table's built-in row minimum is eight spacing units and its cells pad
	// 1.5 units around 15px lines. Scope the 3px unit here only: 24px rows
	// without shrinking the rest of the application.
	selectionTheme.Spacing = 3
	// No rules inside the list: the header's columns are told apart by the
	// grip under the pointer, not by a line at rest. The header keeps its
	// own edge below it, drawn per cell.
	selectionTheme.Border = style.Color{}
	ui.Themed(selectionTheme).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		order := observeField(&a.rowOrderVersion)
		table := ui.Table(func() []int {
			order.Get()
			return visible()
		}, func(at int) int {
			if at < 0 || at >= len(a.flows) {
				return at
			}
			return a.flows[at].id
		}, cols, func(at, col int) {
			id := 0
			if at >= 0 && at < len(a.flows) {
				id = a.flows[at].id
			}
			a.captureCell(t, view, cols, remoteShown, inlineHost, at, col, id)
		})
		table.Select(picked).SelectMany(chosen)
		// A press on a group's table gives that group the keyboard, even when
		// it presses the row already chosen there: no choice signal changes
		// then, so the focus itself must move the app's mirrored group.
		// A row reads as the request it is: its number, answer and method,
		// then the address reached. MyGo 1.0 names rows through RowLabel
		// rather than joining their cells, as 0.11 did.
		table.RowLabel(func(at int) string {
			// The item is the flow's index, not its place in the list: the
			// two groups of a split read their labels after another group's
			// rows have taken the app's mirrors.
			if at < 0 || at >= len(a.flows) {
				return ""
			}
			f := a.flows[at]
			url := f.url
			if url == "" {
				url = f.host + f.path
			}
			return fmt.Sprintf("%d %d %s %s", f.id, f.status, f.method, url)
		})
		// Enter on a row puts the keyboard in the inspector, where the
		// exchange is read.
		table.OnActivate(func(int) { a.workbench.inspector.Focus() })
		table.Rows.FollowEnd()
		table.Columns(layout)
		table.Sort(a.sortSignal(sortPtr))
		table.OnChange(func() {
			// A range change fires before the picked watcher runs. Let that
			// watcher tick: choosePicked would otherwise put the old end
			// back into a shrinking range and discard the rest.
			if picked.Peek() != *id {
				return
			}
			// A drag or a sort is the table's change: copy the layout back
			// then, not every tick.
			a.columns = layout.Peek()
			a.columnsDirty = false
			changed()
		})
		table.HeaderMenu(func(m *ui.Menu, col int) {
			id := ""
			if col >= 0 && col < len(cols) {
				id = cols[col].ID
			}
			actionMenu(m, a.columnActions(id, cols))
		})
		// The whole cell, padding included, opens the row's menu: the text of
		// a few columns used to be the only place that took a right-click, so
		// every other column and the space beside the text opened nothing.
		table.CellMenu(func(m *ui.Menu, row, col int) {
			if row < 0 || row >= len(a.flows) {
				return
			}
			cell := ""
			if col >= 0 && col < len(cols) {
				cell = cols[col].ID
			}
			actionMenu(m, a.flowActionsForCell(a.flows[row], cell))
		})
		table.HeaderCell(func(cell ui.Element, col int) {
			cell.DrawOver(func(p *ui.Painter, r ui.Rect) {
				// The table scopes a theme with no Border, so the edge names the
				// window's own: the header keeps its rule while rows scroll under it.
				p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, uikit.P.Border, 0)
			})
		})
		table.Style(style.Grow(1), style.MinHeight(0))
		table.Label(locales.CapturedRequests())
		// The rows take the keyboard, and scroll: a table's outer box is not
		// a stop of Tab, and a key goes from the focused element up, never
		// into the rows below it. The rows share the table's name, so the
		// focused list is still announced as the captured requests.
		table.Rows.Label(locales.CapturedRequests())
		table.Rows.Ref(&a.captureTable)
		// The view keeps its rows for the focus a click gives it and for
		// the scroll a reveal asks for; a split's groups each keep their own.
		if view != nil {
			// A group's first measured width can replace its focused rows.
			if ui.Untrack(view.list.Focused) {
				table.Rows.Focus()
				table.Rows.ScrollTo(*row, 0)
			}
			view.list, view.rows = table.Rows.Element, table.Rows
		}
	})
}

// sortSignal is the table's order: the app's, or a group's in a split, and
// written back as the user sorts.
func (a *app) sortSignal(order *ui.SortOrder) *ui.Signal[ui.SortOrder] {
	sig := ui.NewSignal(*order)
	ui.Watch(observeValue(func() ui.SortOrder { return *order }).Get, func(v, _ ui.SortOrder) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ ui.SortOrder) {
		if *order == v {
			return
		}
		*order = v
		changed()
	})
	return sig
}

// captureCell draws one cell of the traffic table. It is made again as the
// flow behind its row changes, which happens while a capture streams.
func (a *app) captureCell(t *ui.Theme, view *captureView, cols []ui.TableColumn, remoteShown, inlineHost bool, at, col, id int) {
	if at < 0 || at >= len(a.flows) || col < 0 || col >= len(cols) {
		return
	}
	state := a.observeCaptureRow(&a.flows[at])
	// Body columns can receive a replacement source or an answer without
	// changing the captured exchange. Only their own cells follow the job.
	var derived ui.Reader[columnDisplay]
	if cc, ok := a.customColumnAt(cols[col].ID); ok && cc.derived() {
		derived = a.observeColumn(id, cc.id())
	}
	var location ui.Reader[captureHit]
	if cols[col].ID == "url" {
		location = a.views.observeHit(view, id)
	}
	ui.Dynamic(func() {
		marks := state.Get()
		// A split's other group shows its own rows: this cell belongs to the
		// flow it was made for, and keeps what it shows until that row is
		// the one at its place again.
		if at < 0 || at >= len(a.flows) || a.flows[at].id != id {
			return
		}
		f := a.flows[at]
		// The 12 pt faces sit a point below the badge digits and client icon.
		line := style.Of(style.Height(15), style.FixedLineHeight(15), style.SingleLine(true), style.Margin(-1, 0, 1, 0))
		text := func(s string) ui.Element {
			return uikit.Mono(s).Style(line, style.FontFeatures("tnum"))
		}
		// Facts beside the request: its number, host, client, timing and size.
		quiet := func(s string) ui.Element {
			return text(s).Style(style.TextColor(style.Palette.TextMuted))
		}
		// What a person reads as a name rather than as wire data: the host,
		// the client, the path and a note keep the interface font, as the
		// sidebar does. Mono is for the numbers a reader compares down a
		// column, and for code.
		plain := func(s string) ui.Element {
			return uikit.Hint(s).Style(line)
		}
		named := func(s string) ui.Element {
			return uikit.Small(s).Style(line)
		}
		switch cols[col].ID {
		case "id":
			quiet(strconv.Itoa(f.id))
		case "ssl":
			if !f.secure() {
				quiet("—")
				return
			}
			uikit.Tip(ui.Row().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center)), securityNote(f)).Children(func() {
				ui.Icon(lockIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.Text))
			})
		case "method":
			uikit.CardTip(named(f.method), captureCard(f))
		case "host":
			uikit.CardTip(plain(f.host).Style(style.MinWidth(0), style.Ellipsis("…")).TruncateMiddle(), captureCard(f))
		case "remote":
			a.remoteCell(t, f, quiet)
		case "url":
			hit := location.Get()
			row := ui.Row().Style(style.MinWidth(0), style.Grow(1), style.Gap(t.Space(uikit.SpaceXS)))
			row.Children(func() {
				var pathMatch string
				if hit.field == "url" {
					pathMatch = hit.term
				} else if hit.term != "" {
					field := hit.field
					switch field {
					case "request.body":
						field = locales.RequestBody()
					case "response.body":
						field = locales.ResponseBody()
					}
					uikit.Badge(field, uikit.Colors(t).Primary).Style(style.FixedLineHeight(uikit.HeightBadge))
					uikit.Meta(hit.term).Style(style.TextColor(t.Text), style.Background(uikit.Colors(t).Warning.Alpha(0.25)), style.MaxWidth(uikit.WidthNarrow), style.SingleLine(true), style.Ellipsis("…"))
				}
				glyph := func(icon *ui.SVG) ui.Element {
					return uikit.Glyph(icon).Style(style.Width(uikit.IconMark), style.Height(uikit.IconMark))
				}
				if marks.edited {
					uikit.Tip(glyph(lucide.Pencil()).Label(locales.Edited()), locales.EditedInTheInspectorThe())
				}
				if marks.resent {
					uikit.Tip(glyph(lucide.Redo2()).Label(locales.ResentInInspector()), locales.ResentInInspector())
				}
				if f.pinned {
					uikit.Tip(glyph(pinIcon).Label(locales.Pinned()), locales.Pinned())
				}
				if f.color != "" {
					if dot, ok := highlightColor(f.color); ok {
						label := locales.Mark() + " · " + optionLabel(f.color)
						uikit.Tip(ui.Box().Style(style.Width(8), style.Height(8), style.Radius(uikit.RadiusControl), style.Background(dot)).Label(label), label)
					}
				}
				if f.kind == "connect" {
					// A tunnel has no path. Keep its destination in compact lists.
					if inlineHost {
						uikit.CardTip(named(f.host), captureCard(f))
					}
					return
				}
				if f.note != "" {
					uikit.Tip(glyph(noteIcon).Label(locales.Note()), f.note)
				}
				if did := changedByRules(f); did != "" {
					uikit.Tip(glyph(rulesIcon).Style(style.TextColor(uikit.Colors(t).Info)).Label(locales.ChangedByRuleTip()), locales.ChangedByRuleTip()+"\n"+did)
				}
				if f.dns != "" && !remoteShown {
					uikit.Tip(glyph(hostsIcon).Label(mappedBadgeLabel(f)), mappedBy(f))
				}
				path := cmp.Or(f.path, "/")
				if pathMatch != "" {
					if inlineHost || !strings.Contains(strings.ToLower(path), pathMatch) {
						path = cmp.Or(f.url, f.host+path)
					}
					lower := strings.ToLower(path)
					if at := strings.Index(lower, pathMatch); at >= 0 {
						end := at + len(pathMatch)
						if lower != path && utf8.RuneCountInString(path) != len(path) {
							// Lowercasing can change the byte width of a rune.
							runes := []rune(path)
							at = len(string(runes[:utf8.RuneCountInString(lower[:at])]))
							end = len(string(runes[:utf8.RuneCountInString(lower[:end])]))
						}
						label := ui.Spans([]ui.Span{
							{Text: path[:at]}, {Text: path[at:end], Style: style.Background(uikit.Colors(t).Warning.Alpha(0.25))}, {Text: path[end:]},
						}).Label(f.host+f.path).Style(style.FontSize(uikit.Scaled(uikit.TextSmall)), line, style.MinWidth(0), style.Ellipsis("…"), style.Strikethrough(f.strike)).TruncateMiddle()
						uikit.CardTip(label, captureCard(f))
						return
					}
				}
				name, _, _ := strings.Cut(path, "?")
				detail := path[len(name):]
				if inlineHost && f.host != "" {
					// Without a Host column the destination must survive truncation too.
					label := ui.Spans([]ui.Span{
						{Text: name},
						{Text: detail + "  ·  " + f.host, Style: style.TextColor(style.Palette.TextMuted)},
					}).Label(f.host+f.path).Style(style.FontSize(uikit.Scaled(uikit.TextSmall)), line,
						style.MinWidth(0), style.Ellipsis("…"), style.Strikethrough(f.strike)).TruncateMiddle()
					uikit.CardTip(label, captureCard(f))
					return
				}
				// Give the path first claim on the column. A long query must not
				// push the endpoint out of the middle-truncated text.
				label := ui.Row().Label(f.host+f.path).Style(style.MinWidth(0), style.Grow(1))
				uikit.CardTip(label, captureCard(f)).Children(func() {
					named(name).Style(style.MinWidth(0), style.Ellipsis("…"), style.Strikethrough(f.strike)).TruncateMiddle()
					if detail != "" {
						named(detail).Style(style.Basis(0), style.Grow(1), style.MinWidth(0), style.Ellipsis("…"), style.TextColor(style.Palette.TextMuted), style.Strikethrough(f.strike))
					}
				})
			})
		case "status":
			if f.conn.error == "" && f.kind == "connect" && f.status < 400 {
				// A tunnel that opened has no status of its own: the lock
				// says what the row is, and the card says how the setup
				// went. One that never opened keeps its number, so a refused
				// tunnel does not read as a working one.
				uikit.CardTip(ui.Row().Style(style.Grow(1), style.Align(style.Center)).Children(func() {
					uikit.Glyph(lockIcon)
				}), captureCard(f)).Label(locales.TunnelTooltip(f.status))
				return
			}
			label := strconv.Itoa(f.status)
			ink := uikit.ClassifyStatus(f.status).Ink(t)
			quietStatus := f.conn.error == "" && f.status >= 200 && f.status < 400
			if f.conn.error != "" {
				label, ink = locales.Failed(), t.Danger
			} else if f.status == 0 {
				label = "—"
			} else if quietStatus {
				ink = t.TextMuted
			}
			badge := uikit.Badge(label, ink).Style(style.FixedLineHeight(uikit.HeightBadge))
			if quietStatus {
				badge.Style(style.Background(style.Transparent))
			}
			uikit.CardTip(badge, captureCard(f))
		case "client":
			if src, ok := a.clientIcon(f.process, f.processPath); ok {
				ui.Image(func() ui.ImageSource { return src }).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
			} else {
				clientBadge(f.process)
			}
			plain(f.process).Style(style.Padding(0, 0, 0, t.Space(uikit.SpaceM)))
		case "duration":
			durationCell(t, f.millis, quiet)
		case "latency":
			timeCell(quiet, f.latencyMillis)
		case "reqtime":
			timeCell(quiet, f.requestMillis)
		case "restime":
			timeCell(quiet, f.responseMillis)
		case "size":
			quiet(humanBytes(f.bytes))
		case "ressize":
			quiet(humanBytes(f.resSize))
		case "reqwire":
			quiet(humanBytes(f.wireSize()))
		case "reqsize":
			quiet(humanBytes(f.reqSize))
		case "comment":
			if f.note == "" {
				quiet("—")
				return
			}
			uikit.Tip(plain(f.note).Style(style.TextColor(style.Palette.Text)), f.note)
		case "tools":
			if len(f.actions) == 0 {
				quiet("—")
				return
			}
			uikit.Tip(ui.Row().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center)), strings.Join(f.actions, "\n")).Children(func() {
				uikit.Glyph(toolsIcon)
			})
		case "captured":
			at := "—"
			if !f.at.IsZero() {
				at = f.at.Local().Format("15:04:05")
			}
			quiet(at)
		default:
			cc, ok := a.customColumnAt(cols[col].ID)
			if !ok {
				return
			}
			var value string
			if derived != nil {
				cell := derived.Get()
				if cell.pending {
					uikit.Tip(quiet("…"), locales.ReadingRetainedBody())
					return
				}
				if cell.problem != "" {
					uikit.Tip(quiet(locales.Unavailable()), cell.problem)
					return
				}
				value = cell.value
			} else {
				value = cc.value(f)
			}
			if value == "" {
				quiet("—")
				return
			}
			cell := uikit.Tip(text(value).Style(style.TextColor(style.Palette.Text)), value)
			if cc.header() {
				uikit.ContextMenu(cell, func(m *ui.Menu) {
					values := cc.headerValues(f)
					selected := value
					if cc.Source != sourceHeader && len(values) > 1 {
						selected = "" // The cell joins several lines, not a single exact value.
					}
					a.headerFilterMenu(m, cc, selected, values)
				})
			}
		}
	})
}

var noteIcon = lucide.MessageSquare()

// timeCell shows a measured phase, or a dash when the capture has none.
func timeCell(number func(string) ui.Element, phase func() (int, bool)) {
	millis, ok := phase()
	if !ok {
		number("—")
		return
	}
	number(fmt.Sprintf("%d ms", millis))
}

// millisOrZero is a phase's duration for sorting, zero when it has none.
func millisOrZero(phase func() (int, bool)) int {
	millis, _ := phase()
	return millis
}

// secureRank sorts the SSL column: plaintext first, then TLS.
func secureRank(f flow) int {
	if f.secure() {
		return 1
	}
	return 0
}

// securityNote says how a row was encrypted, for the SSL column's tooltip.
func securityNote(f flow) string {
	if !f.secure() {
		return locales.NotEncrypted()
	}
	parts := []string{locales.Encrypted()}
	for _, detail := range []string{f.conn.tls, f.conn.cipher, f.conn.certCN} {
		if detail != "" {
			parts = append(parts, detail)
		}
	}
	return strings.Join(parts, " · ")
}

// remoteCell is the address a request reached; one a Host profile mapped
// is in the accent color, and says which profile and line did it.
func (a *app) remoteCell(t *ui.Theme, f flow, quiet func(string) ui.Element) {
	if f.dns == "" {
		quiet(cmp.Or(f.conn.remote, "—"))
		return
	}
	accent := uikit.Colors(t).Primary
	ip := f.conn.remote
	if _, mapped, ok := strings.Cut(f.dns, " → "); ok && ip == "" {
		ip = mapped
	}
	uikit.Tip(ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)), mappedBy(f)).Label(mappedBadgeLabel(f)).Children(func() {
		quiet(ip).Style(style.TextColor(accent))
		ui.Box().Style(style.Width(5), style.Height(5), style.Radius(uikit.RadiusControl), style.Background(accent))
	})
}

// mappedBy says which Host profile sent a request elsewhere.
func mappedBy(f flow) string {
	profile := hostProfileLabel(f.hostProfile)
	if profile == "" {
		return f.dns
	}
	return f.dns + " · " + profile
}

// mappedToLabel names where a mapping sent a request, and the profile that
// made it when that profile has a name.
func mappedToLabel(f flow) string {
	_, ip, _ := strings.Cut(f.dns, " → ")
	if ip == "" {
		ip = f.dns
	}
	if name := hostProfileName(f.hostProfile); name != "" {
		return locales.MappedTo(name, ip)
	}
	return locales.MappedToTarget(ip)
}

// mappedBadgeLabel is the table badge's name for a mapping: its profile and
// line, or the target alone when the profile was never named.
func mappedBadgeLabel(f flow) string {
	if profile := hostProfileLabel(f.hostProfile); profile != "" {
		return locales.MappedBy(profile)
	}
	_, ip, _ := strings.Cut(f.dns, " → ")
	if ip == "" {
		ip = f.dns
	}
	return locales.MappedToTarget(ip)
}

// slowMillis is where a request's duration turns amber in the table.
const slowMillis = 1000

func durationCell(t *ui.Theme, millis int, number func(string) ui.Element) {
	cell := number(fmt.Sprintf("%d ms", millis))
	if millis >= slowMillis {
		cell.Style(style.TextColor(t.Warning))
	}
}

// highlightColor is the color a flow is marked with.
func highlightColor(name string) (style.Color, bool) {
	for _, c := range uikit.MarkColors {
		if c.Name == name {
			return c.Color, true
		}
	}
	return style.Color{}, false
}

// markActions are the one-step marks for a selection: a color or None, a
// strikethrough toggle, and the note dialog. Pin and these act on the whole
// choice; each command is checked when every chosen row carries it.
func (a *app) markActions(flows []flow) []action {
	all := func(match func(flow) bool) bool {
		return len(flows) > 0 && !slices.ContainsFunc(flows, func(f flow) bool { return !match(f) })
	}
	actions := make([]action, 0, len(uikit.MarkColors)+3)
	for _, swatch := range uikit.MarkColors {
		color := swatch.Name
		actions = append(actions, do("flow.mark-"+strings.ToLower(color), optionLabel(color), func() { a.markFlows(flows, color) }).
			checked(checkbox(all(func(f flow) bool { return f.color == color }))).in("mark-colors"))
	}
	actions = append(actions,
		do("flow.mark-none", locales.None(), func() { a.markFlows(flows, "") }).
			checked(checkbox(all(func(f flow) bool { return f.color == "" }))).in("mark-colors"),
		do("flow.mark-strike", locales.Strikethrough(), func() { a.toggleStrikeFlows(flows) }).
			checked(checkbox(all(func(f flow) bool { return f.strike }))).in("mark"),
		do("flow.mark-note", locales.NoteEllipsis(), func() { a.openMarkFlows(flows) }).in("mark"),
	)
	return actions
}

// openMark fills the note dialog from one flow.
func (a *app) openMark(f flow) { a.openMarkFlows([]flow{f}) }

// openMarkFlows fills the note dialog from the rows it will annotate. The
// first row supplies the starting note; Save applies it to every row.
func (a *app) openMarkFlows(flows []flow) {
	if len(flows) == 0 {
		return
	}
	a.markIDs = annotationTargets(flows)
	a.markNote = flows[0].note
	a.markOpen = true
}

// markModal edits the note of the rows chosen when it opened.
func (a *app) markModal(t *ui.Theme) {
	open := bindField(&a.markOpen)
	uikit.Modal(open, locales.AddNote(), func() {
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(locales.AddNote())
			ui.ScrollView().Style(style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Meta(locales.NoteHint())
				uikit.TextArea(bindField(&a.markNote), locales.Note()).Style(style.Height(90), style.Radius(uikit.RadiusControl))
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Save()).OnClick(act(a.saveMark))
			})
		})
	})
}

// markFlows sets one color on every row of the selection, as Pin sets the
// pin: the whole choice, in one step.
func (a *app) markFlows(flows []flow, color string) {
	rows := a.annotationRows(annotationTargets(flows))
	if a.editAnnotations(rows, annotationEdit{color: &color}) > 0 {
		a.done(locales.Marked())
	}
}

// toggleStrikeFlows strikes the whole selection, or removes it when every row
// already carries it.
func (a *app) toggleStrikeFlows(flows []flow) {
	rows := a.annotationRows(annotationTargets(flows))
	strike := slices.ContainsFunc(rows, func(i int) bool { return !a.flows[i].strike })
	if a.editAnnotations(rows, annotationEdit{strike: &strike}) > 0 {
		a.done(locales.Marked())
	}
}

// saveMark writes the dialog's note onto every chosen flow.
func (a *app) saveMark() {
	rows := a.annotationRows(a.markIDs)
	a.markIDs = nil
	a.markOpen = false
	if a.editAnnotations(rows, annotationEdit{note: &a.markNote}) > 0 {
		a.done(locales.Marked())
	}
}

var infoIcon = lucide.Info()

// connectionView makes transport failures inspectable and copyable, including
// failures after a successful CONNECT but before any HTTP request was received.
func (a *app) connectionView(f flow) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		if f.conn.error != "" {
			uikit.Body(locales.StageFailed(cmp.Or(f.conn.errorStage, locales.Connection()))).Style(style.TextColor(style.Palette.Danger), style.Grow(1))
		} else {
			uikit.Hint(locales.ConnectionLogSnapshotAtCapture()).Style(style.Grow(1))
		}
		uikit.SecondaryButton(locales.CopyConnectionLog()).Disabled(f.conn.log == "").OnClick(func() {
			c.WriteClipboard(f.conn.log)
			a.done(locales.CopiedConnectionLog())
		})
	})
	if f.conn.error != "" {
		uikit.Tip(uikit.ErrorText(f.conn.error).Selectable().Style(style.MaxLines(3)), f.conn.error).Style(style.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM)))
	}
	if f.kind == "connect" {
		// What decides whether the next connection is decrypted: the tunnel's
		// own tab says what this one was, not what today's rules would do.
		trust, trustColor := a.certificateStatus(t)
		domain := locales.OffFor(hostOnly(f.host))
		if a.inspectionConfig().Decrypts(f.host) {
			domain = locales.OnFor(hostOnly(f.host))
		}
		app := locales.NoLocalExecutableWasRecorded()
		if filepath.IsAbs(f.processPath) {
			app = locales.OffFor(cmp.Or(f.process, filepath.Base(f.processPath)))
			if a.appInspectionEnabled(f.processPath) {
				app = locales.OnFor(cmp.Or(f.process, filepath.Base(f.processPath)))
			}
		}
		ui.Column().Style(style.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM))).Children(func() {
			field(t, locales.Decryption(), domain)
			field(t, locales.AppRule(), app)
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Padding(t.Space(uikit.SpaceHair), 0)).Children(func() {
				uikit.Meta(locales.Trust()).Style(style.Width(96))
				uikit.Tip(uikit.DataBody(trust).Style(style.TextColor(trustColor), style.Grow(1)), locales.SystemTrustIsNotProof())
			})
		})
	}
	log := cmp.Or(f.conn.log, locales.NoConnectionHistory())
	uikit.TextArea(ui.NewSignal(log), locales.ConnectionLog()).ReadOnly(true).Style(style.Font(uikit.FontMono), style.Grow(1), style.Width(style.Fill))
}

// connPanel is the connection behind a flow: who talked to the proxy, where it
// dialled, the addresses the name resolved to, and what TLS agreed on.
func (a *app) connPanel(t *ui.Theme, f flow) {
	cn := f.conn
	ui.Column().Style(style.Width(440), style.Gap(t.Space(uikit.SpaceHair)), style.Padding(t.Space(uikit.SpaceXS))).Children(func() {
		uikit.BodyStrong(locales.Connection()).Style(style.TextColor(style.Palette.Text), style.Padding(0, 0, t.Space(uikit.SpaceM), 0))
		field(t, locales.HttpVersion(), cn.proto)
		field(t, locales.Client(), cn.client)
		field(t, "Proxy", cn.proxy)
		field(t, "Upstream", cn.server)
		field(t, locales.RemoteIp(), cn.remote)
		if f.dns != "" {
			field(t, locales.HostProfile(), mappedBy(f))
		}
		if cn.error != "" {
			field(t, locales.FailedAt(), cn.errorStage+": "+cn.error)
		}
		if cn.flows > 0 {
			field(t, locales.ConnectionUse(), locales.RequestReused(cn.flows, fmt.Sprint(cn.reused)))
		}
		resolved := cn.resolved
		if resolved != "" {
			resolved = locales.ResolvedInMs(resolved, cn.lookupMs)
		}
		field(t, "Resolved", resolved)
		tls := cn.tls
		if cn.cipher != "" {
			if tls != "" {
				tls += " · "
			}
			tls += cn.cipher
		}
		field(t, "TLS", tls)
		cert := cn.certCN
		if cn.issuer != "" {
			cert = locales.IssuedBy(cert, cn.issuer)
		}
		if cn.certUntil != "" {
			cert += locales.UntilTime(cn.certUntil)
		}
		field(t, locales.DiagCertificate(), strings.TrimPrefix(cert, ", "))
	})
}

// field is one label and value of the connection panel, left out when the flow
// has nothing to say about it.
func field(t *ui.Theme, label, value string) {
	if value == "" {
		return
	}
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Padding(t.Space(uikit.SpaceHair), 0)).Children(func() {
		uikit.Meta(label).Style(style.Width(96))
		uikit.DataBody(value).Style(style.TextColor(style.Palette.Text), style.Grow(1))
	})
}

// headersView shows the request and the response headers row by row, each
// standard one with a note on what it is for, and the status line with what
// the code means.
// headerBlock is one side of the Headers tab: the line that starts the message
// and then its headers, sorted by name.
func (a *app) headerBlock(t *ui.Theme, title, line, note string, headers http.Header, raw string, trailers http.Header) {
	ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Background(uikit.Colors(t).Window)).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			uikit.Body(title).Style(style.FontWeight(500))
			ui.Spacer()
			if len(headers) > 0 {
				count := locales.RequestHeadersCount(len(headers))
				if title == "Response" {
					count = locales.ResponseHeadersCount(len(headers))
				}
				uikit.Meta(count)
			}
		})
		uikit.Tip(uikit.Meta(line).Selectable().Style(style.Font(uikit.FontMono), style.SingleLine(true)), strings.TrimSpace(line+"\n"+note))
	})
	ui.Divider()
	side := 0
	if title == "Response" {
		side = 1
	}
	ui.ScrollView().TrackScroll(a.headerScroll[side]).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		for i, block := range []http.Header{headers, trailers} {
			if i == 1 && len(block) > 0 {
				uikit.Label(locales.Trailers()).Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL), t.Space(uikit.SpaceM)), style.Width(style.Fill), style.Background(uikit.Colors(t).Window))
			}
			if i == 0 && len(block) == 0 {
				if raw == "" {
					uikit.Hint(locales.NoHeadersRecorded()).Style(style.Padding(t.Space(uikit.SpaceL)))
				} else {
					uikit.DataBody(raw).Selectable().Style(style.TextColor(style.Palette.Text), style.Padding(t.Space(uikit.SpaceL)))
				}
			}
			for _, key := range slices.Sorted(maps.Keys(block)) {
				value := strings.Join(block[key], "\n")
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Align(style.Start), style.Width(style.Fill)).Children(func() {
					uikit.Tip(uikit.Meta(key).Style(style.Font(uikit.FontMono), style.Width(124), style.SingleLine(true)), strings.TrimSpace(key+"\n"+headerDoc(key)))
					uikit.DataBody(value).Selectable().Style(style.TextColor(style.Palette.Text), style.Grow(1))
				})
				ui.Divider().Style(style.Background(t.Border.Alpha(0.45)))
			}
		}
	})
}

// messages lists the WebSocket messages or SSE events of a flow. The panel
// reads its list once, so it is made again when the flow's messages change: a
// live stream shows what arrived, and a paused one keeps its frozen window
// while the note counts the newer messages.
func (a *app) messages(f flow) {
	type window struct {
		count, last int
		end         capture.StreamEnd
	}
	shape := derive(func() window {
		list := a.frames[f.id]
		w := window{count: len(list), end: a.streamEnd(f)}
		if len(list) > 0 {
			w.last = list[len(list)-1].seq
		}
		return w
	})

	ui.DynamicOn(shape.Get, func(w window) {
		f.streamEnd = w.end
		a.messageUI.view(a, f, a.frames[f.id])
	})
}

// firstLaunch reports whether this is the first start: no settings file has
// been written yet, though the log directory above it may exist already.
func firstLaunch(settingsPath string) bool {
	_, err := os.Stat(settingsPath)
	return errors.Is(err, fs.ErrNotExist)
}

func shortenHome(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(path, home); ok {
			return "~" + rest
		}
	}
	return path
}

func (f flow) statusColor(t *ui.Theme) style.Color {
	if f.status < 400 && f.failed() {
		return t.Danger
	}
	return uikit.StatusColor(f.status, t)
}

// Run starts the native desktop app and releases its resources on exit.
func Run() error {
	markStartup(markProcessStart)
	// MyGo delivers second launches on the main thread. Register before
	// taking the lock: another launch during startup must still focus this
	// instance once its window exists, rather than being lost.
	var active *app
	var focusOnReady bool
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		applog.For("app").Info("second instance handed off", "args", len(args))
		if active != nil && active.win != nil {
			active.win.Restore()
			active.win.Focus()
			return
		}
		focusOnReady = true
	})
	root, err := datadir.Root()
	if err != nil {
		return err
	}
	markStartup(markDataRootReady)
	// MyGo keys its single-instance socket by the app name. Key it by the
	// data root too, so two roots forward launches to their own window,
	// and a second launch on this root hands off before any file lock.
	// Restore the name before anything else looks at it.
	name := mygo.App.Name()
	mygo.App.SetName(name + "-" + datadir.InstanceKey(root))
	single := mygo.App.RequestSingleInstanceLock()
	mygo.App.SetName(name)
	if !single {
		return nil
	}
	// The file lock is only a guard for a crashed socket or a headless
	// runner; it must never turn a normal second launch into an error.
	lock, err := datadir.LockRoot(root)
	if err != nil {
		return err
	}
	defer lock.Close()
	mygo.App.OnQuit(func() { _ = lock.Close() })
	if logs, err := applog.Open(filepath.Join(root, "logs")); err != nil {
		applog.For("app").Warn("log file unavailable; logging to stderr only", "err", err)
	} else {
		defer logs.Close()
	}
	markStartup(markLogsOpened)
	if saved, err := loadSettings(filepath.Join(root, "settings.json")); err == nil {
		if err := applog.SetLevel(saved.LogLevel); err != nil {
			applog.For("app").Warn("saved log level is unknown; using Info", "saved", saved.LogLevel)
		}
	}
	applog.For("app").Info(brand.Name+" starting", "dataDir", root, "version", version.String(), "commit", version.CommitString(), "os", runtime.GOOS, "arch", runtime.GOARCH)
	a := newApp()
	active = a
	// A click on the Dock icon after the window was closed to the menu bar
	// brings it back, as on any macOS app.
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			a.showWindow()
		}
	})
	setUnexpectedErrorHandler(a.fail)
	a.reportPreviousCrash(root)
	a.reportFactoryReset()
	// Resolve the login shell environment once in the background: spawned
	// tools get it from ShellEnv, while startup never waits for a login
	// script that sources a slow profile.
	go guarded(func() { system.ShellEnv(context.Background()) })
	if a.updateCheck {
		go guarded(func() { a.checkForUpdate(false) })
	}
	// The release page link needs no lookup: compare the last run's version
	// with this one and post the notice before recording the new number.
	a.offerWhatsNew()
	markStartup(markUpdateStarted)
	if a.srv != nil {
		defer a.srv.Close()
	}
	cleanup := a.installShutdown()
	a.sleep.hold = mygoKeepAwake
	// MyGo reports resume on every desktop platform. Recheck the OS through
	// the same path the Settings panel uses, including its interrupted-session
	// recovery, rather than writing a second proxy checker.
	a.resumeWatch.start(func() {
		if a.quitting() {
			return
		}
		a.checkSystemProxy(true)
	})
	stopWatchdog := func() { a.startupLifetime.Dispose() }
	defer stopWatchdog()
	mygo.App.OnQuit(stopWatchdog) // native termination may not return from Run
	defer a.closeControl()
	mygo.App.OnQuit(a.closeControl)
	mygo.App.OnQuit(a.closeLoadRunner)
	mygo.App.OnQuit(a.stopCollectionMocks)
	mygo.App.OnQuit(a.stopPlayground)
	defer a.closeLoadRunner()
	mygo.App.OnQuit(cleanup.flushCookies)
	defer cleanup.flushCookies()
	cleanupProxy := func() {
		if err := a.systemProxy.close(); err != nil {
			applog.For("system-proxy").Error(locales.ReleaseSystemProxy(), "err", err)
		}
	}
	defer cleanupProxy()          // before the listener closes, even if Run returns an error
	mygo.App.OnQuit(cleanupProxy) // native termination may not return from Run
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if e.SessionEnding {
			// The process may end before a goroutine reports back.
			cleanup.flushSettings()
			return
		}
		a.requestQuit(e)
	})
	mygo.App.OnQuit(cleanup.flushSettings)
	defer cleanup.flushSettings()
	mygo.App.OnQuit(cleanup.closeExperiments)
	defer cleanup.closeExperiments()
	mygo.App.OnQuit(cleanup.closeSessions)
	defer cleanup.closeSessions()
	mygo.App.OnQuit(cleanup.stopRecording)
	defer cleanup.stopRecording()
	mygo.App.OnQuit(cleanup.cancelRequests)
	defer cleanup.cancelRequests()
	mygo.App.OnQuit(func() { a.socket.session.disconnect() })
	defer func() { a.socket.session.disconnect() }()
	mygo.App.OnQuit(func() { a.sse.session.stop() })
	defer func() { a.sse.session.stop() }()
	defer a.discardRuleDraft()
	defer a.disableDevices()
	defer a.views.stopSearch()
	defer a.messageUI.stopSearch()
	defer a.protobuf.stop()
	defer a.socket.protobuf.stop()
	mygo.App.OnQuit(a.jsonQuery.job.stop)
	defer a.jsonQuery.job.stop()
	mygo.App.OnQuit(a.stopTrayAnimation)
	defer a.stopTrayAnimation()
	mygo.App.OnQuit(a.dropUndo)
	defer a.dropUndo()
	defer func() {
		if a.runner.cancel != nil {
			a.runner.cancel()
		}
	}()
	mygo.App.SetLocale(a.language)
	// A notification can be clicked after a restart, so its ID is enough to
	// find the item again. Other apps' and older notifications are ignored.
	mygo.App.OnNotificationClick(func(id string) {
		if !strings.HasPrefix(id, attentionNotificationPrefix) {
			return
		}
		target := strings.TrimPrefix(id, attentionNotificationPrefix)
		a.onMain(func() { a.openAttentionItem(target) })
	})
	a.watchLocale()
	// Reduce Motion moves the cat to still images at once; the switch in
	// Settings does the same.
	mygo.Theme.OnUpdated(a.updateTrayAnimation)
	// A run that is not a bundle has no icon of its own: the Dock (and the
	// taskbar) read it from the binary instead. Setting it costs a native
	// round trip and the first frame does not need it, so it belongs to the
	// phase that runs after the window has drawn.
	a.startup.register(startupAfterFirstFrame, startupStep{id: "shell.setDockIcon", mark: markDockIconDone, run: func() {
		if err := mygo.App.Dock.SetIcon(iconPNG); err != nil && runtime.GOOS == "darwin" {
			applog.For("app").Warn("dock icon", "err", err)
		}
	}})
	markStartup(markRunSetupDone)
	mygo.App.WhenReady(func() {
		markStartup(markAppReady)
		// The first frame arms the watchdog only in a real window; Tester
		// views in tests have no app window to watch.
		a.watchdogArmed = true
		width, height := mainWindowBounds()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           brand.DisplayName,
			Width:           width,
			Height:          height,
			MinWidth:        mainWindowMinWidth,
			MinHeight:       mainWindowMinHeight,
			AutoHideMenuBar: true,
			// The view draws the title bar under the window controls, so the
			// toolbar and the traffic share one continuous surface.
			TitleBarStyle: mygo.TitleBarHidden,
			// The window controls take the same height as the bar the view
			// draws, so Windows' buttons fill it and Linux's header bars
			// centre in it instead of following the desktop theme.
			TitleBarHeight: uikit.HeightBar,
			// The lights (14 tall) sit on the 40px title bar's middle line.
			TrafficLightPosition: &mygo.Point{X: 16, Y: 13},
			// The sidebar shows the window's material on macOS only; the
			// view keeps it mostly opaque and draws it flat elsewhere.
			Vibrancy: sidebarVibrancy(),
			// MyGo keeps the window's bounds under this key.
			StateKey: brand.WindowStateKey,
			Content:  ui.View(a.view),
		})
		markStartup(markWindowCreated)
		a.titleWindow = a.win
		a.syncTitle()
		// A window behind others shows its selections gray.
		a.win.OnFocus(func() {
			a.win.Update(func() {
				a.windowBehind = false
				if a.attention != nil {
					a.attention.focusGained()
				}
				// The machine may have changed our proxy while the window
				// was away.
				a.monitorSystemProxy()
				// Selections and the sidebar's rows read the window's state.
				changed()
			})
		})
		a.win.OnBlur(func() {
			a.win.Update(func() {
				a.windowBehind = true
				changed()
			})
		})
		a.win.OnFileDrop(func(e *mygo.FileDropEvent) { a.importDropped(e.Paths) })
		if focusOnReady {
			focusOnReady = false
			a.win.Restore()
			a.win.Focus()
		}
		a.startProjectWatch()
		markStartup(markProjectWatch)
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.lifecycle != nil && a.lifecycle.ShutdownSucceeded() {
				return
			}
			e.PreventDefault()
			if runtime.GOOS == "darwin" && !a.quitting() {
				// macOS keeps capturing from the menu bar: the Dock icon,
				// the tray's Show and Cmd+Q still reach this window, and a
				// close that is not the quit only puts it away.
				a.hideWindow()
				return
			}
			mygo.App.Quit()
		})
		mygo.App.SetMenu(a.menu())
		markStartup(markMenuReady)
		a.installTray()
		a.watchSystemProxy()
		a.syncNativeAppearance()
		markStartup(markAppearanceSynced)
		a.checkSystemProxy(true) // retry only a recorded, interrupted proxy session
		markStartup(markSystemProxyChecked)
		// An explicit VSCROXY_CONTROL_FILE wins over the saved Settings choice.
		path := os.Getenv(brand.ControlFileEnv)
		if path == "" && a.localControl {
			path = a.controlPath
		}
		if path != "" {
			if err := a.startControl(path); err != nil {
				a.fail(locales.EnableLocalAutomation(), err)
			}
		}
		markStartup(markControlStarted)
		go guarded(func() { a.startCapture() })
	})
	return mygo.App.Run()
}

// clientIcon returns the app's icon, loading it the first time it is asked
// for. A process with no icon gets none, and the table shows a badge.
func (a *app) clientIcon(process, path string) (ui.ImageSource, bool) {
	if process == "" && path == "" {
		return nil, false
	}
	key := cmp.Or(path, process)
	if src, ok := a.icons[key]; ok {
		return src, src != nil
	}
	lookup := a.iconLookup
	if lookup == nil {
		lookup = systemIcon
	}
	src := loadIconWith(lookup, process, path)
	a.icons[key] = src
	return src, src != nil
}

// loadIconWith decodes an app's icon, an SVG as an SVG and anything else as a
// bitmap, from lookup, which a test stands in for the desktop's icons.
func loadIconWith(lookup func(string) ([]byte, bool), process, path string) ui.ImageSource {
	// The desktop's own icon first: the app a process belongs to, or the
	// executable itself. It is read once per path and kept, never per frame.
	if data, ok := lookup(path); ok {
		if bmp, err := ui.DecodeBitmap(data); err == nil {
			return bmp
		}
	}
	icon, ok := appicon.Lookup(process, path)
	if !ok {
		return nil
	}
	if icon.SVG {
		svg, err := ui.ParseSVG(icon.Data)
		if err != nil {
			return nil
		}
		return svg
	}
	bmp, err := ui.DecodeBitmap(icon.Data)
	if err != nil {
		return nil
	}
	return bmp
}

// systemIcon asks the desktop for the icon of the app an executable belongs to:
// its .app bundle on macOS, the executable itself elsewhere.
func systemIcon(path string) ([]byte, bool) {
	target, ok := iconTarget(path)
	if !ok {
		return nil, false
	}
	data, err := mygo.Shell.FileIcon(target, 32)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// iconTarget is what the desktop is asked to draw: the app a process belongs
// to on macOS, the executable itself elsewhere. A daemon outside every bundle
// has no icon of its own — the desktop answers with the generic black "exec"
// tile, which reads as a black square in the table — so it is asked for
// nothing and the row falls back to the app's initial.
func iconTarget(path string) (string, bool) {
	if path == "" {
		return "", false
	}
	if runtime.GOOS != "darwin" {
		return path, true
	}
	return appBundle(path)
}

// appBundle is the outermost .app folder a path sits in, if any: a helper
// inside an app shows the app's own icon, not a generic helper tile.
func appBundle(path string) (string, bool) {
	var found string
	for p := filepath.Clean(path); len(p) > 1; p = filepath.Dir(p) {
		if strings.HasSuffix(p, ".app") {
			found = p
		}
	}
	return found, found != ""
}

// clientBadge draws the app's initial for an app whose icon the system does
// not have: the same neutral block a host row uses, never a color of its own.
func clientBadge(name string) {
	c := ui.Current()
	label := name
	if label == "" {
		label = locales.UnknownClient()
	}
	pal := uikit.Colors(c.Theme())
	uikit.LetterSquare(name, uikit.IconInline, pal.MutedForeground).
		Style(style.Background(pal.Muted.Over(pal.Background))).Label(label)
}

// flowActions keeps reading and copying ahead of actions that send traffic.
func (a *app) flowActions(f flow) []action {
	return a.flowActionsForCell(f, "")
}

// flowActionsForCell is the row menu opened on one cell: Copy also offers that
// cell's value. The row's actions are the same wherever it was clicked.
func (a *app) flowActionsForCell(f flow, cell string) []action {
	requests := a.requestActions(f, true)
	if a.chosen.Len() > 1 && a.chosen.Has(f.id) {
		chosen := a.selectedFlows()
		var actions []action
		if len(chosen) == 2 {
			actions = append(actions,
				do("compare.two", locales.Compare(), func() { a.compareTwo(flowTarget(chosen[0]), flowTarget(chosen[1])) }).in("open"),
				do("compare.in-diff", locales.CompareInDiff(), func() { a.openDiffTabPair(chosen[0], chosen[1]) }).in("open"))
		}
		actions = append(actions,
			do("diff.add-pool", locales.AddToDiffPool(), func() { a.analysis.addToPool(chosen) }).in("open"),
			submenu(locales.Copy(), a.captureCopyActions(chosen)...).in("open"),
			pick(requests, "flow.pin"), markSubmenu(requests),
			do("flow.save-chosen", locales.SaveRequestsEllipsis(len(chosen)), func() { a.openCollectionSave(chosen) }).in("save"),
			pick(requests, "collection.from-capture").in("save"),
			pick(requests, "flow.replay-advanced").in("send"),
			pick(requests, "flow.delete").in("danger"))
		return append([]action{note(locales.CaptureSelected(len(chosen)))}, selectionActions(actions, len(chosen))...)
	}
	target := flowTarget(f)
	held := a.compare.selected
	compare := []action{
		do("compare.select", locales.SelectForCompare(), func() { a.selectForCompare(target) }).
			when(target.valid(), locales.SelectCapturedRequestsFirst()).in("open"),
		do("compare.with-selected", locales.CompareWithSelected(), func() { a.compareWithSelected(target) }).
			when(target.valid() && held.valid() && !held.same(target), locales.SelectFirstExchangeForCompare()).in("open"),
	}
	if held.valid() {
		compare = append(compare, do("compare.clear-selection", locales.ClearCompareSelection(), func() {
			a.compare.selected = compareTarget{}
		}).in("open"))
	}
	compare = append(compare, do("diff.add-pool", locales.AddToDiffPool(), func() { a.analysis.addToPool([]flow{f}) }).in("open"))
	var formats []action
	for _, format := range requestCopyFormats {
		formats = append(formats, pick(requests, format.id))
	}
	formats = append(formats, pick(requests, "flow.copy-markdown"), pick(requests, "flow.copy-csv"),
		pick(requests, "flow.copy-raw"), pick(requests, "flow.copy-har"), pick(requests, "flow.copy-har-raw"))
	copyItems := copyAsMenu(formats).items
	copyItems = append(copyItems,
		pick(requests, "flow.copy-request-body").as(locales.RequestBody()),
		pick(requests, "flow.copy-request-headers").as(locales.RequestHeaders()),
		pick(requests, "flow.copy-response").as(locales.ResponseBody()),
		pick(requests, "flow.copy-response-headers").as(locales.ResponseHeaders()),
	)
	if cell != "" {
		copyItems = append(copyItems, a.copyCellAction(f, cell))
	}
	// The conditions sync on the next change; changing visible rows while the
	// table is building would invalidate its row indices.
	filters := []action{
		do("flow.filter-host", locales.ChipHost(f.host), func() {
			a.filterTriage.Host = textToken(f.host)
		}).
			when(f.host != "", "").in("edit"),
		do("flow.filter-app", locales.ChipApp(cmp.Or(f.process, locales.Unidentified())), func() { a.filterTriage.Client = textToken(f.process) }).
			when(f.process != "", "").in("edit"),
		do("flow.filter-method", locales.MethodNamed(f.method), func() { a.filterTriage.Method = f.method }).
			when(f.method != "", "").in("edit"),
	}
	// A CONNECT status acknowledges a tunnel; it is not the status of an
	// HTTP response from the destination.
	if f.kind != "connect" && f.conn.error == "" && f.status >= 100 && f.status <= 599 {
		filters = append(filters, do("flow.filter-status", locales.StatusCode(f.status), func() {
			a.filterStatus = strconv.Itoa(f.status)
		}))
	}
	tools := []action{}
	for _, kind := range ruleTypes {
		label := ruleLabel(kind) + "…"
		if kind == capture.RuleMapLocal {
			label = locales.MockThisResponse()
		}
		tools = append(tools, do("flow.rule", label, func() { a.ruleFromFlow(f, kind) }).
			when(f.url != "" && f.method != "CONNECT", locales.TunnelsHaveNoRequest()))
	}
	tools = append(tools, do("flow.map-host", locales.MapThisHost(), func() { a.openDNSRule(hostOnly(f.host), f.process) }).in("host"))
	tools = append(tools, httpsDecryptionMenu(a, f)...)
	actions := []action{
		note(locales.CaptureNumberMethodURL(f.id, f.method, f.path)),
		pick(requests, "flow.copy-url").in("copy"),
		submenu(locales.Copy(), copyItems...).in("copy"),
		a.focusMenu(f).in("keep"),
		submenu(locales.FilterCaptures(), filters...).in("keep"),
		pick(requests, "flow.pin"),
		markSubmenu(requests),
		submenu(locales.Compare(), compare...).in("keep"),
		do("flow.save-request", locales.SaveAsRequest(), func() { a.openCollectionSave([]flow{f}) }).
			when(f.kind != "connect" && f.method != "CONNECT", locales.TunnelsCannotBeSaved()).in("save"),
		do("flow.regression", locales.SaveAsRegression(), func() { a.regressionFrom(f) }).
			when(f.status != 0 && f.method != "CONNECT" && f.kind != "ws", locales.NeedsFinishedExchange()).in("save"),
		do("flow.save-evidence", locales.SaveEvidenceToSessions(), func() { a.saveEvidence(f) }).in("save"),
		pick(requests, "collection.from-capture").in("save"),
		pick(requests, "flow.edit").in("edit"),
		do("flow.forward", locales.Forward(), func() { a.openForward(f) }).
			when(f.url != "" || f.method == "CONNECT", locales.TunnelsHaveNoRequest()).in("edit"),
	}
	if a.forwardedBy(f) >= 0 {
		actions = append(actions, do("flow.forward-stop", locales.ForwardStop(), func() { a.stopForward(f) }).in("edit"))
	}
	actions = append(actions, submenu(locales.Tools(), tools...).in("edit"))
	if f.kind == "" && f.url != "" {
		actions = append(actions, do("flow.open-browser", locales.OpenInBrowser(), func() { ui.Current().OpenURL(f.url) }).in("send"))
	}
	return append(actions,
		pick(requests, "flow.replay").as(locales.Replay()).in("send"),
		pick(requests, "flow.replay-advanced").in("send"),
		pick(requests, "flow.delete").as(locales.Delete()).in("danger"),
	)
}

// markSubmenu groups a selection's one-step marks under Mark: the colors,
// None, the strikethrough toggle and the note dialog.
func markSubmenu(requests []action) action {
	items := make([]action, 0, len(uikit.MarkColors)+3)
	for _, swatch := range uikit.MarkColors {
		items = append(items, pick(requests, "flow.mark-"+strings.ToLower(swatch.Name)))
	}
	items = append(items, pick(requests, "flow.mark-none"), pick(requests, "flow.mark-strike"), pick(requests, "flow.mark-note"))
	return submenu(locales.Mark(), items...).in("keep")
}

// openCompose shows the request editor with an empty request.
func (a *app) openCompose() {
	d := a.newDocument(savedRequest{Method: "GET", URL: "https://", Auth: request.Auth{Type: request.AuthInherit}}, "")
	d.baseline = d.value()
	a.openRequestTab(d, tabOpen{})
}

// envNames are the environments the editor offers, sorted.
func (a *app) envNames() []string {
	names := make([]string, 0, len(a.envs))
	for _, e := range a.envs {
		names = append(names, e.Name)
	}
	slices.Sort(names)
	return names
}

func (a *app) activeEnvironment() environment {
	for _, e := range a.envs {
		if e.Name == a.activeEnv {
			return e
		}
	}
	return environment{}
}

// activeVars are the variables of the environment in use, which a request
// fills its {{name}} from.
func (a *app) activeVars() map[string]string {
	return a.activeEnvironment().values()
}

// applyVars merges only the variables changed by this run. Another tab may
// have completed or the user may have edited the environment in the meantime.
// Script writes are Current values: the environment's Initial values, which
// exports carry, stay as they were.
func (a *app) applyVars(name string, before, vars map[string]string, writes ...request.Write) {
	if a.envsProblem != "" {
		a.warn(locales.VariablesNotSaved(a.envsProblem))
		return
	}
	name = cmp.Or(name, "default")
	at := slices.IndexFunc(a.envs, func(e environment) bool { return e.Name == name })
	if at < 0 {
		a.envs = append(a.envs, environment{Name: name})
		at = len(a.envs) - 1
	}
	if a.envs[at].Current == nil {
		a.envs[at].Current = map[string]string{}
	}
	unset := map[string]bool{}
	for _, w := range writes {
		if w.Scope == "environment" && w.Unset {
			unset[w.Name] = true
		}
	}
	for key, value := range vars {
		if unset[key] {
			continue
		}
		if old, ok := before[key]; !ok || value != old {
			a.envs[at].Current[key] = value
		}
	}
	for key := range before {
		if _, ok := vars[key]; !ok {
			delete(a.envs[at].Current, key) // pm.environment.unset
			delete(a.envs[at].Credentials, key)
		}
	}
	for key := range unset {
		delete(a.envs[at].Current, key)
		delete(a.envs[at].Credentials, key)
	}
	if a.activeEnv == "" {
		a.activeEnv = name
	}
	if err := a.saveLocalEnvs(); err != nil {
		a.fail(locales.Variables(), err)
	}
}

// openVars fills the variables editor with the environment in use.
func (a *app) openVars() {
	a.editEnvironment(cmp.Or(a.activeEnv, "default"))
	a.varsOpen = true
}

func (a *app) editEnvironment(name string) {
	if s := a.collectionRecording; s != nil && s.Active && s.Environment == name {
		a.stopCollectionRecording(locales.RecordingStoppedBeforeOpeningIts())
	}
	a.varsGlobals = false
	a.varsName, a.varsChoice, a.varsProblem = name, name, ""
	a.varsRows = nil
	for _, env := range a.envs {
		if env.Name == name {
			a.varsRows = variableRowsOf(env.Vars, env.Current, env.Credentials)
		}
	}
}

// editGlobals puts the global variables, beneath every environment, in the
// Variables dialog.
func (a *app) editGlobals() {
	a.varsGlobals, a.varsProblem, a.varsRows = true, "", variableRowsOf(a.globals, a.globalsCurrent, nil)
}

// varsModal edits the variables of one environment, or the globals: each row
// has a shared Initial value and a local Current value.
func (a *app) varsModal(t *ui.Theme) {
	open := bindField(&a.varsOpen)
	deleteOpen := bindField(&a.varsDeleteOpen)
	uikit.Modal(open, locales.Variables(), func() {
		// Keep the tabs in place as the form and the number of rows change.
		uikit.DialogColumn(uikit.DialogLarge).Style(style.Height(18 * uikit.HeightRow)).Children(func() {
			uikit.DialogTitle(locales.Variables())
			ui.Show(observeValue(func() bool { return a.envsProblem != "" }), func() {
				uikit.ErrorText(locales.VariablesAreReadOnlyClose())
			})
			initial := 0
			if a.varsGlobals {
				initial = 1
			}
			scope := ui.NewSignal(initial)
			uikit.Tabs(scope, "", locales.Environments2(), locales.Globals())
			ui.Watch(scope.Get, func(index, previous int) {
				if index == previous {
					return
				}
				if index == 1 {
					a.editGlobals()
				} else {
					a.editEnvironment(cmp.Or(a.activeEnv, "default"))
				}
				changed()
			})
			ui.Show(observeField(&a.varsGlobals), func() {
				uikit.Meta(locales.EveryRequestReadsTheseWhatever())
			}, func() {
				uikit.Meta(locales.UseNameInRequestsEnvironment())
				ui.Form(func() {
					uikit.FormRow(locales.Environment(), "", "", func() {
						ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
							choice := ui.NewSignal(a.varsChoice)
							uikit.Select(choice, collectionValues(func() []string { return a.envNames() })).Style(style.Grow(1), style.MinWidth(0)).OnChange(func() {
								a.varsChoice = choice.Peek()
								a.editEnvironment(a.varsChoice)
								changed()
							})
							uikit.SecondaryButton(locales.NewEnvironment()).OnClick(act(func() { a.editEnvironment("") }))
						})
					})
					uikit.FormRow(locales.EnvironmentName(), "", "", func() {
						uikit.Input(bindField(&a.varsName)).Style(style.Width(style.Fill))
					})
				}).Style(style.Gap(t.Space(uikit.SpaceM)))
			})
			uikit.Hint(locales.InitialValuesAreSharedAnd())
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				ui.Spacer()
				ui.Show(derive(func() bool { return anyCurrent(a.varsRows) }), func() {
					uikit.Tip(uikit.SecondaryButton(locales.PersistAllCurrent()), locales.WriteNonSensitiveCurrentValues()).OnClick(act(func() {
						persisted, skipped := persistAllCurrent(a.varsRows)
						if skipped > 0 {
							a.inform(locales.PersistedValues(persisted, skipped))
						}
					}))
					uikit.Tip(uikit.SecondaryButton(locales.ResetAllCurrent()), locales.DropEveryLocalOverrideAnd()).OnClick(act(func() {
						resetAllCurrent(a.varsRows)
					}))
				})
			})
			ui.Column().Style(style.Grow(1), style.MinHeight(0)).Disabled(observeValue(func() bool { return a.envsProblem != "" }).Get).Children(func() {
				a.variableTable(&a.varsRows, variableTableOptions{
					scope: varsEditorScope(a), reveal: a.variableRefs.reveal.name, focus: a.varsFocus,
				})
				a.varsFocus = ""
			})
			ui.Show(observeValue(func() bool { return a.varsProblem != "" }), func() {
				uikit.ErrorText(observeField(&a.varsProblem).Get)
			})
			uikit.DialogFooter().Children(func() {
				ui.Show(derive(func() bool {
					return !a.varsGlobals && a.varsChoice != "" && slices.ContainsFunc(a.envs, func(e environment) bool { return e.Name == a.varsChoice })
				}),

					func() {
						uikit.SecondaryButton(locales.Delete2()).OnClick(act(func() {
							a.varsDeleteName, a.varsDeleteOpen = a.varsChoice, true
						}))
					})
				uikit.Tip(uikit.SecondaryButton(locales.ExportAsPostman()), locales.WritesTheInitialValuesShown()).OnClick(act(a.exportPostmanVariables))
				ui.Spacer()
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Save()).Disabled(observeValue(func() bool { return a.envsProblem != "" }).Get).OnClick(act(a.saveVars))
			})
		})
	})
	uikit.ConfirmDialog(deleteOpen, func() uikit.ConfirmOptions {
		return uikit.ConfirmOptions{
			Title:         locales.DeleteConfirm(locales.EnvironmentLabel(a.varsDeleteName)),
			Message:       locales.DeleteCanBeUndone(locales.EnvironmentDotName(a.varsDeleteName)),
			Severity:      uikit.SeverityDanger,
			Primary:       locales.Delete(),
			Cancel:        locales.Cancel(),
			PrimaryDanger: true,
			OnPrimary: act(func() {
				deleteOpen.Set(false)
				a.deleteEnvironment(a.varsDeleteName)
			}),
		}
	})
}

// deleteEnvironment removes one environment and its local values. The undo
// entry restores the environment through the normal environment file.
func (a *app) deleteEnvironment(name string) {
	at := slices.IndexFunc(a.envs, func(e environment) bool { return e.Name == name })
	if at < 0 {
		return
	}
	before, err := a.snapshotUndoState()
	if err != nil {
		a.fail(locales.Variables(), err)
		return
	}
	before.vars = true
	envs := slices.Delete(slices.Clone(a.envs), at, at+1)
	active := a.activeEnv
	if active == name {
		active = ""
		if len(envs) > 0 {
			active = envs[0].Name
		}
	}
	f := a.localEnvs()
	f.Active, f.Envs = active, envs
	if err := a.saveEnvFile(f); err != nil {
		a.fail(locales.Variables(), err)
		return
	}
	a.envs, a.activeEnv = envs, active
	if a.varsChoice == name {
		a.editEnvironment(active)
	}
	after, err := a.snapshotUndoState()
	if err != nil {
		a.fail(locales.Variables(), err)
		return
	}
	after.vars = true
	handle := a.recordUndo(undoRecord{code: "vars.delete.env", label: locales.DeletedQuoted(name), before: before, after: after})
	a.undoNotice(locales.DeletedQuoted(name), handle)
}

// saveVars keeps the edited environment or globals and puts an environment in
// use. Only Initial values reach the shared environment format; Current values
// stay in the local file.
func (a *app) saveVars() {
	if a.envsProblem != "" {
		a.warn(locales.VariablesNotSaved(a.envsProblem))
		return
	}
	name := strings.TrimSpace(a.varsName)
	if name == "" && !a.varsGlobals {
		a.varsProblem = locales.EnvironmentNeedsName()
		return
	}
	if s := a.collectionRecording; s != nil && !a.varsGlobals && name == s.Environment && a.varsChoice != name {
		a.varsProblem = locales.SelectRecordingEnvironment()
		return
	}
	initial, current, credentials, err := variablesOf(a.varsRows)
	if err != nil {
		a.varsProblem = locales.VariableNamesRules()
		return
	}
	if a.varsGlobals {
		f := a.localEnvs()
		f.Globals, f.GlobalsCurrent = initial, current
		if err := a.saveEnvFile(f); err != nil {
			a.varsProblem = locales.SaveFailedWith(err.Error())
			return
		}
		a.globals, a.globalsCurrent, a.varsOpen = initial, current, false
		a.inform(locales.GlobalsCount(len(initial)))
		return
	}
	envs := slices.Clone(a.envs)
	oldAt := slices.IndexFunc(envs, func(e environment) bool { return e.Name == a.varsChoice })
	if name != a.varsChoice && slices.ContainsFunc(envs, func(e environment) bool { return e.Name == name }) {
		a.varsProblem = locales.ThisEnvironmentExistsSelectIt()
		return
	}
	if oldAt >= 0 {
		// Renaming an environment changes its name in place. It must not
		// add a second environment and leave the old one behind.
		envs[oldAt].Name = name
		envs[oldAt].Vars, envs[oldAt].Current, envs[oldAt].Credentials = initial, current, credentials
	} else {
		envs = append(envs, environment{Name: name, Vars: initial, Current: current, Credentials: credentials})
	}
	f := a.localEnvs()
	f.Active, f.Envs = name, envs
	if err := a.saveEnvFile(f); err != nil {
		a.varsProblem = locales.SaveFailedWith(err.Error())
		return
	}
	a.envs, a.activeEnv = envs, name
	a.varsChoice, a.varsName = name, name
	a.varsOpen = false
	a.inform(locales.VariablesCount(name, len(initial)))
}

// sendBudget is how long a send may take before the editor cancels it: the
// usual 30 seconds, or the request's own timeout plus a moment.
func (a *app) sendBudget(r savedRequest) time.Duration {
	in := a.inheritance(r.Collection)
	if r.TimeoutUnlimited(in) {
		return 0 // explicit 0 removes the editor's budget; Cancel still stops it
	}
	budget := 30 * time.Second
	if limit := r.Timeout(in); limit > 0 && limit+2*time.Second > budget {
		budget = limit + 2*time.Second
	}
	return budget
}

// sendComposed sends the editor's request through the proxy, so the result
// lands in the table with the rest of the traffic. Variables fill it in, the
// pre-request script may change it, and the post-response script sees what came
// back and asserts on it.
func (a *app) sendComposed() bool {
	d := a.requestDocument
	if d == nil || d.composeWaiting {
		return false
	}
	if d.protocol == "" && requestURLNeedsHost(d.composeURL) {
		a.warn(locales.SendNeedsHost())
		return false
	}
	// Send is the URL field's apply point. Keep what the user authored,
	// before variables or a script can change the URL on the wire.
	a.rememberURLHistory(d.composeURL)
	if d.protocol == "Socket.IO" {
		a.connectSocketIO(d)
		return false
	}
	if d.protocol == "MQTT" {
		a.connectMQTT(d)
		return false
	}
	if d.protocol == "gRPC" {
		a.sendGRPC(d)
		return false
	}
	if d.protocol == "MCP" {
		a.connectMCP(d)
		return false
	}
	if a.srv == nil || !a.srv.Running() {
		// Send is always the screen's primary action; a stopped capture is
		// answered with the way to start it rather than a disabled button.
		a.notify(notice{level: noticeWarning, text: locales.NoProxyRunningStartCapture(),
			action: locales.StartCapture(), run: func() { go guarded(func() { a.startCapture() }) }})
		return false
	}
	d.composeTests = nil
	d.checksFilter = checksAll
	a.clearSendProblemMarkers(d)
	d.composeReplies = nil
	d.composeExchanges = nil
	d.console = nil
	d.historyPick = 0 // The new response replaces a retained run on screen.
	d.response = nil
	d.responseEditor = nil
	// A send replaces the response, so the comparison of the previous one
	// has nothing left to stand on.
	d.comparing = false
	d.sendOutcome, d.sendCancelling, d.sendDetails = "", false, false
	d.sendFailure = nil
	d.composeWaiting, d.composeResult = true, locales.Sending()
	r, env, vars, srv, jar := d.draft(), a.activeEnv, a.activeVars(), a.srv, a.requestCookies()
	// Characters that survive expansion get one non-blocking warning; the
	// send still goes out unchanged, so nothing about the wire is altered.
	a.warnUnicodeBeforeSend(r, d, vars)
	in := a.sendContext(r.Request)
	d.sent, d.sentAt, d.sentSet = r, time.Now(), true
	runKey, draftKey, origin := uuid.New().String(), d.debugKey, d.origin
	d.sentRun = runKey
	// The request's own timeout may exceed the editor's usual budget; leave
	// it a moment to report its deadline before the overall cancel.
	var ctx context.Context
	var cancel context.CancelFunc
	if budget := a.sendBudget(r); budget > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), budget)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	done := make(chan struct{})
	d.sendCancel, d.sendDone = cancel, done
	ctx = request.WithRunKey(ctx, runKey)
	if r.Checks != (request.Checks{}) {
		d.responseTab = resViewTests
	}
	d.publishSend()
	go guarded(func() {
		defer close(done)
		defer cancel()
		got := r.Execute(ctx, srv, in, vars, jar)
		result := requestResult{document: d, run: runKey, environment: env, summary: runSummary(got), outcome: executionOutcome(got), err: got.Err, response: got.Response, tests: got.Tests, replies: got.Replies, exchanges: got.WebSocket, console: got.Console, varsBefore: vars, vars: got.Vars, writes: got.Writes}
		record := snapshotExperiment(0, r, env, got)
		record.RunKey, record.DraftKey, record.Source = runKey, draftKey, origin
		result.experiment = &record
		a.mu.Lock()
		a.requestResults = append(a.requestResults, result)
		a.mu.Unlock()
		a.invalidate()
	})
	return true
}

// sendComposedDownload sends the request, then saves the response body once
// the send succeeds. A send that cannot start clears the request at once, and
// the drain clears it for one that fails, so neither opens a save dialog.
func (a *app) sendComposedDownload() {
	d := a.requestDocument
	if d == nil || d.composeWaiting {
		return
	}
	d.downloadAfterSend = true
	if !a.sendComposed() {
		d.downloadAfterSend = false
	}
}

// plural picks the word for a count.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// openKeyLog fills the key log dialog with what is set now.
func (a *app) openKeyLog() {
	a.keyLogInput = a.keyLogPath
	a.keyLogOpen = true
}

// keyLogModal turns the TLS key log on or off: the secrets go to a file
// Wireshark reads, which is how it decrypts what this app captured.
func (a *app) keyLogModal(t *ui.Theme) {
	open := bindField(&a.keyLogOpen)
	uikit.Modal(open, locales.TlsKeyLog(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.TlsKeyLog())
			ui.ScrollView().Style(style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Meta(locales.TheSecretsGoToA())
				placeholder := brand.KeyLogPath
				if a.dataDir != "" {
					placeholder = shortenHome(filepath.Join(a.dataDir, "keys.log"))
				}
				uikit.Input(bindField(&a.keyLogInput)).Placeholder(placeholder).Label(locales.File())
			})
			uikit.DialogFooter().Children(func() {
				ui.Show(observeValue(func() bool { return a.keyLogPath != "" }), func() {
					uikit.SecondaryButton(locales.TurnOff()).OnClick(act(func() {
						a.setKeyLog("")
						open.Set(false)
					}))
				})
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Save()).OnClick(act(func() {
					a.setKeyLog(strings.TrimSpace(a.keyLogInput))
					open.Set(false)
				}))
			})
		})
	})
}

// setKeyLog keeps the file the secrets go to and detaches the engine's writer
// from the previous path, so new handshakes use the new file this run.
func (a *app) setKeyLog(path string) {
	if path != "" {
		if home, err := os.UserHomeDir(); err == nil {
			if rest, ok := strings.CutPrefix(path, "~/"); ok {
				path = filepath.Join(home, rest)
			}
		}
	}
	a.keyLogPath = path
	capture.SetTLSKeyLogPath(path)
	if path == "" {
		a.inform(locales.TlsKeyLogOff())
	} else {
		a.inform(locales.TlsKeysGoTo(path))
	}
	a.persistSettings()
	a.invalidate()
}

// filtersActive includes every condition that can hide captured requests.
func (a *app) filtersActive() bool {
	return a.query != "" || a.conditionsActive()
}

// conditionsActive is filtersActive without the search field's own text:
// the conditions the field shows as chips.
func (a *app) conditionsActive() bool {
	return conditionsOf(a).active(a.views.bodyFilter())
}

func (c captureConditions) active(body string) bool {
	return c.filter != "" && c.filter != "all" || c.chip != 0 || c.status != "" || c.header != "" ||
		body != "" || c.triage != (captureTriage{}) || c.any || c.activity.active()
}

// openFilter shows the content filter with what it already holds.
func (a *app) openFilter() {
	a.views.openFilter(a)
}

// clearFilters drops the content filter.
func (a *app) clearFilters() {
	a.views.clearFilters(a)
}

// statusMatches accepts comma-separated alternatives; invalid input never
// silently turns into a partial filter.
func statusMatches(expr string, status int) bool {
	if strings.TrimSpace(expr) == "" {
		return true
	}
	matched := false
	for part := range strings.SplitSeq(expr, ",") {
		lo, hi, ok := statusBounds(part)
		if !ok {
			return false
		}
		matched = matched || status >= lo && status <= hi
	}
	return matched
}

// statusBounds is shared by the filter validator and matcher.
func statusBounds(expr string) (lo, hi int, valid bool) {
	expr = strings.ToLower(strings.TrimSpace(expr))
	code := func(s string) (int, bool) {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		return n, err == nil && n >= 100 && n <= 599
	}
	switch {
	case strings.HasPrefix(expr, ">="):
		n, ok := code(expr[2:])
		return n, 599, ok
	case strings.HasPrefix(expr, "<="):
		n, ok := code(expr[2:])
		return 100, n, ok
	case strings.HasPrefix(expr, ">"):
		n, ok := code(expr[1:])
		return n + 1, 599, ok
	case strings.HasPrefix(expr, "<"):
		n, ok := code(expr[1:])
		return 100, n - 1, ok
	case strings.HasSuffix(expr, "xx"):
		n, err := strconv.Atoi(strings.TrimSuffix(expr, "xx"))
		return n * 100, n*100 + 99, err == nil && n >= 1 && n <= 5
	case strings.Contains(expr, "-"):
		low, high, _ := strings.Cut(expr, "-")
		lo, a := code(low)
		hi, b := code(high)
		return lo, hi, a && b && lo <= hi
	default:
		n, ok := code(expr)
		return n, n, ok
	}
}

// headerMatches reports whether a flow carries the header a filter names, as
// "name" alone or "name: value" to match the value too.
func headerMatches(f flow, expr string) bool {
	name, value, hasValue := strings.Cut(expr, ":")
	name = strings.TrimSpace(name)
	if name == "" {
		return true
	}
	value = strings.ToLower(strings.TrimSpace(value))
	matches := func(values []string) bool {
		for _, have := range values {
			if !hasValue || strings.Contains(strings.ToLower(have), value) {
				return true
			}
		}
		return false
	}
	return matches(f.respHeader.Values(name)) || matches(f.reqHeader.Values(name))
}

// sortVisible orders the shown rows; applyFilter restores selection by ID.
func (a *app) sortVisible() {
	if len(a.visible) < 2 {
		return
	}
	slices.SortFunc(a.visible, a.rowOrder())
}

// rowOrder is the table's order: pinned flows first, whatever the column
// says, then the column, then arrival.
func (a *app) rowOrder() func(x, y int) int {
	less := a.sortOrder()
	return func(x, y int) int {
		px, py := a.flows[x].pinned, a.flows[y].pinned
		if px != py {
			if px {
				return -1
			}
			return 1
		}
		return cmp.Or(less(x, y), cmp.Compare(x, y))
	}
}

// sortOrder compares two flows by the chosen column.
func (a *app) sortOrder() func(x, y int) int {
	desc := a.sort.Descending
	return func(x, y int) int {
		fx, fy := &a.flows[x], &a.flows[y]
		var c int
		switch a.sort.Column {
		case "id":
			c = cmp.Compare(fx.id, fy.id)
		case "captured":
			c = fx.at.Compare(fy.at)
		case "method":
			c = cmp.Compare(fx.method, fy.method)
		case "proto":
			c = cmp.Compare(fx.scheme, fy.scheme)
		case "status":
			c = cmp.Compare(fx.status, fy.status)
		case "host":
			c = cmp.Compare(fx.host, fy.host)
		case "remote":
			c = cmp.Compare(fx.conn.remote, fy.conn.remote)
		case "url":
			c = cmp.Compare(fx.url, fy.url)
		case "client":
			c = cmp.Compare(fx.process, fy.process)
		case "path":
			c = cmp.Compare(fx.path, fy.path)
		case "size":
			c = cmp.Compare(fx.bytes, fy.bytes)
		case "ressize":
			c = cmp.Compare(fx.resSize, fy.resSize)
		case "reqwire":
			c = cmp.Compare(fx.wireSize(), fy.wireSize())
		case "reqsize":
			c = cmp.Compare(fx.reqSize, fy.reqSize)
		case "latency":
			c = cmp.Compare(millisOrZero(fx.latencyMillis), millisOrZero(fy.latencyMillis))
		case "reqtime":
			c = cmp.Compare(millisOrZero(fx.requestMillis), millisOrZero(fy.requestMillis))
		case "restime":
			c = cmp.Compare(millisOrZero(fx.responseMillis), millisOrZero(fy.responseMillis))
		case "ssl":
			c = cmp.Compare(secureRank(*fx), secureRank(*fy))
		case "comment":
			c = cmp.Compare(fx.note, fy.note)
		case "tools":
			c = cmp.Compare(len(fx.actions), len(fy.actions))
		case "time", "duration":
			c = cmp.Compare(fx.millis, fy.millis)
		default:
			if cc, ok := a.customColumnAt(a.sort.Column); ok {
				c = cmp.Compare(a.columnValue(cc, *fx), a.columnValue(cc, *fy))
			}
		}
		if desc {
			return -c
		}
		return c
	}
}

// hostListModal edits a list of hosts, one per line, and keeps it in a file
// the next start reads.
func (a *app) hostListModal(t *ui.Theme, open *ui.Signal[bool], title, hint, path string, text *ui.Signal[string], apply func([]string)) {
	uikit.Modal(open, title, func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(title)
			ui.ScrollView().Style(style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Meta(hint)
				uikit.TextArea(text, title).Style(style.Height(140), style.Radius(uikit.RadiusControl))
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Save()).OnClick(act(func() {
					patterns := splitHosts(text.Peek())
					if path != "" {
						if err := a.writeList(path, patterns); err != nil {
							a.fail(title, err)
							return
						}
					}
					apply(patterns)
					open.Set(false)
					a.inform(locales.PatternsCount(title, len(patterns)))
				}))
			})
		})
	})
}

// splitHosts reads a list of hosts, one per line, where a line starting with #
// is a comment.
func splitHosts(text string) []string {
	var patterns []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns
}

// saveRequestSoon saves the open request after the build that publishes the
// text still in the focused field. A click or shortcut can arrive between a
// keystroke and the build that writes it to the bound value; saving now would
// read the field one keystroke behind, or empty before the first one lands.
// The document is kept, so a switch before the save runs cannot retarget it.
func (a *app) saveRequestSoon(d *requestDocument) {
	if d != nil && !slices.Contains(a.requestSaveDocs, d) {
		a.requestSaveDocs = append(a.requestSaveDocs, d)
	}
	a.requestSavePending = 2
	a.invalidate()
}

// saveRequestFrame advances a deferred request Save. It runs after the view
// has built every field, so the build before it has published their text.
func (a *app) saveRequestFrame() {
	if a.requestSavePending <= 0 {
		return
	}
	a.requestSavePending--
	if a.requestSavePending > 0 {
		// The next change of the model serves the save.
		a.invalidate()
		return
	}
	docs := a.requestSaveDocs
	a.requestSaveDocs = nil
	for _, d := range docs {
		a.saveRequestNow(d)
	}
	// Saving can replace a draft key. Reapplying the LIVE tab here would
	// clear the inline document before the naming dialog can read it.
	a.syncTabLabels(a.tabsGroup())
}

// saveRequestNow is the request Save action for d. A capture without a name
// or collection asks for both before it can be saved while it is open; if the
// reader has left it, save it under its current name instead of dropping it.
func (a *app) saveRequestNow(d *requestDocument) {
	if d == nil {
		return
	}
	if (a.page.capture() || a.flowDrafts[d.sourceFlow] == d) && d == a.requestDocument && d.savedKey == "" {
		a.renameOpen, a.saveAfterRename = true, true
		return
	}
	a.saveDocument(d)
}

// saveComposed keeps the editor's request under its name, replacing one of
// the same name.
func (a *app) saveComposed() bool {
	return a.saveDocument(a.requestDocument)
}

func (a *app) saveDocument(d *requestDocument) bool {
	if d == nil {
		return false
	}
	name := strings.TrimSpace(d.composeName)
	if name == "" {
		name = strings.TrimSpace(d.composeMethod + " " + d.composeURL)
	}
	if name == "" {
		a.warn(locales.SaveTheRequestHasNo())
		return false
	}
	r := d.value()
	if _, _, _, err := r.Checks.Parse(); err != nil {
		a.fail(locales.Save(), err)
		return false
	}
	r.Name, r.Collection = name, cleanPath(r.Collection)
	r.Method, r.URL = strings.ToUpper(strings.TrimSpace(cmp.Or(r.Method, "GET"))), strings.TrimSpace(r.URL)
	for _, existing := range a.requests {
		if existing.Name == r.Name && existing.Collection == r.Collection && !(r.ID != "" && existing.ID == r.ID) && existing.key() != d.savedKey {
			a.warn(locales.SaveAnotherRequestHasThis())
			return false
		}
	}
	beforeUndo, err := a.snapshotUndoLibrary()
	if err != nil {
		a.fail(locales.Save(), err)
		return false
	}
	list := upsertRequest(slices.Clone(a.requests), r)
	for _, saved := range list {
		if saved.Name == r.Name && saved.Collection == r.Collection {
			r.ID = saved.ID
			break
		}
	}
	if d == a.requestDocument && a.settingsPath != "" {
		saved, err := loadSettings(a.settingsPath)
		if err != nil {
			a.errText = err.Error()
		} else {
			a.saved = saved
			a.logLevel = saved.LogLevel
			a.appearance = saved.Appearance
			if saved.SidebarWidth > 0 {
				a.sidebarWidth = saved.SidebarWidth
			}
			if saved.TablePercent > 0 {
				a.tablePercent = saved.TablePercent
			}
			a.setColumns(saved.Columns.layout())
			a.customColumns, a.hiddenColumns = slices.Clone(saved.CustomColumns), saved.HiddenColumns
			a.shownColumns = slices.Clone(saved.ShownColumns)
		}
	}
	if err := a.persistRequests(list); err != nil {
		a.fail(locales.Save(), err)
		return false
	}
	a.requests = list
	a.lastCollection = r.Collection
	d.acceptSaved(r)
	if d == a.requestDocument {
		a.requestChoice = d.savedKey
	}
	a.collectionShown(r.Collection).Set(true)
	afterUndo, err := a.snapshotUndoLibrary()
	if err == nil {
		code := "library.save"
		for _, old := range beforeUndo.data.requests {
			if old.key() == r.key() && (old.Name != r.Name || old.Collection != r.Collection) {
				code = "library.rename"
				break
			}
		}
		label := locales.SavedName(name)
		handle := a.recordUndo(undoRecord{code: code, label: label, before: beforeUndo, after: afterUndo})
		a.undoNotice(label, handle)
	} else {
		a.done(locales.SavedName(name))
	}
	return true
}

// openSaved opens a saved request as a normal tab.
func (a *app) openSaved(key string) {
	a.openSavedTab(key, tabOpen{})
}

// previewSaved opens a saved request as the preview tab, which the next
// single click replaces.
func (a *app) previewSaved(key string) {
	a.openSavedTab(key, tabOpen{preview: true})
}

// openSavedTab fills the request editor from a saved request, or activates
// the document already open for it.
func (a *app) openSavedTab(key string, opts tabOpen) {
	for _, d := range a.documents {
		if d.savedKey == key {
			a.openRequestTab(d, opts)
			return
		}
	}
	for i, r := range a.requests {
		if r.key() != key {
			continue
		}
		if r.ID == "" {
			r.ID = uuid.New().String()
			a.requests[i] = r
			a.requestGen++
		}
		a.openRequestTab(a.newDocument(r, r.key()), opts)
		return
	}
}

// matchesChip reports whether the flow belongs to the chip chosen above the
// table: a protocol, or a kind of body.
func matchesChip(f *flow, chip int) bool {
	switch chip {
	case 1: // HTTP
		return f.kind == "" && f.scheme == "http"
	case 2: // HTTPS
		return f.kind == "connect" || (f.kind == "" && f.scheme == "https")
	case 3: // WebSocket
		return f.kind == "ws"
	case 4: // SSE
		return f.kind == "sse"
	case 5: // JSON
		return strings.Contains(f.contentType(true), "json")
	case 6: // Images
		return strings.HasPrefix(f.contentType(true), "image/")
	case 7: // HTML
		return strings.Contains(f.contentType(true), "html")
	case 8: // Form: the request body is form-encoded or multipart
		ct := f.contentType(false)
		return ct == "application/x-www-form-urlencoded" || ct == "multipart/form-data"
	case 9: // XML
		return strings.Contains(f.contentType(true), "xml")
	case 10: // JS
		ct := f.contentType(true)
		return strings.Contains(ct, "javascript") || strings.Contains(ct, "ecmascript")
	case 11: // CSS
		return f.contentType(true) == "text/css"
	case 12: // Media
		ct := f.contentType(true)
		return strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/")
	case 13: // h1: the client spoke HTTP/1.x
		return strings.HasPrefix(cmp.Or(f.conn.proto, f.resProto), "HTTP/1")
	case 14: // h2
		return strings.HasPrefix(cmp.Or(f.conn.proto, f.resProto), "HTTP/2")
	}
	return true
}

// sslModal edits what the proxy decrypts. Its draft is filled from the live
// rules as the editor opens and kept while it shows, so cancelling never
// changes what the proxy uses.
func (a *app) sslModal(t *ui.Theme) {
	c := ui.Current()
	ui.DynamicOn(observeField(&a.sslOpen).Get, func(open bool) {
		if !open {
			a.sslDraft = nil
			a.sslRules = sslRulesEditor{}
			return
		}
		// The enable-rule toast must not cover this editor's Save/Cancel
		// buttons in a small window. Later save errors still remain visible.
		c.CloseToast("")
		cfg := a.inspectionConfig()
		a.sslDraft = &cfg
		a.sslRules.reset(cfg)
		a.sslRulesDialog(t, a.sslDraft)
	})
}

// chooseSSLApp adds a local executable to the decryption draft. The path is
// what the proxy sees opening a connection; the name is how the row reads.
func (a *app) chooseSSLApp() {
	if a.win == nil {
		return
	}
	win := a.win
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.AddAppEllipsis()})
		win.Update(func() {
			if err != nil {
				a.fail(locales.AddAppEllipsis(), err)
				return
			}
			if a.sslDraft == nil || !a.sslOpen {
				return
			}
			for _, path := range paths {
				if path == "" || slices.ContainsFunc(a.sslDraft.Apps, func(app capture.SSLApp) bool { return app.Path == path }) {
					continue
				}
				a.sslDraft.Apps = append(a.sslDraft.Apps, capture.SSLApp{Name: filepath.Base(path), Path: path})
			}
			a.sslList.Set(max(0, len(a.sslDraft.Apps)-1))
			a.invalidate()
		})
	})
}

// saveSSL keeps the SSL proxying settings and hands them to the proxy. A
// connection already open keeps the choice it was made with.
func (a *app) saveSSL(cfg capture.SSLConfig) bool {
	if a.sslPath != "" {
		data, err := json.Marshal(cfg)
		if err != nil {
			a.fail(locales.HttpsDecryption(), err)
			return false
		}
		if err := a.file(a.sslPath).Write(append(data, '\n')); err != nil {
			a.fail(locales.HttpsDecryption(), err)
			return false
		}
	}
	if a.srv != nil {
		a.srv.SetSSL(cfg)
	}
	a.sslAll, a.sslHosts = cfg.All, strings.Join(cfg.Hosts, "\n")
	a.sslExclude = strings.Join(cfg.Exclude, "\n")
	a.sslUntrusted = strings.Join(cfg.AllowUntrusted, "\n")
	a.sslApps = slices.Clone(cfg.Apps)
	if cfg.All {
		a.inform(locales.SslProxyingEveryDomain())
	} else {
		a.inform(locales.SslSummary(len(cfg.Hosts), len(cfg.Apps)))
	}
	return true
}

// decryptHostName is the host a decryption rule names: lower case, without a
// port, brackets or a trailing root dot.
func decryptHostName(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.Trim(hostOnly(host), "[]"), "."))
}

// decryptHost adds a domain to what the proxy decrypts, the button under a
// tunnel. A host an exclusion kept out comes back in.
func (a *app) decryptHost(host string) {
	host = decryptHostName(host)
	if host == "" {
		return
	}
	cfg := a.inspectionConfig()
	if !slices.Contains(cfg.Hosts, host) {
		cfg.Hosts = append(cfg.Hosts, host)
	}
	cfg.Exclude = slices.DeleteFunc(cfg.Exclude, func(h string) bool { return strings.EqualFold(decryptHostName(h), host) })
	if a.saveSSL(cfg) {
		if a.srv != nil && a.srv.Running() {
			// A tunnel already open keeps the choice it was made with.
			a.notify(notice{level: noticeSuccess, text: locales.InspectionEnabledFor(host),
				action: locales.DropOpenConnections(), run: a.dropConnections})
			return
		}
		a.done(locales.InspectionEnabledFor(host))
	}
}

// allowUntrustedHost adds one host to Settings → HTTPS → Allow untrusted
// upstream certificates, the same list the settings page edits. The proxy
// consults it for a decrypted host and the send's own client transport for a
// tunneled one, so a send that failed on that host's certificate can be sent
// again either way, without changing which hosts are decrypted.
func (a *app) allowUntrustedHost(host string) bool {
	host = cleanSendHost(host)
	if host == "" {
		return false
	}
	cfg := a.inspectionConfig()
	if !slices.ContainsFunc(cfg.AllowUntrusted, func(pattern string) bool {
		return strings.EqualFold(cleanSendHost(pattern), host)
	}) {
		cfg.AllowUntrusted = append(cfg.AllowUntrusted, host)
	}
	if !a.saveSSL(cfg) {
		return false
	}
	a.done(locales.UntrustedCertificateAllowedFor(host))
	return true
}

// undecryptHost takes the domain back out of the decryption list, the Undo
// beside a tunnel already enabled. Connections already open keep their choice.
// While every domain is decrypted, an exclusion is what stops this one.
func (a *app) undecryptHost(host string) {
	host = decryptHostName(host)
	if host == "" {
		return
	}
	cfg := a.inspectionConfig()
	cfg.Hosts = slices.DeleteFunc(cfg.Hosts, func(h string) bool { return strings.EqualFold(h, host) })
	if cfg.All && !cfg.Excluded(host) {
		cfg.Exclude = append(cfg.Exclude, host)
	}
	if a.saveSSL(cfg) {
		a.done(locales.InspectionDisabledFor(host))
	}
}

// decryptHostAction toggles one host's rule, checked while the host is
// decrypted. The row menu, the sidebar host menu, the palette command and the
// tunnel panel all read the same label and state.
func (a *app) decryptHostAction(host string) action {
	name := decryptHostName(host)
	on := name != "" && a.inspectionConfig().Decrypts(name)
	label := locales.DecryptHost(name)
	if on {
		label = locales.StopDecryptingHost(name)
	}
	return do("https.decrypt-host", label, func() { a.toggleDecryptHost(name) }).
		when(name != "", locales.SelectCapturedRequestsFirst()).checked(checkbox(on))
}

func (a *app) toggleDecryptHost(host string) {
	if decryptHostName(host) == "" {
		return
	}
	if a.inspectionConfig().Decrypts(host) {
		a.undecryptHost(host)
		return
	}
	a.decryptHost(host)
}

// settingsNow is the clock the write gap is measured on. Tests inject the same
// fake clock the scheduler uses, so a slow frame cannot age the gap behind it.
func (a *app) settingsNow() time.Time {
	if a.settingsClock != nil {
		return a.settingsClock.Now()
	}
	return time.Now()
}

// persistSettings writes what changed since the last write, at most every
// 400ms, so dragging a divider does not write a file a frame.
func (a *app) persistSettings() error {
	now := a.currentSettings()
	if sameSettings(now, a.saved) {
		if a.settingsSaver != nil {
			a.settingsSaver.Cancel()
		}
		return nil
	}
	a.settingsGen++ // the modified flags depend on what this write saves
	if elapsed := a.settingsNow().Sub(a.lastSave); elapsed < settingsWriteGap {
		// A write just went out. Schedule the remainder of the gap once, so
		// the change is written even if nothing else moves the window.
		saver := a.settingsSaveScheduler()
		if !saver.IsScheduled() {
			saver.Schedule(settingsWriteGap - elapsed)
		}
		return nil
	}
	if a.settingsSaver != nil {
		a.settingsSaver.Cancel()
	}
	a.lastSave = a.settingsNow()
	if a.settingsPath == "" {
		a.saved = now
		return nil
	}
	// Serialize these small, debounced writes on the UI thread so an older
	// layout snapshot cannot overwrite a port explicitly saved after it.
	err := os.MkdirAll(filepath.Dir(a.settingsPath), 0o755)
	if err == nil {
		err = writeSettings(a.settingsPath, now, a.backupDir)
	}
	if err != nil {
		a.fail(locales.Settings(), err)
		return err
	}
	applog.For("store").Debug("settings saved", "path", a.settingsPath)
	a.saved = now
	return nil
}

// settingsWriteGap keeps a drag of a split from writing settings on every
// frame; the change it holds back is written once the gap passes.
const settingsWriteGap = 400 * time.Millisecond

func (a *app) settingsSaveScheduler() *async.RunOnceScheduler {
	a.settingsOnce.Do(func() {
		runner := func() error {
			// persistSettings reads and writes app state the UI thread owns;
			// this runs on the scheduler's timer goroutine. Hand the write
			// to the window, which runs it on the UI thread. A Tester has no
			// window or main loop: its change signal wakes the frame that
			// does the write there.
			if a.win != nil {
				a.win.Update(func() { _ = a.persistSettings() })
			} else {
				a.invalidate()
			}
			return nil
		}
		if a.settingsClock != nil {
			a.settingsSaver = async.NewRunOnceScheduler(runner, settingsWriteGap, async.WithClock(a.settingsClock))
		} else {
			a.settingsSaver = async.NewRunOnceScheduler(runner, settingsWriteGap)
		}
	})
	return a.settingsSaver
}

// bypassSettingsSave lets an explicit save write at once, without a pending
// layout write overtaking it later.
func (a *app) bypassSettingsSave() {
	a.lastSave = time.Time{}
	if a.settingsSaver != nil {
		a.settingsSaver.Cancel()
	}
}

// flushSettings writes the settings now, whatever the gap: the app does it as
// it quits, so a change made in the last moment is not lost. Cancel the
// trailing schedule first; the direct write below is the whole flush.
func (a *app) flushSettings() {
	if a.settingsSaver != nil {
		a.settingsSaver.Cancel()
	}
	// The last session lands before settings point at its snapshot, so a
	// quit that is interrupted halfway never makes a missing file current.
	a.saveLastSession()
	a.saveTabs()
	a.lastSave = time.Time{}
	_ = a.persistSettings()
}

// pinLabel is what a command says about pinning one or more flows. A mixed
// selection pins everything; only when every chosen row is already pinned
// does the command unpin them.
func pinLabel(flows []flow) string {
	if len(flows) == 0 {
		return locales.PinToTheTop()
	}
	all := true
	for _, f := range flows {
		all = all && f.pinned
	}
	switch {
	case len(flows) > 1 && all:
		return locales.UnpinSelected()
	case len(flows) > 1:
		return locales.PinSelected()
	case all:
		return locales.Unpin()
	default:
		return locales.PinToTheTop()
	}
}

// togglePin pins one flow to the top of the table, or unpins it.
func (a *app) togglePin(f flow) { a.togglePinFlows([]flow{f}) }

// togglePinFlows applies one pin state to the whole target set: if any row is
// still unpinned they all pin; otherwise they all unpin. A pinned flow stays
// when the table is cleared.
func (a *app) togglePinFlows(flows []flow) {
	rows := a.annotationRows(annotationTargets(flows))
	pin := slices.ContainsFunc(rows, func(i int) bool { return !a.flows[i].pinned })
	changed := a.editAnnotations(rows, annotationEdit{pinned: &pin})
	if changed == 0 {
		return
	}
	switch {
	case len(flows) == 1 && pin:
		a.done(locales.PinnedFlow(flows[0].method, flows[0].path))
	case len(flows) == 1:
		a.done(locales.UnpinnedFlow(flows[0].method, flows[0].path))
	case pin:
		a.done(locales.PinnedRequests(changed))
	default:
		a.done(locales.UnpinnedRequests(changed))
	}
}

// collectionShown returns the open state of a collection's section, making it
// open the first time it is drawn.
func (a *app) collectionShown(name string) *ui.Signal[bool] {
	return a.collectionOpen.shown(name)
}

type collectionFolds map[string]*ui.Signal[bool]

func (folds collectionFolds) shown(name string) *ui.Signal[bool] {
	if open, ok := folds[name]; ok {
		return open
	}
	open := ui.NewSignal(true)
	folds[name] = open
	return open
}

// exampleShown returns the open state of a saved request's Examples branch.
// Groups start closed and the choice lasts for this session only.
func (a *app) exampleShown(key string) *ui.Signal[bool] {
	if open, ok := a.exampleOpen[key]; ok {
		return open
	}
	if a.exampleOpen == nil {
		a.exampleOpen = make(map[string]*ui.Signal[bool])
	}
	open := ui.NewSignal(false)
	a.exampleOpen[key] = open
	return open
}

// selectedFlows are the flows chosen in the table, in the order captured.
// The index loop copies only the chosen rows; a range over the values copied
// every row of a 100,000-row capture on each call.
func (a *app) selectedFlows() []flow {
	if a.chosen.Len() == 0 {
		return nil
	}
	var out []flow
	for i := range a.flows {
		f := &a.flows[i]
		if a.chosen.Has(f.id) {
			out = append(out, *f)
		}
	}
	return out
}

// exportChosen writes the chosen flows to a HAR file the user picks.
func (a *app) exportChosen() {
	if a.chosen.Len() == 0 {
		a.warn(locales.ExportChosenNoFlowChosen())
		return
	}
	a.reviewHAR(harChosen)
}

// dnsRuleModal maps one host, opened from a flow: the host and the app that
// sent it come from the row, so the scope is a picker over the apps seen
// rather than a name to spell.
func (a *app) dnsRuleModal(t *ui.Theme) {
	open := bindField(&a.dnsRuleOpen)
	uikit.Modal(open, locales.MapAHost(), func() {
		uikit.DialogColumn(uikit.DialogSmall).Children(func() {
			uikit.DialogTitle(locales.MapAHost())
			ui.ScrollView().Style(style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Meta(locales.TheRequestKeepsItsName())
				uikit.Input(bindField(&a.dnsRuleHost)).Label(locales.Host())
				uikit.Input(bindField(&a.dnsRuleAddr)).Label(locales.Address())
				uikit.Meta(locales.AppliesTo())
				uikit.Select(bindField(&a.dnsRuleScope), a.dnsRuleApps)
				uikit.Meta(locales.HostProfile())
				uikit.Select(bindField(&a.dnsRuleProfile), a.mappableProfiles())
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Save()).OnClick(act(a.saveDNSRule))
			})
		})
	})
}

// openDNSRule fills the dialog from a flow's host and app, or from an app in
// the sidebar that has no host yet, so the app is picked rather than spelled.
func (a *app) openDNSRule(host, app string) {
	a.dnsRuleHost = host
	a.dnsRuleAddr = ""
	a.dnsRuleScope = "Any app"
	a.dnsRuleApps = []string{"Any app"}
	for _, d := range a.clients {
		if d.name != "" && !slices.Contains(a.dnsRuleApps, d.name) {
			a.dnsRuleApps = append(a.dnsRuleApps, d.name)
		}
	}
	if app != "" {
		if !slices.Contains(a.dnsRuleApps, app) {
			a.dnsRuleApps = append(a.dnsRuleApps, app)
		}
		a.dnsRuleScope = app
	}
	a.dnsRuleProfile = "Default"
	if on := a.profiles.set.On(); len(on) > 0 && slices.Contains(a.mappableProfiles(), on[0]) {
		a.dnsRuleProfile = on[0]
	} else if names := a.mappableProfiles(); len(names) > 0 {
		a.dnsRuleProfile = names[0]
	}
	a.dnsRuleOpen = true
}

// mappableProfiles are the profiles a mapping can be added to: the local
// ones, or Default, which adding creates.
func (a *app) mappableProfiles() []string {
	var names []string
	for _, p := range a.profiles.set.Profiles {
		if p.URL == "" {
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 {
		names = []string{"Default"}
	}
	return names
}

// saveDNSRule adds the dialog's mapping to the end of the chosen profile
// and turns it on.
func (a *app) saveDNSRule() {
	host := strings.TrimSpace(a.dnsRuleHost)
	addr := strings.TrimSpace(a.dnsRuleAddr)
	if host == "" || net.ParseIP(addr) == nil {
		a.warn(locales.MapAHostEnterA())
		return
	}
	line := addr + " " + host
	if a.dnsRuleScope != "" && a.dnsRuleScope != "Any app" {
		line += " @ " + a.dnsRuleScope
	}
	if !a.mapHostLine(a.dnsRuleProfile, line) {
		return
	}
	a.dnsRuleOpen = false
	a.inform(locales.MappedHost(host, addr, a.dnsRuleProfile))
}

// hostOnly drops the port from a host the table shows, for a rule's name.
func hostOnly(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		return name
	}
	return host
}

// sidebarVibrancy is the sidebar's material: macOS's, and none elsewhere,
// where Windows' Mica would cost the window its menu bar.
func sidebarVibrancy() mygo.Vibrancy {
	if runtime.GOOS == "darwin" {
		return mygo.VibrancySidebar
	}
	return mygo.VibrancyNone
}

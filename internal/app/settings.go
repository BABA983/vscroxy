package app

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/upstream"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// settings is what the app keeps between launches besides the window's
// bounds, which MyGo saves itself for a window with a StateKey.
type settings struct {
	// Appearance is "light" or "dark"; empty follows the system.
	Appearance string `json:"appearance,omitempty"`
	// Zoom is the window's content zoom (0.8 to 2); zero is 100%, which is
	// what a file written before zoom existed means.
	Zoom float32 `json:"zoom,omitempty"`
	// LogLevel is one of applog's level names; empty is Info. A --log-level
	// flag overrides it for one run without changing what is saved here.
	LogLevel string `json:"logLevel,omitempty"`
	// Language is "en" or "zh-Hans"; empty follows the computer's languages.
	Language            string  `json:"language,omitempty"`
	SidebarWidth        float32 `json:"sidebarWidth,omitempty"`
	PanelHeight         float32 `json:"panelHeight,omitempty"`
	PanelWide           bool    `json:"panelWide,omitempty"`
	CaptureGroupPercent float32 `json:"captureGroupPercent,omitempty"`
	TablePercent        float32 `json:"tablePercent,omitempty"`
	// RightSidebar opens the request workspace's third column, and
	// RightSidebarWidth is its width when open.
	RightSidebar      bool         `json:"rightSidebar,omitempty"`
	RightSidebarWidth float32      `json:"rightSidebarWidth,omitempty"`
	Columns           columnLayout `json:"columns"`
	// InspectorLayout is "right" (side by side, the default) or "bottom"
	// (stacked); each keeps its own divider.
	InspectorLayout  string  `json:"inspectorLayout,omitempty"`
	SideTablePercent float32 `json:"sideTablePercent,omitzero"`
	// RestoreLastSession reopens the last capture table and loaded sessions
	// on launch. A missing setting means on; only an explicit false turns it
	// off. LastSession holds what to reopen, next to the layout it belongs to.
	RestoreLastSession *bool            `json:"restoreLastSession,omitzero"`
	LastSession        lastSessionState `json:"lastSession,omitzero"`
	// CaptureSplit opens a second capture group beside the first;
	// CaptureGroups holds each group's conditions in group order and
	// CaptureFocus which group has the keyboard.
	CaptureSplit  bool                 `json:"captureSplit,omitzero"`
	CaptureGroups []savedCaptureFilter `json:"captureGroups,omitempty"`
	CaptureFocus  int                  `json:"captureFocus,omitzero"`
	// DiffSplit is the share of a split response diff the old side takes;
	// zero is half.
	DiffSplit     float32 `json:"diffSplit,omitzero"`
	SidebarHidden bool    `json:"sidebarHidden,omitzero"`
	// ShowJSONPath draws the JSON breadcrumb above a response or request
	// body. Off by default, as Postman keeps no such row; the body menu
	// still copies the path under the caret.
	ShowJSONPath     bool `json:"showJSONPath,omitempty"`
	HideInsightHints bool `json:"hideInsightHints,omitempty"`
	// SidebarClosed names the sidebar's regions folded away, by the id its
	// heading toggles, and SidebarPaneHeights the body heights its middle
	// regions took, by the same ids.
	SidebarClosed      []string           `json:"sidebarClosed,omitempty"`
	FavoriteDomains    []string           `json:"favoriteDomains,omitempty"`
	SidebarPaneHeights map[string]float32 `json:"sidebarPaneHeights,omitempty"`
	// CustomColumns are the table's added columns, HiddenColumns the IDs of
	// the built-in ones taken out, and ShownColumns the optional ones put in.
	CustomColumns []customColumn `json:"customColumns,omitempty"`
	HiddenColumns []string       `json:"hiddenColumns,omitempty"`
	ShownColumns  []string       `json:"shownColumns,omitempty"`
	// KeyLogPath is where the TLS secrets go for Wireshark, empty when the
	// key log is off.
	KeyLogPath string `json:"keyLogPath,omitempty"`
	// ProjectDir is this computer's project folder. Its .vscroxy/collections
	// holds the request library instead of the data root's collections;
	// empty keeps the default.
	ProjectDir string `json:"projectDir,omitempty"`
	// ProxyPort is the fixed loopback port, or zero for automatic selection.
	ProxyPort int `json:"proxyPort,omitzero"`
	// BreakWait is how many seconds an unanswered breakpoint waits before it
	// goes on unchanged; zero is the default.
	BreakWait int `json:"breakWait,omitzero"`
	// SOCKSOn opens the SOCKS5 entry on the next launch; SOCKSPort is its
	// fixed loopback port, or zero for automatic selection. SOCKSAuth asks
	// clients for the RFC 1929 username and password.
	SOCKSOn       bool   `json:"socksOn,omitzero"`
	SOCKSPort     int    `json:"socksPort,omitzero"`
	SOCKSAuth     bool   `json:"socksAuth,omitzero"`
	SOCKSUsername string `json:"socksUsername,omitempty"`
	SOCKSPassword string `json:"socksPassword,omitempty"`
	// ReverseProxies are loopback ports that forward plaintext HTTP to a
	// remote base URL.
	ReverseProxies []reverseProxySetting `json:"reverseProxies,omitempty"`
	// Certificates are the client certificates and extra roots for sends and
	// captured upstream TLS. Passphrases are sealed separately and never
	// appear here.
	Certificates certs.Settings `json:"certificates,omitzero"`
	// Upstream is the default upstream, host rules, bypass list, PAC source
	// and credential usernames. Passwords are sealed separately.
	Upstream upstream.Settings `json:"upstream,omitzero"`
	// SystemProxyBypass is written when the system proxy is enabled, and
	// SystemProxyBypassSet says whether it replaces the OS list at all.
	SystemProxyBypass    []string `json:"systemProxyBypass,omitempty"`
	SystemProxyBypassSet bool     `json:"systemProxyBypassSet,omitzero"`
	// SystemProxyOn is what the user asked of the system proxy: on takes it
	// over once capture listens, at this launch and the next, while a quit
	// releases it again; off leaves the OS alone. It is this computer's
	// state, never part of a shared configuration.
	SystemProxyOn bool `json:"systemProxyOn,omitzero"`
	// TrayAnimation animates the menu bar cat. Omitted is on; Reduce Motion
	// and platforms that show still frames only still apply.
	TrayAnimation *bool `json:"trayAnimation,omitzero"`
	// VaultScripts lets request scripts use pm.vault.
	VaultScripts bool `json:"vaultScripts,omitzero"`
	// CookiePersistence keeps persistent cookies across launches in the
	// local cookie file. Off by default: cookies are credentials.
	CookiePersistence bool `json:"cookiePersistence,omitzero"`
	// Guide keeps the setup guide open until it is finished or skipped.
	Guide bool `json:"guide,omitzero"`
	// LocalControl keeps the local automation endpoint on across launches.
	// It is this computer's choice and is never exported.
	LocalControl bool `json:"localControl,omitzero"`
	// DisableUpdateCheck turns off the once-per-launch question to GitHub for
	// the latest release number. It is this computer's choice and is never
	// exported; the default is to check.
	DisableUpdateCheck bool `json:"disableUpdateCheck,omitzero"`
	// LastRunVersion is the release number the last run started with. The
	// what's-new notice compares it with this build's number. Writing a new
	// value does not change the settings format; changing that format needs a
	// version bump and migration step like any other persisted file.
	LastRunVersion string `json:"lastRunVersion,omitempty"`
	// DismissedNotices holds the stable ids of notices chosen not to show
	// again. Ids, never localized text, so changing the language keeps the
	// choice. Also local: a shared bundle does not carry it elsewhere.
	DismissedNotices []string `json:"dismissedNotices,omitempty"`
	// TrustedLinkHosts are the exact scheme, host and port combinations a
	// person approved from a link confirmation. Also local: a shared
	// configuration never carries another computer's approvals.
	TrustedLinkHosts []string `json:"trustedLinkHosts,omitempty"`
	// TrustedProjects and UntrustedProjects are the cleaned absolute paths of
	// project folders whose scripts may or may not run. Also local: a shared
	// configuration never carries another computer's decisions.
	TrustedProjects   []string `json:"trustedProjects,omitempty"`
	UntrustedProjects []string `json:"untrustedProjects,omitempty"`
	// AttentionSignals is "auto", "on" or "off"; empty is auto. Auto asks
	// for attention only when the window is not in front.
	AttentionSignals string `json:"attentionSignals,omitempty"`
	// AllowList narrows the table to the hosts and apps in allow.txt and
	// allow-apps.txt.
	AllowList bool `json:"allowList,omitzero"`
	// FlowLimit, MemoryLimit (MB) and DiskLimit (GB) bound what the table
	// keeps of a long capture; zero is the default.
	FlowLimit   int `json:"flowLimit,omitzero"`
	MemoryLimit int `json:"memoryLimitMB,omitzero"`
	DiskLimit   int `json:"diskLimitGB,omitzero"`
	// HistoryLimit and HistorySizeMB bound the retained send/session history;
	// zero uses the defaults (100 records, 32 MiB).
	HistoryLimit  int `json:"historyLimit,omitzero"`
	HistorySizeMB int `json:"historySizeMB,omitzero"`
	// URLHistory and FilterHistory are the applied values of the two input
	// fields, oldest first. URL values are redacted before they get here.
	URLHistory    []string `json:"urlHistory,omitempty"`
	FilterHistory []string `json:"filterHistory,omitempty"`
	// CustomMethods are the methods typed in the method field that the
	// built-in list lacks, oldest first.
	CustomMethods []string `json:"customMethods,omitempty"`
}

// reverseProxySetting is one saved reverse proxy entry. ID keeps a row's
// identity across edits; the port and target are what it forwards.
type reverseProxySetting struct {
	ID       string `json:"id"`
	Port     int    `json:"port"`
	Target   string `json:"target"`
	KeepHost bool   `json:"keepHost,omitzero"`
	Enabled  bool   `json:"enabled,omitzero"`
	// Insecure allows a self-signed certificate on the remote target. Off by
	// default; the app verifies the real remote, not only the local proxy.
	Insecure bool `json:"insecure,omitzero"`
}

func (s settings) proxyAddr() (string, error) {
	if s.ProxyPort == 0 {
		return "", nil
	}
	if s.ProxyPort < 1024 || s.ProxyPort > 65535 {
		return "", errors.New(locales.ProblemProxyPortRange())
	}
	return fmt.Sprintf("127.0.0.1:%d", s.ProxyPort), nil
}

// saveProxyPort saves only a validated draft. The running listener is not
// touched: clients, the system proxy and device gateways keep their address.
func (a *app) saveProxyPort() {
	a.proxyPortProblem = ""
	port := 0
	if input := strings.TrimSpace(a.proxyPortInput); input != "" {
		n, err := strconv.Atoi(input)
		if err != nil || n < 1024 || n > 65535 {
			a.proxyPortProblem = locales.EnterPortRange()
			return
		}
		port = n
	}
	if a.settingsPath == "" {
		a.proxyPortProblem = locales.SettingsLocationIsUnavailablePort()
		return
	}
	previous := a.proxyPort
	a.proxyPort = port
	a.bypassSettingsSave()
	if err := a.persistSettings(); err != nil {
		a.proxyPort = previous
		a.proxyPortProblem = locales.PortWasNotSavedWith(err.Error())
		return
	}
	a.done(locales.ProxyPortSavedRestartThe())
}

// setLogLevel changes the level of the already-open log and saves the choice.
// applog keeps a --log-level override in force for this run when one was given.
func (a *app) setLogLevel(name string) {
	previousLog, previousSetting := applog.EffectiveLevel(), a.logLevel
	if err := applog.SetLevel(name); err != nil {
		a.fail(locales.Settings(), err)
		return
	}
	a.logLevel = name
	a.bypassSettingsSave()
	if err := a.persistSettings(); err != nil {
		// persistSettings has already reported the failed write.
		a.logLevel = previousSetting
		_ = applog.SetLevel(previousLog)
	}
}

// columnLayout is a table's columns as the user arranged them, saved with
// names of our own so the file does not follow MyGo's Go names.
type columnLayout struct {
	Order  []string           `json:"order,omitempty"`
	Widths map[string]float32 `json:"widths,omitempty"`
}

// loadSettings reads the saved settings, the defaults when there is no file.
func loadSettings(path string) (settings, error) {
	if path == "" {
		return settings{}, nil
	}
	data, err := store.ReadFile(path, store.Settings)
	if err != nil {
		return settings{}, err
	}
	if data == nil {
		return settings{}, nil
	}
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		return settings{}, err
	}
	return s, nil
}

// writeSettings keeps the settings for the next launch, keeping a copy of the
// file it replaces in backupDir.
func writeSettings(path string, s settings, backupDir string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return store.WriteFileVersioned(path, store.Settings, append(data, '\n'), backupDir)
}

// saveInputLists writes the typed lists through the pending layout write, so
// a history or a remembered method applied now cannot be lost when a divider is
// also being dragged.
func (a *app) saveInputLists() {
	a.bypassSettingsSave()
	_ = a.persistSettings()
}

// layout turns the saved columns into the table's.
func (c columnLayout) layout() ui.TableLayout {
	return ui.TableLayout{Order: slices.Clone(c.Order), Widths: maps.Clone(c.Widths)}
}

// savedLayout turns the table's columns into the file's.
func savedLayout(l ui.TableLayout) columnLayout {
	return columnLayout{Order: slices.Clone(l.Order), Widths: maps.Clone(l.Widths)}
}

// sameSettings reports whether two settings would write the same file.
func sameSettings(x, y settings) bool {
	return x.Appearance == y.Appearance &&
		x.Zoom == y.Zoom &&
		x.LogLevel == y.LogLevel &&
		x.Language == y.Language &&
		x.SidebarWidth == y.SidebarWidth &&
		x.PanelHeight == y.PanelHeight && x.PanelWide == y.PanelWide &&
		x.CaptureGroupPercent == y.CaptureGroupPercent &&
		x.TablePercent == y.TablePercent &&
		x.RightSidebar == y.RightSidebar &&
		x.RightSidebarWidth == y.RightSidebarWidth &&
		x.InspectorLayout == y.InspectorLayout &&
		x.SideTablePercent == y.SideTablePercent &&
		sameRestoreChoice(x.RestoreLastSession, y.RestoreLastSession) &&
		sameLastSession(x.LastSession, y.LastSession) &&
		x.CaptureSplit == y.CaptureSplit &&
		slices.Equal(x.CaptureGroups, y.CaptureGroups) &&
		x.CaptureFocus == y.CaptureFocus &&
		x.DiffSplit == y.DiffSplit &&
		x.SidebarHidden == y.SidebarHidden &&
		x.ShowJSONPath == y.ShowJSONPath &&
		x.HideInsightHints == y.HideInsightHints &&
		slices.Equal(x.SidebarClosed, y.SidebarClosed) &&
		slices.Equal(x.FavoriteDomains, y.FavoriteDomains) &&
		maps.Equal(x.SidebarPaneHeights, y.SidebarPaneHeights) &&
		slices.Equal(x.CustomColumns, y.CustomColumns) &&
		slices.Equal(x.HiddenColumns, y.HiddenColumns) &&
		x.KeyLogPath == y.KeyLogPath &&
		x.ProjectDir == y.ProjectDir &&
		x.ProxyPort == y.ProxyPort &&
		x.BreakWait == y.BreakWait &&
		x.SOCKSOn == y.SOCKSOn && x.SOCKSPort == y.SOCKSPort &&
		x.SOCKSAuth == y.SOCKSAuth && x.SOCKSUsername == y.SOCKSUsername &&
		x.SOCKSPassword == y.SOCKSPassword &&
		slices.Equal(x.ReverseProxies, y.ReverseProxies) &&
		x.Certificates.Equal(y.Certificates) &&
		sameUpstream(x.Upstream, y.Upstream) &&
		slices.Equal(x.SystemProxyBypass, y.SystemProxyBypass) &&
		x.SystemProxyBypassSet == y.SystemProxyBypassSet &&
		x.SystemProxyOn == y.SystemProxyOn &&
		sameRestoreChoice(x.TrayAnimation, y.TrayAnimation) &&
		x.VaultScripts == y.VaultScripts &&
		x.CookiePersistence == y.CookiePersistence &&
		x.Guide == y.Guide &&
		x.LocalControl == y.LocalControl &&
		x.DisableUpdateCheck == y.DisableUpdateCheck &&
		x.LastRunVersion == y.LastRunVersion &&
		slices.Equal(x.DismissedNotices, y.DismissedNotices) &&
		slices.Equal(x.TrustedLinkHosts, y.TrustedLinkHosts) &&
		slices.Equal(x.TrustedProjects, y.TrustedProjects) &&
		slices.Equal(x.UntrustedProjects, y.UntrustedProjects) &&
		x.AttentionSignals == y.AttentionSignals &&
		x.AllowList == y.AllowList &&
		x.FlowLimit == y.FlowLimit && x.MemoryLimit == y.MemoryLimit && x.DiskLimit == y.DiskLimit &&
		x.HistoryLimit == y.HistoryLimit && x.HistorySizeMB == y.HistorySizeMB &&
		slices.Equal(x.URLHistory, y.URLHistory) && slices.Equal(x.FilterHistory, y.FilterHistory) &&
		slices.Equal(x.CustomMethods, y.CustomMethods) &&
		slices.Equal(x.Columns.Order, y.Columns.Order) &&
		maps.Equal(x.Columns.Widths, y.Columns.Widths) &&
		slices.Equal(x.CustomColumns, y.CustomColumns) &&
		slices.Equal(x.HiddenColumns, y.HiddenColumns) &&
		slices.Equal(x.ShownColumns, y.ShownColumns)
}

// sameUpstream reports whether two upstream configurations would write the
// same settings. Passwords are not part of either.
func sameUpstream(x, y upstream.Settings) bool {
	return x.Disabled == y.Disabled && x.Default == y.Default && x.PAC == y.PAC &&
		slices.Equal(x.Rules, y.Rules) &&
		slices.Equal(x.Bypass, y.Bypass) &&
		slices.Equal(x.Credentials, y.Credentials)
}

// inspectorLayout reads a saved layout: "bottom" is stacked, anything else
// side by side.
func inspectorLayout(saved string) string {
	if saved == "bottom" {
		return "bottom"
	}
	return "right"
}

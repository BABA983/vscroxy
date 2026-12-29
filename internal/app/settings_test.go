package app

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	want := settings{
		Appearance:          "dark",
		SidebarWidth:        264,
		PanelHeight:         317,
		PanelWide:           true,
		CaptureGroupPercent: 47,
		TablePercent:        55,
		InspectorLayout:     "right",
		SideTablePercent:    61,
		DiffSplit:           58,
		SidebarHidden:       true,
		RightSidebar:        true,
		RightSidebarWidth:   300,
		ShowJSONPath:        true,
		Columns:             columnLayout{Order: []string{"status", "url"}, Widths: map[string]float32{"url": 320}},
		CustomColumns:       []customColumn{{Source: sourceQuery, Name: "Page"}, {Source: sourceResponseJSON, Name: "/data/ID"}, {Source: sourceRequestJSON, Name: "/id"}, graphqlColumn},
		HiddenColumns:       []string{"client"},
		ShownColumns:        []string{"latency", "comment"},
		KeyLogPath:          "/tmp/keys.log",
		ProxyPort:           9091,
		Certificates: certs.Settings{
			Clients:          []certs.Client{{ID: "one", Host: "api.example.com", Format: certs.FormatPEM, CertFile: "/tmp/client.pem", KeyFile: "/tmp/client.key"}},
			RootCAs:          []string{"/tmp/root.pem"},
			TrustSystemRoots: new(false),
		},
	}
	if err := writeSettings(path, want, ""); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := loadSettings(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !sameSettings(got, want) {
		t.Fatalf("loaded = %+v, want %+v", got, want)
	}
	if layout := got.Columns.layout(); layout.Widths["url"] != 320 || layout.Order[1] != "url" {
		t.Fatalf("layout = %+v", layout)
	}
	changed := want
	changed.Certificates.RootCAs = []string{"/tmp/other.pem"}
	if sameSettings(want, changed) {
		t.Fatal("a changed certificate root did not change the settings")
	}
}

// TestOldSettingsWithoutRightSidebarLoad covers the additive layout fields:
// a file written before the third column existed still loads, with the column
// closed and its width left for the default.
func TestOldSettingsWithoutRightSidebarLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	old := []byte("{\"appearance\":\"light\",\"sidebarWidth\":240}\n")
	if err := store.WriteFileVersioned(path, store.Settings, old, ""); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.RightSidebar || s.RightSidebarWidth != 0 {
		t.Fatalf("old settings invented a right sidebar: %+v", s)
	}
	if s.Appearance != "light" || s.SidebarWidth != 240 {
		t.Fatalf("old settings did not load: %+v", s)
	}
}

func TestConfigExportLeavesTrafficSearchesLocal(t *testing.T) {
	a := workspaceApp()
	a.sessions.active = "local-session.json"
	a.workbench.captureGroups = []savedCaptureFilter{
		{Name: "1", Query: "token=private"},
		{Name: "2", Header: "Authorization: private", Body: "private", Triage: captureTriage{Query: "private"}},
	}
	bundle, _ := a.exportConfig()
	data, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "private") || strings.Contains(string(data), "local-session.json") {
		t.Fatal("configuration shared local session or traffic search data")
	}
	if len(bundle.Settings.CaptureGroups) != 2 || a.workbench.captureGroups[0].Query != "token=private" {
		t.Fatal("export lost the split layout or changed the local search")
	}
}

// TestSystemProxyIntentIsNotPartOfConfigurationExportOrImport keeps the
// remembered system proxy this computer's: a shared configuration must neither
// turn it on nor clear it, or importing a colleague's file would point this
// machine at a proxy it never asked for.
func TestSystemProxyIntentIsNotPartOfConfigurationExportOrImport(t *testing.T) {
	a := workspaceApp()
	a.systemProxyOn = true
	b, _ := a.exportConfig()
	if b.Settings == nil || b.Settings.SystemProxyOn {
		t.Fatal("configuration export carried the system proxy intent")
	}
	a.systemProxyOn = false
	if err := a.applySettings(settings{SystemProxyOn: true}); err != nil {
		t.Fatal(err)
	}
	if a.systemProxyOn {
		t.Fatal("configuration import turned the system proxy intent on")
	}
	a.systemProxyOn = true
	if err := a.applySettings(settings{SystemProxyOn: false}); err != nil {
		t.Fatal(err)
	}
	if !a.systemProxyOn {
		t.Fatal("configuration import cleared the system proxy intent")
	}
}

// TestTrayAnimationIsNotPartOfConfigurationExportOrImport keeps the menu bar
// animation switch this computer's: a bundle must not turn it on or off.
func TestTrayAnimationIsNotPartOfConfigurationExportOrImport(t *testing.T) {
	a := workspaceApp()
	a.trayAnimation = false
	b, _ := a.exportConfig()
	if b.Settings == nil || b.Settings.TrayAnimation != nil {
		t.Fatal("configuration export carried the menu bar animation choice")
	}
	a.trayAnimation = true
	if err := a.applySettings(settings{TrayAnimation: new(false)}); err != nil {
		t.Fatal(err)
	}
	if !a.trayAnimation {
		t.Fatal("configuration import turned the menu bar animation off")
	}
	a.trayAnimation = false
	if err := a.applySettings(settings{TrayAnimation: new(true)}); err != nil {
		t.Fatal(err)
	}
	if a.trayAnimation {
		t.Fatal("configuration import turned the menu bar animation on")
	}
}

func TestCertificatePassphrasesNeverReachSettingsOrExports(t *testing.T) {
	settingsValue := settings{Certificates: certs.Settings{
		Clients: []certs.Client{{ID: "one", Host: "api.example.com", Format: certs.FormatPKCS12, CertFile: "/tmp/client.p12"}},
		Servers: []certs.Server{{ID: "two", Host: "api.example.com", Format: certs.FormatPKCS12, CertFile: "/tmp/server.p12"}},
		Secrets: map[string]string{"one": "never-export-me", "two": "server-never-export-me"},
	}}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := writeSettings(path, settingsValue, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"never-export-me", "server-never-export-me"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("settings.json contains the passphrase %q: %s", secret, data)
		}
	}
	a := &app{chosen: ui.NewSet[int](), certificates: settingsValue.Certificates}
	bundle, _ := a.exportConfig()
	data, err = json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"never-export-me", "server-never-export-me"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("configuration export contains the passphrase %q: %s", secret, data)
		}
	}
}

func TestLoadSettingsWithoutAFile(t *testing.T) {
	got, err := loadSettings(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil || !sameSettings(got, settings{}) {
		t.Fatalf("load = %+v, %v; want the defaults", got, err)
	}
}

var errForeignProxyPort = errors.New("reserved proxy port was taken by another process")

func TestStartupUsesSavedProxyPort(t *testing.T) {
	for attempt := range 5 {
		err := savedProxyPortScenario(t)
		if err == nil {
			return
		}
		if !errors.Is(err, errForeignProxyPort) {
			t.Fatal(err)
		}
		if attempt == 4 {
			t.Fatalf("no free saved port after five attempts: %v", err)
		}
		t.Logf("retrying with a new port: %v", err)
	}
}

// savedProxyPortScenario returns only the race where another owner binds the
// port between closing our placeholder and the proxy's second Start. The
// kernel can hand out the same ephemeral port to a different process or a
// parallel test, so each attempt starts with a fresh port and no sleep.
func savedProxyPortScenario(t *testing.T) error {
	t.Helper()
	home := t.TempDir()
	useTempHome(t, home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".vscroxy", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	addr := busy.Addr().String()
	_, raw, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(raw)
	if err := writeSettings(path, settings{ProxyPort: port}, ""); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	if a.srv == nil {
		t.Fatal(a.errText)
	}
	defer a.srv.Close()
	defer a.views.stopSearch()
	if a.srv.Addr() != addr || a.proxyPortInput != raw {
		t.Fatalf("saved port not loaded: address %s, input %q", a.srv.Addr(), a.proxyPortInput)
	}
	if err := a.srv.Start(); err == nil || a.srv.Running() {
		t.Fatal("a fixed occupied port must fail instead of silently falling back")
	}
	if err := busy.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.srv.Start(); err != nil {
		// Our placeholder is closed, so EADDRINUSE here can only come from a
		// foreign owner of this ephemeral port, never from this test.
		if errors.Is(err, syscall.EADDRINUSE) {
			return fmt.Errorf("%w: %s: %v", errForeignProxyPort, addr, err)
		}
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "fixed port works")
	}))
	defer upstream.Close()
	f, err := a.srv.Replay(t.Context(), capture.Flow{Method: "GET", URL: upstream.URL})
	if err != nil || f.ResponseBody != "fixed port works" || a.srv.Addr() != addr {
		t.Fatalf("request through saved port: body %q, address %s, error %v", f.ResponseBody, a.srv.Addr(), err)
	}
	return nil
}

func TestStartupRejectsInvalidSavedProxyPorts(t *testing.T) {
	for _, port := range []int{-1, 80, 1023, 65536} {
		t.Run(strconv.Itoa(port), func(t *testing.T) {
			home := t.TempDir()
			useTempHome(t, home)
			t.Setenv("USERPROFILE", home)
			path := filepath.Join(home, ".vscroxy", "settings.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := writeSettings(path, settings{ProxyPort: port}, ""); err != nil {
				t.Fatal(err)
			}
			a := newApp()
			defer a.views.stopSearch()
			if a.srv != nil {
				defer a.srv.Close()
				t.Fatal("invalid saved port must not construct a listening proxy")
			}
			if !strings.Contains(a.errText, "1024 and 65535") {
				t.Fatalf("invalid port error = %q", a.errText)
			}
			if len(a.flows) != 0 || a.library.root == "" || a.envsPath == "" {
				t.Fatal("proxy failure must not seed traffic or hide local asset paths")
			}
		})
	}
}

func TestStartupFailureKeepsLocalAssetsUsable(t *testing.T) {
	home := t.TempDir()
	useTempHome(t, home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".vscroxy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeSettings(filepath.Join(dir, "settings.json"), settings{ProxyPort: 80}, ""); err != nil {
		t.Fatal(err)
	}
	library := &app{chosen: ui.NewSet[int]()}
	library.library.root = filepath.Join(dir, "collections")
	if err := library.persistRequests([]savedRequest{{ID: "kept", Name: "kept", Method: "GET", URL: "https://example.test"}}); err != nil {
		t.Fatal(err)
	}
	if err := saveEnvs(&store.File{Path: filepath.Join(dir, "env.json")}, envFile{Active: "dev", Envs: []environment{{Name: "dev", Vars: map[string]string{"host": "local"}}}}); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer a.views.stopSearch()
	if a.srv != nil {
		t.Cleanup(func() { _ = a.srv.Close() })
	}
	if a.srv != nil || len(a.requests) != 1 || a.activeVars()["host"] != "local" || len(a.flows) != 0 {
		t.Fatalf("failed proxy hid assets or fabricated traffic: requests %v, vars %v, flows %d", a.requests, a.activeVars(), len(a.flows))
	}
	a.openSaved(a.requests[0].key())
	a.composeName = "edited offline"
	if !a.saveComposed() {
		t.Fatal("offline request editing is unavailable")
	}
}

func TestDamagedAssetsStayUntouchedUntilExplicitReload(t *testing.T) {
	home := t.TempDir()
	useTempHome(t, home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".vscroxy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "collections", "Shop"), 0o700); err != nil {
		t.Fatal(err)
	}
	damaged := []string{filepath.Join("collections", "Shop", "Bad.request.json"), "env.json"}
	for _, name := range damaged {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{damaged"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := newApp()
	defer a.views.stopSearch()
	if a.srv != nil {
		defer a.srv.Close()
	}
	a.openCompose()
	a.composeName, a.composeURL = "new", "https://example.test"
	if a.saveComposed() {
		t.Fatal("saving must be refused after a request library load error")
	}
	a.saveCapture(flow{method: "GET", url: "https://example.test"})
	a.openVars()
	a.varsRows = []variableRow{{Name: "token", Initial: "new", HasInitial: true}}
	a.saveVars()
	a.applyVars("dev", nil, map[string]string{"token": "from-script"})
	a.varsOpen = false
	for _, name := range damaged {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(data) != "{damaged" {
			t.Fatalf("%s overwritten: %q, %v", name, data, err)
		}
	}
	tt := newTester(t, a.view, 1280, 800)
	if !tt.HasText("Local assets protected · saving disabled") {
		t.Fatal("load failure must remain visible")
	}
	// Recovery is external repair/move-aside plus a read-only retry, never an
	// implicit overwrite or an automatic destructive reset.
	for _, name := range damaged {
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(dir, name+".backup")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("Reload local assets"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Local assets protected · saving disabled") || !a.saveComposed() {
		t.Fatal("explicit reload did not restore saving after files were moved aside")
	}
	a.openVars()
	a.varsRows = []variableRow{{Name: "token", Initial: "recovered", HasInitial: true}}
	a.saveVars()
	f, err := loadEnvs(&store.File{Path: filepath.Join(dir, "env.json")})
	envs := f.Envs
	if err != nil || len(envs) != 1 || envs[0].Vars["token"] != "recovered" {
		t.Fatalf("environment recovery: %v, %v", envs, err)
	}
}

func TestSameSettingsSeesColumnChanges(t *testing.T) {
	base := settings{Columns: columnLayout{Order: []string{"url"}, Widths: map[string]float32{"url": 300}}}
	moved := settings{Columns: columnLayout{Order: []string{"client", "url"}, Widths: map[string]float32{"url": 300}}}
	wider := settings{Columns: columnLayout{Order: []string{"url"}, Widths: map[string]float32{"url": 380}}}
	if sameSettings(base, moved) {
		t.Error("a moved column compared equal")
	}
	if sameSettings(base, wider) {
		t.Error("a wider column compared equal")
	}
	if !sameSettings(base, base) {
		t.Error("the same settings compared different")
	}
	for _, changed := range []settings{
		{InspectorLayout: "bottom", Columns: base.Columns},
		{SideTablePercent: 61, Columns: base.Columns},
		{DiffSplit: 61, Columns: base.Columns},
		{SidebarHidden: true, Columns: base.Columns},
		{ShowJSONPath: true, Columns: base.Columns},
		// A column taken out, put in, or added stays a change to save.
		{HiddenColumns: []string{"host"}, Columns: base.Columns},
		{ShownColumns: []string{"latency"}, Columns: base.Columns},
		{CustomColumns: []customColumn{{Source: sourceQuery, Name: "page"}}, Columns: base.Columns},
	} {
		if sameSettings(base, changed) {
			t.Error("a desktop layout change compared equal")
		}
	}
}

// TestHandEditedConfigIsNotOverwritten checks that a config file edited on
// disk after the app read it is never replaced by a save from stale state,
// that Reload picks the edit up, and that a damaged file stays untouched.
func TestHandEditedConfigIsNotOverwritten(t *testing.T) {
	a := workspaceApp()
	a.sslPath = filepath.Join(t.TempDir(), "ssl.json")
	var err error
	a.srv, err = capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.srv.Close() })
	a.reloadConfig()
	if !a.saveSSL(capture.SSLConfig{Hosts: []string{"app.test"}}) {
		t.Fatal("first save failed")
	}
	edited := []byte(`{"hosts":["hand.test"]}` + "\n")
	if err := os.WriteFile(a.sslPath, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	if a.saveSSL(capture.SSLConfig{Hosts: []string{"stale.test"}}) {
		t.Fatal("a save from stale state replaced a hand edit")
	}
	if disk, _ := os.ReadFile(a.sslPath); string(disk) != string(edited) {
		t.Fatalf("hand edit overwritten: %s", disk)
	}
	last := a.notices[len(a.notices)-1]
	if last.action != "Reload" || last.run == nil {
		t.Fatalf("changed file offered no reload: %+v", last)
	}
	last.run()
	if a.sslHosts != "hand.test" || !a.srv.SSL().Decrypts("hand.test") {
		t.Fatalf("reload did not pick up the edit: %q", a.sslHosts)
	}
	if !a.saveSSL(capture.SSLConfig{Hosts: []string{"hand.test", "next.test"}}) {
		t.Fatal("save after reload failed")
	}
	if info, err := os.Stat(a.sslPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config file is not private: %v %v", info.Mode(), err)
	}

	damaged := []byte(`{"hosts":`)
	if err := os.WriteFile(a.sslPath, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	a.reloadConfig()
	if tt := newTester(t, a.view, 960, 600); !tt.HasText(a.sslPath + " could not be read and is left untouched") {
		t.Fatalf("damaged file not reported: %q", tt.Texts())
	}
	if a.saveSSL(capture.SSLConfig{All: true}) {
		t.Fatal("a damaged file was replaced")
	}
	if disk, _ := os.ReadFile(a.sslPath); string(disk) != string(damaged) {
		t.Fatalf("damaged file changed: %s", disk)
	}
}

// The allow-untrusted list is saved with the other SSL settings, applied to
// the running proxy, and read back on reload.
func TestSSLAllowUntrustedPersists(t *testing.T) {
	a := workspaceApp()
	a.sslPath = filepath.Join(t.TempDir(), "ssl.json")
	var err error
	a.srv, err = capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.srv.Close() })
	a.reloadConfig()
	if !a.saveSSL(capture.SSLConfig{All: true, Exclude: []string{"private.test"}, AllowUntrusted: []string{"api.local", "*.dev.test"}}) {
		t.Fatal("save failed")
	}
	if a.sslUntrusted != "api.local\n*.dev.test" {
		t.Fatalf("draft = %q", a.sslUntrusted)
	}
	if a.sslExclude != "private.test" || a.inspectionConfig().Exclude[0] != "private.test" {
		t.Fatalf("exclude = %q, config = %+v", a.sslExclude, a.inspectionConfig())
	}
	if a.srv.SSL().Decrypts("private.test") || !a.srv.SSL().Decrypts("api.test") {
		t.Fatalf("exclude did not win over All: %+v", a.srv.SSL())
	}
	if !a.srv.SSL().AllowsUntrusted("api.local:8443") || !a.srv.SSL().AllowsUntrusted("x.dev.test") || a.srv.SSL().AllowsUntrusted("other.test") {
		t.Fatalf("active rules = %+v", a.srv.SSL().AllowUntrusted)
	}
	a.sslUntrusted, a.sslExclude = "", ""
	a.reloadConfig()
	if a.sslUntrusted != "api.local\n*.dev.test" || a.sslExclude != "private.test" {
		t.Fatalf("reload = %q, exclude = %q", a.sslUntrusted, a.sslExclude)
	}
}

// The Appearance segments change the app, not only the control: the native
// chrome follows the chosen Light, Dark or System appearance.
func TestAppearanceSegmentChangesTheApp(t *testing.T) {
	a := workspaceApp()
	a.settingsOpen, a.settingsTab, a.settingsChoice = true, 3, "3"
	tt := newTester(t, a.view, 760, 560)
	tt.Frame()
	if err := tt.Click("Dark"); err != nil {
		t.Fatalf("Dark: %v", err)
	}
	tt.Frame()
	if a.appearance != "dark" {
		t.Fatalf("appearance = %q, want dark", a.appearance)
	}
	img := tt.Image()
	for _, y := range []int{2, img.Bounds().Dy() - 2} {
		if got, want := img.RGBAAt(100, y), uikit.Dark.Window; got.R != want.R || got.G != want.G || got.B != want.B {
			t.Errorf("window chrome at y=%d = %v, want %v", y, got, want)
		}
	}
	label, ok := tt.Find("How vscroxy looks.")
	if !ok {
		t.Fatal(tt.Texts())
	}
	if got, want := img.RGBAAt(int(label.X)-4, int(label.Y)), uikit.Dark.Background; got.R != want.R || got.G != want.G || got.B != want.B {
		t.Errorf("settings background = %v, want %v", got, want)
	}
}

// The project folder applies when its field loses focus, without a Save
// button. An invalid folder is reported through the same notice as before and
// the applied folder stays as it was.
func TestProjectFolderAppliesOnBlurAndKeepsTheOldValueOnError(t *testing.T) {
	home := t.TempDir()
	useTempHome(t, home)
	a := libraryApp(t)
	a.settingsPath = filepath.Join(home, ".vscroxy", "settings.json")
	a.settingsOpen, a.settingsTab, a.settingsChoice = true, 0, "0"
	project := t.TempDir()
	tt := newTester(t, a.view, 760, 1200)
	setLocale(t, tt, "en-US")
	tt.Frame()

	focus := func() {
		t.Helper()
		field, ok := tt.AccessByRole(ui.RoleTextField, locales.ProjectFolder())
		if !ok {
			t.Fatalf("no project folder field: %v", tt.Texts())
		}
		tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	}
	focus()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(project)
	tt.SetFocused(false)
	tt.Frame()
	if a.projectDir != project {
		t.Fatalf("the folder did not apply on blur: %q, want %q", a.projectDir, project)
	}

	tt.SetFocused(true)
	tt.Frame()
	focus()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(filepath.Join(project, "missing"))
	tt.SetFocused(false)
	tt.Frame()
	if a.projectDir != project {
		t.Fatalf("an invalid folder changed the project: %q, want %q", a.projectDir, project)
	}
	if !strings.Contains(a.message, "is not a folder") {
		t.Fatalf("the invalid folder was not reported: %q", a.message)
	}

	// Enter applies too, so the field fully replaces Save.
	second := t.TempDir()
	focus()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(second)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.projectDir != second {
		t.Fatalf("Enter did not apply the folder: %q, want %q", a.projectDir, second)
	}
}

func TestCertificateClientRowsFoldAndExpand(t *testing.T) {
	a := workspaceApp()
	a.certificates.Clients = []certs.Client{{
		ID: "one", Host: "api.example.com", Format: certs.FormatPEM,
		CertFile: "/tmp/client.pem", KeyFile: "/tmp/client.key",
	}}
	a.settingsOpen, a.settingsTab = true, 6
	tt := newTester(t, a.view, 760, 900)
	tt.Frame()
	if !tt.HasText("PEM · client.pem") {
		t.Fatalf("the folded client row has no summary: %v", tt.Texts())
	}
	if tt.HasText("Key file") || tt.HasText("Certificate format") {
		t.Fatal("the folded client row still shows its file fields")
	}
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Key file") || !tt.HasText("Certificate format") {
		t.Fatalf("expanding the client row did not show its fields: %v", tt.Texts())
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Key file") || !tt.HasText("PEM · client.pem") {
		t.Fatalf("folding the client row did not restore its summary: %v", tt.Texts())
	}
}

// Every Settings card row is a title with its description right under it and
// a control centred beside both. The system proxy row keeps that rhythm, and
// the workspace trust row keeps its count in the description: a trailing
// column of button and count squeezed the same sentence into a narrow one.
func TestSettingsRowsKeepTheTitleAndDescriptionSpacing(t *testing.T) {
	general := NewGallery("settings-general")
	tg := newTester(t, general.View, 760, 900)
	setLocale(t, tg, "en-US")
	tg.Frame()

	// The card's legend above the row has the same words as its title: the
	// row's is the last one of them. A wrapped description is the tallest box
	// with its words.
	text := func(tt *ui.Tester, name string, wrapped bool) (ui.Rect, bool) {
		var found ui.Rect
		for _, info := range tt.AccessAll() {
			if info.Role != ui.RoleText || info.Name != name {
				continue
			}
			if wrapped && info.Bounds.H < found.H || !wrapped && info.Bounds.Y < found.Y {
				continue
			}
			found = info.Bounds
		}
		return found, found.W > 0
	}
	language, ok := text(tg, locales.Language(), false)
	if !ok {
		t.Fatalf("the Language row's title is not drawn: %v", tg.Texts())
	}
	langDesc, ok := tg.Find(locales.LanguageDescription())
	if !ok {
		t.Fatalf("the Language row's description is not drawn: %v", tg.Texts())
	}
	langSelect, ok := tg.AccessByRole(ui.RolePopUpButton, locales.Language())
	if !ok {
		t.Fatalf("the Language row's control is not drawn: %v", tg.Texts())
	}
	// How far the description sits below the title, and how far the control's
	// centre sits from the middle of the two lines.
	langGap := langDesc.Y - (language.Y + language.H)
	langOffset := langSelect.Bounds.Y + langSelect.Bounds.H/2 - (language.Y+langDesc.Y+langDesc.H)/2

	trusted, untrusted := general.a.trustLists()
	trustCount := locales.ProjectDecisionCount(len(trusted), len(untrusted))
	trust, ok := text(tg, locales.WorkspaceTrust(), false)
	if !ok {
		t.Fatalf("the workspace trust title is not drawn: %v", tg.Texts())
	}
	trustDesc, ok := text(tg, locales.WorkspaceTrustHint()+" "+trustCount, true)
	if !ok {
		t.Fatalf("the workspace trust description does not end with its count: %v", tg.Texts())
	}
	// The drawn box adds a few points of ascent/descent rounding to whole
	// lines: three lines measure 51 points at a 16-point line, not 48.
	line := uikit.Scaled(uikit.TextSmall) * uikit.LineSmall
	if trustDesc.H > 3*line+4 {
		t.Errorf("the workspace trust description takes %.1f lines, want at most 3", trustDesc.H/line)
	}
	trustButton, ok := tg.AccessByRole(ui.RoleButton, locales.ManageWorkspaceTrust())
	if !ok {
		t.Fatalf("the workspace trust button is not drawn: %v", tg.Texts())
	}
	if d := trustButton.Bounds.Y + trustButton.Bounds.H/2 - (trust.Y+trustDesc.Y+trustDesc.H)/2; math.Abs(float64(d-langOffset)) > 0.5 {
		t.Errorf("the workspace trust button's centre is %.1f from its lines, the Language row's control %.1f", d, langOffset)
	}

	proxy := NewGallery("settings-proxy")
	tp := newTester(t, proxy.View, 760, 560)
	setLocale(t, tp, "en-US")
	tp.Frame()
	title, ok := tp.Find(locales.UseSystemProxy())
	if !ok {
		t.Fatalf("the system proxy row's title is not drawn: %v", tp.Texts())
	}
	desc, ok := tp.Find(locales.StartCaptureToChangeThis())
	if !ok {
		t.Fatalf("the system proxy row's description is not drawn: %v", tp.Texts())
	}
	if gap := desc.Y - (title.Y + title.H); math.Abs(float64(gap-langGap)) > 0.5 {
		t.Errorf("the system proxy description sits %.1f below its title, the Language row's %.1f", gap, langGap)
	}
	toggle, ok := tp.AccessByRole(ui.RoleSwitch, locales.UseThisAppsProxy())
	if !ok {
		t.Fatalf("the system proxy switch is not drawn: %v", tp.Texts())
	}
	offset := toggle.Bounds.Y + toggle.Bounds.H/2 - (title.Y+desc.Y+desc.H)/2
	if math.Abs(float64(offset-langOffset)) > 0.5 {
		t.Errorf("the system proxy switch's centre is %.1f from its lines, the Language row's control %.1f", offset, langOffset)
	}
}

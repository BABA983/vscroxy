package app

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/clientsetup"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
)

// One-click targets. The labels are the picker's values, so a target can be
// opened from a command without a second identifier.
const (
	clientTargetTerminal  = "Terminal"
	clientTargetChrome    = "Chrome"
	clientTargetFirefox   = "Firefox"
	clientTargetAndroid   = "Android emulator"
	clientTargetIOS       = "iOS simulator"
	clientTargetJava      = "Java"
	clientTargetElectron  = "Electron app"
	clientTargetContainer = "Docker container"
)

var clientTargets = func() []string {
	targets := []string{clientTargetTerminal, clientTargetChrome, clientTargetFirefox, clientTargetAndroid}
	if runtime.GOOS == "darwin" {
		targets = append(targets, clientTargetIOS)
	}
	return append(targets, clientTargetJava, clientTargetElectron, clientTargetContainer)
}()

// clientSetup is the client and device setup dialog. One-click actions change
// only the launched process tree, a temporary browser profile, an emulator's
// reversible proxy setting, a simulator keychain or this app's own Java
// truststore.
type clientSetup struct {
	open   bool
	tab    int // 0 one-click, 1 copyable examples
	target string
	// runtime and url belong to the examples tab.
	runtime string
	url     string

	// addr and caPath are the last listener and CA shown. They survive a
	// stopped listener so commands remain reviewable, while actions stay
	// disabled until capture runs again.
	addr, caPath string

	android        []clientsetup.AndroidDevice
	androidSerial  string
	androidLoaded  bool
	androidLoading bool
	androidProblem string
	// androidApplied remembers the proxy that was present before this app
	// changed it, and the port whose reverse listener it added. androidPending
	// blocks a second Set action while the first adb round trip is in flight.
	androidApplied map[string]androidProxyState
	androidPending bool
	// androidSnippet shows the network security config snippet under the
	// Android actions.
	androidSnippet bool

	javaConfirm bool
	// javaCACerts, javaProblem and javaChecked cache the Java lookup. A failed
	// lookup must not rerun LookPath and stat on every frame.
	javaCACerts string
	javaProblem string
	javaChecked bool

	electronPath string
	container    string
	last         string
	lastTarget   string
	problem      string

	// result carries work done off the UI thread back to drainClientSetup.
	result chan clientSetupResult
}

type clientSetupResult struct {
	target   string
	action   string // devices, launch, android, undo, push, system-ca, ios, java
	what     string // action name, used when the action fails
	success  string // result title, used when it succeeds
	command  string
	err      error
	warning  error
	devices  []clientsetup.AndroidDevice
	serial   string
	previous string
	port     int
}

type androidProxyState struct {
	Previous string `json:"previous"`
	Port     int    `json:"port"`
}

type clientLaunch struct {
	command clientsetup.Argv
	warning error
}

func (a *app) openClientSetup() {
	s := &a.clientUI
	s.open = true
	if s.tab < 0 || s.tab > 1 {
		s.tab = 0
	}
	if s.target == "" {
		s.target = clientTargetTerminal
	}
	if s.runtime == "" {
		s.runtime = "cURL"
	}
	if s.url == "" {
		s.url = "https://example.com/"
	}
	if a.srv != nil && a.srv.Running() {
		s.addr = a.srv.Addr()
	}
	if a.caPath != "" {
		s.caPath = a.caPath
	}
	s.javaCACerts, s.javaProblem, s.javaChecked = "", "", false
	_ = a.clientSetupResults()
}

// openClientSetupTarget opens the dialog on one one-click target, for the
// command palette and the device panel.
func (a *app) openClientSetupTarget(target string) {
	a.openClientSetup()
	a.clientUI.tab = 0
	a.clientUI.target = target
	if target == clientTargetAndroid && !a.clientUI.androidLoaded {
		a.loadAndroidDevices()
	}
}

// openClientSetupExamples opens the dialog's Examples tab on runtime, for the
// guide's developer-tool entries.
func (a *app) openClientSetupExamples(runtime string) {
	a.openClientSetup()
	a.clientUI.tab, a.clientUI.runtime = 1, runtime
}

// clientProxy is the address and CA the dialog shows. A stopped listener keeps
// the last known values for review; only clientProxyReady permits an action.
func (a *app) clientProxy() clientsetup.Proxy {
	s := &a.clientUI
	if a.srv != nil && a.srv.Running() {
		s.addr = a.srv.Addr()
	}
	if a.caPath != "" {
		s.caPath = a.caPath
	}
	return clientsetup.Proxy{Addr: s.addr, CAPath: s.caPath, BundlePath: a.clientBundlePath()}
}

// clientBundlePath is the app-owned system+CA bundle used by clients that
// replace their trust store. It lives beside the settings file.
func (a *app) clientBundlePath() string {
	if a.settingsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsPath), "client-ca-bundle.pem")
}

// ensureClientBundle regenerates the bundle before a terminal launch. Without
// system roots the terminal falls back to NODE_EXTRA_CA_CERTS only.
func (a *app) ensureClientBundle(p *clientsetup.Proxy) error {
	if p.BundlePath == "" {
		return errors.New(locales.ProblemCABundleDir())
	}
	if err := clientsetup.EnsureTrustBundle(p.CAPath, p.BundlePath); err != nil {
		p.BundlePath = ""
		return err
	}
	return nil
}

func (a *app) clientProxyReady() (clientsetup.Proxy, error) {
	p := a.clientProxy()
	if a.srv == nil || !a.srv.Running() {
		return p, errors.New(locales.ProblemStartCapture())
	}
	if p.Addr == "" {
		return p, errors.New(locales.ProblemProxyAddress())
	}
	if p.CAPath == "" {
		return p, errors.New(locales.ProblemCAPath())
	}
	if _, err := os.Stat(p.CAPath); err != nil {
		return p, fmt.Errorf("%s: %w", locales.ProblemCAFile(), err)
	}
	return p, nil
}

func (a *app) clientSetupResults() chan clientSetupResult {
	s := &a.clientUI
	if s.result == nil {
		s.result = make(chan clientSetupResult, 8)
	}
	return s.result
}

// drainClientSetup applies results from terminal, browser, adb, simctl and
// keytool work. It runs before the frame is drawn, on the UI thread.
func (a *app) drainClientSetup() {
	s := &a.clientUI
	if s.result == nil {
		return
	}
	for {
		select {
		case r := <-s.result:
			switch r.action {
			case "devices":
				s.androidLoading, s.androidLoaded = false, true
				if r.err != nil {
					s.android, s.androidProblem, s.androidSerial = nil, r.err.Error(), ""
					a.fail(locales.FindAndroidDevices(), r.err)
					continue
				}
				s.android, s.androidProblem = r.devices, ""
				if !slices.ContainsFunc(s.android, func(d clientsetup.AndroidDevice) bool { return d.Serial == s.androidSerial }) {
					s.androidSerial = ""
					for _, d := range s.android {
						if d.State == "device" {
							s.androidSerial = d.Serial
							break
						}
					}
					if s.androidSerial == "" && len(s.android) > 0 {
						s.androidSerial = s.android[0].Serial // show why it cannot be used
					}
				}
			default:
				if r.action == "android" || r.action == "system-ca" {
					s.androidPending = false
				}
				if r.err != nil {
					s.problem = r.err.Error()
					a.fail(r.what, r.err)
					continue
				}
				s.problem = ""
				if r.command != "" {
					s.last = r.command
					s.lastTarget = r.target
					switch r.action {
					case "android", "undo", "push", "system-ca":
						s.lastTarget = clientTargetAndroid
					case "ios":
						s.lastTarget = clientTargetIOS
					case "java":
						s.lastTarget = clientTargetJava
					}
				}
				switch r.action {
				case "android":
					if androidProxyIsOurProxy(r.previous, r.port) {
						s.problem = locales.DeviceAlreadyPointsAtVscroxy()
						a.warn(s.problem)
						continue
					}
					if s.androidApplied == nil {
						s.androidApplied = make(map[string]androidProxyState)
					}
					if _, exists := s.androidApplied[r.serial]; !exists {
						s.androidApplied[r.serial] = androidProxyState{Previous: r.previous, Port: r.port}
						a.saveAndroidProxyRecords()
					}
				case "undo":
					delete(s.androidApplied, r.serial)
					a.saveAndroidProxyRecords()
				}
				title := cmp.Or(r.success, r.what)
				if r.warning != nil {
					a.notify(notice{level: noticeWarning, text: title, detail: r.warning.Error()})
				} else {
					a.notify(notice{level: noticeSuccess, text: title, detail: r.command})
				}
			}
		default:
			return
		}
	}
}

func (a *app) launchClient(target, what, success string, bundle bool, f func(clientsetup.Proxy) (clientLaunch, error)) {
	p, err := a.clientProxyReady()
	if err != nil {
		a.fail(what, err)
		return
	}
	results := a.clientSetupResults()
	go guarded(func() {
		var warning error
		if bundle {
			warning = a.ensureClientBundle(&p)
		}
		launch, err := f(p)
		if err == nil {
			err = launch.command.Start()
		}
		if err != nil && launch.command.OnStartError != nil {
			launch.command.OnStartError()
		}
		results <- clientSetupResult{
			action:  "launch",
			target:  target,
			what:    what,
			success: success,
			command: commandString(launch.command),
			err:     err,
			warning: errors.Join(warning, launch.warning),
		}
		a.workerReady(clientSetupReady)
	})
}

// commandString renders a command for a notification, or nothing when the
// launcher failed before it could build one.
func commandString(command clientsetup.Argv) string {
	if command.Name == "" {
		return ""
	}
	return command.String(runtime.GOOS == "windows")
}

func (a *app) openInterceptContainer() {
	container := strings.TrimSpace(a.clientUI.container)
	a.launchClient(clientTargetContainer, locales.InterceptContainer(), locales.StartedContainerThroughVscroxy(), true, func(p clientsetup.Proxy) (clientLaunch, error) {
		command, err := clientsetup.OpenContainer(p, container)
		return clientLaunch{command: command}, err
	})
}

func (a *app) openProxiedTerminal() {
	a.launchClient(clientTargetTerminal, locales.OpenProxiedTerminal(), locales.OpenedProxiedTerminal(), true, func(p clientsetup.Proxy) (clientLaunch, error) {
		command, err := clientsetup.OpenTerminal(p)
		return clientLaunch{command: command}, err
	})
}

func (a *app) openProxiedChrome() {
	a.launchClient(clientTargetChrome, locales.OpenProxiedChrome(), locales.OpenedProxiedChrome(), false, func(p clientsetup.Proxy) (clientLaunch, error) {
		profile, err := clientsetup.BrowserProfile("chrome")
		if err != nil {
			return clientLaunch{}, err
		}
		if err := clientsetup.PrepareChromeProfile(profile); err != nil {
			_ = os.RemoveAll(profile)
			return clientLaunch{}, err
		}
		command, err := clientsetup.OpenChrome(p, profile)
		if err != nil {
			_ = os.RemoveAll(profile)
			return clientLaunch{}, err
		}
		command.OnStartError = func() { _ = os.RemoveAll(profile) }
		return clientLaunch{command: command}, nil
	})
}

func (a *app) openProxiedFirefox() {
	a.launchClient(clientTargetFirefox, locales.OpenProxiedFirefox(), locales.OpenedProxiedFirefox(), false, func(p clientsetup.Proxy) (clientLaunch, error) {
		profile, err := clientsetup.BrowserProfile("firefox")
		if err != nil {
			return clientLaunch{}, err
		}
		warning, err := clientsetup.PrepareFirefoxProfile(p, profile)
		if err != nil {
			_ = os.RemoveAll(profile)
			return clientLaunch{}, err
		}
		command, err := clientsetup.OpenFirefox(profile)
		if err != nil {
			_ = os.RemoveAll(profile)
			return clientLaunch{}, err
		}
		command.OnStartError = func() { _ = os.RemoveAll(profile) }
		return clientLaunch{command: command, warning: warning}, nil
	})
}

func (a *app) launchElectronApp() {
	path := strings.TrimSpace(a.clientUI.electronPath)
	if path == "" {
		a.warn(locales.ChooseAnElectronAppFirst())
		return
	}
	a.launchClient(clientTargetElectron, locales.LaunchElectronApp(), locales.LaunchedElectronApp(), false, func(p clientsetup.Proxy) (clientLaunch, error) {
		command, err := clientsetup.OpenElectron(path, p)
		return clientLaunch{command: command}, err
	})
}

func (a *app) loadAndroidDevices() {
	s := &a.clientUI
	if s.androidLoading {
		return
	}
	s.androidLoading, s.androidProblem = true, ""
	results := a.clientSetupResults()
	go guarded(func() {
		devices, err := clientsetup.AndroidDevices()
		results <- clientSetupResult{action: "devices", devices: devices, err: err}
		a.workerReady(clientSetupReady)
	})
}

func (s *clientSetup) androidLabels() []string {
	labels := make([]string, len(s.android))
	for i, device := range s.android {
		labels[i] = device.Label()
	}
	return labels
}

func (s *clientSetup) androidChoice() string {
	for _, device := range s.android {
		if device.Serial == s.androidSerial {
			return device.Label()
		}
	}
	return ""
}

func (s *clientSetup) setAndroidChoice(label string) {
	for _, device := range s.android {
		if device.Label() == label {
			s.androidSerial = device.Serial
			return
		}
	}
}

func (a *app) applyAndroidProxy() {
	s := &a.clientUI
	p, err := a.clientProxyReady()
	if err != nil {
		a.fail(locales.SetAndroidProxy(), err)
		return
	}
	_, port, err := p.HostPort()
	if err != nil {
		a.fail(locales.SetAndroidProxy(), err)
		return
	}
	if s.androidSerial == "" {
		a.warn(locales.ChooseAConnectedAndroidDevice())
		return
	}
	state, hasState := s.androidApplied[s.androidSerial]
	if s.androidPending {
		return
	}
	for _, device := range s.android {
		if device.Serial == s.androidSerial && device.State != "device" {
			a.warn(locales.AndroidDeviceState(device.Serial, device.State))
			return
		}
	}
	serial := s.androidSerial
	s.androidPending = true
	results := a.clientSetupResults()
	go guarded(func() {
		var previous string
		var commands []clientsetup.Argv
		var err error
		if hasState {
			previous = state.Previous
			commands, err = androidRestoreProxy(serial, port, state)
		} else {
			previous, err = clientsetup.ApplyAndroidProxy(serial, port)
			commands, _ = clientsetup.AndroidProxyCommands(serial, port)
		}
		results <- clientSetupResult{
			action:   "android",
			what:     locales.SetAndroidProxy(),
			success:  locales.AndroidProxySet(),
			command:  clientsetup.JoinCommands(commands, runtime.GOOS == "windows"),
			err:      err,
			serial:   serial,
			previous: previous,
			port:     port,
		}
		a.workerReady(clientSetupReady)
	})
}

// androidRestoreProxy re-adds a missing reverse listener when the saved proxy
// still points at this app. It keeps the caller's original proxy value so Undo
// does not lose it. A device that points anywhere else keeps the existing
// refusal: that proxy is not ours to replace.
func androidRestoreProxy(serial string, port int, state androidProxyState) ([]clientsetup.Argv, error) {
	if state.Port != port {
		return nil, errors.New(locales.UndoTheExistingAndroidProxy())
	}
	points, err := clientsetup.AndroidProxyPointsAtLoopback(serial, port)
	if err != nil {
		return nil, err
	}
	if !points {
		return nil, errors.New(locales.UndoTheExistingAndroidProxy())
	}
	reverse, err := clientsetup.AndroidReverseCommand(serial, port)
	if err != nil {
		return nil, err
	}
	return []clientsetup.Argv{reverse}, reverse.Run()
}

func (a *app) clearAndroidProxy() {
	s := &a.clientUI
	if s.androidSerial == "" {
		a.warn(locales.ChooseAConnectedAndroidDevice())
		return
	}
	serial := s.androidSerial
	port, previous := 0, ""
	if p := a.clientProxy(); p.Addr != "" {
		if _, current, err := p.HostPort(); err == nil {
			port = current
		}
	}
	if applied, ok := s.androidApplied[serial]; ok {
		port, previous = applied.Port, applied.Previous
	}
	if port == 0 {
		a.fail(locales.UndoAndroidProxy(), errors.New(locales.ProblemProxyPort()))
		return
	}
	results := a.clientSetupResults()
	go guarded(func() {
		warning, err := clientsetup.ClearAndroidProxy(serial, port, previous)
		commands, _ := clientsetup.AndroidUndoCommands(serial, port, previous)
		results <- clientSetupResult{
			action:  "undo",
			what:    locales.UndoAndroidProxy(),
			success: locales.AndroidProxyRestored(),
			command: clientsetup.JoinCommands(commands, runtime.GOOS == "windows"),
			err:     err,
			warning: warning,
			serial:  serial,
		}
		a.workerReady(clientSetupReady)
	})
}

// forgetAndroidProxy clears only the app's saved undo record. It is for a
// listener that no longer exists (an emulator restart) or a reused serial whose
// old proxy value must not be restored.
func (a *app) forgetAndroidProxy() {
	s := &a.clientUI
	serial := s.androidSerial
	if serial == "" {
		a.warn(locales.ChooseAConnectedAndroidDevice())
		return
	}
	if _, ok := s.androidApplied[serial]; !ok {
		a.warn(locales.NoSavedAndroidProxy(serial))
		return
	}
	delete(s.androidApplied, serial)
	a.saveAndroidProxyRecords()
	a.done(locales.ForgotAndroidProxy(serial))
}

func (a *app) pushAndroidCA() {
	s := &a.clientUI
	p, err := a.clientProxyReady()
	if err != nil {
		a.fail(locales.CopyCaToAndroidDevice(), err)
		return
	}
	if s.androidSerial == "" {
		a.warn(locales.ChooseAConnectedAndroidDevice())
		return
	}
	serial := s.androidSerial
	command, err := clientsetup.AndroidCACopyCommand(serial, p.CAPath)
	if err != nil {
		a.fail(locales.CopyCaToAndroidDevice(), err)
		return
	}
	results := a.clientSetupResults()
	go guarded(func() {
		err := command.Run()
		results <- clientSetupResult{
			action:  "push",
			what:    locales.CopyCAAndroidDevice(),
			success: locales.CopiedCaToAndroidDownloads(),
			command: commandString(command),
			err:     err,
		}
		a.workerReady(clientSetupReady)
	})
}

// installAndroidSystemCA writes the CA into the device's system store. Android
// 14 and later keep that store in the Conscrypt APEX, so the install mounts a
// tmpfs over it in the zygote mount namespaces; a reboot restores the original
// store.
func (a *app) installAndroidSystemCA() {
	s := &a.clientUI
	p, err := a.clientProxyReady()
	if err != nil {
		a.fail(locales.InstallSystemCa(), err)
		return
	}
	if s.androidSerial == "" {
		a.warn(locales.ChooseAConnectedAndroidDevice())
		return
	}
	if s.androidPending {
		return
	}
	for _, device := range s.android {
		if device.Serial == s.androidSerial && device.State != "device" {
			a.warn(locales.AndroidDeviceState(device.Serial, device.State))
			return
		}
	}
	serial := s.androidSerial
	s.androidPending = true
	results := a.clientSetupResults()
	go guarded(func() {
		install, err := clientsetup.InstallAndroidSystemCA(serial, p.CAPath)
		results <- clientSetupResult{
			action:  "system-ca",
			what:    locales.InstallSystemCa(),
			success: locales.InstalledCaInTheAndroidSystemStore(),
			command: clientsetup.JoinCommands(install.Commands, runtime.GOOS == "windows"),
			err:     err,
			serial:  serial,
		}
		a.workerReady(clientSetupReady)
	})
}

func (a *app) installSimulatorCA() {
	p, err := a.clientProxyReady()
	if err != nil {
		a.fail(locales.InstallCaInIosSimulator2(), err)
		return
	}
	results := a.clientSetupResults()
	go guarded(func() {
		command, err := clientsetup.AddSimulatorCA(p.CAPath)
		if err == nil {
			err = command.Run()
		}
		results <- clientSetupResult{
			action:  "ios",
			what:    locales.InstallCAIOSSimulator(),
			success: locales.InstalledCaInIosSimulator(),
			command: commandString(command),
			err:     err,
		}
		a.workerReady(clientSetupReady)
	})
}

func (a *app) javaTruststorePath() string {
	if a.settingsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.settingsPath), "java", "truststore.p12")
}

func (a *app) importJavaCA() {
	p, err := a.clientProxyReady()
	if err != nil {
		a.fail(locales.ImportCaIntoJavaTruststore2(), err)
		return
	}
	keystore := a.javaTruststorePath()
	if keystore == "" {
		a.fail(locales.ImportCaIntoJavaTruststore2(), errors.New(locales.ProblemSettingsDir()))
		return
	}
	results := a.clientSetupResults()
	go guarded(func() {
		commands, err := clientsetup.ImportJavaCA(p, keystore)
		results <- clientSetupResult{
			action:  "java",
			what:    locales.ImportCAJavaTruststore(),
			success: locales.ImportedCaIntoJavaTruststore(),
			command: clientsetup.JoinCommands(commands, runtime.GOOS == "windows"),
			err:     err,
		}
		a.workerReady(clientSetupReady)
	})
}

// loadAndroidProxyRecords reads the previous proxy values saved by earlier
// runs. A damaged file is moved aside before it can be overwritten.
func (a *app) loadAndroidProxyRecords() {
	if a.androidProxyPath == "" {
		return
	}
	data, err := store.ReadFile(a.androidProxyPath, store.AndroidProxy)
	if errors.Is(err, store.ErrNewer) {
		// A newer app wrote these; moving or replacing them would lose its
		// record of the proxy values it still has to restore.
		a.fail(locales.AndroidProxyRecords(), err)
		return
	}
	if data == nil && err == nil {
		return // no file yet: there is nothing to restore
	}
	var doc struct {
		Records map[string]androidProxyState `json:"records"`
	}
	if err == nil {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", a.androidProxyPath, time.Now().UnixNano())
		if renameErr := os.Rename(a.androidProxyPath, backup); renameErr != nil {
			a.androidProxyPath = "" // never overwrite a damaged file behind the user's back
			a.fail(locales.AndroidProxyRecords(), errors.New(locales.ProblemDamagedFileStays(err.Error(), renameErr.Error())))
			return
		}
		a.fail(locales.AndroidProxyRecords(), errors.New(locales.ProblemDamagedFileMoved(err.Error(), backup)))
		return
	}
	a.clientUI.androidApplied = doc.Records
}

func androidProxyIsOurProxy(previous string, port int) bool {
	return port > 0 && strings.EqualFold(strings.TrimSpace(previous), fmt.Sprintf("127.0.0.1:%d", port))
}

// saveAndroidProxyRecords keeps undo information across restarts. It stores only
// the previous proxy and the port whose reverse listener was added.
func (a *app) saveAndroidProxyRecords() {
	if a.androidProxyPath == "" {
		return
	}
	data, err := json.Marshal(a.clientUI.androidApplied)
	if err == nil {
		err = store.WriteFileVersioned(a.androidProxyPath, store.AndroidProxy, append(data, '\n'), "")
	}
	if err != nil {
		a.fail(locales.SaveAndroidProxyRecords(), err)
	}
}

// cleanupClientDirs removes old temporary profiles and terminal scripts that a
// crash left behind. A browser that is still running keeps a recent directory.
func cleanupClientDirs() {
	roots := cleanupRoots(os.TempDir(), runtime.GOOS)
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "linux" {
		if entries, readErr := os.ReadDir(filepath.Join(home, "snap")); readErr == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					roots = append(roots, filepath.Join(home, "snap", entry.Name(), "common"))
				}
			}
		}
	}
	for _, root := range roots {
		_, _ = clientsetup.CleanupOldDirs(root, 7*24*time.Hour)
	}
}

// cleanupRoots includes /tmp because terminal scripts live there even when
// TMPDIR points somewhere else on macOS.
func cleanupRoots(temp, goos string) []string {
	if goos == "windows" {
		return []string{temp}
	}
	if filepath.Clean(temp) == "/tmp" {
		return []string{temp}
	}
	return []string{temp, "/tmp"}
}

// Examples configure only the requesting process. They never install a root
// certificate, change the system proxy, or disable certificate verification.
func clientExample(runtime, addr, ca, target string) string {
	proxy := "http://" + addr
	switch runtime {
	case "Python":
		return fmt.Sprintf("# Requires requests: python -m pip install requests\nimport requests\ns = requests.Session()\ns.trust_env = False\nr = s.get(%q, proxies={\"http\": %q, \"https\": %q}, verify=%q, timeout=30)\nprint(r.status_code, r.text)", target, proxy, proxy, ca)
	case "Node.js":
		return fmt.Sprintf("// npm install https-proxy-agent\nimport https from 'node:https';\nimport {readFileSync} from 'node:fs';\nimport {HttpsProxyAgent} from 'https-proxy-agent';\nhttps.get(%q, {agent: new HttpsProxyAgent(%q), ca: readFileSync(%q)}, res => {\n  console.log(res.statusCode);\n  res.pipe(process.stdout);\n}).on('error', console.error);", target, proxy, ca)
	case "Go":
		return fmt.Sprintf("package main\nimport (\"crypto/tls\"; \"crypto/x509\"; \"fmt\"; \"io\"; \"net/http\"; \"net/url\"; \"os\"; \"time\")\nfunc main() {\n  pem, err := os.ReadFile(%q); if err != nil { panic(err) }\n  roots, err := x509.SystemCertPool(); if err != nil { roots = x509.NewCertPool() }\n  if !roots.AppendCertsFromPEM(pem) { panic(\"invalid CA file\") }\n  proxy, err := url.Parse(%q); if err != nil { panic(err) }\n  client := &http.Client{Timeout: 30*time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), TLSClientConfig: &tls.Config{RootCAs: roots}}}\n  res, err := client.Get(%q); if err != nil { panic(err) }; defer res.Body.Close()\n  fmt.Println(res.Status); io.Copy(os.Stdout, res.Body)\n}", ca, proxy, target)
	default:
		return "curl --noproxy '' --proxy " + shellQuote(proxy) + " --cacert " + shellQuote(ca) + " --url " + shellQuote(target)
	}
}

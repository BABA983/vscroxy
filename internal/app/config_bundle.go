package app

// Import and export of the configuration, for backups and sharing: one JSON
// file with the settings and lists, the rules with the files they answer
// from, the rule scripts and addons, the Host profiles and the breakpoint templates.
// Secrets (the vault) and variables are not part of it.

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/hosts"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/upstream"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const configFormat = "vscroxy-config"

// configBundle is an exported configuration. A Map Local rule's file is in
// Mocks, and its Target is "mocks/" and the name it has there.
type configBundle struct {
	Format   string    `json:"format"`
	Version  int       `json:"version"`
	Exported time.Time `json:"exported"`

	Settings *settings          `json:"settings,omitempty"`
	SSL      *capture.SSLConfig `json:"ssl,omitempty"`
	// Lists are the ignore and allow lists, by file name.
	Lists map[string][]string `json:"lists,omitempty"`

	Rules     []capture.Rule    `json:"rules,omitempty"`
	Mocks     map[string][]byte `json:"mocks,omitempty"`
	Scripts   map[string]string `json:"scripts,omitempty"`
	Addons    map[string]string `json:"addons,omitempty"`
	Templates []bpTemplate      `json:"breakpointTemplates,omitempty"`

	Hosts     *hosts.Set        `json:"hosts,omitempty"`
	HostsText map[string]string `json:"hostsText,omitempty"`
}

// The parts of a bundle an import can replace.
const (
	partRules = iota
	partHosts
	partSettings
)

// configImport is a bundle read from a file, waiting for the user to choose
// what it replaces.
type configImport struct {
	open      bool
	importing bool
	path      string
	bundle    configBundle
	parts     [3]bool
}

// currentSettings are the settings as they are now.
func (a *app) currentSettings() settings {
	certificates := a.certificates.Clone()
	certificates.Secrets, certificates.SecretsProblem = nil, ""
	trusted, untrusted := a.trustLists()
	return settings{
		Appearance:           a.appearance,
		Zoom:                 a.zoom,
		LogLevel:             a.logLevel,
		Language:             a.language,
		SidebarWidth:         a.sidebarWidth,
		PanelHeight:          a.bottom.height,
		PanelWide:            a.bottom.wide,
		CaptureGroupPercent:  a.workbench.captureGroupPercent,
		TablePercent:         a.tablePercent,
		RightSidebar:         a.rightSidebar.open,
		RightSidebarWidth:    a.rightSidebar.width,
		InspectorLayout:      a.workbench.layout,
		SideTablePercent:     a.workbench.sidePercent,
		RestoreLastSession:   new(a.restoreLastSession),
		TrayAnimation:        new(a.trayAnimation),
		LastSession:          a.lastSessionState(),
		CaptureSplit:         a.workbench.captureSplit,
		CaptureGroups:        slices.Clone(a.workbench.captureGroups),
		CaptureFocus:         a.workbench.captureFocus,
		DiffSplit:            a.diffSplit,
		SidebarHidden:        a.workbench.sidebarHidden,
		ShowJSONPath:         a.showJSONPath,
		SidebarClosed:        a.closedRegions(),
		FavoriteDomains:      slices.Clone(a.favoriteDomains),
		SidebarPaneHeights:   a.paneHeightValues(),
		Columns:              savedLayout(a.columns),
		CustomColumns:        a.customColumns,
		HiddenColumns:        a.hiddenColumns,
		ShownColumns:         a.shownColumns,
		KeyLogPath:           a.keyLogPath,
		ProjectDir:           a.projectDir,
		ProxyPort:            a.proxyPort,
		BreakWait:            a.breakWaitSeconds,
		SOCKSOn:              a.socksOn,
		SOCKSPort:            a.socksPort,
		SOCKSAuth:            a.socksAuth,
		SOCKSUsername:        a.socksUsername,
		SOCKSPassword:        a.socksPassword,
		ReverseProxies:       slices.Clone(a.reverses),
		Certificates:         certificates,
		Upstream:             a.upstreamCfg.Clone(),
		SystemProxyBypass:    slices.Clone(a.systemProxyBypass),
		SystemProxyBypassSet: a.systemProxyBypassSet,
		SystemProxyOn:        a.systemProxyOn,
		VaultScripts:         a.vault.scripts,
		CookiePersistence:    a.cookiePersistence,
		LocalControl:         a.localControl,
		DisableUpdateCheck:   !a.updateCheck,
		LastRunVersion:       a.lastRunVersion,
		DismissedNotices:     slices.Clone(a.dismissedNotices),
		TrustedLinkHosts:     slices.Clone(a.trustedLinkHosts),
		TrustedProjects:      trusted,
		UntrustedProjects:    untrusted,
		AttentionSignals:     a.attentionMode(),
		Guide:                a.guide,
		AllowList:            a.allowOn,
		FlowLimit:            a.flowLimit,
		MemoryLimit:          a.memoryLimit,
		DiskLimit:            a.diskLimit,
		HistoryLimit:         a.historyLimit,
		HistorySizeMB:        a.historySizeMB,
		URLHistory:           slices.Clone(a.urlHistory.entries),
		FilterHistory:        slices.Clone(a.filterHistory.entries),
		CustomMethods:        slices.Clone(a.customMethods),
	}
}

// configLists are the list files a bundle carries and the text each holds.
func (a *app) configLists() map[string]*string {
	return map[string]*string{
		a.ignorePath: &a.ignoreText, a.ignoreAppsPath: &a.ignoreAppsText,
		a.allowPath: &a.allowText, a.allowAppsPath: &a.allowAppsText,
	}
}

// exportConfig gathers the configuration. notes say what it could not take
// along: folders and files a Map Local rule answers from that are not there
// or too large stay paths on this computer.
func (a *app) exportConfig() (b configBundle, notes []string) {
	s := a.currentSettings()
	// The key log, project folder, setup guide, cookie retention, attention
	// signals, link approvals, project trust, input history, log level,
	// last-run version, local automation and the remembered system proxy
	// are this computer's: a bundle never carries those elsewhere.
	s.KeyLogPath, s.ProjectDir, s.Guide, s.CookiePersistence, s.LocalControl = "", "", false, false, false
	s.SystemProxyOn = false
	s.TrayAnimation = nil
	s.TrustedLinkHosts, s.URLHistory, s.FilterHistory, s.CustomMethods = nil, nil, nil, nil
	s.TrustedProjects, s.UntrustedProjects = nil, nil
	s.LogLevel = ""
	s.DisableUpdateCheck, s.LastRunVersion = false, ""
	s.DismissedNotices = nil
	s.AttentionSignals = ""
	s.Language = ""      // the reader's language, not the bundle's
	s.SOCKSPassword = "" // a credential, never in a shared bundle
	ssl := a.inspectionConfig()
	b = configBundle{Format: configFormat, Version: 1, Exported: time.Now().UTC(), Settings: &s, SSL: &ssl,
		Lists: map[string][]string{}, Rules: cloneRuleList(a.rules), Mocks: map[string][]byte{}, Scripts: map[string]string{},
		Templates: slices.Clone(a.bpTemplates)}
	for path, text := range a.configLists() {
		if path != "" {
			b.Lists[filepath.Base(path)] = splitHosts(*text)
		}
	}
	packed := map[string]string{} // file → its name in Mocks
	kept := 0
	for i, r := range b.Rules {
		if r.Type != capture.RuleMapLocal {
			continue
		}
		if name, ok := packed[r.Target]; ok {
			b.Rules[i].Target = "mocks/" + name
			continue
		}
		info, err := os.Stat(r.Target)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
			kept++
			continue
		}
		data, err := os.ReadFile(r.Target)
		if err != nil {
			kept++
			continue
		}
		name := filepath.Base(r.Target)
		for n := 2; b.Mocks[name] != nil; n++ {
			ext := filepath.Ext(r.Target)
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(filepath.Base(r.Target), ext), n, ext)
		}
		b.Mocks[name], packed[r.Target] = data, name
		b.Rules[i].Target = "mocks/" + name
	}
	if kept > 0 {
		notes = append(notes, fmt.Sprintf("%d Map Local %s a folder or a missing or large file, kept as a path", kept, plural(kept, "rule answers from", "rules answer from")))
	}
	for _, name := range a.scripts.names {
		b.Scripts[name] = a.scripts.texts[name]
	}
	if len(a.addons.names) > 0 {
		b.Addons = map[string]string{}
		for _, name := range a.addons.names {
			b.Addons[name] = a.addons.texts[name]
		}
	}
	if a.profiles.problem == nil && len(a.profiles.set.Profiles) > 0 {
		set := a.profiles.set
		set.Profiles = slices.Clone(set.Profiles)
		b.Hosts, b.HostsText = &set, map[string]string{}
		for _, p := range set.Profiles {
			b.HostsText[p.Name] = p.Text
		}
	}
	return b, notes
}

func cloneRuleList(list []capture.Rule) []capture.Rule {
	out := slices.Clone(list)
	for i := range out {
		out[i].Headers = list[i].Headers.Clone()
		out[i].Apps, out[i].When = slices.Clone(list[i].Apps), slices.Clone(list[i].When)
		if list[i].Network != nil {
			out[i].Network = new(*list[i].Network)
		}
	}
	return out
}

// parseConfig reads an exported configuration and checks what an import
// would write: the rules, the scripts' and profiles' names.
func parseConfig(data []byte) (configBundle, error) {
	var b configBundle
	if err := json.Unmarshal(data, &b); err != nil {
		return b, fmt.Errorf("not a "+brand.DisplayName+" configuration: %w", err)
	}
	if b.Format != configFormat {
		return b, errors.New("not a " + brand.DisplayName + " configuration")
	}
	if b.Version != 1 {
		return b, fmt.Errorf("configuration version %d is not supported; update %s", b.Version, brand.DisplayName)
	}
	if err := capture.ValidateRules(b.Rules); err != nil {
		return b, err
	}
	for _, r := range b.Rules {
		if name, ok := strings.CutPrefix(r.Target, "mocks/"); ok && r.Type == capture.RuleMapLocal {
			if _, ok := b.Mocks[name]; !ok {
				return b, fmt.Errorf("rule %q answers from %s, which the file does not include", r.Name, name)
			}
		}
	}
	for name := range b.Mocks {
		if name != filepath.Base(name) || strings.HasPrefix(name, ".") {
			return b, fmt.Errorf("mock file name %q is not a plain name", name)
		}
	}
	for name := range b.Scripts {
		if err := capture.CheckScriptName(name); err != nil {
			return b, fmt.Errorf("script %q: %w", name, err)
		}
	}
	for name := range b.Addons {
		if err := request.CheckAddonName(name); err != nil {
			return b, fmt.Errorf("addon %q: %w", name, err)
		}
	}
	if b.Hosts != nil {
		for i, p := range b.Hosts.Profiles {
			if err := b.Hosts.CheckName(p.Name, i); err != nil {
				return b, fmt.Errorf("Host profile %d: %w", i+1, err)
			}
		}
	}
	return b, nil
}

// exportConfigTo writes the configuration as one cancellable progress task.
// The bundle is gathered on the UI thread; only marshalling and the write
// happen on the worker.
func (a *app) exportConfigTo(path string) {
	b, notes := a.exportConfig()
	rules, scripts, profiles := len(b.Rules), len(b.Scripts), len(a.profiles.set.Profiles)
	a.withProgress(progressOptions{
		title:       locales.ExportConfigTask(),
		location:    progressNotification,
		cancellable: true,
	}, func(ctx context.Context, report func(progressReport)) (string, error) {
		report(progressReport{message: locales.ExportConfigTask(), percentage: 20})
		data, err := json.Marshal(b, jsontext.WithIndent("  "))
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		report(progressReport{message: locales.ExportConfigTask(), percentage: 70})
		if err := store.WriteFile(path, append(data, '\n')); err != nil {
			return "", err
		}
		text := locales.ConfigExported(rules, scripts, profiles, filepath.Base(path))
		if len(notes) > 0 {
			text += " · " + strings.Join(notes, "; ")
		}
		return text, nil
	})
}

// importConfig replaces the chosen parts of the configuration with b's. The
// upstream is loaded before any file is written; the window path does that off
// the UI thread, while tests and headless callers use this synchronous form.
func (a *app) importConfig(b configBundle, parts [3]bool) error {
	prepared, _, err := a.prepareImportedUpstream(b, parts, a.upstreamSecrets)
	if err != nil {
		return err
	}
	return a.importConfigPrepared(b, parts, prepared)
}

// prepareImportedUpstream validates and loads the imported upstream without
// touching the running server or this computer's files. A PAC URL fetch is the
// slow part, so callers with a window run this in a goroutine.
func (a *app) prepareImportedUpstream(b configBundle, parts [3]bool, secrets map[string]string) (*upstream.Config, upstream.Settings, error) {
	if !parts[partSettings] || b.Settings == nil || a.srv == nil {
		return nil, upstream.Settings{}, nil
	}
	imported := b.Settings.Upstream.Normalize()
	cfg, err := upstream.New(imported, secrets)
	if err != nil {
		return nil, imported, fmt.Errorf("upstream: %w", err)
	}
	return cfg, imported, nil
}

// startConfigImport preflights the upstream in a cancellable progress task,
// then applies every chosen part on the UI thread. A rejected or cancelled
// upstream changes neither the SSL settings nor the lists.
func (a *app) startConfigImport(b configBundle, parts [3]bool, label string) {
	if a.win == nil {
		// Headless callers, including tests, need the apply to be done
		// before this call returns.
		a.configImport.open = false
		if err := a.importConfig(b, parts); err != nil {
			a.fail(locales.ImportConfiguration(), err)
		} else {
			a.done(locales.ImportedLabel(label))
		}
		return
	}
	secrets := maps.Clone(a.upstreamSecrets)
	var prepared *upstream.Config
	a.withProgress(progressOptions{
		title:       locales.ImportConfigTask(),
		location:    progressNotification,
		cancellable: true,
		settle: func() {
			a.configImport.importing, a.configImport.open = false, false
			changed()
		},
		finish: func() (string, error) {
			if err := a.importConfigPrepared(b, parts, prepared); err != nil {
				return "", err
			}
			return locales.ImportedLabel(label), nil
		},
	}, func(ctx context.Context, report func(progressReport)) (string, error) {
		report(progressReport{message: locales.ImportConfigTask(), percentage: 20})
		loaded, _, err := a.prepareImportedUpstream(b, parts, secrets)
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		report(progressReport{message: locales.ImportConfigTask(), percentage: 80})
		prepared = loaded
		return "", nil
	})
}

// importConfigPrepared writes the chosen parts after the upstream preflight
// succeeded, then reloads everything from disk.
func (a *app) importConfigPrepared(b configBundle, parts [3]bool, prepared *upstream.Config) error {
	if parts[partRules] {
		if a.rulesPath == "" {
			return errors.New("rules storage is unavailable")
		}
		rules := cloneRuleList(b.Rules)
		written := map[string]string{}
		var made []capture.Rule
		for i, r := range rules {
			name, ok := strings.CutPrefix(r.Target, "mocks/")
			if r.Type != capture.RuleMapLocal || !ok {
				continue
			}
			if path, ok := written[name]; ok {
				rules[i].Target = path
				continue
			}
			path := filepath.Join(a.mocksDir(), rand.Text()+filepath.Ext(name))
			if err := store.WriteFile(path, b.Mocks[name]); err != nil {
				removeMocks(made)
				return err
			}
			rules[i].Target, written[name] = path, path
			made = append(made, rules[i])
		}
		if err := a.writeRules(rules); err != nil {
			removeMocks(made)
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(b.Scripts)) {
			if err := a.writeScript(&a.scripts, name, b.Scripts[name]); err != nil {
				return err
			}
		}
		for _, name := range slices.Sorted(maps.Keys(b.Addons)) {
			if err := a.writeScript(&a.addons, name, b.Addons[name]); err != nil {
				return err
			}
		}
		if a.bpTemplatesPath != "" {
			if err := a.writeBreakTemplates(slices.Clone(b.Templates)); err != nil {
				return err
			}
		}
		a.ruleUI.open = false
	}
	if parts[partHosts] && b.Hosts != nil && a.profiles.dir != "" {
		set := *b.Hosts
		set.Profiles = slices.Clone(set.Profiles)
		for _, p := range set.Profiles {
			if err := a.file(a.profiles.path(p.Name)).Write([]byte(b.HostsText[p.Name])); err != nil {
				return err
			}
		}
		for _, p := range a.profiles.set.Profiles {
			if set.Index(p.Name) < 0 {
				_ = os.Remove(a.profiles.path(p.Name))
				delete(a.files, a.profiles.path(p.Name))
			}
		}
		data, err := set.MarshalIndex()
		if err == nil {
			err = a.file(filepath.Join(a.profiles.dir, hosts.IndexFile)).Write(data)
		}
		if err != nil {
			return err
		}
		a.profiles.editors = nil
	}
	if parts[partSettings] {
		if b.SSL != nil && a.sslPath != "" && !a.saveSSL(*b.SSL) {
			return errors.New("HTTPS settings were not saved")
		}
		for path := range a.configLists() {
			if lines, ok := b.Lists[filepath.Base(path)]; ok && path != "" {
				if err := a.writeList(path, lines); err != nil {
					return err
				}
			}
		}
		if b.Settings != nil {
			if err := a.applySettingsPrepared(*b.Settings, prepared); err != nil {
				return err
			}
		}
	}
	a.reloadConfig()
	return nil
}

// applySettings is the synchronous entry used outside the import dialog. It
// loads the upstream first, then applies the settings.
func (a *app) applySettings(s settings) error {
	var prepared *upstream.Config
	if a.srv != nil {
		imported := s.Upstream.Normalize()
		cfg, err := upstream.New(imported, a.upstreamSecrets)
		if err != nil {
			return fmt.Errorf("upstream: %w", err)
		}
		prepared = cfg
	}
	return a.applySettingsPrepared(s, prepared)
}

// applySettingsPrepared uses imported settings, keeping this computer's key
// log, setup guide, cookie retention and system proxy intent, and saves them.
// prepared is the already-loaded upstream for s.Upstream; nil means capture is
// unavailable.
func (a *app) applySettingsPrepared(s settings, prepared *upstream.Config) error {
	importedUpstream := s.Upstream.Normalize()
	if a.srv != nil && prepared != nil {
		epoch := a.upstreamEpoch.Add(1)
		a.stopUpstreamRetry()
		a.upstreamLoading = false
		if !a.srv.SetUpstreamPreparedAt(epoch, importedUpstream, prepared) {
			return errors.New("upstream changed while the import was loading")
		}
	}
	a.appearance = s.Appearance
	a.zoom = s.Zoom
	a.restorePanelLayout(s)
	if s.SidebarWidth > 0 {
		a.sidebarWidth = s.SidebarWidth
	}
	a.rightSidebar.open = s.RightSidebar
	a.rightSidebar.splitReady = false
	if s.RightSidebarWidth > 0 {
		a.rightSidebar.width = clampRightSidebar(s.RightSidebarWidth)
	}
	if s.TablePercent > 0 {
		a.tablePercent = s.TablePercent
	}
	a.workbench.layout = inspectorLayout(s.InspectorLayout)
	a.workbench.captureSplit, a.workbench.captureFocus = s.CaptureSplit, s.CaptureFocus
	a.workbench.captureGroups = slices.Clone(s.CaptureGroups)
	a.workbench.sidebarHidden = s.SidebarHidden
	a.showJSONPath = s.ShowJSONPath
	a.regions, a.shutRegions = nil, slices.Clone(s.SidebarClosed)
	a.favoriteDomains = slices.Clone(s.FavoriteDomains)
	a.paneHeights, a.savedHeights = nil, maps.Clone(s.SidebarPaneHeights)
	if s.SideTablePercent > 0 {
		a.workbench.sidePercent = s.SideTablePercent
	}
	if s.DiffSplit > 0 {
		a.diffSplit = s.DiffSplit
	}
	a.setColumns(s.Columns.layout())
	a.customColumns, a.hiddenColumns = slices.Clone(s.CustomColumns), slices.Clone(s.HiddenColumns)
	a.shownColumns = slices.Clone(s.ShownColumns)
	a.proxyPort, a.vault.scripts, a.allowOn = s.ProxyPort, s.VaultScripts, s.AllowList
	if a.attention != nil {
		a.attention.setMode(s.AttentionSignals)
	}
	// A shared bundle never carries the SOCKS5 password. Keep this
	// computer's password when the imported entry asks for authentication;
	// without one, authentication cannot be on, so turn it off instead of
	// accepting any username with an empty password.
	socksAuth, socksPassword := s.SOCKSAuth, s.SOCKSPassword
	if socksAuth && socksPassword == "" {
		socksPassword = a.socksPassword
		if socksPassword == "" {
			socksAuth = false
			a.warn(locales.ImportedSocks5AuthenticationIsOff())
		}
	}
	a.socksOn, a.socksPort, a.socksAuth = s.SOCKSOn, s.SOCKSPort, socksAuth
	a.breakWaitSeconds = s.BreakWait
	a.socksUsername, a.socksPassword = s.SOCKSUsername, socksPassword
	a.resetSOCKSDrafts()
	a.reverses = slices.Clone(s.ReverseProxies)
	// Imported certificate paths and hosts replace this computer's; sealed
	// passphrases stay by ID, so an entry with a new ID needs its passphrase
	// again. Nothing secret is part of a bundle.
	secrets := a.certificates.Secrets
	a.certificates = s.Certificates.Normalize()
	a.certificates.Secrets = secrets
	if a.certProblem != "" {
		a.certificates.SecretsProblem = a.certProblem
	}
	a.certificateUI.loaded, a.certificateUI.dirty = false, false
	// Imported upstream addresses, rules, bypass and PAC replace this
	// computer's; sealed passwords stay by endpoint. A missing password is
	// reported by the upstream settings page, not silently ignored.
	a.upstreamCfg = importedUpstream
	a.upstream = importedUpstream.Summary()
	a.upstreamProblem = ""
	a.systemProxyBypass = slices.Clone(s.SystemProxyBypass)
	a.systemProxyBypassSet = s.SystemProxyBypassSet
	a.systemProxyBypassText = strings.Join(a.systemProxyBypass, "\n")
	a.upstreamUI.loaded = false
	if a.srv != nil {
		a.srv.SetCertificates(a.certificates)
		a.srv.SetBreakWait(a.breakWait())
		if err := a.srv.SetReverseProxies(a.reverseConfigs()); err != nil {
			a.reverseProblem = err.Error()
		}
	}
	a.flowLimit, a.memoryLimit, a.diskLimit = s.FlowLimit, s.MemoryLimit, s.DiskLimit
	a.historyLimit, a.historySizeMB = s.HistoryLimit, s.HistorySizeMB
	a.applyHistoryLimits()
	a.proxyPortInput = ""
	if s.ProxyPort != 0 {
		a.proxyPortInput = fmt.Sprint(s.ProxyPort)
	}
	a.lastSave = time.Time{}
	_ = a.persistSettings()
	return nil
}

// chooseConfigExport asks where to save the configuration.
func (a *app) chooseConfigExport() {
	win := a.win
	go guarded(func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: locales.ExportConfiguration(), DefaultPath: brand.Name + "-config.json",
			Filters: []mygo.FileFilter{{Name: brand.DisplayName + " configuration", Extensions: []string{"json"}}}})
		win.Update(func() {
			if err != nil {
				a.fail(locales.ExportConfiguration(), err)
			} else if path != "" {
				a.exportConfigTo(path)
			}
		})
	})
}

// chooseConfigImport asks for a configuration file and shows what it holds.
func (a *app) chooseConfigImport() {
	win := a.win
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.ImportConfiguration(),
			Filters: []mygo.FileFilter{{Name: brand.DisplayName + " configuration", Extensions: []string{"json"}}}})
		var data []byte
		if err == nil && len(paths) > 0 {
			data, err = os.ReadFile(paths[0])
		}
		win.Update(func() {
			if err != nil {
				a.fail(locales.ImportConfiguration(), err)
			} else if len(paths) > 0 {
				a.readConfigImport(paths[0], data)
			}
		})
	})
}

// readConfigImport opens the import dialog on data, or says why it cannot.
func (a *app) readConfigImport(path string, data []byte) {
	b, err := parseConfig(data)
	if err != nil {
		a.fail(locales.ImportConfiguration(), err)
		return
	}
	a.configImport = configImport{open: true, path: path, bundle: b}
	a.configImport.parts = [3]bool{len(b.Rules)+len(b.Scripts)+len(b.Addons)+len(b.Templates) > 0, b.Hosts != nil, b.Settings != nil}
}

// configImportDialog lists what the file holds; the parts chosen replace
// what this computer has.
func (a *app) configImportDialog(t *ui.Theme) {
	in := &a.configImport
	open := bound(&in.open)
	uikit.Modal(open, locales.ImportConfiguration(), func() {
		// The dialog is made as it opens, so it shows the file just read.
		b := in.bundle
		// A part is chosen before the import starts; the signals are read
		// once Replace is pressed. Each starts chosen only when the file
		// holds it (readConfigImport), so a missing part stays off.
		var parts [3]*ui.Signal[bool]
		for i := range parts {
			parts[i] = ui.NewSignal(in.parts[i])
		}
		chosen := func() bool { return parts[0].Peek() || parts[1].Peek() || parts[2].Peek() }
		uikit.DialogColumn(520).Children(func() {
			uikit.DialogTitle(locales.ImportConfiguration())
			uikit.Meta(locales.ExportedFile(filepath.Base(in.path), b.Exported.Local().Format("2006-01-02 15:04")))
			uikit.Prose(locales.ThePartsYouChooseReplace())
			ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				part := func(i int, available bool, label, detail string) {
					ui.Column().Style(style.Gap(t.Space(uikit.SpaceHair))).Disabled(!available).Children(func() {
						uikit.Checkbox(parts[i], label)
						uikit.Meta(detail).Style(style.Padding(0, 0, 0, t.Space(uikit.Space2XL)))
					})
				}
				part(partRules, len(b.Rules)+len(b.Scripts)+len(b.Addons)+len(b.Templates) > 0, "Rules, mocks and scripts",
					fmt.Sprintf("%d %s, %d mock %s, %d %s, %d %s, %d breakpoint %s. Scripts and addons with the same name are replaced.",
						len(b.Rules), plural(len(b.Rules), "rule", "rules"), len(b.Mocks), plural(len(b.Mocks), "file", "files"),
						len(b.Scripts), plural(len(b.Scripts), "script", "scripts"), len(b.Addons), plural(len(b.Addons), "addon", "addons"), len(b.Templates), plural(len(b.Templates), "template", "templates")))
				profiles := 0
				if b.Hosts != nil {
					profiles = len(b.Hosts.Profiles)
				}
				part(partHosts, b.Hosts != nil, "Host profiles", fmt.Sprintf("%d %s, with their switches and order.", profiles, plural(profiles, "profile", "profiles")))
				part(partSettings, b.Settings != nil, "Settings and lists", "Appearance, layout, proxy port, upstream proxy and system proxy bypass, HTTPS decryption, certificates, and the ignore and allow lists.")
			})
			uikit.DialogFooter().Children(func() {
				cancel := uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { in.open = false }))
				cancel.Disabled(see(func() bool { return in.importing }))
				ui.Row().Disabled(see(func() bool { return in.importing || !chosen() })).Children(func() {
					uikit.PrimaryButtonBusy(locales.Replace(), see(func() bool { return in.importing })).
						OnClick(act(func() {
							var selected [3]bool
							for i := range parts {
								selected[i] = parts[i].Peek()
							}
							if a.win == nil {
								if err := a.importConfig(b, selected); err != nil {
									a.fail(locales.ImportConfiguration(), err)
								} else {
									a.done(locales.ImportedLabel(filepath.Base(in.path)))
								}
								in.open = false
								return
							}
							in.importing = true
							a.startConfigImport(b, selected, filepath.Base(in.path))
						}))
				})
			})
		})
	})
}

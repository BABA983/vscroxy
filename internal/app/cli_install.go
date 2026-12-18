package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The command-line tool is a helper inside the app package, as MyGo ships
// bin/vscroxy-cli under the app's resources. The deb and rpm put it on PATH as
// /usr/bin/vscroxy-cli; other layouts get one link from the app:
// /usr/local/bin/vscroxy-cli when that folder is writable, else
// ~/.local/bin/vscroxy-cli. Nothing else is written.
const cliToolName = brand.CLIName

// cliPackageDir is the command directory the deb and rpm own.
const cliPackageDir = "/usr/bin"

var (
	cliSystemDir = "/usr/local/bin"
)

// cliFS is the filesystem the installer may touch. Tests inject a fake one so
// they never reach the real /usr/local/bin.
type cliFS interface {
	Lstat(name string) (os.FileInfo, error)
	Readlink(name string) (string, error)
	Remove(name string) error
	Symlink(oldname, newname string) error
	MkdirAll(path string, perm fs.FileMode) error
}

type osCLIFS struct{}

func (osCLIFS) Lstat(name string) (os.FileInfo, error)       { return os.Lstat(name) }
func (osCLIFS) Readlink(name string) (string, error)         { return os.Readlink(name) }
func (osCLIFS) Remove(name string) error                     { return os.Remove(name) }
func (osCLIFS) Symlink(oldname, newname string) error        { return os.Symlink(oldname, newname) }
func (osCLIFS) MkdirAll(path string, perm fs.FileMode) error { return os.MkdirAll(path, perm) }

// cliInstaller makes and removes the one link. privileges runs a shell command
// with administrator rights; it is nil where the platform has no such prompt,
// so the install falls back to the user's own bin folder.
type cliInstaller struct {
	target     string
	packageDir string
	systemDir  string
	userDir    string
	fs         cliFS
	privileges func(command string) error
	pathEnv    string
}

type cliInstallResult struct {
	path     string
	fallback bool
}

// newCLIInstaller locates the helper in the app package. An error says why the
// button stays disabled: a development build has no packaged helper.
func newCLIInstaller() *cliInstaller {
	home, _ := os.UserHomeDir()
	target, _ := bundledCLIPath()
	return &cliInstaller{
		target: target, packageDir: cliPackageDir, systemDir: cliSystemDir,
		userDir: filepath.Join(home, ".local", "bin"),
		fs:      osCLIFS{}, privileges: adminRunner(), pathEnv: os.Getenv("PATH"),
	}
}

// bundledCLIPath finds vscroxy-cli where MyGo puts helper binaries: the app's
// resources, or its bin folder. It never falls back to PATH, because PATH may
// already hold another copy from an older install.
func bundledCLIPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathResources)
	if err != nil {
		return "", err
	}
	name := cliToolName
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, candidate := range []string{filepath.Join(dir, "bin", name), filepath.Join(dir, name)} {
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0) {
			return candidate, nil
		}
	}
	return "", errors.New("the app package does not include " + brand.CLIName)
}

// install links the tool in the system folder. A link that already points at
// this package is success, and an existing link is replaced.
func (i *cliInstaller) installDirect() error {
	return i.link(i.systemDir)
}

// installUser links the tool in ~/.local/bin, where no administrator is
// needed, and reports whether that folder is on PATH.
func (i *cliInstaller) installUser() (path string, onPath bool, err error) {
	if err := i.link(i.userDir); err != nil {
		return "", false, err
	}
	path = filepath.Join(i.userDir, cliToolName)
	return path, pathOn(i.pathEnv, i.userDir), nil
}

func (i *cliInstaller) link(dir string) error {
	if i.target == "" {
		return errors.New("the app package does not include " + brand.CLIName)
	}
	path := filepath.Join(dir, cliToolName)
	if i.packageOwned(path) {
		return fmt.Errorf("%s is owned by the package", path)
	}
	if info, err := i.fs.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf("%s exists and is not a symbolic link", path)
		}
		target, err := i.fs.Readlink(path)
		if err != nil {
			return err
		}
		if target != i.target {
			return fmt.Errorf("%s points at %s, not this app's %s", path, target, brand.CLIName)
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := i.fs.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return i.fs.Symlink(i.target, path)
}

// ourLink reports whether path is a symbolic link to this app's helper. A
// regular file, or a link the user made to something else, is left alone.
func (i *cliInstaller) ourLink(path string) (bool, error) {
	if i.target == "" {
		return false, nil
	}
	info, err := i.fs.Lstat(path)
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return false, nil
	}
	target, err := i.fs.Readlink(path)
	if err != nil {
		return false, err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target) == filepath.Clean(i.target), nil
}

// packageOwned reports whether path is in the command directory the packages
// own. The app never writes or removes a link there.
func (i *cliInstaller) packageOwned(path string) bool {
	return path != "" && i.packageDir != "" &&
		filepath.Clean(filepath.Dir(path)) == filepath.Clean(i.packageDir)
}

// installPrivileged makes the system link through an administrator prompt.
func (i *cliInstaller) installPrivileged() error {
	if i.privileges == nil {
		return errors.New("this platform has no administrator prompt")
	}
	path := filepath.Join(i.systemDir, cliToolName)
	if ours, err := i.ourLink(path); err == nil {
		if !ours {
			return fmt.Errorf("%s exists and is not this app's %s", path, brand.CLIName)
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return i.privileges("mkdir -p " + shellQuote(i.systemDir) + " && ln -sfn " + shellQuote(i.target) + " " + shellQuote(path))
}

// installAsAdmin makes the system link through the administrator prompt and,
// when that is declined or fails, falls back to the user's own bin folder. It
// reports whether the folder it used is on PATH.
func (i *cliInstaller) installAsAdmin() (cliInstallResult, error) {
	if err := i.installPrivileged(); err == nil {
		return cliInstallResult{path: filepath.Join(i.systemDir, cliToolName)}, nil
	}
	path, onPath, err := i.installUser()
	if err != nil {
		return cliInstallResult{}, err
	}
	return cliInstallResult{path: path, fallback: !onPath}, nil
}

// uninstall removes an installed link. A link that is already gone is success.
func (i *cliInstaller) uninstall(path string) error {
	if path == "" {
		return nil
	}
	if i.packageOwned(path) {
		return fmt.Errorf("%s is owned by the package", path)
	}
	ours, err := i.ourLink(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !ours {
		return fmt.Errorf("%s is not this app's %s; leaving it alone", path, brand.CLIName)
	}
	return i.fs.Remove(path)
}

// uninstallPrivileged removes the system link through an administrator prompt.
func (i *cliInstaller) uninstallPrivileged(path string) error {
	if i.privileges == nil {
		return errors.New("this platform has no administrator prompt")
	}
	if i.packageOwned(path) {
		return fmt.Errorf("%s is owned by the package", path)
	}
	ours, err := i.ourLink(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !ours {
		return fmt.Errorf("%s is not this app's %s; leaving it alone", path, brand.CLIName)
	}
	return i.privileges("rm -f " + shellQuote(path))
}

// installed is the package's command first, then the link the app made:
// /usr/local/bin, then ~/.local/bin. Only a link to this app's helper is
// reported: a user's own file or link stays theirs.
func (i *cliInstaller) installed() (string, bool) {
	for _, dir := range []string{i.packageDir, i.systemDir, i.userDir} {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, cliToolName)
		if ours, err := i.ourLink(path); err == nil && ours {
			return path, true
		}
	}
	return "", false
}

// needsPrivilege says whether a failed write failed because the folder or the
// file needs an administrator.
func needsPrivilege(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)
}

func pathOn(pathEnv, dir string) bool {
	clean := filepath.Clean(dir)
	for _, part := range filepath.SplitList(pathEnv) {
		if part != "" && filepath.Clean(part) == clean {
			return true
		}
	}
	return false
}

// adminRunner is an osascript "with administrator privileges" prompt on
// macOS. The app asks for consent itself before calling it, so the system
// prompt is the second confirmation.
func adminRunner() func(string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return func(command string) error {
		script := "do shell script " + appleScriptQuote(command) + " with administrator privileges"
		out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
		if err != nil {
			message := strings.TrimSpace(string(out))
			if message == "" {
				return err
			}
			return fmt.Errorf("%s", message)
		}
		return nil
	}
}

func appleScriptQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// cliInstallState is the Settings row's view of the package helper and the
// link it has, if any. It holds no file of its own.
type cliInstallState struct {
	installer *cliInstaller
	target    string
	installed string
	missing   bool
	busy      bool
	askAdmin  bool
	uninstall bool
}

func (a *app) cliToolState() *cliInstallState {
	s := &a.cliTool
	if s.installer == nil {
		s.installer = newCLIInstaller()
		s.target = s.installer.target
		s.missing = s.target == ""
		s.installed, _ = s.installer.installed()
	}
	return s
}

// refreshCLIInstall re-reads the link, as Settings opening does.
func (a *app) refreshCLIInstall() {
	s := a.cliToolState()
	s.installed, _ = s.installer.installed()
}

// startCLIInstall tries the system folder first. If writing there needs an
// administrator, the caller asks before installing with privileges; until
// then nothing outside the user's own folders is written.
func (a *app) startCLIInstall() {
	s := a.cliToolState()
	if s.busy || s.missing || s.installer.packageOwned(s.installed) {
		return
	}
	err := s.installer.installDirect()
	if err == nil {
		a.finishCLIInstall(cliInstallResult{path: filepath.Join(s.installer.systemDir, cliToolName)})
		return
	}
	if needsPrivilege(err) {
		s.askAdmin, s.uninstall = true, false
		return
	}
	a.fail(locales.CommandLineTool(), err)
}

// finishCLIInstall records what the link now is and says where it went.
func (a *app) finishCLIInstall(result cliInstallResult) {
	s := a.cliToolState()
	s.installed, _ = s.installer.installed()
	if result.fallback {
		a.inform(locales.CliInstalledFallback(result.path))
		return
	}
	a.inform(locales.CliInstalledAt(result.path))
}

// installCLIUser is the fallback after administrator access is declined.
func (a *app) installCLIUser() {
	s := a.cliToolState()
	path, onPath, err := s.installer.installUser()
	if err != nil {
		a.fail(locales.CommandLineTool(), err)
		return
	}
	if onPath {
		a.finishCLIInstall(cliInstallResult{path: path})
		return
	}
	a.finishCLIInstall(cliInstallResult{path: path, fallback: true})
}

// startCLIUninstall removes the link. The system folder may need the same
// administrator confirmation as installing there.
func (a *app) startCLIUninstall() {
	s := a.cliToolState()
	if s.busy || s.installed == "" || s.installer.packageOwned(s.installed) {
		return
	}
	err := s.installer.uninstall(s.installed)
	if err == nil {
		a.finishCLIUninstall(s.installed)
		return
	}
	if needsPrivilege(err) {
		s.askAdmin, s.uninstall = true, true
		return
	}
	a.fail(locales.CommandLineTool(), err)
}

func (a *app) finishCLIUninstall(path string) {
	a.cliToolState().installed = ""
	a.inform(locales.CliUninstalledAt(path))
}

// cliInstallOutcome is what the administrator task did, handed back to the UI
// thread through drain so only that thread writes the Settings row.
type cliInstallOutcome struct {
	install  bool
	path     string
	fallback bool
	err      error
}

// cliSettingsRow is Settings → General's command-line tool: the link's path
// when installed, or the Install button, and Uninstall beside it. A link the
// deb or rpm owns says so and has no buttons; a package without the helper
// says so and keeps Install disabled.
func (a *app) cliSettingsRow(t *ui.Theme) {
	s := a.cliToolState()
	hint := locales.CommandLineToolHint()
	if runtime.GOOS == "linux" {
		hint = locales.CommandLineToolHintLinux()
	}
	if s.missing {
		hint = locales.CliNotInAppBundle()
	}
	present := observeValue(func() bool { return s.installed != "" })
	settingsCardBlock(locales.CommandLineTool(), func() ui.Element {
		return ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			// The path follows installing and removing the link.
			uikit.Meta(derive(func() string {
				installed := s.installed
				switch {
				case installed == "":
					return locales.CliNotInstalled()
				case s.installer.packageOwned(installed):
					return locales.CliInstalledByPackage(shortenHome(installed))
				}
				return locales.CliInstalledAt(shortenHome(installed))
			}).Get).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.DynamicOn(present.Get, func(installed bool) {
				if !installed {
					uikit.SecondaryButton(locales.InstallCliInPath()).
						Disabled(observeValue(func() bool { return s.busy || s.missing }).Get).
						OnClick(act(a.startCLIInstall))
					return
				}
				if s.installer.packageOwned(s.installed) {
					return
				}
				uikit.SecondaryButton(locales.UninstallCli()).
					Disabled(observeField(&s.busy).Get).
					OnClick(act(a.startCLIUninstall))
			})
		})
	}, hint)
}

// finishCLIOutcome applies one administrator task's result on the UI thread.
func (a *app) finishCLIOutcome(o *cliInstallOutcome) {
	if o == nil {
		return
	}
	a.cliTool.busy = false
	switch {
	case o.err != nil:
		a.fail(locales.CommandLineTool(), o.err)
	case o.install:
		a.finishCLIInstall(cliInstallResult{path: o.path, fallback: o.fallback})
	default:
		a.finishCLIUninstall(o.path)
	}
}

// cliInstallModal asks before the installer uses administrator privileges.
// Declining an install falls back to ~/.local/bin; declining an uninstall
// leaves the link where it is.
func (a *app) cliInstallModal() {
	s := &a.cliTool
	open := bindField(&s.askAdmin)
	uikit.ConfirmDialog(open, func() uikit.ConfirmOptions {
		action := locales.CliInstallAdminMessage()
		title := locales.CliNeedsAdminTitle()
		if s.uninstall {
			action = locales.CliUninstallAdminMessage()
		}
		uninstall, path, installer := s.uninstall, s.installed, s.installer
		return uikit.ConfirmOptions{
			Title: title, Message: action, Primary: locales.ContinueAsAdmin(), Cancel: locales.Cancel(),
			OnCancel: act(func() {
				s.askAdmin = false
				if !uninstall {
					a.installCLIUser()
				}
			}),
			OnPrimary: act(func() {
				s.askAdmin = false
				s.busy = true
				go guarded(func() {
					var outcome cliInstallOutcome
					if uninstall {
						outcome = cliInstallOutcome{path: path, err: installer.uninstallPrivileged(path)}
					} else if result, err := installer.installAsAdmin(); err == nil {
						outcome = cliInstallOutcome{install: true, path: result.path, fallback: result.fallback}
					} else {
						outcome = cliInstallOutcome{err: err}
					}
					a.mu.Lock()
					a.pendingCLI = &outcome
					a.mu.Unlock()
					a.invalidate()
				})
			}),
		}
	})
}

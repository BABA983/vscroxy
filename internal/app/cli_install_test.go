package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// fakeCLIFS is the installer's whole filesystem: tests record links and
// permissions here, never in the real /usr/local/bin.
type fakeCLIFS struct {
	entries map[string]string // link path -> target
	dirs    map[string]bool
	denied  map[string]bool
	calls   []string
}

func newFakeCLIFS() *fakeCLIFS {
	return &fakeCLIFS{entries: map[string]string{}, dirs: map[string]bool{}, denied: map[string]bool{}}
}

type fakeCLIInfo struct {
	name string
	mode os.FileMode
}

func (i fakeCLIInfo) Name() string       { return i.name }
func (i fakeCLIInfo) Size() int64        { return 0 }
func (i fakeCLIInfo) Mode() os.FileMode  { return i.mode }
func (i fakeCLIInfo) ModTime() time.Time { return time.Time{} }
func (i fakeCLIInfo) IsDir() bool        { return i.mode.IsDir() }
func (i fakeCLIInfo) Sys() any           { return nil }

func (f *fakeCLIFS) Lstat(name string) (os.FileInfo, error) {
	if _, ok := f.entries[name]; ok {
		return fakeCLIInfo{name: filepath.Base(name), mode: os.ModeSymlink | 0o777}, nil
	}
	if f.dirs[name] {
		return fakeCLIInfo{name: filepath.Base(name), mode: os.ModeDir | 0o755}, nil
	}
	return nil, fs.ErrNotExist
}

func (f *fakeCLIFS) Readlink(name string) (string, error) {
	if target, ok := f.entries[name]; ok {
		return target, nil
	}
	return "", fs.ErrNotExist
}

func (f *fakeCLIFS) Remove(name string) error {
	f.calls = append(f.calls, "remove "+name)
	if _, ok := f.entries[name]; !ok {
		return fs.ErrNotExist
	}
	delete(f.entries, name)
	return nil
}

func (f *fakeCLIFS) Symlink(oldname, newname string) error {
	f.calls = append(f.calls, "symlink "+oldname+" "+newname)
	dir := filepath.Dir(newname)
	if f.denied[dir] {
		return fs.ErrPermission
	}
	if !f.dirs[dir] {
		return fs.ErrNotExist
	}
	f.entries[newname] = oldname
	return nil
}

func (f *fakeCLIFS) MkdirAll(path string, perm fs.FileMode) error {
	f.calls = append(f.calls, "mkdir "+path)
	if f.denied[path] {
		return fs.ErrPermission
	}
	f.dirs[path] = true
	return nil
}

func testCLIInstaller(f *fakeCLIFS) (*cliInstaller, string, string, string) {
	system, user := "/usr/local/bin", "/home/reader/.local/bin"
	target := "/Applications/vscroxy.app/Contents/Resources/bin/vscroxy-cli"
	f.dirs[system] = true
	return &cliInstaller{
		target: target, packageDir: "/usr/bin", systemDir: system, userDir: user, fs: f, pathEnv: "",
	}, system, user, target
}

func TestCLIInstallCreatesTheSymlinkInTheSystemFolder(t *testing.T) {
	f := newFakeCLIFS()
	i, system, _, target := testCLIInstaller(f)
	if err := i.installDirect(); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(system, cliToolName)
	if got := f.entries[link]; got != target {
		t.Fatalf("link %s -> %q, want %q", link, got, target)
	}
	if path, ok := i.installed(); !ok || path != link {
		t.Fatalf("installed = %q, %v", path, ok)
	}
	for path := range f.entries {
		if path != link {
			t.Fatalf("the installer wrote an unexpected path: %s", path)
		}
	}
	for path := range f.dirs {
		if path != system {
			t.Fatalf("the installer made an unexpected directory: %s", path)
		}
	}
}

func TestCLIInstallAsAdminCreatesTheSystemLink(t *testing.T) {
	f := newFakeCLIFS()
	i, system, _, target := testCLIInstaller(f)
	var commands []string
	i.privileges = func(command string) error {
		commands = append(commands, command)
		f.entries[filepath.Join(system, cliToolName)] = target
		return nil
	}
	result, err := i.installAsAdmin()
	if err != nil {
		t.Fatal(err)
	}
	if result.fallback || result.path != filepath.Join(system, cliToolName) {
		t.Fatalf("result = %+v", result)
	}
	if len(commands) != 1 || !strings.Contains(commands[0], "/usr/local/bin") || strings.Contains(commands[0], "/home/") {
		t.Fatalf("admin command = %q", commands)
	}
}

func TestCLIInstallFallsBackWhenAdminIsDeclined(t *testing.T) {
	f := newFakeCLIFS()
	i, system, user, target := testCLIInstaller(f)
	f.denied[system] = true
	i.privileges = func(string) error { return errors.New("the user canceled") }
	if err := i.installDirect(); !needsPrivilege(err) {
		t.Fatalf("system install error = %v, want a privilege error", err)
	}
	result, err := i.installAsAdmin()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(user, cliToolName)
	if result.path != want || !result.fallback {
		t.Fatalf("fallback result = %+v, want %s off PATH", result, want)
	}
	if got := f.entries[want]; got != target {
		t.Fatalf("fallback link -> %q, want %q", got, target)
	}
	if _, ok := f.entries[filepath.Join(system, cliToolName)]; ok {
		t.Fatal("a declined admin install still wrote the system folder")
	}
}

func TestCLIInstallFallbackKnowsWhenTheFolderIsOnPath(t *testing.T) {
	f := newFakeCLIFS()
	i, _, user, _ := testCLIInstaller(f)
	i.privileges = func(string) error { return errors.New("declined") }
	i.pathEnv = "/usr/bin:" + user
	result, err := i.installAsAdmin()
	if err != nil {
		t.Fatal(err)
	}
	if result.path != filepath.Join(user, cliToolName) || result.fallback {
		t.Fatalf("fallback on PATH = %+v", result)
	}
}

func TestCLIIgnoresAndKeepsAForeignLink(t *testing.T) {
	f := newFakeCLIFS()
	i, system, _, _ := testCLIInstaller(f)
	link := filepath.Join(system, cliToolName)
	f.entries[link] = "/usr/bin/true"
	if path, ok := i.installed(); ok {
		t.Fatalf("a foreign link is reported as installed: %s", path)
	}
	if err := i.uninstall(link); err == nil {
		t.Fatal("uninstall removed a link that is not this app's")
	}
	if got := f.entries[link]; got != "/usr/bin/true" {
		t.Fatalf("the user's link became %q", got)
	}
}

func TestCLIInstallDoesNotReplaceAForeignLink(t *testing.T) {
	f := newFakeCLIFS()
	i, system, _, _ := testCLIInstaller(f)
	link := filepath.Join(system, cliToolName)
	f.entries[link] = "/usr/bin/true"
	if err := i.installDirect(); err == nil {
		t.Fatal("install replaced a link that is not this app's")
	}
	if got := f.entries[link]; got != "/usr/bin/true" {
		t.Fatalf("the user's link became %q", got)
	}
}

func TestCLIUninstallRemovesTheLink(t *testing.T) {
	f := newFakeCLIFS()
	i, system, _, target := testCLIInstaller(f)
	link := filepath.Join(system, cliToolName)
	f.entries[link] = target
	if path, ok := i.installed(); !ok || path != link {
		t.Fatalf("installed = %q, %v", path, ok)
	}
	if err := i.uninstall(link); err != nil {
		t.Fatal(err)
	}
	if _, ok := i.installed(); ok {
		t.Fatal("the link is still installed")
	}
	if err := i.uninstall(link); err != nil {
		t.Fatalf("uninstalling an absent link = %v", err)
	}
}

func TestCLIPackageLinkIsInstalled(t *testing.T) {
	f := newFakeCLIFS()
	i, _, _, _ := testCLIInstaller(f)
	i.target = "/opt/vscroxy/bin/vscroxy-cli"
	link := filepath.Join(i.packageDir, cliToolName)
	f.entries[link] = "../../opt/vscroxy/bin/vscroxy-cli"
	path, ok := i.installed()
	if !ok || path != link {
		t.Fatalf("installed = %q, %v; want %q, true", path, ok, link)
	}
	if !i.packageOwned(link) {
		t.Fatalf("%s is not reported as package-owned", link)
	}
}

func TestCLIPackageLinkToAnotherHelperIsNotInstalled(t *testing.T) {
	f := newFakeCLIFS()
	i, _, _, _ := testCLIInstaller(f)
	link := filepath.Join(i.packageDir, cliToolName)
	f.entries[link] = "/usr/bin/true"
	if path, ok := i.installed(); ok {
		t.Fatalf("a foreign package-directory link is reported as installed: %s", path)
	}
}

func TestCLIUninstallNeverRemovesPackageLink(t *testing.T) {
	f := newFakeCLIFS()
	i, _, _, _ := testCLIInstaller(f)
	i.target = "/opt/vscroxy/bin/vscroxy-cli"
	link := filepath.Join(i.packageDir, cliToolName)
	f.entries[link] = "../../opt/vscroxy/bin/vscroxy-cli"
	i.privileges = func(string) error {
		t.Fatal("uninstall asked for administrator privileges for /usr/bin")
		return nil
	}
	if err := i.uninstall(link); err == nil {
		t.Fatal("uninstall removed a package-owned link")
	}
	if err := i.uninstallPrivileged(link); err == nil {
		t.Fatal("privileged uninstall removed a package-owned link")
	}
	if _, ok := f.entries[link]; !ok {
		t.Fatal("the package-owned link is gone")
	}
	if len(f.calls) != 0 {
		t.Fatalf("uninstall touched the filesystem: %v", f.calls)
	}
}

func TestCLIUserLinkStillUninstalls(t *testing.T) {
	f := newFakeCLIFS()
	i, _, user, target := testCLIInstaller(f)
	link := filepath.Join(user, cliToolName)
	f.entries[link] = target
	if path, ok := i.installed(); !ok || path != link {
		t.Fatalf("installed = %q, %v; want %q, true", path, ok, link)
	}
	if err := i.uninstall(link); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.entries[link]; ok {
		t.Fatal("the user link is still installed")
	}
}

func TestCLIPackageLinkShowsAsPackageInstalled(t *testing.T) {
	a := workspaceApp()
	f := newFakeCLIFS()
	i, _, _, _ := testCLIInstaller(f)
	i.target = "/opt/vscroxy/bin/vscroxy-cli"
	link := filepath.Join(i.packageDir, cliToolName)
	f.entries[link] = "../../opt/vscroxy/bin/vscroxy-cli"
	a.cliTool.installer = i
	a.showSettings()
	tt := ui.NewTester(a.settingsView, 760, 1200)
	tt.Frame()
	if want := locales.CliInstalledByPackage(link); !tt.HasText(want) {
		t.Fatalf("Settings does not show %q: %v", want, tt.Texts())
	}
	if tt.HasText(locales.InstallCliInPath()) {
		t.Fatal("Settings still offers Install for the package's command")
	}
	if tt.HasText(locales.UninstallCli()) {
		t.Fatal("Settings still offers Uninstall for the package's command")
	}
	if a.cliTool.installed != link {
		t.Fatalf("installed = %q, want %q", a.cliTool.installed, link)
	}
}

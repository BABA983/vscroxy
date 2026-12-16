package app

import (
	"archive/zip"
	"bytes"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/upstream"
	"github.com/baba983/vscroxy/internal/version"
)

func TestDiagnosticsBundleLeavesOutRequestContentsAndSecrets(t *testing.T) {
	dir := t.TempDir()
	a := workspaceApp()
	a.settingsPath = filepath.Join(dir, "settings.json")
	a.appearance, a.language, a.workbench.layout = "", "", ""
	baseline := a.diagnosticSettings()
	const marker = "private-marker"
	a.errText = "cannot open /home/" + marker
	a.appearance, a.language, a.workbench.layout = marker, marker, marker
	a.projectDir, a.keyLogPath, a.sslHosts = marker, marker, marker
	a.reverses = []reverseProxySetting{{Target: marker}}
	a.upstreamCfg.Credentials = []upstream.Credential{{Proxy: marker, Username: marker}}
	a.upstreamSecrets = map[string]string{marker: marker}
	a.certificates = certs.Settings{
		SigningCA: &certs.SigningCA{CertFile: marker},
		Clients:   []certs.Client{{ID: marker, Host: marker}},
		Servers:   []certs.Server{{ID: marker, Host: marker}},
		Secrets:   map[string]string{marker: marker, certs.SigningKeySecret: marker},
	}
	a.socksUsername, a.socksPassword = "socks-user", "socks-secret"
	for _, spec := range settingSpecs() {
		if spec.secret && !spec.modified(a) {
			t.Fatalf("add a non-default diagnostics fixture for %s", spec.id)
		}
	}
	if a.diagnosticSettings() != baseline {
		t.Fatal("private settings changed the diagnostic summary")
	}
	a.socksOn, a.socksAuth = true, true
	a.flows[0].url = "https://api.example.com/projects?token=query-secret"
	a.flows[0].path = "/projects?token=query-secret"
	a.flows[0].reqBody = "request-body-secret"
	a.requests[0].URL = "https://api.example.com/projects?token=query-secret"
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logs, "vscroxy.log"), []byte("vscroxy starting\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logs, "vscroxy.log.extra"), []byte(marker), 0o600); err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse("https://private-marker@api.example.com/projects?token=query-secret#private-marker")
	if err != nil {
		t.Fatal(err)
	}
	data, err := a.buildDiagnosticsBundle(uikit.Theme(false), target)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	contents := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		contents[f.Name] = string(body)
	}
	for _, name := range []string{"version.txt", "settings.json", "diagnostics.txt", "startup-marks.txt", "logs/vscroxy.log"} {
		if _, ok := contents[name]; !ok {
			t.Fatalf("bundle has no %s: %v", name, keys(contents))
		}
	}
	if !strings.Contains(contents["version.txt"], version.Number) || !strings.Contains(contents["version.txt"], version.Platform()) {
		t.Fatalf("version = %q", contents["version.txt"])
	}
	if !strings.Contains(contents["diagnostics.txt"], "Listener") || !strings.Contains(contents["diagnostics.txt"], "target: https://api.example.com") {
		t.Fatalf("diagnostics = %q", contents["diagnostics.txt"])
	}
	a.diagnostics.demoRunning, a.flows[0].live = true, true
	report := string(a.diagnosticsReport(uikit.Theme(false), target))
	if !strings.Contains(report, "#1 · GET · 200") || strings.Contains(report, "/projects") || strings.Contains(report, "query-secret") {
		t.Fatal("live traffic report must retain method and status without request content")
	}
	for name, text := range contents {
		for _, secret := range []string{marker, "socks-secret", "socks-user", "query-secret", "request-body-secret", "/projects"} {
			if strings.Contains(name, secret) || strings.Contains(text, secret) {
				t.Fatalf("%s carries private data", name)
			}
		}
	}
	settings := contents["settings.json"]
	if !strings.Contains(settings, `"socksAuth": true`) {
		t.Fatal("missing safe authentication flag")
	}
	for _, forbidden := range []string{"socksPassword", "socksUsername", "upstream", "certificates", "projectDir", "keyLogPath"} {
		if strings.Contains(settings, forbidden) {
			t.Fatalf("settings carries %q:\n%s", forbidden, settings)
		}
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

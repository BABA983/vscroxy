package app

import (
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestSendFailureOffersCertificateAllowThenSendAgain(t *testing.T) {
	a := snapshotApp()
	a.sslAll, a.sslHosts, a.sslUntrusted = false, "", ""
	a.addDocument(savedRequest{Method: "GET", URL: "https://127.0.0.1:8443/secure"}, "")
	d := a.requestDocument
	d.sendOutcome = "Network error"
	d.composeResult = `Get "https://127.0.0.1:8443/secure": tls: failed to verify certificate: x509: certificate signed by unknown authority`
	d.sendFailure = &sendFailure{kind: sendErrorTLSUnknownAuthority, host: "127.0.0.1", raw: d.composeResult}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText(locales.SendErrorTLSUnknownAuthority()) {
		t.Fatalf("plain TLS sentence missing: %v", tt.Texts())
	}
	if !tt.HasText(locales.AllowUntrustedCertificateFor("127.0.0.1")) || !tt.HasText(locales.OpenConsole()) {
		t.Fatalf("TLS actions missing: %v", tt.Texts())
	}
	if err := tt.Click(locales.AllowUntrustedCertificateFor("127.0.0.1")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sslUntrusted != "127.0.0.1" || a.sslHosts != "" {
		t.Fatalf("allow list = %q, hosts = %q; want only the allow list, no decryption rule", a.sslUntrusted, a.sslHosts)
	}
	if !a.inspectionConfig().AllowsUntrusted("127.0.0.1") {
		t.Fatal("the saved allow list does not accept the host")
	}
	if !tt.HasText(locales.SendAgain()) {
		t.Fatalf("Send again missing after allowing: %v", tt.Texts())
	}
	if err := tt.Click(locales.OpenConsole()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.responseTab != resViewConsole {
		t.Fatalf("tab = %d, want the Console", d.responseTab)
	}
}

func TestSendFailureNamesDNSAndKeepsTheRawError(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "http://nope.example/"}, "")
	d := a.requestDocument
	raw := "upstream request for nope.example failed: dial tcp: lookup nope.example: no such host"
	d.sendOutcome = "Network error"
	d.composeResult = raw
	d.sendFailure = &sendFailure{kind: sendErrorDNS, host: "nope.example", raw: raw}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText(locales.SendErrorDNS()) || !tt.HasText(locales.OpenConsole()) || !tt.HasText(locales.SendAgain()) {
		t.Fatalf("DNS explanation missing: %v", tt.Texts())
	}
	if strings.Contains(strings.Join(tt.Texts(), "\n"), locales.AllowUntrustedCertificateFor("nope.example")) {
		t.Fatal("a DNS failure offered a certificate exception")
	}
	rect, ok := tt.Find(locales.SendErrorDNS())
	if !ok {
		t.Fatal("DNS sentence has no bounds")
	}
	tt.MoveTo(ui.Point{X: rect.X + 4, Y: rect.Y + rect.H/2})
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(raw) {
		t.Fatalf("raw error is not in the tooltip: %v", tt.Texts())
	}
}

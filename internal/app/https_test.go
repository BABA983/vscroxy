package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestTunnelPanelHasOneDecryptToggle(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.flows = []flow{{id: 1, method: "CONNECT", scheme: "https", host: "api.example.com:443",
		url: "https://api.example.com:443", kind: "connect", status: 200}}
	a.applyFilter()
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()

	toggles := func() []string {
		var names []string
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleButton && (strings.HasPrefix(info.Name, "Decrypt api.example.com") ||
				strings.HasPrefix(info.Name, "Stop decrypting api.example.com")) {
				names = append(names, info.Name)
			}
		}
		return names
	}
	drops := func() int {
		count := 0
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleButton && info.Name == locales.DropOpenConnections() {
				count++
			}
		}
		return count
	}

	if names := toggles(); len(names) != 1 || names[0] != "Decrypt api.example.com:443" {
		t.Fatalf("off tunnel toggle = %v, want exactly Decrypt api.example.com:443", names)
	}
	if drops() != 0 {
		t.Fatal("Drop open connections showed before the host was decrypted")
	}

	a.sslHosts = "api.example.com"
	tt.Frame()
	if names := toggles(); len(names) != 1 || names[0] != "Stop decrypting api.example.com:443" {
		t.Fatalf("on tunnel toggle = %v, want exactly Stop decrypting api.example.com:443", names)
	}
	if drops() != 1 {
		t.Fatal("the decrypted tunnel panel has no Drop open connections button")
	}
}

func TestDecryptHostActionTogglesTheHostList(t *testing.T) {
	a := workspaceApp()
	a.srv = startedTestCapture(t)
	host := "Api.Example.com:443"

	action := a.decryptHostAction(host)
	if action.label != locales.DecryptHost("api.example.com") || action.check != checkOff {
		t.Fatalf("off action = %q checked=%v, want Decrypt api.example.com unchecked", action.label, action.check == checkOn)
	}
	action.run()
	if a.sslHosts != "api.example.com" || !a.inspectionConfig().Decrypts(host) {
		t.Fatalf("decrypt wrote %q, decrypts=%v", a.sslHosts, a.inspectionConfig().Decrypts(host))
	}
	if len(a.notices) == 0 || a.notices[len(a.notices)-1].action != locales.DropOpenConnections() {
		t.Fatalf("decrypt notice = %+v, want the Drop open connections action", a.notices)
	}

	action = a.decryptHostAction(host)
	if action.label != locales.StopDecryptingHost("api.example.com") || action.check != checkOn {
		t.Fatalf("on action = %q checked=%v, want Stop decrypting api.example.com checked", action.label, action.check == checkOn)
	}
	action.run()
	if a.sslHosts != "" || a.inspectionConfig().Decrypts(host) {
		t.Fatalf("stop wrote %q, decrypts=%v", a.sslHosts, a.inspectionConfig().Decrypts(host))
	}

	// With every domain decrypted, an exclusion is the way to stop one host.
	a.sslAll = true
	action = a.decryptHostAction(host)
	if action.check != checkOn {
		t.Fatal("a host decrypted by Every domain must read as checked")
	}
	action.run()
	if a.inspectionConfig().Decrypts(host) || !slices.Contains(a.inspectionConfig().Exclude, "api.example.com") {
		t.Fatalf("stop under Every domain: exclude=%v decrypts=%v", a.inspectionConfig().Exclude, a.inspectionConfig().Decrypts(host))
	}
	a.decryptHostAction(host).run()
	if !a.inspectionConfig().Decrypts(host) || slices.Contains(a.inspectionConfig().Exclude, "api.example.com") {
		t.Fatalf("decrypt again: exclude=%v decrypts=%v", a.inspectionConfig().Exclude, a.inspectionConfig().Decrypts(host))
	}
}

// pausedBreakpointApp starts a real proxy, pauses one request at a breakpoint
// and shows it in the app's dialog. It is the app's real resolution path:
// resolveBreak asks the same server to resume the same exchange.
func pausedBreakpointApp(t *testing.T) (*app, *ui.Tester, capture.Breakpoint) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "upstream")
	}))
	t.Cleanup(upstream.Close)

	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.SetRules([]capture.Rule{{Type: capture.RuleBreak, Match: upstream.URL + "/paused"}})
	srv.SetBreak(true)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	proxyURL, err := url.Parse("http://" + srv.Addr())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := client.Get(upstream.URL + "/paused")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}()
	t.Cleanup(func() {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	var bp capture.Breakpoint
	select {
	case bp = <-srv.Breakpoints():
	case <-time.After(5 * time.Second):
		t.Fatal("no breakpoint")
	}
	a := workspaceApp()
	a.srv = srv
	a.showBreakpoint(&bp)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	return a, tt, bp
}

func TestBreakpointModalKeysResolveThePause(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  ui.Key
		want func(capture.Breakpoint) string
	}{
		{"apply and execute", ui.KeyEnter, func(bp capture.Breakpoint) string {
			return locales.BreakpointContinued(bp.Method, bp.URL)
		}},
		{"continue original", ui.KeyPeriod, func(bp capture.Breakpoint) string {
			return locales.BreakpointContinuedOriginal(bp.Method, bp.URL)
		}},
		{"drop connection", ui.KeyBackslash, func(bp capture.Breakpoint) string {
			return locales.BreakpointDropped(bp.Method, bp.URL)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, bp := pausedBreakpointApp(t)
			// Cmd+. belongs to Start/Stop capture outside this dialog. The
			// dialog's own key must win while it is open.
			tt.Key(ui.Cmd, tc.key)
			if a.bp != nil {
				t.Fatal("the pause was not resolved")
			}
			if want := tc.want(bp); a.message != want {
				t.Fatalf("message = %q, want %q", a.message, want)
			}
		})
	}
}

func TestBreakpointModalDropsOnlyWhenTheButtonExists(t *testing.T) {
	a, tt, _ := pausedBreakpointApp(t)
	a.bp.Phase = capture.PhaseMessage
	a.bp.MessageType = "text"
	a.bpBody = "hello"
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if a.bp == nil {
		t.Fatal("Cmd+\\ dropped a paused WebSocket message, which has no Drop button")
	}
	if a.message != "" {
		t.Fatalf("message = %q", a.message)
	}
}

package app

import (
	"testing"

	"github.com/baba983/vscroxy/locales"
)

func TestTunnelRecordLinkOpensConnectionTab(t *testing.T) {
	a := tunnelApp()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "zh-Hans")
	tt.Frame()
	if err := tt.Click("查看连接记录"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.Decryption()) || tt.HasText(locales.ViewConnectionRecord()) {
		t.Fatal("the tunnel still shows setup instead of its connection record")
	}
	if err := tt.Click(locales.CopyConnectionLog()); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != a.flows[0].conn.log {
		t.Fatal("connection record did not copy this tunnel's log")
	}
}

func TestCaptureTransportErrorActions(t *testing.T) {
	a := workspaceApp()
	openResponseBody(a)
	f := &a.flows[0]
	f.status, f.resBody = 0, ""
	f.conn = conn{errorStage: "TCP", error: "dial tcp: connection refused", log: "TCP failed"}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	for _, label := range []string{locales.CaptureTransportFailed("TCP"), f.conn.error, locales.CaptureCheckPort()} {
		if !tt.HasText(label) {
			t.Errorf("missing failure detail %q", label)
		}
	}
	if tt.HasText(locales.ThisResponseHasNoBody()) || tt.HasText(locales.ResponseBodyFormatLabel()) {
		t.Fatal("connection failure presented as a response")
	}
	if err := tt.Click(locales.CopyError()); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != f.conn.error {
		t.Fatal("copy error must copy only the recorded error")
	}
	if err := tt.Click(locales.ViewConnectionRecord()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.CopyConnectionLog()) {
		t.Fatal("missing connection record")
	}
}

func TestCaptureResponseFeedback(t *testing.T) {
	for _, tc := range []struct {
		method        string
		status        int
		problem, want string
	}{
		{"GET", 200, "", locales.ThisResponseHasNoBody()},
		{"GET", 404, "", locales.ThisResponseHasNoBody()},
		{"HEAD", 200, "", locales.NoResponseBodyExpected("HEAD", "200")},
		{"GET", 204, "", locales.NoResponseBodyExpected("GET", "204")},
		{"GET", 304, "", locales.NoResponseBodyExpected("GET", "304")},
		{"GET", 204, "read failed", locales.NoBodyBytes()},
	} {
		t.Run(tc.want, func(t *testing.T) {
			a := workspaceApp()
			openResponseBody(a)
			f := &a.flows[0]
			f.method, f.status, f.resBody, f.resError = tc.method, tc.status, "", tc.problem
			tt := newTester(t, a.view, 1280, 800)
			tt.Frame()
			if !tt.HasText(tc.want) || tt.HasText(locales.ResponseBodyFormatLabel()) || tt.HasText(locales.ViewConnectionRecord()) {
				t.Fatalf("unexpected empty body UI for %s %d: %v", tc.method, tc.status, tt.Texts())
			}
		})
	}
}

func TestCaptureKeepsRecordedBody(t *testing.T) {
	for _, status := range []int{204, 502} {
		a := workspaceApp()
		openResponseBody(a)
		f := &a.flows[0]
		f.respHeader, f.status, f.resBody = nil, status, "recorded content"
		if status == 502 {
			f.conn = conn{errorStage: "HTTP", error: "upstream closed"}
		}
		tt := newTester(t, a.view, 1280, 800)
		tt.Frame()
		if !tt.HasText(locales.ResponseBodyFormatLabel()) || a.bodyText[0] == nil || a.bodyText[0].Buffer.String() != f.resBody {
			t.Fatalf("status %d hid recorded bytes or their tools", status)
		}
	}
}

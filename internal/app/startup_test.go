package app

import (
	"archive/zip"
	"bytes"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/perf"
	"github.com/baba983/vscroxy/internal/uikit"
)

func TestDiagnosticsBundleIncludesStartupMarks(t *testing.T) {
	perf.Mark("bundle/first")
	perf.Mark("bundle/second")
	a := workspaceApp()
	target, err := url.Parse("https://api.example.com/projects")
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
	for _, file := range zr.File {
		if file.Name != "startup-marks.txt" {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		body, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		first, second := strings.Index(text, "bundle/first"), strings.Index(text, "bundle/second")
		if first < 0 || second < first {
			t.Fatalf("marks out of order in bundle: %q", text)
		}
		if !strings.Contains(text, "ms from process start") {
			t.Fatalf("no durations in %q", text)
		}
		return
	}
	t.Fatal("bundle has no startup-marks.txt")
}

func TestFirstFrameStartsWatchdogUnderStartupLifetime(t *testing.T) {
	a := workspaceApp()
	a.startup = newStartupRunner()
	a.lifecycle = &lifecycle.Lifecycle{}
	a.startupLifetime = lifecycle.NewDisposableStore()
	a.clock = async.NewFakeClock()
	a.watchdogArmed = true
	a.startup.register(startupAfterFirstFrame, startupStep{id: "test.afterShutdown", run: func() {
		t.Fatal("deferred work ran after shutdown")
	}})
	tt := newTester(t, a.view, 1280, 800)
	if a.uiWatchdog == nil {
		t.Fatal("first frame did not start the watchdog")
	}
	// Quit releases it through the store; disposing twice is safe.
	a.startupLifetime.Dispose()
	a.startupLifetime.Dispose()
	tt.Frame()
}

// Exercise newApp's real registration and MyGo's frame queue, without a
// native window. A post during mount would drain before the first paint.
func TestAfterFirstFramePhaseRunsAfterTheFrame(t *testing.T) {
	datadir.Reset()
	t.Cleanup(datadir.Reset)
	t.Setenv(datadir.Env, t.TempDir())
	useTempHome(t, t.TempDir())
	a := newApp()
	t.Cleanup(a.views.stopSearch)
	t.Cleanup(a.stopPlayground)
	t.Cleanup(a.startupLifetime.Dispose)
	if a.srv != nil {
		t.Cleanup(func() { _ = a.srv.Close() })
	}
	a.clock = async.NewFakeClock()
	a.watchdogArmed = true
	if a.uiWatchdog != nil || a.playground != nil || len(a.playgroundRequests()) == 0 {
		t.Fatal("construction should seed the library without starting either service")
	}
	// Run normally registers the native icon call after newApp.
	icons := 0
	a.startup.register(startupAfterFirstFrame, startupStep{id: "shell.setDockIcon", mark: markDockIconDone, run: func() { icons++ }})
	start := len(perf.Marks())
	tt := newTester(t, a.view, 1280, 800)
	if a.uiWatchdog == nil || a.playground != nil || icons != 0 {
		t.Fatal("only the watchdog should be running at first paint")
	}
	tt.Frame()
	if a.playground == nil {
		t.Fatal("the next turn did not start the Playground")
	}
	tt.Frame()
	var marks []string
	for _, event := range perf.Marks()[start:] {
		if event.Name == markFirstFrame || event.Name == markDockIconDone {
			marks = append(marks, event.Name)
		}
	}
	if icons != 1 || !slices.Equal(marks, []string{markFirstFrame, markDockIconDone}) {
		t.Fatalf("icon calls = %d, frame and icon marks = %v", icons, marks)
	}
}

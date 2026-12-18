package app

import (
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// commandTestState is one representative context for the command table. The
// snapshot must answer the same question for every menu, button and shortcut
// that asks for an id in that state.
type commandTestState struct {
	name  string
	setup func(t *testing.T, a *app)
}

func startedTestCapture(t *testing.T) *capture.Server {
	t.Helper()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	return srv
}

func captureTestState(t *testing.T, a *app, srv *capture.Server) {
	t.Helper()
	a.srv = srv
	a.page = pageLive
	a.applyFilter()
	a.picked = 0
	a.chosen.Add(a.flows[0].id)
	a.syncDocument()
}

func openTestDraft(a *app) *requestDocument {
	openDraft(a, a.flows[0])
	a.page = pageRequest
	return a.requestDocument
}

func commandTestStates() []commandTestState {
	return []commandTestState{
		{"capture stopped", func(t *testing.T, a *app) {}},
		{"capturing", func(t *testing.T, a *app) {
			captureTestState(t, a, startedTestCapture(t))
		}},
		{"no document", func(t *testing.T, a *app) {
			a.page, a.requestDocument = pageRequest, nil
		}},
		{"editing", func(t *testing.T, a *app) { openTestDraft(a) }},
		{"sending", func(t *testing.T, a *app) {
			d := openTestDraft(a)
			d.composeWaiting = true
			d.sendCancel = func() {}
		}},
		{"detached inspector", func(t *testing.T, a *app) {
			captureTestState(t, a, startedTestCapture(t))
			a.inspectorDetached = true
		}},
		// Undo and redo share the Z/Y keys with nothing else. After one
		// undo both commands are enabled, so the conflict check sees their
		// keys in the same pass.
		{"undo and redo", func(t *testing.T, a *app) {
			a.deleteFlows([]flow{a.flows[0]})
			a.deleteFlows([]flow{a.flows[0]})
			a.undo()
		}},
	}
}

// commandTestApp frames once to get a real window context, then applies the
// state and starts a new pass so the commands are built from it.
func commandTestApp(t *testing.T, s commandTestState) (*app, *ui.Context) {
	t.Helper()
	a := workspaceApp()
	var c *ui.Context
	tt := newTester(t, func() {
		ctx := ui.Current()
		c = ctx
		a.view()
	}, 1280, 800)
	tt.Frame()
	s.setup(t, a)
	a.updates.publish()
	return a, c
}

func TestShortcutIndexMatchesPalette(t *testing.T) {
	palette := shortcut{ui.Cmd, ui.KeyK}
	if defs := globalCommands().byKey[palette]; len(defs) != 1 || defs[0].id != "app.palette" {
		t.Fatal("opening the palette must not evaluate dynamic command groups")
	}
	for _, state := range commandTestStates() {
		t.Run(state.name, func(t *testing.T) {
			a, _ := commandTestApp(t, state)
			all := a.actions()
			keys := make(map[shortcut]bool)
			for key := range globalCommands().byKey {
				keys[key] = true
			}
			for _, item := range all {
				for _, key := range []shortcut{item.shortcut, item.altShortcut} {
					if key.key != 0 {
						keys[key] = true
					}
				}
			}
			for key := range keys {
				indexed := a.shortcutActions(key)
				for _, text := range []bool{false, true} {
					for _, os := range []string{"linux", "windows", "darwin"} {
						want, fullRun := resolveShortcut(all, key, text, os)
						got, run := resolveShortcut(indexed, key, text, os)
						if got != want || (run == nil) != (fullRun == nil) {
							t.Fatalf("%s text=%t %s: indexed %+v, palette %+v", os, text, key, got, want)
						}
					}
				}
			}
		})
	}
}

// TestKeybindingOwnersAreUnique is the registry's answer to VS Code's
// KeybindingResolver check: Start/Stop and Dock/Detach share a key, and their
// preconditions must leave at most one owner in every context.
func TestKeybindingOwnersAreUnique(t *testing.T) {
	for _, s := range commandTestStates() {
		t.Run(s.name, func(t *testing.T) {
			a, _ := commandTestApp(t, s)
			actions := a.actions()
			if s.name == "undo and redo" {
				for _, id := range []string{"edit.undo", "edit.redo"} {
					if !pick(actions, id).enabled {
						t.Errorf("%s is disabled with an undo and a redo available", id)
					}
				}
			}
			owners := make(map[shortcut][]string)
			for _, x := range actions {
				if !x.enabled {
					continue
				}
				for _, key := range []shortcut{x.shortcut, x.altShortcut} {
					if key.key != 0 {
						owners[key] = append(owners[key], x.id)
					}
				}
			}
			for key, ids := range owners {
				if len(ids) > 1 {
					t.Errorf("%s has %d enabled owners: %v", key, len(ids), ids)
				}
			}
		})
	}
}

func flatActions(items []action) []action {
	var out []action
	for _, x := range items {
		if len(x.items) > 0 {
			out = append(out, flatActions(x.items)...)
			continue
		}
		out = append(out, x)
	}
	return out
}

// checkShared compares only the ids a menu takes from the registry. Row and
// column menus own their targets, so their conditions are a different matter.
func checkShared(t *testing.T, state string, global, items []action, ids ...string) {
	t.Helper()
	for _, id := range ids {
		want := pick(global, id)
		for _, x := range items {
			if x.id != id {
				continue
			}
			if x.enabled != want.enabled {
				t.Errorf("%s: menu %q enabled=%v, registry enabled=%v", state, id, x.enabled, want.enabled)
			}
		}
	}
}

// TestSharedMenusFollowRegistry checks menus that ask for global ids: a menu
// item must never stay enabled when the same command's shortcut and palette
// entry are disabled.
func TestSharedMenusFollowRegistry(t *testing.T) {
	for _, s := range commandTestStates() {
		t.Run(s.name, func(t *testing.T) {
			a, _ := commandTestApp(t, s)
			global := a.actions()
			checkShared(t, s.name, global, flatActions(a.moreActions()),
				"network.client", "network.devices", "capture.export-csv", "capture.filter", "app.settings")
			checkShared(t, s.name, global, a.captureActions(0),
				"capture.stop", "capture.start", "tools.rules", "collection.record", "capture.filter", "edit.undo")
			if d := a.requestDocument; d != nil {
				checkShared(t, s.name, global, a.documentActions(d),
					"request.duplicate", "request.export-http", "request.code", "collection.settings")
			}
			if f, ok := a.current(); ok {
				checkShared(t, s.name, global, a.inspectorActions(f), "inspector.detach", "inspector.dock")
			}
		})
	}
}

// TestDisabledSharedCommandsExplainWhy keeps the explanations of the ids that
// moved from local menus into the registry: a disabled menu item still has to
// say what the reader can do to enable it.
func TestDisabledSharedCommandsExplainWhy(t *testing.T) {
	t.Run("no server", func(t *testing.T) {
		a, _ := commandTestApp(t, commandTestState{
			name: "capture stopped", setup: func(t *testing.T, a *app) {},
		})
		for _, id := range []string{"network.client", "network.devices"} {
			x := pick(a.actions(), id)
			if x.enabled || x.reason != locales.StartCaptureFirst() {
				t.Errorf("%s reason = %q, want %q", id, x.reason, locales.StartCaptureFirst())
			}
		}
	})
	t.Run("unsaved request", func(t *testing.T) {
		a, _ := commandTestApp(t, commandTestState{
			name: "editing", setup: func(t *testing.T, a *app) { openTestDraft(a) },
		})
		d := a.requestDocument
		if x := pick(a.documentActions(d), "collection.settings"); x.enabled || x.reason != locales.SaveRequestToCollectionFirst() {
			t.Errorf("collection.settings enabled=%v reason = %q, want %q", x.enabled, x.reason, locales.SaveRequestToCollectionFirst())
		}
	})
}

func TestRequestCommandTransitionsWithoutWorkspaceRefresh(t *testing.T) {
	a := workspaceApp()
	d := openTestDraft(a)
	check := func(send, download, cancel bool) {
		t.Helper()
		for id, want := range map[string]bool{"request.send": send, "request.send-download": download, "request.cancel-send": cancel} {
			x := pick(a.actions(), id)
			if x.enabled != want {
				t.Fatalf("%s enabled = %v, want %v", id, x.enabled, want)
			}
			if id != "request.cancel-send" {
				decision, run := resolveShortcut(a.actions(), x.shortcut, true, "darwin")
				if decision.id != id || (run != nil) != want {
					t.Fatalf("%s shortcut: %+v", id, decision)
				}
			}
		}
	}
	d.setURL("https://")
	check(false, false, false)
	if pick(a.actions(), "request.send").reason != locales.SendNeedsHost() {
		t.Fatal("missing host reason")
	}
	d.setURL("https://example.org")
	check(true, true, false)
	d.composeWaiting, d.sendCancel = true, func() {}
	check(false, false, true)
	pick(a.actions(), "request.cancel-send").run()
	check(false, false, false)
	d.composeWaiting, d.protocol = false, "MQTT"
	d.setURL("")
	check(true, false, false)
}

func TestRequestCommandsKeepTheirDocument(t *testing.T) {
	a := workspaceApp()
	first := openTestDraft(a)
	send, save := pick(a.actions(), "request.send"), pick(a.actions(), "request.save")
	second := openTestDraft(a)
	a.problems.variableCaret = &quickFixTarget{doc: second, name: "missing"}
	if first == second || !pick(a.documentActions(second), "editor.action.goToReferences").enabled {
		t.Fatal("expected a distinct active tab with a variable target")
	}
	menu := a.documentActions(first)
	if pick(menu, "editor.action.goToReferences").enabled {
		t.Fatal("background menu inherited another tab's caret")
	}
	pick(menu, "request.code").run()
	save.run()
	send.run()
	if a.code.document != first || len(a.requestSaveDocs) != 1 || a.requestSaveDocs[0] != first || a.requestDocument != second || len(a.notificationItems()) != 0 {
		t.Fatal("switching tabs redirected a pending command")
	}
}

// Send keeps the primary button's face while capture is stopped: a click
// explains why nothing was sent and offers to start the capture, rather than
// leaving a disabled button that looks broken.
func TestSendOffersToStartCaptureWhenStopped(t *testing.T) {
	a := workspaceApp()
	d := openTestDraft(a)
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	send := pick(a.actions(), "request.send")
	if !send.enabled {
		t.Fatal("Send is disabled while a draft is editable and the capture is stopped")
	}
	send.run()
	if d.composeWaiting || d.sendOutcome != "" {
		t.Fatal("Send sent the request without a capture")
	}
	notices := a.notificationItems()
	if len(notices) != 1 || notices[0].action != locales.StartCapture() || notices[0].run == nil {
		t.Fatalf("Send's notice does not offer Start capture: %+v", notices)
	}
	d.composeWaiting = true
	a.updates.publish()
	if pick(a.actions(), "request.send").enabled {
		t.Fatal("Send stays enabled while a send is already waiting")
	}
}

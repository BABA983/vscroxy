package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func pasteVerbatim(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	tt.SetClipboard(text)
	box, ok := tt.Find(label)
	if !ok {
		t.Fatal(label)
	}
	// Right-click within the first selection, so MyGo retains all carets.
	tt.RightClickAt(ui.Point{X: box.X + 120, Y: box.Y + 10})
	if err := chooseMenu(tt, locales.PasteVerbatim()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func TestRawPasteMenuCoexistsWithQuickFixes(t *testing.T) {
	a, d := quickFixTestApp(t, savedRequest{Name: "Body", Method: "POST", URL: "https://example.test", Body: "{{tenat}}"})
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.RequestBody()); err != nil {
		t.Fatal(err)
	}
	d.bodyEditor.Select(4, 4)
	tt.Key(ui.Cmd, ui.KeyPeriod)
	tt.Frame()
	if !tt.HasText(locales.ChangeToVariable("tenant")) {
		t.Fatal("the body editor lost its quick fix menu")
	}
}

func TestRawPasteVerbatim(t *testing.T) {
	const clip = "猫\r\n🙂\ré\n\r\n"
	for _, tc := range []struct {
		name, before, want string
		sels               []editor.Selection
	}{
		{"insert", "A\r\nB", "A" + clip + "\r\nB", []editor.Selection{{Anchor: 1, Head: 1}}},
		{"replace", "旧\n", clip, []editor.Selection{{Anchor: 4}}},
		{"multiple", "A\r\nB猫", clip + "\r\nB" + clip, []editor.Selection{{Head: 1}, {Anchor: 6, Head: 3}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.openCompose()
			d := a.requestDocument
			d.composeTab, d.composeBody = composeTabBody, tc.before
			tt := newTester(t, a.view, 1280, 800)
			tt.Frame()
			if err := tt.Click(locales.RequestBody()); err != nil {
				t.Fatal(err)
			}
			d.bodyEditor.SetSelections(tc.sels...)
			pasteVerbatim(t, tt, locales.RequestBody(), clip)
			if got := d.value().Body; got != tc.want {
				t.Fatalf("draft = %q", got)
			}
			tt.Type("!")
			if d.composeBody != strings.ReplaceAll(tc.want, clip, clip+"!") {
				t.Fatalf("typing after paste = %q", d.composeBody)
			}
			tt.Key(ui.Cmd, ui.KeyZ)
			tt.Key(ui.Cmd, ui.KeyZ)
			if d.composeBody != tc.before {
				t.Fatalf("undo = %q", d.composeBody)
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
			if d.composeBody != tc.want {
				t.Fatalf("redo = %q", d.composeBody)
			}
			r := d.value()
			r.ID, r.Name, r.URL = "paste", "Paste", "https://example.test/"
			if saved := libraryRoundTrip(t, []savedRequest{r}); len(saved) != 1 || saved[0].Body != tc.want {
				t.Fatal("reopening the saved draft changed the payload")
			}
		})
	}
}

func TestRawPasteVerbatimEcho(t *testing.T) {
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echo-Type", r.Header.Get("Content-Type"))
		_, err := io.Copy(w, r.Body)
		if err != nil {
			t.Error(err)
		}
	}))
	defer echo.Close()
	srv := requestProxy(t)
	for _, tc := range []struct{ name, clip, headers, pre, want string }{
		{"plain", "猫\r\nZ\r\n", "", "", "猫\r\nZ\r\n"},
		{"variable", "{{animal}}\r\n", "", "", "猫\r\n"},
		{"jsonc", "{\r\n/*note*/\"a\":1,\r\n}", "Content-Type: application/json", "", "{\r\n\"a\":1\r\n}"},
		{"charset header", "猫\r\n", "Content-Type: text/plain; charset=GBK", "", "\xe7\x8c\xab\r\n"},
		{"script", "猫\r\n", "", `pm.request.body.update(pm.request.body.raw + "!")`, "猫\r\n!"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.openCompose()
			d := a.requestDocument
			d.composeTab, d.composeMethod, d.composeURL = composeTabBody, "POST", echo.URL
			d.composeHeaders, d.composePre = tc.headers, tc.pre
			tt := newTester(t, a.view, 1280, 800)
			tt.Frame()
			pasteVerbatim(t, tt, locales.RequestBody(), tc.clip)
			r := d.value().Request
			if !d.bodyEditor.Focused() {
				t.Fatal("right-click paste did not focus the previously unfocused editor")
			}
			if r.Body != tc.clip {
				t.Fatalf("draft = %q", r.Body)
			}
			out := r.Execute(t.Context(), srv, request.Context{}, map[string]string{"animal": "猫"}, nil)
			if out.Err != nil || out.Response == nil {
				t.Fatalf("send: %s: %v", out.Stage, out.Err)
			}
			if tc.headers != "" && "Content-Type: "+out.Response.ResponseHeader.Get("X-Echo-Type") != tc.headers {
				t.Fatal("server received a different content type")
			}
			if got := out.Response.ResponseBody; got != tc.want {
				t.Fatalf("echo = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProtocolPasteVerbatim(t *testing.T) {
	const clip = "{\r\n\"猫\":1\r}\n"
	for _, field := range []string{locales.MqttPublishPayload(), locales.MqttLastWillPayload(), locales.GrpcRequestJson()} {
		t.Run(field, func(t *testing.T) {
			d := &requestDocument{}
			u := d.mqttState()
			tt := newTester(t, func() {
				ui.Current().SetMenuPresentation(ui.PopoverMenus)
				switch field {
				case locales.MqttPublishPayload():
					mqttPayloadEditor(&u.publish.message.Payload, &u.payloadEditor, &u.payloadFor, field, &u.publish.message.Type, 160)
				case locales.MqttLastWillPayload():
					mqttPayloadEditor(&d.mqttConfig.Will.Payload, &u.willPayloadEditor, &u.willPayloadFor, field, &d.mqttConfig.Will.Type, 140)
				default:
					jsonPayload(&d.composeBody, &d.bodyEditor, &d.bodyFor, field)
				}
			}, 800, 600)
			tt.Frame()
			pasteVerbatim(t, tt, field, clip)
			got := d.composeBody
			switch field {
			case locales.MqttPublishPayload():
				got = u.draftMessage().Payload
			case locales.MqttLastWillPayload():
				got = d.value().MQTT.Will.Payload
			}
			if got != clip {
				t.Fatalf("payload = %q", got)
			}
		})
	}
}

func TestSavedMessagePasteKeepsLineEndings(t *testing.T) {
	const clip = "[\r\n1\r]\n"
	for _, protocol := range []string{"gRPC", "Socket.IO"} {
		t.Run(protocol, func(t *testing.T) {
			a := workspaceApp()
			a.openCompose()
			d := a.requestDocument
			d.protocol = protocol
			var label string
			var payload func() string
			view := a.view
			if protocol == "Socket.IO" {
				label = locales.SocketIoArgumentsOf(1)
				d.socketIOConfig.Messages = []request.SocketIOMessageDoc{{Args: "[]"}}
				d.socketIOState().tab = 5
				payload = func() string { return d.value().SocketIO.Messages[0].Args }
			} else {
				label = locales.GrpcMessagePayload()
				d.grpcConfig.Messages = []string{"{}"}
				view = func() { a.grpcSavedMessages(ui.Current().Theme(), d, d.grpcState()) }
				payload = func() string { return d.value().GRPC.Messages[0] }
			}
			tt := newTester(t, view, 1280, 800)
			tt.Frame()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.SetClipboard(clip)
			tt.Key(ui.Cmd, ui.KeyV)
			tt.Frame()
			if got := payload(); got != clip {
				t.Fatalf("saved message = %q", got)
			}
		})
	}
}

package app

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/clientsetup"
	"github.com/baba983/vscroxy/internal/hosts"
	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/rules"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/system"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/upstream"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

// snapshotProfiles is the Host profiles of the design: two on, with a
// conflict and a line that maps nothing, and a subscription.
func snapshotProfiles(a *app) {
	a.profiles.set = hosts.Set{Profiles: []hosts.Profile{
		{Name: "Staging", On: true, Text: "# Staging API\n10.0.3.21   api.example.com auth.example.com\n10.0.3.22   cdn.example.com\nfd00::12    ws.example.com\n*.internal.test = 10.0.9.1\n10.0.3.30   pay.example.com   @ Browser\n10.0.3.4O   img.example.com\n"},
		{Name: "Default", On: true, Text: "10.1.0.8 cdn.example.com\n10.1.0.9 auth.example.com @ curl\n10.1.0.10 static.example.com\n"},
		{Name: "Local", Text: "127.0.0.1 api.example.com cdn.example.com auth.example.com pay.example.com\n"},
		{Name: "Pre-release", Text: "10.2.0.1 api.example.com\n"},
		{Name: "Team hosts", URL: "https://hosts.example.com/team.hosts", Updated: time.Now().Add(-2 * time.Hour), Text: "10.9.0.1 team.example.com\n"},
	}}
	a.profiles.rev++
}

// snapshotCookieManager seeds the jar the Cookies dialog lists: host-only
// cookies on two hosts, a domain cookie under example.com, and a session
// cookie, so both a persisted and an in-memory record show.
func snapshotCookieManager(a *app) {
	expires := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	add := func(origin string, cookies ...*http.Cookie) {
		u, _ := url.Parse(origin)
		a.requestCookies().SetCookies(u, cookies)
	}
	add("https://api.example.com/",
		&http.Cookie{Name: "session", Value: "fake-session", Path: "/", HttpOnly: true},
		&http.Cookie{Name: "theme", Value: "dark", Path: "/", Secure: true, Expires: expires})
	add("https://api.example.com/", &http.Cookie{Name: "csrf", Value: "fake-csrf", Domain: "example.com", Path: "/", Expires: expires})
	add("https://cdn.example.com/", &http.Cookie{Name: "asset_token", Value: "fake-asset", Path: "/assets", Expires: expires})
	a.openCookies()
}

// TestUISnapshots is opt-in: it renders the full theme/width/layout matrix
// and writes files. TestSnapshotText checks the same scenes on every run.
// Neither uses a listener, real traffic, user settings or system proxy.
func TestUISnapshots(t *testing.T) {
	dir := os.Getenv("VSCROXY_SNAPSHOTS")
	if dir == "" {
		t.Skip("set VSCROXY_SNAPSHOTS to an output directory")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("snapshot output directory must be empty; keep the baseline and choose a new directory")
	}
	snapshotUTC(t)
	states := snapshotStates(t)

	manifest := struct {
		Platform string
		Go       string
		Scale    int
		Files    map[string]string
	}{runtime.GOOS + "/" + runtime.GOARCH, runtime.Version(), 1, map[string]string{}}
	write := func(t *testing.T, name string, data []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
		manifest.Files[filepath.ToSlash(name)] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		for _, state := range states {
			widths := []int{1280}
			if state.name == "capture-activity" {
				widths = append(widths, 1120)
			}
			if strings.HasPrefix(state.name, "capture-timing") || strings.HasPrefix(state.name, "capture-search") || state.name == "capture-form-xml" || state.name == "capture-multipart" || state.name == "capture-messagepack" || state.name == "capture-structured-error" {
				widths = append(widths, 960)
			}
			if strings.HasPrefix(state.name, "tools-rules-network") || state.name == "capture-selected" || strings.HasPrefix(state.name, "capture-activity") || state.name == "capture-response-error" || state.name == "capture-no-response" || state.name == "capture-edited" || state.name == "capture-sent" || state.name == "capture-ws" || state.name == "capture-connect" || strings.HasPrefix(state.name, "requests-") || strings.HasPrefix(state.name, "secondary-") || strings.HasPrefix(state.name, "dialog-") || strings.HasPrefix(state.name, "active-tools") {
				widths = append(widths, 960)
			}
			// Live traffic reads in both layouts: the inspector beside the
			// list (the default) and below it.
			layouts := []string{"right"}
			if strings.HasPrefix(state.name, "capture-") {
				layouts = append(layouts, "bottom")
			}
			for _, layout := range layouts {
				for _, width := range widths {
					heights := []int{800}
					if state.short && width == 960 {
						heights = append(heights, 600)
					}
					for _, height := range heights {
						name := fmt.Sprintf("%s-%d", state.name, width)
						if height != 800 {
							name += fmt.Sprintf("x%d", height)
						}
						if layout == "bottom" {
							name += "-stacked"
						}
						t.Run(theme+"/"+name, func(t *testing.T) {
							tt := snapshotTester(t, state, dark, width, height, layout)
							base := filepath.Join(theme, name)
							var b bytes.Buffer
							if err := png.Encode(&b, tt.Image()); err != nil {
								t.Fatal(err)
							}
							write(t, base+".png", b.Bytes())
						})
					}
				}
			}
		}
	}
	if t.Failed() {
		return // A partial run must not publish a success manifest.
	}
	data, err := json.Marshal(manifest, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), append(data, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d artifacts to %s", len(manifest.Files), dir)
}

// TestSnapshotText checks every scene's visible text and menu on one theme
// and width, so a wording change cannot leave the opt-in image export stale.
// The image matrix stays opt-in and covers themes, widths and layouts.
func TestSnapshotText(t *testing.T) {
	snapshotUTC(t)
	for _, state := range snapshotStates(t) {
		t.Run(state.name, func(t *testing.T) {
			tt := snapshotTester(t, state, false, 1280, 800, "right")
			if state.want != "" && !tt.HasText(state.want) {
				t.Fatalf("missing %q: %v", state.want, tt.Texts())
			}
			if state.menu != "" && !snapshotHasMenu(tt, state.menu) {
				t.Fatalf("missing menu item %q: %v", state.menu, tt.Menu())
			}
		})
	}
}

// scrollToward turns the wheel over the nearest area above label that moves it,
// until label's middle is that much closer. It reports whether anything moved.
func scrollToward(tt *ui.Tester, label string) bool {
	from, ok := tt.Find(label)
	if !ok {
		return false
	}
	height := float32(tt.Image().Bounds().Dy())
	x := from.X + from.W/2
	for y := min(from.Y, height-8); y > 0; y -= 24 {
		tt.Scroll(ui.Point{X: x, Y: y}, 0, 60)
		tt.Frame()
		if to, ok := tt.Find(label); !ok || to.Y != from.Y {
			return ok
		}
	}
	return false
}

// snapshotHasMenu checks a drawn menu item. Tester.Menu exposes the top-level
// items; a submenu's label is drawn and visible through HasText.
func snapshotHasMenu(tt *ui.Tester, label string) bool {
	return slices.Contains(tt.Menu(), label) || tt.HasText(label)
}

// snapshotTester renders one scene. The scene table is shared by the default
// text assertions and the opt-in image export.
func snapshotTester(t *testing.T, state snapshot, dark bool, width, height int, layout string) *ui.Tester {
	t.Helper()
	a := snapshotApp()
	a.library.root = filepath.Join(t.TempDir(), "collections")
	a.appearance = appearanceOf(dark)
	a.workbench.layout = layout
	t.Cleanup(a.protobuf.stop)
	t.Cleanup(a.socket.protobuf.stop)
	t.Cleanup(a.jsonQuery.job.stop)
	t.Cleanup(a.columnRead.stop)
	t.Cleanup(func() {
		a.structured[0].stop()
		a.structured[1].stop()
		if a.requestDocument != nil {
			a.requestDocument.structured.stop()
		}
	})
	if state.setup != nil {
		state.setup(a)
	}
	announced := false
	tt := newTester(t, func() {
		c := ui.Current()
		if !announced {
			for _, toast := range state.toasts {
				c.AddToast(toast)
			}
			announced = true
		}
		a.view()
	}, float32(width), float32(height))
	setLocale(t, tt, "en-US")
	// The first frame decides the sidebar's regions from their measured
	// room; a second one lays them out before the scene is clicked.
	tt.Frame()
	if state.act != nil {
		state.act(t, tt)
	}
	// Body inspection and the checks of the system's own settings are
	// asynchronous. Wait for completion, not an arbitrary sleep, and never
	// capture an intermediate frame.
	tt.Frame() // starts the reads a dirty capture body is waiting to make
	deadline := time.NewTimer(time.Minute)
	defer deadline.Stop()
	for !inspectionsIdle(a) || a.certificate.checking || a.systemProxy.checking {
		select {
		case <-deadline.C:
			t.Fatal("the scene did not settle")
		default:
		}
		runtime.Gosched()
		tt.Frame()
	}
	tt.Advance(250 * time.Millisecond) // Complete toast entry motion.
	tt.Frame()
	return tt
}

// snapshotUTC keeps rendered times stable across machines and time zones.
func snapshotUTC(t *testing.T) {
	t.Helper()
	zone := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = zone })
}

type snapshot struct {
	name   string
	setup  func(*app)
	act    func(*testing.T, *ui.Tester)
	want   string
	menu   string // Drawn menu label, included in tt.Image().
	toasts []ui.Toast
	short  bool // Also inspect the modal at the minimum window height.
}

// snapshotStates builds the scenes shared by the text assertions and the
// opt-in image export. Keep this table the only source of scenes.
func snapshotStates(t *testing.T) []snapshot {
	t.Helper()
	// click brings what it presses into view first, as a reader does: a scene
	// is also drawn in the smallest window, where more of it scrolls.
	click := func(label string) func(*testing.T, *ui.Tester) {
		return func(t *testing.T, tt *ui.Tester) {
			t.Helper()
			err := tt.Click(label)
			for range 12 {
				if err == nil || !scrollToward(tt, label) {
					break
				}
				err = tt.Click(label)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	draft := func(a *app) {
		openDraft(a, a.flows[0])
		a.composeTab = composeTabHeaders
	}
	// wizardStep opens the capture-to-collection wizard on one of its steps.
	wizardStep := func(step int) func(*app) {
		return func(a *app) {
			a.openCollectionWizard(a.flows)
			a.collectionUI.step = step
			a.collectionUI.name = "Captured API"
		}
	}
	// graphqlSnapshotDraft is a saved GraphQL request with a loaded schema and
	// two operations, so the selector and the schema toolbar both show.
	graphqlDraft := func(a *app) *requestDocument {
		draft(a)
		a.composeURL = "https://api.example.com/graphql"
		a.composeTab, a.requestDocument.bodyMode = composeTabBody, "GraphQL"
		a.requestDocument.graphql = request.GraphQLBody{
			Query:     "query Search($q: String!, $limit: Int) {\n  search(query: $q, limit: $limit) {\n    __typename\n    ... on User { id name role }\n    ... on Project { id title }\n  }\n}\n\nmutation Save {\n  saveItem(input: { name: \"Demo\", role: ADMIN }) {\n    id\n  }\n}",
			Variables: "{\n  \"q\": \"{{search_term}}\",\n  \"limit\": 10\n}",
			Schema:    appGraphQLSchema, SchemaSource: "https://api.example.com/graphql",
			OperationName: "Search",
		}
		return a.requestDocument
	}

	sent := func(a *app) {
		a.sent, a.sentSet, a.sentAt = a.draft(), true, snapshotTime
		a.response = &capture.Flow{Status: 201, Millis: 47, Bytes: 43, ResponseHeader: http.Header{"Content-Type": {"application/json"}, "X-Tag": {"first", "second"}}, ResponseBody: `{"id":73,"name":"Demo project","active":true}`}
		a.sendOutcome = "Response received"
		a.composeTests = []request.TestResult{{Name: "Created", Pass: true}, {Name: "Project active", Pass: false}}
		a.responseArrived()
	}
	response := func(a *app) {
		draft(a)
		sent(a)
	}
	// A capture edited in place, as its draft.
	edited := func(a *app) {
		a.inlineFlow = a.flows[0].id
		a.requestDocument = a.liveDocument(a.flows[0])
		a.composeURL += "?page=2"
		a.composeTab = composeTabParams
		a.keepLiveDraft()
	}
	grpcDraft := func(a *app) {
		_, schema, data := protoFixture(t)
		a.addDocument(savedRequest{Protocol: "gRPC", Name: "Fetch catalog", URL: "https://api.example.com:443",
			Body: `{"query":"headphones"}`, GRPC: request.GRPCConfig{Method: "/api.Catalog/Fetch", Schema: data}}, "")
		a.grpcState().schema, a.grpcState().loaded = schema, true
	}
	grpcStream := func(a *app) {
		grpcDraft(a)
		a.grpcState().session = &grpcSession{state: "gRPC OK", finished: true, seq: 3,
			header: metadata.Pairs("content-type", "application/grpc", "x-trace", "catalog-73"), trailer: metadata.Pairs("x-result", "complete"),
			events: []grpcEvent{
				{seq: 1, at: snapshotTime, direction: "Out", text: `{"query":"headphones"}`, size: 22},
				{seq: 2, at: snapshotTime.Add(time.Second), direction: "In", text: "{\n  \"title\": \"Studio headphones\",\n  \"delta\": -7,\n  \"counts\": [3, 9],\n  \"state\": \"ACTIVE\"\n}", size: 101},
				{seq: 3, at: snapshotTime.Add(2 * time.Second), direction: "In", text: `{"title":"Travel headphones","delta":3}`, size: 39},
			}}
		for i := range a.grpcState().session.events {
			e := &a.grpcState().session.events[i]
			e.size = len(e.text)
		}
		a.grpcState().selected = 1
	}
	mqttSnapshotDraft := func(a *app) *requestDocument {
		a.addDocument(savedRequest{Protocol: "MQTT", Name: "Telemetry", URL: "mqtts://broker.example.com:8883", MQTT: request.MQTTConfig{
			Version: 5, ClientID: "vscroxy-demo", KeepAlive: 30, ConnectTimeoutMs: 8000,
			Properties: request.MQTTConnectProperties{SessionExpiry: 120, ReceiveMaximum: 20, MaximumPacketSize: 1 << 20,
				UserProperties: []request.MQTTProperty{{Key: "app", Value: "vscroxy"}}},
			Topics: []request.MQTTTopic{
				{Name: "sensors/+/temperature", QoS: 1, NoLocal: true, SubscriptionIdentifier: 7, UserProperties: []request.MQTTProperty{{Key: "team", Value: "telemetry"}}},
				{Name: "commands/#", QoS: 0},
			},
			Messages: []request.MQTTMessage{{Name: "Calibrate", Topic: "commands/device-7", Payload: `{"action":"calibrate"}`, Type: "json", QoS: 1,
				Properties: request.MQTTMessageProperties{ContentType: "application/json", ResponseTopic: "commands/device-7/reply", MessageExpiry: 30}}},
		}}, "")
		return a.requestDocument
	}
	mqttSnapshotStream := func(a *app) {
		d := mqttSnapshotDraft(a)
		d.mqttState().session = &mqttSession{
			state: "Connected", conn: new(request.MQTTClient), clientID: "vscroxy-demo", seq: 5,
			subscriptions: map[string]request.MQTTSubscription{
				"sensors/+/temperature": {Topic: "sensors/+/temperature", QoS: 1},
				"commands/#":            {Topic: "commands/#", QoS: 0},
			},
			events: []mqttEvent{
				{seq: 1, at: snapshotTime, direction: "System", name: "Connected", note: "MQTT 5.0 · client vscroxy-demo · clean start"},
				{seq: 2, at: snapshotTime.Add(time.Second), direction: "System", name: "Subscribed", note: "sensors/+/temperature · QoS 1\ncommands/# · QoS 0"},
				{seq: 3, at: snapshotTime.Add(2 * time.Second), direction: "In", name: "sensors/kitchen/temperature", qos: 1,
					properties: "Content type: application/json\nUser property: site = kitchen",
					payload:    []byte(`{"celsius":21.4,"at":"2026-11-08T09:15:00Z"}`), size: 39},
				{seq: 4, at: snapshotTime.Add(3 * time.Second), direction: "In", name: "sensors/hall/temperature", qos: 1, retain: true,
					properties: "Content type: application/json", payload: []byte(`{"celsius":19.1}`), size: 16},
				{seq: 5, at: snapshotTime.Add(4 * time.Second), direction: "Out", name: "commands/device-7", note: "Calibrate", qos: 1,
					properties: "Content type: application/json\nResponse topic: commands/device-7/reply",
					payload:    []byte(`{"action":"calibrate"}`), size: 21},
			},
		}
		d.mqttUI.tab = 1
		d.mqttUI.selected = 2
		a.composeWaiting, a.sendCancel = true, func() {}
	}
	mcpPNG := func() []byte {
		img := image.NewRGBA(image.Rect(0, 0, 48, 32))
		for y := range 32 {
			for x := range 48 {
				img.Set(x, y, color.RGBA{R: uint8(40 + x*3), G: uint8(90 + y*2), B: 200, A: 255})
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			panic(err)
		}
		return b.Bytes()
	}
	mcpDraft := func(a *app, cfg request.MCPConfig) *requestDocument {
		a.addDocument(savedRequest{Protocol: "MCP", Name: "MCP server", URL: "https://mcp.example.com/mcp", MCP: cfg}, "")
		return a.requestDocument
	}
	mcpConnected := func(a *app) *requestDocument {
		d := mcpDraft(a, request.MCPConfig{Transport: request.MCPTransportStreamableHTTP, Tool: "echo",
			ToolArgs: "{\n  \"text\": \"hello\"\n}", TimeoutSeconds: 30})
		u := a.mcpState()
		u.session = &mcpSession{
			state: "Connected", connected: true,
			server: request.MCPServerInfo{Name: "fixture", Title: "Fixture server", Version: "1.2.3", ProtocolVersion: "2025-11-25",
				Instructions: "Use echo to repeat text.",
				Capabilities: "{\n  \"tools\": {\n    \"listChanged\": true\n  },\n  \"resources\": {\n    \"listChanged\": true\n  },\n  \"prompts\": {\n    \"listChanged\": true\n  },\n  \"logging\": {}\n}",
				Tools:        true, Resources: true, Prompts: true, Logging: true},
			connection: mcpConnectionInfo{Transport: "Streamable HTTP", Endpoint: "https://mcp.example.com/mcp", Timeout: "30s", Proxied: true},
			tools: []request.MCPTool{
				{Name: "echo", Title: "Echo", Description: "Echo text back", InputSchema: "{\n  \"type\": \"object\",\n  \"properties\": {\n    \"text\": {\n      \"type\": \"string\"\n    }\n  }\n}"},
				{Name: "fail", Title: "Fail", Description: "Fail on purpose", InputSchema: "{\n  \"type\": \"object\"\n}"},
				{Name: "image", Title: "Image", Description: "Return a small image", InputSchema: "{\n  \"type\": \"object\"\n}"},
			},
			resources: []request.MCPResource{{URI: "memo://welcome", Name: "welcome", Title: "Welcome", MIMEType: "text/plain", Description: "A short note"}},
			templates: []request.MCPResourceTemplate{{URITemplate: "memo://{name}", Name: "memo", MIMEType: "text/plain", Description: "One memo by name"}},
			prompts: []request.MCPPrompt{{Name: "greet", Title: "Greet", Description: "A greeting",
				Arguments: []request.MCPPromptArgument{{Name: "name", Description: "Who to greet", Required: true}}}},
			events: []mcpEvent{
				{seq: 1, at: snapshotTime, kind: "System", name: "Connected", text: "Fixture server 1.2.3\nMCP 2025-11-25 · Streamable HTTP"},
				{seq: 2, at: snapshotTime.Add(time.Second), kind: "Out", name: "catalog", text: "tools/list · resources/list · resources/templates/list · prompts/list"},
				{seq: 3, at: snapshotTime.Add(2 * time.Second), kind: "In", name: "catalog", text: "3 tools · 1 resource · 1 template · 1 prompt"},
				{seq: 4, at: snapshotTime.Add(3 * time.Second), kind: "Out", name: "tools/call echo", text: "echo\n{\n  \"text\": \"hello\"\n}"},
				{seq: 5, at: snapshotTime.Add(4 * time.Second), kind: "In", name: "tools/call echo", text: "echo: hello\n\n[structuredContent]\n{\n  \"echo\": \"hello\",\n  \"count\": 1\n}"},
			},
			seq: 5,
		}
		for i := range u.session.events {
			u.session.events[i].size = len(u.session.events[i].text)
		}
		u.tab, u.responseTab, u.selected = mcpTabTools, 2, 4
		a.composeWaiting, a.sendCancel = true, func() {}
		return d
	}
	mcpReconnecting := func(a *app) *requestDocument {
		d := mcpConnected(a)
		u := a.mcpState()
		u.session.state = "Reconnecting"
		u.session.events = u.session.events[:4]
		u.session.events = append(u.session.events, mcpEvent{seq: 5, at: snapshotTime.Add(5 * time.Second),
			kind: "System", name: "Stream", text: "Reconnecting · attempt 3 · last error dial tcp 127.0.0.1:7890: connect: connection refused"})
		u.session.events[4].size = len(u.session.events[4].text)
		u.session.seq, u.session.reconnectSeq = 5, 5
		u.responseTab, u.selected = 0, 4
		return d
	}
	mcpResult := func(a *app) *requestDocument {
		d := mcpConnected(a)
		u := a.mcpState()
		u.responseTab = 1
		d.requestPercent = 32
		pngData := mcpPNG()
		u.session.result = &request.MCPResult{
			Kind: "Tool", Title: "echo",
			Content: []request.MCPContent{
				{Kind: "text", Text: "echo: hello", Size: 11},
				{Kind: "image", MIMEType: "image/png", Data: pngData, Size: int64(len(pngData))},
			},
			Structured: "{\n  \"echo\": \"hello\",\n  \"count\": 1\n}",
			Text:       "echo: hello\n\n[image image/png · 1118 B]\n(base64 omitted from text; 1118 B shown in Result)\n\n[structuredContent]\n{\n  \"echo\": \"hello\",\n  \"count\": 1\n}",
			Bytes:      1118 + 11 + 38,
		}
		u.session.resultSeq = 1
		u.resultFor = "1"
		u.resultBmp = make([]*ui.Bitmap, len(u.session.result.Content))
		if bmp, err := ui.DecodeBitmap(pngData); err == nil {
			u.resultBmp[1] = bmp
		}
		return d
	}
	states := []snapshot{
		{name: "requests-grpc-empty", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "gRPC", Name: "Untitled gRPC", URL: "https://api.example.com"}, "")
		}, want: "No gRPC call yet"},
		{name: "requests-grpc-schema", setup: func(a *app) { grpcDraft(a); a.grpcState().tab = 3 }, want: "1 method · descriptors saved with this request"},
		{name: "requests-grpc-auth", setup: func(a *app) { grpcDraft(a); a.grpcState().tab = 2 }, want: "Authorization type"},
		{name: "requests-graphql-auth", setup: func(a *app) { graphqlDraft(a); a.composeTab = composeTabAuth }, want: "Authorization type"},
		{name: "requests-graphql-settings", setup: func(a *app) { graphqlDraft(a); a.composeTab = composeTabSettings }, want: "Follow redirects"},
		{name: "requests-grpc-stream", setup: grpcStream, want: "gRPC OK"},
		{name: "requests-grpc-saved-messages", setup: func(a *app) {
			// A client-streaming method is where the saved message list
			// appears; the shared fixture's Fetch is server-streaming.
			dir := t.TempDir()
			path := filepath.Join(dir, "chat.proto")
			source := "syntax = \"proto3\"; package chat;\nmessage Line { string text = 1; }\nservice Room { rpc Chat(stream Line) returns (stream Line); }\n"
			if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
				t.Fatal(err)
			}
			schema, _, err := importProtoSchema(t.Context(), path, nil)
			if err != nil {
				t.Fatal(err)
			}
			a.addDocument(savedRequest{Protocol: "gRPC", Name: "Room chat", URL: "https://api.example.com:443",
				Body: `{"text":"hello"}`,
				GRPC: request.GRPCConfig{Method: "/chat.Room/Chat", Messages: []string{`{"text":"one"}`, `{"text":"two"}`}}}, "")
			a.grpcState().schema, a.grpcState().loaded = schema, true
		}, want: "2 saved"},
		{name: "requests-grpc-metadata", setup: func(a *app) { grpcStream(a); a.grpcState().responseTab = 1 }, want: "Final trailers"},
		{name: "requests-grpc-unary", setup: func(a *app) {
			grpcDraft(a)
			got := request.Execution{
				Response: &capture.Flow{Status: 200, ResponseBody: "{\n  \"title\": \"Studio headphones\"\n}", ResponseBodySize: 38,
					ResponseHeader: http.Header{"Grpc-Status": {"0"}, "X-Trace": {"catalog-73"}}},
				GRPC:  &request.GRPCResult{Completed: true, Code: codes.OK},
				Tests: []request.TestResult{{Name: "Header Grpc-Status equals expected value", Pass: true}},
			}
			a.requestDocument.sent, a.requestDocument.sentSet = a.requestDocument.value(), true
			a.requestDocument.response = got.Response
			a.grpcState().session = grpcSessionFromExecution(got)
			for i := range a.grpcState().session.events {
				a.grpcState().session.events[i].at = snapshotTime
			}
		}, want: "Save as example"},
		{name: "requests-grpc-error", setup: func(a *app) {
			grpcDraft(a)
			a.grpcState().session = &grpcSession{state: "gRPC PermissionDenied", problem: "rpc error: code = PermissionDenied desc = Access to catalog denied", finished: true}
		}, want: "gRPC PermissionDenied"},
		{name: "requests-socketio-empty", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "Socket.IO", Name: "Socket.IO events", URL: "https://api.example.com/socket.io/", Body: "[]"}, "")
		}, want: "No Socket.IO connection yet"},
		{name: "requests-socketio-connection", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "Socket.IO", Name: "Admin events", URL: "https://api.example.com/socket.io/", SocketIO: request.SocketIOConfig{Namespace: "/admin", Auth: `{"token":"{{vault:socket-token}}"}`}}, "")
			a.socketIOState().tab = 2
		}, want: "JSON object; {{variables}} and {{vault:name}} expand."},
		{name: "requests-socketio-attachments", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "Socket.IO", Name: "Binary events", URL: "https://api.example.com/socket.io/", Body: `[{"_placeholder":true,"num":0}]`, SocketIO: request.SocketIOConfig{Event: "bytes", Attachments: `["/wBJwyg=", ""]`}}, "")
			a.socketIOState().tab = 1
		}, want: "Socket.IO attachments JSON"},
		{name: "requests-socketio-saved", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "Socket.IO", Name: "Admin events", URL: "https://api.example.com/socket.io/", Body: `["answer-73"]`, SocketIO: request.SocketIOConfig{Event: "echo", Namespace: "/admin", WantACK: true, Messages: []request.SocketIOMessageDoc{
				{Event: "join", Args: `["admin"]`},
				{Event: "echo", Args: `["hello"]`, WantACK: true},
			}}}, "")
			a.socketIOState().tab = 5
		}, want: "Add current"},
		{name: "requests-socketio-stream", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "Socket.IO", Name: "Admin events", URL: "https://api.example.com/socket.io/", Body: `["answer-73"]`, SocketIO: request.SocketIOConfig{Event: "echo", Namespace: "/admin", WantACK: true}}, "")
			a.socketIOState().session = &socketIOSession{state: "Connected", conn: new(request.SocketIOConn), cancel: func() {}, owed: map[uint64]bool{7: true}, seq: 3, events: []socketIOEvent{
				{seq: 1, at: snapshotTime, direction: "System", name: "Connected", text: "Namespace /admin · Socket ID local-fixture\nEngine.IO 4 · WebSocket only · No reconnect or replay", size: 102},
				{seq: 2, at: snapshotTime.Add(time.Second), direction: "In", name: "question · #7", text: "[\n  \"answer me\"\n]", size: 17},
				{seq: 3, at: snapshotTime.Add(2 * time.Second), direction: "In", name: "bytes-back", text: "[\n  {\n    \"nested\": [{\"_placeholder\": true, \"num\": 0}]\n  }\n]", note: "Attachment 0 · 5 B · base64 /wBJwyg=", size: 62},
			}}
			a.composeWaiting, a.sendCancel = true, func() {}
			a.socketIOState().selected = 3
		}, want: "In · bytes-back"},
		{name: "requests-socketio-error", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "Socket.IO", Name: "Denied namespace", URL: "https://api.example.com/socket.io/", SocketIO: request.SocketIOConfig{Namespace: "/admin"}}, "")
			a.socketIOState().session = &socketIOSession{state: "Failed", problem: "Socket.IO namespace connection rejected (check namespace and auth)", finished: true}
		}, want: "Socket.IO namespace connection rejected (check namespace and auth)"},
		{name: "requests-mqtt-connection", setup: func(a *app) {
			mqttSnapshotDraft(a)
			a.requestDocument.requestPercent = 72
		}, want: "MQTT 5.0 connect properties"},
		{name: "requests-mqtt-subscriptions", setup: func(a *app) {
			mqttSnapshotDraft(a)
			a.mqttState().tab = 1
		}, want: "Add topic"},
		{name: "requests-mqtt-publish", setup: func(a *app) {
			mqttSnapshotDraft(a)
			a.mqttState().tab = 2
		}, want: "MQTT 5.0 publish properties"},
		{name: "requests-mqtt-will", setup: func(a *app) {
			mqttSnapshotDraft(a)
			a.requestDocument.mqttConfig.Will = request.MQTTWill{Enabled: true, Topic: "clients/gone", Payload: `{"state":"offline"}`, Type: "json", QoS: 1, Retain: true,
				Properties: request.MQTTWillProperties{WillDelay: 30, MessageExpiry: 60, ContentType: "application/json", ResponseTopic: "replies/gone",
					UserProperties: []request.MQTTProperty{{Key: "source", Value: "vscroxy"}}}}
			a.mqttState().tab = 3
		}, want: "MQTT 5.0 will properties"},
		{name: "requests-mqtt-stream", setup: mqttSnapshotStream, want: "In · sensors/kitchen/temperature"},
		{name: "requests-mcp-empty", setup: func(a *app) {
			mcpDraft(a, request.MCPConfig{Transport: request.MCPTransportStreamableHTTP})
		}, want: "No MCP session yet"},
		{name: "requests-mcp-connected", setup: func(a *app) { mcpConnected(a) }, want: "Echo"},
		{name: "requests-mcp-reconnecting", setup: func(a *app) { mcpReconnecting(a) }, want: "Reconnecting"},
		{name: "requests-mcp-result", setup: func(a *app) { mcpResult(a) }, want: "structuredContent"},
		{name: "requests-mcp-timeline", setup: func(a *app) {
			mcpConnected(a)
			a.mcpState().responseTab = 0
		}, want: "tools/call echo"},
		{name: "requests-mcp-stdio", setup: func(a *app) {
			d := mcpDraft(a, request.MCPConfig{Transport: request.MCPTransportStdio, Command: "/usr/local/bin/mcp-demo",
				Args: "-y\n@modelcontextprotocol/server-filesystem\n/tmp", WorkingDir: "/tmp",
				Env:             []request.Field{{Name: "TOKEN", Value: "{{token}}"}, {Name: "DEBUG", Value: "1", Disabled: true}},
				ProtocolVersion: "2025-11-25", TimeoutSeconds: 60})
			d.mcpState().tab = mcpTabConnection
		}, want: "Command"},
		{name: "requests-mcp-error", setup: func(a *app) {
			mcpDraft(a, request.MCPConfig{Transport: request.MCPTransportSSE})
			a.mcpState().session = &mcpSession{state: "Failed", problem: "dial tcp 127.0.0.1:1: connect: connection refused", finished: true}
		}, want: "connection refused"},
		{name: "capture-empty", setup: func(a *app) { a.flows = nil; a.recount(); a.applyFilter() }, want: "Capture is stopped"},
		{name: "capture-selected", want: "Request inspector"},
		// The row is chosen and the table holds the keyboard: the selection
		// is the tint with the accent marker, not the neutral fill.
		{name: "capture-selected-focused", act: func(t *testing.T, tt *ui.Tester) {
			tt.SetFocused(true)
			if err := tt.Click("api.example.com/projects"); err != nil {
				t.Fatal(err)
			}
		}, want: "Request inspector"},
		{name: "capture-sidebar-sources", setup: func(a *app) { snapshotSidebar(a, 20, 0, 0) },
			act: click("Show all domains"), want: "Show fewer"},
		{name: "capture-sidebar-unfocused", setup: func(a *app) { a.windowBehind = true }, want: "All requests"},
		{name: "capture-sidebar-folded", setup: func(a *app) {
			// Two regions folded away, as the headings remember them.
			a.regionOpen("sources").Set(false)
			a.regionOpen("collections").Set(false)
		}, want: "Traffic"},
		{name: "capture-sidebar-hidden", setup: func(a *app) { a.workbench.sidebarHidden = true }, want: "Captured requests"},
		{name: "capture-sidebar-long", setup: func(a *app) { snapshotSidebar(a, 20, 3, 14) }, want: "Show all domains"},
		{name: "capture-sidebar-card", setup: func(a *app) { snapshotSidebar(a, 20, 3, 14); a.sidebarMode = sidebarCollections }, act: func(t *testing.T, tt *ui.Tester) {
			// A request low in the sidebar: its card opens beside the row, inside the window.
			tt.Scroll(ui.Point{X: 120, Y: 300}, 0, -120)
			tt.Scroll(ui.Point{X: 120, Y: 300}, 0, -120)
			tt.Frame()
			r, ok := tt.Find("GET  List items 4")
			if !ok {
				t.Fatal("the request row is missing")
			}
			tt.MoveTo(ui.Point{X: r.X + r.W/3, Y: r.Y + r.H/2})
			tt.Advance(time.Second)
		}, want: "GET · Workspace/Service 1"},
		{name: "capture-imported-charles", setup: func(a *app) {
			data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", "charles-session.chlsj"))
			if err != nil {
				t.Fatal(err)
			}
			a.importCaptureData(data, "charles-session.chlsj")
			a.importReport.open = false
			a.chosen.Clear()
			a.views.init(a, "")
			a.pickedID = 3
			a.applyFilter()
			openResponseBody(a)
			// The request opens in the editor, whose cells are fields: the
			// captured request line names the flow on screen.
		}, want: "POST https://api.example.com/projects?page=1"},
		{name: "capture-imported-charles-websocket", setup: func(a *app) {
			data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", "charles-session.chlsj"))
			if err != nil {
				t.Fatal(err)
			}
			a.importCaptureData(data, "charles-session.chlsj")
			a.importReport.open = false
			a.chosen.Clear()
			a.views.init(a, "")
			a.pickedID = 5
			a.applyFilter()
			a.inspect.pane = inspectorMessages
		}, want: "hello"},
		{name: "capture-imported-proxyman", setup: func(a *app) {
			dir := t.TempDir()
			for name, fixture := range map[string]string{
				"request_0_1001": "proxyman-request_0_1001.json",
				"request_1_1002": "proxyman-request_1_1002.json",
			} {
				data, err := os.ReadFile(filepath.Join("..", "imports", "testdata", fixture))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
					t.Fatal(err)
				}
			}
			result, err := imports.ReadProxymanDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			a.addCaptureImport(result, "proxyman-log")
			a.views.init(a, "")
			a.pickedID = 4
			a.applyFilter()
			a.inspect.pane = inspectorMessages
		}, want: "hello"},
		{name: "capture-cookies", setup: func(a *app) {
			a.flows[0].respHeader["Set-Cookie"] = []string{"session=fixture-value; Path=/; HttpOnly; Secure; SameSite=Lax", "theme=paper; Path=/account; Max-Age=3600"}
			a.inspect.tab[1] = resViewCookies
		}, want: "2 cookies · captured headers"},
		{name: "capture-cookies-save", setup: func(a *app) {
			a.flows[0].reqHeader["Cookie"] = []string{"session=fixture-value; theme=paper"}
			a.flows[0].respHeader["Set-Cookie"] = []string{"token=fixture-value; Path=/; HttpOnly"}
			a.inspect.tab[1] = resViewCookies
		}, want: "Save cookies to jar"},
		{name: "capture-form-xml", setup: func(a *app) {
			snapshotStructured(a)
			a.workbench.focused = true
			a.flows[0].respHeader.Set("Content-Type", "application/xml")
			a.flows[0].resBody = `<catalog><project id="73"><name>Demo &amp; review</name><active>true</active></project><note>Hello <b>world</b> !</note></catalog>`
		}, want: "4 form fields · original order"},
		{name: "capture-multipart", setup: func(a *app) {
			snapshotStructured(a)
			a.workbench.focused = true
		}, want: "3 parts · files are not previewed"},
		{name: "capture-messagepack", setup: func(a *app) {
			snapshotStructured(a)
			a.workbench.focused = true
			a.flows[0].respHeader.Set("Content-Type", "application/msgpack")
			a.flows[0].resBody = "\x82\xa2id\xcf\x00\x20\x00\x00\x00\x00\x00\x01\xa4blob\xc4\x03\x00\xff\x80"
		}, want: "MessagePack · read-only inspection"},
		{name: "capture-structured-error", setup: func(a *app) {
			snapshotStructured(a)
			a.workbench.focused = true
			a.flows[0].respHeader.Set("Content-Type", "application/xml")
			a.flows[0].resBody = "<root><incomplete>"
		}, want: "incomplete XML document"},
		{name: "dialog-mcp-consent", setup: func(a *app) {
			a.addDocument(savedRequest{Protocol: "MCP", Name: "Local MCP", MCP: request.MCPConfig{Transport: request.MCPTransportStdio}}, "")
			d := a.requestDocument
			a.mcpConsent = mcpConsentState{open: true, d: d, shape: "fixture-shape", full: "fixture-full", plan: request.MCPPlan{
				Transport: request.MCPTransportStdio, Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"},
				WorkingDir: "/home/user", Env: []string{"TOKEN=hidden", "DEBUG=1"},
			}}
		}, want: "Run local MCP server?", short: true},
		{name: "dialog-about", setup: func(a *app) {
			a.openAbout()
		}, want: "GNU GENERAL PUBLIC LICENSE", short: true},
		{name: "dialog-decode", setup: func(a *app) {
			a.openDecoder(nil, "5L2g5aW977yM")
		}, act: click("Decode"), want: "Decoded result"},
		{name: "dialog-decode-error", setup: func(a *app) {
			a.openDecoder(nil, "not base64!")
		}, act: click("Decode"), want: "invalid Base64; use standard or URL-safe encoding"},
		{name: "dialog-jsonpath", setup: func(a *app) {
			a.openJSONQuery(capturedInspectionBody(a.flows[0], 0))
			a.jsonQuery.expression = "$.projects[?(@.active == true)].name"
		}, act: click("Run query"), want: "Inspection result"},
		{name: "dialog-jq", setup: func(a *app) {
			a.openJSONQuery(capturedInspectionBody(a.flows[0], 0))
			a.jsonQuery.dialect, a.jsonQuery.expression = "jq", ".projects[] | select(.id > 40) | {id, name}"
		}, act: click("Run query"), want: "Inspection result"},
		{name: "dialog-query-empty", setup: func(a *app) {
			a.openJSONQuery(capturedInspectionBody(a.flows[0], 0))
			a.jsonQuery.dialect, a.jsonQuery.expression = "jq", "empty"
		}, act: click("Run query"), want: "No results (empty jq stream)"},
		{name: "dialog-query-error", setup: func(a *app) {
			a.openJSONQuery(capturedInspectionBody(a.flows[0], 0))
			a.jsonQuery.expression = "$["
		}, act: click("Run query"), want: "invalid JSONPath syntax"},
		{name: "capture-activity", setup: snapshotActivity, act: func(t *testing.T, tt *ui.Tester) {
			if chip, ok := tt.Find("Protocol and content type: HTTPS"); !ok || chip.W == 0 {
				t.Fatal("the toolbar lost its protocol filters")
			}
		}, want: "Captured requests"},
		{name: "capture-response-error", setup: func(a *app) {
			a.flows[0].status, a.flows[0].millis, a.flows[0].bytes = 500, 1242, 1843
			a.flows[0].resBody = `{"error":"Internal Server Error","request_id":"req_73","retryable":true}`
		}, want: "500"},
		{name: "capture-no-response", setup: func(a *app) {
			a.flows[0].status, a.flows[0].bytes, a.flows[0].resBody = 0, 0, ""
			a.flows[0].respHeader, a.flows[0].resHeaders = nil, ""
		}, want: "No response"},
		{name: "capture-edited", setup: edited, want: "Edited"},
		{name: "capture-sent", setup: func(a *app) { edited(a); sent(a) }, want: "Last sent · GET /projects?page=2"},
		{name: "capture-sent-open", setup: func(a *app) { edited(a); sent(a) }, act: func(t *testing.T, tt *ui.Tester) {
			click("Last send details")(t, tt)
			row, _ := tt.Find("Last send details")
			url, ok := tt.Find("Last sent draft URL")
			if !ok || row.H > uikit.HeightRow || row.Y+row.H > url.Y {
				t.Fatalf("the last-send row %+v runs into its details at %+v", row, url)
			}
		}, want: "Response from"},
		{name: "capture-no-matches", act: func(t *testing.T, tt *ui.Tester) {
			click("Search traffic")(t, tt)
			tt.Type("no-match")
		}, want: "No matching requests"},
		{name: "capture-multiple", setup: func(a *app) { a.chosen.Add(2) }, want: "2 selected"},
		{name: "capture-diff-pool", setup: func(a *app) { a.chosen.Add(1); a.chosen.Add(2) }, act: click("Diff pool"), want: "Remove from pool"},
		{name: "capture-connect", setup: func(a *app) { a.flows[0].kind, a.flows[0].method = "connect", "CONNECT" }, want: "Encrypted, not decrypted — not individual requests"},
		{name: "capture-proxy-unavailable", setup: func(a *app) { a.errText = "listen tcp 127.0.0.1:7890: bind: address already in use" }, want: "Local requests remain available"},
		{name: "capture-connect-failed", setup: func(a *app) {
			a.flows[0].kind, a.flows[0].method = "connect", "CONNECT"
			a.flows[0].conn = conn{errorStage: "TLS client", error: "remote error: tls: unknown certificate authority"}
		}, want: "Copy connection log"},
		{name: "capture-ws", setup: func(a *app) {
			a.flows[0].kind, a.flows[0].status = "ws", 101
			a.frames = map[int][]frame{1: {
				{seq: 1, direction: "out", kind: "text", data: `{"subscribe":"prices"}`, size: 22, kept: 22, at: snapshotTime},
				{seq: 2, direction: "in", kind: "text", data: `{"symbol":"GO","price":73}`, size: 26, kept: 26, at: snapshotTime.Add(time.Second)},
			}}
		}, want: "Messages"},
		{name: "capture-ws-protobuf", setup: func(a *app) {
			a.flows[0].kind, a.flows[0].status = "ws", 101
			a.frames = map[int][]frame{1: {{seq: 1, direction: "in", kind: "binary", data: "\x08\x49\x12\x04Demo", size: 8, kept: 8, at: snapshotTime}}}
		}, act: func(t *testing.T, tt *ui.Tester) {
			click("Messages")(t, tt)
			click("Protobuf")(t, tt)
		}, want: "1 of 1 message"},
		{name: "capture-sse", setup: func(a *app) {
			a.flows[0].kind = "sse"
			a.frames = map[int][]frame{1: {{seq: 1, direction: "in", kind: "event", eventName: "price", eventID: "73", data: "updated", size: 7, kept: 7, at: snapshotTime}}}
		}, want: "Messages"},
		{name: "capture-diff", setup: func(a *app) {
			previous := a.flows[0]
			previous.id, previous.resBody = 3, `{"projects":[],"total":0}`
			a.flows = append([]flow{previous}, a.flows...)
			a.applyFilter()
			a.inspect.pane = inspectorDiff
		}, act: func(t *testing.T, tt *ui.Tester) {
			click("api.example.com/projects")(t, tt)
			tt.Key(0, ui.KeyDown)
		}, want: "Previous response (left)"},
		{name: "capture-debug-history", setup: func(a *app) { a.openDebugHistory(newDebugSource(a.flows[0])) }, want: "Source snapshot"},
		{name: "capture-filtered", act: func(t *testing.T, tt *ui.Tester) {
			click("Filters…")(t, tt)
			click("Filter status")(t, tt)
			tt.Type("200")
			click("Apply")(t, tt)
		}, want: "1 of 2"},
		{name: "capture-query", act: func(t *testing.T, tt *ui.Tester) {
			click("Search traffic")(t, tt)
			tt.Type("response.status = 200 AND client.app:Browser")
			tt.Key(0, ui.KeyEnter)
		}, want: "Remove condition: response.status = 200 AND client.app:Browser"},
		{name: "capture-query-suggest", act: func(t *testing.T, tt *ui.Tester) {
			click("Search traffic")(t, tt)
			tt.Type("request.method = GET AND sta")
			tt.Frame()
		}, want: "response.status ="},
		{name: "capture-query-values", act: func(t *testing.T, tt *ui.Tester) {
			click("Search traffic")(t, tt)
			tt.Type("request.method = ")
			tt.Frame()
		}, want: "request.method = POST"},
		{name: "capture-query-invalid", act: func(t *testing.T, tt *ui.Tester) {
			click("Search traffic")(t, tt)
			tt.Type("request.host = api.example.com AND response.status = abc")
		}, want: "expected numeric comparison"},
		{name: "capture-timing-hover", setup: func(a *app) {
			f := &a.flows[0]
			f.millis, f.wait, f.download = 300, 240, 60
			f.conn = conn{resolved: "203.0.113.7", lookupMs: 25, dnsFresh: true, flows: 1, tls: "TLS 1.3"}
			// The duration's card hangs off the numbers beside the tabs,
			// which a pane too narrow for them moves into its menu.
			a.workbench.focused = true
			a.workbench.sidePercent = 40
		}, act: func(t *testing.T, tt *ui.Tester) {
			r, ok := tt.Find(locales.ResponseTimeValue("300 ms"))
			if !ok {
				t.Fatal("duration missing")
			}
			tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tt.Advance(time.Second)
		}, want: "DNS lookup"},
		{name: "capture-body-read", setup: func(a *app) {
			a.flows[0].reqHeader.Set("Content-Type", "application/x-www-form-urlencoded")
			a.flows[0].reqBody = "tag=first&tag=a+b&plus=%2B&flag"
			a.inspect.tab[0] = composeTabBody
		}, want: "4 form fields · original order"},
		{name: "capture-guide", setup: func(a *app) {
			a.flows, a.guide, a.certificate.checked = nil, true, true
			a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
			a.recount()
			a.applyFilter()
		}, want: "Setup guide"},
		{name: "capture-guide-decrypt", setup: func(a *app) {
			a.flows = []flow{
				{id: 1, live: true, kind: "connect", method: "CONNECT", host: "api.example.com:443", process: "Browser", processPath: "/Applications/Browser.app/Contents/MacOS/Browser"},
				{id: 2, live: true, kind: "connect", method: "CONNECT", host: "cdn.example.com:443", process: "Browser", processPath: "/Applications/Browser.app/Contents/MacOS/Browser"},
			}
			a.guide, a.certificate.checked, a.certificate.cert = true, true, &x509.Certificate{}
			a.systemProxy.read = func(string) system.ProxyCheck { return system.ProxyCheck{Status: system.ProxyOff} }
			// The banner leaves the table and inspector on screen; keep the
			// tester away from the desktop's file-icon service.
			a.iconLookup = func(string) ([]byte, bool) { return nil, false }
			a.recount()
			a.applyFilter()
		}, want: "Choose what to decrypt"},
		{name: "capture-headers", setup: func(a *app) { a.inspect.tab[1] = resViewHeaders }, want: "Content-Type"},
		{name: "capture-raw", setup: func(a *app) { a.inspect.tab[1] = resViewRaw }, want: "Raw message"},
		{name: "capture-timing", setup: snapshotTiming, want: "Timing waterfall"},
		{name: "capture-timing-server", setup: func(a *app) {
			snapshotTiming(a)
			a.flows[0].respHeader.Set("Server-Timing", `db;dur=81.5;desc="Project lookup", app;dur=140, cache;desc=HIT`)
			a.flows[0].resTrailer = http.Header{"Server-Timing": {"render;dur=24.25"}}
		}, want: "24.25 ms"},
		{name: "capture-timing-history", setup: func(a *app) {
			snapshotTiming(a)
			current := a.flows[0]
			a.flows = nil
			for i, wait := range []int64{98, 120, 104, 96} {
				prev := current
				prev.debugKey = ""
				prev.id, prev.at = i+1, snapshotTime.Add(-time.Duration(4-i)*time.Second)
				prev.timing = &capture.Timing{TotalNS: (wait + 80) * 1e6, Phases: []capture.TimingPhase{
					{Name: "Wait", StartNS: 20e6, DurationNS: wait * 1e6},
					{Name: "Receive", StartNS: (wait + 20) * 1e6, DurationNS: 60e6},
				}}
				a.flows = append(a.flows, prev)
			}
			current.id = 5
			a.flows = append(a.flows, current)
			a.chosen.Clear()
			a.recount()
			a.views.init(a, "")
			a.pickedID = current.id
			a.applyFilter()
		}, want: "+73.00 ms"},
		{name: "capture-timing-download", setup: snapshotTiming, act: func(t *testing.T, tt *ui.Tester) {
			click("Download")(t, tt)
			tt.MoveTo(ui.Point{})
		}, want: "Exact offset 250ms"},
		{name: "capture-timing-panel", setup: func(a *app) {
			snapshotTiming(a)
			a.workbench.focused = false
		}, want: "Timing waterfall"},
		{name: "capture-timing-aggregate", setup: func(a *app) { a.inspect.tab[1] = resViewTiming }, want: "Aggregate timing only"},
		{name: "capture-timing-reused", setup: func(a *app) {
			snapshotTiming(a)
			a.flows[0].timing = &capture.Timing{TotalNS: 60_000_000, Reused: true, Phases: []capture.TimingPhase{
				{Name: "Proxy", DurationNS: 200_000},
				{Name: "Connection", StartNS: 200_000, DurationNS: 50_000},
				{Name: "Send", StartNS: 250_000, DurationNS: 750_000},
				{Name: "Wait", StartNS: 1_000_000, DurationNS: 40_000_000},
				{Name: "Receive", StartNS: 41_000_000, DurationNS: 19_000_000},
			}}
		}, want: "Upstream connection reused"},
		{name: "capture-timing-failed", setup: func(a *app) {
			snapshotTiming(a)
			a.flows[0].timing = &capture.Timing{TotalNS: 40_000_000, Phases: []capture.TimingPhase{
				{Name: "Proxy", DurationNS: 5_000_000},
				{Name: "TCP", StartNS: 5_000_000, DurationNS: 35_000_000, Detail: "tcp 203.0.113.7:443", Failed: true},
			}}
			a.flows[0].conn.error, a.flows[0].conn.errorStage = "connection refused", "TCP"
		}, want: "Failed"},
		{name: "capture-timing-duplex", setup: func(a *app) {
			snapshotTiming(a)
			a.flows[0].timing = &capture.Timing{TotalNS: 300_000_000, Phases: []capture.TimingPhase{
				{Name: "Proxy", DurationNS: 1_000_000},
				{Name: "Send", StartNS: 1_000_000, DurationNS: 299_000_000, Incomplete: true},
				{Name: "Receive", StartNS: 50_000_000, DurationNS: 250_000_000, Incomplete: true},
			}}
		}, want: "Open"},
		{name: "capture-timing-local", setup: func(a *app) {
			snapshotTiming(a)
			a.flows[0].timing = &capture.Timing{TotalNS: 450_000, Phases: []capture.TimingPhase{{Name: "Proxy", DurationNS: 450_000}}}
		}, want: "0.45 ms"},
		{name: "capture-timing-empty", setup: func(a *app) {
			a.inspect.tab[1] = resViewTiming
			a.flows[0].wait, a.flows[0].download = 0, 0
		}, want: "No timing for this flow"},
		{name: "requests-empty", setup: func(a *app) { a.page = pageRequest }, want: "Open a saved request or create a new one"},
		{name: "requests-editing", setup: draft, want: locales.ResponseEmptySend()},
		{name: "requests-header-masked", setup: func(a *app) {
			draft(a)
			a.loadHeaders(a.composeHeaders+"\nAuthorization: Bearer snapshot-only", nil)
		}, want: "Reveal header 3"},
		{name: "requests-header-revealed", setup: func(a *app) {
			draft(a)
			a.loadHeaders(a.composeHeaders+"\nAuthorization: Bearer snapshot-only", nil)
		}, act: click("Reveal header 3"), want: "Hide header 3"},
		{name: "requests-header-focus", setup: draft, act: func(t *testing.T, tt *ui.Tester) {
			click("header value 1")(t, tt)
			tt.Key(0, ui.KeyTab)
		}, want: "Remove header 1"},
		{name: "requests-body", setup: func(a *app) { draft(a); a.composeTab = composeTabBody }, want: "Request body"},
		{name: "requests-websocket-body", setup: func(a *app) {
			draft(a)
			a.composeURL, a.composeTab = "wss://socket.example.com/events", composeTabBody
			a.requestDocument.wsMessages = []request.WebSocketMessage{
				{Payload: `{"type":"subscribe","channel":"orders"}`},
				{Payload: `{"type":"ping"}`},
				{Encoding: "Hex", Payload: "ff 00"},
			}
			a.requestDocument.wsWait = 2000
		}, want: "Add message"},
		{name: "websocket-session-saved", setup: func(a *app) {
			draft(a)
			a.composeURL = "wss://socket.example.com/events"
			a.requestDocument.wsMessages = []request.WebSocketMessage{{Payload: "subscribe"}, {Payload: "ping"}}
			a.socket = websocketWorkbench{open: true, url: a.composeURL, document: a.requestDocument,
				saved: a.requestDocument.wsMessages, session: &wsSession{state: "Disconnected"}}
		}, want: "Send saved"},
		{name: "requests-response", setup: response, want: "201 Created"},
		{name: "requests-response-server-timing", setup: func(a *app) {
			response(a)
			a.response.ResponseTrailer = http.Header{"Server-Timing": {`write;dur=35.5;desc="Save project"`}}
			a.responseTab = resViewTiming
		}, want: "Save project"},
		{name: "requests-response-timing", setup: func(a *app) {
			snapshotTiming(a)
			a.workbench.focused = false
			response(a)
			a.response.Millis = 300
			a.sentRun, a.flows[0].debugRun = "timing-fixture", "timing-fixture"
			a.responseTab = resViewTiming
		}, want: "Timing waterfall"},
		{name: "requests-response-hex", setup: func(a *app) {
			response(a)
			a.response.ResponseBody = "\x00\xff\r\n{{token}}"
			a.responseView = responseFormatIndex("Hex")
		}, want: "Save body…"},
		{name: "capture-response-save", act: click("Response pane options"), menu: "Save body…"},
		{name: "requests-history", setup: snapshotHistory, want: "Rename request"},
		// One request on screen; an unsaved draft waits in the sidebar and
		// the edited saved one is marked in its collection.
		{name: "requests-open-several", setup: func(a *app) {
			draft(a)
			a.openSaved(a.requests[0].key())
			a.composeURL += "?page=2"
		}, want: "Unsaved requests"},
		{name: "requests-history-run", setup: func(a *app) { snapshotHistory(a); a.requestDocument.historyPick = 1 }, want: "Read-only"},
		{name: "requests-response-checks", setup: func(a *app) { response(a); a.responseTab = resViewTests }, want: "Project active"},
		{name: "requests-response-headers", setup: func(a *app) { response(a); a.responseTab = resViewHeaders }, want: "X-Tag"},
		{name: "requests-variables", setup: func(a *app) { draft(a); a.openVars() }, want: "Variable name 1"},
		{name: "requests-environment-menu", setup: draft, act: click("Active environment"), want: "Staging"},
		{name: "requests-collection-menu", setup: draft, act: click("Collection options"), menu: "Import…"},
		{name: "requests-method-menu", setup: draft, act: click("Method"), want: "PATCH"},
		{name: "requests-url-variables", setup: func(a *app) {
			draft(a)
			a.composeURL = "{{baseUrl}}/projects?q={{query}}&page=1"
		}, act: click("Request pane: Headers"), want: "1 unresolved variable: query"},
		{name: "requests-url-completion", setup: func(a *app) {
			draft(a)
			a.composeURL = ""
		}, act: func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click("URL"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Type("{{ba")
		}, want: "baseUrl"},
		{name: "requests-url-dynamic-completion", setup: func(a *app) {
			draft(a)
			a.composeURL = ""
		}, act: func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click("URL"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Type("{{$rand")
		}, want: "$randomAbbreviation"},
		{name: "requests-url-dynamic-hover", setup: func(a *app) {
			draft(a)
			a.composeURL = "{{$randomBankAccountIban}}"
		}, act: func(t *testing.T, tt *ui.Tester) {
			rect, ok := tt.Find("URL")
			if !ok {
				t.Fatal("URL field missing")
			}
			tt.MoveTo(ui.Point{X: rect.X + 24, Y: rect.Y + rect.H/2})
			tt.Advance(700 * time.Millisecond)
		}, want: "generated at send"},
		{name: "requests-url-hover", setup: func(a *app) {
			draft(a)
			a.composeURL = "{{baseUrl}}/projects?q={{missing}}"
		}, act: func(t *testing.T, tt *ui.Tester) {
			rect, ok := tt.Find("URL")
			if !ok {
				t.Fatal("URL field missing")
			}
			tt.MoveTo(ui.Point{X: rect.X + 24, Y: rect.Y + rect.H/2})
			tt.Advance(700 * time.Millisecond)
		}, want: "https://api.example.com"},
		{name: "requests-url-undefined", setup: func(a *app) {
			draft(a)
			a.composeURL = "{{baseUrl}}/projects?q={{missing}}"
		}, want: "URL"},
		{name: "requests-body-completion", setup: func(a *app) {
			draft(a)
			a.composeTab, a.requestDocument.bodyMode, a.requestDocument.composeBody = composeTabBody, "Raw", ""
		}, act: func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click("Request body"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			for _, text := range []string{"{", "{", "b"} {
				tt.Type(text)
				tt.Frame()
			}
		}, want: "baseUrl"},
		{name: "requests-auth-basic-variable", setup: func(a *app) {
			draft(a)
			a.composeTab, a.auth.Type = composeTabAuth, "Basic"
			a.auth.Username = "{{baseUrl}}/{{missing}}"
		}, want: "Basic"},
		{name: "requests-auth-basic-password-hover", setup: func(a *app) {
			draft(a)
			a.envs[0].Vars["pass"] = "local-password"
			a.composeTab, a.auth.Type = composeTabAuth, "Basic"
			a.auth.Password = "{{pass}}"
		}, act: func(t *testing.T, tt *ui.Tester) {
			rect, ok := tt.Find("Password")
			if !ok {
				t.Fatal("Password field missing")
			}
			tt.MoveTo(ui.Point{X: rect.X + 120, Y: rect.Y + rect.H/2})
			tt.Advance(700 * time.Millisecond)
		}, want: "••••••"},
		{name: "requests-bulk-headers", setup: func(a *app) { draft(a); a.headerBulk = true }, want: "Request headers"},
		{name: "requests-params", setup: func(a *app) {
			draft(a)
			a.composeURL += "?tag=first&tag=second&page=1"
			a.composeTab = composeTabParams
		}, want: "parameter key 3"},
		{name: "requests-multipart", setup: func(a *app) {
			draft(a)
			a.composeTab, a.requestDocument.bodyMode = composeTabBody, "Multipart"
			a.formFields = []request.Field{{Name: "name", Value: "Demo"}, {Name: "upload", Value: "/tmp/example.txt", File: true}}
		}, want: "Attach file…"},
		{name: "requests-binary-empty", setup: func(a *app) {
			draft(a)
			a.composeTab, a.requestDocument.bodyMode = composeTabBody, "Binary"
		}, want: "Choose binary body file"},
		{name: "requests-binary-file", setup: func(a *app) {
			draft(a)
			a.composeTab, a.requestDocument.bodyMode, a.bodyFile = composeTabBody, "Binary", "/Users/demo/Uploads/firmware release 2.bin"
		}, want: "Binary body file"},
		{name: "requests-graphql-query", setup: func(a *app) {
			draft(a)
			a.composeURL = "https://api.example.com/graphql"
			a.composeTab, a.requestDocument.bodyMode = composeTabBody, "GraphQL"
			a.graphql = request.GraphQLBody{Query: "query Search($q: String!, $limit: Int) {\n  search(query: $q, limit: $limit) {\n    id\n    name\n    description\n  }\n}", Variables: "{\n  \"q\": \"{{search_term}}\",\n  \"limit\": 10\n}"}
		}, want: "GraphQL query"},
		{name: "requests-graphql-variables", setup: func(a *app) {
			response(a)
			a.composeURL = "https://api.example.com/graphql"
			a.composeTab, a.requestDocument.bodyMode, a.graphqlTab = composeTabBody, "GraphQL", 1
			a.graphql = request.GraphQLBody{Query: "query Search($q: String!, $limit: Int) {\n  search(query: $q, limit: $limit) { id name }\n}", Variables: "{\n  \"q\": \"{{search_term}}\",\n  \"limit\": 10\n}"}
		}, want: "GraphQL variables"},
		{name: "requests-graphql-schema", setup: func(a *app) { graphqlDraft(a) }, want: "Schema · 9 types"},
		{name: "requests-graphql-subscription", setup: func(a *app) {
			draft(a)
			a.composeURL = "https://api.example.com/graphql"
			a.composeTab, a.requestDocument.bodyMode = composeTabBody, "GraphQL"
			a.graphql = request.GraphQLBody{Query: "subscription { tick }", Transport: "graphql-transport-ws", WaitMS: 5000}
		}, want: "Subscription transport"},
		{name: "requests-graphql-schema-error", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Schema, d.graphql.SchemaSource = "", ""
			d.graphqlState().problem = "introspection is disabled by the server: GraphQL introspection is not allowed"
		}, want: "introspection is disabled"},
		{name: "requests-graphql-completion", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Query, d.graphql.OperationName = "", ""
		}, act: func(t *testing.T, tt *ui.Tester) {
			// A click would need the editor in view, which a short window
			// scrolls to.
			if err := tt.Focus("GraphQL query"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Type("query Q { viewer { na")
		}, want: "name"},
		{name: "requests-graphql-template-completion", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Query, d.graphql.OperationName = "query Q { node(id: {{uid}}) { ", ""
			graphqlSnapshotDoc = d
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Frame()
			graphqlSnapshotDoc.queryEditor.OnCompletion(editor.CompletionRequest{Offset: len(graphqlSnapshotDoc.graphql.Query)})
			tt.Frame()
		}, want: "ID!"},
		{name: "requests-graphql-comment", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Query, d.graphql.OperationName = "query Q { viewer { # fr", ""
			graphqlSnapshotDoc = d
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Frame()
			graphqlSnapshotDoc.queryEditor.OnCompletion(editor.CompletionRequest{Offset: len(graphqlSnapshotDoc.graphql.Query)})
			tt.Frame()
			if tt.HasText("String!") {
				t.Fatalf("completion opened inside a comment: %v", tt.Texts())
			}
		}, want: "Schema · 9 types"},
		{name: "requests-graphql-hover", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Query, d.graphql.OperationName = "query Q {\n  viewer {\n    name\n    role\n  }\n}", "Q"
			graphqlSnapshotDoc = d
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Frame()
			graphqlSnapshotDoc.queryEditor.OnHover(editor.HoverRequest{Offset: strings.Index(graphqlSnapshotDoc.graphql.Query, "name") + 1})
			tt.Frame()
		}, want: "name: String!"},
		{name: "requests-graphql-diagnostics", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Query, d.graphql.OperationName = "query Q {\n  viewer {\n    nope\n  }\n}", "Q"
			graphqlSnapshotDoc = d
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Frame()
			start := strings.Index(graphqlSnapshotDoc.graphql.Query, "nope")
			graphqlSnapshotDoc.queryEditor.ShowHover(start, start+len("nope"), "", nil)
			tt.Frame()
		}, want: "Cannot query field"},
		{name: "requests-graphql-operation", setup: func(a *app) { graphqlDraft(a) }, act: click("GraphQL operation"), want: "Search"},
		{name: "requests-graphql-operation-unselected", setup: func(a *app) {
			graphqlDraft(a).graphql.OperationName = ""
		}, want: "Select operation"},
		{name: "requests-graphql-operation-stale", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Query, d.graphql.OperationName = "query Writ { viewer { id } }", "Write"
		}, want: "Select operation"},
		{name: "requests-graphql-variables-skeleton", setup: func(a *app) {
			d := graphqlDraft(a)
			d.graphql.Variables, d.graphqlTab = "", 1
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Frame()
			if err := tt.Click("Generate variables"); err != nil {
				t.Fatal(err)
			}
		}, want: "Generate variables"},
		{name: "requests-scripts", setup: func(a *app) { draft(a); a.composeTab = composeTabScripts }, want: "Pre-request script"},
		{name: "requests-checks", setup: func(a *app) {
			draft(a)
			a.composeTab = composeTabChecks
			a.checks = request.Checks{Status: "201", Headers: "Content-Type: application/json", JSON: "/id = 73\n/active = true"}
		}, want: "Expected status"},
		{name: "requests-examples", setup: func(a *app) {
			draft(a)
			a.composeTab = composeTabExamples
			a.examples = []request.Example{{ID: "snapshot-example", Name: "Created project", Status: 201, Body: `{"id":73}`, Request: request.ExampleRequest{Method: "POST", URL: "{{baseUrl}}/projects"}}}
		}, want: "Example name"},
		{name: "requests-settings", setup: func(a *app) {
			a.openSaved(a.requests[0].key())
			a.composeTab = composeTabSettings
		}, want: "Follow redirects"},
		{name: "requests-settings-socket", setup: func(a *app) {
			a.openSaved(a.requests[0].key())
			a.composeTab = composeTabSettings
			a.requestDocument.settings.SocketPath = "/var/run/app.sock"
		}, want: "Unix socket or named pipe"},
		{name: "requests-settings-insecure", setup: func(a *app) {
			a.openSaved(a.requests[0].key())
			a.composeTab = composeTabSettings
			off := false
			a.requestDocument.settings.VerifyTLS = &off
		}, want: "Certificate verification is off"},
		{name: "capture-contract", setup: func(a *app) {
			a.addAPI(apiSpec{ID: "snapshot-contract", Source: contractUISpec}, true)
			a.inspect.ready, a.inspect.tab[1] = true, resViewContract
		}, want: "Matches the saved contract."},
		{name: "capture-contract-drift", setup: func(a *app) {
			a.addAPI(apiSpec{ID: "snapshot-contract", Source: contractUISpec}, true)
			a.inspect.ready, a.inspect.tab[1] = true, resViewContract
			a.flows[0].status = 500
		}, want: "status is not supported"},
		{name: "requests-checks-snapshot", setup: func(a *app) {
			a.openSaved(a.requests[0].key())
			a.composeTab = composeTabChecks
			a.requestDocument.checks.Status = "200"
			a.requestDocument.checks.Snapshot = &request.Snapshot{Body: `{"id":1,"name":"Rex"}`, Vary: []string{"/id"}, VaryMode: request.SnapshotVaryType}
		}, want: "Response snapshot"},
		{name: "requests-docs", setup: func(a *app) {
			a.openSaved(a.requests[0].key())
			a.composeTab = composeTabDocs
			a.requestDocument.description = "## List projects\n\nReturns the projects in `{{baseUrl}}`.\n\n- `GET /projects`\n- Empty when there are none."
		}, want: "Request description"},
		{name: "collection-docs", setup: func(a *app) {
			a.folders = []request.Folder{{Path: "Workspace/API", Description: "## Workspace API\n\nEndpoints for **projects**."}}
			a.requests[0].Description = "Lists projects.\n\n- `GET /projects`\n- Returns `[]` when empty."
			a.requests[0].Headers = "Accept: application/json\nAuthorization: Bearer snapshot-token-secret"
			a.requests[0].Body = `{"filter":"active"}`
			a.requests[0].Auth = request.Auth{Type: "Bearer", Token: "snapshot-token-secret"}
			a.requests[0].Examples = []request.Example{{Name: "Projects", Status: 200, Headers: "Content-Type: application/json", Body: `{"projects":[]}`}}
			a.openDocs("Workspace/API")
		}, want: "Documentation · Workspace/API"},
		{name: "dialog-wizard-scope", setup: wizardStep(0), want: "Next: Endpoints"},
		{name: "dialog-wizard-variables", setup: wizardStep(2), want: "Next: Structure"},
		{name: "dialog-wizard-structure", setup: wizardStep(3), want: "Next: Examples"},
		{name: "dialog-wizard-examples", setup: wizardStep(4), want: "Next: Done"},
		{name: "dialog-wizard-done", setup: wizardStep(5), want: "Create collection"},
		{name: "dialog-collection-defaults", setup: func(a *app) {
			off := false
			a.folders = []request.Folder{{Path: "Workspace/API", Settings: request.Settings{VerifyTLS: &off}}}
			a.openFolder("Workspace/API")
			a.folderUI.tab = 4
		}, want: "Request defaults", short: true},
		{name: "secondary-runner-empty", setup: func(a *app) { a.requests = nil; a.openRunner() }, want: "Collection Runner"},
		{name: "secondary-runner-ready", setup: func(a *app) { a.runner.collection = "Workspace"; a.openRunner() }, want: "Run request 1"},
		{name: "secondary-runner-results", setup: snapshotRunner, want: "Inspect retained run"},
		{name: "secondary-runner-focused", setup: snapshotRunner, act: click("2 · Check project"), want: "expected 200, received 503"},
		{name: "secondary-runner-running", setup: func(a *app) { snapshotRunner(a); a.runner.running, a.runner.status = true, "Running…" }, want: "Cancel run"},
		{name: "secondary-runner-error", setup: func(a *app) { a.openRunner(); a.runner.dataProblem = "data.csv: duplicate column name" }, want: "duplicate column name"},
		{name: "secondary-runner-history", setup: snapshotRunHistory, want: "Past runs"},
		{name: "secondary-runs-empty", setup: func(a *app) { a.page = pageRuns }, want: "Send a request to record an experiment."},
		{name: "secondary-runs-result", setup: snapshotRuns, want: "Experiment result"},
		{name: "secondary-runs-filtered", setup: func(a *app) {
			snapshotHistory(a)
			a.showRunRecords()
			a.experiments.status, a.experiments.sourceFilter = "4xx", "Authored"
		}, want: "Experiment #2"},
		{name: "secondary-runs-compare", setup: func(a *app) { snapshotRuns(a); a.experiments.left, a.experiments.tab = 1, 1 }, want: "Old text"},
		{name: "secondary-runs-variables", setup: func(a *app) { snapshotRuns(a); a.experiments.tab = 5 }, want: "baseUrl"},
		{name: "secondary-runs-modal", setup: func(a *app) { snapshotRuns(a); a.page = pageLive; a.experiments.open = true }, want: "Experiment result"},
		{name: "secondary-sessions-empty", setup: func(a *app) { a.page = pageSession }, want: locales.OpenASessionFileOr()},
		{name: "secondary-sessions-empty-file", setup: func(a *app) {
			a.keepSession(sessionFile{Version: 1, Title: "Empty session"})
		}, want: "This saved session contains no exchanges"},
		{name: "secondary-sessions-browse", setup: snapshotSources, want: "Historical · read-only payloads"},
		{name: "secondary-sessions-selected", setup: snapshotSources, act: func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click("Session actions"); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, "Pin"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Session actions"); err != nil {
				t.Fatal(err)
			}
		}, want: "Unpin"},
		{name: "secondary-sessions-no-matches", setup: func(a *app) {
			snapshotSources(a)
			a.sessions.current().query = "no-matches"
		}, want: "Search session"},
		{name: "secondary-sessions-compare", setup: func(a *app) {
			snapshotSources(a)
			left := a.sessions.items[1].data.Flows[0].flow()
			a.sessions.left, a.sessions.leftLabel = &left, "before.json"
			a.sessions.comparing = true
		}, want: "Old text"},
		{name: "dialog-export", setup: snapshotExport, want: "Headers, trailers and cookies", short: true},
		{name: "dialog-export-ready", setup: snapshotExport, act: click("I understand the scope and will review the exported file before sharing"), want: "Save export…", short: true},
		{name: "dialog-export-unredacted", setup: snapshotExport, act: click("Export unredacted (include original values)"), want: "Save export…", short: true},
		{name: "secondary-api-empty", setup: func(a *app) {
			a.page = pageAPI
			// Preview the empty reader without changing existing no-API routing.
			a.apiChoice = "snapshot-no-selection"
		}, want: "From traffic to an API contract"},
		{name: "secondary-api-endpoints", setup: snapshotAPI, want: "Responses"},
		{name: "secondary-api-generated", setup: func(a *app) {
			snapshotAPI(a)
			d := a.activeAPI()
			d.saved, d.spec.Fingerprint, d.spec.Collection = nil, "previous-source", "Workspace"
		}, want: "Source collection changed"},
		{name: "secondary-api-no-endpoints", setup: func(a *app) {
			a.page = pageAPI
			a.addAPI(apiSpec{ID: "snapshot-api", Source: `{"openapi":"3.0.3","info":{"title":"Empty contract","version":"1.0"},"paths":{}}`}, true)
		}, want: "No HTTP endpoints yet"},
		{name: "secondary-api-unvalidated", setup: func(a *app) {
			snapshotAPI(a)
			d := a.activeAPI()
			d.code.Buffer.Set(d.code.Buffer.String() + "\n")
		}, want: "Validate the edited source"},
		{name: "secondary-api-source", setup: func(a *app) { snapshotAPI(a); a.activeAPI().tab = 1 }, want: "OpenAPI source"},
		{name: "secondary-api-invalid", setup: func(a *app) {
			snapshotAPI(a)
			a.activeAPI().code.Buffer.Set("openapi: broken")
			a.activeAPI().validate()
			a.activeAPI().tab = 1
		}, want: "Validation failed"},
		{name: "secondary-api-notes", setup: func(a *app) { snapshotAPI(a); a.activeAPI().tab = 2 }, want: "Review before publishing"},
		{name: "secondary-api-sync", setup: func(a *app) {
			a.addAPI(apiSpec{ID: "snapshot-sync", Collection: "Workspace", Source: `{"openapi":"3.0.3","info":{"title":"Workspace","version":"1"},"paths":{` +
				`"/projects":{"get":{"summary":"List projects","responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"type":"object"}}}}}}},` +
				`"/orders":{"post":{"summary":"Create order","responses":{"201":{"description":"created"}}}}}}`}, true)
			a.page = pageAPI
			a.openAPISync(a.activeAPI())
		}, want: "Sync with collection"},
		{name: "settings", setup: func(a *app) { a.settingsOpen = true }, want: "Settings"},
		{name: "dialog-settings-proxy", setup: func(a *app) { snapshotSettings(a, 1) }, want: "Save for next launch", short: true},
		{name: "dialog-settings-proxy-upstream", setup: func(a *app) {
			snapshotSettings(a, 1)
			a.upstreamCfg = upstream.Settings{
				Default: "http://proxy.example:8080",
				Rules: []upstream.Rule{
					{Host: "*.internal.test", Proxy: "socks5://127.0.0.1:1080"},
					{Host: "api.example.com:443", Proxy: "direct"},
				},
				Bypass:      []string{"localhost", "*.corp.example", "10.0.0.0/8"},
				PAC:         "https://pac.example/proxy.pac",
				Credentials: []upstream.Credential{{Proxy: "http://proxy.example:8080", Username: "alice"}},
			}
			a.upstreamSecrets = map[string]string{"http://proxy.example:8080": "fixture-password"}
			a.upstreamUI.loaded = false
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 850, Y: 500}, 0, 740)
			tt.Advance(250 * time.Millisecond)
		}, want: "Save upstream", short: true},
		{name: "dialog-settings-proxy-upstream-error", setup: func(a *app) {
			snapshotSettings(a, 1)
			a.upstreamCfg = upstream.Settings{PAC: "https://pac.example/proxy.pac"}
			a.upstream = ""
			a.upstreamProblem = "PAC https://pac.example/proxy.pac: GET returned 503 Service Unavailable"
			a.upstreamUI.loaded = false
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 850, Y: 500}, 0, 520)
			tt.Advance(250 * time.Millisecond)
		}, want: "Retry"},
		{name: "dialog-settings-proxy-upstream-loading", setup: func(a *app) {
			snapshotSettings(a, 1)
			a.upstreamCfg = upstream.Settings{PAC: "https://pac.example/proxy.pac"}
			a.upstream = ""
			a.upstreamProblem = "Upstream configuration is loading"
			a.upstreamLoading = true
			a.upstreamUI.loaded = false
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 850, Y: 500}, 0, 520)
			tt.Advance(250 * time.Millisecond)
		}, want: "Upstream configuration is loading"},
		{name: "dialog-settings-proxy-bypass", setup: func(a *app) {
			snapshotSettings(a, 1)
			a.systemProxyBypassSet = true
			a.systemProxyBypassText = "localhost\n*.internal.test\n10.0.0.0/8"
			a.systemProxy.check = system.ProxyCheck{Target: a.systemProxyTarget(), Status: system.ProxyOff, Configs: []system.ProxyConfig{{Scope: "Wi-Fi"}}}
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 850, Y: 500}, 0, 100)
			tt.Advance(250 * time.Millisecond)
		}, want: "Replace the system bypass list", short: true},
		{name: "dialog-settings-certificates", setup: func(a *app) {
			snapshotSettings(a, 6)
			a.certificates = certs.Settings{
				Clients: []certs.Client{
					{ID: "pem", Host: "api.example.com", Format: certs.FormatPEM, CertFile: "/Users/me/certs/api.crt", KeyFile: "/Users/me/certs/api.key"},
					{ID: "mtls", Host: "*.internal.test:8443", Format: certs.FormatPKCS12, CertFile: "/Users/me/certs/internal.p12"},
				},
				RootCAs: []string{"/Users/me/certs/company-root.pem", "/Users/me/certs/lab-root.pem"},
				Secrets: map[string]string{"mtls": "fixture-passphrase"},
			}
			a.certificateUI.loaded = false
		}, want: "Client certificates", short: true},
		{name: "dialog-settings-certificates-roots", setup: func(a *app) {
			snapshotSettings(a, 6)
			a.certificates = certs.Settings{
				Clients: []certs.Client{
					{ID: "pem", Host: "api.example.com", Format: certs.FormatPEM, CertFile: "/Users/me/certs/api.crt", KeyFile: "/Users/me/certs/api.key"},
					{ID: "mtls", Host: "*.internal.test:8443", Format: certs.FormatPKCS12, CertFile: "/Users/me/certs/internal.p12"},
				},
				RootCAs: []string{"/Users/me/certs/company-root.pem", "/Users/me/certs/lab-root.pem"},
				Secrets: map[string]string{"mtls": "fixture-passphrase"},
			}
			a.certificateUI.loaded = false
		}, act: func(_ *testing.T, tt *ui.Tester) { tt.Scroll(ui.Point{X: 600, Y: 500}, 0, 600) }, want: "Save certificates", short: true},
		{name: "dialog-settings-socks", setup: func(a *app) {
			snapshotSettings(a, 1)
			a.socksOnDraft, a.socksPortInput = true, "7893"
			a.socksAuthDraft, a.socksUserDraft, a.socksPassDraft = true, "device", "secret"
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 600, Y: 500}, 0, 500)
			tt.Advance(250 * time.Millisecond)
		}, want: "Save SOCKS5 settings", short: true},
		{name: "dialog-reverse-proxy", setup: func(a *app) {
			a.openReverseProxy("")
			a.reverseDraft.port, a.reverseDraft.target, a.reverseDraft.keepHost = "9000", "https://api.example.com/v1", true
		}, want: "Add reverse proxy"},
		{name: "dialog-reverse-proxy-conflict", setup: func(a *app) {
			a.settingsPath = filepath.Join(t.TempDir(), "settings.json")
			a.reverses = []reverseProxySetting{{ID: "one", Port: 9000, Target: "https://api.example.com/v1", Enabled: true}}
			a.openReverseProxy("")
			a.reverseDraft.port, a.reverseDraft.target = "9000", "http://localhost:8080"
			a.saveReverseProxy()
		}, want: "Port 9000 is already used by another reverse proxy"},
		{name: "dialog-settings-proxy-entries", setup: func(a *app) {
			snapshotSettings(a, 1)
			a.socksOnDraft, a.socksPortInput = true, "7893"
			a.socksAuthDraft, a.socksUserDraft, a.socksPassDraft = true, "device", "secret"
			a.reverses = []reverseProxySetting{
				{ID: "one", Port: 9000, Target: "https://api.example.com/v1", KeepHost: true, Enabled: true, Insecure: true},
				{ID: "two", Port: 9001, Target: "http://127.0.0.1:8080", Enabled: false},
			}
		}, act: func(t *testing.T, tt *ui.Tester) {
			for range 3 {
				tt.Scroll(ui.Point{X: 600, Y: 500}, 0, 500)
			}
			tt.Advance(250 * time.Millisecond)
		}, want: "Add reverse proxy…", short: true},
		{name: "dialog-settings-https", setup: func(a *app) {
			snapshotSettings(a, 2)
			a.sslExclude = "private.example.com"
			a.sslUntrusted = "api.local\n*.dev.test"
		}, want: "Never decrypt", short: true},
		{name: "dialog-settings-appearance", setup: func(a *app) { snapshotSettings(a, 3) }, want: "Settings"},
		{name: "dialog-settings-capture", setup: func(a *app) { snapshotSettings(a, 4) }, want: "Settings"},
		{name: "dialog-settings-allow-list", setup: func(a *app) {
			snapshotSettings(a, 4)
			a.allowOn, a.allowText = true, "api.example.com\n.internal.test"
		}, want: "Only show allowed traffic"},
		{name: "dialog-settings-devices", setup: func(a *app) { snapshotSettings(a, 5) }, want: "Settings"},
		{name: "dialog-settings-certificates", setup: func(a *app) {
			snapshotSettings(a, 6)
			a.certificates.SigningCA = &certs.SigningCA{CertFile: "/Users/me/.vscroxy/ca/custom-ca-cert.pem"}
		}, want: "MITM signing CA", short: true},

		{name: "dialog-ssl", setup: func(a *app) {
			a.sslOpen, a.sslHosts, a.sslExclude, a.sslUntrusted = true, "api.example.com\n*.example.org", "private.example.com", "api.local"
		}, want: "Never decrypt", short: true},
		{name: "dialog-ignore-hosts", setup: func(a *app) { a.ignoreOpen, a.ignoreText = true, "telemetry.example.com\n*.analytics.example.org" }, want: "Ignored hosts"},
		{name: "dialog-ignore-apps", setup: func(a *app) { a.ignoreAppsOpen, a.ignoreAppsText = true, "Updater\nBackground Sync" }, want: "Ignored apps"},
		{name: "dialog-dns-rule", setup: func(a *app) {
			snapshotProfiles(a)
			a.openDNSRule("api.example.com", "Browser")
			a.dnsRuleAddr = "192.168.1.50"
		}, want: "Map a host"},
		{name: "hosts-menu", setup: func(a *app) { snapshotProfiles(a); a.profiles.menuOpen = true }, want: "Manage profiles…"},
		{name: "capture-hosts", setup: func(a *app) {
			snapshotProfiles(a)
			a.flows[0].dns, a.flows[0].hostProfile, a.flows[0].conn.remote = "api.example.com → 10.0.3.21", "Staging:2", "10.0.3.21"
			a.flows[1].conn.remote = "93.184.216.34"
		}, want: "Staging +1"},
		{name: "tools-hosts", setup: func(a *app) { snapshotProfiles(a); a.openTools("hosts") }, want: "Test a host"},
		{name: "tools-hosts-test", setup: func(a *app) {
			snapshotProfiles(a)
			a.openTools("hosts")
			a.profiles.test = "api.example.com"
		}, want: "→ 10.0.3.21 · Staging line 2"},
		{name: "tools-hosts-subscription", setup: func(a *app) {
			snapshotProfiles(a)
			a.openTools("hosts")
			a.profiles.choice = 4
		}, want: "Subscription URL"},
		{name: "tools-hosts-empty", setup: func(a *app) { a.openTools("hosts") }, want: "No Host profiles"},
		{name: "dialog-key-log", setup: func(a *app) { a.openKeyLog() }, want: "TLS key log"},
		{name: "tools-rules", setup: func(a *app) { snapshotRules(a); a.srv = &capture.Server{}; a.openRules() }, want: "Scenario: Offline demo", short: true},
		{name: "tools-rules-network", setup: func(a *app) {
			a.network.presets = []capture.Throttle{{Name: "Unreliable mobile", DownPerSec: 12000, UpPerSec: 3400, Latency: 250 * time.Millisecond, FailurePercent: 25}}
			a.rules = []capture.Rule{{Name: "Slow mobile API", Type: capture.RuleNetwork, Match: "api.example.com/v1", Network: new(a.network.presets[0])}}
			a.openNetworkRules()
		}, want: "Failure (%)", short: true},
		{name: "tools-rules-network-zero", setup: func(a *app) {
			a.rules = []capture.Rule{{Name: "Explicit Off", Type: capture.RuleNetwork, Match: "api.example.com/v1", Network: new(capture.Throttle)}}
			a.openNetworkRules()
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 900, Y: 560}, 0, 550)
			tt.Advance(250 * time.Millisecond)
		}, want: "All zero overrides to Off", short: true},
		{name: "tools-rules-network-invalid", setup: func(a *app) {
			a.rules = []capture.Rule{{Name: "Slow mobile API", Type: capture.RuleNetwork, Match: "api.example.com/v1", Network: new(capture.Throttle{FailurePercent: 25})}}
			a.openNetworkRules()
			a.ruleUI.network.failure = "101"
			a.saveRule()
		}, want: "Failure must be a whole number from 0 to 100", short: true},
		{name: "tools-rules-test", setup: func(a *app) {
			snapshotRules(a)
			a.openRules()
			a.breakOn = true
			a.ruleUI.test = "GET https://api.example.com/v1/users/42"
		}, want: "2 rules act, in the order numbered"},
		{name: "tools-rules-remote", setup: func(a *app) {
			snapshotRules(a)
			a.openRules()
			a.editRule(1, a.rules[1])
			a.ruleUI.problem = "rule 2: Map Remote needs an http(s) base URL without credentials or fragment"
		}, want: "Target base URL"},
		{name: "tools-rules-regex", setup: func(a *app) {
			snapshotRules(a)
			a.openRules()
			r := a.rules[4]
			r.MatchMode, r.Match = "regex", `/v1/payments/\d+$`
			a.editRule(4, r)
		}, want: "A Go regular expression found anywhere in the full URL."},
		{name: "tools-rules-block", setup: func(a *app) {
			snapshotRules(a)
			a.openRules()
			a.editRule(2, a.rules[2])
		}, want: "Proxies it as usual but keeps it out of the table. Rules below it do not act on it."},
		{name: "tools-rules-local-body", setup: func(a *app) {
			snapshotRules(a)
			file := filepath.Join(os.TempDir(), "vscroxy-snapshot-user.json")
			_ = os.WriteFile(file, []byte("{\n  \"id\": 42,\n  \"name\": \"Ada Lovelace\",\n  \"roles\": [\"admin\"]\n}\n"), 0o600)
			a.rules[0].Target = file
			a.openRules()
			a.editRule(0, a.rules[0])
		}, want: "Save rule writes body edits to the selected file."},
		{name: "tools-rules-local-folder", setup: func(a *app) {
			snapshotRules(a)
			a.rules[0].Target, a.rules[0].PathFrom = os.TempDir(), "/v1"
			a.openRules()
			a.editRule(0, a.rules[0])
		}, want: "Strip path prefix"},
		{name: "tools-rules-examples", setup: func(a *app) {
			snapshotRules(a)
			var made []capture.Rule
			for _, e := range []struct {
				name, url, example string
				status             int
				named              bool
			}{
				{"Get project", "https://api.example.com/projects/:id", "Not found", 404, true},
				{"Get project", "https://api.example.com/projects/:id", "Created", 200, false},
				{"List projects", "{{baseUrl}}/projects", "Two projects", 200, false},
			} {
				r := capture.Rule{Name: e.name + " · " + e.example, Type: capture.RuleMapLocal, MatchMode: "regex", Match: capture.MockPattern(e.url), Method: "GET",
					Status: e.status, Target: "/Users/me/.vscroxy/mocks/" + strings.ToLower(strings.ReplaceAll(e.example, " ", "-")) + ".json", Scenario: "Workspace"}
				if e.named {
					r.When = []rules.HeaderCondition{{Name: mockResponseName, Op: rules.HeaderEquals, Value: e.example}}
				}
				made = append(made, r)
			}
			for i := range a.rules {
				a.rules[i].ScenarioActive = false
			}
			a.rules = append(a.rules, made...)
			a.editRule(len(a.rules)-3, a.rules[len(a.rules)-3])
			a.openTools("rules")
		}, want: "Get project · Not found"},
		{name: "tools-rules-empty", setup: func(a *app) { a.openRules() }, want: "Right-click a capture to change it"},
		{name: "tools-rules-script", setup: func(a *app) {
			snapshotRules(a)
			snapshotScripts(a)
			a.rules = append(a.rules, capture.Rule{Name: "Debug headers", Type: capture.RuleScript, Match: "api.example.com/v1/", Target: "Debug headers.js"})
			a.editRule(len(a.rules)-1, a.rules[len(a.rules)-1])
			a.openTools("rules")
		}, want: "Edit script"},
		{name: "tools-scripts", setup: func(a *app) {
			snapshotScripts(a)
			a.rules = []capture.Rule{{Name: "Debug headers", Type: capture.RuleScript, Match: "api.example.com/v1/", Target: "Debug headers.js"}}
			a.openScript("Debug headers")
		}, want: "Run by 1 rule"},
		{name: "tools-scripts-problem", setup: func(a *app) {
			snapshotScripts(a)
			a.openScript("Broken")
		}, want: "No rule runs it yet"},
		{name: "tools-scripts-empty", setup: func(a *app) { a.openTools("scripts") }, want: "No scripts"},
		{name: "tools-addons", setup: func(a *app) {
			snapshotScripts(a)
			a.addons = scriptStore{addon: true, names: []string{"sign"}, texts: map[string]string{"sign": newAddonText("sign")}, problems: map[string]error{}}
			a.addonsShown = true
			a.openTools("scripts")
		}, want: "Required by 1 script"},
		{name: "tools-addons-empty", setup: func(a *app) { a.addons.addon, a.addonsShown = true, true; a.openTools("scripts") }, want: "No addons"},
		{name: "tools-git", setup: func(a *app) {
			a.projectDir, a.projectInput = "/Users/me/project", "/Users/me/project"
			a.git = gitPanel{dir: a.projectDir, root: a.projectDir, branch: "main", loaded: true,
				chosen: "internal/app/git.go",
				files: []gitFile{
					{Path: "internal/app/git.go", Code: " M", Selected: true},
					{Path: "docs/guide.md", Code: "M ", Selected: true},
					{Path: "docs/git-panel.png", Code: "??"},
					{Path: "docs/git.md", Orig: "docs/project-git.md", Code: "R "},
				},
				diff:    "diff --git a/internal/app/git.go b/internal/app/git.go\nindex 3f2a9c1..06b8d6c 100644\n--- a/internal/app/git.go\n+++ b/internal/app/git.go\n@@ -1,6 +1,8 @@\n package app\n \n+// The Git panel reads the project folder's working tree.\n+// Commits name only the files the reader selected.\n func (a *app) refreshGit() {\n-\tgo a.readGit()\n+\tgo a.readWorkingTree()\n }\n",
				message: "Add the project Git panel",
			}
			a.openTools("git")
		}, want: "On branch main"},
		{name: "tools-git-no-project", setup: func(a *app) { a.openTools("git") }, want: "No project folder"},
		{name: "dialog-config-import", setup: func(a *app) {
			snapshotRules(a)
			b, _ := a.exportConfig()
			b.Exported = snapshotTime
			b.Mocks = map[string][]byte{"user.json": []byte("{}")}
			b.Scripts = map[string]string{"Debug headers": ""}
			b.Hosts = &hosts.Set{Profiles: []hosts.Profile{{Name: "Staging"}, {Name: "Default"}}}
			a.configImport = configImport{open: true, path: "/Users/me/vscroxy-config.json", bundle: b, parts: [3]bool{true, true, false}}
		}, want: "Rules, mocks and scripts", short: true},
		{name: "dialog-breakpoint", setup: snapshotBreakpoint, want: "Breakpoint · request paused", short: true},
		{name: "dialog-ws-breakpoint-text", setup: func(a *app) {
			a.socket.open = true
			a.bp = &capture.Breakpoint{Phase: capture.PhaseMessage, URL: "wss://api.example.com/socket", Direction: "out", MessageType: "text"}
			a.bpOpen, a.bpBody = true, `{"action":"subscribe","topic":"prices"}`
		}, want: "Breakpoint · WebSocket message paused", short: true},
		{name: "dialog-ws-breakpoint-binary", setup: func(a *app) {
			a.bp = &capture.Breakpoint{Phase: capture.PhaseMessage, URL: "wss://api.example.com/socket", Direction: "in", MessageType: "binary"}
			a.bpOpen, a.bpBody = true, "AP6AAQ=="
		}, want: "Server → client · binary", short: true},
		{name: "dialog-ws-breakpoint-invalid", setup: func(a *app) {
			a.bp = &capture.Breakpoint{Phase: capture.PhaseMessage, URL: "wss://api.example.com/socket", Direction: "out", MessageType: "binary"}
			a.bpOpen, a.bpBody = true, "/wA"
		}, want: "Enter canonical padded base64 for the binary message.", short: true},
		{name: "dialog-ws-breakpoint-readonly", setup: func(a *app) {
			a.bp = &capture.Breakpoint{Phase: capture.PhaseMessage, URL: "wss://api.example.com/socket", Direction: "in", MessageType: "binary", BodyReadOnly: true}
			a.bpOpen = true
		}, want: "Message exceeds the editor limit or is invalid UTF-8. Continue unchanged or drop it.", short: true},
		{name: "dialog-breakpoint-readonly", setup: func(a *app) {
			snapshotBreakpoint(a)
			a.bp.Phase, a.bp.BodyReadOnly, a.bpStatus = capture.PhaseResponse, true, "503"
		}, want: "Breakpoint · response paused", short: true},
		{name: "dialog-breakpoint-tables", setup: func(a *app) {
			snapshotFormBreakpoint(a)
		}, want: "Form fields", short: true},
		{name: "dialog-breakpoint-raw", setup: func(a *app) {
			snapshotFormBreakpoint(a)
			a.toggleRaw()
		}, want: "Raw message", short: true},
		{name: "dialog-breakpoint-templates", setup: func(a *app) {
			snapshotBreakpoint(a)
			body := `{"name":"Admin project","owner":"admin"}`
			a.bpTemplates = []bpTemplate{{Name: "Admin project", Phase: "request", Method: "POST", Headers: "Authorization: Bearer test-admin\nContent-Type: application/json", Body: &body}}
			a.applyBreakTemplate(a.bpTemplates[0])
		}, want: "Template: Admin project", short: true},
		{name: "dialog-breakpoint-template-save", setup: func(a *app) {
			snapshotBreakpoint(a)
			a.bpSaving, a.bpName = true, "Create project"
		}, want: "Cancel", short: true},
		{name: "dialog-vault", setup: func(a *app) {
			a.vault.open, a.vault.loaded = true, true
			a.vault.rows = []vaultRow{{name: "demo_token", value: "fake-snapshot-token", domains: "api.example.com"}}
		}, want: "Let scripts use pm.vault", short: true},
		{name: "dialog-vault-revealed", setup: func(a *app) {
			a.vault.open, a.vault.loaded = true, true
			a.vault.rows = []vaultRow{{name: "demo_token", value: "fake-snapshot-token", domains: "api.example.com", revealed: true}}
		}, want: "Hide secret 1"},
		{name: "dialog-vault-reset", setup: func(a *app) {
			a.vault.open, a.vault.loaded, a.vault.resetting = true, true, true
			a.vault.problem = "Vault key unavailable; the original encrypted file has not been replaced."
		}, want: "Delete all secrets and start over", short: true},
		{name: "dialog-cookies", setup: snapshotCookieManager, want: "Keep cookies after quitting", short: true},
		{name: "dialog-cookies-edit", setup: func(a *app) {
			snapshotCookieManager(a)
			for _, item := range a.requestCookies().snapshot() {
				if item.cookie.Name == "session" {
					a.startCookieEdit(item)
					break
				}
			}
		}, want: "Set-Cookie line", short: true},
		{name: "dialog-cookies-clear", setup: func(a *app) {
			snapshotCookieManager(a)
			a.cookieUI.confirm = true
		}, want: "Every cookie in the request jar will be deleted.", short: true},
		{name: "dialog-cookies-empty", setup: func(a *app) {
			a.openCookies()
		}, want: "No cookies yet", short: true},
		{name: "commands-search", setup: func(a *app) {
			a.workbench.openPalette()
			a.workbench.query = "projects"
		}, want: "List projects"},
		{name: "capture-json-columns", setup: snapshotJSONColumns, want: "9007199254740993"},
		{name: "capture-graphql", setup: snapshotGraphQL, want: "query Search"},
		{name: "dialog-graphql-column", setup: func(a *app) {
			a.openColumn()
			a.columnDraft = graphqlColumn
		}, want: "Selected operations from GET parameters"},
		{name: "dialog-graphql-filter", setup: func(a *app) {
			snapshotGraphQL(a)
			a.views.init(a, "")
			a.openFilter()
			a.views.editTriage.Operation = "Search"
		}, want: "GraphQL operation (exact, case-sensitive)"},
		{name: "dialog-filter-all", setup: func(a *app) {
			a.views.init(a, "")
			a.openFilter()
			a.views.editTriage.Method, a.views.editStatus = "GET", "4xx"
		}, want: "All (AND)", short: true},
		{name: "dialog-filter-any", setup: func(a *app) {
			a.views.init(a, "")
			a.openFilter()
			a.views.editTriage.Method, a.views.editStatus, a.views.editMatch = "GET", "4xx", "Any (OR)"
		}, want: "Any (OR)", short: true},
		{name: "capture-filter-any", setup: func(a *app) {
			a.views.init(a, "")
			a.filterTriage.Method, a.filterStatus, a.filterAny = "GET", "4xx", true
			a.views.capture(a)
			a.applyFilter()
		}, want: "Content: OR"},
		{name: "capture-filter-any-empty", setup: func(a *app) {
			a.views.init(a, "")
			a.filterTriage.Method, a.filterStatus, a.filterAny = "DELETE", "5xx", true
			a.views.capture(a)
			a.applyFilter()
		}, want: "Content: OR"},
		{name: "capture-search-text", setup: func(a *app) {
			a.views.init(a, "")
			a.query = "projects"
			a.views.capture(a)
			a.applyFilter()
		}, want: "Search traffic"},
		{name: "capture-search-wildcard", setup: func(a *app) {
			a.views.init(a, "")
			a.query = "*.example.com/projects*"
			a.views.capture(a)
			a.applyFilter()
		}, want: "*.example.com/projects*"},
		{name: "capture-search-regex", setup: func(a *app) {
			a.views.init(a, "")
			a.query = `/(projects|LOGIN)$/`
			a.views.capture(a)
			a.applyFilter()
		}, want: `/(projects|LOGIN)$/`},
		{name: "capture-search-error", setup: func(a *app) {
			a.views.init(a, "")
			a.query = "/[/"
			a.views.capture(a)
			a.applyFilter()
		}, want: "Invalid search pattern"},
		{name: "capture-search-text-conditions", setup: func(a *app) {
			a.views.init(a, "")
			a.query = `NOT request.host:example AND (client.app = curl OR client.app = Safari)`
			a.commitQuery()
			a.views.capture(a)
			a.applyFilter()
		}, want: "client.app = Safari"},
		{name: "tools-graphql-rule", setup: func(a *app) {
			r := capture.Rule{Name: "Search only", Type: capture.RuleBlock, Match: "/graphql", Operation: "Search"}
			a.rules = []capture.Rule{r}
			a.openTools("rules")
			a.editRule(0, r)
			a.ruleUI.test = "POST https://api.example.com/graphql"
			a.ruleUI.testBody = `{"query":"query Search { items { id } } query Other { viewer { id } }","operationName":"Search"}`
		}, want: "1 rule acts, in the order numbered"},
		{name: "dialog-column", setup: func(a *app) { a.openColumn(); a.columnDraft.Name = "x-request-id" }, want: "Add column"},
		{name: "dialog-json-column", setup: func(a *app) {
			a.openColumn()
			a.columnDraft = customColumn{Source: sourceResponseJSON, Name: "/data/user/id"}
		}, want: "Scalar response field."},
		{name: "dialog-folder", setup: func(a *app) { a.openFolder("Workspace") }, want: "Collection · Workspace", short: true},
		{name: "dialog-code", setup: func(a *app) { draft(a); a.openCode() }, want: "Code language", short: true},
		{name: "dialog-code-swift", setup: func(a *app) { draft(a); a.code.language = "Swift (URLSession)"; a.openCode() }, want: "Swift 5+; FoundationNetworking supplies URLSession on Linux.", short: true},
		{name: "dialog-code-restsharp", setup: func(a *app) { draft(a); a.code.language = "C# (RestSharp)"; a.openCode() }, want: "Code: C# (RestSharp)", short: true},
		{name: "dialog-import-center", setup: (*app).openImportCenter, want: "Choose folder…", short: true},
		{name: "dialog-curl-error", setup: (*app).openCurlImport, act: func(t *testing.T, tt *ui.Tester) {
			click("cURL command")(t, tt)
			tt.SetClipboard("curl https://example.test --data @private.txt")
			tt.Key(ui.Cmd, ui.KeyV)
			click("Import request")(t, tt)
		}, want: "@files and stdin are not read", short: true},
		{name: "dialog-import-url", setup: func(a *app) {
			a.openImportSource(importRemote)
		}, want: "32 MiB", short: true},
		{name: "dialog-import-report", setup: func(a *app) {
			a.importReport = importReport{open: true, title: "Import review", intro: "Imported requests; review unsupported fields before sending."}
			for i := range 16 {
				a.importReport.lines = append(a.importReport.lines, fmt.Sprintf("Request %d: unsupported collection option was not imported.", i+1))
			}
		}, want: "Import review", short: true},
		{name: "dialog-import-capture-report", setup: func(a *app) {
			data := []byte(`[{"status":"COMPLETE","method":"GET","scheme":"https","host":"api.example.com","path":"/","request":{"header":{"headers":[]}},"response":{"status":200,"header":{"headers":[]},"body":{"encoded":"not base64!","size":12}}}]`)
			a.importCaptureData(data, "broken-body.chlsj")
		}, want: "Imported “broken-body.chlsj”", short: true},
		{name: "dialog-save-collection", setup: func(a *app) { a.openCollectionSave(a.flows) }, want: "Save 2 requests to collection"},
		{name: "dialog-replay", setup: func(a *app) { a.openReplay(a.flows) }, want: "Replay 2 requests"},
		{name: "dialog-replay-error", setup: func(a *app) { a.openReplay(a.flows); a.replayUI.timeout = "86401" }, want: "Enter 0–86400 seconds."},
		{name: "dialog-replay-busy", setup: func(a *app) {
			a.openReplay(a.flows)
			a.replayUI.updates, a.replayUI.cancel = make(chan replayOutcome), func() {}
		}, want: "Stop replay"},
		{name: "dialog-replay-advanced", setup: func(a *app) {
			a.openReplay(a.flows)
			a.replayUI.repeat, a.replayUI.concurrency, a.replayUI.interval = "3", "2", "250"
		}, want: "Total: 6 sends."},
		{name: "dialog-replay-invalid", setup: func(a *app) {
			for range 4 {
				f := a.flows[0]
				f.id = len(a.flows) + 1
				f.url = "https://api.example.com/extra/" + fmt.Sprint(f.id)
				a.flows = append(a.flows, f)
			}
			a.recount()
			a.applyFilter()
			a.openReplay(a.flows)
			a.replayUI.repeat = "100"
		}, want: "batch limit is 500"},
		{name: "dialog-replay-summary", setup: func(a *app) {
			a.openReplay(a.flows)
			a.replayUI.repeat, a.replayUI.concurrency, a.replayUI.interval = "3", "2", "250"
			a.replayUI.total, a.replayUI.done, a.replayUI.failed, a.replayUI.canceled = 6, 5, 1, 0
			a.replayUI.statuses = map[int]int{200: 4}
			a.replayUI.latencySum, a.replayUI.latencyN = 800, 4
			a.replayUI.elapsed = 2 * time.Second
			a.replayUI.finished = true
			a.replayUI.problem = "connection reset by peer"
		}, want: "200 × 4", short: true},
		{name: "dialog-replay-canceled", setup: func(a *app) {
			a.openReplay(a.flows)
			a.replayUI.repeat, a.replayUI.concurrency, a.replayUI.interval = "3", "2", "250"
			a.replayUI.total, a.replayUI.done, a.replayUI.failed, a.replayUI.canceled = 6, 5, 0, 1
			a.replayUI.statuses = map[int]int{200: 4}
			a.replayUI.latencySum, a.replayUI.latencyN = 800, 4
			a.replayUI.elapsed = 2 * time.Second
			a.replayUI.stopped, a.replayUI.finished = true, true
		}, want: "1 canceled", short: true},
		{name: "capture-replay-result", setup: func(a *app) {
			a.replayResults = []replayResult{{source: a.flows[0], reply: capture.Flow{Status: 200}}}
		}, want: "Inspect replay"},
		{name: "dialog-export-csv", setup: func(a *app) { a.exportCSV() }, want: "Export CSV", short: true},
		{name: "dialog-protobuf", setup: func(a *app) { a.protobuf.open, a.protobuf.problem = true, "Missing import: common.proto" }, want: "Protobuf schema", short: true},
		{name: "dialog-protobuf-busy", setup: func(a *app) { a.protobuf.open, a.protobuf.loading = true, true }, want: "Compiling and linking schema…"},
		{name: "dialog-socket", setup: func(a *app) { a.socket.open, a.socket.url = true, "wss://api.example.com/events" }, want: "WebSocket session · Not connected", short: true},
		{name: "dialog-sse", setup: func(a *app) { a.sse.open, a.sse.url = true, "https://api.example.com/events" }, want: "SSE session", short: true},
		{name: "dialog-sse-live", setup: func(a *app) {
			a.sse = sseWorkbench{open: true, url: "https://api.example.com/events", session: &sseSession{state: "Connected", events: []sseSessionEvent{
				{seq: 1, at: snapshotTime, detail: "Connected · https://api.example.com/events\n\nContent-Type: text/event-stream\nX-Trace: session-73"},
				{seq: 2, at: snapshotTime.Add(time.Second), eventType: "price", id: "73", data: "{\n  \"symbol\": \"DEMO\",\n  \"price\": 128.75,\n  \"change\": -2.25\n}", size: 64},
				{seq: 3, at: snapshotTime.Add(2 * time.Second), eventType: "message", id: "74", data: "ready", size: 5},
			}}}
		}, act: click("SSE event 2"), want: "Type: price · ID: 73", short: true},
		{name: "dialog-sse-headers", setup: func(a *app) {
			a.sse = sseWorkbench{open: true, url: "https://api.example.com/events", session: &sseSession{state: "Connected", events: []sseSessionEvent{
				{seq: 1, at: snapshotTime, detail: "Connected · https://api.example.com/events\n\nCache-Control: no-cache\nContent-Type: text/event-stream\nX-Trace: session-73"},
			}}}
		}, act: click("SSE event 1"), want: "SSE event payload", short: true},
		{name: "dialog-sse-retry", setup: func(a *app) {
			a.sse = sseWorkbench{open: true, reconnect: true, url: "https://api.example.com/events", session: &sseSession{state: "Reconnecting", events: []sseSessionEvent{
				{seq: 1, at: snapshotTime, detail: "Reconnecting in 3s · Last-Event-ID: 73"},
			}}}
		}, act: click("SSE event 1"), want: "SSE session", short: true},
		{name: "dialog-sse-failed", setup: func(a *app) {
			a.sse = sseWorkbench{open: true, url: "https://api.example.com/events", session: &sseSession{state: "Failed", finished: true, events: []sseSessionEvent{
				{seq: 1, at: snapshotTime, detail: "Stream failed: SSE requires HTTP 200 and text/event-stream; got 401 Unauthorized (text/plain)"},
			}}}
		}, act: click("SSE event 1"), want: "SSE session", short: true},
		{name: "dialog-sse-truncated", setup: func(a *app) {
			a.sse = sseWorkbench{open: true, url: "https://api.example.com/events", session: &sseSession{state: "Ended", finished: true, evicted: 8, events: []sseSessionEvent{
				{seq: 207, at: snapshotTime, eventType: "message", id: "last", data: "Retained payload preview…\nRetained 65535 of 90000 bytes", size: 90000},
			}}}
		}, act: click("SSE event 207"), want: "SSE session", short: true},
		{name: "dialog-socket-protobuf", setup: func(a *app) {
			a.socket.open, a.socket.url = true, "wss://api.example.com/events"
			a.socket.session = &wsSession{state: "Disconnected", events: []wsSessionEvent{{Sequence: 1, At: snapshotTime, Direction: "In", Kind: websocket.BinaryMessage, Data: []byte("\x08\x49\x12\x04Demo"), Size: 8}}}
		}, act: func(t *testing.T, tt *ui.Tester) {
			click("Session message 1")(t, tt)
			click("Protobuf")(t, tt)
		}, want: "1 of 1 message", short: true},
		{name: "dialog-socket-truncated", setup: func(a *app) {
			a.socket.open, a.socket.url = true, "wss://api.example.com/events"
			a.socket.session = &wsSession{state: "Disconnected", events: []wsSessionEvent{{Sequence: 1, At: snapshotTime, Direction: "In", Kind: websocket.BinaryMessage, Data: []byte("\x08\x49"), Size: 512}}}
		}, act: func(t *testing.T, tt *ui.Tester) {
			click("Session message 1")(t, tt)
			click("Protobuf")(t, tt)
		}, want: "Incomplete message: 2 of 512 bytes retained", short: true},
		{name: "dialog-socket-payload", setup: func(a *app) {
			a.socket.open, a.socket.url = true, "wss://api.example.com/events"
			a.socket.encoding, a.socket.message, a.socket.subprotocols = "Hex", "01 7f a3", "events.v2, events.v1"
			a.socket.session = &wsSession{state: "Disconnected", events: []wsSessionEvent{
				{Sequence: 1, At: snapshotTime, Direction: "In", Kind: websocket.TextMessage, Data: []byte(`{"event":"ready"}`), Size: 17},
				{Sequence: 2, At: snapshotTime.Add(time.Second), Direction: "In", Kind: websocket.BinaryMessage, Data: []byte{0x01, 0x7f, 0xa3}, Size: 512},
			}}
		}, act: func(t *testing.T, tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 300)
			click("Session message 2")(t, tt)
		}, want: "Session payload", short: true},
		{name: "dialog-api-generation", setup: func(a *app) { a.apiGenerateOpen, a.apiCollection = true, "Workspace" }, want: "Generate OpenAPI draft"},
		{name: "dialog-devices", setup: func(a *app) {
			a.deviceUI = deviceSetup{open: true, ips: []string{"192.168.1.10"}, ip: "192.168.1.10", port: "7891", allowed: "192.168.1.20"}
		}, want: "LAN off", short: true},
		{name: "dialog-client", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 1, runtime: "cURL", url: "https://api.example.com/projects",
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem"}
		}, want: "Copy client example", short: true},
		{name: "dialog-client-oneclick-terminal", setup: func(a *app) {
			a.settingsPath = filepath.Join(os.TempDir(), "vscroxy-snapshot", "settings.json")
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetTerminal,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem"}
		}, want: "Open terminal", short: true},
		{name: "dialog-client-oneclick-terminal-no-bundle", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetTerminal,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem"}
		}, want: "System CA bundle unavailable", short: true},
		{name: "dialog-client-oneclick-chrome", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetChrome,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem"}
		}, want: "Open Chrome", short: true},
		{name: "dialog-client-oneclick-firefox", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetFirefox,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem"}
		}, want: "Open Firefox", short: true},
		{name: "dialog-client-oneclick-android", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetAndroid,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem",
				androidLoaded: true, androidSerial: "emulator-5554",
				android: []clientsetup.AndroidDevice{{Serial: "emulator-5554", State: "device", Model: "Pixel_7"}}}
		}, want: "Set proxy", short: true},
		{name: "dialog-client-oneclick-android-saved", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetAndroid,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem",
				androidLoaded: true, androidSerial: "emulator-5554",
				android: []clientsetup.AndroidDevice{{Serial: "emulator-5554", State: "device", Model: "Pixel_7"}},
				androidApplied: map[string]androidProxyState{
					"emulator-5554": {Previous: "10.0.2.2:8888", Port: 7890},
				}}
		}, want: "Forget saved proxy", short: true},
		{name: "dialog-client-oneclick-android-missing", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetAndroid,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem",
				androidLoaded: true, androidProblem: "adb not found; install Android platform-tools and put adb on PATH"}
		}, want: "adb not found", short: true},
		{name: "dialog-client-oneclick-ios", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetIOS,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem"}
		}, want: "iOS simulator", short: true},
		{name: "dialog-client-oneclick-java", setup: func(a *app) {
			a.settingsPath = filepath.Join(os.TempDir(), "vscroxy-snapshot", "settings.json")
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetJava,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem",
				javaCACerts: "/Library/Java/JavaVirtualMachines/jdk-27.jdk/Contents/Home/lib/security/cacerts"}
		}, want: "Import…", short: true},
		{name: "dialog-client-oneclick-electron", setup: func(a *app) {
			a.clientUI = clientSetup{open: true, tab: 0, target: clientTargetElectron,
				addr: "127.0.0.1:7890", caPath: "/Users/me/.vscroxy/ca/vscroxy-ca-cert.pem",
				electronPath: "/Applications/Slack.app"}
		}, want: "Launch with proxy", short: true},
		{name: "commands-one-click", setup: func(a *app) {
			a.workbench.openPalette()
			a.workbench.query = "Android emulator"
		}, want: "Set up an Android emulator…"},
		{name: "secondary-diagnostics", setup: func(a *app) {
			snapshotSettings(a, 0)
			a.settingsOpen = false
			a.diagnostics.target = "https://api.example.com/projects"
			a.openDiagnostics(nil, diagnoseMac)
		}, want: "Connection diagnostics"},
		{name: "secondary-diagnostics-failure", setup: func(a *app) {
			snapshotSettings(a, 0)
			a.settingsOpen = false
			f := a.flows[0]
			f.id, f.kind, f.method, f.url, f.host, f.path, f.status = 99, "connect", "CONNECT", "https://api.example.com:443", "api.example.com", "", 0
			f.conn.errorStage, f.conn.error = "TLS client", "remote error: tls: unknown certificate authority"
			f.live = true
			a.flows = append(a.flows, f)
			a.openDiagnostics(&a.flows[len(a.flows)-1], diagnoseMac)
		}, want: "Possible causes · not confirmed"},
		{name: "secondary-diagnostics-device", setup: func(a *app) {
			snapshotSettings(a, 0)
			a.settingsOpen = false
			a.diagnostics.demoRunning, a.diagnostics.demoAddr = true, "127.0.0.1:7890"
			a.diagnostics.target = "https://api.example.com/projects"
			a.openDiagnostics(nil, diagnoseDevice)
		}, want: "Device access is off"},
		{name: "dialog-clear", setup: func(a *app) { a.clearOpen = true }, want: "Clear captured requests?"},
		{name: "dialog-clear-records", setup: func(a *app) { snapshotRuns(a); a.experiments.clearing = true }, want: "Clear runs?"},
		{name: "dialog-mark", setup: func(a *app) { a.openMark(a.flows[0]); a.markNote = "Investigate cache response" }, want: "Note"},
		{name: "dialog-mark-keyboard", setup: func(a *app) { a.openMark(a.flows[0]) }, want: "Add note", short: true},
		{name: "dialog-mark-primary-hover", setup: func(a *app) { a.openMark(a.flows[0]) }, act: func(t *testing.T, tt *ui.Tester) {
			box, ok := tt.Find("Save")
			if !ok {
				t.Fatal("missing primary action")
			}
			tt.MoveTo(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
		}, want: "Save"},
		{name: "dialog-mark-primary-pressed", setup: func(a *app) { a.openMark(a.flows[0]) }, act: func(t *testing.T, tt *ui.Tester) {
			box, ok := tt.Find("Save")
			if !ok {
				t.Fatal("missing primary action")
			}
			tt.Press(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}, 0)
		}, want: "Save"},
		{name: "dialog-delete", setup: func(a *app) { a.confirmDeleteFolder("Workspace") }, want: "Delete collection"},
		{name: "dialog-close-unsaved", setup: func(a *app) { draft(a); a.closingDocument = a.requestDocument }, want: locales.DraftUnsavedDetail()},
		{name: "dialog-rename", setup: func(a *app) { draft(a); a.renameOpen = true }, want: "Rename request"},
		{name: "dialog-header-warning", setup: func(a *app) { draft(a); a.requestDocument.headerWarn = true }, want: "Bulk edit shows credentials"},
		{name: "commands", setup: func(a *app) { a.workbench.openPalette() }, want: "Find command"},
		{name: "commands-unavailable", setup: func(a *app) { a.workbench.openPalette(); a.workbench.query = "Send request" }, want: "Send request"},
		{name: "active-tools", setup: snapshotActiveTools, want: "Disable Scenario: Offline"},
		{name: "active-tools-upstream-error", setup: func(a *app) {
			snapshotActiveTools(a)
			a.upstream, a.upstreamProblem = "", "PAC https://pac.example/proxy.pac: GET returned 503 Service Unavailable"
			a.upstreamLoading = false
		}, want: "Disable Upstream error"},
		{name: "active-tools-upstream-loading", setup: func(a *app) {
			snapshotActiveTools(a)
			a.upstream, a.upstreamProblem = "", "Upstream configuration is loading"
			a.upstreamLoading = true
		}, want: "Disable Upstream loading"},
		{name: "requests-active-tools", setup: func(a *app) { snapshotActiveTools(a); draft(a) }, want: "Disable No Caching"},
		{name: "shell-menu", act: click("Manage"), menu: "Network"},
		{name: "tools-menu", setup: snapshotActiveTools, act: click("Manage"), menu: "Cookies…"},
		{name: "network-submenu", setup: snapshotActiveTools, act: func(t *testing.T, tt *ui.Tester) {
			click("Manage")(t, tt)
			if err := chooseMenu(tt, "Network"); err != nil {
				t.Fatal(err)
			}
		}, menu: "No Caching"},
		{name: "notifications", toasts: []ui.Toast{
			{Title: "Session exported", Type: "success"},
			{Title: "Rules apply to new requests", Type: "info"},
			{Title: "Replay failed", Description: "The upstream connection was refused.", Type: "error", Action: "Inspect request"},
		}, want: "Inspect request"},
		{name: "notification-error", setup: func(a *app) {
			a.done("Saved List projects")
			a.fail("Save session", errors.New("open /home/user/.vscroxy/sessions/1f3c.json: no space left on device"))
		}, want: "no space left on device"},
		{name: "notification-warning", toasts: []ui.Toast{{Title: "Response body incomplete", Description: "The captured bytes are still available.", Type: "warning"}}, want: "Response body incomplete"},
		{name: "capture-menu", act: click("More capture options"), menu: "Clear unpinned requests…"},
		{name: "collections-menu", setup: func(a *app) { a.sidebarMode = sidebarCollections }, act: click("Collection options"), menu: "Generate API from collection…"},
		{name: "body-menu", setup: func(a *app) { a.workbench.sidePercent = 40 },
			act: click("Response body format"), menu: "Pretty"},
		{name: "inspector-menu", act: click("Inspector options"), menu: "Replay"},
		{name: "request-menu", setup: draft, act: click("Request options"), menu: "Copy as cURL"},
		{name: "capture-copy-menu", act: click("Copy as…"), menu: "Markdown table"},
		{name: "capture-selection-csv", setup: func(a *app) { a.chosen.Add(2) }, act: click("Actions for selected requests"), want: "Export chosen CSV (2)…"},
		{name: "collection-folder-menu", setup: func(a *app) {
			a.page = pageRequest
			a.requests[0].Examples = []request.Example{{ID: "e", Name: "Two projects", Status: 200, Body: "[]"}}
		}, act: func(t *testing.T, tt *ui.Tester) {
			if err := tt.RightClick("Collection: Workspace"); err != nil {
				t.Fatal(err)
			}
		}, menu: "Mock “Workspace” from examples"},
		{name: "traffic-menu", act: func(t *testing.T, tt *ui.Tester) {
			if err := tt.RightClick("api.example.com/projects"); err != nil {
				t.Fatal(err)
			}
		}, menu: "Edit request"},
	}
	for _, auth := range []string{"Bearer", "Basic", "API key", request.AuthOAuth2, request.AuthOAuth1,
		request.AuthDigest, request.AuthNTLM, request.AuthAWS, request.AuthJWT, request.AuthHawk, request.AuthEdgeGrid, request.AuthASAP} {
		states = append(states, snapshot{name: "requests-auth-" + auth, setup: func(a *app) {
			draft(a)
			a.composeTab, a.auth.Type = composeTabAuth, auth
		}, want: "Authorization type"})
	}
	states = append(states, snapshot{name: "requests-auth-oauth2-tokens", setup: func(a *app) {
		draft(a)
		a.composeTab, a.auth.Type = composeTabAuth, request.AuthOAuth2
		a.auth.OAuth2 = request.OAuth2{Grant: request.GrantClientCredentials, TokenURL: "https://login.example.com/token", ClientID: "desktop-app"}
		a.oauthTokens.loaded = true
		a.tokens.Load([]request.Token{{
			Access: "eyJhbGciOiJIUzI1NiJ9.snapshot-access-token", Refresh: "refresh-token", Scope: "read write",
			Expiry: time.Now().Add(45 * time.Minute), Key: a.auth.OAuth2.Key(), Label: "Client credentials · desktop-app · login.example.com",
			Config: a.auth.OAuth2,
		}})
	}, want: "Saved access tokens"})
	states = append(states, snapshot{name: "requests-auth-oauth1-rsa", setup: func(a *app) {
		draft(a)
		a.composeTab, a.auth.Type = composeTabAuth, request.AuthOAuth1
		a.auth.OAuth1.SignatureMethod, a.auth.OAuth1.PrivateKey = "RSA-SHA256", "-----BEGIN PRIVATE KEY-----"
	}, want: "Authorization type"})
	states = append(states, snapshot{name: "requests-auth-asap-filled", setup: func(a *app) {
		draft(a)
		a.composeTab, a.auth.Type = composeTabAuth, request.AuthASAP
		a.auth.ASAP = request.ASAPAuth{
			Algorithm: "RS256", Issuer: "svc.example.com", Audience: "api.example.com", KeyID: "key-1",
			PrivateKey: "-----BEGIN PRIVATE KEY-----", Subject: "user-1", Claims: `{"scope":"read"}`, Expiry: 3600,
		}
	}, want: "Additional claims"})
	states = append(states, snapshot{name: "requests-auth-ntlm-filled", setup: func(a *app) {
		draft(a)
		a.composeTab, a.auth.Type = composeTabAuth, request.AuthNTLM
		a.auth.NTLM = request.NTLMAuth{
			Username: "{{ntlm_user}}", Password: "{{vault:ntlm_password}}",
			Domain: "EXAMPLE", Workstation: "PC-01", DisableRetry: true,
		}
	}, want: "Disable retrying the request"})
	for _, mode := range []string{"Auto", "Pretty", "JSON", "Hex", "Preview", "Protobuf"} {
		want := map[string]string{"Auto": "Body text", "Pretty": "Body text", "JSON": "projects", "Hex": "00000000", "Preview": "Rich text", "Protobuf": "1 of 1 message"}[mode]
		states = append(states, snapshot{name: "body-" + mode, setup: func(a *app) {
			// Wide enough for the pane's own row: a narrow pane keeps its
			// tabs and moves the format menu into its ⋯ menu.
			a.workbench.sidePercent = 40
			if mode == "Preview" {
				a.flows[0].respHeader.Set("Content-Type", "text/html")
				a.flows[0].resBody = "<h1>Snapshot preview</h1><p>Rendered locally, without a web view.</p>"
			}
			if mode == "Protobuf" {
				a.flows[0].respHeader.Set("Content-Type", "application/protobuf")
				a.flows[0].resBody = "\x08\x49\x12\x04Demo"
			}
		}, act: func(t *testing.T, tt *ui.Tester) { chooseBodyFormat(t, tt, "response", mode) }, want: want})
	}
	states = append(states, snapshot{name: "body-image", setup: func(a *app) {
		img := image.NewRGBA(image.Rect(0, 0, 24, 24))
		for y := range 24 {
			for x := range 24 {
				img.SetRGBA(x, y, color.RGBA{R: uint8(x * 10), G: uint8(y * 10), B: 128, A: 255})
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		a.flows[0].respHeader.Set("Content-Type", "image/png")
		a.flows[0].resBody = b.String()
	}, want: "24 × 24 px"})

	for step, label := range collectionSteps() {
		states = append(states, snapshot{name: "dialog-collection-" + strings.ToLower(label), setup: func(a *app) {
			a.openCollectionWizard(collectionWizardFlows())
			a.collectionUI.step, a.collectionUI.grouping = step, 1
			a.collectionUI.name = "Example API"
			a.collectionUI.organize()
		}, want: "Nothing is saved until Create.", short: true})
	}
	states = append(states, snapshot{name: "dialog-current-values", setup: func(a *app) {
		a.envs[0].Current = map[string]string{"authorization": "Bearer local-only-fixture", "baseUrl": "https://local.example.com"}
		a.openVars()
	}, want: "Persist all current", short: true})
	states = append(states, snapshot{name: "dialog-folder-variables", setup: func(a *app) {
		a.folders = []request.Folder{{Path: "Workspace", Variables: []request.Variable{{Name: "baseUrl", Initial: "https://api.example.com"}, {Name: "region", Initial: "eu"}}}}
		a.folderCurrent = map[string]map[string]string{"Workspace": {"region": "us", "token": "local-secret"}}
		a.openFolder("Workspace")
		a.folderUI.tab = 2
	}, want: "Variable current value 3", short: true})
	states = append(states, snapshot{name: "collection-matched", setup: func(a *app) {
		a.requests[0].Name = "Get project"
		a.requests[0].URL = "https://api.example.com/projects"
	}, act: click("Saved: Get project"), want: "Request pane options"})

	return states
}

var graphqlSnapshotDoc *requestDocument

var snapshotTime = time.Date(2026, 1, 15, 10, 30, 0, 0, time.UTC)

func snapshotSettings(a *app, tab int) {
	a.settingsOpen, a.settingsTab = true, tab
	// The categories mark the chosen one by its id, as openSettings does: a
	// scene without it renders every row the same and hides the selection.
	a.settingsChoice = strconv.Itoa(tab)
	// Render known state; never read or write this machine's proxy/CA setup.
	a.systemProxy.checked, a.systemProxy.shown = true, true
	a.systemProxy.check.Target = a.systemProxyTarget()
	a.certificate.checked = true
}

// snapshotFormBreakpoint pauses a form POST with a query, so the breakpoint
// shows its query and form tables as the proxy hands the pause over.
func snapshotFormBreakpoint(a *app) {
	bp := capture.Breakpoint{ID: 1, Method: "POST", URL: "https://api.example.com/search?q=a+b", Header: http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}, Body: "name=a+b&x=1"}
	a.bp, a.bpOpen = &bp, true
	a.bpMethod, a.bpURL, a.bpHeaders, a.bpBody = bp.Method, bp.URL, request.HeaderBlock(bp.Header), bp.Body
	a.splitTables()
}

func snapshotBreakpoint(a *app) {
	a.bp = &capture.Breakpoint{ID: 1, Method: "POST", URL: "https://api.example.com/projects"}
	a.bpOpen, a.bpMethod, a.bpURL = true, "POST", a.bp.URL
	a.bpHeaders, a.bpBody = "Content-Type: application/json\nX-Trace: demo", `{"name":"Demo project"}`
}

func snapshotRules(a *app) {
	a.rules = []capture.Rule{
		{Name: "Mock user profile", Type: capture.RuleMapLocal, Match: "api.example.com/v1/users/", Method: "GET", Target: "/Users/me/mocks/user.json", Status: 200, Scenario: "Offline demo", ScenarioActive: true},
		{Name: "Orders → staging", Type: capture.RuleMapRemote, MatchMode: "wildcard", Match: "*.example.com/v1/orders/*", Target: "https://staging.example.com:8443", PathFrom: "/v1/", PathTo: "/api/v1/", KeepHost: true,
			Apps: []string{"Google Chrome*"}, When: []rules.HeaderCondition{{Name: "X-Env", Op: "equals", Value: "staging"}, {Name: "Authorization", Op: "present"}}},
		{Name: "Hide analytics", Type: capture.RuleBlock, Block: capture.BlockHide, Match: "analytics.example.com", Apps: []string{"Google Chrome*"}},
		{Name: "Pause user requests", Type: capture.RuleBreak, Match: "/v1/users"},
		{Name: "Inspect payments", Type: capture.RuleBreakResponse, Match: "/v1/payments", Method: "POST"},
		{Name: "Offline users", Type: capture.RuleBlock, Match: "api.example.com/v1/users", Scenario: "Offline demo", ScenarioActive: true},
	}
}

func snapshotScripts(a *app) {
	s := &a.scripts
	s.names = []string{"Broken", "Debug headers"}
	s.texts = map[string]string{
		"Debug headers": "// Tag requests to the API, and see what came back.\nimport { sign } from \"sign\";\n\nexport function onRequest() {\n  pm.request.headers.upsert(\"X-Signature\", sign(pm.request.body.raw, process.env.SIGNING_KEY));\n  pm.request.headers.upsert(\"X-Debug\", \"1\");\n  pm.variables.set(\"startedAt\", Date.now());\n}\n\nexport function onResponse() {\n  console.log(pm.response.code, Date.now() - Number(pm.variables.get(\"startedAt\")), \"ms\");\n  if (pm.response.code >= 500) pm.response.code = 200;\n}\n",
		"Broken":        "export function onRequest() {\n  pm.request.headers.upsert(\n}\n",
	}
	s.problems = map[string]error{}
	s.parsed = map[string]*request.ProxyScript{}
	for name, text := range s.texts {
		if p, err := request.ParseProxyScript(name, text); err != nil {
			s.problems[name] = err
		} else {
			s.parsed[scriptFile(name)] = p
		}
	}
	s.console = []scriptLog{
		{at: snapshotTime, script: "Debug headers", rule: "Debug headers", phase: "response", kind: "log", text: "200 48 ms"},
		{at: snapshotTime.Add(2 * time.Second), script: "Debug headers", rule: "Debug headers", phase: "response", kind: "log", text: "503 112 ms"},
		{at: snapshotTime.Add(3 * time.Second), script: "Debug headers", rule: "Debug headers", phase: "request", kind: "error", text: "TypeError: Cannot read property 'id' of undefined at onRequest (Debug headers.js:5:58(9))"},
	}
}

func snapshotActiveTools(a *app) {
	// State only: never start a listener or create user settings/CA files.
	a.srv = &capture.Server{}
	a.breakOn, a.throttle, a.upstream = true, presetNamed("3G"), "http://127.0.0.1:8081"
	a.srv.SetBreak(true)
	a.srv.SetThrottle(a.throttle)
	a.srv.SetNoCaching(true)
	a.upstreamCfg = upstream.Settings{Default: a.upstream}
	a.upstreamUI.loaded = false
	_ = a.srv.SetUpstreamConfig(a.upstreamCfg, nil)
	a.rules = []capture.Rule{{Type: capture.RuleBlock, Match: "/offline", Scenario: "Offline", ScenarioActive: true}}
	_ = a.srv.SetRules(a.rules)
}

func snapshotTiming(a *app) {
	a.inspect.tab[1] = resViewTiming
	a.workbench.focused = true
	a.flows[0].millis, a.flows[0].wait, a.flows[0].download = 300, 250, 50
	a.flows[0].timing = &capture.Timing{TotalNS: 300_000_000, Phases: []capture.TimingPhase{
		{Name: "Proxy", DurationNS: 8_000_000, Detail: "Client upload and proxy rules"},
		{Name: "Connection", StartNS: 8_000_000, DurationNS: 62_000_000, Detail: "Acquisition includes DNS, TCP and TLS"},
		{Name: "DNS", StartNS: 8_000_000, DurationNS: 12_000_000, Detail: "api.example.com"},
		{Name: "TCP", StartNS: 20_000_000, DurationNS: 16_000_000, Detail: "tcp 203.0.113.7:443"},
		{Name: "TLS", StartNS: 36_000_000, DurationNS: 34_000_000},
		{Name: "Send", StartNS: 70_000_000, DurationNS: 6_000_000},
		{Name: "Wait", StartNS: 76_000_000, DurationNS: 174_000_000},
		{Name: "Receive", StartNS: 250_000_000, DurationNS: 50_000_000},
	}}
}

func snapshotGraphQL(a *app) {
	a.hiddenColumns = []string{"host", "remote", "client", "duration", "size", "captured"}
	a.workbench.sidebarHidden = true
	a.flows[0].method, a.flows[0].url, a.flows[0].path = "POST", "https://api.example.com/graphql", "/graphql"
	a.flows[0].reqBody = `{"query":"query Other { viewer { id } } query Search { items { id name } }","operationName":"Search"}`
	a.flows[0].reqHeader.Set("Content-Type", "application/json")
	a.flows[1].method, a.flows[1].url, a.flows[1].path = "POST", "https://api.example.com/graphql", "/graphql"
	a.flows[1].reqHeader = http.Header{"Content-Type": {"application/json"}}
	a.flows[1].reqBody = `{"query":"mutation Save { saveItem { id } }"}`
	invalid := a.flows[1]
	invalid.id, invalid.reqBody = 3, `{"query":"query A { a } query B { b }"}`
	a.flows = append(a.flows, invalid)
	a.setCustomColumns([]customColumn{graphqlColumn})
}

func snapshotJSONColumns(a *app) {
	a.hiddenColumns = []string{"host", "remote", "client", "duration", "size", "captured"}
	a.workbench.sidebarHidden = true
	a.flows[0].resBody = `{"data":{"user":{"id":9007199254740993}}}`
	a.flows[1].resBody = `{"data":{"user":{"id":37}}}`
	a.flows[0].reqBody, a.flows[1].reqBody = `{"tenant":"north"}`, `{"tenant":"south"}`
	a.setCustomColumns([]customColumn{{Source: sourceRequestJSON, Name: "/tenant"}, {Source: sourceResponseJSON, Name: "/data/user/id"}})
}

func snapshotStructured(a *app) {
	// The structured readers belong to the read-only readers: a capture the
	// editor can take shows its bytes in the editor instead.
	a.flows[0].reqTrailer = http.Header{"X-Done": {"1"}}
	a.inspect.tab = [2]int{composeTabBody, resViewBody}
	a.flows[0].reqHeader.Set("Content-Type", "application/x-www-form-urlencoded")
	a.flows[0].reqBody = "tag=first&tag=a+b&plus=%2B&flag"
	a.flows[0].respHeader.Set("Content-Type", "multipart/form-data; boundary=fixture")
	a.flows[0].resBody = strings.Join([]string{
		"--fixture", `Content-Disposition: form-data; name="tag"`, "", "first",
		"--fixture", `Content-Disposition: form-data; name="tag"`, "", "second",
		"--fixture", `Content-Disposition: form-data; name="upload"; filename="sample.bin"`, "Content-Type: application/octet-stream", "", "\x00\xff\x01", "--fixture--", "",
	}, "\r\n")
}

func snapshotApp() *app {
	a := workspaceApp()
	a.envs = []environment{{Name: "Local", Vars: map[string]string{"baseUrl": "https://api.example.com"}}, {Name: "Staging", Vars: map[string]string{"baseUrl": "https://staging.example.com"}}}
	a.activeEnv = "Local"
	a.flows[0].at, a.flows[1].at = snapshotTime, snapshotTime.Add(time.Second)
	a.flows[0].millis, a.flows[0].bytes = 47, 83
	a.flows[0].wait, a.flows[0].download = 32, 15
	a.flows[1].millis, a.flows[1].bytes = 132, 41
	a.flows[0].reqBody = `{"name":"Demo project"}`
	a.flows[0].reqHeader.Set("Content-Type", "application/json")
	a.flows[0].resBody = `{"projects":[{"id":73,"name":"Demo project","active":true}],"total":1}`
	a.flows[1].respHeader = http.Header{"Content-Type": {"application/json"}}
	a.flows[1].resBody = `{"error":"Unauthorized","code":"AUTH_401"}`
	a.pickedID = 1
	a.chosen.Add(1)
	a.recount() // the flows changed in place
	openResponseBody(a)
	return a
}

// snapshotSidebar fills the sidebar's two regions: hosts above, more than the
// Sources list shows at once, and a tree of saved requests below that is
// longer than its region.
func snapshotSidebar(a *app, hosts, collections, each int) {
	base := a.flows[0]
	a.flows = nil
	for i := range hosts {
		f := base
		f.id, f.host = i+1, fmt.Sprintf("service-%02d.example.com", i+1)
		f.path, f.url = "/v1/items", "https://"+f.host+"/v1/items"
		f.at = snapshotTime.Add(time.Duration(i) * time.Second)
		a.flows = append(a.flows, f)
	}
	a.chosen.Clear()
	a.picked, a.pickedID = 0, 1
	a.recount()
	a.applyFilter()
	a.requests = nil
	for c := range collections {
		for r := range each {
			a.requests = append(a.requests, savedRequest{
				Name:       fmt.Sprintf("List items %d", r+1),
				Collection: fmt.Sprintf("Workspace/Service %d", c+1),
				Method:     "GET",
				URL:        fmt.Sprintf("https://service-%02d.example.com/v1/items?page=%d", c*each+r+1, r+1),
			})
		}
	}
}

func snapshotActivity(a *app) {
	base := a.flows[0]
	a.flows = nil
	for bucket := range 60 {
		n := 1 + bucket*7%6
		if bucket >= 22 && bucket < 29 {
			n += 8
		}
		for j := range n {
			f := base
			f.id, f.debugKey = len(a.flows)+1, ""
			f.at = snapshotTime.Add(-5*time.Minute + time.Duration(bucket)*5*time.Second + time.Duration(j)*time.Millisecond)
			f.path = fmt.Sprintf("/v1/projects/%d", f.id)
			f.url = "https://" + f.host + f.path
			f.status = 200
			switch {
			case bucket >= 22 && bucket < 29 && j >= n-3:
				f.status, f.millis = 500, 1242
			case bucket%9 == 0 && j == 0:
				f.status = 404
			case bucket%7 == 0 && j == 1:
				f.status = 302
			}
			a.flows = append(a.flows, f)
		}
	}
	a.chosen.Clear()
	a.picked, a.pickedID = 0, 1
	a.recount()
	a.applyFilter()
}

func snapshotRuns(a *app) {
	a.page = pageRuns
	for i, body := range []string{`{"id":73,"active":false}`, `{"id":73,"active":true}`} {
		draft := savedRequest{Name: "Create project", Method: "POST", URL: "https://api.example.com/projects", Body: `{"name":"Demo project"}`}
		r := snapshotExperiment(i+1, draft, "Local", request.Execution{
			Response:  &capture.Flow{Method: "POST", URL: draft.URL, Status: 201, Millis: 47, Bytes: len(body), ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: body},
			Tests:     []request.TestResult{{Name: "Created", Pass: true}},
			Console:   []request.ConsoleMessage{{Phase: "post-response", Kind: "log", Text: "Created project 73"}},
			Variables: []request.ResolvedVariable{{Name: "baseUrl", Value: "https://api.example.com", Source: "environment"}},
		})
		r.At = snapshotTime.Add(time.Duration(i) * time.Minute)
		if err := a.experiments.log.retain(r, experimentLimits{}); err != nil {
			panic(err)
		}
	}
	a.experiments.log.Baseline = 1
	a.experiments.pick(2)
}

// snapshotHistory opens a saved request with two runs sent from it.
func snapshotHistory(a *app) {
	a.requests[0].ID = "list"
	for i, status := range []int{200, 401} {
		body := `{"projects":[{"id":73}],"total":1}`
		if status == 401 {
			body = `{"error":"Unauthorized"}`
		}
		r := snapshotExperiment(i+1, a.requests[0], "Local", request.Execution{
			Response: &capture.Flow{Method: "GET", URL: a.requests[0].URL, Status: status, Millis: 40 + 7*i, Bytes: len(body), ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: body},
		})
		r.At = snapshotTime.Add(time.Duration(i) * time.Minute)
		if err := a.experiments.log.retain(r, experimentLimits{}); err != nil {
			panic(err)
		}
	}
	a.openSaved(a.requests[0].key())
}

func snapshotRunner(a *app) {
	snapshotRuns(a)
	a.page = pageRequest
	a.runner = collectionRunner{open: true, collection: "Workspace", iterations: "2", completed: 2, failures: 1, status: "Finished"}
	a.runner.load(a.requests)
	a.runner.rows = []runnerRow{
		{name: "Create project", iteration: 1, summary: "201 · 43 B · 47 ms · 1/1 test", recordID: 1, tests: []request.TestResult{{Name: "Created", Pass: true}}},
		{name: "Check project", iteration: 2, summary: "503 · 41 B · 132 ms · 0/1 test", failed: true, recordID: 2, tests: []request.TestResult{{Name: "Available", Error: "expected 200, received 503"}}},
	}
}

// snapshotRunHistory shows a finished run chosen from two in the session.
func snapshotRunHistory(a *app) {
	snapshotRunner(a)
	r := &a.runner
	r.history = []pastRun{
		{label: "14:02:11 · / · Finished · 1 completed · 0 failed", report: runner.Report{Completed: 1}},
		{label: "13:58:40 · Workspace · Finished · 2 completed · 1 failed", rows: r.rows, report: runner.Report{Completed: 2, Failed: 1}},
	}
	r.showRun(1)
}

func snapshotSources(a *app) {
	for i, name := range []string{"before.json", "after.json"} {
		file := sessionFrom(a.flows[i:i+1], nil)
		file.Title, file.Created = name, snapshotTime
		a.keepSession(file)
	}
	a.sessions.current().side, a.sessions.current().tab = 1, 1
}

func snapshotExport(a *app) {
	snapshotSources(a)
	data, _ := json.Marshal(a.sessions.current().data)
	a.reviewExport("Export session", "vscroxy-session.json", data, nil)
}

func snapshotAPI(a *app) {
	a.page = pageAPI
	a.addAPI(apiSpec{ID: "snapshot-api", Source: openAPIFixture, Notes: []string{"Review authentication and response schemas before publishing."}}, true)
}

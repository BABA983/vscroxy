package gallery

// screensGroup is the app's own screens, built by internal/app from fake data
// and drawn by the app's real view. The gallery runs no proxy, so the title
// bar's pill reads Proxy stopped on the capture screens, as it does in the app
// when capture is off; the traffic in the table is the fixture's.
func (g *Gallery) screensGroup() *Group {
	type screen struct {
		id, title, note string
		width, height   int
	}
	// states names the sample the export points at for a plate whose point is
	// a hover card or an open inline editor. Most screens need none, so they
	// stay their short positional literal.
	type screenState struct {
		hover, click string
		tip          bool
	}
	states := map[string]screenState{
		"editor-http-status":         {hover: "200 OK", tip: true},
		"editor-http-status-time":    {hover: "Response time 1.77 s", tip: true},
		"editor-http-status-size":    {hover: "Response size 729.85 KB", tip: true},
		"editor-http-status-network": {hover: "Network HTTP/1.1", tip: true},
		"editor-http-rename-narrow":  {click: "Rename request"},
		"editor-collections":         {hover: "Collection: Workspace/API"},
	}
	screens := []screen{
		{"capture-empty", "Capture · empty", "No traffic yet: the empty state, the sidebar and the stopped pill", 1280, 800},
		{"capture-traffic", "Capture · traffic", "Six requests with one chosen; the inspector shows its response", 1280, 800},
		{"capture-error", "Capture · error", "A 500 chosen: the status ink, the response body and the error color", 1280, 800},
		{"capture-empty-body", "Capture · empty body", "A 200 with no bytes: the body area says so, with no format row", 1280, 800},
		{"capture-failed-status", "Capture · failed status", "A failed exchange in a narrow inspector: the status truncates in its fixed slot and every tab stays", 960, 800},
		{"capture-tunnel", "Capture · tunnel", "A CONNECT row chosen: the lock, no path, and the decrypt action", 1280, 800},
		{"capture-activity", "Capture · brushed", "The activity strip brushed over the busy half minute", 1280, 800},
		{id: "capture-timing", title: "Capture · timing tab", note: "The Timing tab's waterfall: six phases on the capture's own axis", width: 1280, height: 800},
		{"editor-http-empty", "Request editor · HTTP", "A new HTTP request with no response yet", 1280, 800},
		{"editor-collections", "Request editor · collections", "The Collections sidebar with a folder row hovered: its new-request + and ⋯ at the row's end", 1280, 800},
		{"editor-http-narrow", "Request editor · narrow tabs", "A 760-wide editor: the request tab row collapses into one checked menu", 760, 800},
		{"editor-http-empty-body", "Request editor · empty body", "A 200 with no bytes in the editor: the same explanation, no empty line 1", 1280, 800},
		{"editor-http-response", "Request editor · response", "A captured request edited in place, sent, with a 201 and two checks", 1280, 800},
		{"editor-http-tls-error", "Request editor · TLS error", "A send stopped by an untrusted certificate: the plain explanation, allow action and Console", 1280, 800},
		{"editor-http-tls-error-narrow", "Request editor · TLS error (narrow)", "The same failed send at 960, where the actions still wrap without crowding the panes", 960, 800},
		{"editor-http-checks", "Request editor · checks passed", "A 200 whose three checks pass: Checks is a response tab with a success count", 1280, 800},
		{"editor-http-checks-failed", "Request editor · checks failed", "The same response at 960 with one failed check and the danger count on its tab", 960, 800},
		{"editor-http-cookies", "Request editor · cookies", "A response's three Set-Cookie lines as Postman's table, values masked as dots", 1280, 800},
		{"editor-http-cookies-revealed", "Request editor · cookies revealed", "The same table after Reveal cookie values", 1280, 800},
		{"capture-request-cookies", "Capture · request cookies", "A captured request's Cookie header as the request pane's table, values masked", 1280, 800},
		{"dialog-cookies", "Cookies · manager", "The request jar by domain: cookie chips, the domain filter and Clear all cookies", 1280, 800},
		{"dialog-cookies-edit", "Cookies · editor", "A chip open in the Set-Cookie editor, with Save, Cancel and Delete", 1280, 800},
		{"dialog-cookies-clear", "Cookies · clear all", "The confirmation before every cookie in the request jar is deleted", 1280, 800},
		{"dialog-cookies-empty", "Cookies · empty", "An empty jar with the domain field ready for a new domain", 1280, 800},
		{"dialog-cookies-undo", "Cookies · domain deleted", "A domain's cookies deleted, with its inline Undo row above the cards", 1280, 800},
		{id: "editor-http-status", title: "Request editor · status", note: "Postman's status row with the status card open: 200 OK, its time, size and network", width: 1280, height: 800},
		{id: "editor-http-status-time", title: "Request editor · timing", note: "The status row's time card: DNS, TCP and TLS handshakes, upload, waiting and download", width: 1280, height: 800},
		{id: "editor-http-status-size", title: "Request editor · size", note: "The status row's size card: response and request headers, body and uncompressed", width: 1280, height: 800},
		{id: "editor-http-status-network", title: "Request editor · network", note: "The network card with TLS, certificate and the untrusted-certificate warning", width: 1280, height: 800},
		{id: "editor-http-status-narrow", title: "Request editor · status (narrow)", note: "The same status row at 960: the network item yields while status, time and size stay", width: 960, height: 800},
		{id: "editor-http-timing", title: "Request editor · timing tab", note: "The Timing tab's waterfall: the six phases on the exchange's own axis", width: 1280, height: 800},
		{"editor-http-headers", "Request editor · headers", "The response Headers tab: Postman's two columns, one row per value and one-line cells", 1280, 800},
		{"editor-http-auto-headers", "Request editor · auto headers", "The request Headers tab with the sender's six headers behind a 6 hidden chip", 1280, 800},
		{"editor-http-auto-headers-open", "Request editor · auto headers open", "The six generated headers above the user's row, each with where its value comes from", 1280, 800},
		{"editor-http-info", "Request editor · info", "The right sidebar's Details: padded rows and the request ID in a copyable field", 1280, 800},
		{id: "editor-http-rename-narrow", title: "Request editor · rename (narrow)", note: "A 960-wide window with the right sidebar wide: the inline rename keeps Save and ⋯", width: 960, height: 800},
		{"editor-mqtt", "Request editor · MQTT", "An MQTT 5 session with subscriptions and a retained reading", 1280, 800},
		{"editor-mqtt-connected", "Request editor · MQTT connected", "A connected MQTT session with Publish as the primary action", 1280, 800},
		{"editor-mqtt-payload", "Request editor · MQTT payload", "A retained MQTT message: the cap above the payload, not inside it", 1280, 800},
		{"editor-mqtt-narrow", "Request editor · MQTT (narrow)", "The subscription form at 1024: a row with no room wraps onto a second line", 1024, 700},
		{"editor-grpc", "Request editor · gRPC", "A finished gRPC call with two responses and its trailers", 1280, 800},
		{"editor-websocket", "Request editor · WebSocket", "The WebSocket session over the capture screen, a message chosen", 1280, 800},
		{"settings-general", "Settings · General", "The Settings window's General page", 760, 560},
		{"settings-proxy", "Settings · Proxy", "The Proxy page, with the system proxy switch", 760, 560},
		{"settings-https", "Settings · HTTPS", "The HTTPS page and its certificate checks", 760, 560},
		{"settings-appearance", "Settings · Appearance", "The Appearance page: system, light or dark", 760, 560},
		{"settings-capture", "Settings · Capture", "The Capture page: what the proxy keeps", 760, 560},
		{"settings-devices", "Settings · Devices", "The Devices page: LAN devices and the gateway", 760, 560},
		{"settings-certificates", "Settings · Certificates", "The Certificates page: signing CA, client certificates and roots", 760, 900},
		{"command-palette", "Command palette", "The palette open over the capture screen, no query yet", 1280, 800},
		{"keyboard-shortcuts", "Keyboard Shortcuts", "The shortcut reference, grouped by the part of the app each command acts on", 1280, 800},
		{"sidebar-collapsed", "Sidebar collapsed", "The capture screen with the sidebar hidden: the content takes the window", 1280, 800},

		{"tools-rules", "Tools · Rules", "The Rules page: matching conditions, actions and the test box", 1280, 800},
		{"tools-hosts", "Tools · Host profiles", "Host profiles in priority order beside the chosen hosts file", 1280, 800},
		{"tools-scripts", "Tools · Scripts", "A rule script open with its hooks, console and parse problem", 1280, 800},
		{"tools-mocks", "Tools · Mocks", "The Mocks page: Map Local rules and the files they answer from", 1280, 800},
		{"tools-scenarios", "Tools · Scenarios", "Scenarios with their rule counts and the active one switched on", 1280, 800},
		{"client-setup", "Client setup", "One-click client setup for a local terminal, capture stopped", 1280, 800},
		{"diagnostics", "Diagnostics · listener stopped", "A stale system proxy points at a stopped listener; certificate and decryption pass, traffic waits", 1280, 800},
		{"diagnostics-pass", "Diagnostics · all pass", "The same checks with a healthy listener and live traffic", 1280, 800},
		{"https-rules", "HTTPS decryption", "The decryption list and its per-app rules", 1280, 800},
		{"api-endpoints", "API · endpoints", "An OpenAPI contract with its endpoint list, parameters, body and responses", 1280, 1000},
		{"runs-records", "Runs · records", "The retained run records with a baseline and one result open", 1280, 800},
		{"runs-running", "Runs · running", "The collection runner mid-run: one result in, Cancel available", 1280, 800},
		{"runs-results", "Runs · results", "The collection runner finished with one failed check", 1280, 800},
		{"sessions", "Sessions", "Two saved sessions; the newer one selected with its payload read-only", 1280, 800},
		{"collection-wizard", "Collection wizard", "The capture-to-collection wizard on its Endpoints step", 1280, 800},
		{"postman-import", "Postman import", "The import review after a Postman collection with unsupported fields", 1280, 800},
		{"variables-environment", "Variables · environment", "The environment editor with initial, current and credential rows", 1280, 800},
		{"certificates-editor", "Certificates · editor", "The certificate editor with a saved passphrase, extra roots and unsaved edits", 760, 560},
		{"protobuf-inspector", "Protobuf inspector", "A gRPC response decoded with a loaded schema, two messages", 1280, 800},
		{"sse-session", "SSE session", "A live event stream with a price event selected", 1280, 800},
		{"analysis-board", "Investigation board", "Two captured requests compared on the summary board", 1280, 800},
		{"setup-guide", "Setup guide", "The first-launch checklist with trust and decryption already done", 1280, 800},
		{"mcp-catalog", "MCP catalog", "A connected MCP server: the tools catalog beside the tool call", 1280, 800},
		{"editor-socketio", "Request editor · Socket.IO", "A Socket.IO session with namespace events and a chosen message", 1280, 800},
		{"tabs-few", "Tabs · few", "LIVE fixed, a dirty request, a saved session and an italic preview tab", 1280, 800},
		{"tabs-wide", "Tabs · wide", "The same tabs in a wide window: the saved request's runs column beside its response", 1600, 900},
		{"tabs-overflow", "Tabs · overflow", "Fifteen open tabs: the strip scrolls and the right-hand count opens the MRU list", 1280, 800},
	}
	entries := make([]*Entry, 0, len(screens))
	for _, s := range screens {
		state := states[s.id]
		entries = append(entries, &Entry{ID: s.id, Title: s.title, Note: s.note, Width: s.width, Height: s.height,
			Hover: state.hover, Click: state.click, Tip: state.tip})
	}
	return &Group{ID: "screens", Title: "Screens", Entries: entries}
}

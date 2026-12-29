# Changelog

## 0.1.0 (draft)

The first public release. Everything below is in this version; the items under
**Preview** are first-version clients whose interfaces and limits may change.

### Capture

- HTTP/1.1 and HTTP/2 capture over an explicit proxy, with per-host and per-app
  HTTPS decryption, an ignore list, an allow list, and blocking.
- SOCKS5 and reverse proxy entries; upstream proxies with host rules, a bypass
  list and PAC scripts.
- Rules: forward, change content, local files, block, delay, breakpoints and
  scripts, in one list grouped by scenario. The active scenario goes first.
- Breakpoints for requests and responses, with templates.
- Network conditions (presets, custom presets, per-rule scope).
- Host profiles, including subscriptions, and remote-IP attribution.
- Sessions saved to disk; HAR, Charles and Proxyman session import; `.http`
  import and export.
- Focus on an app, host, path, endpoint or GraphQL operation. Press Escape
  to step back, or open the selection in its own view. Each view can group
  traffic and show a network waterfall. Recorded actions link to a current
  rule only when the match is unambiguous.
- Right-click a header, URL parameter, status code, response time, JSON value
  or text body to change it in later traffic; the request list marks what rules changed. Forward a
  captured request, a folder or a whole host to a local server while the client
  keeps the site's address. Save such changes as a scenario and switch it in the
  status bar. A local folder also serves a single-page app's routes. Filter a header or
  JSON scalar by its exact value or add it as a column. Compare repeated requests and inspect
  possible retries, polling intervals and cache revalidation.
- Protocol insights for rate limits, authentication challenges, GraphQL
  errors, connection reuse, ranges, preconditions and browser policies.
  Inspect WebSocket control frames, SSE activity and gRPC status and sizes.
- Learn from real traffic: a one-line hint above a response opens the topic it
  shows, each topic says why it matters and links a lesson to try, and TLS,
  QUIC and missing traffic are explained from the connection itself. The
  command palette looks up terms such as `SNI` and `ETag`.

### Requests and collections

- A request editor with params, headers, every body kind, auth, cookies,
  variables, scripts, checks, examples and code generation.
- Preview resolved inputs without running scripts or sending a request.
  Inspect variable sources and inherited auth, compare previous runs and
  turn response fields into checks, local variables or references.
- Requests, sessions, contracts and runs open in tabs beside a fixed Live tab,
  with preview tabs, unsaved marks and Reopen Closed Tab. Saved requests and
  contracts reopen in their tabs after a restart.
- Collections as a directory of files, in `~/.vscroxy/collections` or in a
  project folder's `.vscroxy/collections`, with a Git panel.
- Environments with shared Initial values and local Current values; a sealed
  vault.
- A Runner with data files, iterations, history and JSON, JUnit and HTML
  reports.
- Postman v2.0/2.1 and v3, OpenAPI, Insomnia, Bruno, Hoppscotch, Swagger 2,
  cURL and `.http` import.
- The Playground: a collection of about a hundred requests, in English or
  Chinese, served by a local server the app runs. It covers every method, body
  and auth type, cookies, response formats, a REST resource, scripts, GraphQL,
  WebSocket, SSE, Socket.IO, gRPC, MQTT and MCP, works offline, and its tests
  pass in a collection run. Its **Learn** folder teaches caching, CORS, cookies,
  redirects, compression and TLS in seven short lessons. A first launch adds it;
  **Open the Playground** brings it back.

### Automation

- `vscroxy-cli`: run, load and mock collections; control a running desktop.
- `vscroxy-mcp`: an MCP stdio server over the desktop's local control endpoint.
- A local control endpoint, off by default.

### Preview

The editors and saved formats for these protocol clients may change in a
later release:

- **gRPC** (the Runner and `vscroxy-cli run` execute both unary and streaming
  calls; you can save unary responses as examples)
- **SSE**
- **Socket.IO**
- **MQTT**
- **MCP** (the interactive MCP client)

### Data, privacy and diagnostics

- Settings, collections, sessions and other saved app state have versioned
  formats. The app refuses to overwrite a newer format. For files with backups
  enabled, it keeps up to 10 copies per file in a `backups/` directory.
- No accounts, telemetry or analytics. By default, the app checks GitHub for
  updates once per launch. You can turn this off. If you configure a PAC URL
  or subscribe to a hosts profile, the app also fetches those files
  automatically. See [PRIVACY.md](PRIVACY.md).
- **Settings → General → About** shows the version, commit, license and
  third-party notices; the packages ship `LICENSE` and
  `THIRD_PARTY_NOTICES.md`.
- **Diagnostics → Export diagnostics…** saves a zip with the version, platform,
  settings safe to share, recent logs and connection checks, without request
  contents or secrets.
- `vscroxy --version`, `vscroxy-cli --version` and `vscroxy-mcp --version` print
  the version and commit; the startup log records both.

### Known limits

- The packages are unsigned. See [README.md](README.md) for opening them past
  Gatekeeper and SmartScreen.
- Breakpoint bodies over 4 MiB, and WebSocket messages over 1 MiB, are
  read-only at a breakpoint.
- A WebSocket stream keeps its newest 200 messages in memory and at most 2000
  in all; older payloads spill to disk.
- Network conditions are not real packet loss.

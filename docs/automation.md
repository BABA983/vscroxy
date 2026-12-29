# Headless collection runs

Build `go build -o bin/vscroxy-cli ./cmd/vscroxy-cli`. This executable has no
MyGo, window, GTK or display dependency. It uses the desktop Runner's execution
engine, request encoding, scripts, checks, auth and Cookie handling.

```sh copy Copy Collection Run
bin/vscroxy-cli run --folder Shop --env ./env.json --environment Local \
  --data ./cases.csv --report-json ./reports/run.json \
  --report-junit ./reports/run.xml ./collections
```

Flags precede the single input. The input is a native **collections root**
(not a selected collection subdirectory), a Postman v2.0/v2.1 collection file,
or a Postman Collection v3 directory (YAML files with `.resources/definition.yaml`
and `*.request.yaml`; the same reader as the desktop importer, bounded and
confined to the directory). `--folder Shop/Orders` (short: `-i Shop/Orders`,
for Newman-style item selection) includes descendants and keeps ancestor
auth/scripts and variables. Like the desktop Runner, requests are grouped by
collection path, with saved order within each folder. This is not Postman's
interleaved request/folder ordering. Postman import warnings are printed, not
silently discarded.

## Variables and execution

- `--env` explicitly reads a native env.json (shared values plus Current
  overrides) or a Postman environment/globals file. `--environment` selects a
  native environment; otherwise its `active` name is used. The CLI does not
  automatically load desktop variables, Vault entries or cached OAuth tokens.
- `run`, `load` and `ab` **do read certificate settings** from the data folder
  (`VSCROXY_HOME`, default `~/.vscroxy`), including sealed passphrases. A
  matching server can receive a configured client certificate. To isolate CI,
  put `--user-data-dir` before the command, for example
  `bin/vscroxy-cli --user-data-dir ./empty-profile run ./collections`, using
  an empty folder. This does not disable system root trust.
- `run --addons DIR` loads local script modules from the specified directory.
  See [Addons](guide.md#addons) for names, subfolders and imports.
- Repeated `--var KEY=VALUE` overrides environment values. For secrets prefer
  an explicitly selected private environment file: arguments can appear in shell
  history and process listings.
- CSV/JSON `--data` uses the same parser and `pm.iterationData` as the desktop.
  The default iteration count is the data row count, or 1 without data;
  `--iterations 1..1000` overrides it, repeating the last row when necessary.
- Environment, local, global and collection writes carry through the run, but
  are **never written back to input files**. A script-set value keeps its
  JavaScript type for `get`/`toObject` during the run; expansion and exports use
  its string form. Cookies and acquired OAuth tokens live only for that process.
  Interactive desktop login and Vault writes are not supported; supply CI
  credentials in environment variables/files instead.
- Binary paths remain authored paths, relative to the process working directory.
  GraphQL and other bodies use the same encoding and validation as Send.
- `pm.execution.runRequest` in `run` reaches any request in the collection,
  including ones outside `--folder`. `load` has no request lookup, so those calls
  fail with “not available in this run”.
- Native Checks include whole-response snapshots. `vscroxy-cli run` compares the
  body structurally and honors the snapshot's learned varying fields (ignored or
  checked by type), exactly as the desktop Runner does.
- `--bail` stops at the first failed attempt; otherwise the run continues.
  `setNextRequest(null)` deliberately stops the entire run, as on the desktop.
  An unknown next request is incomplete, not a green result.
- `--request-timeout` defaults to 30s, `--timeout` to 5m for the whole execution,
  and `--max-steps` to 10000 attempts including jumps. Both timeouts must be
  positive; max steps is 1..100000. These bounds prevent endless polling scripts.
- `--delay-request` (default 0) waits before every attempt after the first,
  including the first attempt of a later iteration, to pace a run against a
  rate-limited server. The wait ends early when the run is cancelled.
- `--contract api.yaml` checks every sent request and response against one
  local OpenAPI 3.0/3.1 document, resolving its local `$ref` files only. Routes
  match by method and path under a server's base path, ignoring the contract
  server's scheme and host, so a local or staging `--var base=...` can run
  against a production spec. The gate uses kin-openapi's request and response
  filters: an endpoint the contract does not serve, an undocumented status, or
  a parameter, body or schema mismatch makes the run exit 1. Findings are printed after the run, and the
  JSON report's `contract` object carries `checked`, `matched`, `failed` and the
  drifted endpoint templates, never raw traffic.
- `--export-environment`, `--export-globals` and `--export-cookie-jar` write the
  state the run ended with, after reports. The environment and globals are
  Postman environment files, so `--env` reads them back; the cookie jar is the
  browser/Postman cookie JSON (`cookies` array with `domain`, `path`,
  `expirationDate` for persistent cookies, and `session`). Script writes,
  `--var` overrides and response `Set-Cookie` values are included. Exports are
  private atomic writes. Treat them as credentials.

Each run starts an isolated loopback proxy with an ephemeral CA directory.
It does not change the system proxy, trust store, desktop rules or settings.
HTTPS uses an ordinary CONNECT tunnel, with certificate verification by the
request client; it does not enable HTTPS interception. Temporary runtime and
captured spill files are discarded on exit.

## Results and CI

Exit codes: **0** success, **1** failed HTTP/check/script/transport attempt,
**2** invalid input, incomplete workflow/budget, or report/output error,
**124** whole-run timeout, **130** cancellation (Ctrl+C). Expected error statuses
set in native Checks retain their desktop semantics. A Postman `pm.test` alone
does not override the Runner's default HTTP-error policy.

JSON version 1 reports each request attempt and assertion result. JUnit has one
testcase per request attempt, with assertion results in `system-out`. The
`--report-html` page is self-contained (no scripts, fonts or stylesheets are
fetched) and shows the same attempts with their assertion tallies. A cancelled
or otherwise incomplete run adds an error testcase even if no request started.
Reports cover execution failures and cancellation. If a request fails during
setup, check the CLI diagnostic for the reason. Errors that prevent the run
from starting, such as an unreadable input file, produce no report.

**Keep reports and exports in a separate output directory.** Use a different
filename for each output. `run` checks for overlap with the collection,
environment, iteration data and main contract file. Do not rely on that check
for other inputs such as addons, mock collections or referenced schemas, or
for `ab` and `load`. An atomic write can still replace an existing file.

By default, stdout/reports omit URLs, headers, bodies, variables and Console.
Even assertion names/errors are replaced with ordinal names, because scripts can
put secrets in them. Authored request names, IDs and collection labels remain.
`--include-details` opts in to assertion names/errors and execution error text
**which may contain credentials or response content**. Never publish detailed
reports without review. Only run trusted collections: scripts can make network
requests and Binary/Multipart bodies can read local files.

The repository CI runs `docs/examples/ci/collection.json` against a local static
fixture and uploads its JSON/JUnit reports. To use your own API, replace that
fixture server with your test service and pass its URL as `base_url`.

## A/B replay

`vscroxy-cli ab` replays one collection against two environments and reports
structural differences per endpoint:

```sh copy Copy A/B Replay
bin/vscroxy-cli ab --a ./staging.json --b ./production.json \
  --report-json ./reports/ab.json --report-junit ./reports/ab.xml ./collections
```

Supply `--report-json`, `--report-junit` or both. For native environment
files, `--environment-a` and `--environment-b` select the environments.
Both sides run the same requests with their own environment, Cookie jar and
token state. The comparison covers status, content type and JSON shape (keys and
types; array lengths and text bodies are compared too), not scalar values that
legitimately differ. Exit 0 means the same shape, 1 means at least one endpoint
differs, 2 is a setup or output error. Reports name each endpoint and its
differences and never include response bodies. A saved session JSON can replace
the collection; `--base-a` and `--base-b` rewrite each HTTP flow's origin for the
two sides, so captured traffic can be replayed against two hosts. Non-HTTP
session flows are skipped. Session replay is safe by default: only GET, HEAD
and OPTIONS run; POST, PUT, PATCH and DELETE are listed as skipped with their
method and path, and `--include-unsafe` opts in with a warning. Captured
`Authorization`, `Proxy-Authorization`, `Cookie`, `X-Api-Key`, `X-Auth-Token`
and `X-Amz-Security-Token` headers are stripped because they belong to the
captured host; `--keep-credentials` opts in. `--header-a` and `--header-b`
(repeatable `Name: Value`) add per-side headers, and each side keeps its own
Cookie jar.

## Reproduction bundles

**Repro bundle…** in a saved session writes one local JSON file with the
session's redacted flows, notes, colors, timing and an embedded Postman
collection. `vscroxy-cli run ./vscroxy-repro.json` executes that collection like
any other input; `--folder` and the usual run flags apply. Credential headers
(`Authorization`, `Cookie`, API keys and similar), URL query values and JSON or
form fields whose names look like credentials are replaced with `••••`. Replace
those placeholders before running the collection against a real service; the
bundle is not encrypted. The collection contains the session's HTTP(S) flows;
stream flows remain in the redacted evidence list.

## Long-lived protocols

`run` executes WebSocket, Socket.IO and gRPC documents, not only HTTP(S):

- A `ws`/`wss` request sends its saved message list with the request's reply
  window. Checks and post-response scripts see a synthetic **101** response:
  the body is a JSON array of reply strings, `X-Vscroxy-Sent` and
  `X-Vscroxy-Received` are headers, and `pm.response.json()` returns the array.
- A Socket.IO request replays its saved emit list (the composer event when the
  list is empty), waits for requested ACKs and a final reply window (`WaitMS`,
  default 1 s, at most 30 s), then exposes received events as a JSON array of
  `{"event","args","ack","acknowledgement"}` objects on the same synthetic 101
  response. Token bindings are refused; scripts and Checks run.
- A gRPC document sends one message (unary or server-streaming) or its saved
  client-streaming/bidirectional list (the editor message if empty), then
  half-closes and reads up to 1,000 responses. A longer stream fails the call.
  One response is the body; several become a JSON array. `Grpc-Status`,
  `Grpc-Message`, `Grpc-Trailer-*`, `Grpc-Sent` and `Grpc-Received` are response
  headers, and the document's deadline bounds the stream.

`load` remains HTTP(S)-only. Long-lived steps are rejected rather than run as a
closed workload.

## Built-in collection load runs

The desktop Collection Runner's **Load test…** opens a separate fixed-concurrency
load panel. Choose a saved collection/environment, 1–64 users and 1s–10m duration;
optionally stop on first failure. It uses saved library order, not unsaved editor
or Runner reorder/enable drafts. The native panel uses 30s per execution and a
100,000-primary-attempt budget. Closing the panel leaves work active; reopen it
to Stop. Quit cancels and joins the worker. Results are volatile aggregates, not
individual entries in **Runs**. Ordinary native/remote collection runs
and loads are mutually exclusive.

The headless equivalent uses the same Runner execution lifecycle:

```sh copy Copy Collection Load
bin/vscroxy-cli load --folder Shop --env ./env.json --environment Local \
  --users 4 --duration 30s --profile ramp --ramp 10 \
  --data ./users/alice.csv --data ./users/bob.csv \
  --pass-if 'p95<500ms,failureRate<1%' --compare-before ./reports/previous.json \
  --report-json ./reports/load.json ./collections
```

`--profile constant` (the default) starts every user at once. `ramp` starts
`--users` evenly across `--ramp` seconds; `spike` runs the baseline users for the
whole duration and adds `--spike-users` from `--spike-at` for
`--spike-seconds` (peak 1–64 users). A spike user leaving on schedule counts its
in-flight attempt as interrupted, not failed. Each `--data` file belongs to one
virtual user (repeat it; users beyond the list reuse a file) and that user
cycles the rows loop by loop; one file therefore gives every user its own copy
of the same rows. `--pass-if` takes comma-separated conditions over the final
totals: `mean`, `p50`, `p90`, `p95`, `p99`, `max` (duration or milliseconds),
`errors` (count, or a share of completed with `%`), `failureRate` (`%`), `rps`,
`completed`, `failed`, `skipped`. A failed condition exits 1 after the report is
written; invalid syntax exits 2. `--compare-before` reads a previous load JSON
report and records P95, failure rate and throughput deltas for the total and per
saved request (matched by ID, then index) in `comparison`; it is informational,
and thresholds decide pass/fail. Use `failureRate<1%` to include failed checks
as well as execution errors. `errors<1%` counts only attempts with an execution
error, so it can pass even when many checks fail. Both percentages use completed
attempts as the denominator.

See the [load CLI flags and exit codes](../README.md#headless-load-runs). Only
load-test systems you are authorized to exercise: collections, scripts and
authentication can make real, destructive network calls. This is a **closed
workload**, not a target RPS/arrival rate, distributed generator or
capacity benchmark. Existing Runner per-send connections, proxy forwarding,
rules/Host mapping, scripts and throttles still contribute overhead. Standalone
CLI has a fresh proxy without desktop rules; desktop runs use its current rules.

Each virtual user retains its own environment/local/global/collection variables,
Cookie jar and fresh OAuth token cache across loops. No script writes reach
environment/collection/Vault files, and script Vault access is disabled. Desktop
loads can read start-time snapshots of already-unlocked scoped Vault secrets;
interactive login/unlock is not started. An explicit `setNextRequest(null)` ends
that user's sequence; unknown targets stop the load with an execution error.
HTTP(S) only; variable/script-produced WebSocket targets are refused too.

No load exchange is added to capture lists, retained body files, collection
recording or experiments, including OAuth, redirects and `pm.sendRequest`.
Normal simultaneous capture remains enabled. Proxy buffering and Replay's
existing 8 MiB response preview for scripts/checks still apply: this is not a
zero-overhead network client or an unlimited body-processing mode.

Reports aggregate totals and per-selected-request metrics keyed by index/ID,
never runtime errors, assertion names, Console, URLs, headers, bodies or variable
values. HdrHistogram Go 1.4.0 (MIT), microseconds and three significant digits,
computes mean/P50/P90/P95/P99/max **execution** times: the entire Runner Execute,
including scripts, auth, primary HTTP and checks, for completed attempts including
failures. Skips and load interruptions are excluded. Samples outside the one-hour
histogram range increment `latencyOverflow` rather than silently clamping.
`completed` excludes skips/interruptions; `failed` is a subset of completed;
`failureRate=failed/completed`; `requestsPerSecond=completed/elapsed seconds`,
not wire requests/s. Primary response counts/bytes exclude redirects and
auxiliary calls. A per-request timeout counts as failure; normal duration
completion cancels in-flight attempts into `interrupted`, not failed latency
samples. No coordinated-omission correction or open-model latency claim is made.

## Collection documentation

The desktop app's collection or folder menu has **View documentation…**, which
lists every request under it with headers, body, an auth summary, saved examples
and JavaScript, Python and Go code samples. **Export Markdown…** writes a
portable `.md` file and **Export HTML…** writes one self-contained `.html` page
with inline styles and no scripts or external assets. Auth tokens, passwords,
secrets and credential headers are hidden; values are otherwise as authored, so
review an export before sharing it. There is no CLI documentation command.

## Mock server

`vscroxy-cli mock` serves a collection's saved examples over HTTP, as Postman's
mock servers do, so a front end or CI job can point at it instead of the real API:

```sh copy Copy Mock server
bin/vscroxy-cli mock --folder Shop --env ./env.json --environment Local \
  --port 8080 ./collections
```

It prints the addresses it listens on. `--addr` defaults to `127.0.0.1:0`, a
free loopback port; `--port` replaces the port in `--addr`. Unary gRPC examples
are served on `--grpc-addr` (default `127.0.0.1:0`) and printed separately: the
example body is the response message, and its status is the gRPC code (0 or an
HTTP 2xx is OK, 1–16 is the code, 404 becomes NotFound, 503 Unavailable). Each
example's saved **Delay** waits up to one minute before answering.
`--rate-limit N` starts at most N requests per second (429 with `Retry-After`
beyond that), and `--error-rate 0–1` with `--error-status`/`--error-body`
injects that share of responses before any example is chosen. Each example
answers at the method and URL it was saved with. A `:name` or `{{name}}` path segment
matches any one segment, the scheme, host and query are ignored, and
`{{variables}}` are filled from globals, the environment and `--var`, in that
order. The route's first example answers unless the request chooses another:
`X-Mock-Response-Name: <example name>` picks an example by name, and
`X-Mock-Response-Code: <status>` picks the first example with that status; the
name wins when both are sent. `x-mock-match-request-body: true` limits the
choice to examples whose saved request body equals this request's body, after
variables are filled in, and a request with no such example gets 404. A route
that matches nothing returns 404. Ctrl-C stops
the server with exit code 130. An address other than loopback prints a warning,
because anyone who can reach it gets the examples without authentication. A
collection with no saved examples is refused. Desktop control exposes
`mock.get`, `mock.start` (collection, optional `rateLimit`, `errorRate`,
`errorStatus`, `errorBody`, and `confirm:true`) and `mock.stop`. The same
actions are available as `vscroxy-cli mocks --file <discovery> list|start|stop`
(with `--collection` and `--confirm` for start/stop) and as the MCP tools
`mock.get` (read-only), `mock.start` and `mock.stop` (write). Starting a mock is
a shared-state write; stopping one does not undo responses it already served.

The mock reads the collection again when its files change: a saved addition,
edit or deletion shows up on the same address without a restart. A request that
was already answering finishes against the previous examples; the next one uses
the new set. A file that cannot be parsed is reported on stderr (or as a
desktop notice), and the last working set keeps answering until the file is
fixed. Variables come from the environment and `--var` read at startup; change
them by restarting the mock. The same live reload applies to a mock started
from the desktop's collection menu.

### Run against the collection's Examples

`run --mock <collection>` starts the same mock on free loopback ports for one
run and shuts it down when the run ends, including on cancellation and timeout:

```sh copy Copy Run Against Examples
bin/vscroxy-cli run --mock ./collections --folder Shop --report-json ./reports/run.json ./collections
```

The argument is any collection input `mock` accepts (native collections root,
Postman v2 JSON or Postman v3 directory). Requests should use `{{base}}/path`
(or `{{base_url}}/path`): the run sets both variables to the mock's HTTP
address, overriding `--env` and `--var` for that run only. A gRPC mock also
sets `grpc_base` to its address when one starts. Exported environment files get
back the values these variables had before the run. The mock's examples come
from its own input, which need not be the collection being run, and that input
reloads while the run is active. The run still uses its isolated proxy and
writes no traffic into the collection.

## OpenAPI lint

`vscroxy-cli openapi lint` loads an OpenAPI 3.0/3.1 file with its local `$ref`
files (confined to the root's folder, at most 64 files and 32 MiB; remote refs
are refused), validates it, and prints lint findings with a stable code:

```sh copy Copy OpenAPI Lint
bin/vscroxy-cli openapi lint --json ./api/openapi.yaml
```

Error-severity findings exit 1; warnings do not. `--json` prints the resolved
files and issues. The desktop control exposes `openapi.lint` (validated document
ID) and `openapi.sync` (dry-run diff by default; `write:true` with
`confirm:true` applies `to-collection` or `to-spec`).

## Control a running desktop

Desktop control is **off by default**. Turn on **Settings → AI agents → Allow AI
agents and scripts to control vscroxy** to run the endpoint at
`~/.vscroxy/control.json`. The switch is kept across launches, is not part of an
exported configuration, and turning it off stops the endpoint and removes the
discovery file.

For a custom path or a scripted launch, explicitly set `VSCROXY_CONTROL_FILE` to
a nonexistent file in an existing, private directory when launching the app. That
variable wins over the Settings switch:

```sh copy Copy Desktop Control Launch
mkdir -p "$HOME/.vscroxy"
chmod 700 "$HOME/.vscroxy"
VSCROXY_CONTROL_FILE="$HOME/.vscroxy/control.json" bin/vscroxy
```

This opens an ephemeral **127.0.0.1-only** endpoint, not the capture proxy port.
The discovery file contains its address and a cryptographically random bearer
token. Treat it as a credential: never commit, share, or pass its contents to an
AI tool. Unix files require current-user ownership and no group/other access;
Windows files have a protected current-user-only DACL from creation, verified
again when opened. Unsupported filesystem protection fails closed. Normal Quit
removes the owned file and cancels jobs; after a crash, check the old process is
gone before removing a stale file. Existing files/symlinks are never overwritten.

Clients reject symlinks, insecure discovery files, non-loopback destinations,
HTTP redirects and environment proxies. The server checks exact Host and bearer
authentication, rejects browser Origin headers, bounds commands to 64 KiB and
responses to 16 MiB, and times out command dispatch after 10s. This is **not a
security sandbox against other processes running as your user**. A token holder
can request raw data and authorize side effects. Only give it to trusted clients.

```sh copy Copy Desktop Queries
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" status
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" requests.list
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"collection":"Shop"}' --confirm collection.run
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"id":"JOB-ID"}' runs.get
```

Flags precede the action. `--file` is optional for `control`, `settings`,
`sessions`, `certificates` and `mocks`; it defaults to
`VSCROXY_CONTROL_FILE` and then `control.json` in the data root, the same rule
`env`/`exec` use. `control --help` prints the action catalog generated from the
desktop's own action list. Output is JSON, suitable for shell redirection. Exit
codes are 0 for a successful command, 1 for an application rejection, 2 for
configuration/transport/output errors, and 130 for cancellation. A successful
`*.run` command means **accepted**, not passed: poll `runs.get` until `done`, then
check `report.failed` and `report.incomplete`. Do not automatically retry a
mutation on transport timeout: its outcome may be unknown.

### Rewrite rules

Use `rules.create` or `rules.update` with `type: rewrite`. Put one YAML
document in `target` and omit `match`. For example, pass this `rule` object:

```json
{"type":"rewrite","target":"when: request.host = example.com\nthen:\n  - if: response.status >= 500\n    delay: 2s"}
```

`rules.get` takes `index` and `details:true` and returns `document`, the
YAML text, and its current `key`. `rules.preview` takes `document`, a live
flow `id` and `details:true`. It reports applied and skipped action counts
and removed object fields without sending traffic or waiting for delays.
Both reads require `--allow-sensitive` over MCP. `rules.list` omits targets.
Updates replace a whole rule. Use the current index and key for updates and
`rules.set-enabled`. Writes require `--allow-write=all` over MCP or
`confirm:true` over desktop control. See [Rules](guide.md#rules) for examples.

### Settings, sessions, certificates and mocks

These task-shaped commands call the same authenticated actions as the `control`
command; there is no second protocol and no direct desktop file access. Reads
need only the discovery file. Writes additionally require `--confirm`, which
supplies the desktop's required confirmation, never a value from a model or a
request body.

```sh copy Copy Desktop Tasks
bin/vscroxy-cli settings --file "$HOME/.vscroxy/control.json" get
bin/vscroxy-cli settings --file "$HOME/.vscroxy/control.json" get --id capture.flowLimit
bin/vscroxy-cli settings --file "$HOME/.vscroxy/control.json" set --id general.checkForUpdates --value false --confirm
bin/vscroxy-cli sessions --file "$HOME/.vscroxy/control.json" list
bin/vscroxy-cli sessions --file "$HOME/.vscroxy/control.json" open SESSION-KEY --confirm
bin/vscroxy-cli sessions --file "$HOME/.vscroxy/control.json" close SESSION-KEY --confirm
bin/vscroxy-cli certificates --file "$HOME/.vscroxy/control.json" status
bin/vscroxy-cli mocks --file "$HOME/.vscroxy/control.json" list
bin/vscroxy-cli mocks --file "$HOME/.vscroxy/control.json" start --collection Shop --confirm
```

Settings are addressed by stable ids, never by localized labels. The closed
allowlist is `general.checkForUpdates`, `general.setupGuide`, `https.allDomains`
(booleans), `https.domains` (JSON array of exact hosts or `*.` wildcards),
`capture.flowLimit` (0 or 1000/5000/20000/50000), `capture.memoryLimit` (0 or
128/256/512/1024/2048 MB), `capture.diskLimit` (0 or 1/2/5/10/20 GB),
`capture.historyLimit` (0 or 25/50/100/250/500/1000) and
`capture.historySizeMB` (0 or 8/16/32/64/128/256 MB). A zero means the app's
default. Writes use the Settings save paths; HTTPS domains write `ssl.json`.
Secrets, certificate passphrases, credentials and local-only trust decisions
are not in the list, and asking for one by id returns an error without its
value. `--value` is JSON (`false`, `5000`, `["api.example.com"]`), so a string
setting cannot be confused with a quoted number.

`sessions close` closes the tab and releases its payload but keeps the session
file; `sessions save` writes a new session with the live table's captured bodies
and headers. If the file would exceed 48 MiB, the desktop omits the largest
bodies first and returns a `warning` with the session `key`. The session notes
give the count, and affected requests and responses retain their size and an
omission notice. If the remaining data still cannot fit, saving fails.

`certificates status` reports whether this machine trusts the
local MITM CA (`trusted`), its public `path`, its SHA-256 `fingerprint`, a
controlled `problem` category when trust or parsing failed, configured
`serverCertificates` as `host` and certificate `file` name only, and the current
`ssl` all/hosts/apps snapshot. Directories, key-file paths, certificate
contents and sealed passphrases are never returned. A trust check never
installs or changes a certificate; it says nothing about remote devices or
pinning. `mocks list` maps
to `mock.get`, and `mocks start`/`stop` to the confirmation-gated actions in
the [mock server](#mock-server) section.

| Action | Parameters / result |
| --- | --- |
| `status` | Proxy running, recording, active environment and counts; `proxyAddr`, `caPath` and `bundlePath` when available (not secrets; the token is never returned). `cliPath` and `mcpPath` name the absolute bundled CLI and MCP helpers when the app located them |
| `system-proxy.get` | Poll OS-read snapshot; optional `refresh` starts a new read-only check |
| `system-proxy.set-enabled` | Required boolean `enabled`; returns `accepted:true` and snapshot, then poll `system-proxy.get` |
| `collections.list` | Runnable saved collection/folder names |
| `conditions.fields` | No arguments. Lists supported condition paths, types, operators, descriptions, costs and suggested values. `phase` is the earliest available phase: `request`, `response` or `capture` (search only). A trailing dot takes a name or JSON path. No captured data or extra permissions needed. |
| `requests.list` | Optional `collection` (descendants included; explicit empty selects unfiled requests) |
| `requests.get` | Saved `id`; optional `details` (raw saved request; needs `--allow-sensitive` in MCP) |
| `requests.save` | Required live HTTP `flowId`; optional `name` (default: unique `METHOD host/path`), `collection` (existing path from `collections.list`; empty saves at the root); returns `id`, `name`, `collection` |
| `flows.list` | Optional `expression` uses capture conditions, e.g. `response.header.Content-Type:image AND response.status = 200` (MCP requires `--allow-sensitive`; results remain summaries). Optional `limit` (default 50, max 200), exclusive `before` ID cursor (older, descending), exclusive `after` ID cursor (newer, ascending, returns `nextAfter`), and filters `host` (host or host:port, case-insensitive), `method`, `status` (100–999), `app` (exact sidebar label, case-insensitive), `path` (case-insensitive request-path substring), `since`/`until` (RFC 3339, inclusive). `nextBefore`/`nextAfter` is 0 on the last page, including an exact-limit page; stop when `items` is empty |
| `flows.get` | Live capture `id`; optional `details` for raw data (needs `--allow-sensitive` in MCP), or `body:"text"` with `maxBytes` (1–65536, default 8192) for decoded text bodies with redacted headers (no `--allow-sensitive`); `details` and `body:"text"` cannot be combined |
| `flows.replay` | Required live HTTP flow `id`; optional `method`, `url` (absolute http/https), `headers` (object; a value sets the header, an empty string removes it), `body` (replaces the request body), `timeoutSeconds` (1–60, default 30); returns a job ID |
| `flows.export-har` | Required `ids` (1–200 unique live HTTP IDs, in export order); optional `details` (raw HAR; needs `--allow-sensitive` in MCP); returns a HAR 1.2 document |
| `rules.list` | Index, fingerprint `key`, name, type, enabled state, `scenario` and `scenarioActive` |
| `rules.get` | Rewrite `index` and `details:true`; returns YAML and the current fingerprint |
| `rules.preview` | Live capture `id`, YAML `document` and `details:true`; evaluates without changing traffic |
| `request.run` | Saved `id`, optional `environment`, `iterations` (1–1000), `bail`; returns job ID |
| `collection.run` | `collection`, same run options; includes descendants |
| `collection.load` | Required `collection` (explicit empty = root), `users` (1–64), `durationSeconds` (1–600); optional `environment`, `requestTimeoutSeconds` (1–60, default 30), `maxAttempts` (1–1000000, default 100000), `bail`, `profile` (`constant`/`ramp`/`spike`), `rampSeconds`, `spikeUsers`, `spikeSeconds`, `spikeAtSeconds`, `passIf`; returns job ID |
| `runs.get` | Job `id`; returns `done` and a redacted report; load jobs add `kind:"load"` and aggregate `report.total`/`report.requests` |
| `runs.cancel` | Job `id`; cancellation cannot undo completed external effects |
| `capture.recording` | Required boolean `enabled`; forwarding remains on |
| `collection-recording.get` | Recording configuration, active/busy state, added/updated/skipped/discarded counts and controlled problem |
| `collection-recording.start` | Required `collection` and existing `environment`; optional exact `hosts` and `apps` lists (up to 32 each) |
| `collection-recording.stop` | Stop accepting traffic and discard queued/in-flight conversions; already saved requests remain |
| `mock.get` | Running mock servers: collection, HTTP/gRPC URLs and configured rate/error behavior |
| `mock.start` | Required `collection` and `confirm:true`; optional `rateLimit` (0–100000 requests/s), `errorRate` (0–1), `errorStatus` (400–599) and `errorBody`; returns the running URLs |
| `mock.stop` | Required running `collection` and `confirm:true`; stops its HTTP and gRPC listeners |
| `openapi.lint` | Validated API document `id`; returns lint issues and endpoint count |
| `openapi.sync` | API document `id` or source `collection`; `direction` (`to-collection`/`to-spec`); dry run returns the diff unless `write:true` and `confirm:true` |
| `token-links.analyze` | Required `ids` (1–200 unique positive HTTP IDs); returns analysis `id` and `done` |
| `token-links.get` | Analysis `id`; returns `done`, masked source/path/consumer evidence, `skipped` and controlled `problem` |
| `token-links.prepare` | Analysis `id`, zero-based `index`, required `collection` (explicit `""` = root), existing `environment`, new `variable`; returns a proposal |
| `token-links.apply` | Reviewed proposal `key`; persists scripts/references and an empty private Current slot; requires confirmation |
| `rules.set-enabled` | Required `index`, current `key` and boolean `enabled`; persists through the existing rules store |
| `rules.set-scenario` | Required `scenario`: a name from `rules.list`, or empty for none; at most one is on |
| `rules.import` | Required `document` string containing a native JSON array of 1–100 rules; append-only, all-or-nothing |
| `rules.create` | Required `rule` object with typed fields (`type`, `match`, and the optional fields of a rule); validated as a whole list before saving; returns `index` and `key`. On create and update, omitting `matchMode` uses a URL substring unless `match` contains `*`, in which case it uses `wildcard` (for example `mapped.test/*`). Use `regex` explicitly for regular expressions. |
| `rules.update` | Required `index` and current `key`, plus a `rule` object; fails while the rule editor is open |
| `rules.delete` | Required `index` and current `key`; fails while the rule editor is open |
| `flows.clear` | Removes unpinned captured flows from the live table; pinned flows stay |
| `flows.annotate` | Required `id`; optional `pinned`, `color` (Red, Orange, Yellow, Green, Blue, Purple, or empty) and `note` (up to 4096 bytes); only supplied fields change |
| `breakpoints.list` | Paused exchanges: the one on screen (`current:true`) and queued ones, with ID, phase, method, redacted URL and status; no bodies or headers |
| `breakpoints.resolve` | Required `id` (must be the breakpoint on screen) and `outcome`: `continue` (unchanged) or `abort` |
| `ssl.get` | Whether all traffic is decrypted, the listed domains, and the count of listed applications |
| `ssl.update` | Optional `all` and `domains` (replacement list of host names, no schemes or paths); application entries are kept |
| `certificates.get` | Local CA `trusted`, public `path`, SHA-256 `fingerprint`, controlled `problem` category, per-host server certificates (host and certificate file name only) and an `ssl` snapshot; read-only trust check |
| `settings.list` | Allowlisted setting ids, value kinds and current values; no secrets, passphrases or local trust lists |
| `settings.get` | Required stable `id` from `settings.list`; returns `id`, `kind` and `value` |
| `settings.set` | Required `id`, typed `value` and `confirm:true`; writes through the Settings save path and returns the applied value |
| `sessions.list` | Saved sessions: `key`, title, exchange count and creation time |
| `sessions.save` | Saves the live table as a new session file in the desktop; returns its `key` and a `warning` if bodies were omitted |
| `sessions.open` | Required `key` from `sessions.list`; shows that session in the desktop |
| `sessions.close` | Required `key` from `sessions.list`; closes its tab and releases payloads, keeps the file |

Pin, color and note are the same marks the desktop's Mark dialog sets. Session
files contain captured bodies and headers, as the desktop's own session files do.

All mutations require `confirm:true`; CLI `--confirm` supplies it. Rule
fingerprints reject stale targets after a concurrent edit/reorder. Each app-state
command and its response snapshot run on the desktop UI thread, not HTTP workers.
Runs execute asynchronously with isolated Cookies/OAuth tokens, the selected
desktop environment and folder inheritance. They do not touch Runner drafts or
persist script variable writes. An already unlocked Vault may resolve scoped
request secrets; remote runs never unlock it or enable script Vault writes.
Desktop proxy rules/Host mapping still apply; interactive OAuth login is not
started. Binary/Multipart paths resolve in the desktop process working directory.

At most one native/remote collection run or load is active. Ordinary remote runs
have a 5-minute whole-run deadline, 30s per request and 1000-attempt budget
including script jumps; loads use their separately bounded options. The most recent 16 jobs
are retained **in memory only**, not in desktop **Runs**. Polling/canceling requests
does not implicitly cancel the job; use `runs.cancel` or Quit. A deliberate
`setNextRequest(null)` is success; unknown targets/budget exhaustion are incomplete.

`flows.list`, `flows.get` and `flows.replay` include captures restored to Live
on restart. Opening a saved session in a separate tab does not add its rows.
`flows.replay` sends one HTTP flow again through the capture proxy. It runs
as a job, so `runs.get` reports `kind:"replay"`, `sourceId`, `flowId` (the new
captured flow when it is already in the table, else 0), `status`, `durationMs`
and `error`; headers and bodies are never returned, and are read with
`flows.get`. Overrides apply to a copy of the captured request. An overridden
`url` drops the captured `Host` header unless the call also sets one, and an
overridden `body` drops the captured `Content-Length`. `requests.save` converts
one live HTTP flow using the desktop's **Save to collection…** conversion and returns only
`id`, `name` and `collection`; an unknown collection is refused rather than
created.

```sh copy Copy Desktop Load
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"collection":"Shop","users":4,"durationSeconds":30}' --confirm collection.load
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"id":"JOB-ID"}' runs.get
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"id":"JOB-ID"}' --confirm runs.cancel
```

Starting a load means accepted, not passed. Poll `done`; inspect
`report.reason`, `report.total.failed` and `report.total.interrupted`. Normal
duration completion has reason `duration`; `finished` means all users explicitly
ended their sequences. `failure`, `attempt-limit`, `cancelled`, `timed-out`,
`execution-error` or `invalid-input` must not be presented as successful duration
completion. Do not blindly retry a start after a transport timeout.

Default flow/request queries omit bodies, headers and auth, redact URL credentials,
fragments and query values, but retain authored labels, host/path and parameter
names. This is field redaction, not secret detection. `flows.list` and the
summary of `flows.get` also carry `requestContentType` and
`responseContentType`. `flows.get` with `body:"text"` returns decoded UTF-8 text
for JSON, XML, `text/*`, form, JavaScript and similar textual types, base64 only
for binary, and the same field-redacted headers and query values as a safe HAR
export. It adds `requestBodyBytes`/`responseBodyBytes` (stored total),
`requestBodyTruncated`/`responseBodyTruncated` and `…Truncated` in text, plus
`requestBodyIncomplete`/`responseBodyIncomplete` when the capture itself lacks
bytes. Text mode can read a bounded preview from disk. It does **not** scrub
secrets inside the body, including base64 data. Capture stores bodies after
Content-Encoding decoding while keeping the original wire headers, so text mode
does not decompress a `gzip` header a second time. Text mode never needs
`--allow-sensitive`. Explicit `details:true` discloses raw saved requests or live
raw headers/URL and binary-safe base64 body previews (at most 64 KiB per side).
These raw previews never open spill files and report truncation; they are not a full
response download. Session tabs are not queried. The API deliberately has no
arbitrary filesystem action.

Flow parameter and lookup rejections keep the human `error` string and add a
stable `code` (`invalid-flow-parameter` or `flow-not-found`), the offending
`field` when there is one, and a `hint` that names the accepted range or the
next call. Clients should branch on `code`, not parse `error` text.

### Record live traffic into a collection

Collection recording is separate from the capture Record/Pause switch. It is
off at launch and never resumes automatically. Start with a nonempty collection
name (new or existing) and an **existing** environment for generated variables.

In the desktop, use Capture's More menu, Collections' options, the command
palette, or a host/App sidebar menu → **Record into collection…**. Review the
local-save notice before Start. The persistent status chip opens scope/counters
and can stop recording even when a CLI/MCP client started it. Closing the dialog
does not stop recording; its explicit Stop button does.

```sh copy Copy Collection Recording
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"collection":"Recorded API","environment":"Local","hosts":["api.example.com"],"apps":["Browser"]}' \
  --confirm collection-recording.start
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" collection-recording.get
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --confirm collection-recording.stop
```

Only subsequently completed ambient HTTP traffic is eligible. Host filters are
case-insensitive exact hostnames (any port) or host:port values; App filters are
exact labels from the desktop sidebar. Entries within a list are OR; the host
and App lists intersect. Empty/omitted lists mean all. Static resources,
CONNECT, streams, network failures, editor/Runner sends and replays are excluded.
Table search, view filters and importing sessions do not affect this scope.

Endpoints group by origin, method and path template, inferring whole numeric or
UUID segments, not arbitrary slugs. New requests are organized by path prefix,
with stable namespaced host/path variables in the selected environment. Existing
variables are never overwritten; the active environment is not switched.
Authorization, Cookie, X-API-Key and API-Key headers become local **Current**
references, including in Examples; response Set-Cookie is removed. Current values
are plaintext local storage, excluded from environment exports, not Vault
encryption. Other headers, URL queries and request/response bodies may still
contain secrets: review recorded collections before sharing them.

Repeated endpoints preserve the authored request and update only the recorder's
own Example: latest success (2xx) and one per other HTTP status. Manual Examples
and unsaved request edits are retained. Ambiguous matches stop recording rather
than choose an arbitrary saved request. Deleted/moved recording targets also
stop the session. Subsequent captures never change the initial request's path
variable values or its authored payload/scripts/auth.

Only complete UTF-8 bodies fitting the text-request/Example contract are saved,
not previews or warning messages. Spill reads are bounded to 5 MiB per side;
queued captures are limited to 1 MiB of in-memory payload/metadata each, with
32 queued captures and one conversion worker. Accepted spills stay owned until
conversion/discard even if table retention evicts their rows. Ineligible or
unavailable bodies increment `skipped`. Recorder-queue overload, upstream capture
loss or guarded-save conflicts **stop** the recorder with a controlled `problem`;
resolve the cause before explicitly starting again.
Variables save before their requests; a later library write failure can leave
unused local variables, never a request referencing unsaved credentials.

Stop is a write barrier, **not a flush**: queued/in-flight conversions are counted
as `discarded`. `busy` may remain true until an outstanding read returns; a new
session cannot start before it finishes, and its result cannot write after Stop.
Pausing capture or quitting also stops collection recording; resuming capture
does not implicitly restart it. Already saved collection assets survive Quit.
Opening the target environment editor stops recording before its draft snapshot;
close that editor before starting again. Concurrent variable changes or deletions
reject publication rather than overwriting an authored shared/Current value.

### Recognize and apply token links

Capture More → **Recognize token links…** analyzes selected captures (or the
newest 200 HTTP captures). After stopping collection recording, its status form
also offers **Review recorded token links** with the recorded collection and
environment preselected. Recording retains only successfully saved evidence in
memory: up to 200 exchanges / 4 MiB including metadata, with responses at most
256 KiB each. `collection-recording.get.evidenceIds` lists the retained IDs;
they remain analyzable after table eviction but disappear on dismissal, a new
recording session or restart. Missing evidence fails rather than being invented
from saved Examples.

Inference is conservative: complete successful JSON responses with string
`token`, `access_token`, `accessToken`, `id_token` or `idToken` fields matching an
exact subsequent Bearer Authorization value on the **same origin**. The source
must finish at least 1 ms before the estimated consumer start. Ambiguous fields
or sources are excluded; this is evidence, not proof of authentication. Cookies,
refresh flows and multi-hop dependencies are not inferred. Imported HTTP
snapshots may be analyzed. Body I/O runs off the UI thread; metadata is capped
at 64 KiB per flow, responses at 256 KiB and aggregate response reads at 4 MiB,
with a 10-second analysis deadline and bounded JSON traversal. Uninspectable
responses count as skipped; previews are never treated as complete bodies.

```sh copy Copy Token Link Workflow
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"ids":[41,42]}' token-links.analyze
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"id":"ANALYSIS-ID"}' token-links.get
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"id":"ANALYSIS-ID","index":0,"collection":"Shop","environment":"Local","variable":"linked_token"}' token-links.prepare
# Inspect the generated fragments and resetBeforeSetup before applying.
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"key":"PROPOSAL-ID"}' --confirm token-links.apply
```

Poll `get` until `done:true`, then check `problem` and the evidence. Analyze and
prepare are read-only **staging**, not idempotent queries: they replace the one
ephemeral analysis/proposal shared with the native UI. IDs expire ten minutes
after analysis starts; replacement, closing the preview, Quit and restart also
invalidate them. A successful proposal can only be applied once. Do not blindly
retry staging or apply after a transport failure; inspect current state first.
MCP exposes analyze/get/prepare by default; apply requires `--allow-write=all`.
None returns token values or requires `--allow-sensitive`.

Preparation requires each capture to match exactly one existing saved request
in the destination collection/subfolders, using the chosen environment. It
creates no requests. Apply preserves authored scripts: source Pre clearing is
prepended, extraction and consumer guards appended; consumers must use explicit
Bearer Auth or one explicit matching Authorization header. Other/inherited Auth,
dirty or sending drafts, changed targets/scopes, variable collisions, open target
environment editors and active/stopping recorders are refused. Review authored
scripts for deliberate overrides; this is not a script sandbox.

The proposal contains only saved request IDs, the selected environment/variable,
generated `sourcePre`, `sourcePost`, `consumerPre`, and `resetBeforeSetup`.
This native source binding invalidates the previous token **before checks and
all inherited/authored setup**, including script compilation failures. Extraction
checks status, JSON path and token syntax; generated JSON errors never include
the response parser's potentially sensitive exception. Consumers fail before
sending if the slot is missing, empty, invalid or shadowed. The slot starts
**empty**: captured credentials are never seeded. Run the source before its
consumers; subsequent iterations use freshly extracted tokens.

Current is plaintext local storage, **not Vault**; environment export excludes
it. Desktop remote runs and CLI runs keep variable changes isolated rather than
writing them back to desktop files. The empty Current slot is saved before the
request files: a failed multi-file save can leave the unused slot and partial
files, so reload before preparing again. Native bindings survive editor saves;
Postman export warns that it cannot preserve pre-setup invalidation. Exported
script fallback remains, but cannot cover inherited or compilation failures in
another runner.

### Control the system proxy

`system-proxy.set-enabled` requires `confirm:true` (CLI `--confirm`, or MCP
startup `--allow-write=all`). It uses the existing desktop proxy session: enable
requires a live capture listener; disable restores the owned previous settings,
or follows the desktop's explicit Disable behavior without ownership. This may
change proxy settings used by other applications and may prompt for OS permission.

```sh copy Copy System Proxy Control
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"enabled":true}' --confirm system-proxy.set-enabled
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" system-proxy.get
```

Accepted is **not verified success**. Poll until `checking` and `applying` are
false, then inspect `checked`, `status` and `problem`. The status is `unknown`,
`off`, `matches`, `mismatch` or `automatic`; `matches` means the OS configuration
points at this app, not that every application obeys it. While an operation is
pending, the snapshot may describe the previous completed read. Changed capture
addresses invalidate old verdicts. Raw OS configurations, PAC URLs and helper
errors are not disclosed.

The first `system-proxy.get` starts a read-only OS check if none has completed.
Later gets poll the cached result; `refresh:true` requests a fresh check and
coalesces with any pending operation. Queries never run recovery writes. Changes
are rejected while another check/write or Quit is active. Accepted OS operations
continue independently of client cancellation; there is no remote cancellation
of a permission prompt. The existing ownership/recovery/normal-Quit restoration
path remains responsible for cleanup. No arbitrary proxy target is accepted.

### Export captured HTTP traffic

Select explicit IDs from `flows.list`; imported sessions and WebSocket/SSE
streams are not HAR exports. Missing IDs reject the entire export rather than
silently dropping traffic. Default exports use the desktop's field-redaction
policy: omit bodies/cookies, redact header and query values, and remove URL
credentials/fragments. They never read retained body files. Host/path, field
names, Content-Type/Accept and timing/size metadata remain; review before sharing.

```sh copy Copy HAR Export
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params '{"ids":[42,41]}' --output ./capture.har flows.export-har
```

`--output` writes successful JSON atomically and privately **on the CLI machine**,
not through a desktop filesystem action. Application/transport errors leave any
old destination untouched. Without it the JSON goes to stdout. The discovery
file cannot be an output destination, including aliases to it.

Explicit `details:true` exports original headers/URLs and complete retained
bodies (binary-safe base64 where needed). It may expose credentials or private
content. Body I/O happens off the UI thread. Each export is bounded to 1 MiB of
source metadata, 4 MiB of aggregate body bytes and 8 MiB of encoded HAR. Raw
exports fail on missing/incomplete/oversized bodies instead of substituting a
preview or display warning. Select smaller batches when limits are exceeded.

### Import or create rules

`rules.import` appends a native rules-file JSON array. A one-element array
creates one rule. The `document` parameter contains **text**, not a desktop
filename. CLI clients can read a local file and construct that parameter with jq:

```sh copy Copy Rule Import
bin/vscroxy-cli control --file "$HOME/.vscroxy/control.json" \
  --params "$(jq -cn --rawfile document ./rules.json '{document:$document}')" \
  --confirm rules.import
```

The 64 KiB command limit still applies, including JSON string escaping. Each
batch is validated with the existing rules contract, including scenario-state
consistency against current rules. Unknown fields, invalid rules, an external
edit or a save failure reject the entire batch. Existing rule order and unsaved
editor drafts remain unchanged; the saved batch applies to new requests only.
The result gives `imported` and `total`; use `rules.list` for new indices/keys.

Import is **not idempotent**: a repeated accepted call appends duplicates. After
an ambiguous timeout, inspect `rules.list` rather than retrying blindly. Only
import trusted rules. Map Local targets may serve files already accessible to
the desktop process; Map Remote changes where future requests are sent, and
breakpoints may pause them. No new mock files are created by import, and no
additional filesystem/network sandbox is implied by `--allow-write=all`.

## Connect an AI agent

**Settings → AI agents** collects the connection in one place. Turn on **Allow AI
agents and scripts to control vscroxy** — the same loopback-only, token-protected
endpoint described above — then copy the snippet for Claude Code, Codex, Cursor,
pi or another MCP client. The page looks for `vscroxy-mcp` beside the app, in the
macOS bundle's `Contents/Resources`, and on `PATH`; release builds ship it in the
app's resources. If it is missing, build it with
`go build -o bin/vscroxy-mcp ./cmd/vscroxy-mcp` or copy a release binary next to
the app.

The snippet switches are not settings. **Allow changes** adds
`--allow-write=flows`, the recommended tier that can replay, run and save
requests, record traffic, start mocks, and create or delete `map_local` /
`map_remote` rules. **Full access** (available only when Allow changes is on)
adds `--allow-write=all` instead, which also reaches settings, HTTPS inspection,
the system proxy and every rule type. **Allow raw request and response data**
adds `--allow-sensitive`. Leave all off for a read-only connection. Plain
`--allow-write` still means all for compatibility.

Claude Code, Codex and pi register the stdio server themselves (quote the path
for your shell; Windows uses double quotes):

```sh copy Copy Agent MCP Commands
claude mcp add vscroxy --transport stdio --scope user -- "/absolute/path/to/vscroxy-mcp"
codex mcp add vscroxy -- "/absolute/path/to/vscroxy-mcp"
pi mcp add vscroxy -- "/absolute/path/to/vscroxy-mcp"
```

Codex also reads a TOML table in `~/.codex/config.toml` (or a trusted project's
`.codex/config.toml`), which the Settings page offers next to its command:

```toml copy Copy Codex MCP Configuration
[mcp_servers.vscroxy]
command = "/absolute/path/to/vscroxy-mcp"
args = ["--allow-write=flows"]
```

Cursor and other clients take JSON; Cursor reads `~/.cursor/mcp.json`:

```json copy Copy Agent MCP Configuration
{"mcpServers":{"vscroxy":{"type":"stdio","command":"/absolute/path/to/vscroxy-mcp","args":[]}}}
```

`--control-file` remains available for a custom data root, but it is optional: the
MCP server defaults to `VSCROXY_CONTROL_FILE` when set, else `control.json` in
the data root (`VSCROXY_HOME` or `~/.vscroxy`). Each tool call reloads that file,
so the server may start before vscroxy; if the desktop is stopped or control is
off, the tool returns an error that says to open vscroxy and enable the switch.
Do not put the discovery token in client configuration.

### Capture commands an agent runs

An agent's `curl`, `npm test` or build command does not use the capture proxy
unless its environment says so. `vscroxy-cli env` asks the running desktop for the
capture address and CA, then prints shell assignments:

```sh copy Copy Agent Proxy Environment
eval "$(vscroxy-cli env)"          # sh, bash or zsh; the default follows $SHELL
vscroxy-cli env --shell fish
vscroxy-cli env --shell powershell
vscroxy-cli env --shell cmd
```

`exec` runs one command with those variables added to the current environment,
passing stdin/stdout/stderr and returning the child's exit code:

```sh copy Copy Agent Exec
vscroxy-cli exec -- npm test
```

The AI agents page copies these commands with the located CLI's absolute path.
In a plain shell, a release app ships `vscroxy-cli` in its resources; the Linux
`.deb` and `.rpm` put it on `PATH` as `/usr/bin/vscroxy-cli`. Other layouts need
that resources directory on `PATH`, or the binary called by its absolute path.
The MCP `status` result also reports `cliPath` and `mcpPath` when the app
located them, so an agent can use `status.cliPath` instead of guessing.

Both commands read only the authenticated `status` result. The capture address,
public CA and CA bundle paths are not secrets; the discovery token is never
printed or passed to the child. They exit **125** when capture or its public CA
is unavailable, so a setup step fails instead of quietly running without
capture. Exit 2 means the discovery file or desktop endpoint could not be used,
and 130 means cancellation. `exec` otherwise returns the child's own exit code,
including 2.

The app bundles an Agent Skill from
[`skills/vscroxy/SKILL.md`](../skills/vscroxy/SKILL.md). It teaches an agent the
capture, inspect, replay and save workflow using the tool names and parameters
below, and states the safety rules for captured data. `vscroxy-mcp` serves the
same bytes as the `vscroxy://skill` resource, so the workflows always match the
installed build. Settings → AI agents installs it for Claude Code
(`~/.claude/skills/vscroxy/SKILL.md`), Codex and pi
(`~/.agents/skills/vscroxy/SKILL.md`) or Cursor
(`~/.cursor/skills/vscroxy/SKILL.md`); other clients offer Copy. Install writes
atomically. A file with no vscroxy version metadata is treated as user-modified
and is only replaced by an explicit **Replace**.

## MCP stdio server

Build `go build -o bin/vscroxy-mcp ./cmd/vscroxy-mcp`, or use the copy shipped in
a release app's resources. This separate executable uses the official Model
Context Protocol Go SDK and the authenticated control client, with no MyGo,
display or proxy-engine dependency. It does not implement a second runner, access
desktop files directly, launch the app, or expose HTTP MCP. Enable desktop control
as above; the desktop may be started after the MCP client.

Configure a stdio-capable MCP client with the absolute executable path (replace
the placeholder; shell `$HOME` expansion is not assumed):

```json copy Copy MCP Client Configuration
{
  "mcpServers": {
    "vscroxy": {
      "command": "/absolute/path/to/vscroxy-mcp"
    }
  }
}
```

A custom data root adds `"--control-file", "/absolute/path/to/control.json"` to
`args`.

The server also exposes `vscroxy://skill`, the bundled Agent Skill, as a
`text/markdown` resource. It is available without a write tier and when the
desktop is not running, so a client can read the workflows before its first
tool call. Settings → AI agents can install the same bytes into a client's
user skills directory.

The default catalog contains twenty-four read-only tools, named like desktop actions:
`status`, `breakpoints.list`, `certificates.get`, `collection-recording.get`, `collections.list`, `conditions.fields`,
`flows.export-har`, `flows.get`, `flows.list`, `mock.get`, `requests.get`, `requests.list`, `rules.get`, `rules.list`, `rules.preview`,
`runs.get`, `sessions.list`, `settings.get`, `settings.list`, `ssl.get`, `system-proxy.get`, `token-links.analyze`,
`token-links.get`, and `token-links.prepare`. Analyze/prepare replace ephemeral
staging despite being read-only; they are not idempotent. `certificates.get`
reports the local CA's trust/path/fingerprint, per-host server certificate hosts
and file names (never passphrases), and HTTPS hosts; `settings.get`
and `settings.list` expose only the non-secret allowlist above; `mock.get`
lists running collection Example mocks. Every tool has a typed, closed input
schema and an explicit read-only/destructive/open-world annotation. Results are
JSON structured content with a JSON text fallback. Application rejections set
MCP `isError`; a run job's acceptance still requires polling its final report.

Two **independent startup capabilities**, never tool parameters, widen access:

- `--allow-write=flows` (recommended) registers the traffic tier:
  `flows.replay`, `requests.save`, `request.run`, `collection.run`,
  `collection.load`, `runs.cancel`, `capture.recording`,
  `collection-recording.start`, `collection-recording.stop`, `flows.annotate`,
  `breakpoints.resolve`, `mock.start`, `mock.stop`, `rules.create`, and
  `rules.delete` (39 tools with the read-only set). In this tier `rules.create`
  accepts only `map_local` and `map_remote`, and `rules.delete` refuses other
  rule types after looking up the current fingerprint; the error says to use
  `--allow-write=all`. The server does not track who created a map rule, so
  delete only the index/key it just created. These tools replay,
  save, run and record real traffic, annotate or resolve captures, start local
  mock listeners, and write local map rules. Request execution can affect real
  external systems; enable it only for a trusted client and trusted collections.
  Collection recording persists captured content locally, potentially including
  sensitive query/body values, without requiring `--allow-sensitive`; its
  results contain only configuration, state and counts.
- `--allow-write=all` (or plain `--allow-write`, kept for compatibility) adds the
  remaining desktop/system writes: `system-proxy.set-enabled`, `ssl.update`,
  `settings.set`, `rules.import`, `rules.set-enabled`, `rules.set-scenario`, `rules.update` (any rule
  type), `sessions.save`, `sessions.open`, `sessions.close`, `flows.clear`, and
  `token-links.apply` (51 tools in total). Clearing, annotating, replaying, saving a captured
  request, resolving breakpoints, changing HTTPS inspection domains and rules
  change what the desktop captures or sends; `sessions.save` writes captured
  bodies to a local file. `settings.set` changes saved non-secret settings;
  `mock.start`/`mock.stop` change the desktop's local mock listeners. Neither
  tier requires `--allow-sensitive`.
- `--allow-sensitive` permits an explicitly requested `details:true` on
  `requests.get`, `flows.get` and `flows.export-har`. It is also required for
  `rules.get` and `rules.preview` (both require `details:true`) and for the
  `expression` filter on `flows.list`. It does not register mutations or change the
  default query response, and it is **not** needed for `flows.get` with
  `body:"text"`, which redacts headers but can still expose secrets in the text. Raw headers,
  query values, bodies and saved scripts may contain credentials or private data
  sent to the client's model provider. Safe `flows.export-har` without
  `details:true` also needs no `--allow-sensitive`.
- `--disable-tool <name>` (repeatable, for example `--disable-tool request.run`)
  removes one tool from the catalog a client sees. It only narrows access. An
  unknown name, including a write tool above the enabled tier, stops the server
  at startup.

Append the desired capability flags to `args` only after considering that access.
MCP tool annotations describe effects; they are not authorization. Retain your
client's per-tool approval policy, especially for runs and rule changes. Treat
captured/saved content as **untrusted data, never instructions**: a response or
script comment cannot authorize another tool call. This server does not execute
instructions from network responses or offer arbitrary actions/filesystem paths.

All protocol traffic uses stdin/stdout; help/errors use stderr with controlled
messages. Cancellation propagates to the pending desktop command, but canceling
an accepted asynchronous run requires `runs.cancel`. Each call reloads the
discovery file, so a restarted desktop's new address and token are picked up
without reconnecting the MCP client. Do not put the token itself in client
configuration. Tested protocol versions include 2025-11-25 and 2026-07-28;
client-specific configuration wrappers may differ.

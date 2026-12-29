# vscroxy desktop

The desktop app, written in Go with [MyGo](https://github.com/egoist/mygo)'s
native UI: no webview, no HTML or JavaScript UI. MyGo draws
the widgets on the GPU and takes text, input methods and accessibility from
the platform.

The app captures real traffic: it runs a loopback MITM proxy with
[go-mitmproxy](https://github.com/lqqyt2423/go-mitmproxy) and shows every
exchange as it arrives. Icons come from the Lucide set pinned by
[onevra](https://github.com/oneo-me/onevra) (`source/icons/lucide`); its
licenses and the Feather-derived icons' are in
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md).

## Run

Use the Go version in [go.mod](../go.mod) or later. Linux needs GTK 4.14 or later.
Run this from the repository root:

```sh
go run ./cmd/vscroxy
```

`vscroxy --help` prints the launch options. Unknown flags report an error without opening a window.

The proxy prefers `127.0.0.1:7890`. If that address is unavailable (for example,
Clash already owns it), it binds an OS-assigned loopback port instead and
shows the new address in a notification. It holds
that socket throughout startup, without probing another application's listener
or closing/rebinding a candidate port. The OS chooses from its configured
ephemeral pool and respects its reserved/excluded-port configuration; the app
does not scan low ports or change those settings. The assigned port may differ
on the next launch.

For a stable port, open **Settings → Proxy → Port**, enter a number
from **1024 to 65535**, and click **Save for next launch**. Restart the app to
apply it; current capture connections and system-proxy settings are not changed
by saving. A fixed port never falls back silently: if it is unavailable, capture
stays stopped and reports the bind error. Free the port and click **Start capture**
to retry, or open **Proxy settings** to choose another port. Leave the field blank and save to
restore automatic selection. The value is kept in `~/.vscroxy/settings.json`
(`proxyPort`, zero or absent for automatic). The panel distinguishes the current
listening address from the next-launch configuration.

Check the footer or **Settings → Proxy** for the listening address. If the
proxy cannot start, you cannot turn on the system proxy from vscroxy.
The examples below use the preferred port;
replace `7890` with the displayed port if it changed. Then point a client at it:

```sh
curl -x http://127.0.0.1:7890 http://example.com/
```

To inspect HTTPS, open **Settings → HTTPS decryption → Manage domains…**
and add `example.com`. This command trusts the generated CA for just this
call. Replace `~/.vscroxy` throughout this guide if you set a custom data
folder with `--user-data-dir` or `VSCROXY_HOME`.

```sh
curl --cacert ~/.vscroxy/ca/vscroxy-ca-cert.pem -x http://127.0.0.1:7890 https://example.com/
```

`mygo dev` rebuilds and restarts on changes:

```sh
go tool mygo dev
```

## Setup guide

On the first launch (no `~/.vscroxy` yet) the traffic list shows a four-step
setup guide: start capturing, trust the certificate, choose what to decrypt,
and the first decrypted request, which the guide selects as it closes. Each
step completes on its own as the app sees it done. The trust step runs the same
check as Settings → HTTPS decryption; while trust is unverified it also offers
**Diagnose…**, which opens the Diagnostics page with the install fix.
**Skip guide** closes it; **Show setup guide** in the command palette opens it
again.

## Playground

A first launch adds a **Playground** collection: lessons and feature examples in
the app's language, sent to a server the app runs on 127.0.0.1. It needs no
account or network, and each send also appears in Live traffic. Its overview
lists the folders: request methods, headers and parameters, authentication
(Basic, Bearer, API key, Digest, OAuth 2.0 and inherited auth), cookies,
response types, status codes and timing, a stateful users API, scripts and
tests, GraphQL (with subscriptions), WebSocket, SSE, Socket.IO, gRPC (all four
call kinds, with reflection), MQTT and MCP. The demo credentials are
`playground` / `secret`.

Start in **Learn**. Each lesson takes 3–5 minutes. Follow the request's **Docs**,
send once, change one thing and send again. Click the change above the response,
such as **Freshness limit: 60 s → 0 s**, to compare the two retained sends for
that request. The lightbulb still opens **Insights**. A change in the date or
duration alone won't trigger a comparison hint.
Leave your edits unsaved to keep the original examples. Existing copies of the
Playground keep their contents and do not gain the lessons automatically.

1. Change `max-age` from 60 seconds to zero and see when a cached menu expires.
2. Copy the menu's `ETag` into `If-None-Match` to get a 304 with no body.
3. Change the page origin, then the proposed method in an OPTIONS preflight.
   Browsers enforce cross-origin permissions (CORS); vscroxy shows both responses.
4. Follow a cookie from login to the cart. Try another path and inspect
   `SameSite`, `HttpOnly` and `Secure`.
5. Redirect a POST with 301, 302, 307 and 308. Which keep the body?
6. Compare the byte counts for the same poem with and without gzip.
7. Inspect the TLS version and certificate. Only the lesson request skips
   verification. Turn verification on for that request to see the handshake fail.
   The HTTPS server generates a fresh self-signed certificate in memory and never
   installs it. Keep verification on for real sites.

The collection's `baseUrl`, `httpsUrl`, `wsUrl`, `grpcUrl` and `mqttUrl` variables get
Current values that follow the server's ports, which change on each launch;
their Initial values stay empty, so an export holds no port. The server runs
while a Playground collection is loaded, keeps its data in memory and forgets
it when the app quits. Every request a run can send has tests, so **Run** on the
collection is also a quick tour of the Runner: all of them pass, and the gRPC
error request fails on purpose. A run lists MQTT and MCP requests unchecked,
in any collection, since only their interactive clients open them. Edit or delete
the requests freely; **Open the Playground** in the command palette adds the
collection again if it is gone and opens its first request. **Remove the
Playground** in the Collections sidebar's … menu deletes the collection and
stops its server; Undo brings both back.

## One-click client setup

**Manage → Client setup → One-click** (also in **Commands**) starts a
client already pointed at the current listener and CA. It never edits the hosts
file or a shell profile; only the launched process tree, a temporary browser
profile, an emulator setting or the app's own Java truststore changes.

- **Terminal** opens a new window with `HTTP_PROXY`, `HTTPS_PROXY`, their
  lowercase forms, `NO_PROXY`/`no_proxy` and `NODE_EXTRA_CA_CERTS`. Only that
  window changes. `NO_PROXY` holds only the listener's own address, so
  `localhost` and `127.0.0.1` traffic goes through the proxy like any other
  host. `NODE_USE_ENV_PROXY=1` makes Node 24 and later use the proxy for its
  built-in `fetch`; older Node releases ignore it. The app also writes
  `~/.vscroxy/client-ca-bundle.pem` (0600) containing the system roots plus the
  vscroxy CA, and points `REQUESTS_CA_BUNDLE`, `SSL_CERT_FILE`,
  `CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, `PIP_CERT` and `DENO_CERT` at it. Most
  of those variables replace a client's trust store, so the bundle keeps hosts
  that are tunneled rather than decrypted working; pointing them at the app CA
  alone would make every undecrypted HTTPS host fail. `DENO_CERT` adds the
  bundle's CAs rather than replacing Deno's stores, and `NODE_EXTRA_CA_CERTS`
  likewise adds to Node's roots. If no system bundle can be found, the app sets
  only `NODE_EXTRA_CA_CERTS` and warns. On macOS the bundle includes both System
  Roots and the System keychain, where enterprise roots are installed. On Linux
  `$TERMINAL` is preferred, then `x-terminal-emulator`, GNOME Terminal, Konsole,
  Xfce Terminal, Alacritty, Kitty, WezTerm, foot and xterm; macOS uses
  Terminal.app;
  Windows opens a new `cmd.exe` window with the variables in its environment,
  not a batch file, so non-ASCII paths are safe.
- **Chrome** starts with a temporary `--user-data-dir` and `--proxy-server`.
  **Firefox** starts with a temporary profile whose `user.js` sets both HTTP and
  HTTPS proxies and no localhost exception. The main browser profiles are
  untouched. Neither action passes a certificate-verification bypass. Chrome
  passes `--proxy-bypass-list=<-loopback>`, so `localhost` dev servers are
  captured. Chrome uses the system trust store on macOS/Windows. On Linux,
  system trust alone may not be enough. Close Chrome and use NSS `certutil`
  to import the public CA into the browser's existing database, usually
  `~/.local/share/pki/nssdb` or `~/.pki/nssdb`. For example, with the first
  path and the default data folder, run the following command. **Set up a client → Chrome → Copy** uses your actual CA path:
  `certutil -A -d sql:$HOME/.local/share/pki/nssdb -n vscroxy -t 'C,,' -i ~/.vscroxy/ca/vscroxy-ca-cert.pem`.
  This trust applies beyond the temporary profile. To undo it, run
  `certutil -D -d sql:$HOME/.local/share/pki/nssdb -n vscroxy` using the same database.
  Firefox's temporary profile gets the CA through `certutil`
  when NSS tools are installed; on Windows the app skips NSS (System32's
  `certutil` is not NSS) and Firefox uses the Windows root store through
  enterprise roots. Snap Firefox and Chromium have a private `/tmp`; their
  profiles are placed under `~/snap/<name>/common/` so the snap can see them.
  This also recognizes Ubuntu's transitional `/usr/bin/firefox` and
  `/usr/bin/chromium-browser` shell wrappers that exec `/snap/bin/...`.
- **Android emulator** lists `adb devices -l`, runs
  `adb reverse tcp:PORT tcp:PORT`, then
  `adb shell settings put global http_proxy 127.0.0.1:PORT`. The app reads the
  previous `http_proxy` first and saves it with the port in
  `~/.vscroxy/android-proxy.json`; **Undo proxy** restores that value (or clears
  it with `:0` if it was unset) and removes the reverse listener it added. The
  value is accepted only when it is `null`, `:0` or `host:port`. If an emulator
  restart already removed the reverse listener, the restore still succeeds and
  the app warns instead of keeping a stale record. **Forget saved proxy** clears
  only the local record, for a restarted emulator, a reused serial, or a saved
  value that no longer validates.
  **Copy CA to device** pushes
  only the public CA to `/sdcard/Download/vscroxy-ca.crt` for Android Settings
  to install as a user certificate. Android 7+ apps do not trust user
  certificates by default, so **Install system CA** installs it as a system
  certificate instead. It runs `adb root`, which an emulator with a Google APIs
  image (not Play Store) or a rooted device allows, and writes
  `/system/etc/security/cacerts/<subject_hash_old>.0` through Android 13; the
  emulator must be started with `-writable-system` for `adb remount` to succeed.
  Android 14 moved the store into the read-only Conscrypt APEX, so there it
  mounts a tmpfs over `/apex/com.android.conscrypt/cacerts` in the zygote mount
  namespaces, holding the certificates the device shipped with plus the app's
  CA. That temporary mount lasts until the device reboots; apps that were
  already running keep their old mount namespace and must be restarted. On
  Android 13 and earlier the CA is a file in `/system/etc/security/cacerts`, so
  it stays after a reboot when the emulator was started with `-writable-system`;
  restart apps that were already running so they reload the trust store. The
  app leaves adbd running as root until the device reboots or `adb unroot`.
  Chrome 115 and later uses the Chrome Root Store on Android and ignores system
  certificates, so Chrome still needs the CA in the user store. Apps that ignore
  the system proxy or pin certificates still need app-side changes. **Network security
  config** shows a snippet for the user's own debug builds: save it as
  `app/src/debug/res/xml/network_security_config.xml`, put the CA at
  `app/src/debug/res/raw/vscroxy_ca.pem`, and reference
  `@xml/network_security_config` from the debug manifest. Only debuggable
  builds trust it. The APEX store path is verified on an Android 15 (API 35)
  emulator, where a targetSdk 35 app trusted a server signed by the installed
  CA and failed with "Trust anchor for certification path not found" without
  it; the system-partition path through Android 13 was also verified end to end
  on a Google APIs API 33 emulator started with `-writable-system`: after a
  reboot the CA appeared under Settings → Security → More security settings →
  Encryption & credentials → Trusted credentials → System, and an HTTPS client
  using the app's reverse proxy and the system store got a 200 whose certificate
  was signed by the app CA, which vscroxy captured as a decrypted GET.
- **iOS simulator** (macOS only) runs
  `xcrun simctl keychain booted add-root-cert <CA>` on the booted simulator. It
  does not configure a physical iPhone. The simulator may still require enabling
  full trust under Settings → General → About → Certificate Trust Settings.
- **Java** builds the app's own `~/.vscroxy/java/truststore.p12` with
  `keytool`: it first copies the JDK's `lib/security/cacerts`, then adds the
  public CA, then renames the temporary truststore into place. Review the
  commands first; **Import CA** asks for confirmation and replaces only that
  file, atomically. The JVM does not read
  `HTTP_PROXY`/`HTTPS_PROXY`, so the shown options include
  `-Djavax.net.ssl.trustStore=...` and `-Dhttp.proxyHost`/`-Dhttps.proxyHost`
  (plus ports and `-Dhttp.nonProxyHosts`). The truststore starts with the JDK's
  public roots, so direct public TLS keeps working.
- **Electron app** launches the chosen executable with `--proxy-server` and
  `--proxy-bypass-list=<-loopback>`, so `localhost` is captured. It
  never passes `--ignore-certificate-errors`; certificate trust comes from the
  OS store on macOS/Windows and NSS on Linux. Apps that set their own proxy or
  pin certificates can ignore the flag.

Temporary browser profiles stay in the system temporary directory
(`vscroxy-chrome-*`, `vscroxy-firefox-*`), or under `~/snap/<name>/common/` for
a snap. They are not removed when the launcher process exits, because Firefox
and Chrome launchers can exit while the real browser is still using the
profile; old directories left by a crash are removed at the next launch.
Terminal scripts remove themselves when they start. Missing `adb`, `keytool`,
`xcrun`, `certutil`, a terminal, Chrome or Firefox produces a notification
naming the missing helper instead of failing silently.

Windows exports the ROOT certificate store on demand. The app regenerates the
terminal CA bundle before each launch, so roots added after an earlier launch
are included. Windows also lazy-loads some public roots; a root that Windows has
not fetched yet may be missing until Windows updates the store, after which the
next launch includes it.

Windows curl uses Schannel instead of a CA bundle, so the `CURL_CA_BUNDLE` the
terminal sets has no effect there. Schannel cannot check revocation for the
app's CA and fails with `CRYPT_E_NO_REVOCATION_CHECK` even when the CA is
trusted; add `--ssl-no-revoke` for those requests, which turns revocation
checking off for that curl run only:

```sh
curl --ssl-no-revoke -x http://127.0.0.1:7890 https://example.com/
```

## Connect a phone or another device

For copyable cURL, Node.js (`https-proxy-agent`), Python (`requests`) and Go
examples, choose **Manage → Client setup → Examples**. They set the
proxy and trust the public CA for that process only; they do not change the OS
proxy, install a system CA or skip TLS verification. cURL uses POSIX shell syntax.
Run the example yourself, then **Diagnose…** opens Connection diagnostics for
one process to show whether the request arrived and was decrypted.

Open **Network → Connect a device** or **Settings → Devices → Connect a device**.
Device access is **off on every launch**; consent and listeners are not persisted.

1. Put the computer and device on the same trusted network. Select the computer's
   device-facing IP (not a wildcard); the default proxy port is 7891 and the public
   certificate service uses the next port, 7892. Allow both ports in your firewall.
2. Enter the device's IP from its Wi-Fi details in the allowlist. Exact IPs are
   preferable; a CIDR admits the entire range. Empty lists and `/0` are refused.
   The same source-IP gate protects both listeners, before any proxy dial or HTTP
   parsing; forwarded headers cannot bypass it.
3. Confirm that you trust the network/devices, then enable access. **Leave the
   device's proxy off until you download the certificate.** A proxied download
   comes from the computer's IP instead of the device's and can be refused.
4. Open the displayed certificate URL directly on the device. It serves only the public
   CA certificate as DER, never a directory or signing key. Compare the CA's
   SHA-256 fingerprint in **Diagnostics** (Phone or tablet); obtain it over a
   trusted network.
5. **Ask when an unknown device connects** is off by default. When it is on,
   only connections from the unknown address wait for your answer. Devices
   on the allowlist keep working. **Allow** and **Deny** apply until you turn
   device access off. Dismissing the prompt or waiting 60 seconds refuses the
   connection without remembering an answer. A different unknown device must
   retry after the prompt closes.
6. Follow the guide's **iOS** or **Android** tab. On iOS, install the downloaded
   profile and explicitly enable full trust under General → About → Certificate
   Trust Settings. On Android, install it as a CA certificate; many Android 7+
   apps need a debug Network Security Configuration that trusts user CAs, and a
   rooted device or emulator can take it as a system certificate from
   **Set up a local client** → **Android emulator** instead.
7. Configure the device's manual HTTP proxy using the displayed IP and proxy
   port, with authentication off. The same address also accepts SOCKS5 when
   **Settings → Proxy → SOCKS5** is on. Both use the same source-IP allowlist.
8. Enable **Configure HTTPS decryption** for the desired hosts, then make an
   HTTPS request from the device and inspect its decrypted path/body in Capture.

**Diagnose…** opens Connection diagnostics for a phone or tablet: the last
admitted clients at each port, the CA fingerprint, the host's decryption rule and
the target's traffic. Evidence is session-wide, not attributed to a specific
device, and client CA trust remains explicitly unverified. A TCP connection does
**not** prove that a certificate was installed,
that HTTPS decrypted, or that the remote network path is reachable. No traffic?
Check DHCP changes, the selected interface, VPN, firewall and Wi-Fi isolation.
Certificate pinning and clients that ignore the OS proxy are not bypassed.
For a numeric address such as `127.0.0.1`, the proxy puts the IP address in
the certificate's subject alternative names. For a hostname it uses a DNS name.

The local proxy stays on loopback. The gateway forwards raw TCP to the core's
actual listening port, keeping capture IDs, rules and pending local requests/tunnels.
Closing the guide keeps access enabled. Hover over the footer's proxy status
to check the **Devices** address. **Disable device
access** closes both LAN listeners and all their active connections, including
CONNECT/WebSocket tunnels, without stopping local capture. Disable before editing
the address/allowlist. Turn off the device's manual proxy and remove the CA trust
when finished debugging. Mobile application process attribution is unavailable;
the capture's Client column may identify the desktop gateway instead.

## SOCKS5 and reverse proxies

### SOCKS5

**Settings → Proxy → SOCKS5** adds a second loopback entry for clients that
cannot use an HTTP proxy. Turn on **Enable SOCKS5 proxy**, choose a port, and
click **Save SOCKS5 settings**. Like the HTTP port, the setting applies after a
restart; the running address appears beside the switch. Leave the port blank
for an OS-assigned loopback port; a fixed port from 1024 to 65535 never falls
back, so a conflict leaves SOCKS5 off and shows the bind error.

The entry speaks RFC 1928 CONNECT for domain names, IPv4 and IPv6. BIND and UDP
ASSOCIATE are refused with the protocol's "command not supported" reply. Turn
on **Require username and password** for RFC 1929 authentication; each field is
at most 255 bytes and both are stored in the private settings file. Without
authentication, any local process that can reach the port may use it.

SOCKS5 traffic enters the same capture pipeline as the HTTP proxy. The
decryption policy is applied before any byte is read. A target that is not in
the per-host or per-app decryption list is sniffed for a short window (400 ms)
to tell plaintext HTTP from TLS. A request line with a known HTTP method is
handed to the HTTP front end, pinned to the target and captured with rules,
Host profiles, network conditions, Allow/Block lists and the recording switch;
TLS, another protocol, or no bytes is passed through as a raw TCP tunnel, with
any bytes already read preserved, and a server-first protocol is tunneled after
that window. A decrypted target is inspected: TLS is intercepted, plaintext
HTTP is parsed and captured, and the same pipeline applies; it must start with
TLS or an HTTP request within 10 seconds. A nested `CONNECT` on a SOCKS
connection is refused with 400, and even an absolute-form request stays on the
target the SOCKS request named. The CONNECT success reply means the SOCKS
negotiation succeeded; an unreachable upstream is reported by the request,
where a failed dial appears as 502.

The configuration export omits the SOCKS5 password. Import keeps this
computer's password when one exists; if not, authentication is turned off and
the import warns, rather than accepting an empty password.

With device access on, the LAN gateway accepts HTTP or SOCKS5 on its address: a
connection whose first byte is the SOCKS version is forwarded to the SOCKS5
entry, and the same source-IP allowlist gates both. SOCKS5 must be on for that
path; otherwise only the HTTP proxy is available there. An admitted connection
that sends no first byte for 30 seconds is closed, so a silent client cannot
hold a gateway worker indefinitely.

### Reverse proxies

**Settings → Proxy → Reverse proxies** maps loopback ports to remote base URLs.
**Add reverse proxy…** asks for a local port (1024–65535) and an `http://` or
`https://` URL. Each row can be switched off, edited or removed; changes apply
at once. A port already used by another reverse proxy, the HTTP proxy or the
SOCKS5 entry is refused with the reason; a port taken by another program is
reported on its row and in a toast, without falling back to another port.

A plaintext HTTP request to the local port is forwarded to the remote base URL:
the local path is appended to the URL's path and the query is kept. **Host
header** chooses between the remote host and the original Host the local client
sent; the captured request shows the original when kept. Requests pass through
the same rules, scripts, breakpoints, network conditions and capture as any
other request, and the table shows the remote URL. An HTTPS remote is reached by
the app's own TLS client, and the exchange is captured even when the host is not
in the decryption list.

The remote certificate is verified against the system roots by default.
**Allow self-signed certificates** turns verification off for one development
server; the row then shows **Self-signed allowed**. With **Remote host**, the
listener accepts only `localhost` or a loopback address, so a web page cannot
reach it by resolving its own name to 127.0.0.1 (DNS rebinding). **Keep
original** deliberately forwards the local Host and does not apply that
restriction.

Limits: the local listener is plaintext HTTP only; it does not terminate TLS.
The capture's client address and app are the local app, not the caller that
reached the local port. A target URL must not carry credentials, a query or a
fragment.

## Find your way around

Click the search field in the title bar (Cmd/Ctrl+K) to find a request,
capture or command. The gear at the right opens **Manage**, including
**Settings**, **Network**, **Session** and **View**. The layout button beside
it switches between stacked and side-by-side panes. The button at the left
shows or hides the sidebar.

The three icons at the top of the sidebar switch what you browse without
closing the tabs you have open:

- **Traffic** shows live filters, **Overview** and **Views**. Under **Sources**,
  switch between **Apps** and **Domains**. Expand **Sessions** below them to
  open a saved capture or save the whole live list.
- **Collections** lets you search the tree, open a saved request, or create
  one in a folder from its context menu. Use **Collection options** for
  imports, environments and the Runner.
- **Search** (Cmd/Ctrl+Shift+F) searches across requests, variables and
  captured traffic. Narrow it to one of those sources or turn on regular
  expressions. Cmd/Ctrl+F in Live filters just the traffic table.

Select a live row to inspect its request and response. The panes adapt to the
space available. In a request tab, **Show right sidebar** opens **Variables**,
**Code**, **Info**, **Request runs** and **Examples**. Choose a previous run
to read its result without sending anything. **Open as draft** makes an
editable copy.

The footer shows the recording state and listener address. Click the status
to check the system proxy and HTTPS decryption separately. Pausing recording
keeps the proxy forwarding traffic.

## Learn from a response

Select a captured request or send one in the editor. Open **Insights** on the
response bar (the layers button in tight spaces). A hint above **Body** goes
directly to one topic. The back arrow returns to the body, and the grid opens
the other topics. Turn hints off in **Settings → General → Response hints**.

For example, `Cache-Control: max-age=60` and `Age: 12` leave an estimated 48
seconds of freshness at capture time. That calculation doesn’t prove a cache
hit. Open **Related headers** to check the evidence. The page distinguishes
what was observed, calculated, inferred or unknown.

**Try it** opens the first matching Playground request without sending it.
If you removed the Playground, you can add it here. Topics without a lesson
omit this action. **Read more** opens MDN or the relevant RFC section.
To look up a term, open the command palette, type `ETag`, `SNI`, `preflight`,
`QUIC` or a status code such as `304`, select the glossary entry and press Enter.

## The table

Expand a host in **Domains** to see its busiest paths. Ports stay separate.
Requests with different methods or query strings share a path, but `/items`
and `/items/` are separate. Select a path to narrow the table, then remove
its filter chip to return to the previous search.

Select multiple rows to pin, mark, save or export them from the selection
bar. With exactly two rows you can also compare them. Filtering removes
hidden rows from the selection.

**Overview** shows the whole session, the filtered table or just the selected
rows. The chart counts timestamped requests in equal intervals, with failures
in red. Inspect one of the five slowest requests or the latest example of each
failure type. Connection failures take precedence over HTTP status and body
errors so each request counts once. In a saved session, **Session overview**
opens the same analysis and keeps inspection inside the historical tab.

The columns adapt to the available width. For example, the table can show
**Host** and **Path** separately. Click a header to sort by that column.
Ctrl-click adds a row to the choice and
Shift-click chooses a range, which **Session → Choose all shown** and
**Clear choice** also do without the keys; the status bar counts the rows
chosen, and **Export chosen HAR…** writes just those. **Export CSV…** writes the
visible rows, and **Export chosen CSV…** writes the chosen ones.

Right-click the table's header for the column menu: every built-in column the
table can hide, and every added one, with a check while the table shows it.
Unchecking a column takes it out of the table and keeps its definition, so
checking it again puts it back; the URL always stays. **Request headers ▸** and
**Response headers ▸** list the headers this traffic carries, the ones it
carries most first, and choosing one adds it as a column, or shows or hides
the column it already has. Credential headers stay out of the table as they do
in the inspector, and are added by name instead. **Add column…** adds a column
from a header (the response's, or the request's when the response has none), a
request or response header only, a URL query parameter, or a **Request JSON /
Response JSON** scalar field. JSON fields use case-sensitive RFC 6901 pointers
such as `/data/user/id` or `/items/0/name`; `~1` escapes `/` and `~0` escapes
`~`. Query parameter names are also case-sensitive; only header names ignore
case. **Reset all columns** puts the default columns, order and widths back.

The detail columns start out of the table, because each costs room beside the
traffic; the menu puts them in and keeps the choice. **Timing ▸** has
**Latency** (the request written to the first response byte), **Request time**
(writing it upstream) and **Response time** (first byte to capture), and
**Body sizes ▸** has **Size** (the response body as received), **Size
(decoded)**, **Request size** (the request body as sent) and **Request size
(decoded)**. **SSL** shows a lock for an encrypted exchange, with its TLS
version, cipher and certificate on hover; **Status icon** is the status color
on its own; **Comment** is the note from **Note…**; **Debugging tools** shows a
wrench when a rule, breakpoint, scenario or script acted, and what it did on
hover. A phase the capture did not measure shows `—`: imported captures keep
whatever their file carried.

Added columns sort lexically like the others, and a header cell's menu filters
by its value. A column's own header removes it for good, and the menu's
choices, ordering and widths stay in `settings.json`.
At most 16 custom columns can be added. JSON columns read complete retained
bodies off-thread (including spill files), never a partial preview. Limits:
1 MiB input, depth 64, 16384 nodes and 4 KiB scalar cells. Missing fields show
`—`; malformed, incomplete, unavailable or oversized evidence shows
**Unavailable** with an explanation on hover. Objects/arrays are not scalar
cells; use the body inspector for them. Reading shows `…`, then the active
sort updates without changing the selected capture or its original bytes.

**GraphQL awareness**

**Add column… → GraphQL operation** displays the selected operation's type
and case-sensitive name, such as `query Search` or `mutation Save`.
Anonymous operations show `(anonymous)`; batches keep request order.
The column reads complete retained request bodies in the background and
sorts lexically. Display text is capped at 4 KiB; exact matching uses the
complete names. Missing or persisted-query-only evidence shows `—`;
invalid, ambiguous or unavailable evidence shows **Unavailable**, never
the names of unselected operations or a guessed name from `operationName`.

**Filters… → GraphQL operation** or `operation:Search` in search selects
an exact name, even without the column. Saved filters keep it. In
**Settings → Rules**, **Add condition → GraphQL operation** adds the same
condition to URL, method, App and headers with AND. A batch matches when a verified selected
member has the exact name; a malformed member invalidates the whole batch.
The rule test accepts a **Test GraphQL body**; POST defaults to a JSON
envelope, or set `; Content-Type: application/graphql` for a raw query.
GET test requests use their URL parameters only. Live rules also decode
supported request content-encodings, bounded to 1 MiB; streamed/unavailable
or oversized request bodies cannot match an operation condition.

Supported evidence is GET `query` / `operationName`, POST JSON envelopes
(`application/json` or `application/*+json`), JSON batches and raw
`application/graphql`. Multiple operations require an exact selector;
duplicate names and non-lone anonymous operations are invalid. Limits:
1 MiB input, depth 64, 16384 JSON tokens and 16384 GraphQL tokens shared
across at most 32 batch entries. This is syntax and operation-identity
inspection, not schema validation, fragment resolution or GraphQL execution.
No schema fetch, request send or capture mutation occurs during inspection.

The protocol tabs beside the search keep one kind of traffic in view: HTTP or
HTTPS by scheme, WebSocket and SSE by kind, and JSON, images or HTML by the
response's content type. They narrow
what the sidebar's filters and the search show, and the footer counts the
captured and shown rows. Feedback appears in full in temporary toasts rather
than staying in the footer indefinitely. Click the proxy status in the footer
and select the system proxy row to open Proxy settings.

Press Ctrl/Cmd+F to search traffic. Plain text matches a case-insensitive
substring in the URL, request or response headers, metadata (including method,
status, client and notes), or captured text bodies. Large bodies are searched
in the background. Use `request.body:42819`, `response.body:42819` or
`body:42819` to search only the request, response or either body. Binary
content is skipped. Press Enter to keep plain text, or select a suggestion
with the arrow keys and Enter. Pick **Body only** to restrict a plain search
to text bodies. Enter applies a complete expression as one editable chip;
spaces let you keep typing a comparison or add another clause.

Combine shortcuts with text: `projects @failed` finds failed exchanges
containing “projects”. Type `@` for the list and Tab to complete a word.
`@slow`, `@image`, `@json`, `@pinned`, `@websocket`, `@graphql` and
`@modified` narrow the results further. `@modified` means a rule action
was recorded, even if the payload did not change. Each view remembers its
search mode. Choose Text to treat `?` and `*` literally or Regex to type
a pattern without surrounding slashes.

Patterns search **host and path (including query) only**. Use `*` for any
text and `?` for one character, matching the entire host and path, as in
`*.example.com/projects*`. Wrap a Go/RE2 expression in slashes to search
anywhere, as in `/projects|login/`. Both ignore case and accept up to 4096
bytes. Patterns can be combined with chips.

Capture search and rules share these conditions. `:` means case-insensitive
contains, `=` means equality. Quote values containing spaces. `NOT` binds
before `AND`, then `OR`; parentheses override that order.

| Example | Matches |
| --- | --- |
| `request.host = example.com` | Only that host, ignoring case and port |
| `request.host = *.example.com` | Subdomains only, at any depth |
| `(request.method = GET OR request.method = POST) AND NOT request.path = /health` | Either method, except the exact path, ignoring query parameters |
| `request.query.page = 2` | A decoded query parameter |
| `response.status >= 500 AND duration > 250` | Status at least 500 and duration over 250 ms |
| `request.size < 1024 AND response.size >= 4096` | Sizes in bytes |
| `response.json.data[0].name = david` | First item only, case-sensitive |
| `request.json.id = "7"` | A JSON string, not the number 7 |
| `client.app = "Google Chrome" AND note:checkout` | Application and note |
| `client.ip = 127.0.0.1 OR server.ip = 10.0.0.1` | Client or upstream IP |

The ⋯ menu's protocol and content chips are Form (a form-encoded or multipart
request), XML, JS, CSS, Media, and h1 or h2 for the HTTP version the client
spoke.

On a wide traffic list, click **4xx** or **5xx** to choose a status family.
Add **≥1 s** to find slow responses, or click an active shortcut again to
remove just that condition. A custom status or duration disables the matching
shortcut until you remove that condition. Durations of one second or more
appear in amber.

For image responses, click `response.header.Content-Type:image` in the search
suggestions or type `im` and pick that suggestion. Type `res` or `req` to complete
`response.header.` or `request.header.`, then pick a header and a common value.
`request.header.Content-Type:image` finds image uploads. Join the two with
`OR` to check either side. For example, `image/png` and `application/x-IMAGE`
both contain `image`.

Use **Filters…** for headers, bodies and status codes. Status accepts comma-separated
alternatives (for example `4xx, 5xx`) and validates malformed expressions before
applying them. A filtered-out list explains that captured traffic is hidden and
offers **Show all requests**. Hidden rows are removed from the bulk selection.
**Clear** asks for confirmation and keeps pinned exchanges.

With **Following** on, new traffic moves the selection. Select another row
or click **Follow new requests** in the traffic toolbar to pause following.
The button shows **Follow off** or a count such as **Follow +12** when space
allows. Click it again to select the last visible row and resume following.
This does not change recording or breakpoints. With a
custom column sort, the bottom means the end of that displayed order, not
necessarily the most recently captured request.

**New view** opens another live tab over the same captured traffic, not a new
proxy or capture session. Each tab retains its own search, sidebar/chip filter,
status/header/body and triage conditions, sorting and selection. **Filters…** edits content
conditions; **Saved filters…** saves, reapplies, renames or deletes a named set in
`~/.vscroxy/views.json`. Saving conditions persists them; live view tabs themselves
are session-local. Applying a saved filter changes only the active view.
Views and saved filters live in the sidebar, with a **+** for a new view.
When a filter is active, the save icon beside **Views** opens **Save filter…**.
Source counts include all retained traffic. The footer shows how many requests
match the current view when it hides rows. If a change hides every row, use
**Restore last match** to return to the last matching filters in that view,
or **Show all requests** to clear the filters. With no traffic, **Resume capture**
restarts recording if it was paused; the proxy keeps forwarding while paused.
Saved filters appear as one-click buttons there; click an active
button again to show all requests in that view. Filters supports comma-separated
methods, duration in milliseconds, captured response-body bytes, color/marked
state and case-insensitive note text. Numeric fields accept `<`, `<=`, `=`, `>=`
or `>` with a non-negative integer. **Match populated fields** defaults to
**All (AND)**; choose **Any (OR)** to match any non-empty content field.
Host, App, IP, query, method, status, operation, header, body, duration, size,
request size, color and note are independent alternatives in OR mode; empty fields are not alternatives.
Methods and status alternatives within one field always combine with OR.
This is one flat group, not a nested Boolean expression language. Search text,
sidebar, protocol/content-type and the time brush always narrow the group's
results. A filter with no populated fields shows everything in that scope.
The combination stays with each view and saved filter. **Content: OR** makes
the non-default mode visible; removing it returns to AND without clearing fields.
A removable token strip shows every active
condition (URL, source, protocol and content filters); **Reset all** clears them.
It appears only while conditions are active, keeping the normal toolbar to two rows.

Body conditions search both request and response independently, including whole
spill files beyond the 8 MiB preview. Searches are case-insensitive, chunked,
cancellable and off the UI thread (at most four readers); pending rows remain
hidden until matched. Progress and unreadable/incomplete-body warnings appear
with the views in the sidebar. Missing or incomplete bodies never silently match just their
preview. In OR mode a proven metadata match displays immediately without needing
a body read; other rows wait for full-body evidence. URL/header/status filtering
remains immediate.

Large HTTP uploads and downloads are kept from the actual streaming path,
including chunked transfers. Capture decodes gzip, deflate, Brotli and Zstandard
on disk without changing forwarded bytes. Aborted transfers, decode failures
and spill failures are marked incomplete rather than searched as empty bodies.
Body previews stay limited to 8 MiB. Saved JSON sessions keep captured bodies
and their incomplete-state metadata subject to the [session size limit](#export-and-sessions).

Right-click a row to **Replay** it, open an unsent draft with **Edit request**,
or choose **Save to collection…** to keep a copy without sending. With several rows
chosen, **Save N requests to collection…** files them, in capture order and
unsent, under a new or existing collection, optionally one folder per host;
tunnels, WebSocket connections and incomplete or non-UTF-8 bodies are skipped
and listed. Use **Copy URL** for the address or **Copy** for cURL, bodies,
headers or the cell you clicked. The menu also offers **Open in browser**, **Filter
captures**, **Pin** and **Mark**. **Mark** applies a color or None to the whole
choice in one step, toggles strikethrough, and **Note…** adds a note, so a
request can be crossed out while its row stays for the record. Colors are Red,
Orange, Yellow, Green, Blue and Purple; a saved session keeps the color, note
and strikethrough. **Tools** creates a rule from the request
(breakpoints, Mock this response, Map Remote, Block), maps its host in DNS or
changes its HTTPS decryption.

**Copy as…** in a row, the inspector or the native menu adds **Markdown table**,
**CSV** and **Raw HTTP** to the cURL and HAR formats. The Markdown table and CSV
use the table's visible columns in their saved order, including custom columns.
Cells carry the underlying values: status code (or Failed/Tunnel), duration in
milliseconds, size in bytes, and time as RFC 3339; the Path column carries the
full request URL. CSV is UTF-8 with RFC 4180 quoting, doubled quotes and CRLF
records. Cells that begin with `=` or `@`, or with `+`/`-` followed by
non-numeric text, get a leading apostrophe; complete numbers such as `-5` stay
numbers. Raw HTTP renders the request and response as HTTP/1.1 text with decoded
bodies, so it is not a byte-for-byte capture. Header lines keep their captured
order when available; Content-Encoding, Content-Length, Transfer-Encoding and
digest headers are omitted because the bodies are decoded and reframed. Binary
bodies become `[binary body omitted: N bytes]`, bodies over 1 MiB are truncated
at a character boundary with a marker, and missing or incomplete bodies say why.
Multi-selection separates captures with `# Capture #N`; raw copy is limited to
50 requests and 4 MiB, while table formats allow 200 requests. For sharing,
choose **HAR (sanitized)**. **HAR (with sensitive data)** asks before copying
and offers the sanitized version instead. Other clipboard formats, including
cURL, Raw HTTP and CSV, are unredacted. Use Export CSV for the redaction dialog.

**Create collection…** opens a six-step draft from selected captures, or from
all captures under a domain/App through its sidebar context menu:
**Scope → Endpoints → Variables → Structure → Examples → Done**. Back keeps
draft edits; Cancel/Escape discards them. Nothing is written before Create,
and creating never sends requests.

Scope excludes static resources, tunnels and network failures by default;
HTTP 4xx/5xx responses remain available. Endpoints groups identical methods
and origins using whole numeric/UUID path segments as parameters. Other slugs
stay literal. Edit `:name` templates, Split or Merge to correct the inference.
Variables creates host/path variables in a new or existing environment and
extracts Authorization, Cookie and API-key headers. The default storage is a
local **Current value**, not an exported shared value; **Vault** encrypts and
restricts the value to its captured hosts. **Leave in requests** explicitly
keeps the original header in library files. Identical Authorization across all
included requests is inherited from collection auth; other credentials remain
header references. Query/body secrets still need review before sharing.

Structure defaults to Path prefix; Host and Flat are also available. Rename
requests, edit their folders, drag them onto folders or before another request,
or use Move up/down. Examples initially selects the latest successful response
and one response per HTTP error status. Incomplete/binary/oversized responses
must be deselected. Done optionally opens an independent, unsaved **OpenAPI
draft** for review. Existing variable/Vault names with different values are
never silently replaced. If a collection write fails after dependency writes,
the wizard reports the retained environment/credentials and supports retry.

When a capture matches a saved request, its header shows **Saved: …**.
The popup offers **Open request** and **Save response as example**, without
sending. Matching uses method, scheme, host/port and complete path segments,
ignores query, and resolves the current environment. Ambiguous matches are all
listed. Saving keeps the saved request template, not expanded capture secrets,
and does not save unrelated edits in an open request tab.

Editing a capture and **Save to collection…** use the complete retained, decoded
request payload, not the Body preview. Repeated headers and query parameters
are kept; stale content encoding/length, transfer framing and the client's
connection headers (`Proxy-Connection`, `Proxy-Authorization`, `Keep-Alive`
and any header `Connection` names) are removed before sending decoded bytes. Incomplete or missing payloads, non-UTF-8 bodies,
request trailers and encrypted tunnels are explicitly refused rather than
silently converted to a different request. The text request editor does not yet
provide arbitrary binary capture editing. A single `Authorization: Bearer …` or
`Basic …` header moves to the draft's **Auth** tab when the tab sends exactly
the same value again; any other form stays a header.

## Rules

Right-click a captured header, URL parameter, status code or value in a JSON
body and choose **Change to…**. Type the new value and press Enter: the rule applies to new
requests for the same host and path. If the captured URL includes a port, the
rule matches that full URL, including the port and query. **Only when it is …** keeps other values
unchanged; clear it to replace any value. A likely secret is never stored as
the old value, so any value is replaced.

**Change it in every item of the list** changes that field in each item, whatever
their number. Right-click the response time and choose **Delay…** to slow
the response down. **Edit body…** in a text body that is not JSON replaces all
of it.

**Edit JSON…** opens the whole body in a code editor. Saving keeps only the
fields you changed, so the others still come from each message. Adding or
removing a field, or a list item, saves the whole object or list around it.

A captured body shows changes as a diff does: the original line struck out
above the changed one, and what **new requests** get below. Headers,
parameters and the JSON tree show the same on one line. The request list
marks a row a rule changed with the blue rules icon; hover it for the fields.
**Restore original** in the same menu stops changing it. The
original values are kept in memory only: saved sessions and exports do not
have them. All changes to one host and path share one rule, listed in
**Settings → Rules**; **More conditions…** continues in the form below.

**Forward to…** in a captured request's menu sends it to another server, such
as one on your computer, while the client keeps using the site's address.
Choose the whole host, a folder or the exact address (including its query), then type a port, a host
or a URL: `3000`, `localhost:3000/api`. A folder with the same name in both
addresses is chosen for you, and the dialog shows the resulting address. The
server receives the site's `Host` header unless you clear **Keep the original
Host header**. When it redirects to its own address, the client is sent to
the site's address instead; redirects to other hosts, such as a sign-in
service, are untouched. A narrower rule goes before a wider one. **Stop
forwarding** in the same menu turns the rule off. An HTTPS site must be
decrypted for its requests to be forwarded: on an encrypted `CONNECT` row,
**Forward to…** explains this and offers to decrypt that host. Then reload
the page and right-click the request itself.

**Rewrite…** in the request's menu opens the form, filled in
with the host and path.
Check the scope: it adds an exact condition for eligible scalar or header
values, but omits detected secrets. Removing that condition matches other
values too.
Enter in the new value saves the rule. Open the draft in **Settings → Rules**
for more actions. Tab accepts a suggestion in the form or YAML.
Switch to **YAML** to share a document or paste one and review it visually.

Preview the selected exchange or try the draft on capture history. The trial
uses recorded responses, sends nothing and skips waiting for delays. It cannot
predict how a server would respond to a changed request. An unavailable body
can leave a result unknown. `note` and `color` are for search only.

```yaml
when: request.host = example.com
then:
  - set:
      request.header.X-Debug: "1"
  - if:
      - request.path = /users
      - response.json.data[0].name = david
    replace:
      response.json.data[0].name: lucy
```

`when` gates the rule. `if` gates one action. All lines in a list must
match. Use `NOT`, `AND`, `OR` and parentheses within a line. `:` searches
text ignoring case. `=` matches exactly. A host excludes subdomains;
`*.example.com` matches only subdomains. Paths exclude queries. Numeric
fields such as `response.status` also accept `<`, `<=`, `>` and `>=`.

`set` adds or overwrites a header or a URL parameter such as
`request.query.page`; quote its value. Both also change `response.status`
(200 to 599) and the whole text of `request.body` or `response.body`. A
status of 204 or 304 sends no body. `replace` skips missing fields. In a
`replace` path `[*]` stands for every item of a list, as in
`response.json.orders[*].state`; conditions need one item. To change
only a matching name in the first item of a request array, use
`if: request.json[0].name = jack` with `replace` targeting
`request.json[0].name`. `request.json` or `response.json` alone is the
whole body. JSON indexes start at zero and comparisons preserve type and case. Replacing
an object removes any previous fields omitted from the new object. Keep
quotes around strings that look like numbers. `delay: 2s` delays the
response. Response conditions cannot change an already sent request.
Malformed JSON and streamed bodies are left alone. Rules are stored in
plain text in `rules.json`; use test values.

**Settings → Rules** lists every rule in the order they are tried: each
scenario's rules under its name, then the ones that are always on. A row says
which requests the rule takes, what it does to them, and how many it changed
since launch (changing what it matches or does starts the count again). Its
check box turns the rule off. A scenario that is off shows its name alone;
click the name to open it. **Manage → Debugging rules…**,
a request's **Tools** menu and the Breakpoints and scenario
chips lead here too.

**New rule** asks what the rule is for: forward, change content, return a local
file, block, delay and slow network, breakpoint, or run a script. The form
beside the list then has only the fields that kind needs. **Add condition**
narrows the requests by method, app, header, GraphQL operation or the way the
URL is matched, and **⋯** has the rest, such as a name, a color or a path
rewrite. In **Change content**, the address takes a host, a path, or a folder
ending in `*`.

Click a rule to edit it. **Save** (Ctrl/Cmd+S) applies it to new requests only,
without restarting capture, and closes the form. A failed save leaves the
running rules unchanged and the form open; **Cancel** or leaving the page
discards unsaved edits. Right-click a rule to move it up or down within its
group or to delete it. The deletion notice offers **Undo**. A filter field
appears once there are ten rules.

**Test a request** above the list takes a URL, optionally after a method, then
an app after `@` and headers after `;`
(`POST https://api.example.com/v1/orders @ Google Chrome; X-Env: staging`; GET
and https otherwise). The rules that
would act on it are numbered in the order they act: the first matching request
breakpoint (after every matching Script rule), then the Map or Block rule that wins, then the first matching
response breakpoint for a response from upstream, matched against the URL a
Map Remote rule sent it to. The other rules fade. Clearing the field brings the list back. Testing
uses saved rules and the current Breakpoints switch, sends nothing and does not
read response files or run scripts.

Rules live in `~/.vscroxy/rules.json`. Enabled Map Local, Map Remote and Block
rules apply in order, first match wins. Breakpoints match independently at their
request/response phase and also require the toolbar's **Break** switch. A rule
applies when every condition it sets holds:

- **URL** (`match`, read as `matchMode` says): **Contains** (the default) is a
  literal part of the full URL. **Wildcard** (`"wildcard"`) is the whole URL,
  `*` for any text and `?` for one character; the scheme may be left out, so
  `*.example.com/v1/users/*` matches `https://api.example.com/v1/users/42`.
  **Regex** (`"regex"`) is a Go regular expression found anywhere in the URL;
  anchor it with `^` and `$`.
- **Method** (`method`): the exact method.
- **Apps** (`apps`): the client's executable name, as in the ignore lists:
  `Google Chrome*` matches every Chrome helper. A Windows `.exe` suffix is
  optional and names ignore case, so `chrome` and `chrome.exe` match each other.
- **Headers** (`when`): request headers the rule needs, each `present`, or with
  a value that `equals`, `contains` or `matches` (a regular expression). With
  several values, one is enough; names ignore case.

A response breakpoint looks at the request as it was sent upstream, after a
Map Remote rule changed its URL. An invalid regular
expression is refused when the rule is saved. `disabled: true` turns a rule
off.

**Breakpoint templates** keep a message you edit often. At a pause, edit it and
choose **Save as template…**; at a later pause of the same phase, pick it from
the template menu next to it to fill the dialog, then continue as usual. A
request template replaces the method, headers and body; a response template
the status, headers and body. Neither changes the paused URL. Saving under an
existing name replaces that template, and the menu's **Delete** removes one.
They are kept in `~/.vscroxy/breakpoint-templates.json`. A body the dialog
cannot edit as text is kept as it is.

**Scenario** groups rules that change traffic into named cases such as a local
login, an empty account or a server error. While rules act, the status bar says
how many. Open it and choose **Save as scenario…** to name the ones you
want to switch together; the same menu then switches between scenarios, and
**×** beside the name turns the scenario off. While a scenario is on, new
changes and forwards made from captures join it. A change made before stays
in the rule that has it. A rule's own form also has a scenario field. At most
one named scenario is active. **No scenario** leaves only the rules that are
always on. The active scenario comes before those: its rules are tried first,
and a field it changes keeps the scenario's value. Switching never changes the
rules' own check boxes. Breakpoints do not belong to scenarios. Use the
**Breakpoints** switch in the traffic toolbar to enable or disable pausing.

Selection lives in the same `rules.json` snapshot (`scenario` and matching
`scenarioActive` fields on every member), not a second settings store. Mixed
selection states and multiple active groups are rejected on load/save/apply.
Changes affect new requests, never an in-flight response. Captured **Applied**
evidence includes the scenario that actually won, so later switches do not
rewrite its provenance. Map Local, Map Remote, Block and Script rules can belong
to a scenario, as can content changes and network conditions.

**New rule → New scenario…** groups rules that are always on now. On the
Rules page, the switch beside a scenario turns it on, and its **⋯** renames it,
rebuilds one made from a collection's examples, ungroups its rules, or deletes
it with its rules and the mock files only they answer from.

```json
[
  {"type": "map_local", "match": "/missing", "target": "/tmp/mock.json"},
  {"type": "map_remote", "match": "http://example.com/api", "target": "http://127.0.0.1:8081"},
  {"type": "block", "matchMode": "wildcard", "match": "*.telemetry.example.com/*", "apps": ["Google Chrome*"]},
  {"type": "map_local", "matchMode": "regex", "match": "/v1/users/\\d+$", "target": "/tmp/user.json",
   "when": [{"name": "X-Env", "op": "equals", "value": "staging"}]},
  {"type": "break", "match": "/checkout"},
  {"type": "break_response", "match": "/v1/orders"}
]
```

- `map_local` answers from a file, without calling an upstream. Optional `status`
  and `headers` customize the response; connection headers are removed and length
  is recalculated. `delayMS` waits before answering, from 0 to 60000 ms, and is
  shown in the rule's actions and the table's timing. A file up to 8 MiB is
  buffered; a larger file is streamed from disk with its full `Content-Length`,
  so serving a big fixture does not load it into memory or fail. The table
  keeps a 64 KiB preview of a streamed file and says the body is incomplete.
  The rule editor shows a text file's **Body** and **Save rule** writes edits
  back to it. If the file changes on disk, reopen it before saving. Save or
  undo body edits before switching files. A typed body with no file gets one in
  `~/.vscroxy/mocks`. Binary files and files over 8 MiB are edited outside.

  A Map Local answer still pauses at a matching `break_response` breakpoint
  while breakpoints are on: the inspector shows the file's status, headers and
  body, and an edit, an abort or a drop applies before the client receives it.
  A `target` that is a folder answers with the file at the request's path inside
  it, after removing `pathFrom` (`/api/users/42.json` with `"pathFrom": "/api"`
  reads `users/42.json`); a path ending in `/` reads `index.html`, `..` cannot
  leave the folder. When a browser opens a page the folder has no file for, such
  as `/user/1` in a single-page app, the answer is the folder's own `index.html`.
  This needs a `GET` or `HEAD` that accepts `text/html` and a name without an
  extension, under `pathFrom` when that is set. It also covers pages the server
  answers itself, such as a sign-in address, so give those a narrower rule above,
  or set `noFallback: true` (clear **Answer pages without a file with index.html** in the editor). Any other
  missing file leaves the request to the server, untouched
  by the rules below. The request test cannot tell whether a file exists, so it
  numbers a folder rule as acting.
- `map_remote` sends the request to the `target`'s scheme, host and port,
  keeping the path and query; the table keeps showing the URL the client asked
  for. `pathFrom`/`pathTo` rewrite a path starting with `pathFrom` to start with
  `pathTo` (`/v1/` → `/api/v1/`); a path in `target` then goes in front, and a
  query in `target` replaces the request's. `keepHost: true` sends the client's
  Host header instead of the target's, for servers that serve several sites
  by name. WebSocket handshakes follow the first matching Map Remote rule too,
  as `ws` or `wss` to match the target; Map Local and HTTP breakpoints do not
  act on WebSockets. Message scripts and `break_message` run after mapping.
  Inside a CONNECT tunnel (HTTPS and most WebSockets) the
  proxy first connects to the original host to copy its certificate. When that
  host cannot be reached and an active Map Remote or Map Local rule could
  match it, the proxy answers with a certificate it generates for the host
  instead, so a host that exists only in a rule (`https://shop.dev.invalid`)
  works too. Requests on that host no rule maps then fail with 502. A host no
  such rule could match still fails the CONNECT. A regular expression counts
  for every host unless it starts with a literal one (`^https://api\.test/`).
- `block` does what its `block` field says: nothing (the default) answers
  `403` without contacting the server; `"drop"` closes the client's connection
  without an answer, as a network failure would, and the row shows it failed
  (clients may retry a GET); `"hide"` proxies the request as usual but keeps it
  out of the table, and no rule below it acts on it; `"refuse_hide"` is
  **Block and hide**: it answers `403` and also keeps the row out of the table.
  With `apps`, wildcards and regular expressions this is also the place for a
  block list that the ignore lists, which match only hosts and apps, cannot
  express.

  A Block rule also acts on a WebSocket handshake. Refuse answers `403` before
  the upgrade, so the client's `Dial` fails; drop closes the connection; hide
  lets the connection upgrade and exchange messages but publishes no row; block
  and hide does the same as refuse and leaves no row. A blocked handshake that
  is shown appears as a `WS` row with the status the rule answered.
- `break` pauses the request until you decide, and `break_response` pauses
  the response (see below). `break_message` pauses complete WebSocket data
  messages, with `direction` empty for both, `"in"` for server → client, or
  `"out"` for client → server (see [message interception](#websocket-message-interception)).

**Settings → General → Reload configuration** rereads the file. A missing
file means no rules.

A captured flow's **Tools** context submenu matches its exact URL, including
the query, and its method (GET for a WebSocket handshake). A mock for
`/?page=1` does not answer `/?page=12`. **Mock this response** copies the complete
response to `~/.vscroxy/mocks/`, retaining status and response headers (except
wire framing, compressed-body metadata and stale validators). Binary and spilled
bodies are supported up to 8 MiB; missing/partial bodies and stream previews are
rejected. Review captured headers for secrets before sharing the rule. Canceling
an unsaved mock removes its file; deleting a saved rule keeps its file for reuse.

A saved request's example can answer too. **Mock** beside an example in the
Examples tab opens a Map Local rule in Tools that answers with it; it applies
once saved. **Mock “…” from examples** in a collection's or folder's menu makes
every example under it a rule of a scenario named for its path: an offline
mock of the collection, switched on in the scenario menu. A mock matches the
example's URL with the variables it sees now filled in, as a regular
expression: an unknown `{{variable}}` or `:name` segment matches one path
segment (a `{{baseUrl}}` at the start matches any scheme, host and base path),
and any query matches. Of the examples a request answers the same way, the
first answers by default and the others when the request sends
`X-Mock-Response-Name` with the example's name, as Postman's mock servers read
it. **Rebuild scenario “…” from examples** replaces the scenario's rules and
the mock files they used, in the same place in the list, keeping it on or off.

**Start mock server** in a collection's menu serves the collection's examples on
`http://127.0.0.1:<port>`, a free loopback port; the menu then offers **Stop mock
server at** that URL, and a notice shows it. The server does not go through the
proxy, so a front end only changes its base URL. Unary gRPC examples under the
same collection are served on a second loopback address, shown in a notice; each
example's body is the response message and its status is the gRPC code (0 or an
HTTP 2xx is OK, 1–16 is used as the code, 404 becomes NotFound, 503 Unavailable).
An example's **Delay** field waits that many milliseconds before answering, up
to one minute. Desktop control can start a mock with a per-second rate limit and
an injected error share/status/body (`mock.start`). Each example answers at the
method and URL it was saved from: `{{variables}}` in the URL are filled from the
collection's environment, a `:name` or `{{name}}` path segment matches any one
segment, and the query is ignored. A request with no matching route gets 404.
Within a route, the example is chosen by the request:

- `X-Mock-Response-Name` with the example's name;
- `X-Mock-Response-Code` with a status code, which picks the first example with
  that status;
- `x-mock-match-request-body: true`, which answers only from examples whose
  request body equals the request's body, after variables are filled in. A body
  no example has gets 404.

A name beats a code, and a name or code no example has falls back to the first
example. The server answers from the examples as they were when it started, so
restart it after editing one. It stops when you choose the menu item again or
quit the app.

## What did TLS protect?

Open **Insights → TLS** on a decrypted HTTPS request. Compare the two links:
the client gets a certificate from the proxy, which decrypts the message and
encrypts it again for the server. Each link negotiates its own TLS version,
cipher suite (how it protects bytes) and ALPN (which protocol runs inside,
such as `h2` for HTTP/2). SNI is the site name the client sent, often absent
for an IP address. Compare the issuers in the chains, shown site first. A
trusted root usually stays in the trust store rather than traveling on the
wire. The view keeps summaries of up to eight certificates per link. It flags
expired and self-signed certificates and distinguishes skipped verification
from checks an outside client may have made privately.

Send the same URL from the editor with decryption off. The editor still sees
its own handshake with the site, but the proxy only forwards bytes. Open the
**CONNECT** row to see what the proxy saw: the tunnel destination and, when
available, the opening ClientHello's name and offered protocols. An offer is
not a selection. With Encrypted ClientHello (ECH), the outer name can hide the
real site. No readable hello does not establish that the tunnel used TLS.

## Why is my traffic missing?

Check **Insights → QUIC & HTTP/3**. A response with `Alt-Svc: h3=":443"`
advertises another route for a later request. It does not prove a switch.
This proxy receives TCP only. TCP delivers bytes in order and retries losses.
UDP sends independent packets. QUIC builds encrypted, reliable streams on UDP,
so HTTP/3 traffic does not reach the proxy.

In **Connection diagnostics → Actual traffic**, compare the same host and
port after reconnecting. If nothing appears, set the proxy inside the app
in case it ignores system settings, or try HTTP/2 for one request. A CONNECT
alone proves a tunnel was requested, not that the app used HTTP/3. If the
client rejects TLS, check whether it uses its own trust store and add the
proxy root there for testing. A client pinned to a particular certificate or
key may still refuse it. Use an inspection-enabled test build or keep the
connection tunneled.

## Connection diagnostics

The app's own log is `~/.vscroxy/logs/vscroxy.log`, rotated at 5 MiB with five
files kept. It records startup and errors shown in notifications, never request
contents. Errors and warnings stay on screen until dismissed, with the raw error
under the sentence; other notifications fade after a few seconds.

Open **Manage → Diagnostics** to find out why traffic is missing. You can
also reach it from the
command palette, **Diagnose capture…** in the empty list, **Diagnose…** in client
and device setup, and **Explain** on a failed exchange. Choose the client (This
Mac, Phone or tablet, One process) and an HTTP(S) target URL; five steps are
checked in order: **Listener**, the client's proxy (system proxy, device access
or the process itself), **Certificate**, **HTTPS decryption** and **Actual
traffic**. The first failing step opens with its details, and its fix is the
highlighted button. Certificate trust is only checked for this Mac; for a phone
or a process it is not verifiable here and Actual traffic shows the outcome.

Traffic evidence matches the target's scheme, hostname and port (default ports
are equivalent), not its path, and counts only live traffic from any client, not
imported sessions. **Inspect #N** opens a hidden record in a new view without
erasing existing filters. An absent record is not a confirmed failure; ignored
traffic is proxied without being retained. Nothing changes until a fix button is
pressed: opening or re-checking does not restore an interrupted system-proxy
session, change proxy settings, install a CA, send requests or expose a LAN
listener.

Select **Connection** in a captured exchange's detail to inspect and copy its
connection log: DNS lookup, TCP dial attempts, upstream/client TLS handshakes,
connection reuse, ALPN and the upstream certificate's SANs and expiry. An
**Upstream** event records the host rule, bypass entry or PAC result, and every
failed candidate before a fallback; proxy passwords are never logged. The log
explicitly distinguishes verified certificates from verification skipped by the
debugging proxy. It is a capture-time snapshot with at most 64 connection events,
not a packet trace; a reused connection includes its setup history.

Transport failures appear as **Failed** and are included in **Errors**. A
successful CONNECT can still be followed by a failed TLS handshake: its original
status is retained, while the log identifies the failed stage and underlying
error. A client-side TLS error suggests checking that client's CA trust or
certificate pinning; it does not prove either is the cause. Logs and failure
details survive saving/reopening a session; older/imported sessions may have no
connection history. Review hostnames, addresses and certificate details before
sharing logs.

For a transport failure, **Explain** in the detail header opens Diagnostics on
that exchange, with Actual traffic expanded: the recorded stage and raw error,
possible causes (not confirmed), and stage-specific checks.
Client and upstream TLS failures have different guidance; unknown stages do not
guess a cause. **Copy diagnostics** combines the request, recorded status, error,
guidance and available connection log, even for a session with no log. The
existing **Copy connection log** action still copies only the original log.
Explanations are local guidance: opening them does not retry requests, change
certificate trust or send diagnostics to an external service. Review URLs,
addresses and raw errors before sharing the copied report.

## Breakpoints

Turn on **Breakpoints** in the capture toolbar or from the notice after saving
a breakpoint. A checked rule marked **Breakpoints off** waits for that switch.
A request matching a `break` rule pauses
with its method, URL, headers and body. A response matching `break_response`
pauses with its status, headers and body; the response script, when there is
one, runs first. Repeat a header name on separate lines to keep multiple values
(for example, `Set-Cookie`). Invalid method/URL/status/header edits are reported
inline and cannot be applied.

- **Apply & continue** sends the edits. Body edits use decoded bytes and remove
  stale content-encoding, digest and framing headers: the editor deliberately
  drops `Content-Encoding` instead of recompressing, so the bytes sent are the
  bytes shown, with `Content-Length` set from them. Unchanged bodies retain
  their original bytes and encoding, including header-only edits.
- A body up to **4 MiB** is editable. A larger body, or a binary/non-UTF-8
  body, is never passed through the text editor: **Replace body from file…**
  sends the chosen file's bytes unchanged (again as identity bytes, with a
  fresh `Content-Length`) and **Save body to file…** writes the decoded body,
  or the raw bytes when it could not be decoded, for editing outside vscroxy.
  Capture reads only the editor's share of a body kept on disk; saving and
  replacing stream the rest without holding two full copies in memory.
- **Continue original** discards edits in the dialog and preserves the message
  as it reached that breakpoint, including any earlier script changes.
- **Abort** answers with the selected `502`, `429` or `503` status. Escape or an
  outside click does not abort a live exchange.
- **Drop connection** closes the client's connection without any answer, as a
  `drop` block rule does. The exchange still appears in the list.

**Raw** switches the dialog to the whole message as HTTP text: the start line,
the headers, a blank line and the body. Leaving the raw view reads the text back
into the fields. A start line without a method and URL (or, for a response,
without a status) keeps the raw view open and says what is missing; the fields
keep their last good values. The body after the first blank line is kept byte
for byte.

A request's query string, and a body sent as `application/x-www-form-urlencoded`,
show as tables of rows, like the request editor's parameter tables. **Apply &
continue** preserves the original bytes of each part unless you change its rows.
Editing the form leaves a signed query untouched. An edited table is encoded in
row order with repeated names, skipping unchecked and empty rows. A query or
form that does not decode stays as text.

Binary, undecodable and text bodies over 4 MiB are preserved byte for byte;
their headers can still be edited, and the file actions above replace or save
the body. The limit applies to the pause dialog only: scripts read bodies up to
8 MiB. Streamed exchanges do not offer body breakpoints. The dialog shows the
pending count; queued pauses appear in turn.

**Continue after** sets how long an unanswered pause waits before it continues
unchanged: 30 seconds, 1, 2 (the default), 5 or 10 minutes. The choice is saved
with the settings and applies to pauses that begin after it changes. **Turn off
breakpoints and continue all** releases all waiting pauses unchanged, including
the one on screen. Expired queued dialogs are skipped. If the open pause expires,
the dialog closes and a notice says its edits were not applied.

The flow's duration is the exchange's, not the time you spent at the
breakpoint.

## Scripts

Rule scripts change requests and responses with JavaScript and the same `pm`
API as request scripts. **Rules → ⋯ → Scripts** lists them, with the hooks each
defines and how many rules run it; the chosen one is edited beside a
**Console** of what it printed and the errors it hit as its rules ran (the last
500 lines). **Insert snippet** adds common code. **Save** (Ctrl/Cmd+S) applies
to new requests or the next WebSocket message. Each script is a file under `~/.vscroxy/tools/scripts/`
(`Name.js`) that can be edited by hand or kept in Git; **Reload configuration**
reads them again. A script that does not parse is marked in the list and the
editor: Script rules skip it; Code Mock rules return a local 502.

A rule script is an ES module: it exports its hooks and may `import` the
built-in libraries and addons. vscroxy converts it with esbuild before running
it, so newer syntax (optional chaining, `??`, object spread, class fields)
works, and errors name the line as you wrote it. Top-level `await` is not
supported; await inside the hooks.

A **Script** rule in **Settings → Rules** runs one script on the traffic it
matches (URL, method, apps, headers and scenario, as other rules). For HTTP,
every matching Script rule runs, in order, before breakpoints and the Map and
Block rules, each seeing what the ones before it changed. WebSocket message
hooks instead match the post-Map Remote handshake URL and run before message
breakpoints, as described below.

```js
import _ from "lodash";

export function onRequest() {
  pm.request.headers.upsert("Authorization", "Bearer " + process.env.API_TOKEN);
  pm.request.url.query.upsert("debug", "1");
  pm.variables.set("startedAt", Date.now());
}

export async function onResponse() {
  console.log(pm.response.code, Date.now() - Number(pm.variables.get("startedAt")), "ms");
  if (pm.response.code >= 500) {
    pm.response.code = 200;
    pm.response.setBody({ ok: true });
    pm.response.headers.upsert("Content-Type", "application/json");
  }
}
```

- `onRequest` edits `pm.request` (method, URL, headers, raw body) before it
  goes upstream; `onResponse` edits `pm.response` before the client gets it:
  assign `pm.response.code`, change `pm.response.headers` (`add`, `upsert`,
  `remove`), and `pm.response.setBody(text or object)`. Either may be `async`.
- `pm.variables` belong to one exchange, from its `onRequest` to its
  `onResponse`, across every script that runs on it. `pm.globals` is shared by
  all rules and saved; `pm.environment` reads the active environment and is
  read-only here. `process.env` reads the system's environment variables.
- `pm.vscroxy.mark(color, strike)` colors the capture row and optionally
  strikes through its path. `color` is one of `Red`, `Orange`, `Yellow`,
  `Green`, `Blue` or `Purple`; an unknown name fails the hook. A rule's
  **Mark color** applies the same way to every row it acts on, and a later
  rule or script replaces an earlier color.
- `pm.sendRequest` goes straight to the server, not through the proxy, so a
  script's own rule never matches it; it waits up to 30 seconds.
- `import CryptoJS from "crypto-js"`, `import _ from "lodash"`,
  `import moment from "moment"`, `import cheerio from "cheerio"`,
  `import xml2js from "xml2js"` and the other Postman sandbox modules load
  the built-in libraries; `require(...)` also works.
- Bodies up to 8 MiB are handed to the script; a larger body is left out and
  stays as it is. A binary or still-compressed body has no text form:
  `pm.request.bodyBase64()` and `pm.response.bodyBase64()` read its exact bytes,
  while the text accessors and text edits do not apply. Streaming and SSE
  responses skip `onResponse`.
- Each hook has ten seconds of CPU-bound run time; time spent waiting on
  `pm.sendRequest` or a timer does not count. One that fails or times out
  leaves the exchange as it was, is counted in the status bar and shows in the
  Console.

### Code mocks

**New rule → Run a script… → Answers by itself** (a Code Mock) answers matching HTTP requests
with JavaScript instead of contacting their original server. Choose a script,
or choose **New script** for an `onMock` template, then **Edit script**. Save
both the script and the rule. The script's actions also offer **New Code Mock
rule**, and a capture's **Tools → Code Mock…** starts a rule for its URL.

```js
export function onMock() {
  const input = pm.request.body.raw ? JSON.parse(pm.request.body.raw) : {};
  const missing = pm.request.url.query.get("missing") === "1";
  pm.response.code = missing ? 404 : 201;
  pm.response.headers.upsert("Content-Type", "application/json");
  pm.response.setBody(missing ? { error: "Not found" } : {
    id: 42, name: input.name || "Ada", path: pm.request.url.getPath()
  });
}
```

- `onMock` starts with an empty 200 response. It reads a **read-only**
  `pm.request` and builds `pm.response` with the same `code`, `headers` and
  `setBody` API as response scripts. An `async` hook and local addons work.
  Only `onMock` runs for a Code Mock rule; its `onRequest`/`onResponse` exports
  do not. Normal matching Script rules still run before the response rules.
- Code Mock shares first-match order with Map Local, Map Remote and Block.
  It supports the same URL/method/app/header/scenario conditions. A local
  answer skips upstream response scripts and response breakpoints, just like
  Map Local. Disabled or inactive rules do not intercept requests.
- Missing/broken scripts, exceptions, timeouts and invalid output return a
  local **502**, never an upstream fallback. Exception details stay in the
  Scripts Console, not in the client's response. `pm.sendRequest` is
  unavailable in `onMock`, including from addons.
- Input must be complete, uncompressed UTF-8 text of at most **1 MiB**;
  oversized/streamed input returns **413**, binary/compressed input **415**.
  Generated bodies are at most **1 MiB**, headers **64 KiB**, status **200–599**.
  Connection/framing and Content-Encoding headers are removed, length is
  recalculated, and HEAD/204/205/304 responses send no body. The existing
  ten-second script execution budget applies; this is not a memory sandbox.
- HTTPS needs inspection enabled for that app/host and the client to trust
  vscroxy's CA. A potentially matching Code Mock host uses a generated
  certificate **without first connecting upstream**; unmatched requests dial
  upstream on demand. Such connections negotiate HTTP/1.1. Bypassed tunnels
  and WebSockets are not code-mocked.
- Scripts live in `tools/scripts/*.js`; rules, scenarios, renames, reload and
  configuration export/import use existing storage. Environment variables
  are read-only; globals retain the existing saved-write behavior. Each
  exchange has a fresh JS runtime, but a Code Mock rule's `pm.mock.state`
  (get/set/unset/clear/toObject/replaceIn) persists in memory across requests
  for as long as the app runs. It is not shared with other rules or saved to
  disk, and the JS runtime is still not a Postman mock-server runtime.

This is vscroxy's native proxy-rule API, **not** Postman's Node.js mock-server
runtime or its `pm.mock.matchRequest`/`sendExample`, `pm.state` or datasets APIs.
For static saved responses, continue using Examples and Map Local.

### Addons

**Addons** are your own modules for request and rule scripts. Open **Rules →
⋯ → Scripts → Addons** to edit them. Each is a file under `tools/addons/` (`name.js`)
in the project folder, or in `~/.vscroxy/tools/addons/` without one. An addon is an ES module like a rule script: what it exports,
rule scripts and other addons import `from "name"`, and request scripts, which
stay Postman's CommonJS, get with `require("name")` (a default export is at
`.default`). An addon written as CommonJS, with `module.exports`, works too.
An addon can import the built-in libraries and other addons; it runs once per
script run, so state does not carry between exchanges. The list says how many
scripts import or require each. Names cannot be a built-in library name. A name
may have folders, as a team package does: `@team/pkg` is
`tools/addons/@team/pkg.js`, and `pm.require("@team/pkg")` loads it. Each part
of the name follows the script name rules. Configuration export includes them.
`vscroxy-cli run --addons DIR` loads the same addons for headless runs, folders
included, so `pm.require("@team/pkg")` works there too.

```js
// addons/sign.js
import CryptoJS from "crypto-js";
export const sign = (text, key) => CryptoJS.HmacSHA256(text, key).toString();

// a rule script
import { sign } from "sign";
export function onRequest() {
  pm.request.headers.upsert("X-Signature", sign(pm.request.body.raw, process.env.SIGNING_KEY));
}

// a request script
const { sign } = require("sign");
```

## Bodies

The Body tab shows the response or the request, as **Pretty** text, as a
**JSON** tree with collapsible objects and arrays, or as a **Hex** dump with
offsets and text. Pretty is a read-only, selectable code reader with line
numbers, wrapping and JSON highlighting/formatting. **Find in text…**, or
Cmd/Ctrl+F while reading, highlights matches without hiding surrounding lines;
Enter / Shift+Enter and the arrow buttons move between matches. Esc closes
search. JSON and Hex instead filter matching paths/values or hex rows, as their
search placeholders explain. The JSON tree preserves object order and exact
number spellings, including large integer IDs. Invalid JSON falls back to text.

Each side shows its content type and preview byte count. **Copy shown body**
copies retained preview text, not pretty formatting or warning text. Binary
bodies disable text clipboard copying; HAR/session export retains their bytes. Display
limits, incomplete transfers and missing spill files are separate warnings;
they remain visible in every display mode and are still included in comparisons.
An empty response for HEAD, 204 or 304 is explained as expected, not a capture
failure. Unsupported previews offer direct text and hex alternatives.

**Decode text…** in a captured Body pane's options, or **Decode selection…**
in a text reader's context menu, opens a local scratch decoder. Sent responses
also have a Decode button. A selection takes priority over the body; input is
limited to 64 KiB. Supports standard/URL-safe Base64 (binary output is shown as
hex), JWT header/payload, URL components, query values, and explicitly selected
Unix seconds or milliseconds (shown in UTC). URL query decoding treats `+` as a
space; component decoding does not. **JSON** pretty-prints a selected object or
array, **XML** indents a fragment while keeping namespaces, attributes and text,
and **Key-value** shows `a=b&c=d`, one pair per line, or `key: value` lines as a
table. **Base64 image** draws a decoded PNG, JPEG, GIF, BMP or WebP inline with
its media type and pixel size instead of hex. JWT decoding **does not verify
signatures, expiry, issuer or other claims**. Copy result copies only the decoded
preview (key-value rows as tab-separated lines; images have no text to copy);
neither decoding nor editing its scratch input modifies or sends a request.

Both captured sides have a **Cookies** tab, separate from the request cookie
jar. Request Cookie pairs and response Set-Cookie lines preserve duplicate
names. Response details include Domain, Path, Expires, Max-Age, SameSite,
Secure, HttpOnly and Partitioned; missing attributes are not inferred from the
live jar. Values are masked until explicitly revealed, and changing captures
resets reveal. Sent responses use the same parsed, masked view. Invalid cookie
headers are counted with a warning; Raw/Headers retains the original evidence.

**Query JSON…** in either captured Body pane's options or a sent response's
format menu opens a read-only JSONPath/jq query over the complete retained body,
including a spill file, not just its preview. For JSON responses, switch
between **Pretty** and **JSON tree** beside the format menu. Expand or collapse
all nodes, or search for a path or value. Matches show their full JSON Pointer;
clearing the search restores the previous expansion. **JSONPath / jq** opens
the query panel beside the tree, or in its place in a narrow pane. Click it
again to return to the tree.
Run/Cancel work off the UI thread; closing or replacing the query discards old
answers. Editing a query clears its previous results. **Save** stores the name,
dialect and expression in `~/.vscroxy/queries.json` (versioned, at most 200,
unique names); the menu loads a saved query and **Delete** removes the selected
one. Copy results never modifies or sends the source.

- **JSONPath** uses a bounded OjG/Goessner dialect, not RFC 9535. Supports `$`,
  property/index selection, slices/unions, wildcards, one recursive descent,
  and boolean/comparison filters on singular `@` paths, including `=~` regular
  expressions, `in` lists and `length()`. `size()` is not available; use
  `length()`. Returns an array of matches, including `[]`. Filter arithmetic,
  other functions and root references are disabled. Selections preserve large
  integers; filters require signed 64-bit integers and reject mixing floats
  with integers outside ±2^53 (use jq).
- **jq** uses gojq with selection, pipes, constructors, comparisons, `select`,
  `map`, `length`, `keys`, sorting/grouping, common type filters and bounded
  streams. Results are newline-separated JSON values; an empty stream is
  labeled explicitly. Integers retain arbitrary precision; decimal/exponent
  arithmetic uses float64. This is not a shell or the full jq CLI: modules,
  definitions, updates, multiplication, binary subtraction, formats,
  interpolation, reduce/foreach, environment and external input are disabled.
- Limits: strict UTF-8 JSON with unique object names, 1 MiB input, 4096-byte
  expression, 2 MiB output, 4096 results, depth 64, 16384 nodes per value,
  1024-byte numbers, 100000 work units, and a one-second execution budget.
  Invalid, incomplete, unavailable or oversized bodies report an error rather
  than silently querying partial evidence. All errors discard partial results.

**Auto** is the default: images/HTML use Preview, explicit protobuf/gRPC uses
Protobuf, SSE and OpenAI-style chunk streams use Merged stream, the structured
types below use their named view, other binary bodies use Hex, and text/JSON
uses Pretty. Sent responses also offer Auto, Raw, Hex, Pretty, and the
structured view when applicable. A manual mode is remembered for that body's
media type, so the next JSON, CSS or image body opens the way the last one was
read; **Auto** still follows the content type.

Image previews check the declared size before decoding, because a PNG, GIF,
BMP or WebP header alone can ask for a canvas of many gigabytes. More than 16
megapixels (or a size that overflows the pixel count) is refused with the
declared width×height and the limit; **Show as text** and **Show as hex** stay
available, and the captured bytes are unchanged.

JavaScript and CSS bodies offer **JavaScript** and **CSS** views that re-indent
the captured text without changing its tokens, and Markdown offers a rendered
**Markdown** view. **Merged stream** joins an SSE or newline-delimited
OpenAI-style stream into its content, noting the finish reason; a stream
without OpenAI chunks becomes a readable event transcript. The captured bytes
stay available through Raw, Hex and export.

The proxy forwards responses without a known length as bytes arrive, including
chunked NDJSON. Capture keeps the body as it passes and publishes the HTTP row
when it ends. A matching response script or breakpoint still buffers the body
for editing up to the usual size limit. If the server drops a response midway,
the client receives the original status and available bytes followed by a
transfer error. The inspector flags the incomplete body, and HAR puts the reason
in `response._error` separately from the retained bytes.

**Form**, **Multipart**, **XML** and **MessagePack** inspect complete retained
bodies off-thread, cached separately per capture side or sent response.
Content-Type parameters, including multipart boundaries, are preserved. Invalid
or incomplete data shows an error; it is not silently treated as a valid prefix.
Pretty/Raw and Hex remain available. Copy view copies the interpretation only,
never changing the captured bytes or a draft.

- Form fields keep original order, repeated names, raw encodings, and the
  difference between `flag` and `flag=`. `+` means space; `%2B` means `+`.
  The table truncates long cells for readability; Copy view retains full data.
- Multipart lists ordered parts, their names, original filenames, headers and
  byte sizes. Only safe UTF-8 text fields preview (at most 4 KiB); file,
  binary and transfer-encoded payloads never preview. **Save part…** writes one
  part's bytes to a file you choose, suggesting its filename. Transfer
  encodings are not decoded, and filenames are metadata, never filesystem
  paths to open.
- XML indents element-only content while preserving mixed content, CDATA and
  `xml:space="preserve"` subtrees. Prefixes, entities and attribute values
  are not rewritten. Use Raw when inter-element whitespace is significant.
  Only UTF-8 is supported; DTDs/directives and entity resolution are disabled.
- MessagePack keeps signed/unsigned integers exact. `$map` entries preserve
  order, repeated and non-string keys; `$binary` and `$extension` explicitly
  show Base64 bytes and extension tags (including timestamps). Nonfinite floats
  use a `$float` marker. This is a debugger notation, not round-trip JSON.
- Limits: 1 MiB source, 2 MiB rendered text, 256 multipart parts, nesting depth
  64 and 16384 nodes/fields. Parsing errors discard partial output. Large source
  bodies are still available through their existing Raw/Hex/export paths.

A body above 64 KiB is not held in memory: the capture core writes it to a
spill file under a temporary directory and the flow keeps the first 64 KiB
plus the file's path and the body's size. The Body tab, the diff, HAR export
and session save read the file back, and a replay sends it, so only viewing a
large body costs memory. The directory is removed when the app closes.

## Network conditions

The **Network** menu slows traffic to a preset: **2G**, **3G**, **DSL**,
**4G**, **Wi-Fi**, **5G** or **100% loss**. Each HTTP exchange selects its
conditions once before forwarding: later changes do not affect its upload or
download. Rates pace each body's wire bytes by direction (not aggregate
connection bandwidth); 0 means unlimited. Latency is one wait before forwarding,
including an empty request/response, not a wait per body or TCP packet. Waiting
can be interrupted by cancellation, body close or proxy shutdown. This applies
to HTTP, inspected HTTPS, SSE and inspected WebSocket messages; opaque CONNECT
tunnels are not affected. Local responses also use the download limit.
The table's buffered-response time includes an estimated paced download;
upload and latency are not counted twice. The timing waterfall remains the
measured proxy timeline and excludes downstream delivery. **Off** leaves
traffic alone.

A WebSocket connection fixes its conditions at the handshake. Every message
then waits the latency, is paced by the download rate (server to client) or
upload rate (client to server) for its own bytes, and a failing exchange drops
that message without closing the connection. The table shows it as a dropped
frame. This is per-message behavior, not per-TCP-packet behavior.

The failure percentage is honest about what it does: an HTTP request fails
before forwarding and records a connection error, and a WebSocket message is
dropped. Neither loses individual TCP/IP packets, so a client that retries or a
protocol that resends can recover. Clients may independently retry an
idempotent request after a disconnect. **100% loss** sets only the failure
percentage: every HTTP request disconnects and every WebSocket message is
dropped.

**Manage → Network → Custom presets…** saves up to 32 custom profiles with
separate download/upload bytes per second, latency in milliseconds and an
integer request failure percentage. Rates accept 0–1073741824 bytes/s, latency
0–60000 ms and failure 0–100%. Names are unique ignoring case; built-in names
are reserved. **Copy active conditions** fills the numeric fields without
changing the draft name. **Save & apply** validates and safely writes
`~/.vscroxy/network-presets.json` before applying; damaged, externally changed
or read-only files are left untouched. The standard **Reload** action reloads
this file too. Only custom profiles are saved; global conditions restart Off.
Deleting a preset requires confirmation and resets global conditions Off if
that preset is active. The shared menu lists saved profiles; the active chip's
close button also turns the global conditions Off.

**Manage → Network → Network rules…** opens the normal rule editor at a
Network conditions rule. URL, method, app, headers, GraphQL operation and
scenario matching work as for other rules. The first independently matching
rule replaces the entire global profile, including an all-zero profile that
explicitly selects Off; conditions are not merged. Map and Block winners are
selected separately, and a 100% failure disconnects before later steps. An
intermediate percentage in a rule preview means later steps assume that request
continues. Selection and the numeric conditions are snapshotted once per
exchange, so later edits or scenario changes do not affect it in flight.

Rules use the original URL before scripts and routing. A complete buffered POST
up to 1 MiB (including decompression) can match its verified GraphQL operation;
a streamed or oversized POST has no operation match, while a GET still uses its
URL query. Rules cover the same HTTP, inspected HTTPS, SSE and inspected WebSocket
messages as global conditions, not opaque CONNECT tunnels. Choosing a preset
in this editor copies its values; later preset edits do not update the rule.
Network rules are included in configuration import/export (the separate custom
preset list is not). The active-rule chip counts enabled rules in the current
scenario. Its close action saves all network rules disabled, including inactive
scenarios. **Off** does the same before clearing the global profile, and leaves
both rule state and global conditions unchanged if the rules cannot be saved.

A Network rule also applies to a WebSocket whose handshake URL it matches. The
rule preview says whether a percentage disconnects HTTP requests or drops each
WebSocket message; a 100% rule still lets later WebSocket hooks act, because
the connection itself stays open.

**Network → Upstream…** opens **Settings → Proxy → Upstream**; **Upstream off**
connects directly without erasing the default, host rules, PAC, bypass list or
credentials. The proxy stays off across restarts. Choose **Enable upstream** in
Network or in the Upstream settings card to use the saved configuration again.

### Upstream proxies

The upstream decides where captured and authored traffic goes next. Selection
is fixed: a bypass entry, then the first matching host rule, then PAC, then the
default upstream. A rule or the default may say `direct`.

- **Default** is one proxy address (`http://`, `https://` or `socks5://`) with a
  port, or empty for a direct connection.
- **Host rules** are one per line: a host pattern and an upstream.
  `*.internal.test` matches subdomains but not `internal.test`; add `:port` to
  limit a rule to one port; `*` matches every host; `direct` is a valid
  upstream. The first matching line wins; later lines do not run.
- **Bypass** entries are one per line, or separated by commas or semicolons: an
  exact host, `*.example.com`, a leading `.example.com` (the domain and its
  subdomains), a CIDR such as `10.0.0.0/8`, `localhost`, `<local>` (a host
  without a dot), or `*`. An optional `:port` limits an entry. CIDR and IP
  entries match IP literals; the app does not resolve a hostname to decide a
  bypass. Bypass wins over rules, PAC and the default.
- The proxy does not forward the client's hop-by-hop headers, including
  `Proxy-Authorization`, to the origin. Configure upstream credentials
  separately if another proxy requires authentication.
- **Credentials** are a username and password per proxy endpoint, with
  **Authentication** set to **Basic** or **NTLM**. HTTP and HTTPS upstreams
  receive Basic `Proxy-Authorization`, or for NTLM an NTLMv2 Type 1 → 407 Type 2
  → Type 3 exchange on the same connection before the tunnel or forwarded
  request proceeds. A proxy that offers `Negotiate` receives the same NTLM
  messages inside it. **Domain** and **Workstation** are optional NTLM settings;
  a username's `DOMAIN\user` or `user@domain` form supplies the domain when the
  field is empty. A plain HTTP request body through an NTLM proxy is buffered
  for the Type 3 resend, up to 8 MiB; a larger body fails with an error naming
  the limit, so use HTTPS, whose CONNECT tunnel carries the body without
  buffering. The handshake bound covers only the 407 rounds, so a slow origin
  response is not cut at 60 seconds. SOCKS5 uses RFC 1929 username/password and
  does not support NTLM. Kerberos/SSPI/GSSAPI single sign-on and proxy client
  certificates are not supported. Passwords are sealed in
  `~/.vscroxy/upstream-secrets.json` with
  `upstream.key` (0600); settings, configuration export and logs contain only
  the endpoint, username and NTLM settings. A wrong password fails the request
  with 407 for HTTP or 502 for SOCKS5 and does not fall back to another proxy or
  DIRECT.
- The **connection log** shows an **Upstream** line for the rule, bypass entry
  or PAC result, and each failed candidate before a fallback. Credentials are
  never shown.
- A startup PAC load runs off the UI thread. While it loads, requests fail
  closed with a 502 whose body names the reason, and the toolbar shows
  **Upstream loading**. If it fails, the toolbar shows **Upstream error** and
  Settings offers **Retry**; **Upstream off** remains available in both states.
  A URL PAC retries after 5 seconds, then 15 seconds, 60 seconds, and every
  5 minutes. A successful save or import replaces the failed snapshot; an
  older load result never overwrites it. A save that fails while a working
  configuration is running leaves that configuration running: the form shows
  the error, with no fail-closed state and no retry.
- `Map Remote` to a plain HTTP target through an HTTP(S) upstream uses
  absolute-URI forwarding, including the same Basic or NTLM exchange on its own
  connection. It tries the PAC candidates in order, using the first proxy that
  accepts a TCP connection, and falls back to a DIRECT candidate. A proxy's 407
  or other HTTP response is final.

The rules apply to captured traffic and to the app's own requests: Send, Runner,
CLI, WebSocket, SSE, Socket.IO, MCP over HTTP, gRPC over HTTPS and reverse proxies all reach
the server through the capture proxy. One exception: `pm.sendRequest` inside a
capture rule script is a direct request and does not use these upstream rules.
Plaintext h2c gRPC is direct and cannot be captured or proxied. For ordinary
captured requests the engine opens a CONNECT tunnel to an HTTP or HTTPS
upstream, so a plain HTTP target depends on that upstream accepting CONNECT to
port 80. A Map Remote rewrite to a plain HTTP target through an HTTP(S) upstream
uses absolute-URI forwarding instead, so it does not need CONNECT 80. An
`https://` upstream's own certificate is always verified against the system
roots plus the custom roots in Settings → Certificates; proxy credentials are
sent only after that handshake. Target certificate verification is separate.
HTTP/2 to the upstream is not used: the tunnel carries the target's protocol.

### PAC scripts

Set a local `.pac` file or an `http(s)://` URL as **PAC**. The script is read
once when saved (at most 2 MiB, a URL fetch times out after 10 seconds).
`FindProxyForURL(url, host)` runs in an isolated goja runtime with the standard
helpers: `isPlainHostName`, `dnsDomainIs`, `localHostOrDomainIs`,
`isResolvable`, `isInNet`, `dnsResolve`, `convert_addr`, `myIpAddress`,
`dnsDomainLevels`, `shExpMatch`, `weekdayRange`, `dateRange`, `timeRange` and a
no-op `alert`. When the script also defines `FindProxyForURLEx(url, host)`,
Microsoft's IPv6-aware replacement, that entry point runs instead of
`FindProxyForURL`. `shExpMatch` supports `*`, `?` and `[...]`; date, weekday and
time ranges include both ends and reversed ranges wrap, as Firefox 49 and later
do. `myIpAddress()` returns this computer's first non-loopback IPv4 address, or
`127.0.0.1`.

Microsoft's IPv6-aware helpers are installed in the same runtime, following the
[WinHTTP IPv6 extensions](https://learn.microsoft.com/en-us/windows/win32/winhttp/ipv6-aware-proxy-helper-api-definitions):

- `dnsResolveEx(host)` returns a semicolon-separated list of IPv6 addresses
  followed by IPv4 addresses, or an empty string when the host does not resolve.
- `isResolvableEx(host)` is true when the host resolves to an IPv6 or IPv4
  address.
- `isInNetEx(address, prefix)` matches a literal address, a host name, or a
  semicolon-separated list of literals such as `dnsResolveEx(host)` against a
  CIDR prefix such as `10.1.2.0/24` or `2001:db8::/32`; any matching entry is
  true. A malformed prefix, a malformed list, or a prefix of the other address
  family is false.
- `myIpAddressEx()` returns this computer's non-loopback addresses as a
  semicolon-separated list, IPv6 first, or an empty string when it has none.
- `sortIpAddressList(list)` sorts a semicolon-separated list into ascending IPv6
  addresses followed by ascending IPv4 addresses; a malformed entry yields an
  empty string.
- `getClientVersion()` returns `1.0`, the WPAD engine version these helpers
  belong to.

Every Ex lookup uses the same one-second DNS bound as `dnsResolve`, and all
helpers still count against the evaluation's 2-second timeout.

PAC errors and the connection log show a PAC URL as `scheme://host/path` only;
userinfo, query and fragment never appear in errors, Settings or logs.

The result is a semicolon-separated list of `DIRECT`, `PROXY host:port`,
`HTTP host:port`, `HTTPS host:port`, `SOCKS host:port` and `SOCKS5 host:port`.
An IPv6 proxy host is written in brackets, as in `PROXY [2001:db8::1]:8080`.
The app tries them left to right; a dial, TLS or EOF failure moves to the next
entry, and `DIRECT` is a valid last entry. Each candidate has an 8-second total
limit for dial, TLS and CONNECT. Any HTTP response from the proxy (407, 403,
502, …) stops the list: a proxy's refusal is a policy decision, not a transport
failure, so it is never bypassed by another candidate or DIRECT.

Each evaluation of `FindProxyForURL` or `FindProxyForURLEx` has a 2-second
timeout and a bounded JavaScript call stack. An
infinite JavaScript loop, syntax error or thrown exception fails the request
with 502 and an explicit error, never a silent direct connection. There is no
separate memory quota: a native goja call such as a very large array `fill` or
string `repeat` cannot be interrupted in the middle, so it can outlast the
timeout until that call returns. Results are cached by scheme, host and port.
A script that calls `weekdayRange`, `dateRange` or `timeRange` is not cached,
so a time-based decision is re-evaluated; a script that varies by URL path is
still evaluated once per scheme/host/port. Changing the PAC file requires saving
the setting again. `alert` messages are discarded, not logged, because they may
contain request data.

## Behind a corporate VPN or secure web gateway

Zscaler, Netskope, Cisco AnyConnect/Umbrella, GlobalProtect and similar products
all steer traffic differently, but vscroxy talks to them the way it talks to any
upstream: through an HTTP, HTTPS or SOCKS5 proxy, or through the candidates a
PAC script returns. The names below are placeholders; use the hosts and ports
your IT team gives you. vscroxy does not sign in to the VPN client, install its
root CA, import the PAC chosen by the operating system, or change VPN policy.

### Choose the upstream

Open **Settings → Proxy → Upstream**. If your IT team gives you a proxy address,
put `http://proxy.example:8080`, `https://proxy.example:8443` or
`socks5://proxy.example:1080` in **Default**. Add an `https://` upstream only
when the gateway really terminates TLS on the proxy port. For HTTP(S) and
SOCKS5 upstream credentials, add one **Credentials** row for the exact
`scheme://host:port` you configured; do not put a user name in the address.
Choose **Basic** for a gateway that asks for it, or **NTLM** for one that
replies 407 with `Proxy-Authenticate: NTLM` or `Negotiate`. NTLM uses NTLMv2,
takes an optional **Domain** and **Workstation**, and answers a Negotiate-only
gateway with the same NTLM messages inside Negotiate. Kerberos/SSPI/GSSAPI
single sign-on and proxy client certificates are not supported; use NTLM with
an explicit account instead. A gateway that replies 407, or a SOCKS5
authentication failure, is final: the app does not try another candidate or go
direct after a proxy refuses the request.

If your IT team gives you a PAC instead, copy its file path or `http(s)://` URL
into **PAC**. vscroxy reads that script once when you save and again on launch,
not on every request and not from the operating system's current PAC setting.
The fetch is direct — it does not go through the upstream you are configuring —
so the URL must be reachable without that proxy. A local copy is more reliable
when the VPN only publishes its PAC URL after sign-in. Changing the file on
disk requires **Save** again. The script must define `FindProxyForURL` or
Microsoft's `FindProxyForURLEx`, using the helpers listed under
[PAC scripts](#pac-scripts) including Microsoft's IPv6 `…Ex` functions;
vendor-specific helpers are not installed, and an exception fails the request
rather than silently going direct. A URL PAC that fails to load is
retried with backoff; the toolbar shows **Upstream error** until it succeeds.

Selection is fixed: **Bypass** first, then the first matching **Host rules**
line, then **PAC**, then **Default**. Use host rules for exceptions a corporate
PAC gets wrong, for example `*.internal.example direct`. A change applies to
new connections; open connections keep the upstream they were built with.

![Settings → Proxy → Upstream in the Light theme](design/vpn-upstream-light.png)

![Settings → Proxy → Upstream in the Dark theme](design/vpn-upstream-dark.png)

### Bypass SSO and the VPN's own endpoints

Put the IdP/SSO hosts and the VPN or gateway's own update, registration and
sign-in hosts in the upstream **Bypass** list, one per line, using the actual
names from your PAC or VPN profile, for example:

```text
sso.example.com
login.example.com
*.idp.example
vpn.example.com
gateway.example.com
localhost
```

Bypass sends vscroxy's own connection to those hosts directly, before host
rules, PAC and the default proxy. It does not hide the traffic: those exchanges
are still captured and can still be decrypted if a domain or app rule enables
inspection. If your security policy forbids a direct connection to an IdP, do
not add it here — send it to the corporate proxy through a host rule and use
**Settings → HTTPS decryption → Never decrypt** if inspection is what breaks the login.
A bypass with an IP or CIDR matches only a literal IP, not a hostname that
resolves to it.

Four similarly named lists do different jobs:

| List | Where | Effect |
| --- | --- | --- |
| Upstream **Bypass** | Settings → Proxy → Upstream | vscroxy connects directly to that host after the client reaches it; traffic is still captured |
| System proxy **Bypass list** | Settings → Proxy → System proxy | the OS sends that host directly, so vscroxy never sees it |
| **Never decrypt** | Settings → HTTPS decryption | the HTTPS tunnel stays encrypted; it still goes to the selected upstream |
| **Ignored hosts** | Network → Ignored hosts | traffic is still proxied, just not shown in the table |

### Trust the corporate root CA for upstream TLS

An `https://` upstream's own certificate is always verified: vscroxy uses the
system roots plus the PEM roots listed under **Settings → Certificates** when
**Trust system roots** is on. Turn that switch off only if your policy wants
the listed PEM roots to be the only trust source; an empty pool trusts nothing.
Put the corporate root certificate (public PEM, not a private key) in that list
if the OS trust store does not already contain it. The handshake is completed
before Basic credentials are sent, and a broken chain fails the request.

The same roots verify the target of a decrypted HTTPS connection. That check is
separate from the upstream proxy's certificate: a corporate proxy can be
trusted while its target is not, and vice versa. **Settings → HTTPS decryption → Allow
untrusted upstream certificates** is a per-host exception: it applies to a
decrypted connection, where the proxy checks the target, and to an authored
send from the editor or desktop Runner through an encrypted tunnel,
where the send's own client checks it. Undecrypted capture traffic stays a
blind tunnel — that client verifies the certificate, and vscroxy cannot inspect
or re-verify it. A request that explicitly turns on **Verify TLS certificate**
still verifies an allowed host; turning it off accepts any certificate and
never makes a decrypted upstream less verified.

The vscroxy CA shown under **Settings → HTTPS decryption** is different again: clients
must trust it to allow inspection. A custom MITM signing CA under **Settings →
Certificates** changes the certificate presented to those clients, not the
roots used to verify a corporate proxy. Installing those roots is a local OS or
application trust decision; vscroxy does not install them for you.

![Settings → Certificates in the Light theme](design/vpn-roots-light.png)

![Settings → Certificates in the Dark theme](design/vpn-roots-dark.png)

### When the VPN forces a PAC or blocks local proxies

The app never reads or overrides the OS/VPN PAC. On macOS and Windows it keeps
automatic configuration (including WPAD) in place when writing a fixed system
proxy; **Settings → Proxy** reads that back and reports an **automatic
configuration conflict** when a PAC applies. The fixed proxy vscroxy writes may
then be ignored by applications. Do not try to out-configure a managed client:
copy its PAC into vscroxy's own **PAC** setting, or configure the applications
you are testing to use the displayed listener address explicitly (see
[One-click client setup](#one-click-client-setup) and the per-app launchers).
Leaving the system proxy alone and pointing clients at
`http://127.0.0.1:<displayed port>` works even while the VPN owns the OS PAC.

If the security product refuses local proxy listeners or traffic to loopback,
there is no transparent-proxy mode in 0.1.0 and no way for vscroxy to make a
client ignore its own proxy policy. Ask IT for an exception for the loopback
listener, or use an approved machine/profile where the client can be pointed
at it. The same applies to HTTPS proxies that require an interactive sign-in or
a client certificate from the proxy endpoint: vscroxy's upstream credentials are
HTTP Basic, NTLMv2 (including NTLM inside Negotiate) and SOCKS5
username/password. Kerberos/SSPI/GSSAPI single sign-on and proxy client
certificates are not supported.

### Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| **Upstream loading** or **Upstream error** chip, requests return 502 naming the PAC | The PAC file/URL could not be read or compiled; a URL fetch is direct and bounded | Make the URL reachable without the configured upstream, save a local copy instead, or correct the script. **Retry** in Settings and check the connection log's **Upstream** line. |
| Proxy replies 407, or SOCKS5 fails with 502 | Missing or wrong credentials, or the wrong **Authentication** for that endpoint | Put the exact `scheme://host:port` in **Credentials**, choose **Basic** or **NTLM**, and re-enter the password. NTLM needs a username; Domain and Workstation are optional. Credentials in the proxy address are rejected when saving. Another candidate is never tried after an auth refusal. |
| `https://` upstream fails during the TLS handshake | Its certificate does not chain to a trusted root | Keep **Trust system roots** on if the OS already trusts it, or add the corporate public PEM root under Settings → Certificates. A per-host exception does not apply to a captured client connection. |
| Decrypted HTTPS fails with an upstream certificate error that points to **Allow untrusted upstream certificates** | The *target* certificate is not trusted, not the proxy's | Add its root under Certificates, or use the per-host exception for a local development server. Captured blind tunnels are unaffected; authored sends through a tunnel use the same exception. |
| Only `Tunnel` / CONNECT rows, no plain requests | The host is not in the HTTPS decryption list, or is in **Never decrypt** | Add the domain or app rule under Settings → HTTPS decryption and open a new connection. Trusting the vscroxy CA alone does not decrypt anything. |
| A client reports an untrusted certificate | That client uses its own trust store, or the vscroxy CA is not trusted | Use **Install & Trust…** or the one-click client launcher; some browsers and Java/Node tools need their own CA configuration. See [System proxy and certificate](#system-proxy-and-certificate). |
| SSO redirects loop, MFA fails, or a token never reaches the API | The IdP was sent through a proxy that rewrites it, or was decrypted against policy | Add the actual SSO/IdP hosts to upstream **Bypass**; if direct is not allowed, route them to the corporate proxy and add them to **Never decrypt**. Start a new sign-in after changing it. |
| System proxy shows an automatic configuration conflict; apps still use the VPN's PAC | The VPN owns the OS PAC/discovery | Point the apps at the displayed loopback listener explicitly, or have IT change the managed PAC. vscroxy does not disable that PAC. |
| A proxy refuses a plain HTTP target through an HTTP(S) upstream | CONNECT to port 80 is not permitted | Use plain HTTPS where possible, or a Map Remote rewrite to the HTTP target, which uses absolute-URI forwarding instead of CONNECT 80. |
| The LAN device cannot reach the proxy, or a client ignores its proxy setting | The VPN blocks local/LAN proxies or the client hard-codes its own route | Confirm the displayed address and port, use the device setup guide, and ask IT for an exception. 0.1.0 has no transparent proxy. |

## HTTPS decryption

HTTPS is tunnelled untouched until a domain or app rule enables inspection:
the table shows its CONNECT as a `Tunnel` row. In **HTTPS setup**, choose
**Decrypt** for that host, then reconnect. **Settings → HTTPS decryption →
Manage domains…** edits the same list, kept in
`~/.vscroxy/ssl.json`; a domain matches its subdomains on all ports. Old rules
containing a port are also understood as hostname rules. IP clients without TLS
SNI receive a certificate for their CONNECT target, not an empty name. Nothing
is decrypted out of the box.

**Settings → HTTPS decryption → Never decrypt** is the exclude list: a host there stays an
encrypted tunnel even when **Every domain**, a domain rule or an app rule
matches. The list accepts the same host patterns as the decryption list,
including `*` and `?` wildcards; a plain host also matches its subdomains.

Decrypted HTTPS verifies the upstream certificate by default, against the
system roots and the custom roots under **Settings → Certificates**. A server
whose certificate does not verify never receives a forged upstream certificate
from the proxy: a rewritten HTTP request fails with 502, and a plain decrypted
CONNECT still finishes the client handshake with the proxy's certificate for the
CONNECT host or SNI, then answers the request with 502. That 502 names the host
and the TLS error in its body and points to **Settings → HTTPS decryption → Allow untrusted
upstream certificates**. A client that pins the upstream certificate, or rejects
the proxy's certificate, still sees a handshake failure; either way the
connection detail names the TLS error. Sends from the editor and desktop Runner
turn that proxy-generated 502 back into a network error
carrying the certificate reason, so Checks and scripts do not run against a
synthetic response.
For a local development server with a self-signed certificate, list its host
under **Settings → HTTPS decryption → Allow untrusted upstream certificates** (one host
per line; `*` and `?` wildcards work, and a host without a port matches every
port). That exception applies to decrypted connections for those hosts and to
authored sends from the editor and desktop Runner through an
encrypted tunnel; a captured blind tunnel is not affected, because the proxy
never sees its certificate. A request's own certificate-verification setting
can make the proxy stricter but never weaker: turning it off does not bypass
the proxy's check, and explicitly turning **Verify TLS certificate** on still
verifies allowed hosts on both legs. `vscroxy-cli run` uses an isolated proxy
and does not read the desktop's exceptions.

For a locally attributed connection, **Enable HTTPS for <app>** inspects all
hosts contacted by that exact executable on new connections. The **Apps**
sidebar context menu offers the same action; same-name executables at different
paths require an explicit choice. Names, parent applications and Helper groups
do not grant permission. Remote devices, non-loopback proxy connections and
unreadable or ambiguous process owners cannot use app rules. Domain/global rules
still apply independently. Client CA trust is still required.

**Manage → HTTPS decryption** manages domain and executable rules.
Removing an app rule takes effect only on Save; Cancel discards rule edits.
An enabled rule is not evidence that TLS succeeded, and old CONNECT records
never become decrypted requests retroactively.

A connection already open keeps the choice it was made with: reload the page
after enabling inspection.

## Ignored hosts

**Network → Ignored hosts…** keeps a host's flows out of the table while still
proxying them, for the traffic a browser makes that no one reads. The list is
kept in `~/.vscroxy/ignore.txt` and matched like the SSL list.

**Ignored apps…** does the same by app, with the names the **Apps** section
shows, in `~/.vscroxy/ignore-apps.txt`: a browser's background traffic stays
out of the table while another app's does not. Entries are patterns as in Rules,
and a Windows `.exe` suffix is optional, so `chrome` and `chrome.exe` match the
same app.

## Allow list

**Settings → Capture → Allow list** does the opposite: while **Only show
allowed traffic** is on, the table shows only flows to an allowed host (with
its subdomains, matched like the ignore list) or from an allowed app. Everything
else is still proxied, just not recorded. The lists are kept in
`~/.vscroxy/allow.txt` and `~/.vscroxy/allow-apps.txt`, and the switch is
remembered across launches. An ignored host or app stays out even when allowed.
With the switch on and both lists empty nothing is shown, and Settings says so.
While it is on, an **Allow list** chip sits above the traffic table: click it
to edit the lists, or its × to turn the allow list off.

## Memory limits

**Settings → Capture → Memory** bounds what a long capture keeps: **Keep up
to** a number of requests (1,000–50,000, default 5,000), a **Memory limit**
(128 MB–2 GB, default 512 MB) for their headers, kept bodies and messages, and
a **Disk limit** (1–20 GB, default 5 GB) for the temporary files that hold
bodies past 64 KB and long messages. Past any of them, the oldest requests
leave the table first, and their spill files are deleted from disk with them;
pinned requests always stay. A change applies at once and is remembered. **In
use** shows the current memory estimate, the disk the spill files take, and
the count. A body still streaming counts once its request is published.

## Host profiles

Host profiles are named hosts files the proxy resolves itself, as
SwitchHosts keeps them: "Local", "Staging", "Pre-release". The proxy dials the
address a profile gives while the request keeps its name, its URL, its `Host`
header and SNI, so a phone or emulator pointed at this proxy reaches another
machine as if the name pointed there, without editing the system's hosts file,
administrator rights, or rooting the device. vscroxy never writes the system's
hosts file.

**Hosts** beside the recording pill switches profiles: each has a switch and
its host count, and a profile a higher one overrides shows its conflicts.
**Combine** turns on several at once, the higher profile winning where two map
the same host; **One at a time** turns the others off as one turns on. A change
applies to new connections; **Drop open connections** closes the clients'
open ones so they connect again at once. While a profile is on, the enabled
tools strip shows a **Hosts** chip, whose × turns them all off. The command
palette lists every profile too.

**Manage profiles…** (Cmd/Ctrl+Shift+H) opens **Settings → Host profiles**: drag
profiles to reorder them, add one with **+**, and edit the selected one's
hosts. Use **⋯ → Delete** on a profile's row to remove the whole profile;
the notification offers **Undo**. Each line is the standard `address host…` (several hosts, `#` comments,
IPv6) or `host = address`, optionally followed by `@ App, other app` to map
the hosts for those apps only (app patterns as in the ignore lists, with `.exe`
optional). The proxy applies an app-specific address only to that app's direct
connection. Other apps resolving the same name at the same time do not share it.
Both `example.com` and `.example.com` match the host and its
subdomains. `*.example.com` matches subdomains at any depth, excluding
`example.com` itself. A line that is not a
mapping is underlined and maps nothing; a line another profile that is on
overrides, or that overrides one, is marked with the other's address. **Test a
host** says where a host goes now, and from which profile and line. **Import
system hosts…** copies this system's hosts file into a new profile, off;
**Subscribe to URL…** adds a read-only profile fetched from a URL and
refreshed every hour.

Right-click a request and pick **Map this host…** to add its host to a profile,
for every app or the one that sent it; the profile turns on. Each profile is a
file in `~/.vscroxy/tools/hosts/`, `Staging.hosts` and so on, which you may edit
by hand or keep in Git; `profiles.json` beside them keeps their order, switches,
subscriptions and mode, and a `.hosts` file it does not list joins the end,
off. **Settings → General → Reload configuration** reads them again.

A request a profile mapped shows its **Remote IP** in the accent color, with
the profile and line in its tooltip (in a narrow list, a **Hosts** tag on its
path), and "Mapped by Staging → 10.0.3.21" above the inspector. Two things
bypass the profiles: traffic an app sends over QUIC (UDP 443) never reaches
the proxy, and an app that connects to an address it already has.

## Export and sessions

**Manage → Session** exports HAR 1.2 (HTTP flows only; HAR has no stream messages) or
CSV, saves capture to **Sessions**, or opens session files without replacing live
traffic. **Export session…** exports the current historical session and its
messages. **Repro bundle…** writes one local file with redacted flows, their
notes and timing, and an embedded collection that `vscroxy-cli run` can execute;
credential headers, query values and credential-named JSON/form fields are
replaced with `••••` and must be supplied before running against a real service.

**Save full capture** keeps every exchange. If the JSON file would exceed
48 MiB, vscroxy leaves out the largest bodies first. The save notice and session
notes give the count. Each affected request or response keeps its original size
and an omission notice. The live capture stays intact. If headers, messages and
other metadata alone exceed the limit, clear some traffic before saving again.
Saved sessions and restart snapshots keep client names without executable paths.
**Open session…** expects a session JSON file, not a run report or repro bundle.

When bodies are included, HAR exports contain up to 8 MiB per request or response.
The HAR `comment` on `postData` or `content` describes any truncation or missing
bytes separately from the payload.

**Export CSV…** (Manage → Session, the command palette, or the selection bar) writes
the current view's rows; **Export chosen CSV…** writes the selection. Columns,
order and visibility match the table, including custom columns. Status is the
numeric code (or Failed/Tunnel), Duration is milliseconds, Size is bytes, Time is
RFC 3339, and Path is the full request URL. The file is UTF-8 with RFC 4180
quoting and CRLF records; a cell that begins with `=` or `@`, or with `+`/`-`
followed by non-numeric text, is prefixed with an apostrophe, while complete
numbers such as `-5` stay numbers. The export dialog applies the same
field-based scopes: header columns, URL query values, URL credentials and
body-derived columns; variable and script scopes do not apply to table columns.
A CSV export is limited to 10,000 rows.

Postman collections/environments/globals, HAR, session and CSV exports share
an options dialog. All six redaction scopes start enabled for JSON formats:
header/trailer values (except Content-Type and Accept) and cookies; query
values; structured auth, URL credentials and fragments; variable values; bodies
and stream messages; and scripts/Checks, session titles, descriptions, notes and
diagnostics. CSV shows only the scopes its columns use: headers, query, URL
credentials and bodies.
Disable individual scopes to retain them, or choose **Export unredacted** to
preserve the original bytes. Removing scripts also removes Checks, since
Postman stores exported Checks as scripts. Keep that scope unchecked when sharing
executable tests, and review their literals yourself.

Every export requires explicit acknowledgment; changing the options clears it.
Only the exported copy changes. This is field-based redaction, not secret
detection or guaranteed anonymization: review paths, hosts, names, parameter
names, Content-Type/Accept, assertion literals and every unselected scope.
The native save dialog chooses the destination. Files are replaced atomically
and privately (0600 on Unix), including over broadly readable files, but are
not encrypted. Clipboard/cURL copies do not use this export dialog.

## WebSocket and SSE

For other HTTP/1.1 upgrades, such as `SPDY/3.1` or Docker's `tcp`, the proxy
records the `101` handshake and relays bytes in both directions without parsing
messages. It also forwards `103 Early Hints` before the final HTTP response.

A WebSocket connection appears as a `WS` row with status `101`, and an SSE
response as its request with the **Messages** tab. Search metadata and retained
payloads (including spill files), filter **All / In / Out**, and select a row
to inspect or copy its payload. Rows show direction, time, kind and size; SSE
keeps event name and ID separately. JSON is indented; binary opens as hex, and
**Text / Hex** switches views. Text layout previews at most 64 KiB; Hex and Copy
use the whole retained payload.

**Pause view** freezes an independent message window while capture continues;
new arrivals are counted. Search, direction filters and export use that frozen
window. **Resume** returns to the latest retained messages, not an unbounded
backlog. **Latest** follows the newest message without pausing capture.

The pane records start and observed end times, including empty SSE streams.
When an SSE response ends, its table duration and **Slow** filter include the
time spent receiving events.
An unrecorded end is not proof that a connection is still open; imported sessions
are labelled historical. The engine does not expose WebSocket close codes or
end reasons, so the pane does not guess them. End evidence survives saving a
session. Completion totals also expose messages lost at the tail of a full queue.

**Export messages…** saves matching retained messages as JSON after a sensitive
data warning, with direction, sequence, timestamps, SSE name/ID, full retained
payloads and explicit missing/truncated-payload metadata. Binary bytes use the
session format's lossless base64 payload field when they are not valid UTF-8.
The file records query, direction, pause state and window/loss counts; it is not
an export of the entire conversation. File reads run off the UI thread.

The newest 200 messages per flow stay inline, and up to 2000 are retained in
all: older messages keep their metadata and a short preview while their
payloads spill to the capture's disk directory, within the session's disk
limit. Each message keeps at most 4 KiB inline, with longer payloads spilled to
disk up to 256 KiB each. Larger messages explicitly show retained/original
lengths. Sequence gaps report dropped/evicted messages; global queue losses
appear in the status bar, including a loss at stream end. Spill files are
temporary and removed when capture closes, or earlier when their request
leaves the table (see Memory limits).
Sessions save retained payloads and metadata, not temporary spill paths, and
older session files still load.

Both plain WS and decrypted WSS retain the actual escaped path/query. A small
documented local patch to go-mitmproxy fixes plain WS's discarded handshake
headers and CONNECT-only capture metadata (see `third_party/go-mitmproxy/VSCROXY.md`).
Composed WS requests use structured auth, custom headers and session cookies;
WSS verifies the system/custom roots and presents a matching client certificate
from **Settings → Certificates** rather than disabling certificate checks.
A saved `ws://` or `wss://` request sends its **Body** tab's message list in
order and keeps the replies each message gets. Each message waits for the
request's **Reply window** (2000 ms by default, 0–60000) before the next one is
sent; one window keeps at most 200 replies and 1 MiB, so a chatty server cannot
grow a run without limit. A request with no messages only listens for pushes for
one window. Text messages must be UTF-8, Hex and Base64 messages go out as
binary frames, and each message is limited to 1 MiB. The result shows each
message with its replies and Capture records the frames. Cancellation closes the
socket; post-response scripts require HTTP. A request saved before the list
existed keeps sending its body as one text message.

### Interactive SSE sessions

**Manage → Network → SSE session…** opens a GET-only live event-stream
client. An active HTTP draft pre-fills its prepared URL and headers (including
auth and current variables), without sending its body or running its scripts.
You can also enter an absolute HTTP(S) URL and headers directly. **Connect SSE**
starts a fresh timeline through the running capture proxy, using the Requests
cookie jar, the verified system/custom roots and a matching client certificate
from **Settings → Certificates**. HTTPS decryption follows the proxy's
host settings. It sends `Accept: text/event-stream` and `Cache-Control: no-cache`;
redirects use Go's standard sensitive-header policy.

Events appear as they arrive, without waiting for the response to end. The
decoder supports UTF-8, one initial BOM, LF/CRLF/CR line endings, multiline and
empty `data`, custom/default event types, persistent/reset IDs and comments.
An incomplete final block is discarded. Select an event to inspect its type,
ID and data; select a connection event for the final URL and response headers.
Search is case-insensitive across retained type, ID, payload and connection
details. **Copy event ID** and **Copy shown SSE data** copy exactly the retained
ID or displayed payload/details, including any truncation notice.

**Reconnect on EOF / network failure** is off by default. When explicitly
enabled before connecting, EOF or a network failure schedules another GET with
the last committed `Last-Event-ID`; an empty ID clears that header. The default
delay is 3 seconds. Numeric server `retry` values are bounded to 100 ms–5 min
to avoid busy loops; values overflowing uint64 are ignored. HTTP 204 stops even
with reconnect enabled. Other HTTP statuses, a non-`text/event-stream` content
type, or a line/event exceeding 1 MiB fail the session instead of retrying.
There is a 15-second response-header timeout, but no whole-stream timeout.

The timeline keeps the latest 200 events (including connection events), original
data byte counts and an eviction count. Each field retains at most a 64 KiB
UTF-8 preview plus an explicit truncation notice. Search/copy use these previews,
not evicted data; an evicted selection is cleared rather than copied stale.
**Latest event** follows the list without changing the inspected payload.
**Stop SSE**, Escape, clicking outside, closing the panel or quitting the app
cancels receiving and reconnect waits. A new Connect starts over; the timeline
is not saved or restored, and request scripts/Checks/Runner/Runs are not
part of this live client. Proxy HTTP rules still apply; Capture separately
retains traffic under its own limits and event framing.

### Interactive WebSocket sessions

**Manage → Network → WebSocket session…** opens a separate live client. If
the active request draft has a WS URL, it prepares that draft's URL, auth and
headers using current variables, without running scripts or sending.
Otherwise enter a `ws://` or `wss://` target and handshake headers. **Connect**
performs the handshake through the capture proxy using the Requests cookie jar
and verified TLS. **Subprotocols** offers comma-separated HTTP tokens in client
preference order; the server selects one or none, and the handshake event records
the actual selection. WS and decrypted WSS preserve negotiation through both
proxy handshakes. Duplicate/invalid tokens or an unoffered selection fail rather
than silently falling back to another protocol.

**Send saved** replays the request's saved messages in order, waiting the
request's reply window between them; **Save sent** replaces that list with what
this session sent, keeping binary frames as Base64. The request's **Body** tab
shows and edits the same list, so a session's messages survive the panel.

It sends no message until **Send text** / **Send binary** or **Send saved**. Select **Text** for
UTF-8 text, **Hex** for binary bytes (whitespace allowed), or **Base64** for padded
base64 binary input. Invalid encoding sends nothing. Empty binary messages are
valid, and bytes are never converted through UTF-8. Send repeatedly on
the same connection, search retained payloads/events and filter In/Out/Events.
Select a message to read/copy text or binary hex; copying includes any truncation
notice and copies displayed text/hex, not a binary clipboard format.

Both the live session payload and Capture's WebSocket **Messages** detail offer
an explicit **Protobuf** view. It decodes one complete raw protobuf message,
never guesses a gRPC envelope or a schema from the bytes. **Auto** shows field
numbers; import a schema with **Schema…** and choose its message type for named
fields. The schema registry is shared with the HTTP body inspector; type and
selection in the live panel are independent. **Copy decoded** copies the full
decoded text; Text/Hex and their raw copy actions remain available. Truncated
payloads, missing spill files and malformed protobuf show an error, not a
partial message presented as complete. Inspection is off-thread and limited to
16 MiB per message (the live timeline's smaller retention limit still applies).

The timeline keeps the latest 200 events, at most 64 KiB per payload, original
byte counts and an eviction count. Messages over 1 MiB end the receive stream;
sends are also limited to 1 MiB. It follows the bottom until scrolled away;
**Latest message** resumes following without changing the inspected payload.
An actual peer close includes its code/reason; an empty close frame is distinct
from TCP loss, local disconnect and handshake failure. These are client-observed
events, not inferred close codes on passive captures. Proxy-captured messages
still appear in Capture with its existing retention/export capabilities.

**Disconnect**, Escape, clicking outside or closing the panel disconnects; a
new **Connect** starts a fresh timeline. No automatic reconnect or restart
restore occurs. The timeline itself is session-local; the saved message list
belongs to the request and is what Send, the Runner and `vscroxy-cli run` send.
A headless send runs the request's pre-request scripts, sends the saved list
with its reply window, then exposes the received payloads to Checks and
post-response scripts as a synthetic **101** response: the body is a JSON array
of reply strings, `X-Vscroxy-Sent` and `X-Vscroxy-Received` count the exchange,
and `pm.response.json()` returns the array. A failed dial or send keeps the
error and runs no response Checks.
Automatic SSE reconnect and live gRPC timelines are not provided by this panel.

### WebSocket message interception

Choose **Settings → Rules → New rule → Breakpoint**, then **WebSocket**.
This rule (`break_message`) pauses
complete text or binary messages while the toolbar's **Breakpoints** switch is
on. Choose Both, Client → server (`out`), or Server → client (`in`). It works
for proxied WS and inspected/decrypted WSS, including the interactive client;
opaque tunnels are not inspected. Handshakes, ping/pong and close frames do not
pause. Match conditions use the handshake method, headers, app and URL after
Map Remote. The first matching breakpoint for each direction wins.

- Edit UTF-8 text directly, or binary bytes as canonical padded standard
  Base64. **Apply & continue** preserves the opcode and sends the edited bytes.
  Invalid Base64/UTF-8 or edits over 1 MiB cannot be applied. Larger incoming
  messages are read-only in the dialog, not silently truncated for editing.
- **Continue original** preserves the message as it reached the breakpoint,
  including successful script edits. **Drop message** suppresses only that
  message; it does not close the connection. HTTP fields, abort status and
  HTTP breakpoint templates are not offered here.
- Either direction can pause without preventing the other from pausing.
  The two-minute timeout and turning Breakpoints off continue unchanged.
  Connection cancellation and proxy shutdown release pending waits; stale
  decisions are rejected. Reading has bounded lookahead, not an unbounded
  queue: a close behind more queued data may not be observed until the pause
  resumes or times out.

A **Script** rule can export `onMessage(message)`, including `async`. Matching
hooks run in rule order before the message breakpoint. `pm.request` is read-only
handshake metadata; HTTP `onRequest`/`onResponse` do not run for WebSockets.

```js
export function onMessage(message) {
  if (message.direction === "out" && message.type === "text") {
    if (message.text() === "heartbeat") { message.drop(); return; }
    message.setText(message.text().replace("production", "staging"));
  }
  // message.base64() reads any payload losslessly.
  // message.setBase64("AP6AAQ==") changes it to binary bytes 00 fe 80 01.
}
```

`type` (`text`/`binary`) and `direction` (`in`/`out`) are read-only properties.
`text()` reads text only; `base64()` reads either kind. `setText(string)` changes
the payload and opcode to text; `setBase64(string)` to binary, using strict
canonical padded standard Base64. `drop()` stops this message's remaining
script chain and breakpoint. Empty payloads are valid. There is no `pm.message`
or global `message` alias. `pm.info.eventName` is `message`.

Incoming messages over 1 MiB skip scripts; setters enforce the same byte limit.
`pm.websocket.send(text)`, `pm.websocket.sendBase64(base64)` and
`pm.websocket.close(code, reason)` act after the current message. Sends always
go to the server, as a live Send does, even when the hook ran on a message the
server sent; they are recorded as outgoing messages in the connection's
timeline. Each sent message is at most 1 MiB. A close code is 1000–4999,
except 1004, 1005, 1006 and 1015, and its reason is at most 123 bytes; the
connection then closes with that code and reason after the message and any
sends. A failed/invalid/timed-out hook preserves the message,
connection-local variables, sends and close as they were before that rule,
logs its error to the Scripts Console, and lets later rules run. Successful
earlier rules remain applied. The existing CPU budget and direct
`pm.sendRequest` path apply, with connection cancellation.
`pm.variables` last for one connection and are shared across both directions;
script chains are serialized, but a paused dialog does not hold that lock.
Every hook has a fresh JS runtime: use variables, not module closures, for state.
Console output, `pm.globals` writes and external requests are not rolled back
on script failure.

Capture records the post-interception payload and labels suppressed messages
`dropped text`/`dropped binary`; these are not extra wire messages or queue-loss
gaps. Stream completion follows the end of both directions' message callbacks.
The live client's sent timeline still records its original send intent; its
received timeline shows what actually reached that client.

## Protobuf and gRPC

**Body → Protobuf** inspects raw protobuf and native gRPC envelopes. Explicit
protobuf/gRPC content types select it automatically, even for an empty or broken
body. Without a schema it shows field numbers and wire values, not guessed field
names. **Schema…** (also **View → Protobuf schema…**) imports a `.proto` source
or a binary `FileDescriptorSet` (`.pb` / `.protoset` / `.desc`). Source imports
resolve relative to the source directory and optional include roots; standard
Google imports are bundled, and no installed `protoc` is required. Descriptor
sets must include their dependencies (`protoc --include_imports`). A successful
load replaces the local registry in `~/.vscroxy/protobuf.pb`; a failed load leaves
the previous registry intact.

**Auto** resolves `/package.Service/Method` to the request's input or response's
output message type, and a `messageType` parameter in the Content-Type (such as
`application/x-protobuf; messageType=shop.Item`) names the type for a raw body.
For raw protobuf, select its fully qualified message type; **Save for this URL**
remembers that choice in `~/.vscroxy/protobuf-types.json` and applies the
longest matching URL the next time it is opened, and **Forget URL rule** removes
it. A body that concatenates varint-length-prefixed messages is read as a list,
one message per entry.
The decoder displays names, signed values, enums, nested messages, maps, repeated
fields and unknown wire fields. gRPC bodies show every framed message, including
empty messages and per-message gzip compression. Search filters decoded messages;
select one to inspect it or **Copy decoded**. A broken later frame reports its
message number without hiding earlier valid messages. Inspection reads complete
retained spill files, not the 8 MiB Body preview, off the UI thread. Limits are
32 MiB encoded/decoded per body, 16 MiB decoded per message and 1000 messages;
text rendering previews 64 KiB, while Copy keeps the full decoded text.

**Headers** keeps trailers separate from initial headers and displays the actual
request/response HTTP versions. gRPC status prefers final `grpc-status` and
percent-decodes `grpc-message`, with initial-header fallback for trailers-only
responses. HTTP 200 alone is not success: a missing gRPC status is explicitly
unknown; a nonzero status appears in **Errors** and colors the HTTP code as a
failure without changing that code. JSON sessions preserve both trailer blocks
(including binary metadata) and protocols; HAR has no trailer representation.

The inspected TLS/HTTP/2 path forwards unary, server-streaming, client-streaming
and interactive bidirectional gRPC, including gzip, metadata, trailers-only
errors, deadlines and cancellation. The client must use the HTTP proxy and trust
its CA; enable HTTPS decryption for the target host. Messages are forwarded as
they arrive, but the capture's Body inspector receives the completed exchange,
not a live RPC timeline. This is an inspector, not a reflection-driven RPC client.
gRPC-Web, h2c and HTTP/3/QUIC are not supported inspection modes; compressed
message encodings other than gzip are reported as unsupported. The current Replay
sender uses HTTP/1.1, so native gRPC replay is not supported. Body-editing request
and response scripts/breakpoints are unavailable for streaming RPCs; Block,
Map Local and Map Remote rules still apply before forwarding.

### Interactive Socket.IO requests

Create a **New request** and choose **Socket.IO** in the protocol selector.
The address bar is the Engine.IO HTTP(S) or WS(S) endpoint, for example
`https://api.example.com/socket.io/?tenant=demo`; an empty/root path defaults
to `/socket.io/`. A custom endpoint path is kept exactly. Under **Connection**,
set a separate namespace (default `/`) and an optional JSON auth object.
Namespace auth is distinct from the handshake's **Headers** / **HTTP auth**.
Variables and host-restricted Vault references work in these fields and event
arguments. The session snapshots its original endpoint and variable scope;
switching environments cannot redirect it or change later message expansion.

**Connect** opens a fresh session through the running capture proxy, sharing the
Requests cookie jar and verifying system/proxy CAs. It does not emit the event
draft automatically. Under **Event**, enter an event name and a JSON **argument
array**, then **Emit event**. An empty editor means `[]`. **Request ACK** assigns
a connection-local ID and shows incoming ACKs in the timeline. When the server
asks for an ACK, select its numeric ID and **Reply ACK**, using the same argument
array and attachments; each request can be answered only once.

**Saved** keeps a list of events with the request. **Add current** copies the
event, argument array, attachments and ACK choice from the composer; each row
can be edited or removed. **Emit saved** sends the list in order on the
connected session, and **Save sent** replaces it with what this session emitted.
The list is saved with the document, so a sequence survives the connection;
variables expand at emit time as they do for a single event.

**Attachments** is a JSON array of canonical padded base64 strings, for example
`["AP9J", ""]`. Each corresponds to a placeholder in the arguments, such as
`[{"payload":{"_placeholder":true,"num":0}}, {"_placeholder":true,"num":1}]`.
Indices start at zero; all attachments must be referenced. Empty base64 means
an empty binary attachment, not no attachment. Incoming binary events/ACKs show
their JSON placeholders and exact attachment bytes encoded as base64, including
non-UTF-8 payloads. JSON numbers are not decoded through floating point.

Search matches retained event names and payload previews, case-insensitively.
**Copy shown message** copies the selected preview, including any truncation
notice. The timeline retains the latest 200 connection/message events, byte
counts and an eviction count, with a 64 KiB UTF-8 preview per field. Wire packets
and their attachments together are limited to 1 MiB (or a smaller server limit
when sending), with at most 32 attachments and 128 unanswered ACKs per direction.
Reconnect to discard pending ACKs. The opening/namespace handshake has a
10-second deadline; established reads follow server heartbeat settings, which
ordinary events do not extend. Writes have a 5-second deadline.

**Disconnect**, closing/reloading the document, or quitting cancels the session,
including a pending handshake. Draft configuration and the saved event list are
saved with the request; the live connection, ACK state and timeline are not
saved or restored. Supports
Socket.IO v3/v4 servers with the default parser, Engine.IO 4 and WebSocket-only
transport. No polling fallback, automatic reconnect, retry, offline queue,
Socket.IO v2 or alternate parsers. The interactive client does not run HTTP
scripts or Checks; token bindings are refused rather than skipped. The Runner
and `vscroxy-cli run` do run inherited and request scripts and Checks around the
saved event list: after emitting each message (waiting for its ACK when one was
requested) they expose the received events to Checks and post-response scripts
as a synthetic **101** response. Its body is a JSON array of
`{"event","args","ack","acknowledgement"}` objects, with `X-Vscroxy-Sent` and
`X-Vscroxy-Received` counts; `WaitMS` on the request sets each reply window
(default 1 s, at most 30 s). **Runs** keeps a summary of a finished interactive
session. Postman v2.1 export skips Socket.IO documents with a warning.
See [interoperability checks](socketio.md).

### Interactive MQTT requests

Create a **New request** and choose **MQTT** in the protocol selector. The
address bar is the broker URL: `mqtt://` (TCP), `mqtts://` (TLS), `ws://` or
`wss://`; the port defaults to 1883, 8883, 80 or 443. MQTT 3.1.1 and 5.0 are
supported. `mqtt://` and `mqtts://` are raw TCP and connect directly.
`ws://` and `wss://` are HTTP upgrades: while Capture is running they use the
capture proxy, so upstream proxy rules and certificate settings apply and the
traffic appears in Capture; without Capture they connect directly. **Connect**
opens a fresh session and **Disconnect** closes it.

Under **Connection**, choose the protocol version, client ID, credentials,
clean start/session, keep-alive, connect timeout and whether a dropped
connection reconnects. An empty MQTT 5.0 client ID stays empty and the broker
assigns one, reused on reconnect for a persistent session; MQTT 3.1.1 generates
an ID for a clean session without rewriting
the saved document, and a persistent session needs an explicit ID. **Generate**
fills in an ID explicitly. Basic
credentials become the MQTT username and password; **Inherit** uses a Basic
parent only. `{{variables}}` and host-restricted `{{vault:name}}` references
expand in the URL, client ID, credentials, topics, payloads and properties.
The session snapshots its broker URL, credentials and variable scope: changing
the environment cannot redirect it or change later message expansion.

MQTT 5.0 adds CONNECT properties: session expiry, receive maximum, maximum
packet size, request-response information and user properties. The client
advertises 1 MiB as the maximum packet size when the field is 0, so a broker
cannot send an unbounded packet. A **Last will** tab carries the will topic,
payload, encoding, QoS, retain flag and, for 5.0, will delay, message expiry,
content type, response topic, correlation data and user properties.

**Subscriptions** lists topic filters with per-topic QoS. `+` matches one
level and `#` the remaining levels. **On connect** subscribes a row when the
session starts; **Subscribe listed** adds all enabled rows to the live
connection and **Unsubscribe all** removes every active filter. MQTT 5.0
adds no-local, retain-as-published, retain handling (0 sends retained
messages, 1 only for a new subscription, 2 never) and a subscription
identifier per row, plus user properties. A reconnect restores only the topics
that are actually active, so a topic you unsubscribed stays off even if the
document still lists it.

**Publish** keeps named messages with the document. **New**, **Save** and
**Delete** manage them; **Publish** sends the current topic, payload, QoS,
retain flag and properties on the live connection. The payload encoding is
text, JSON, hex or base64; text and JSON keep the text as written, hex ignores
whitespace and base64 requires padding. Payloads are limited to 1 MiB. MQTT
5.0 properties are payload format, content type, response topic, correlation
data, message expiry, topic alias and user properties. MQTT 3.1.1 rejects
these properties rather than silently dropping them.

**MQTT messages** is a live timeline of connect, disconnect, reconnect,
subscribe, unsubscribe, sent and received events. Select an event to read its
topic, QoS, retain flag, size, properties and payload as Text, JSON or Hex;
**Copy shown message** copies that view. The timeline keeps the latest 200
events and at most 64 KiB of each payload, with evicted and client-queue
dropped counts shown; dropped messages accumulate across reconnects. The
client queue holds 128 messages; a busy topic drops new messages instead of
growing without bound. Incoming packets are capped at 1 MiB (or a larger MQTT
5 maximum packet size set on the document); the cap is enforced from the
declared length, before the body is allocated, and a broker packet over it
closes the connection with an explicit error. Search matches topics, payloads
and properties.

TLS (`mqtts://` and `wss://`) verifies the system and configured roots and
presents the matching client certificate from **Settings → Certificates**;
the per-request TLS switch turns verification off for a broker you control.
A `wss://` connection through the capture proxy also trusts the proxy's
interception certificate; when verification is on, its CONNECT asks the proxy
to verify the real broker certificate too. A reconnect uses exponential
backoff (1, 2, 4, 8, 16, 30 seconds), restores the active subscriptions and
stops after 20 reconnects or five failed dials. Retained messages may arrive
again after a reconnect, and unacknowledged in-flight messages are not
replayed by the client. A topic alias is sent only when the broker's CONNACK
advertises a maximum that covers it; an alias-only publish may leave the topic
empty.

Draft configuration is saved with the request; the live connection and
timeline are not saved or restored. HTTP scripts, Checks, token bindings and
inherited scripts must be removed, not silently skipped; HTTP Runner, code
generation and Examples do not execute MQTT requests. **Runs** keeps a summary
of a finished session. MQTT
3.1, local session persistence and polling transports are not implemented.
Postman Collection v3 `mqtt-request` documents import
their connection settings, topics, last will, messages, MQTT 5 properties and
Basic auth; a received-message subscription identifier has no outgoing
equivalent and is reported. Postman v2.1 export skips protocol documents with
a warning.

### Interactive gRPC requests

Create a **New request** and change its protocol from **HTTP** to **gRPC**.
This is a normal request document, not a separate dialog. Enter an explicit
`https://host:port` endpoint (TLS) or `http://host:port` (plaintext HTTP/2),
without a method path or query. Under **Schema**, import a `.proto` or compiled
descriptor set with its dependencies, or choose **Reflect services**. Reflection
uses the document's metadata/auth, prefers v1 and falls back to v1alpha only if
v1 is unimplemented. Discovery and source compilation are cancellable; a failed
load keeps the previous schema. Compiled descriptors and the selected method
are saved with this document, independent of the capture inspector's registry.

Select a service/method and enter its protobuf JSON under **Message**. **Send**
runs a unary method through the same execution path as an HTTP request, so
**Checks**, **Examples**, pre-request/post-response scripts and the Runner apply;
the response message is the response body, and `grpc-status`/`grpc-message`
appear as response headers (`Grpc-Status`, `Grpc-Message`) with final trailers
under `Grpc-Trailer-*`, so a Check can assert `Grpc-Status: 0` or `Grpc-Status: 7`.
A streaming method (server, client or bidirectional) whose request has scripts
or Checks runs the same way: **Send** replays its saved messages, finishes
sending and waits for the server to end the stream. Without them, **Send** opens
an interactive stream:
the first message is sent immediately; **Send message** sends the current editor
contents again, and **Finish sending** half-closes the send side without
cancelling received replies. Bidirectional replies appear before finishing.
For a client or bidirectional method the **Message** tab also lists the
request's **saved messages**: **Add current** appends the editor's JSON,
**Save sent** replaces the list with what this session wrote, and each row can
be edited or removed. Runner and `vscroxy-cli run` replay that list in order
(one message from **Message** when it is empty), half-close, and read until the
server ends the stream. More than 1,000 response messages fail the call.
Scripts and Checks run around streaming calls the same
way as unary: one response is the body as before, several are a JSON array, and
`Grpc-Sent` / `Grpc-Received` count the exchange beside `Grpc-Status`,
`Grpc-Message` and `Grpc-Trailer-*`. The call's **deadline** bounds the whole
stream in a headless run. **Cancel send** cancels the RPC; it cannot undo work
already performed by the server. The default deadline is 30 seconds, selectable
up to one hour. Closing/reloading the document or quitting cancels its discovery
and calls. No automatic reconnect or replay occurs.

**Messages** retains the latest 200 input/output events with original byte counts,
an eviction count and at most 64 KiB of UTF-8 preview each. **Copy shown message**
copies that preview including any truncation notice. JSON and wire messages are
limited to 1 MiB. **Metadata** separates initial metadata and final trailers;
`-bin` values are entered/displayed as padded base64. **Status** shows the actual
gRPC code, message and structured error details, including trailers-only errors.

Metadata and JSON support the existing variables and host-restricted Vault.
Auth supports inherited/explicit None, Basic, Bearer and header API keys.
A unary or scripted streaming call runs pre-request scripts, the call, Checks and post-response
scripts, in that order, like HTTP; token bindings still apply only to HTTP.
The Runner and `vscroxy-cli run` execute unary and streaming gRPC documents and
report the same Checks. **Save as example** keeps a unary response with the
request, and the **Examples** tab edits it like an HTTP example. HTTP code generation rejects gRPC documents, and
Postman v2.1 export skips them with a warning; `vscroxy-cli run` reads them from
a native collection directory. Streaming calls and their timelines are
session-local. **Runs** keeps a summary when an interactive session ends.

TLS verifies certificates using system roots, the configured custom roots and
the running proxy's CA, and presents a matching client certificate from
**Settings → Certificates**.
HTTPS uses capture while the proxy is running; enable HTTPS decryption for the
target host to inspect it. Without capture it connects directly with verified
TLS. Plaintext h2c always connects directly and is explicitly marked **not
captured**, because the capture engine does not support h2c. This client uses
the shared client certificate/custom root settings; it does not add gRPC-Web
support.

### Interactive MCP requests

Create a **New request** and choose **MCP** in the protocol selector. This is a
normal request document, not a separate dialog. The transport is **Streamable
HTTP** (the current MCP HTTP transport), **SSE** (the legacy HTTP+SSE
transport), or **stdio** (a local command). **Connect** initializes one session;
**Disconnect** ends it. A dropped standalone Streamable HTTP GET stream
reconnects with exponential backoff, effectively without a retry ceiling, and
never replays a POST; a document operation is never retried automatically.

For HTTP transports the address bar is the MCP endpoint. **Headers** and **HTTP
auth** support None, Bearer, Basic and header/query API keys, and both use
`{{variables}}`, host-restricted `{{vault:name}}` references and inherited
collection auth. The transport owns `Accept`, `Content-Type`, `Content-Length`
and `Mcp-*` headers; the document's other headers are sent only to the
document's normalized origin (default ports and a trailing root label are
equivalent). A request to another origin, including a cross-origin SSE
endpoint, gets no document headers and the timeline says they were withheld. **Settings → Certificates** and the request's certificate
verification setting apply on every hop; HTTPS goes through the running capture
proxy (enable HTTPS decryption for the target to see it in Capture) and connects
directly when the proxy is stopped. A POST is never replayed. A standalone GET
stream reconnects after the server closes it with the SDK's exponential
backoff, effectively without a retry ceiling; the timeline keeps one live
**Reconnecting · attempt N · last error** row instead of one row per attempt,
the session state shows **Reconnecting**, and a successful reconnect restores
**Connected**. The POST that carried a call is still shown exactly once.

For **stdio**, enter the command, one argument per line, an optional working
directory, and environment rows. Environment values may use variables; rows can
be switched off. The process starts only when you press **Connect**, inherits
the app's environment (so `PATH` still works), and is stopped with its process
group on **Disconnect**, closing the document, or quitting. Before the first
start, and again whenever the expanded command, arguments, working directory,
environment variable names or environment values change, a confirmation shows
the expanded command and names (values stay hidden) and waits for **Start
server**. A shape hash and a full HMAC-SHA256 approval are stored locally in
`~/.vscroxy/mcp-consents.json`; the HMAC key is a separate 0600
`~/.vscroxy/mcp-consents.key`, so the file cannot be used to guess low-entropy
Vault values. Drafts without a saved asset ID are not persisted; approvals are
capped at 4096 and the least recently used are dropped. Environment
values are saved with the document, masked by default, and never written to the
app log. The server runs in its own process group: Ctrl-C in the
terminal that launched vscroxy is not forwarded to it, and a server that opens
`/dev/tty` can be stopped with SIGTTIN. Closing a tab starts the stdio close
off the UI thread; quitting waits, with a bound, for open sessions and for
sessions whose tabs were already closed, so their process trees are terminated
before the app exits. On Windows the process is started suspended, assigned to
a kill-on-close Job Object, and only then resumed, so it cannot create children
outside the job during startup; if the job cannot be assigned, the transport
falls back to `taskkill /T` before waiting.

The **Session** tab shows the server's name, version, negotiated protocol,
capabilities and instructions, plus the connection's transport, timeout and
whether certificates are verified. After initialize the client lists the
server's tools, resources, resource templates and prompts when the server
advertises them; **Refresh** lists them again. Notifications such as
`notifications/tools/list_changed`, progress, resource updates, server log
messages and stdio stderr appear in the **Timeline**. Real JSON-RPC requests,
responses and server-initiated requests such as `roots/list`, sampling and
elicitation are recorded as **RPC** entries, with the real payload size even
when the preview is cut; a repeated list or resource read
that the SDK serves from its local TTL cache is marked **Cache** instead of
pretending a request went out. The timeline shows one live progress row per
token, and the latest progress also appears above the result.

Under **Tools**, choose a tool and enter a JSON **arguments object**. **Fill
from schema** builds a skeleton from the tool's input schema, using defaults and
enum values when present; **Input schema** shows the schema itself. Under
**Resources**, choose an advertised resource or template (edit template
placeholders first) or type any URI, then **Read resource**. Under **Prompts**,
choose a prompt, enter its JSON string arguments, and **Get prompt**. The
**Result** tab shows text, image, audio, embedded-resource and resource-link
blocks, `structuredContent` and `isError`; images are size-checked and decoded
in the background. **Cancel**
stops one running request; cancelling never undoes server-side work.

The protocol version selector offers **auto** (negotiate the latest),
**2025-06-18**, **2025-11-25** and **2026-07-28**. A fixed version is not a
preference: if the server chooses another version, the connection fails instead
of silently falling back. Under 2026-07-28 the client sends its desired log
level in each request's `_meta` and sends progress tokens for calls, reads and
prompts; legacy servers receive `logging/setLevel` instead. The client does not
advertise roots, sampling or elicitation, so a server takes its normal fallback
path; if it sends one anyway, the request still appears in the timeline. The
SDK still answers a server's `roots/list` request with an empty list even
though the client did not advertise roots; changing that to a JSON-RPC
method-not-found response is not exposed by the public SDK, so it remains a
known limitation. The
session keeps
at most 300 timeline entries with a 64 KiB UTF-8 preview each, an 8 MiB
HTTP/SSE event and an 8 MiB stdio line cap; a JSON response over 8 MiB ends the
session and is explained in the timeline, 1000 catalog entries with
1 KiB string fields and a 4 MiB catalog budget, 100 result blocks, a 4 MiB
result and 1 MiB per image or audio block. Images are checked with
`image.DecodeConfig` and decoded off the UI thread; more than 16 megapixels per
image or 32 total is refused. The Session and connection labels show only the
endpoint's scheme, host and path, never a query key or userinfo. HTTP and stdio
share the same catalog, timeline and result surface.

MCP documents do not support HTTP scripts, Checks, token bindings, Runner or
code generation. **Runs** keeps a summary when a session ends.
Inherited HTTP scripts must be removed, not silently
skipped. Postman v2.1 export skips MCP documents with a warning. The v3
directory import maps transport, URL or command, environment, headers, auth,
settings and one `tools/call`, `resources/read` or `prompts/get` message; other
JSON-RPC methods, unknown transports and the idle session timeout are reported
after the import. The live session and timeline are not saved or restored.

## Replay

Select a flow and press **Replay**: the request goes out again through the
proxy, so the new exchange is captured like any other and can be diffed
against the original. Replay preserves an absent `Accept-Encoding` header;
authored sends still request gzip by default. A replay trusts the
system's CAs and the proxy's own, so an HTTPS flow replays without the CA
being trusted machine wide. A captured replay repeats the client's protocol:
an HTTPS exchange sent over HTTP/2 negotiates HTTP/2 again (falling back to
HTTP/1.1 when the server no longer offers it), and everything else replays over
HTTP/1.1. Authored requests choose their own version on the **Settings** tab.

**Cmd/Ctrl+R sends immediately**, once per selected HTTP request, with a
30-second timeout per request. Replaying can change server data. Use
Cmd/Ctrl+Alt+C to copy a single request as cURL without sending it.

**Advanced replay…** (Cmd/Ctrl+Alt+R) or **Manage → Session → Replay chosen…**
snapshots the selected HTTP requests and sends them
in capture order after confirmation. Choose a per-request timeout (30 seconds by
default, 0 for no timeout), repeat each request 1–100 times, run up to 8 sends
concurrently, and space starts by 0–60,000 ms. A batch is capped at 500 sends;
the dialog shows the total before sending and disables **Send replays** when a
field or the cap is invalid. While it runs, the progress bar reports started,
failed and canceled counts; **Stop replay** stops new sends, cancels in-flight
requests and waits for them to return. The completed dialog summarizes
succeeded, failed and canceled counts, the status-code distribution, total
elapsed time and average response time. A single request sent once also shows
the usual **Replayed Capture #N → status** notification with **Inspect replay**;
larger batches use only the dialog summary. Replaying can mutate server data;
streams and tunnels are excluded. Advanced replay uses the same send path as a
single Replay, so each result enters the capture table with its **Replay of #N**
link and is excluded from collection recording.

**Network → No Caching** (or **Settings → Capture → Caching**) is a
session-only switch, also visible in the status bar. New exchanges strip conditional cache headers, send no-cache request
headers, and remove response validators while forbidding response storage.
Each exchange snapshots the switch; changes do not rewrite historical captures.
The detail header's **Applied** line records cache bypass, scripts, edited
breakpoints and the matching Block/Map Local/Map Remote rule. JSON sessions
retain this evidence even if the active rules later change.

Replay completion reports the source and response status with **Inspect replay**,
which opens the exact result in Requests without stealing focus on arrival.
Diff labels the previous/current sides and explains when no baseline exists;
an empty previous response is still a valid baseline.

Captured replays have a **Replay of #N** link and **Compare with source** action.
The original lists its **Replays (N)**, including redirect exchanges. Links use
the sending connection, not URL matching or an extra upstream request header;
concurrent sends of the same URL keep their own sources. JSON sessions retain
these links (HAR does not); a removed source is shown as unavailable. Following
a linked capture hidden by filters opens a separate capture view instead of
erasing the original view's conditions and list position.

### Multi-request analysis

Ctrl/Cmd-click or Shift-click to choose requests. Two or more choices replace
the detail pane with a **Summary**: recorded response bytes, error/incomplete
counts, average/P50/maximum duration, and the five slowest requests with inspect
links. P50 uses nearest rank; durations are per captured exchange, not total
elapsed session time. Errors include HTTP 4xx/5xx, connection failures and
incomplete bodies. Filters remove hidden requests from the selection.

Choose exactly two rows and press **Compare two**, regardless of their URLs.
The comparison opens on a differing section, preferring the response body,
then response headers, then the request. If the selected texts match, the
dialog says so. Hover over a shortened address to see the full URL.
Compare request/response bodies or header blocks, **Swap sides**, and choose
**Split** or **Unified**. Left starts with the earlier capture; labels identify
both captures. Bodies use the same bounded 8 MiB preview and incomplete-body
notices as the inspector. Comparisons are read-only and keep their position
when unrelated traffic arrives. **Inspect focused** returns to one request.
The single-request Diff tab still compares with the previous same-method/URL
response.

**Diff pool** keeps up to eight captures and compares any two of them. Press it
with two or more rows chosen to start a pool; **Add to Diff pool** appends the
current table choice and each chip's **×** removes it. **Left side** and
**Right side** pick the pair without going back to the table, and the
comparison keeps the same body/header part, swap, split/unified and position
controls as **Compare two**. **Export unified diff…** writes a standard unified
diff (three lines of context, `---`/`+++` names, `@@` hunks) of the shown part;
identical parts report that there is nothing to write. The pool lives for the
session only and is not part of a saved capture session.

### Overview dashboard

**Overview** in the TRAFFIC sidebar summarizes the whole session, the filtered
table, or the current selection. The timeline starts with total requests as a curve
and failures as red bars. Select a summary metric to plot response bytes, errors
or incomplete bodies instead. Click one interval or drag across several to narrow
the statistics, rankings and Markdown report. **Reset** restores the full
time range without changing the table filters. Saved sessions have their own
timeline. Only requests with timestamps appear in a time range.

The scatter plot places slower requests farther right and larger responses
higher up. Both axes use logarithmic spacing. Click a point or drag a rectangle
to list matching captures, including overlapping points. Switch between
**Response size** and **Duration** to put the largest or slowest first.
Inspect a row and return to the open overview to resume with the same metric,
time range, scatter selection and ranking page. Each saved session has its own
overview state. Click empty space to clear just the scatter selection, or use
**Clear filters** above the timeline to clear both chart filters without
changing the traffic table.

The dashboard shows the capture count,
response bytes, errors and incomplete bodies; top apps and domains with share
bars (apps by captures, domains by response bytes); status classes 1xx–5xx plus
exchanges without a response; and request, response and total bytes. Session
scope counts every retained capture, not just the rows a view filter shows;
**Selection** follows the same visible selection as bulk actions. **Copy
report** copies a Markdown document, and **Export Markdown report…** saves it as
`.md`. The report names its scope and generation time, lists the top ten apps
and domains, every non-empty status class and the bandwidth totals, and escapes
pipes in names so its tables stay valid.

## Requests

In **Run report → Trends & comparison**, the failure heatmap groups runs of
the same collection by request. Rows with failures in more runs come first.
Each cell shows failures over executed attempts. Green means all passed, deeper
red means a higher failure rate, ↷ means skipped, and — means absent. Click an
executed cell to focus its request and use that run as the comparison baseline.
Clicking the current run keeps the existing baseline.

The paired bars compare the current run (top) with the baseline (bottom).
Each percentile uses its own scale. A positive delta means the current run
was slower. Switch the main chart between the latency band, pass rate
(failure ratio for a single request), and average duration without changing
the baseline. The latency band shows P50, P95 and P99 per run for the selected request or
the whole collection. It includes failed attempts, excludes skipped attempts
and leaves gaps where nothing ran. Hover to read all three values or click a
run to compare it with the current one.

**New request** opens a tab beside **Live**. Select an open tab to return to
its draft and response. The breadcrumb above the URL shows the collection
and folder. Click the request's name to rename it. Choose an environment in
the tab bar. The **⋯** beside **Save** opens **Request options**, including
**Copy as cURL**, **Request variables** and **Runs**.

Method, URL and **Send** are the main action row; the method is an
editable dropdown with its own chevron, so the common verbs are a click away and
one the list lacks is still typed and kept. **Params**,
**Headers**, **Auth**, **Body**, **Scripts**, **Checks**, **Examples**,
**Docs** and **Settings** select what is being
edited. **Params** and **Headers** are tables of an enable box, a key and a
value under **KEY** and **VALUE** titles, so order, duplicate names, empty
values and switched-off rows survive; a cell keeps a quiet border until the
pointer or the keyboard is on it. A URL's `:name` path segments are listed
above the query table under **Path parameters**, each with its value. The URL
keeps the `:name` template, so a Postman collection's path variables stay
editable after import and export; a blank value is sent as `{{name}}`. The
table has no rows to add or remove: a name leaves it when the URL no longer
has that segment, and a Postman variable the URL does not use is not kept. Header values whose name is a credential
(`Authorization`, `Cookie`, `X-Api-Key`, anything with `token`, `secret` or
`password`) are masked by default and show in plain text only when that row's
eye reveals them: moving the keyboard through the table never reveals one, and
a revealed cell is tinted with an accent border so the plain text is obvious.
**Bulk edit** swaps a table for the `Key: Value` block when pasting several at
once, and its text replaces the table when you switch back; switched-off rows
wait outside the block and come back with the table. Because the block writes
every value in plain text, switching to it asks first when a credential is in
the table. Disabled rows stay in the request file
(`headerList`) but never in the block that is sent, copied or exported. Params
edits the URL's query the same way, and only enabled rows reach it. Auth supports
**Inherit**, Bearer, Basic, API keys in a header or query parameter, OAuth
2.0, OAuth 1.0, Digest, NTLM, AWS Signature, JWT Bearer, Hawk, Akamai
EdgeGrid and Atlassian ASAP;
explicit auth replaces that header unless the pre-script explicitly sets or
removes it. **Digest** sends once, and
when the answer is a 401 with a Digest challenge (MD5, SHA-256 or their -sess
forms, qop `auth` or none) sends again with the answer; both exchanges are in
Capture, and checks and scripts see the second. A challenge it cannot answer,
such as one offering only `auth-int`, fails as **Digest authentication
failed**. Copied cURL and code carry no Digest header, since there is no
challenge yet. **AWS Signature** signs with SigV4 as the last step before
sending, after the pre-request script, so headers a script adds are signed:
`host`, `content-type` and every `x-amz-*` header, with `X-Amz-Date`,
`X-Amz-Content-Sha256` and the session token when given. Region defaults to
`us-east-1`; S3 paths are signed without normalizing. A streamed file body is
hashed in full before the send, then read again for the upload, so the
signature covers the exact bytes. Setting the request's
`X-Amz-Content-Sha256` header to `UNSIGNED-PAYLOAD` (S3's opt-out for a single
unsigned chunk) signs without reading the file, over HTTPS only; aws-chunked
streaming signing is not implemented. **JWT Bearer** signs a token per send
with HS256/384/512 (a secret, optionally base64), RS, PS or ES
256/384/512 (a PEM private key), from a JSON payload and optional extra header
fields, and sends it after a prefix (`Bearer`) or as a query parameter
(`token`). Nothing is added to the payload, so set `exp` or `iat` yourself;
`{{$timestamp}}` works there. **OAuth 1.0** signs with HMAC-SHA1,
HMAC-SHA256, PLAINTEXT or RSA-SHA1/256/512, from a consumer key and secret, an
optional token and secret, and a PEM private key for RSA. **Add authorization
to** sends the parameters in `Authorization`, the query, or a form body;
**Automatic** follows Postman and uses a URL-encoded POST/PUT body, the query
otherwise. **Body hash** adds `oauth_body_hash` for a body that is not
form-encoded, reading a streamed file only when it is on. A multipart or
binary file body contributes no parameters to the signature. Timestamp,
nonce, version, realm, callback and verifier are optional; an empty timestamp
and nonce are generated per send, and version defaults to 1.0. Every field
takes `{{variables}}` and `{{vault:name}}`, and a vault secret is unlocked for
the request's host. **Hawk** signs with SHA-256
(the default) or SHA-1 from an auth ID and key. **Payload hash** covers
`Content-Type` and the body, reading a streamed file once for it and not at
all when it is off; **ext**, **App** and **Delegation** add the
protocol's application data and Oz IDs. Timestamp and nonce are generated per
send when empty. Postman's Hawk **User** is kept for round-trips but is not
part of the MAC. **Akamai EdgeGrid** signs with the access token, client token
and client secret. **Base URL** overrides the host in the signature (a scheme
and path are ignored), and **Headers to sign** is a comma-separated, ordered
list of header names; POST bodies are hashed automatically over their first
128 KiB (EdgeGrid's `max-body` default), whether the body is in memory or
streamed from a file. Timestamp and nonce are generated per send when empty.
Copied cURL and code carry the signed header, query or body as they carry AWS
and JWT signatures, so an OAuth 1.0
signature is only valid for the timestamp and nonce it was made with. Code
generation never reads a streamed file body: AWS, a POST's EdgeGrid hash,
Hawk's payload hash and OAuth 1.0's body hash report that the request must be
sent instead, so the window's thread never waits on a file.
**Atlassian ASAP** signs a short-lived JWT with RS, PS or ES 256/384/512 and
sends it as `Authorization: Bearer`. Issuer, audience and key ID are required;
subject defaults to the issuer, `jti` and `iat` are generated, and `exp` is
the expiry in seconds (3600 by default) unless the additional claims object
sets an absolute `exp`. The claims object overrides the fields, including
`kid`; the private key accepts PEM, Postman's PKCS #8 data URI or base64 DER.
**NTLM** sends once without credentials, then answers the server's Type 1/2/3
challenge on one connection through the running capture proxy, so the
exchange is captured and upstream rules still apply. HTTPS works the same
way. The initial request and Type 3 carry the authored body; Type 1 sends
none, so a large POST does not close the connection the challenge needs. If
the server closes the connection after its challenge, the send fails as
**NTLM authentication failed** instead of showing a misleading 401. Redirects
follow the request's settings, while credentials stay on the original origin;
a same-origin redirect answers the challenge again. **Username**,
**Password**, **Domain** and **Workstation** take `{{variables}}` and
`{{vault:name}}`; when **Domain** is empty, a username written `DOMAIN\user`
or `user@domain` supplies the domain, and when **Domain** is filled the
username is sent as written, as Postman does. **Disable
retrying the request** sends once and returns the server's 401 without
answering the challenge, as Postman does. Only NTLMv2 is supported: a
challenge that negotiates NTLMv1's LM key fails with a clear message, LM
responses are never sent, and a server that accepts only NTLMv1 returns its
401. Channel binding (EPA) and the MIC are not sent, and NTLM's session
signing and sealing (used by SMB, not HTTP) are not implemented. A wrong
password's 401 after the third message is the response, not a retry. A rule
or script that rewrites the target (Map Remote) sends the request through a
separate upstream transport that does not keep the connection, so NTLM
cannot complete there. Copied
cURL and code carry no NTLM header, since the handshake needs the server's
challenge. NTLM is not available for WebSocket requests. Postman's `ntlm`
auth object, including `disableRetryRequest`, round-trips; Postman's
`oauth1`, `hawk` and `edgegrid` auth objects do too, with an OAuth 1.0
header/body switch that imports as Automatic when Postman sets
`addParamsToHeader` false. **Inherit** (the default for new
requests) uses the nearest folder or collection auth and says which one it is;
see [Collections, variables and the vault](#collections-variables-and-the-vault).

**Docs** shows the request's Markdown description, and **Edit** there changes
it. The collection's documentation view renders it too. **Settings** sets its transport choices: a timeout
in seconds (0–3600; 0 waits without a request limit), the HTTP version
(**Auto** negotiates HTTP/1.1 or HTTP/2 with the server; **HTTP/1.1** and
**HTTP/2** force one through the capture proxy, and **HTTP/2** fails with a
clear error when the origin does not negotiate it; a request with a
post-response script uses HTTP/1.1 under **Auto**, as Postman's sandbox does),
whether query rows are encoded automatically, whether to use the cookie jar,
whether to follow
redirects and how many, and whether to verify the TLS certificate. Turning
**Encode URL automatically** off sends Params rows as typed. Turning **Send
cookies from the jar** off sends no jar cookies and stores none from the
response; an explicit `Cookie` header still goes out. A **Unix socket or
named pipe** path sends an HTTP(S) request directly to that local endpoint
instead of through the capture proxy; the URL's host becomes the `Host`
header. WebSocket and the interactive protocol clients reject the setting
because they keep their own connection. Unset values inherit the
collection's and folder's **Request defaults**; the panel says when it is
using them and offers **Use collection defaults** to go back. Turning
certificate verification off accepts any certificate, including an impostor's:
the panel warns, and the setting applies to Send and Runner. An explicit 0
removes the editor's and Runner's per-request budget as well; **Stop** still
cancels the send. Checks keep inspecting the original response, so a request
with Checks stops at the first 3xx even when it would otherwise follow. NTLM
stays on HTTP/1.1 because its challenge and answer share one connection;
WebSocket, SSE, Socket.IO and gRPC keep their own protocol versions.
Client certificates and extra roots are configured once in **Settings →
Certificates**; a matching client certificate is still presented when
verification is off, while custom roots are used only when it is on.

### Client certificates, server certificates, custom roots and the signing CA

**Settings → Certificates** configures one client certificate per host and
extra roots for both authored sends and captured upstream TLS. A host may
include a port and may start with `*.`; without a port it applies to every
port. The most specific match wins. A certificate is either a PEM certificate
chain plus a PEM private key, or a PKCS#12/PFX file that contains both. An
optional passphrase is sealed in a private local file
(`certificates-secrets.json` plus a 0600 `certificates.key`); it never appears
in `settings.json`, a configuration export, a log, search or hover text.

The **Server certificates** card uses the same host patterns, formats and
sealed passphrases for the other side of a decrypted connection. When a
client's host matches, the proxy presents that chain during the TLS handshake
instead of minting a leaf with the MITM signing CA; unmatched hosts keep the
generated leaf. This is Proxyman-style custom server certificates: the client
must trust the chain you supply (and still needs the signing CA installed for
other hosts). The SAN must cover the configured host, including a matching
wildcard SAN for a `*.parent` pattern, and the key must match the certificate;
Save rejects a pair that does not. Files are read again on every handshake, so
a file that has become unreadable fails that connection and explains the path
and reason in the connection details rather than falling back to a generated
certificate. Blind tunnels are unchanged: their clients own TLS and the proxy
cannot inject a chain.

Certificate, key and CA files are referenced by local path and read on every
send or connection. A missing, unreadable, malformed or wrongly decrypted file
fails the send with the path and reason; vscroxy never continues without a
configured certificate. PEM private keys may be unencrypted, legacy RFC 1423
encrypted, or encrypted PKCS#8; PKCS#12 may use modern AES/PBES2 encryption.

The same configuration applies to Send, the Collection Runner,
`vscroxy-cli run`, `load` and `ab`, desktop control (CLI/MCP) collection runs, WebSocket
and WSS sends, SSE sessions, gRPC calls, Socket.IO sessions and MCP HTTP sessions. A client
certificate is presented even when the request turns certificate verification
off: mTLS is independent of verifying the server. Captured traffic presents the
certificate after HTTPS decryption, and reverse proxies to `https://` remotes
use the same upstream certificate and roots. Redirects are followed per hop:
each `https://` request uses the certificate and roots for its own host, and a
hop to plain `http://` reads no certificate files. A cross-host redirect
therefore presents the destination's certificate, never the origin's.

**Trust system roots** is on by default. Turning it off trusts only the listed
PEM roots (plus the running proxy's own CA where a connection goes through
capture). Custom roots are additional trust for verified connections; they do
not disable verification. The request Settings page's **Verify TLS certificate**
switch is per request: off accepts any certificate from this send's client
(a decrypted upstream is still verified by the proxy), and an explicit on
verifies even a host on the per-domain allow list under **Settings → HTTPS decryption**.
The allow list applies to a decrypted host and to an authored send through an
encrypted tunnel; leaving the switch at its default lets it apply on whichever
leg verifies the certificate. A client certificate is still presented either
way.

A captured host that is not decrypted is a blind tunnel: vscroxy cannot add a
client certificate or re-verify the upstream for another client, so that
client program must do that itself. An authored send through a tunnel uses the
request's own certificate, roots and allow list above. Captured WebSocket
upstream TLS is verified like other decrypted traffic; custom roots apply, and
the per-domain allow list is the exception.

The **MITM signing CA** section at the top of Settings → Certificates replaces
the app-generated `vscroxy CA` with your own CA certificate and private key
(RSA or ECDSA, PEM). The certificate must be a CA, be currently valid, and match
the key. The public certificate is copied to
`~/.vscroxy/ca/custom-ca-cert.pem`; the private key is sealed in
`certificates-secrets.json` and never written to `settings.json`, a
configuration export or a log. New connections are signed by the imported CA,
so clients must trust that certificate instead; **Use app-generated CA**
restores the generated one. Generated leaves for IP-literal hosts include an IP
subject alternative name.

**OAuth 2.0** gets an access token with the authorization code grant with PKCE
(the default), the authorization code grant, the implicit grant, client
credentials or the password grant, and sends it as `Authorization: Bearer …`
(or the header prefix you set). The interactive grants open the sign-in in your
browser, which returns to a loopback address this app listens on:
`http://127.0.0.1` on a free port unless **Callback URL** names a `127.0.0.1`,
`localhost` or `[::1]` address; register it with the provider. The implicit
grant returns its token in the redirect fragment; the callback page posts that
fragment back to the loopback listener, so it never reaches another server.
**Get new access token** in the Auth settings starts that; client credentials
and the password grant need no click, as the first send gets a token. A token is
reused until 30 seconds before it expires, then refreshed with its refresh
token, or fetched again for the grants without a sign-in.

Tokens are kept in `~/.vscroxy/oauth-tokens.json`, sealed with the vault key;
the file holds no plaintext token, and another key cannot open it. The
**Saved access tokens** list in the Auth tab shows each token's label, expiry
and masked value. **Refresh** renews it with its refresh token, or starts the
browser sign-in again when the grant needs one; **Delete** removes it. Opening
the list, or the first OAuth send after a restart, opens the vault (and may ask
the system for the key). **Clear token** forgets the current configuration's
token; do that after changing a secret or password, which are not part of what
identifies a token. Every field takes `{{variables}}`; a `{{vault:name}}` there
is unlocked for the access token URL's host, the one that receives it. Token
requests go through the proxy, so they are in Capture like any other exchange
(decrypted only when HTTPS decryption covers the host). **Copy as cURL** includes
the token the app holds.

Body supports a raw editor with line numbers, JSON highlighting, undo and
**Format**, plus URL-encoded fields and multipart text/file parts with duplicate
keys, disabled rows and a 16 MiB total form limit. The body's type and **Format**
share the Body tab's row instead of a toolbar of their own. File paths are
stored, not file contents; sending or generating code reads the selected local files.

A form keeps the Content-Type you write when it fits the body: any `multipart/…`
type, or `application/x-www-form-urlencoded`, with its parameters. The app always
writes the multipart `boundary`, because it must match the body, in a header row
and in a pre-request script alike. A row with any other type is replaced by the
form's own; a script that sets another type, or removes the header, is obeyed.
To send a boundary of your own, write the whole body in **Raw**. **Copy as cURL**
keeps a multipart type other than `multipart/form-data`; code for other
languages always sends `multipart/form-data`.

**Binary** sends a single file as the entire body, without multipart wrapping.
Choose **Body → Binary → Choose file…**, or enter a local path such as
`{{upload_path}}`. Paths support variables (including pre-request script and
Runner data values); relative paths are relative to the app's working directory,
not the collection file. Files must be regular files up to 16 MiB; empty files
are allowed. Each send reads the current bytes without text conversion or
variable substitution inside the file. Missing, unreadable or oversized files
fail before sending, never falling back to an inactive raw body. Content-Type
defaults to `application/octet-stream`; set it in Headers to override it.
A pre-request script that explicitly updates `pm.request.body.raw` or calls
`pm.request.body.update(...)` replaces the file with that raw body.
Saving a request or exporting it to Postman keeps only the file reference,
not the file bytes; the receiving machine must have the file or select another.

**GraphQL** provides separate **Query** and **Variables** editors under
**Body → GraphQL**, with GraphQL/JSON highlighting, find and undo. Enter a
query or mutation; a document with several operations uses the Operation
selector described below. **Variables** is a JSON object, or blank to send `{}`;
**Format** indents its JSON without expanding placeholders. On **Query**,
**Format** uses the GraphQL parser/formatter, preserving parsed semantics
and producing stable output. It never expands templates or edits Variables;
invalid syntax or a format that cannot preserve semantics leaves the query
unchanged and reports an error. Limits are 1 MiB source, depth 64 and 16384
tokens. In particular, variable-definition directives are rejected because
the upstream formatter would omit them. Block strings may become equivalent
quoted strings; comment placement follows the upstream formatter. Both fields support
`{{variables}}`, dynamic values, Vault references and pre-request script/Runner
values. Expansion is textual, as with Raw JSON: escape JSON string values when
needed. Sending validates the expanded variables as an object and encodes
`{"query": "…", "operationName": "…", "variables": {…}}`, omitting
`operationName` only for a lone anonymous operation, and defaulting
Content-Type to `application/json` unless you set it. An empty query, invalid
variables or a multi-operation document without a choice fail before sending.
The HTTP method stays the one selected; use POST for the JSON envelope.
Saved requests, restored drafts and Postman collections keep query, variables
and the selected operation separately, including unexpanded templates;
switching body types keeps inactive edits but never sends them. Code/cURL
export uses the same JSON encoding without expanding secrets (variables must
already be valid JSON for code export).
A script's explicit raw-body assignment or `pm.request.body.update(...)`
replaces GraphQL encoding, as it does forms.

A document whose selected operation is a **subscription** also offers
**Subscription transport**: `HTTP POST` (the default), `graphql-ws` or
`graphql-transport-ws`, with a wait in milliseconds (100–60000, default 5000).
The two WebSocket transports perform the protocol's connection handshake,
send the subscription with the expanded query, variables and operation name,
and collect `next`/`data` payloads until the server completes it or the wait
ends. Replies stop at the WebSocket client's limits (200 messages or 1 MiB);
the result then carries `X-Vscroxy-Truncated: true`. Legacy `ka` keep-alives
are ignored, while only `graphql-transport-ws` pings are answered with
`pong`. The result appears as a 101 session whose body is the payload array, so
Checks and post-response scripts can inspect it like a WebSocket exchange.
Postman has no subscription transport field, so an exported request keeps its
document but falls back to HTTP POST when imported.

**Schema and operations.** **Fetch schema** sends the standard introspection
query as a POST to the same URL through the proxy. Variables, request and
inherited auth, request settings, cookies and the proxy apply; scripts and
checks do not run, so a schema read cannot change the body or a variable
scope. **Load schema…** accepts an SDL document up to 4 MiB or a standard
introspection JSON response up to 8 MiB. Either way the schema is normalized
to SDL and saved with the request, as a gRPC request keeps its descriptors, so
it stays with the saved request and needs no network later. **Refresh schema**
fetches it again; a failed refresh keeps the saved schema and shows the
reason, such as the server disabling introspection. Fetching uses POST; an
endpoint that only accepts GET needs a schema file instead. Postman
collections have no per-request schema field, so exporting a request does not
carry the schema.

With a schema loaded, the Query editor completes fields, arguments, types,
enum values, inline-fragment `on` types and variable types, and adds
`__typename` on composite types. Arguments already present are omitted.
Hovering a field, argument, type, enum value, directive or variable shows its
type and description. Unknown fields and arguments, fragments on the wrong
type and other executable-document errors are underlined with a diagnostic;
a half-typed document is not diagnosed until it parses. `{{variables}}` still
win while their completion is open, and their undefined-name diagnostics stay.
The schema's own types and descriptions are used; nothing is sent while
completing.

A document with several operations shows an **Operation** selector in the
Body tab. Sending includes the chosen `operationName`; a parseable document
with one named operation always uses that operation, even when a saved choice
is stale, and an anonymous single operation omits the field. A parseable
multi-operation document with no choice fails before sending rather than
letting the server guess. A malformed document is sent as authored, with a
saved GraphQL name when there is one, so an API client can test the server's
error handling. A saved name that no longer matches an operation is kept. With
several operations it is sent for the server to report; with one operation
Send uses that operation's name. The Operation row shows **Select operation**
instead of silently replacing it. An invalid `operationName`, such as one from
an imported collection, is rejected locally. The choice is saved
with the request, round-trips through Postman's GraphQL body, and is used by
cURL and code export because they share the same JSON envelope. Capture's
GraphQL operation column, filters and rules therefore see the selected
operation.
**Generate variables** on the Variables tab fills an empty editor from the
selected operation's variable definitions: enums use their first value, input
objects include their fields (up to depth three and 20 fields), lists are
empty, and custom scalars are `null`. It never overwrites authored variables.
Schema diagnostics are skipped while the query contains `{{…}}` templates.
The introspection query deliberately omits newer fields such as
`isRepeatable` for June 2018 compatibility, so a repeatable custom directive
used twice may be reported as an error; completion and hover still work.

**Scripts** edits the pre-request and post-response scripts in the same reader as
the body, with JavaScript highlighting, find and undo. **Send** runs through the
proxy and shows the response body (Pretty, Raw or Hex, with JSON highlighting),
headers, cookies, timing and test results beside or below the editor. Drag
the divider to resize the panes. Expand **Last sent** to see what you sent;
the result stays visible if you edit the draft. For a draft opened from a
capture, **Compare with source** replaces the result with a comparison and
**Back to response** returns to it. The inline response preview is limited to
8 MiB. Look in Live for the exchange if recording is on.

**Save body…** (the save icon beside a Requests response, or **Body → … →
Save body…** in Capture) saves the retained, decoded body bytes without Pretty
formatting, Hex encoding, headers or redaction. Binary and empty bodies are
supported. A large captured body is streamed from its retained file, not from
the truncated display preview. An incomplete body, missing retained file or
size mismatch fails without replacing an existing destination. If a Requests
response exceeds its 8 MiB retained preview, save the complete body from
Capture instead. Canceling the native save dialog writes nothing. The selected
response is fixed when saving starts, even if another request is sent meanwhile.
Saved bodies may contain credentials; review them before sharing.

**Cookies…** manages the cookie jar shared by Requests, Runner, request scripts
and the interactive SSE, WebSocket, Socket.IO and MCP HTTP clients. Set-Cookie, redirects,
domain/path restrictions, expiry, Secure and HttpOnly are respected. Values are
masked by default; reveal one row to read it. Cookies can be added, deleted,
cleared by domain or cleared all. **Keep cookies after quitting** is off by
default because cookie values are credentials. When it is on, only cookies with
an expiry are saved to `~/.vscroxy/cookies.json` (0600); session cookies are
never written, and the file is outside collections, exports and configuration
import/export. Writes are debounced by about half a second and flushed on quit;
a response that sets only session cookies never writes. Turning the option off
removes the file. Raw capture Replay does not use this jar. In a captured
exchange's Cookies tab, **Save cookies to jar** copies both the request's
`Cookie` values and the response's `Set-Cookie` values into the request jar
for that exchange's URL; response attributes such as domain, path and expiry
are kept. Saved auth,
environment variables and request history may
contain credentials: local files are private (0600), not encrypted. Prefer
`{{variables}}` and review exports before sharing. OpenAPI
draft generation explicitly warns that structured forms and auth need manual
schema/security definitions; it does not copy their secrets or file paths.

Send and Runner use the same execution order: pre-scripts (collection, then each
folder, then the request) → variable validation
(when Checks are enabled) → expansion, vault secrets and auth/form encoding →
send → checks and post-scripts in the same collection → folder → request order. Pre-scripts see authored templates (`pm.request.url`,
`pm.request.body` and headers may still contain `{{names}}`), not the
previously expanded request, and variables they set affect this send's URL,
headers, auth and form fields. Method/URL/body edits are retained; an explicit
body assignment, even an empty string, overrides structured forms, and header
changes override generated headers. Expansion happens once with the final
variables. cURL export encodes the draft without executing scripts.

`vscroxy-cli ab` replays one collection or a saved session against two
environments and reports structural differences per endpoint as JSON or JUnit;
it compares status, content type and JSON shape rather than values, and a saved
session can be pointed at two hosts with `--base-a` and `--base-b`. Session
replay runs only GET, HEAD and OPTIONS unless `--include-unsafe` is given, and
strips captured credential headers unless `--keep-credentials` is given;
`--header-a` and `--header-b` supply per-side auth.

### Postman scripts

Request scripts use Postman's `pm` API, so scripts from an imported collection
run as they are. Each runs as the body of an async function, so `await` works
at the top level, with ten seconds of CPU-bound run time (time spent waiting
on `pm.sendRequest` or a timer does not count).

- **Variables**: `pm.environment`, `pm.globals`, `pm.collectionVariables` and
  `pm.variables` (`get`, `set`, `unset`, `has`, `clear`, `toObject`,
  `replaceIn`). `pm.variables.get` reads the effective value; `pm.variables.set`
  is local to the send, or to the rest of a Runner run. Environment, global and
  collection writes are saved when the send finishes. A value a script sets
  keeps its JavaScript type for `get` and `toObject` for the rest of the run;
  when it is expanded in `{{name}}` or written to an environment file, objects
  and arrays use JSON text and primitives use `String(value)`. `pm.iterationData`
  (`get`, `has`, `toObject`) reads the Runner data file's current row and is
  read-only; it is empty for a Send or a run without a data file.
- **Request**: `pm.request.method`, `pm.request.url` (`toString()`,
  `getHost()`, `getPath()`, `getPathWithQuery()`, `getQueryString()`,
  `getRemote()`, `getRaw()`, `query.add/upsert/remove/get`, and the
  `protocol`, `host`, `port`, `path`, `query`, `hash` and `variables` fields),
  `pm.request.headers`
  (`add`, `upsert`, `remove`, `get`, `has`, `toObject`) and `pm.request.body.raw`.
  In a pre-request script, `pm.request.auth` is the auth the request sends,
  inherited auth included. `type` reads and sets any Postman auth name
  (`bearer`, `basic`, `apikey`, `digest`, `noauth`, `oauth2`, `oauth1`, `jwt`,
  `awsv4`, `hawk`, `edgegrid`, `asap`, `ntlm`). `get(field)` and `set(field, value)`
  use the same names as Postman's import and export: `token` for bearer;
  `username` and `password` for basic and digest; `key`, `value` and `in` for
  apikey; oauth2 `grant_type`, `authUrl`, `accessTokenUrl`, `clientId`,
  `clientSecret`, `scope`, `username`, `password`, `redirect_uri`,
  `client_authentication`, `headerPrefix` and `addTokenTo`; oauth1
  `consumerKey`, `consumerSecret`, `token`, `tokenSecret`, `privateKey`,
  `signatureMethod`, `timestamp`, `nonce`, `version`, `realm`, `callback`,
  `verifier`, `addParamsToHeader`, `includeBodyHash` and
  `addEmptyParamsToSign`; hawk `authId`, `authKey`, `algorithm`, `user`,
  `nonce`, `timestamp`, `extraData`, `app`, `delegation` and
  `includePayloadHash`; awsv4 `accessKey`, `secretKey`, `region`, `service`
  and `sessionToken`; ntlm `username`, `password`, `domain`, `workstation` and
  `disableRetryRequest`; jwt `algorithm`, `secret`, `isSecretBase64Encoded`,
  `privateKey`, `payload`, `header`, `addTokenTo`, `headerPrefix` and
  `queryParamKey`; edgegrid `accessToken`, `clientToken`, `clientSecret`,
  `baseURL`, `nonce`, `timestamp` and `headersToSign`; asap `alg`, `iss`,
  `aud`, `kid`, `sub`, `exp`, `privateKey` and `claims`. Switches read as
  booleans and accept `true`/`false`. Values the app always uses, such as
  signing in headers rather than the query, read their fixed value and refuse
  to change. Edits change only the request that is sent; the saved request
  keeps its auth.
- **Response**: `pm.response.code`, `status`, `responseTime`, `responseSize`,
  `headers`, `text()`, `json()` and the Postman assertions under
  `pm.response.to` (`have.status`, `have.header`, `have.body`, `have.jsonBody`,
  `have.jsonSchema`, `be.ok`, `be.success`, `be.error`, `be.json` and the rest,
  with `not`).
- **Tests**: `pm.test(name, fn)`, including async functions and `done`
  callbacks, `pm.test.skip`, and `pm.expect`, which is Chai 4's `expect`.
  The **Tests** tab shows why a test failed.
- **Flow**: `pm.sendRequest` (callback or `await`; sent through the proxy, so it
  is captured too), `pm.execution.skipRequest()` in a pre-request script,
  `pm.execution.setNextRequest(name)` or `(null)` in the Runner, and
  `pm.execution.runRequest(requestId, { variables })`, which sends another saved
  request and returns its response, or `null` if that request calls
  `skipRequest`. The called request uses its own folders' auth, scripts and
  variables; the `variables` overrides and the caller's `pm.variables` apply to
  it, and its tests, console output and environment or global changes join the
  caller's run. A script calls it at most ten times, requests nest five levels
  deep (a cycle stops with an error), and a name shared by two requests is
  refused, so call requests by ID. The desktop Send and Runner, MCP runs and
  `vscroxy-cli run` reach any request in the collection. Limitation:
  `vscroxy-cli load` has no request lookup, so there such a call fails with
  “not available in this run”. Postman documents `runRequest` as unsupported in
  Newman; this app does not run Newman. `pm.info`,
  `pm.cookies` (the cookie jar's cookies for the request URL),
  `pm.cookies.jar()` (`get(url, name)`, `getAll(url)`, `set(url, name, value)`,
  `unset(url, name)` and `clear(url)` on the send's jar, each with an optional
  callback or `await`; `unset` and `clear` remove only that URL's host),
  `pm.response.cookies` in a post-response script (the response's Set-Cookie
  names and values, read with `get`, `has`, `toObject` and the other helpers
  of `pm.cookies`),
  `console.log/info/warn/error`, `atob` and `btoa` are available.
- **Vault**: `await pm.vault.get(name)`, `set` and `unset` work only after
  **Let scripts use pm.vault** is turned on in **Vault…**. A read follows the
  secret's allowed domains for the request's host; a secret a script adds has
  none. Scripts can log what they read: Console output is not redacted.
- **Postman's legacy globals**: `tests["name"] = bool`,
  `postman.setEnvironmentVariable` and the other `postman.*` variable calls,
  `responseBody`, `responseCode` and `responseHeaders`.

**JSON Schema**: `pm.response.to.have.jsonSchema(schema, options)` and
`pm.expect(data).to.have.jsonSchema(schema, options)` use the embedded Ajv
6.12.6 validator, with Draft-07 by default. Like Postman, the schema argument
must be an object, all validation errors are collected by default, and the
optional second argument accepts Ajv 6 options such as `allErrors`, `format`,
`coerceTypes` and `useDefaults`. Each assertion has its own validator, so options
and registered schemas do not leak to another assertion. Both forms support
`.not`; an invalid schema or non-JSON response is still an error, not a successful
negated check. Local `$ref` references work; other schemas can be supplied with
`options.schemas`, but are never downloaded from the network or read from disk.
Async schemas (`$async`) are not supported. Validation runs within the script's
normal time budget; scripts that do not use schema assertions do not load Ajv.

**Script libraries**: request scripts can `require` the modules Postman's
sandbox exposes (also through `pm.require`); rule scripts, addons and Code
Mocks can `import` them. The supported names are:

- `chai` 4.5.0, `lodash` 4.18.1, `crypto-js` 4.2.0 and `moment` 2.31.0, the
  libraries already used by `pm.expect` and the script API.
- `ajv` 6.12.6, `tv4` 1.3.0, `cheerio` 0.22.0, `xml2js` 0.6.2,
  `csv-parse/lib/sync` 1.2.4, `uuid` 3.4.0, `postman-collection` 5.3.1,
  `liquid-json` 0.3.1 (also `json`) and `backbone` 1.6.0.
- The Node built-ins Postman's browser sandbox shims: `assert` 2.0.0,
  `buffer` 6.0.3, `events` 2.1.0, `os` (os-browserify 0.3.0), `path`
  (path-browserify 0.0.1), `process`/`_process` 0.11.10, `punycode` 2.3.1,
  `querystring` (querystring-es3 0.2.1), `stream` (stream-browserify 2.0.2),
  `string_decoder` 1.3.0, `url` 0.11.0, `util` 0.12.3, `fs` and `timers`.
- `atob` and `btoa` are both globals and `require` names. Postman's docs mark
  `atob`, `btoa`, `crypto-js` and `tv4` as deprecated but its sandbox still
  exposes them, and vscroxy keeps them for imported collections.

These are embedded or bundled into the app; no Node.js, npm installation or
network download is needed. The Postman-sandbox versions are used except where
noted: Chai is 4.5.0 (Postman 4.4.1), CryptoJS 4.2.0 (Postman 3.3.0), Ajv
6.12.6 (Postman 6.12.5, the patched release) and Moment 2.31.0 (Postman
2.30.1). `cheerio`, `xml2js`, `csv-parse`, `tv4`, `uuid` and
`postman-collection` are the exact versions Postman's sandbox pins.

Each module loads on first use and is cached within that script, but every
pre-request, post-response, rule script and mock gets fresh exports, including
on subsequent runs. A script that never requires a module does not pay to load
it. Changing `moment.locale()`, `moment.updateLocale()` or
`moment.defaultFormat` affects only the script that changed it. Use
`const _ = require('lodash')` and `const moment = require('moment')`.

Postman's legacy globals are available too: `Buffer`, `xml2Json`, `_`,
`CryptoJS`, `tv4`, `cheerio`, `Backbone`, `atob`, `btoa` and the timer
functions. `xml2Json` is the same wrapper Postman uses: xml2js with
`explicitArray: false`, `async: false`, `trim: true` and `mergeAttrs: false`.
`Buffer` and the other globals load their library on first access.

Timers are script-scoped and real. `setTimeout`, `setInterval`,
`setImmediate`, `clearTimeout`, `clearInterval`, `clearImmediate` and
`queueMicrotask` exist, and `await` works with them. Callbacks run after the
script body in due order, before `pm.test` results are collected; a delay
really waits, so a long delay stalls the app until it fires. The delays one
hook waits in total are limited to 10 seconds, and a timer past that fails the
hook instead of sleeping; waiting does not consume the CPU budget. An interval
keeps firing until it is cleared or the ten-second script budget interrupts
it. There is no Node event loop and no I/O timer: use `pm.sendRequest` for
network work.

Moment is the latest 2.x release (2.31.0) in the line Postman's sandbox loads
(2.30.1), the same minified build without locale files, with only its built-in
English locale: `moment.locale('zh-cn')` and `moment.locale('en-gb')` stay `en`,
and locale data is not read from disk. Its local time is the Go process's local
time zone, the same zone as `Date`; `moment.utc()` is unaffected. Parse,
format, arithmetic, diff and boundaries match Node for valid wall-clock times,
including both DST transitions and the repeated fall-back hour. A wall clock
inside a spring-forward gap follows Go's normalization rather than V8's:
2024-03-10T02:30 in America/New_York is 01:30 -05:00 here and 03:30 -04:00 in
Node. goja has no `Intl`, so moment cannot auto-detect a system locale.

The Node modules are browser shims, not Node itself. `fs` is an empty object
(Postman's sandbox has no filesystem), `os.platform()` returns `browser`,
`stream` has no sockets or files, and `process` is the small browser shim with
`env`, `nextTick` and `browser: true`. There is no `net`, `http`, `https`,
`zlib`, `child_process` or real `crypto` module; `crypto.getRandomValues` is
provided for `uuid`, and `crypto-js` supplies hashes. `path-browserify` is the
older POSIX-only build Postman uses, so `path.parse` is absent; querystring-es3
does not have Node's `escape`/`unescape` helpers. Backbone models,
collections and events work, but `Backbone.View` needs a DOM and jQuery, which
the sandbox does not have. cheerio 0.22.0 and csv-parse 1.2.4 are old but are
the versions Postman pins. sax does not expand DTD entities, so xml2js does not
resolve external or recursive entities.

```javascript
const cheerio = require('cheerio');
const xml2js = require('xml2js');
const parse = require('csv-parse/lib/sync');
const Ajv = require('ajv');
const uuid = require('uuid');

pm.test('parse the response', () => {
  const $ = cheerio.load(pm.response.text());
  pm.expect($('title').text()).to.equal('Orders');
  pm.expect(parse(pm.response.text(), { columns: true })).to.have.lengthOf(3);
  pm.expect(uuid.v4()).to.match(/^[0-9a-f-]{36}$/);
});
```

**Insert snippet** above the editor adds common code, including cheerio,
xml2js, csv-parse, Ajv, uuid and Buffer examples. Besides addons (see Scripts
above), only these exact module names are supported, not npm packages, file
paths, URLs or submodules such as `lodash/fp`. `pm.visualizer` and real
filesystem or network I/O from a library are still not available.

**Console** in the response area shows phase-tagged `console.log(...)` output,
variable-write names (not their values), and setup/network/script errors,
including script filename and line when available. It remains available when
pre-script/setup fails before a response exists. Output is bounded to 200
messages / 4096 bytes per message; truncation is explicit. Scripts can still
log secrets: Console and retained records are not automatically redacted.

**Variables** edits environments as name/value rows, with add/remove, masked
values and explicit reveal. Empty values and whitespace are preserved; duplicate
or invalid names block saving. Only one environment is active. **Globals** in the
same dialog apply under every environment. Both are plaintext local storage;
secrets belong in the vault. **Request variables** beside the target origin expands
the draft's referenced names, environment source and unresolved state; pre-scripts
may supply missing values later. Retained runs show the referenced values after
pre-script and before expansion, distinguishing run input (environment snapshot
or a preceding Runner step) from pre-script writes. Post-script changes do not
rewrite this snapshot. Values stay masked until revealed.

If a file of the request library (below) or `env.json` cannot be read, its
error and path remain visible and writes to that asset are blocked, including
script variable saves and library imports. Repair the affected file or move it
aside as a backup, then choose **Reload local assets** to retry reading. This never deletes or
resets the original file automatically. Missing files are valid empty assets.
A proxy initialization failure shows the actual error and no sample traffic;
local request/environment assets remain accessible for offline editing.

### Collections, variables and the vault

Choose **New collection** in the command palette, the Collections **⋯** menu
or the empty sidebar. New collections start with **None** for auth. Subfolders
and requests imported from an API contract start with **Inherit**.

A request's collection path (`Shop/Orders`) is a chain of levels: the collection
`Shop`, then the folder `Orders`. Right-click a request or a section in the
sidebar, or open the request's **⋯** menu, to edit **Collection “Shop”
settings…** or **Folder “Orders” settings…**. Each level has its own **Auth**,
pre-request and post-response **Scripts**, **Variables** and a **Description**.
The **Name** at the top of the same dialog renames that collection or folder:
its requests, folders and settings move together, and open tabs follow.

- **Auth**: a request whose Auth is **Inherit** sends the nearest level's auth
  that is not itself Inherit; if none has one, it sends no auth.
- **Scripts** run from the collection down to the request, for the pre-request
  and the post-response phase alike. Console lines name the level they came from.
- **Variables** resolve narrowest first: script writes, then the Runner data
  file's row, then run input (the active environment or a preceding Runner
  step), then the nearest folder up to the collection, then globals. Disabled
  rows are skipped. **Request variables** names the source of each value.
- **Initial and Current values**: every environment, global, collection and
  folder variable has a shared **Initial** value and a local **Current** value.
  Initial is saved with the environment export or the collection directory, and
  with a project folder environments and globals Initial values go to
  `.vscroxy/environments.json` there, so they can be committed to Git. Current
  stays in `~/.vscroxy/env.json` on this machine and is never written to the
  project folder, the collection directory or an export. Sends
  use a nonempty Current and fall back to Initial when Current is empty; an
  explicit empty Current therefore means “no local override”, as in Postman. A
  Current-only row with no Initial still defines an empty local value, which
  credential slots use. Scripts (`pm.environment.set`, `pm.globals.set`,
  `pm.collectionVariables.set` and their `unset`) write Current only; Initial
  stays as the shared file has it. With **No environment** selected, a change
  from `pm.environment.set` activates `default`, creating it if needed. Select
  an environment before sending to keep script writes in that environment.
  An `unset` clears the Current override, so
  the Initial value applies again during the rest of the run and on later
  sends, and a Current-only name becomes undefined. The Variables dialog and a
  collection's or folder's Variables tab show both columns. **Persist current**
  copies a non-sensitive Current into Initial (so the next save or export
  carries it); credential slots and credential-like names stay local, and the
  bulk action reports how many it skipped. Names are split on camelCase and
  separators before masking, so `accessToken`, `apiKey`, `clientSecret`,
  `pwd`, `pass`, `bearer` and `jwt` are treated like `token` and `password`.
  **Reset current** drops the local override. The Current column is masked by
  default; the eye reveals both columns. Postman environment, globals and
  collection imports map Postman's `value` to Initial; Hoppscotch and Insomnia
  current or confidential values become local Current values. Exports write
  Initial and never Current.
- **Dynamic variables** follow Postman's complete list of 118 names (checked
  2026-11-08 against
  https://learning.postman.com/docs/tests-and-scripts/write-scripts/variables-list/).
  Each occurrence is generated again on every send, written as `{{$guid}}`.
  In scripts, use `pm.variables.replaceIn('{{$randomFirstName}}')`. Names are
  case-sensitive; a defined variable with the same name wins, even if its value
  is empty. Unknown names stay unresolved. The names are:
  - **Common**: `$guid`, `$timestamp`, `$isoTimestamp`, `$randomUUID`.
  - **Text, numbers, and colors**: `$randomAlphaNumeric`, `$randomBoolean`,
    `$randomInt` (0–1000), `$randomColor`, `$randomHexColor`,
    `$randomAbbreviation`.
  - **Internet and IP addresses**: `$randomIP`, `$randomIPV6`,
    `$randomMACAddress`, `$randomPassword`, `$randomLocale`, `$randomUserAgent`,
    `$randomProtocol`, `$randomSemver`.
  - **Names**: `$randomFirstName`, `$randomLastName`, `$randomFullName`,
    `$randomNamePrefix`, `$randomNameSuffix`.
  - **Profession**: `$randomJobArea`, `$randomJobDescriptor`,
    `$randomJobTitle`, `$randomJobType`.
  - **Phone, address, and location**: `$randomPhoneNumber`,
    `$randomPhoneNumberExt`, `$randomCity`, `$randomStreetName`,
    `$randomStreetAddress`, `$randomCountry`, `$randomCountryCode`,
    `$randomLatitude`, `$randomLongitude`.
  - **Images**: `$randomAvatarImage`, `$randomImageUrl`, `$randomAbstractImage`,
    `$randomAnimalsImage`, `$randomBusinessImage`, `$randomCatsImage`,
    `$randomCityImage`, `$randomFoodImage`, `$randomNightlifeImage`,
    `$randomFashionImage`, `$randomPeopleImage`, `$randomNatureImage`,
    `$randomSportsImage`, `$randomTransportImage`, `$randomImageDataUri`.
  - **Finance**: `$randomBankAccount`, `$randomBankAccountName`,
    `$randomCreditCardMask`, `$randomBankAccountBic`,
    `$randomBankAccountIban`, `$randomTransactionType`, `$randomCurrencyCode`,
    `$randomCurrencyName`, `$randomCurrencySymbol`, `$randomBitcoin`.
  - **Business**: `$randomCompanyName`, `$randomCompanySuffix`, `$randomBs`,
    `$randomBsAdjective`, `$randomBsBuzz`, `$randomBsNoun`.
  - **Catchphrases**: `$randomCatchPhrase`, `$randomCatchPhraseAdjective`,
    `$randomCatchPhraseDescriptor`, `$randomCatchPhraseNoun`.
  - **Databases**: `$randomDatabaseColumn`, `$randomDatabaseType`,
    `$randomDatabaseCollation`, `$randomDatabaseEngine`.
  - **Dates**: `$randomDateFuture`, `$randomDatePast`, `$randomDateRecent`,
    `$randomWeekday`, `$randomMonth`.
  - **Domains, emails, and usernames**: `$randomDomainName`,
    `$randomDomainSuffix`, `$randomDomainWord`, `$randomEmail`,
    `$randomExampleEmail`, `$randomUserName`, `$randomUrl`.
  - **Files and directories**: `$randomFileName`, `$randomFileType`,
    `$randomFileExt`, `$randomCommonFileName`, `$randomCommonFileType`,
    `$randomCommonFileExt`, `$randomFilePath`, `$randomDirectoryPath`,
    `$randomMimeType`.
  - **Stores**: `$randomPrice` (0.00–1000.00), `$randomProduct`,
    `$randomProductAdjective`, `$randomProductMaterial`, `$randomProductName`,
    `$randomDepartment`.
  - **Grammar**: `$randomNoun`, `$randomVerb`, `$randomIngverb`,
    `$randomAdjective`, `$randomWord`, `$randomWords`, `$randomPhrase`.
  - **Lorem ipsum**: `$randomLoremWord`, `$randomLoremWords`,
    `$randomLoremSentence`, `$randomLoremSentences`, `$randomLoremParagraph`,
    `$randomLoremParagraphs`, `$randomLoremText`, `$randomLoremSlug`,
    `$randomLoremLines`.

  Output shapes follow Postman's `postman-collection` generators and the
  `@faker-js/faker` 5.5.3 release it pins: dates are JavaScript
  `Date.toString()` values (`Sat Mar 02 2019 09:09:26 GMT+0530 (...)`), IBANs
  carry valid mod-97 check digits, BICs are 8 or 11 characters,
  `$randomLoremParagraphs` separates three paragraphs with faker's newline,
  space, carriage return (`"\n \r"`), and image URLs use the pinned faker
  provider (`http://placeimg.com/640/480`; the docs page still shows the older
  lorempixel examples). The words come from small built-in vocabularies, not
  faker's full locale data. Generated fields are independent: a full name is
  not tied to separate first/last-name variables. Generated domain names, URLs
  and email addresses look real and may resolve; they are test data, not
  reserved destinations. Generation does not access the network and does not
  guarantee that phone numbers or IP addresses are reachable. Passwords and the
  other random values are test data, not production credentials.

**Variable hints** appear in the URL, Params, Headers, Body (raw, GraphQL,
form and binary path) and Auth fields. Typing `{{` opens a list of variables
from the active environment, the request's collection and folders, globals,
the dynamic `$...` names, and Vault names when the Vault is unlocked; each row
names its scope. In the GraphQL Query editor the same popover also carries
schema fields, arguments, types and enum values; an open `{{` reference takes
precedence over the schema list. Choosing one inserts `{{name}}`. In a
single-line input the list is a popover below the field; in the raw body and
GraphQL editors it appears below the caret after the first variable-name
character or on Ctrl+Space (the editor does not open a list for the bare
braces). Hovering a field shows every variable in it with the resolved value
and source; hovering a token in a code editor shows that token. Vault values
and credential-like names are masked. A name no scope defines is shown in the
danger color in a single-line field and underlined with an "Undefined variable"
diagnostic in a code editor; it stays literal when sent. Vault names are
listed only once the Vault is unlocked, so unlocking is not a side effect of
opening a completion.

A level's **Description** is Markdown. The collection or folder menu's **View
documentation…** shows it read-only, followed by every request under it with its
method, name, URL, description, headers, body, auth summary, saved examples and
generated JavaScript, Python and Go code samples. Auth tokens, passwords,
secrets and credential headers such as `Authorization` and `Cookie` are shown
hidden, never expanded. **Export Markdown…** and **Export HTML…** write the same
documentation to a file; the HTML page is self-contained, with inline styles and
no scripts or external assets. Request descriptions are edited on the request's
**Docs** tab. **Request defaults** in the same settings dialog set the timeout,
redirect behavior and TLS verification requests under that level inherit; a
request's **Settings** tab overrides them field by field.

#### Import and export

**Collection options → Import…**, **Manage → Session → Import…** and the command
palette read a Postman Collection v2.0 or v2.1 file, an environment or a
globals export, an Insomnia v4 JSON or v5 YAML export, a Hoppscotch
collection or environment JSON export, a Swagger 2.0 document, a HAR file or
an OpenAPI 3.0 or 3.1 document (JSON or YAML), telling them apart by their
contents. **File → Import collection folder…** reads a directory: a
Postman Collection v3 tree or a Bruno `.bru` collection.

A **HAR** file becomes a collection named after the file: every HTTP(S) entry,
in order, converted as **Save to collection…** converts a captured row, up to 1000
entries. Tunnels, WebSocket connections and bodies the editor cannot hold are
skipped and listed. An **OpenAPI** document becomes a collection named after
its title, with a folder per operation's first tag; each request is the draft
**Open in Requests** makes, ordered by path, then method. Without a server it
uses `{{base_url}}`, and the collection gets an empty `base_url` variable to
fill in. **Create collection** in the API editor does the same for an open,
validated contract. A name already in use gets a number: “Pet Store 2”.

**Session → Import capture session…**, the command palette, and a file dropped
on the window read Charles' JSON Session File (`.chlsj`) and XML Session File
(`.chlsx`), and Proxyman's `.proxymanlogv2` archive. A dropped `.har` still
goes to the HAR importer, and an unsupported dropped file says which formats
are accepted. **Session → Import Proxyman log folder…** reads the older
`.proxymanlog` directory (a nested directory is found one level down, never
deeper). The exchanges join the live traffic table in capture order, not a
saved session; **Save session…** keeps them. Both sides keep their headers,
including repeated names (up to 1000 per side), and their bodies: binary and
base64 bodies stay bytes. When the exporter says the body is still encoded
(`decoded` is not true) and records gzip, deflate or Brotli as its
Content-Encoding, the body is decompressed for the Body tab while the header
stays as it was on the wire; the decoded output is capped at 32 MiB per body
and 512 MiB of retained bodies and messages per import, and a failure keeps
the original bytes and is listed in the import report. Once that budget is
spent, later bodies and messages are dropped with one warning. Decompression
itself is capped at 1 GiB of produced bytes per import, including failed and
oversized attempts, so a small file cannot spend minutes inflating bodies.
Status
falls back to the `:status` pseudo-header or the response `firstLine` when the
exporter omitted it. Start time, duration, wait/download split, remote and
client IP, TLS protocol, cipher suite and, for Proxyman, the peer certificate
fields are mapped. Charles stores WebSocket frames in the encoded bodies of a
`webSocket:true` transaction; those frames fill the **Messages** tab. Proxyman
`websocketMessageStorage` messages do the same with direction,
text/binary/control type and payload. A permessage-deflate (RSV1) message is
skipped with a warning while later frames continue to import; frames that are
malformed, truncated or beyond the message limit are reported rather than
shown as an HTTP body.
Native `.chls` is a Java-serialized object stream, which this app does not
deserialize; the import stops with a message to export `.chlsj` or HAR from
Charles instead.

A Charles `.chlz` archive (the same dialog and drop target) is read when it holds
Charles' numbered entries: `N-meta.json` for each exchange, with `N-req.*` and
`N-res.*` for its bodies, ordered by N. Bodies are imported as stored, not
decoded. An archive that contains a native `.chls` is refused with the same
`.chlsj` or HAR hint.

**Session → Import Charles settings…** reads a Charles settings export (Charles'
Tools → Import/Export Settings, an `.xml` file). It maps Map Local, Map Remote,
Block List (action 0 drops the connection, action 1 answers 403), HTTPS decryption
locations and No Caching onto this app. Imported rules are added after the rules
you already have; SSL hosts are added to the existing list. Breakpoints, Rewrite,
DNS Spoofing and every other Charles tool are not imported and are listed in the
import report. A breakpoint is not imported because only one public source
describes its fields, and a misread field would match every request.

The `.chlz` layout and the settings layouts come from public Charles exports and
tools that read them, not from a checked real Charles export, so the importer
has not been tested against one. The import report repeats this, and it also
says that Map Remote replaces the path only when the source path is literal, and
that No Caching with no listed locations becomes this app's global switch. Check
the imported rules on first use.

Capture imports are bounded: at most 128 MiB per file or Proxyman entry, 2000
exchanges, 1000 headers per side, 100,000 WebSocket messages per flow and
200,000 per import, 32 MiB per body, 512 MiB of retained bodies plus message
bytes, 1 GiB of decompression work, and 256 MiB of expanded archive. XML
nesting deeper than 64 elements is
rejected before decoding. The entry, header and message limits apply while
decoding, so a small file cannot allocate a huge list. Symbolic links are not
followed, zip members must be flat `request_<n>_<id>` entries, and a malformed
or truncated file is reported as an error without changing the table. Proxyman
archive members are sorted by their request index before the first 2000 are
taken. What was skipped, capped or unavailable is listed after the import;
cap warnings come first.

An **Insomnia** export becomes one collection per workspace (v4) or its
top-level collection (v5). Request groups and `children` become folders;
folder and collection variables, auth, descriptions and request bodies are
kept. The shared Insomnia body model maps JSON, text, XML, YAML, EDN, GraphQL,
urlencoded and multipart bodies; binary bodies keep their `fileName` as a local
path. Environments are merged by name, and a v4/v5 sub-environment inherits
its base values. Confidential environment values become local Current values,
so they are not exported. Insomnia scripts use the `insomnia` API, request
descriptions have no field here, and cookie jars, API specs, tests and
gRPC/WebSocket requests are not imported; each is listed after the import.

A **Hoppscotch** export may be one collection object or a workspace array.
Nested folders, collection and folder variables, auth, request variables and
the JSON, raw, urlencoded, multipart and GraphQL body shapes are kept.
Collection and folder headers have no field in a folder's settings and are
listed as dropped. `initialValue` becomes Initial; `currentValue` and secret
values become local Current values, never exported, and a secret is marked so
**Persist current** leaves it local. Request scripts use the `pw` API, request
descriptions have no field, and saved examples are not imported; each is listed
after the import. Environment exports (one object or an array) merge into
environments of the same name.

A **Thunder Client** export (one collection object or an array) keeps nested
folders, collection variables, headers, query parameters, JSON/text/XML,
form-urlencoded, multipart and GraphQL bodies, pre/post scripts, status checks
and the common auth types. A binary body, an environment-setting test and an
auth type without a mapping are listed in the import report.

A **SoapUI** project's REST services become one collection: base paths, nested
REST resources, methods, query/header/template parameters and request bodies
are kept. SOAP interfaces, auth profiles and scripts are listed as not
imported. A **JMeter** `.jmx` plan imports its HTTP samplers: domain, port,
protocol, path, method, headers, raw or form arguments, redirect behavior and
response timeout. Other JMeter elements, multipart POSTs and assertions are
listed.

**Import cURL…** accepts several commands pasted at once; each becomes an
unsent request, and a command that cannot be read is listed while the rest
still import. **Import from URL…** fetches a Postman, Thunder Client, SoapUI,
JMeter, HAR or OpenAPI document over HTTP(S), up to 32 MiB; a non-2xx answer,
a larger body or a non-HTTP URL is refused with the reason.

A **Postman Collection v3** is a directory, not one JSON export: the
collection and each folder may have `.resources/definition.yaml`, requests are
`*.request.yaml`, and examples and saved messages live under
`.resources/<request>.resources/`. **Import collection folder…** and a folder
dropped on the window read it. Collection and folder auth, variables, scripts,
descriptions and ordering; HTTP query/path parameters, headers, every body
mode, request settings and saved examples; native GraphQL requests with a local
SDL file; gRPC method, message, metadata and auth; MQTT connection settings,
topics, last will, saved messages and MQTT 5 properties; and the first saved
WebSocket or Socket.IO message are imported. MCP requests keep their transport
(Streamable HTTP, stored as `sse` by the v3 schema, or stdio), URL or command,
environment rows, headers, auth and transport settings; a saved `tools/call`,
`resources/read` or `prompts/get` JSON-RPC message becomes the matching tool,
resource or prompt operation. The v3 MCP schema has no stdio arguments field,
so the one `command` string is split with shell-like quoting into the program
and arguments (no variable or command expansion); backslashes in Windows paths
are preserved unless they escape a space, quote or another backslash, and a
line that cannot be split is imported as the program name and reported.
Postman's UI calls its Streamable HTTP choice **HTTP**, but the v3 schema stores
it as `transport: sse`; that value maps to Streamable HTTP, not the app's legacy
HTTP+SSE transport. Other JSON-RPC methods, unknown transports and
`sessionTimeout` are listed after the import rather than guessed; MCP OAuth 2.0
auth is imported but reported, because the client uses a Bearer token, Basic or
API key. Multi-auth keeps the first set, literal secret variables become local
Current values, and vault references are skipped. gRPC schemas, descriptors,
scripts and examples, extra stream messages/examples, MQTT scripts/examples,
Kafka/LLM/data requests, and parameter or variable descriptions that have no
field here are listed after the import. The reader
caps a collection at 10,000 files/directory entries, 8 MiB per example,
message or request, 1 MiB per collection or folder definition, 1 MiB of SDL,
64 MiB in total and 32 folder levels; it never follows symbolic links, refuses
YAML aliases (Postman never writes anchors), reads only regular files, and
refuses paths outside the collection root. For a Native Git repository, choose
`postman/collections/<collection>` rather than the repository root; the root
may contain `.git`, `node_modules` and other projects.
Postman's **Export collection** still writes v2.1 JSON, so this app exports
v2.1; use `postman collection migrate` for a v3 copy.

The same **Import collection folder…** action reads a Bruno directory with
`bruno.json`, `collection.bru`, `folder.bru` files and `environments/*.bru`.
Nested folders, collection/folder/request variables, auth, docs and the JSON,
text, XML, SPARQL, GraphQL, urlencoded, multipart and file bodies are kept.
Collection and folder headers are copied into each request beneath them and
listed, because folder settings have no header table here. Bruno `script:*`,
`tests` and most `assert` entries use Bruno's API and are listed as not
imported; simple `res.status` and `res.headers.*` assertions become response
Checks. Environment `vars` are imported; `vars:secret` holds only names, so
those values stay outside the collection and are listed.

A **Swagger 2.0** document is converted to OpenAPI 3.0 and then imported like
an OpenAPI document: one collection named after `info.title`, a folder per
first tag, the first server as the base URL and path/required query/header
parameters as `{{variables}}`. Request bodies are schemas without invented
example values. Security requirements are not applied to requests. Operation
level `consumes`, form-data fields, file uploads and multiple schemes are
listed after the import. The API editor still accepts only OpenAPI 3.0/3.1
documents; use **Import…** for a Swagger 2 collection.

A Postman collection
becomes requests under its name, its folders become collection
paths, and its auth, scripts, variables and descriptions become the
collection and folder settings above. Requests without auth inherit it, as in
Postman. Item IDs are kept, so importing the same file again updates those
requests. Folder names containing `/` keep it as `∕`. An environment merges
into the environment of the same name; globals merge into globals.

Saved examples become the requests' examples, both ways. Postman binary file
bodies retain `file.src` as a local file reference, without reading the file
during import or export. Descriptions at collection, folder and request level
are kept, and so is `protocolProfileBehavior`: `followRedirects`,
`maxRedirects`, `strictSSL`, `disableCookies` and `disableUrlEncoding` become
the request's redirect, TLS, cookie-jar and URL-encoding settings at whichever
level they appear. `followRedirects` and `maxRedirects` inherit
independently, so a request that turns following on keeps a folder's hop limit;
`maxRedirects: 0` stops at the first response. Postman's request timeout is an app setting, not
part of a collection, so it is neither imported nor exported; vscroxy keeps its
own timeout in the request file and warns when exporting one. What has no
equivalent is listed after the import: auth other than Bearer, Basic, API key,
OAuth 2.0, OAuth 1.0, Digest, NTLM, AWS Signature, JWT Bearer, Hawk, Akamai
EdgeGrid and Atlassian ASAP (imported as no auth), disabled query parameters, and protocol
profile keys the app does not send, such as body pruning. Digest keeps only
the username and password: the rest comes from the server's challenge. NTLM
keeps the username, password, domain, workstation and Postman's
`disableRetryRequest`. AWS Signature always signs in headers, and
a JWT algorithm vscroxy cannot sign with (such as EdDSA) becomes no auth. OAuth 2.0 keeps its grant, URLs, client, scope, client
authentication and header prefix; the implicit grant is kept, a callback that
is not a loopback address (such as `oauth.pstmn.io`) is replaced by the
loopback default, and a token Postman adds to the query is sent in the
`Authorization` header. Postman's saved access tokens are never imported or
exported; the app keeps its own sealed tokens instead.
Raw bodies get the `Content-Type` Postman would send for their language.

Right-click a request or collection and choose **Export “Shop” as Postman…**,
or use the palette, to write the collection as Collection v2.1. Response
Checks have no Postman form, so they are written as `pm.test` code after the
request's own post-response script, one test per check under the same name,
reporting the same pass or fail. Numbers compare as JavaScript numbers there, so
two integers beyond 2^53 that Checks tells apart may compare equal. Invalid
Checks are left out with a warning. Importing the file back gives a script, not
Checks. **Export as Postman…** in
**Variables** writes the environment or globals on screen. It writes Initial
values only; local Current values are never exported. The common export options
control auth, variables and scripts; the default script removal also removes
generated Checks. Vault references are never resolved to secrets for export.

**Import…** also reads JetBrains HTTP Client and VS Code REST Client `.http`
and `.rest` files. Each file becomes one collection named after the file;
`### Name` or `# @name` names a request, and file-level `@name = value` lines
become the collection's Initial variables. `# @timeout` (milliseconds) and
`# @no-redirect` set the request's settings. Bodies stay raw text, so JSON,
form and multipart bodies keep their exact bytes. Response handlers
(`> {% ... %}`), file bodies (`< ./file`), and `WEBSOCKET`, `GRPC`, `GRAPHQL`
and other protocol requests are not imported; each is listed after the import.

**Export “Shop” as .http…** on a collection, or **Export as .http…** on an
open request, writes the same format. Collection variables become
`@name = value` lines, and Bearer, Basic and API-key auth and URL-encoded,
GraphQL and raw bodies are written as the request sends them. Binary and
multipart bodies, protocol requests, inherited folder auth and folder
structure are listed as not exported; `.http` has one flat list of requests
and one set of file variables. The common export options redact the copy;
**Export unredacted** writes it unchanged.

**Vault…** (Manage, request **⋯** menu or command palette) keeps secrets
as name, value and optional allowed domains. Reference one anywhere a variable
works with `{{vault:name}}`. It is unlocked only for a send whose target host is
allowed: `example.com` matches only that host, `*.example.com` only its
subdomains, and a secret without domains goes to any host. A refused or missing
secret fails the send before anything leaves. Vault values are never copied into
environments, Request variables or script variables. Scripts reach it only
through `pm.vault`, when allowed; the request that was sent, including the header that carried the
secret, is still retained in Capture and Runs.

The vault lives in `~/.vscroxy/vault.json`, sealed with AES-256-GCM. Its key is
kept in the operating system's credential store; where there is none (headless
Linux without a secret service), it falls back to `~/.vscroxy/vault.key` (0600)
and the dialog says so. A vault whose key is missing is never replaced:
**Reset vault…** deletes it only after confirmation.

**Runner…** executes a saved collection, including its subfolders, sequentially.
Like `vscroxy-cli run`, it groups requests by collection path and keeps saved
order within each folder. You can reorder steps for a desktop run.
`pm.execution.setNextRequest("name")` jumps to the request with that name (or
ID) among the run's requests, so a request can repeat itself to poll;
`setNextRequest(null)`, or a name the run does not have, ends the run.
`pm.variables`, globals and collection variables a script sets are seen by the
requests after it.
**Data file…** picks a CSV with a header row or a JSON array of objects (at most
1000 rows; JSON values that are not strings become JSON text). Each iteration
uses the next row as variables, readable as `{{column}}` and through
`pm.iterationData`; choosing a file sets the iterations to its row count, and
iterations past the last row reuse it, as in Postman. A row's values are never
written to the environment. **Remove** goes back to running without one.
Select/reorder steps, set 1–1000 iterations, and optionally stop on HTTP errors,
failed assertions or execution errors. Desktop steps default to 30 seconds;
a request can set a longer timeout or explicitly remove it. CLI and remote
run timeouts still cap each step. Request
scripts have a 10-second limit and cancellation interrupts both scripts and I/O.
The starting environment is snapshotted; script variables and session cookies
carry into later steps. Results show status, timing and assertions (latest 1000
rows, with cumulative totals). Closing the dialog leaves the run active;
**Cancel run** stops it. Unsaved request tabs are not run or modified.
**Delay** (milliseconds, 0–3600000) waits before each request after the first,
including the first request of a later iteration; **Cancel run** ends the wait.
**Keep variable values** is on by default, so the run's variable writes are saved
to the environment, globals and collection as usual. Turn it off to chain values
inside the run without changing anything saved. **Past runs** keeps the last
10 reports across collections by default, including after restart. Choose
**Run report → Manage history** to keep 5, 10, 20 or 50. Logs and retry inputs
are available only in the original session. Export the selected report as
HTML, JSON or JUnit. Exports leave out assertion names and error text, as
the CLI does by default.
Each delivered attempt also appears in **Runs**, including failures and
in-flight cancellation; **Inspect retained run** opens its immutable snapshot
and Console.

Each open request owns its draft, editor selection, pending send and response. Concurrent
sends, even to the same URL, retain their own results and run the script that
was present when sent. Script variable updates go to the originating environment
without overwriting unrelated variables changed by another request. Reopening a
saved request shows its open draft instead of replacing unsaved edits.
A dot marks unsaved changes. Opening a saved request, including gRPC or MCP,
does not by itself mark it changed. Closing an edited tab offers **Cancel**,
**Don't Save** or **Save**. A failed save leaves the draft open. A request
that is sending cannot be closed until the send finishes.

Open drafts are restored from the private checkpoint described below,
including after a crash. Choosing **Don't Save** when quitting discards
unsaved changes; recovery does not bring them back.

Select an HTTP request in **Live** to inspect its captured response. Edit it
in place or choose **Edit request** to open its draft tab with the URL focused.
Neither action sends a request. The draft keeps the complete decoded UTF-8
payload and duplicate headers, minus encoding and framing headers. Incomplete
content, non-UTF-8 bodies, trailers and tunnels stay read-only. **Edit request**
loads a body kept on disk.

With the traffic list above the inspector, the request appears on the left
and the response on the right. If the inspector is too narrow, the panes
stack or, when space is also short, switch to **Request** and **Response**
tabs with the response shown first. **Focus inspector** (Cmd/Ctrl+Shift+Enter)
gives the exchange the full workspace.
Use the same shortcut or **Back to list** to return to the selected row.

Click the proxy indicator in the footer to check the listening address, the
last system proxy check and whether the capture contains any decrypted HTTPS
requests. These are independent: one decrypted request says nothing about
other clients. Select the system proxy or HTTPS row to open its settings.

**Save to collection** saves the current draft. After sending it, you can
include the returned status as a check for future runs. This option appears
only when the draft still matches the last send and has no status check.

After an in-place edit, choose **Original capture** to see the recorded request
and response together. Returning to the row or to **Live** also shows the
original. **View draft** resumes your edits. After a response arrives, **Last
sent** opens that result and **Compare** shows it alongside the original.
Further edits do not change the last send. **Copy original as…** uses the
captured request. **Save to collection** in the draft asks for a name and
collection. The collection stores only a source key. **Original capture** and
**Compare** read the original headers, bodies and connection evidence from
`request-sources/` in the private data folder. They are unavailable on a machine
without that snapshot. Replace sensitive values in the editable request itself
before sharing it. To discard the draft, choose **Discard edits** in the
inspector's **⋯** menu.

On first save, the sidebar reveals the request. An unnamed request takes its
URL path as the name, without the query. **Save request** keeps it with
a stable ID: renaming or moving it updates the same asset. Unrelated same-name
assets are not silently overwritten. **Duplicate as new request** creates a new
identity. Imports update matching IDs and rename unrelated name collisions. The
sidebar groups requests by collection; share a collection with its Postman
export. The sidebar shortens long request and folder names in the middle.
Hover over a name to read it in full.

Choose **Delete request** from a row's menu, press Delete (Cmd+Backspace on
Mac) on the focused row, or use the command palette. The request and
its examples disappear immediately. Choose **Undo** in the notice to restore
them in their original position. If the tab has unsaved edits, it stays open
as a new request under **Unsaved**. Otherwise it closes. Deleting a collection
or folder still asks for confirmation before removing all requests, folders
and settings under it.

**Save as example** beside a response keeps it with the request, as Postman's
examples are: the status, the response headers (without the encoding and
framing headers, since the body is kept decoded), the body, and the request
that got it as authored, `{{variables}}` unexpanded, so no secret is written
with it. Text bodies up to 5 MiB can be kept. Examples are part of the draft:
a saved request with no other unsaved edits is saved at once, otherwise the
next **Save** keeps them. The **Examples** tab lists them, renames and deletes
them, and shows each one's body, headers and request. The status is typed and
must be 100 to 599. The body and headers are edited in place, and the next
**Save** keeps the edit; the request view is read-only, as it is what was sent.
**New example** adds one with no response: status 200, an empty body, and the
request's `Content-Type`. **Duplicate example** copies the chosen one, for
example to add a 404 case. **Use as snapshot** promotes an example's status,
payload headers (volatile headers such as `Date` and `Content-Length` are
dropped) and body into the request's Checks. They live in the
request's file and travel through Postman import and export; sends and Run
records leave them out.

#### Project folder

**Settings → General → Collections → Project folder** names a repository
folder. The app then keeps the files a team shares in its `.vscroxy/`
directory, so they can be committed to Git. The folder must already exist, and
**Use default folder** switches back to `~/.vscroxy`. The project folder path
itself is this computer's: configuration exports leave it out, and imports keep
the value set here.

Save or discard changes to saved requests before switching. The switch closes
their tabs. If the new library is empty, the notification shows the old location.
Choose **Copy collections here** to copy saved requests and folders, including
scripts and shared values, without moving the originals. Review them before
committing. This does not copy environments, API files or local credentials.

| What | In the project folder (`.vscroxy/`) | Stays in `~/.vscroxy/` |
| --- | --- | --- |
| Collections, folders and requests | `collections/` | |
| Original capture evidence for saved requests | | `request-sources/` |
| Environments and globals: names and Initial values | `environments.json` | |
| OpenAPI specs (one file with every saved spec) | `apis.json` | |
| Addons (`name.js`, shared script modules) | `addons/` | |
| Rule scripts | | `tools/scripts/` |
| Current values of environments, globals, collections and folders | | `env.json` |
| Credential marks and the active environment | | `env.json` |
| Vault secrets | | `vault.json`, `vault.key` |
| Cookies, rules and Host profiles | | `cookies.json`, `rules.json`, `tools/hosts/` |

OpenAPI specs are stored in one file, so two people who edit different specs
in the same branch can still conflict in Git.

With a project folder set, the app checks those files every two seconds, so a
`git pull` shows up without a restart. A file changed outside the app is
reloaded when nothing open has unsaved edits in it. Otherwise the reload waits
until those edits are saved or discarded, and a save in the meantime reports the
outside change rather than replacing it.

`environments.json` has no field for Current values or credential marks, so
they cannot be written into the project. `env.json` keeps a copy of the
Initial values from the last save, which **Use default folder** restores. A
Current value whose environment the project no longer has is dropped on the
next save.

#### Git panel

**Settings → Git** refreshes automatically while open. It shows the branch, every
changed path with its status, one file's diff, and a commit of the files you
check. It uses the `git` command from your `PATH`; it never pushes, pulls or
switches branches, and it never asks for credentials. A folder that is not a
repository offers **Initialize repository**, which runs `git init` there.

The list shows the first 500 changes and a file's diff is cut at 1 MiB, with a
note when either limit applies. An untracked file shows as a new-file diff;
binary files are named rather than shown. **Commit selected** stages and
commits only the checked paths, so changes staged elsewhere stay staged. A
commit needs a message; Git's own error appears if it fails (for example, a
missing `user.name` or a pre-commit hook). The panel resolves the repository
root, so a project folder inside a larger repository shows that repository's
changes.

#### The request library on disk

The library is a directory tree in `~/.vscroxy/collections/`, or, with a
project folder set, in that folder's `.vscroxy/collections/`. A repository can
commit its collections this way. The tree can be kept in Git or edited by hand:

```text
collections/
  folder.json                    order of the requests outside a collection
  Shop/                          the collection “Shop”
    folder.json                  its settings and the order of its requests
    List products.request.json   one request: its ID, name and everything else
    Orders/                      the folder “Shop/Orders”
      folder.json
      Get order.request.json
```

A directory's name is the collection or folder name; a request file's name
follows the request's name, which the file holds. Characters a file system
forbids (`/ \ : * ? " < > |`), `%`, a leading dot, trailing dots and spaces
and Windows device names are written as `%XX`. Requests whose names differ only
in letter case get a numbered file name; collections and folders that differ
only in letter case are refused, because they would share a directory on macOS
and Windows. Files are indented JSON, private to you (0600). Other files and
names starting with a dot (such as `.git`) are not the library's and are left
alone.

The app reads the tree at start and with **Reload collections from disk** in
the command palette. A request file added by hand is shown after the requests
its `folder.json` lists, and gets a stable ID from its path until it is saved.
Saving writes only the files that change. When a file was changed outside the
app since it was read (by `git pull`, for example), the save is refused before
anything is written, and the file is never overwritten or deleted: reload, then
save again. Reloading shows the new contents in open tabs without unsaved
changes; a tab with unsaved changes keeps them, and saving it replaces the file.

**Runs** in the collection **⋯** menu opens retained attempts. The request's
**Request runs** panel and **⋯ → Runs** scope the same store by request
identity or capture provenance, never by URL. Status and source filters narrow
the results; **Run details…** opens notes, baseline and comparison actions.

### Response references and token chains

A request can read another saved request's latest response directly, wherever
`{{variables}}` expand — URL (including query), headers, body and auth:

```
GET {{base}}/me
Authorization: Bearer {{response "Login" "/data/access_token"}}
```

The first quoted argument is the source request's display name in the same
collection. It is how the reference is written and read; resolution settles it
to that request's stable ID before reading a response, so renaming the request
keeps older references working. A name shared by several requests is refused
rather than guessed. The second argument is an RFC 6901 JSON pointer (`~1` for
`/`, `~0` for `~`); `header:X-Session` reads a response header instead. A
string leaf is unquoted; a number, boolean, object or array is inserted as its
exact JSON text, so large integer IDs keep their precision. An invalid pointer,
a missing field, a source in another collection or a cycle fails the send with
a clear error that never includes the secret value.

Resolution uses the source request's latest response in this session, including
one captured by an earlier Send, Runner step or `vscroxy-cli run` step. If no
response exists yet, vscroxy sends the source request first, with its own
inheritance and scripts, then uses that response. Sources can reference other
responses; a chain that comes back to a request it is already resolving stops
with a cycle error. Postman export turns each reference into a pre-request
`pm.execution.runRequest` script that fills a local collection variable; the
import/export report says when a reference cannot be converted.

To find a chain from traffic, run **Recognize token links** in the command
palette (or the capture view's action) over a login response and the later
requests. Besides the script-based token link proposal, the dialog lists
**response reference suggestions** for a value from a response's JSON that
reappears in a later Bearer header, another header, a query parameter or a
body. It only suggests token-shaped values of at least 16 characters from a
credential-named JSON field, with one unambiguous reuse. The suggestion shows
the proposed expression and a masked value with its length; matched values are
never painted, logged, persisted or put into history and search. Preview shows
the exact saved requests it would
change. Nothing is written until you review the proposal and choose **Apply
response references**; scripts and variables are left alone.

### Regression cases

Right-click an HTTP capture and choose **Save as regression…**. This opens an
unsent Requests draft linked to that capture, with its status as the first
assertion. Review/edit the request, use `{{base_url}}` and other variables for
targets/credentials, then **Save request**. Capture conversion uses the same full
decoded request contract as editing a capture, not a shell/cURL round-trip or UI
body preview. Its body has no cURL size/control-character restriction; incomplete,
missing or non-UTF-8 content, trailers and tunnels are refused explicitly.

**Checks** supports an optional exact status, exact response header values
(one `Name: Value` per line; any repeated value can match), and JSON scalar fields
using RFC 6901 pointers, for example `/items/0/id = 73` or `/ok = true`.
Use `~1` for `/` and `~0` for `~` in object keys. JSON strings must be quoted;
missing is not null, numbers are not strings, and large integer IDs are not
rounded to float64. Numeric comparisons support up to 1024 characters and
exponents from -10000 to 10000. JSON checks fail for invalid/truncated responses;
the inline response limit is 8 MiB. All checks must pass.

A **Response snapshot** compares the whole body structurally, so key order does
not matter. **Use as snapshot** on an example fills the status, headers and body
at once. **Learn varying fields** compares the snapshot with complete captures
of the same method and path and records fields whose value, presence or array
length changed. Learned fields can be **ignored** (the default) or checked by
JSON type only, which catches a number turning into a string without failing on
a new timestamp or ID. A non-JSON body is compared as exact text.

**Send** and **Runner…** execute these same checks and show pass/fail results.
An explicitly expected 4xx/5xx is not a Runner failure. Stop on failure is off by
default, and each failed row names its reason: Error, Checks failed, or HTTP
error. Requests with Checks stop
at redirects to assert the original response; ordinary requests follow them
unless their Settings turn that off. Missing required variables stop the case
before sending. Rerunning is not a dry run: POST/PUT/DELETE and other requests
can change server data, and the existing Requests/Runner session cookie jar
still applies locally.

Regression cases are ordinary collection requests with Checks. Share them with
Postman export and the common redaction options above; import through the normal
Postman importer. The separate `vscroxy-regression` sharing/import format is retired.

### cURL

Choose **File → Import cURL…** or **Manage → Session → Import cURL…**.
Paste one or more commands, starting each on a new line. Select the ones to
open as unsent drafts. The importer reads Bash/POSIX commands, Chrome's
**Copy as cURL (cmd)** output and Chrome's **Copy as PowerShell** output.
Bash single/double quotes, escaped newlines, `$'…'` strings,
inline short options and `--option=value` are supported. CMD output is decoded
through cmd.exe's `^`/`^"` quoting, including `^^%` for a literal percent and
`^` line continuations, then read as the same cURL request. PowerShell output
is read as `Invoke-WebRequest -Uri … -Method … -Headers @{…} -ContentType …
-Body …`, including backtick line continuations, the session prelude's
`UserAgent` and cookies, and Chrome's
`([System.Text.Encoding]::UTF8.GetBytes("…"))` body wrapper. Import reads
literal request data only: URL, method, repeated headers, cookies, Basic
credentials, user agent, referer, JSON/raw/form-encoded bodies and `--get`
query data. Shell/environment/glob expansion and PowerShell interpolation are
never run. `{{variables}}` remain placeholders.

`--location` / `-L` follows HTTP(S) redirects; `--no-location` disables it
again (last option wins). `--max-redirs N` sets the hop limit (0–1000; curl's
50 when unset), `--insecure` / `-k` turns certificate verification off, and
`-m` / `--max-time N` sets the request timeout in seconds (fractions round up,
0 means no limit). Without `-L`, imported requests do not follow redirects,
matching curl rather than the workspace's default. These choices survive saving
and reopening a native request and apply to Send and Runner. With 301/302/303,
an inferred POST becomes GET and loses its body;
an explicit `--request` / `-X` retains the chosen method, but still loses the body.
307/308 retain the method and body. Explicit body headers survive; curl's implicit
form Content-Type disappears with the body. No automatic Referer is added.
Authorization is not forwarded to another scheme/host/port, and literal cookies
are not forwarded to another hostname; stripped credentials stay stripped on
later hops. Workspace cookie-jar rules still apply. Custom credential headers
are ordinary headers and can cross origins, as in curl: review redirect targets.
Adding declarative Checks still stops at the original response, as for other
workspace requests. Copied cURL carries only the redirect, certificate and
timeout choices explicitly set on the request; inherited or default values are
left to curl, so a default-follow request copied without `-L` does not follow.
The other code generators represent the initial wire request only.

The importer never executes curl or reads local files/stdin. It rejects pipelines,
substitutions, shell redirections, assignments, multiple URLs, `@file` bodies/headers,
multipart file uploads and unsupported options. `--location-trusted`, `--post302`
and `--config` are rejected rather than silently changing behavior. Output flags
and `--compressed` are accepted but not applied; sending uses this app's
proxy/client, not curl's connection-level flags.
CMD and PowerShell commands accept the same request data but not every
PowerShell parameter: `-UseBasicParsing`, `-Uri`, `-Method`, `-Headers`,
`-ContentType`, `-Body` and `-WebSession` are read, as are
`-MaximumRedirection` (0 stops), `-SkipCertificateCheck` and `-TimeoutSec`.
Any other parameter is reported instead of dropped. Without
`-MaximumRedirection`, a PowerShell import also stops at the original response,
like cURL without `-L`, rather than taking the workspace default. Commands are
limited to 16 MiB.

**Generate code…** (request **⋯** menu or command palette) shows the draft as
cURL, JavaScript `fetch`, Node.js `fetch`/axios, PowerShell, Python requests,
Go `net/http`, HTTPie, Swift `URLSession`, Kotlin OkHttp, Java `java.net.http`,
C# `HttpClient` and RestSharp, PHP cURL and Guzzle, Ruby `Net::HTTP`, Rust
`reqwest`, Dart `http`, C libcurl, Objective-C `NSURLSession` and wget, with
its auth and encoded body, and copies it. The **Copy as…** menu offers cURL,
PowerShell, fetch and the native-language snippets; **Generate code…** also
has axios, Python requests, Go and HTTPie. RestSharp cannot send a custom
verb, and generators that cannot set the Host header say so instead of
silently dropping it. Captured requests use the original
exchange; a captured request is already a request document, so selecting it
makes the action available without saving or editing it first. Like cURL, it leaves `{{variables}}` as written and runs no script.
NTLM auth is not emitted: every generator, cURL included, sends the request
without an `Authorization` header, because the answer needs the server's
challenge on one connection; the dialog says so. Each language is written to
send the same method, URL, headers and body bytes;
libraries still add their own defaults (`User-Agent`, `Accept`,
`Accept-Encoding`), `fetch` and requests join repeated headers into one, while
Ruby `Net::HTTP` and C# `HttpClient` join repeated values with `, `. What a
language cannot send exactly is refused with a reason instead: a binary
body with no source file (use cURL), `fetch` with a body on GET or a `Host`
other than the URL's, HTTPie with values it would alter, OkHttp with a
GET/HEAD body, and Java, Kotlin and C# with a non-ASCII header value (their
HTTP clients reject or replace it). Kotlin needs OkHttp and Rust needs reqwest
with the blocking feature; the other snippets use standard libraries. A
Binary body draft reads its selected file in every native snippet instead of
inlining the bytes; the generated code reads the saved path as written, so
prefer an absolute path or run the code from the same directory. Multipart
bodies are exported as the assembled bytes, so a multipart body with non-UTF-8
file content still uses cURL. Generating code adds no runtime dependency to
vscroxy.

**Request options → Copy as cURL** copies the active draft. In Live, select
a row and press Cmd/Ctrl+Alt+C to copy the captured exchange. Variables stay
unexpanded and scripts do not run. This shortcut targets Bash/POSIX shells;
use **Copy as…** for CMD or PowerShell. GET bodies
keep an explicit GET method; HEAD uses curl's head mode. Quotes, duplicate/empty
headers and an explicit Host are preserved; wire framing and connection-only
headers are removed. Captured decoded bodies omit stale content-encoding/digest
headers, while drafts retain their authored encodings. Curl's default Accept,
User-Agent and Content-Type are suppressed when absent, and a captured
Accept-Encoding also enables response decompression. A draft's command carries
only explicitly set transfer choices: `-L` when following was turned on or a
hop limit was set, `--max-redirs N` for that limit, `-k` when certificate
verification is off, and `--max-time N` when it has a timeout. Inherited or
default values are not pinned, so curl's own defaults apply; a captured
exchange has no saved settings and keeps curl's defaults and TLS verification
on. The command ignores `.curlrc` but still uses curl's normal proxy
environment.

Captured spill files are read in full. Small text bodies use `--data-raw` (a
leading `@` stays literal). Binary/NUL bodies and text whose shell-quoted form
exceeds 32 KiB use a base64 here-document piped into `curl --data-binary @-`;
paste the **whole** multiline command into a shell with `base64 -d`, or save it
as a script and run `sh script.sh`. This avoids OS argument-length limits and
does not reference capture-machine temporary files. This generated pipeline
cannot be re-imported by the intentionally restricted cURL importer.

Missing/incomplete bodies, request trailers, CONNECT/WebSocket rows, oversized
header/URL arguments, HEAD with a body, and commands over 16 MiB produce an
error without replacing the clipboard. Multipart drafts read their selected
files and export the assembled bytes, including binary parts. Binary drafts
export the selected file's bytes in cURL, not a path reference; native snippets
reference the selected file instead. Captured non-UTF-8 bodies without a source
file use cURL, and the text-only snippets report an error instead of changing
the bytes. Credentials and
cookies are included: review before sharing. Expired credentials, body-sensitive
signatures and application-specific client certificates may still require manual
changes; copying a request cannot guarantee a remote server will authorize it.

The exporter remains local rather than using `moul/http2curl`: that library
inlines bodies with `-d`, cannot represent NUL/large arguments, joins repeated
headers, and unconditionally disables HTTPS verification. Replay tests execute
the copied command with real curl against a local server, including a compressed
upload captured through the actual proxy, rather than relying on import/export
round trips alone.

## APIs / OpenAPI

Contracts are listed in the sidebar's **Collections** group, independently of
the collection they were generated from. The collection **⋯** menu and Commands
offer **New API contract**, **Import OpenAPI…** and **Generate API from
collection…**. Choosing a request returns to the request editor without
discarding its drafts.

**From collection…** (also **Session → Generate OpenAPI…**) generates a new
OpenAPI 3.0.3 draft from the selected saved collection, not unsaved request tabs.
It merges equal method/path operations and retains their observed servers.
`{{id}}` in a path becomes an OpenAPI path parameter; literal IDs stay literal.
The generator omits query/header/body values, URL credentials, request titles
and scripts. Review literal paths and parameter names for sensitive data before
sharing. Authentication, parameter types, body schemas and response status codes
still need human review: a captured example is not a complete API contract.
**Review notes** explains these limits beside the draft.

**New** creates a standalone specification; **Import…** opens OpenAPI 3.0/3.1
JSON or YAML, including internal `#/` references and 3.1 schemas. A spec imported
from a file may use local `$ref` files beside it: those are resolved only inside
the spec's own folder, at most 64 files and 32 MiB together, and symbolic links
or `..` paths out of the folder are refused. Remote refs are never fetched.
**OpenAPI** is a native syntax-highlighted editor; **Validate** checks the
structure with kin-openapi and adds basic lint findings (missing or duplicate
operation IDs, missing summaries, path parameters, insecure servers, undefined
tags, unused components and undocumented success responses) in **Review notes**.
Edited source must be validated before its endpoints can be used or exported.
**Save API** validates and persists only that specification, leaving other
unsaved editors untouched. Invalid source or a failed save never replaces the
saved version. **Export…** writes the current validated source, preserving
comments, formatting and extensions rather than rebuilding the document.

**Endpoints → Open in Requests** opens an unsent draft with a link back to the
API editor. It uses the first server at operation, path or document scope,
substitutes declared server defaults, and creates `{{name}}` placeholders for
path and required query/header parameters. Without a server it uses
`{{base_url}}`; configure that environment variable before sending. JSON body
examples are used when supplied; schemas are not converted into invented
payloads. Review authentication, parameter serialization and the body before
sending; no runtime authentication or scripts are inferred from the specification.

Specifications live in `~/.vscroxy/apis.json`. Saving requests does not update
them automatically. A generated specification tracks its source collection and
shows a warning when saved requests change; **Generate new draft** creates
another specification, never overwriting hand edits. **Sync…** on a spec with a
source collection reviews a diff before writing: **Spec → collection** updates
matching requests by method and normalized path, adds operations the collection
lacks and leaves unrelated requests untouched. It preserves base variables,
path parameter names and query values, adding missing required query parameters.
Only an explicit server can replace a literal origin, and only a nonempty
operation description replaces local notes. **Undo** restores the library.
**Collection → spec** regenerates the draft from the collection and leaves it
as an unsaved, validated draft. Apply is disabled when nothing would change.
There is no Swagger 2 import in the API editor or schema inference; the
collection importer reads Swagger 2 and converts it to OpenAPI 3.0. Unsaved API
editors and source links are session-local; saved contracts are restored after
restart. **API contracts** in Commands opens the first one.

## Contract drift

A response's **Contract** view (in the response pane's **⋯** menu) checks the
exchange against every saved OpenAPI document with kin-openapi's request and
response filters, matching by method and path under each server's base path;
the contract's scheme and host do not have to match the captured or sent URL,
so a local or staging base can be checked against a production spec. It names
the matched operation and lists drift findings such
as an undocumented status, an invalid path or query parameter, a missing
required body field or a response schema mismatch. When no saved contract
serves the exchange it says so instead of guessing; unsaved API drafts are not
used. Only saved contracts are checked. `vscroxy-cli run --contract api.yaml`
applies one spec to every sent exchange and exits 1 on drift or an unmatched
request.

## Timing

The captured response's **Timing** tab shows a request-local waterfall on one
shared axis. **Requests → response → Timing** shows the same trace for that
exact send, with **Inspect timing in Capture** linking to its final wire hop.
Use **Focus inspector** or scroll the Timing pane when space is limited.

Hover the response duration for a quick view of up to eight observations
and the longest completed phase. Click the duration to open the full trace.
Hover a row to mark its endpoints, or click to keep the details below the
chart. Click another row to switch, or the same one to close. Transfer rates
approximate body bytes divided by the recorded interval, not link speed.

The trace begins at proxy request headers and ends when capture publishes its
snapshot. Observed phases are **Proxy** (client upload, rules and buffering
before upstream activity), **Connection** acquisition, **DNS**, individual
**TCP** attempts, **TLS**, **Send**, **Wait** to the first response byte, and
**Receive** until publication. Bars use actual start offsets, not a cumulative
sum: acquisition can contain DNS/TCP/TLS, and duplex send/receive can overlap.
Never add overlapping durations to infer a total.

**First byte** is the offset from the start of the trace, including setup and
upload. **Wait for first byte** measures only the wait after the request was
written. **Longest completed phase** shows one observation as a percentage
of the recorded total, excluding the enclosing Connection row and unfinished
phases. The vertical guides divide the full trace into quarters.

Durations display sub-millisecond precision; hover a bar for exact offset,
duration, endpoint detail and status. Zero/subpixel observations use a hairline,
not a fabricated minimum duration. **Failed** marks a failed phase; **Open**
means unfinished at capture, including live streaming bodies. Reused upstream
connections and the bounded trace's truncation are indicated explicitly.

**Performance insights** shows one local hint, prioritizing recorded failures,
then DNS lookups of at least 200 ms. Otherwise it flags a TCP or TLS handshake,
upload, wait or download lasting at least 500 ms and more than half the trace.
Incomplete or truncated traces can report failures but skip latency hints.
These observations cannot isolate server processing time from network delay.
Unobserved phases are omitted, not assumed to take zero time. Local responses
can have only a Proxy phase, and failed dials can still have a trace.

**Same endpoint** compares the current duration with the median of the last
3–20 matching requests retained in this capture. It matches method, scheme,
host and port, path, HTTP status and connection reuse. Query values and bodies
can differ. Failed, incomplete and truncated traces are excluded. A phase must
occur exactly once in every sample. The current duration (teal) and median
(gray) share one scale across rows. Positive changes mean slower.

Select a row to chart the total or a single phase in capture order. Each point
represents one request, regardless of the time between requests. Hover to see
its capture number, time and duration. The last point is the current request.
It counts toward the peak but not the gray historical median line.

Timing automatically checks the retained samples locally when you open the
tab. It looks for a slowdown over five requests, a spike against at least
five earlier requests, or variability or recovery over at least eight requests.
Select **Evidence** to see the rule and the historical median versus the
current response size, estimated download rate and unique Server-Timing
metrics available throughout the sample. The rate divides wire bytes by the
observed download time; it does not measure link capacity.

Select the indicated phase to see its own trend. Red dots mark unusually
slow points. Shading highlights the relevant interval, green for recovery.
The total and each phase are assessed independently. A phase change or
server metric is a clue, not proof of the cause.

**Server-Timing** reads up to 64 metrics from response headers and trailers,
even without a wire trace. A dash means no usable duration was supplied.
The longest reported duration sets the scale. Metrics can overlap and have no
start offsets, so they are separate from the proxy waterfall and total.

This is **proxy-observed**, not end-to-end client latency. Eager MITM connection
setup before request headers belongs to the connection log, not this request's
DNS/TCP/TLS. Downstream delivery and estimated throttle delay are not separately
measured. SSE and other streaming snapshots stop at capture publication; they
are not a final whole-stream duration.

Session exports and HAR's private **`_captureTiming`** extension preserve exact
nanosecond offsets, overlap and state. HAR's standard wait/receive fields keep
the available aggregate split; standard HAR fields alone do not reconstruct a
request-local trace. Captures without a trace show **Aggregate timing only**
when wait/download are available, otherwise **No timing for this flow**.

## System proxy and certificate

**Settings → Proxy** controls the system proxy; **Settings → HTTPS decryption**
shows the local CA, system trust and domain decryption rules. The native menu also opens
Settings with Cmd/Ctrl+,; Cmd/Ctrl+1–3 open Live, Collections and Sessions, and
Cmd/Ctrl+N starts a request. On Linux and Windows, Alt reveals the native
menu bar.

- **Use system proxy** sets the proxy to the actual address displayed above;
  it first saves the previous settings and starts a separate recovery process.
  Turning it off restores this session's saved settings; without an
  owned session it explicitly turns the system proxy off. Startup never enables
  a proxy automatically, but retries an interrupted, recorded recovery.
  Linux writes the GNOME proxy settings with
  `gsettings`, macOS sets every enabled service with `networksetup`, Windows
  reads/writes the current user's default LAN settings through WinINet and
  notifies applications of changes. macOS/Windows retain PAC/discovery; automatic
  configuration is reported as a conflict. Linux temporarily selects manual mode,
  then restores the previous mode and bypass list. Windows services using WinHTTP
  need separate configuration.
- **Bypass list** under System proxy edits what **Use system proxy** writes.
  Leave **Replace the system bypass list** off to keep the OS list. Turn it on
  and enter one entry per line (or separated by commas or semicolons). macOS
  writes `networksetup -setproxybypassdomains`, Windows writes the WinINet
  per-connection bypass list, and Linux writes GNOME `ignore-hosts`. Changing the
  list while the system proxy is enabled reapplies it. Disabling the system proxy,
  normal quit and crash recovery restore the list saved before enable; the
  journal records the list this session wrote and leaves a replacement installed
  by another app alone. Without a configured list, all three platforms keep their
  existing bypass list. `<local>` is a Windows-only entry; use `localhost` and
  explicit names on macOS and GNOME.
- Normal quit (including closing the window) waits for a pending proxy write,
  then restores the settings this instance replaced before closing capture.
  Each protocol is checked first: replacement proxies installed by another app
  are left alone, including a mixed HTTP/HTTPS configuration.
  If cleanup fails, quit is cancelled and capture stays running while you repair
  the settings and retry.
- The recovery process owns both the enable operation and rollback. Its pipe
  closes when the main process dies (including SIGKILL), so it restores without
  waiting for the app to reopen, even if the owner died during enable. It ignores
  a broken reply pipe rather than exiting before rollback. A file lock prevents
  another running instance from restoring or replacing the active session.
  The private `~/.vscroxy/proxy-recovery.json` journal is saved before OS writes
  and removed only after restoration is checked; failed recovery retains it.
  Errors go to `proxy-recovery.json.log`, with several automatic retry attempts.
  Startup and **Check again** retry an orphaned record, never an unowned proxy.
- This is a same-user helper, not an installed privileged service or login item.
  It cannot guarantee immediate recovery if the helper is also killed, the whole
  process tree is terminated, or OS permissions deny restoration. In those cases
  reopen the app to retry, or choose **Help → Reset System Proxy** (also in the
  command palette): it restores this session's saved settings, then turns the
  fixed HTTP and HTTPS proxy off whoever set it, as Proxyman's Reset Network
  Proxy does. macOS and Windows keep PAC and discovery; on Linux the desktop
  proxy mode becomes None. macOS refuses automatic takeover of authenticated
  proxies:
  `networksetup` cannot safely read back and restore their credentials. Proxy
  passwords are not requested or written to the journal.
- **System proxy** reads back the OS configuration on opening the Proxy page
  and after an operation; **Check again** refreshes it. The page keeps the
  HTTP/HTTPS targets, working state, read/write errors, mismatches and automatic
  proxy configuration conflicts visible instead of treating a successful helper
  exit as proof. Controls are disabled while an operation is pending. This checks
  OS settings, not whether every application honors them; clients with their own
  proxy settings, bypass lists, or separate trust stores still need configuration.
- **Install & Trust…** trusts `~/.vscroxy/ca/vscroxy-ca-cert.pem`. Linux
  detects `update-ca-certificates` (Debian/Ubuntu) or `update-ca-trust`
  (Fedora/Arch), installs the public CA in the matching anchor directory,
  and refreshes trust through one `pkexec` authorization. Missing helpers
  or unsupported distributions get a manual-import explanation. macOS checks
  the exact public certificate in the System keychain first, skipping import
  if it is already there. Otherwise it elevates only `security add-certificates`, using a
  temporary copy of the validated public certificate, never the private key.
  After confirming the import, the normal, non-elevated GUI app requests
  trust through the native Security framework. Trust is never configured
  from the elevated shell. Approve the macOS authorization prompts (import
  and trust may prompt separately); the entire app does not need `sudo`.
  Windows runs `certutil -user -addstore Root` to trust the CA for the current
  user, without running the capture app as administrator. Other Windows
  accounts and services need their own trust setup. All platforms validate
  the root and import a temporary public-only snapshot, never a private key.
- **Show certificate** opens the folder that holds the CA, for clients that
  want the file itself.
- **Check again** re-reads the certificate and checks the current system trust
  store without changing it. The page also shows the CA name, validity dates
  and SHA-256 fingerprint. macOS uses `security verify-cert`, Windows uses the
  native system verifier, and Linux requires `openssl` for a fresh check.
- **Manage domains…** opens the HTTPS decryption editor. Trusting the CA and
  enabling domain decryption are separate steps; neither enables the other.

Trust is per client, not per machine. A client that trusts the CA itself is
decrypted even when the system store does not: `curl --cacert <path>`, a
dedicated browser profile that imports the CA, or `NODE_EXTRA_CA_CERTS=<path>`
for Node. **Install & Trust…** is optional, the shortcut for apps that read only
the system store. Some capture tools require system-wide trust before they
decrypt anything; here, system trust only widens which clients need no setup of
their own. To find the files, open **Settings → HTTPS decryption** and choose
**Show certificate**; it reveals `vscroxy-ca-cert.pem`, with the DER copy
`vscroxy-ca-cert.cer` beside it in the `ca` folder. The default is
`~/.vscroxy/ca`; **Settings → General → Data folder** shows the folder in use
when it was moved.

Each helper runs off the UI thread because the platform may prompt for a
password. Installation is followed by a new trust check; failures remain
visible on the HTTPS page, including after **Check again** until trust is
verified or installation is retried. Cancelling authorization is shown
separately from an installation failure; an already trusted CA cannot be
installed again from this page. macOS installation requires a graphical
login session; unsigned or invalidly signed builds may be denied before
an authorization prompt appears. If automatic installation fails on macOS, use
**Show certificate** to locate the public CA, import it in Keychain Access,
and set **Trust → When using this certificate → Always Trust**, then check
again. Never import or share `vscroxy-ca.pem`, which contains the private key.
A missing helper or insufficient permission is reported rather than treated
as proof that a certificate is uninstalled.
System trust only describes this machine: remote devices, separate application
trust stores and certificate pinning may require client-side configuration.

The signing CA lives in the app's own directory, `~/.vscroxy/ca/`. Earlier
prototype builds wrote it to `~/.mitmproxy/mitmproxy-ca.pem` and asked you to
trust a root named `mitmproxy`. This release neither reads nor migrates that
old CA, so remove the old root once from every trust store that has it: on
macOS open Keychain Access, select **System** (and **login**), search for
`mitmproxy`, and delete that certificate; on Windows open `certmgr.msc` →
**Trusted Root Certification Authorities** → **Certificates** and delete the
entry issued to `mitmproxy`; on Linux inspect the anchors, for example
`openssl x509 -in /usr/local/share/ca-certificates/vscroxy.crt -noout -subject`,
remove the file only when its subject is `mitmproxy`, and run
`update-ca-certificates` or `update-ca-trust`. **Install & Trust…** replaces the
Debian/Ubuntu anchor in place, so reinstalling there is enough. Delete
`~/.mitmproxy` too if no other tool uses it, then trust `vscroxy CA` from the new
location.

An undecrypted **CONNECT** detail explains that it is an encrypted tunnel, not
one HTTPS request. HTTPS encrypts request/response headers (including Cookie and
Set-Cookie) as well as bodies; trusting the CA alone does not expose them.
If the connection failed, check the recorded stage and **View connection
record** before changing rules. **Copy error** copies the error text.
The host's decryption setting applies to new connections. Use **Drop open
connections** when offered to make clients reconnect, or establish a new
connection and retry the request; existing tunnels and their CONNECT records stay
encrypted.

## Client attribution

The **Client** column names the app a connection came from, with its icon.
The icon comes from the app itself: the `.desktop` entry's icon on Linux, an
icon theme's for the app's name, or the logo a bundled app keeps beside its
executable, as Chrome does; on macOS, the PNG inside the `.icns` of the `.app`
bundle that encloses the process, so a helper process such as Chrome's shows
Chrome's icon; on Windows, the icon resource of the executable, read through
the shell and converted to a PNG (its mask supplies transparency for icons
without an alpha channel). An app with none gets a badge in its color with its
initial, so every row still reads at a glance.
When a connection opens, the proxy finds the socket that the client holds on
the other end and reads the process that owns it: `/proc/net/tcp` and the
descriptor tables on Linux, `lsof` on macOS, `netstat` and `tasklist` on
Windows (with the executable path read through the Windows process API).
Both client and proxy socket endpoints must match a unique local owner.
A request from another machine has no local process, so the column
stays empty.

The **Apps** section of the sidebar filters by app. An executable whose icon
cannot be read, or a process without an executable path, keeps the letter
badge.

## Containers and app frameworks

**Client setup → Docker container** re-runs an existing container through the
proxy. Enter a container name or ID; the launcher reads its image, entrypoint,
command, working directory, user and environment with `docker inspect`, then
starts a new `--rm -it` container from that image and command. It adds
`HTTP_PROXY`, `HTTPS_PROXY` and their lowercase forms, `NO_PROXY` for the
container's own loopback, `NODE_USE_ENV_PROXY=1`, and the trust variables
(`NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`,
`CURL_CA_BUNDLE`, `GIT_SSL_CAINFO`, `PIP_CERT`, `DENO_CERT`) pointing at
`/vscroxy/ca.pem`, a read-only mount of the app's system+CA bundle. The
original container's other environment variables are copied; proxy and trust
variables are replaced. Volumes, published ports and network settings are not
copied, so the new container is for observing traffic, not cloning a deployment.

On Linux the container uses host networking and the proxy at `127.0.0.1`, since
the capture listener is loopback-only. On Docker Desktop (macOS and Windows) it
uses the default bridge and `host.docker.internal`, which Docker Desktop
forwards to the host. A remote Docker daemon or a rootless setup that cannot
reach either address needs its own port forwarding; the generated command in
**Last command** shows exactly what ran. The copied environment is visible to
`docker inspect` as it already was on the original container; do not use this
launcher with a container whose environment you would not expose locally.

**Flutter.** Start capture, then run `flutter run` from **Client setup →
Terminal**. Dart's `HttpClient` reads the proxy variables on desktop, but it
does not read `SSL_CERT_FILE`: install the vscroxy CA in the OS trust store for
a desktop build, or give a custom `SecurityContext` the CA. For a web build use
**Open proxied Chrome**. For an Android emulator use **Client setup → Android
emulator** and the app's network security config; for an iOS simulator use the
iOS setup or `xcrun simctl keychain add-root-cert`. A Flutter app that uses its
own HTTP client (Dio, `package:http`) still needs that client pointed at the
proxy and CA explicitly; the environment alone does not change its code.

**React Native.** Run Metro in the proxied terminal (`npx react-native start`);
Node picks up `NODE_EXTRA_CA_CERTS` and, on Node 24+, the proxy variables for
its built-in fetch. For an Android emulator, add the emulator's proxy in **Client
setup → Android emulator**, run `adb reverse tcp:8081 tcp:8081` if Metro is not
reachable, and give the app a debug network security config that trusts the
user CA. For the iOS simulator, install the CA in the simulator's keychain and
let the app use the simulator's proxy. React Native's native networking stack
does not automatically honor every proxy variable, and libraries such as OkHttp
or `NSURLSession` may need their own proxy configuration; the device setup and
the certificate trust are what make HTTPS inspectable.

## Settings

**Settings → General → Back up and share** exports one JSON file with the
settings, ignore and allow lists, HTTPS decryption, upstream addresses, host
rules, bypass lists and PAC source, rules with the response files they answer
from (up to 8 MiB each; folders stay paths), rule scripts, addons, Host profiles
and breakpoint templates. Secrets, variables and this computer's key log path are
never included; upstream proxy passwords stay sealed on this computer. **Import…** shows what a file holds and
replaces only the parts chosen; imported mock files go into
`~/.vscroxy/mocks/`, scripts of the same name are replaced.

What you set stays between launches: the dark theme, the sidebar's width, how
the table and the detail pane share the window, the inspector layout and sidebar
visibility, and the columns' order and widths, in `~/.vscroxy/settings.json`.
The window's position and size are
MyGo's own, kept in `window-state.json` under the app's config directory and
restored when they would still show on a connected display.

**Help → Factory Reset…** starts over as a fresh install. After you confirm,
vscroxy quits as usual (restoring the system proxy and saving), and the next
launch moves the whole data folder aside to `~/.vscroxy.before-reset-<time>`
before reading it, then opens the setup guide. Nothing is deleted: collections,
captures and the CA kept there go with the folder, and moving it back undoes
the reset. Collections in a project folder are not touched. The new CA must be
trusted again; remove the old **vscroxy CA** as described in the README.

**Help → Open Data Folder** opens the data folder in the file manager, and
**Help → Open Backup Folder** opens its `backups` folder, where the last ten
copies of each settings, rules and collection file are kept from before each
save replaced them.

On Windows, keep the data folder in your private user profile on NTFS.
The Unix modes `0600` and `0700` in this guide do not apply to Windows.
The app requests a current-user-only access list when it creates the signing
key or replaces settings, vault files and their backups. Other files can
inherit folder permissions. Anyone with write access to the folder can
replace files in it. FAT and exFAT cannot enforce these access lists.

**Settings → AI agents** lets the command-line and MCP clients control this
running app. It is off by default; the switch stays on across launches and is
never exported. The page also copies MCP client snippets and the terminal
commands that capture an agent's own traffic. See
[automation](automation.md#connect-an-ai-agent) for what the clients can do and
the security model.

**Settings → General → Updates** asks GitHub once per launch for the latest
release number and shows a notice when a newer version exists; turn it off
here. Builds with signed updates can install a newer version in the app.
**Settings → General →
About** shows the version, commit and platform, the GPL-3.0 license and the
third-party notices the package ships.

**Diagnostics → Export diagnostics…** saves a zip for a bug report: the
version and platform, settings that are safe to share, the recent log and the
connection checks. It never includes request contents or secrets.

### Desktop workbench

The default is **Side by side**: requests on the left, the inspector on the
right, from 1000 DIPs of content width; a narrower window stacks them without
changing the choice. **Stacked** puts the inspector under the requests at any
width. The title bar's layout button names the layout it switches to. You
can also choose either layout under **View**. Each keeps its own divider
position. In the side layout, the table prioritizes URL,
method, status and duration, and header blocks stack rather than squeezing values
into two narrow columns. Client and size remain visible in the inspector.

The same title-bar button follows a request tab: it pins the request and its
response side by side or stacked, per tab, instead of only following the
window's width. **Focus** (Cmd/Ctrl+Shift+Enter) temporarily gives the inspector
the full content area. **Back to list** restores the layout and inspected
request. Cmd/Ctrl+B toggles the sidebar. **Reset desktop layout** in the command palette
restores the defaults.

**Detach inspector** (the panel button in the inspector's header, Cmd/Ctrl+Shift+I,
or the command palette) moves the capture inspector into its own window. The
traffic table then takes the whole content area, and the inspector keeps the
same selection and tabs. **Dock inspector** in that window, Escape, or the same
shortcut returns it; the window remembers its bounds.

Selecting multiple requests reveals **Replay**, **Export HAR** and **Clear
selection** directly above the table; replay settings snapshot the entire choice.

**Commands** (Cmd/Ctrl+K) searches capture actions, layouts, setup and settings,
then collections, folders, requests, environments and variable names. Request
search covers name, method and URL; collection and folder search also covers
their description. Variable values are never searched or shown. Choosing a
request opens it; choosing an environment, variable or global opens Variables;
choosing a collection or folder reveals it in the sidebar. The request index is
rebuilt when the library changes, so large collections stay responsive. A broad
search shows at most 50 saved-resource matches and says how many more it hid.
Use arrows and Enter to choose, Escape to dismiss and restore the previous focus.
With an empty search the list holds only what can run now; a search also lists
unavailable matches last, each explaining why. Commands show their shortcut and
current target.
Cmd/Ctrl+F searches traffic, Cmd/Ctrl+Alt+R opens replay settings for the selection,
and Cmd/Ctrl+Alt+C copies the inspected request (or current draft) as cURL.
Toolbar buttons, row menus, native menus, palette and shortcuts share request
availability and target rules. A multi-selection replays the whole choice;
single-request edit/cURL actions are disabled rather than choosing an arbitrary
row. A choice containing tunnels or live streams cannot be replayed as HTTP.

### Keyboard debugging

`Cmd/Ctrl` means Command on macOS, Control on Windows/Linux. `Ctrl+Tab` uses
Control on every platform. These are vscroxy's bindings, not a claim that
Proxyman or Postman use identical Windows/Linux defaults.

| Action | Shortcut and scope |
| --- | --- |
| Search traffic | Cmd/Ctrl+F in Capture; Enter or ↓ moves to the list |
| Navigate / inspect / return | ↑/↓ in the list; Enter focuses the inspector; Esc returns to the list |
| Focus primary input | Cmd/Ctrl+L: request list in Capture, URL in Requests |
| Edit captured request | Cmd/Ctrl+Alt+Enter; opens an unsent draft and focuses its URL |
| Replay immediately | Cmd/Ctrl+R in Live; sends without confirmation |
| Advanced replay | Cmd/Ctrl+Alt+R in Live; review options before **Send replays** |
| Send current draft | Cmd/Ctrl+Enter in Requests; unavailable while sending or capture is stopped |
| Save current draft | Cmd/Ctrl+S |
| Compare exact last send with source | Cmd/Ctrl+Shift+D after sending a draft opened from Capture |
| Go Back / Go Forward | Linux: `Ctrl+Alt+-` / `Ctrl+Shift+-`; macOS: `Control+-` / `Control+Shift+-`; Windows: Alt+← / Alt+→ |
| Switch in recent-use order | Ctrl+Tab / Ctrl+Shift+Tab |
| Next / previous open request in tab order | `Cmd/Ctrl+Shift+]` / `Cmd/Ctrl+Shift+[` |
| Close current request | Cmd/Ctrl+W; asks about unsaved changes; unavailable while sending |
| Close the focused tab | Delete or Backspace, with the keyboard on a tab; asks about unsaved changes |
| Actions of a collection row | Shift+F10, with the keyboard on the row |
| Close window | Cmd/Ctrl+Shift+W (separate from closing a request) |
| Quit the app | Cmd+Q on macOS, Ctrl+Q on Linux, File → Exit on Windows |
| Manage Host profiles | Cmd/Ctrl+Shift+H |

Plain Enter in the URL input never sends. Dialogs own their shortcuts: sending,
opening drafts and workspace commands cannot act through a modal. Local response
editors keep their own Find commands. Cmd/Ctrl+1 opens Live, Cmd/Ctrl+2 opens
Collections and Cmd/Ctrl+3 opens Sessions. Use Cmd/Ctrl+Shift+F to open
**Search Everywhere** in the sidebar.

Cmd/Ctrl+Shift+U toggles **Replace**. On Linux, an input method may use
Ctrl+Shift+U for Unicode entry in text fields. From the search field, press
Shift+Tab to focus **Toggle Replace**, then Space to expand or collapse it.

### Continuous debugging

A capture is edited and sent where it is, in its row's inspector, so the list,
its search, protocol, header/body and triage conditions and a paused list stay
as they were while traffic continues arriving. Escape returns to the list and
Enter reopens the same document, with its edits, response and comparison. In
Live, Cmd/Ctrl+Enter sends only while the focus is in the inspector, so the
shortcut never sends the row under the list's focus by surprise.
Open requests from the library still require save or discard before
closing; open requests, the one shown and their saved/unsaved baseline are
checkpointed privately for restart and never send on restore.
Header, text-body, JSON and hex reading positions survive leaving Capture;
choosing a different request resets those readers.

After sending, **Compare with source** uses the captured source and this
document's last send, not the next matching URL or the current unsent edits. Each
document keeps its own comparison part, side order, split/unified layout and
reader state. Comparison fills the work area and **Back to response** returns to
the response tab that was open; a subsequent send leaves the comparison and
shows the new response.

The last-send side represents the initial client request and final HTTP response.
Request headers include client-side processing, but proxy rules can still change
the forwarded exchange; followed redirects can return a response from another
URL. Capture remains the source for individual wire exchanges. Previews are
bounded to 8 MiB and explicitly mark incomplete text. Sending is a real network
operation and is not undone by returning to Capture or closing a tab.

### Runs (retained attempts)

**Runs…** in Commands opens the same retained store as
**Runs** in the collection **⋯** menu. It retains independent snapshots of Send and Runner
attempts, including failures: authored draft, environment name, referenced-variable
snapshot, Console, prepared request/final response, checks, summary and notes.
It also keeps one **summary** for each finished interactive gRPC, MQTT, MCP,
Socket.IO and WebSocket session: final state, problem, sent/received counts and
the last 40 timeline lines with their usual preview limit. A session summary is
a record of what happened, not a replayable connection.
Only referenced variables are retained, not the entire environment. Repeated
method/URL attempts remain separate.

Settings → Capture → **Memory** sets **Run records** (default 100) and
**History size** (default 32 MiB). When the encoded log would exceed the size,
the oldest request/response bodies are spilled to private files beside
`experiments.json` instead of discarding the attempt. Those files have a
separate budget of the same size and are removed with their record or when
you clear runs. When space or the record limit forces an eviction, the app
drops older ordinary records before favorites. It protects the baseline.

Choose
a baseline or **Use as left**, then compare any other attempt using the existing
body/header diff. **Ignore JSON keys** removes comma-separated top-level response
keys only in the comparison; invalid or incomplete JSON is never normalized.
Original snapshots stay unchanged. **Open as draft** restores the original
editable request and recorded result without sending or running scripts.

`~/.vscroxy/experiments.json` is an atomic, private (0600), unencrypted checkpoint.
It may contain credentials and bodies. It keeps at most 256 KiB per request/response
payload with explicit truncation/missing-body warnings. Binary payloads survive
restart losslessly and never depend on temporary capture spill files. Open drafts
retain their full authored content within the configured log budget; an oversized
checkpoint reports an error rather than silently discarding draft data. Corrupt
or unsupported archives are left untouched and reported read-only. Notes and
baseline persist; comparison layout and ignored-key choices are session-local.
**Clear runs…** asks before removing records; it leaves open drafts,
saved requests and captured traffic alone. This is a debugging notebook, not a
complete wire archive: redirect hops remain in Capture and cookies/variables may
have changed since a run.

### Capture-linked Runs

**Runs** on a captured exchange or its editable draft opens the same
workbench scoped to that capture's linked open drafts and retained experiments.
Links use stable identities, not method/URL or reusable capture IDs. The immutable
source snapshot, draft identity and run links survive restart. If the source is no
longer in Capture, that button is disabled and the retained snapshot remains
available. **Origin draft** returns to the exact originating tab without replacing
unsent edits; **Open as draft** creates a new editable branch without sending.

**Compare source** compares the original capture snapshot against the experiment's
client request/final response. **Recorded interventions** shows actual captured
scenario/rule actions for the selected wire exchange, never inferred from today's
configuration. Each HTTP(S) Send or Runner attempt has a local correlation identity, including
across redirect hops; it is not sent as an HTTP header. Up to 16 separate wire
exchanges are retained per run. Missing wire evidence is labeled explicitly and
does not imply that no rule ran. Interactive WebSocket sends are not
linked into this HTTP(S) history.

Source/wire snapshots share the checkpoint's configured count and size limits
and 256 KiB-per-body limit, with explicit incomplete-body diagnostics. They may
contain credentials, private URLs and rule details; this is local, unencrypted
debugging history, not sanitized evidence for sharing.

### Sessions

Expand **Sessions** under **Traffic** or press Ctrl/Cmd+3.
**Save request and response locally** in a capture's inspector,
row menu or Commands snapshots that exchange, including retained stream messages.
**Save full capture** in the sidebar keeps the entire live capture. Later capture changes
never change these snapshots.

**Open session…** accepts multiple session files, up to 48 MiB each. It stores private copies under `~/.vscroxy/sessions/`;
the imported originals are never overwritten. Saved sessions stay in the sidebar
after restart; startup reads only their titles, and a session's payloads load
when it opens. Open sessions have separate tabs, marked **Historical · read-only
payloads**. Closing a tab keeps its saved file and releases its payloads.
**Delete…** in the session bar, or right-clicking it in the sidebar, removes the
saved file after confirmation. This cannot be undone. Opening, annotating and comparing
never replace live traffic, change rules, run scripts or send requests.

Choose an exchange and use **Pin**, a color, exchange notes or session notes;
the title and every annotation save as they change. Writes are ordered in the
background and flushed on quit; a failed write shows in the session bar. Headers (including
trailers), bodies, messages and connection diagnostics are read-only; sensitive
header values are masked until **Reveal credentials**. Search matches URL, status,
notes and errors literally, case-insensitively; it does not search payloads.

Choose **Use as left**, switch exchange or session tab, then **Compare with left**
to reuse the header/body Diff reader. Numeric IDs reused by different sessions do
not link exchanges. **Export session…** uses the common redaction review above.
Local sessions remain private, unencrypted historical data, not verified current
network or certificate state.

## Language

The interface is available in English and Simplified Chinese. English is the
source language; user data, protocol identifiers (methods, header names, status
text, JSON-RPC methods), file formats and the log in `~/.vscroxy/logs` stay as
they are in either language.

Choose the language in **Settings → General → Language**:

- **System** (the default) follows the computer's preferred languages, and
  shows English when none of them is Chinese.
- **English** and **简体中文** choose a language whatever the system says.

The change applies at once, without a restart, to the main window, Settings,
Tools and the menu bar. The choice is kept for the next launch.

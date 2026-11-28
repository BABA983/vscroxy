package app

import (
	"maps"
	"slices"
	"strings"
)

// headerDocs explains the standard headers the Headers tab shows, so the pane
// teaches what a header is for while it shows its value.
var headerDocs = map[string]string{
	"accept":                              "The media types the client accepts, such as application/json; */* accepts any.",
	"accept-charset":                      "The character sets the client accepts.",
	"accept-encoding":                     "The compression the client can decode, such as gzip, deflate, br or zstd.",
	"accept-language":                     "The natural languages the client prefers, with optional quality weights.",
	"accept-ranges":                       "What part of a body the server can send, such as bytes.",
	"access-control-allow-credentials":    "CORS: whether the browser may send cookies and credentials to the other origin.",
	"access-control-allow-headers":        "CORS: the request headers a cross-origin request may send.",
	"access-control-allow-methods":        "CORS: the methods a cross-origin request may use.",
	"access-control-allow-origin":         "CORS: the origins allowed to read the response; * allows any.",
	"access-control-expose-headers":       "CORS: the response headers the browser may hand to the page.",
	"access-control-max-age":              "CORS: how long a preflight answer may be cached, in seconds.",
	"access-control-request-headers":      "CORS: the headers a preflight is asking about.",
	"access-control-request-method":       "CORS: the method a preflight is asking about.",
	"age":                                 "The seconds the response spent in caches before this hop.",
	"allow":                               "The methods the resource supports, sent with a 405.",
	"alt-svc":                             "Other endpoints for the same origin, such as HTTP/3 on another port.",
	"authorization":                       "The credentials for the request, such as a Bearer token or Basic base64 pair.",
	"cache-control":                       "The freshness rules for caches: max-age, no-store, no-cache, private, must-revalidate.",
	"clear-site-data":                     "Tells the browser to drop stored data for the origin.",
	"connection":                          "Hop-by-hop options for this connection, such as keep-alive or close.",
	"content-disposition":                 "Whether the browser shows the body inline or saves it, and under what name.",
	"content-encoding":                    "How the body is compressed, such as gzip or br.",
	"content-language":                    "The natural language of the body.",
	"content-length":                      "The body's size in bytes, as sent on this connection.",
	"content-range":                       "Which part of the whole resource a partial body carries.",
	"content-security-policy":             "Which sources the page may load scripts, styles, images and frames from.",
	"content-security-policy-report-only": "Reports policy violations without blocking anything.",
	"content-type":                        "The body's media type and character set, such as application/json; charset=utf-8.",
	"cookie":                              "The cookies the client sends back for this origin.",
	"cross-origin-embedder-policy":        "Whether the page may embed cross-origin resources that need their own policy.",
	"cross-origin-opener-policy":          "Whether the page may share a browsing context with another origin.",
	"cross-origin-resource-policy":        "Who may load this resource across origins.",
	"date":                                "When the message was generated, in GMT.",
	"dnt":                                 "Do Not Track: the client asking not to be tracked.",
	"etag":                                "A version tag for the body, which If-None-Match sends back to revalidate it.",
	"expect":                              "What the client expects of the server before it sends the body, such as 100-continue.",
	"expires":                             "When the response becomes stale, for caches that predate Cache-Control.",
	"forwarded":                           "The addresses and protocols a proxy saw, in a standard form.",
	"host":                                "The virtual host the request targets, with the port when it is not the default.",
	"if-match":                            "Only act if the body still has this version tag.",
	"if-modified-since":                   "Only send the body if it changed after this date.",
	"if-none-match":                       "Only send the body if its version tag differs; a 304 otherwise.",
	"if-range":                            "Only send the requested range if the body still matches.",
	"if-unmodified-since":                 "Only act if the body has not changed since this date.",
	"keep-alive":                          "Parameters of a persistent connection, such as its timeout.",
	"last-modified":                       "When the body last changed.",
	"link":                                "Related resources, such as a preload or the next page.",
	"location":                            "Where to go next: a redirect target, or the URL of a created resource.",
	"max-forwards":                        "How many proxies may still forward the request.",
	"origin":                              "The scheme, host and port that made the request; CORS compares it.",
	"permissions-policy":                  "Which browser features the page may use, such as camera or geolocation.",
	"pragma":                              "A HTTP/1.0 cache directive; no-cache is the one that still matters.",
	"proxy-authenticate":                  "How to authenticate to the proxy, sent with a 407.",
	"proxy-authorization":                 "The credentials for the proxy itself.",
	"range":                               "Asks for part of the body, such as bytes=0-1023.",
	"referer":                             "The page the request came from; the spelling is a historical typo.",
	"referrer-policy":                     "How much of the referring URL the browser sends along.",
	"retry-after":                         "How long to wait before retrying, in seconds or as a date.",
	"sec-fetch-dest":                      "What the browser is fetching for: document, image, script and so on.",
	"sec-fetch-mode":                      "Whether the fetch is a navigation, a same-origin call or CORS.",
	"sec-fetch-site":                      "Whether the request comes from the same origin, the same site, or elsewhere.",
	"sec-websocket-accept":                "The server's proof that it accepted this WebSocket handshake.",
	"sec-websocket-extensions":            "Extensions offered for a WebSocket, such as permessage-deflate.",
	"sec-websocket-key":                   "The client's nonce for a WebSocket handshake.",
	"sec-websocket-protocol":              "The subprotocols offered or chosen for a WebSocket.",
	"sec-websocket-version":               "The WebSocket protocol version, 13 today.",
	"server":                              "Names the software that answered.",
	"server-timing":                       "Timings the server measured, which a browser can show in its devtools.",
	"set-cookie":                          "A cookie for the client to store, with its domain, path, expiry and flags.",
	"strict-transport-security":           "HSTS: how long the browser must use HTTPS for this host, and its subdomains.",
	"te":                                  "The transfer codings the client accepts.",
	"timing-allow-origin":                 "Which origins may read the resource's timing details.",
	"trailer":                             "The headers that follow the body.",
	"transfer-encoding":                   "How the body is framed on the wire, such as chunked.",
	"upgrade":                             "Asks to switch this connection to another protocol, such as WebSocket.",
	"upgrade-insecure-requests":           "The browser asking the server to upgrade insecure subresources to HTTPS.",
	"user-agent":                          "Names the client software and its version.",
	"vary":                                "The request headers that change the response, so caches keep them apart.",
	"via":                                 "The proxies a message passed through.",
	"www-authenticate":                    "How to authenticate, sent with a 401.",
	"x-cache":                             "Whether a cache served this response, and how.",
	"x-content-type-options":              "nosniff stops the browser from guessing a type and running it.",
	"x-frame-options":                     "Whether the page may be framed, which blocks clickjacking.",
	"x-forwarded-for":                     "The client addresses a proxy saw, oldest first.",
	"x-forwarded-host":                    "The host the client asked for, as a proxy saw it.",
	"x-forwarded-proto":                   "The scheme the client used, as a proxy saw it.",
	"x-powered-by":                        "Names the framework that served the request.",
	"x-real-ip":                           "The client address, as a proxy recorded it.",
	"x-request-id":                        "An identifier a service assigns to trace one request through its logs.",
	"x-xss-protection":                    "An obsolete XSS filter switch, kept by older servers.",
	":authority":                          "HTTP/2 pseudo-header: the host and port the request targets.",
	":method":                             "HTTP/2 pseudo-header: the request method.",
	":path":                               "HTTP/2 pseudo-header: the path and query.",
	":scheme":                             "HTTP/2 pseudo-header: http or https.",
	":status":                             "HTTP/2 pseudo-header: the response status code.",
}

// headerDoc is the reference for a header, or nothing for one this app does
// not know.
func headerDoc(name string) string {
	return headerDocs[strings.ToLower(strings.TrimSpace(name))]
}

// headerValues are the values the Headers table offers for the standard
// headers whose value is easy to misspell. They are wire values, not app
// strings, so they stay in their protocol's own spelling.
var headerValues = map[string][]string{
	"accept":          {"application/json", "text/html", "text/plain", "application/xml", "*/*"},
	"accept-encoding": {"gzip", "deflate", "br", "zstd", "gzip, deflate, br, zstd"},
	"authorization":   {"Bearer ", "Basic "},
	"cache-control":   {"no-cache", "no-store", "max-age=0", "must-revalidate", "private", "public"},
	"content-type": {"application/json", "application/x-www-form-urlencoded", "multipart/form-data",
		"text/plain", "application/xml", "text/html", "application/octet-stream"},
}

// headerNameSuggestions ranks the standard header names for a typed prefix:
// names that start with it first, then names that contain it, each group in
// alphabetical order. An exact name closes the completion.
func headerNameSuggestions(prefix string, limit int) []string {
	return rankHeaderSuggestions(prefix, slices.Sorted(maps.Keys(headerDocs)), limit)
}

// headerValueSuggestions ranks the common values for the row's header name.
func headerValueSuggestions(name, prefix string, limit int) []string {
	return rankHeaderSuggestions(prefix, headerValues[strings.ToLower(strings.TrimSpace(name))], limit)
}

// rankHeaderSuggestions is the case-insensitive prefix-then-contains order the
// header completion uses, with a candidate already typed counting as done.
func rankHeaderSuggestions(prefix string, candidates []string, limit int) []string {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	if prefix == "" {
		return nil
	}
	var starts, contains []string
	for _, candidate := range candidates {
		lower := strings.ToLower(candidate)
		switch {
		case lower == prefix:
			return nil
		case strings.HasPrefix(lower, prefix):
			starts = append(starts, candidate)
		case strings.Contains(lower, prefix):
			contains = append(contains, candidate)
		}
	}
	ranked := append(starts, contains...)
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	return ranked
}

// statusDocs explains the status codes a proxy shows, so a 429 or a 304 is not
// just a number in the table.
var statusDocs = map[int]string{
	100: "Continue: the server got the headers and the client may send the body.",
	101: "Switching Protocols: the connection moves to another protocol, such as WebSocket.",
	102: "Processing: the server accepted the request and is still working on it.",
	103: "Early Hints: headers to preload while the final response is prepared.",
	200: "OK: the request succeeded and the body is the result.",
	201: "Created: the request made a resource; its URL is in Location.",
	202: "Accepted: the request is queued for later work.",
	203: "Non-Authoritative Information: the body came from a transforming proxy.",
	204: "No Content: it succeeded and there is no body.",
	205: "Reset Content: it succeeded; the client should reset its view.",
	206: "Partial Content: the body is the range the client asked for.",
	207: "Multi-Status: the body carries a status for each part of a batch.",
	226: "IM Used: the body is a set of patches to the resource.",
	300: "Multiple Choices: several representations are available.",
	301: "Moved Permanently: the resource lives at the URL in Location now; caches keep it.",
	302: "Found: a temporary redirect that clients usually follow with a GET.",
	303: "See Other: fetch the URL in Location with a GET instead.",
	304: "Not Modified: the client's copy is still fresh, so there is no body.",
	307: "Temporary Redirect: like 302, but the method and body must be kept.",
	308: "Permanent Redirect: like 301, but the method and body must be kept.",
	400: "Bad Request: the request is malformed or fails a check.",
	401: "Unauthorized: the request needs credentials; see WWW-Authenticate.",
	402: "Payment Required: reserved, and used by some APIs for a quota.",
	403: "Forbidden: the server knows who you are and will not allow it.",
	404: "Not Found: no resource at this URL.",
	405: "Method Not Allowed: the URL exists but not for this method; see Allow.",
	406: "Not Acceptable: the server cannot produce what Accept asked for.",
	407: "Proxy Authentication Required: the proxy itself wants credentials.",
	408: "Request Timeout: the server gave up waiting for the request.",
	409: "Conflict: the request clashes with the resource's current state.",
	410: "Gone: the resource was here and was removed for good.",
	411: "Length Required: the server needs a Content-Length.",
	412: "Precondition Failed: an If-Match or If-Unmodified-Since did not hold.",
	413: "Content Too Large: the body is bigger than the server accepts.",
	414: "URI Too Long: the URL is longer than the server accepts.",
	415: "Unsupported Media Type: the server cannot read this Content-Type.",
	416: "Range Not Satisfiable: the requested range is outside the body.",
	417: "Expectation Failed: the server cannot meet the Expect header.",
	418: "I'm a teapot: an April Fools' code, still returned by some servers.",
	421: "Misdirected Request: the connection cannot serve this authority.",
	422: "Unprocessable Content: the body is well formed but fails validation.",
	423: "Locked: the resource is locked by someone else.",
	424: "Failed Dependency: an earlier request in a batch failed.",
	425: "Too Early: the server will not replay a request that may be replayed.",
	426: "Upgrade Required: retry over another protocol, named in Upgrade.",
	428: "Precondition Required: the server wants If-Match to avoid lost updates.",
	429: "Too Many Requests: rate limited; see Retry-After.",
	431: "Request Header Fields Too Large: the headers are too big.",
	451: "Unavailable For Legal Reasons: blocked by law, such as a censorship order.",
	500: "Internal Server Error: the server failed without a better reason.",
	501: "Not Implemented: the server does not support this method or feature.",
	502: "Bad Gateway: a proxy got an unusable answer from the server behind it.",
	503: "Service Unavailable: the server is overloaded or down; see Retry-After.",
	504: "Gateway Timeout: a proxy waited too long for the server behind it.",
	505: "HTTP Version Not Supported: the server cannot speak this HTTP version.",
	507: "Insufficient Storage: the server has no room to store the request.",
	508: "Loop Detected: a WebDAV server found a cycle.",
	511: "Network Authentication Required: a captive portal wants a sign-in first.",
}

// statusDoc is the reference for a status code, or nothing for one this app
// does not know.
func statusDoc(code int) string {
	return statusDocs[code]
}

package app

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// headerDocs explains the standard headers the Headers tab shows, so the pane
// teaches what a header is for while it shows its value.
var headerDocs = map[string]func() string{
	"cf-ray":                              locales.CacheTrace,
	"x-vercel-id":                         locales.CacheTrace,
	"x-amz-cf-id":                         locales.CacheTrace,
	"x-vercel-cache":                      locales.CacheNamedStatus,
	"cf-cache-status":                     locales.FieldCfCache,
	"cache-status":                        locales.FieldCacheStatus,
	"cdn-cache-control":                   locales.FieldCdnControl,
	"cloudflare-cdn-cache-control":        locales.FieldCdnControl,
	"surrogate-control":                   locales.FieldSurrogate,
	"accept":                              locales.HttpFieldAccept,
	"accept-charset":                      locales.HttpFieldAcceptCharset,
	"accept-encoding":                     locales.HttpFieldAcceptEncoding,
	"accept-language":                     locales.HttpFieldAcceptLanguage,
	"accept-ranges":                       locales.HttpFieldAcceptRanges,
	"access-control-allow-credentials":    locales.HttpFieldAccessControlAllowCredentials,
	"access-control-allow-headers":        locales.HttpFieldAccessControlAllowHeaders,
	"access-control-allow-methods":        locales.HttpFieldAccessControlAllowMethods,
	"access-control-allow-origin":         locales.HttpFieldAccessControlAllowOrigin,
	"access-control-expose-headers":       locales.HttpFieldAccessControlExposeHeaders,
	"access-control-max-age":              locales.HttpFieldAccessControlMaxAge,
	"access-control-request-headers":      locales.HttpFieldAccessControlRequestHeaders,
	"access-control-request-method":       locales.HttpFieldAccessControlRequestMethod,
	"age":                                 locales.HttpFieldAge,
	"allow":                               locales.HttpFieldAllow,
	"alt-svc":                             locales.HttpFieldAltSvc,
	"authorization":                       locales.HttpFieldAuthorization,
	"cache-control":                       locales.HttpFieldCacheControl,
	"clear-site-data":                     locales.HttpFieldClearSiteData,
	"connection":                          locales.HttpFieldConnection,
	"content-disposition":                 locales.HttpFieldContentDisposition,
	"content-encoding":                    locales.HttpFieldContentEncoding,
	"content-language":                    locales.HttpFieldContentLanguage,
	"content-length":                      locales.HttpFieldContentLength,
	"content-range":                       locales.HttpFieldContentRange,
	"content-security-policy":             locales.HttpFieldContentSecurityPolicy,
	"content-security-policy-report-only": locales.HttpFieldContentSecurityPolicyReportOnly,
	"content-type":                        locales.HttpFieldContentType,
	"cookie":                              locales.HttpFieldCookie,
	"cross-origin-embedder-policy":        locales.HttpFieldCrossOriginEmbedderPolicy,
	"cross-origin-opener-policy":          locales.HttpFieldCrossOriginOpenerPolicy,
	"cross-origin-resource-policy":        locales.HttpFieldCrossOriginResourcePolicy,
	"date":                                locales.HttpFieldDate,
	"dnt":                                 locales.HttpFieldDnt,
	"etag":                                locales.HttpFieldEtag,
	"expect":                              locales.HttpFieldExpect,
	"expires":                             locales.HttpFieldExpires,
	"forwarded":                           locales.HttpFieldForwarded,
	"host":                                locales.HttpFieldHost,
	"if-match":                            locales.HttpFieldIfMatch,
	"if-modified-since":                   locales.HttpFieldIfModifiedSince,
	"if-none-match":                       locales.HttpFieldIfNoneMatch,
	"if-range":                            locales.HttpFieldIfRange,
	"if-unmodified-since":                 locales.HttpFieldIfUnmodifiedSince,
	"keep-alive":                          locales.HttpFieldKeepAlive,
	"last-modified":                       locales.HttpFieldLastModified,
	"link":                                locales.HttpFieldLink,
	"location":                            locales.HttpFieldLocation,
	"max-forwards":                        locales.HttpFieldMaxForwards,
	"origin":                              locales.HttpFieldOrigin,
	"permissions-policy":                  locales.HttpFieldPermissionsPolicy,
	"pragma":                              locales.HttpFieldPragma,
	"proxy-authenticate":                  locales.HttpFieldProxyAuthenticate,
	"proxy-authorization":                 locales.HttpFieldProxyAuthorization,
	"range":                               locales.HttpFieldRange,
	"referer":                             locales.HttpFieldReferer,
	"referrer-policy":                     locales.HttpFieldReferrerPolicy,
	"retry-after":                         locales.HttpFieldRetryAfter,
	"sec-fetch-dest":                      locales.HttpFieldSecFetchDest,
	"sec-fetch-mode":                      locales.HttpFieldSecFetchMode,
	"sec-fetch-site":                      locales.HttpFieldSecFetchSite,
	"sec-websocket-accept":                locales.HttpFieldSecWebsocketAccept,
	"sec-websocket-extensions":            locales.HttpFieldSecWebsocketExtensions,
	"sec-websocket-key":                   locales.HttpFieldSecWebsocketKey,
	"sec-websocket-protocol":              locales.HttpFieldSecWebsocketProtocol,
	"sec-websocket-version":               locales.HttpFieldSecWebsocketVersion,
	"server":                              locales.HttpFieldServer,
	"server-timing":                       locales.HttpFieldServerTiming,
	"set-cookie":                          locales.HttpFieldSetCookie,
	"strict-transport-security":           locales.HttpFieldStrictTransportSecurity,
	"te":                                  locales.HttpFieldTe,
	"timing-allow-origin":                 locales.HttpFieldTimingAllowOrigin,
	"trailer":                             locales.HttpFieldTrailer,
	"transfer-encoding":                   locales.HttpFieldTransferEncoding,
	"upgrade":                             locales.HttpFieldUpgrade,
	"upgrade-insecure-requests":           locales.HttpFieldUpgradeInsecureRequests,
	"user-agent":                          locales.HttpFieldUserAgent,
	"vary":                                locales.HttpFieldVary,
	"via":                                 locales.HttpFieldVia,
	"www-authenticate":                    locales.HttpFieldWwwAuthenticate,
	"x-cache":                             locales.HttpFieldXCache,
	"x-content-type-options":              locales.HttpFieldXContentTypeOptions,
	"x-frame-options":                     locales.HttpFieldXFrameOptions,
	"x-forwarded-for":                     locales.HttpFieldXForwardedFor,
	"x-forwarded-host":                    locales.HttpFieldXForwardedHost,
	"x-forwarded-proto":                   locales.HttpFieldXForwardedProto,
	"x-powered-by":                        locales.HttpFieldXPoweredBy,
	"x-real-ip":                           locales.HttpFieldXRealIp,
	"x-request-id":                        locales.HttpFieldXRequestId,
	"x-xss-protection":                    locales.HttpFieldXXssProtection,
	":authority":                          locales.HttpFieldAuthority,
	":method":                             locales.HttpFieldMethod,
	":path":                               locales.HttpFieldPath,
	":scheme":                             locales.HttpFieldScheme,
	":status":                             locales.HttpFieldStatus,
}

// headerDoc is the reference for a header, or nothing for one this app does
// not know.
func headerDoc(name string) string {
	if doc := headerDocs[strings.ToLower(strings.TrimSpace(name))]; doc != nil {
		return doc()
	}
	return ""
}

type headerContext struct {
	capture        *flow
	request        bool
	status         int
	bothValidators bool
}

func (f flow) headerContext(request bool) headerContext {
	return headerContext{request: request, status: f.status, bothValidators: f.reqHeader.Get("If-None-Match") != "" && f.reqHeader.Get("If-Modified-Since") != ""}
}

// rewritePath is a rule's name for the header called name on this side.
func (h headerContext) rewritePath(name string) string {
	if h.request {
		return "request.header." + name
	}
	return "response.header." + name
}

func (h headerContext) tip(e ui.Element, name, value string) ui.Element {
	doc := headerDoc(name)
	if doc == "" {
		return uikit.Tip(e, name)
	}
	side := locales.ResponseHeader()
	if h.request {
		side = locales.RequestHeader()
	}
	rows := []uikit.HoverCardRow{{Key: locales.FieldPurpose(), Value: doc}}
	if note := h.interpret(strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)); note != "" {
		rows = append(rows, uikit.HoverCardRow{Key: locales.FieldObserved(), Value: note})
	}
	return uikit.CardTip(e, uikit.NewHoverCard(name, side, rows))
}

func (h headerContext) interpret(name, value string) string {
	var notes []string
	switch name {
	case "cache-control", "cdn-cache-control", "cloudflare-cdn-cache-control":
		if !h.request || name == "cache-control" {
			return cacheDirectives(value, h.request)
		}
		return ""
	case "if-none-match", "if-modified-since":
		if !h.request {
			return ""
		}
		if h.bothValidators {
			notes = append(notes, locales.FieldTagFirst())
		}
	case "etag", "last-modified":
		if h.request {
			return ""
		}
		if name == "etag" && strings.HasPrefix(value, `W/"`) && strings.HasSuffix(value, `"`) {
			notes = append(notes, locales.FieldWeakTag())
		}
	default:
		if h.request {
			return ""
		}
		switch name {
		case "age":
			if _, err := strconv.ParseUint(value, 10, 64); err == nil {
				return locales.FieldAgeValue(value)
			}
		case "vary":
			if value == "*" {
				return locales.FieldVaryAll()
			}
		case "cache-status":
			_, note := cacheLayerSummary(parseCacheLayers([]string{value}))
			return note
		case "cf-cache-status", "x-cache", "x-vercel-cache":
			_, note := cacheReport(strings.ToUpper(value))
			return note
		}
		return ""
	}
	if h.status == 304 {
		notes = append(notes, locales.Field304())
	}
	return strings.Join(notes, "\n")
}

func cacheReport(result string) (string, string) {
	switch result {
	case "HIT":
		return result, locales.FieldHit()
	case "MISS":
		return result, locales.FieldMiss()
	case "BYPASS":
		return result, locales.FieldBypass()
	case "REVALIDATED":
		return result, locales.FieldRevalidated()
	case "STALE":
		return result, locales.FieldStale()
	}
	return "", ""
}

func splitHeaderList(value string) []string {
	var directives []string
	// A quoted field list can contain commas and escaped quotes.
	quoted, escaped := false, false
	start := 0
	for i, r := range value + "," {
		switch {
		case escaped:
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
		}
		if quoted || r != ',' {
			continue
		}
		directives = append(directives, strings.TrimSpace(value[start:i]))
		start = i + 1
	}
	return directives
}

func cacheDirectives(value string, request bool) string {
	var notes []string
	for _, directive := range splitHeaderList(strings.ToLower(value)) {
		var note string
		switch {
		case directive == "no-store":
			return locales.FieldNoStore()
		case directive == "no-cache":
			note = locales.FieldNoCache()
		case !request && directive == "private":
			note = locales.FieldPrivate()
		case !request && directive == "must-revalidate":
			note = locales.FieldValidate()
		default:
			key, seconds, _ := strings.Cut(directive, "=")
			if _, err := strconv.ParseUint(seconds, 10, 64); err != nil {
				continue
			}
			switch {
			case key == "max-age" && request:
				note = locales.FieldRequestAge(seconds)
			case key == "max-age":
				note = locales.FieldMaxAge(seconds)
			case key == "s-maxage" && !request:
				note = locales.FieldSharedAge(seconds)
			}
		}
		if note != "" && len(notes) < 4 && !slices.Contains(notes, note) {
			notes = append(notes, note)
		}
	}
	return strings.Join(notes, "\n")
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

// Protocol terms live beside the header and status references. Keep them out
// of headerDocs: that table also feeds header-name completion in the editor.
var protocolTerms = map[string]func() string{
	"SNI": locales.TermSNI, "TLS": locales.TermTLS, "QUIC": locales.TermQUIC,
	"preflight": locales.TermPreflight, "CORS": locales.TermCORS,
}

func (a *app) glossary(query string) []action {
	q := strings.ToLower(query)
	if len(q) < 2 {
		return nil
	}
	var items []action
	add := func(name, text string) {
		items = append(items, do("glossary."+name, name+" · "+locales.LearnTerms(), func() {
			a.termName, a.termText, a.termOpen = name, text, true
		}))
	}
	for name, doc := range protocolTerms {
		if strings.HasPrefix(strings.ToLower(name), q) {
			add(name, doc())
		}
	}
	for name, doc := range headerDocs {
		if strings.HasPrefix(name, q) {
			if name == "etag" {
				name = "ETag"
			} else {
				name = http.CanonicalHeaderKey(name)
			}
			add(name, doc())
		}
	}
	if code, err := strconv.Atoi(strings.TrimPrefix(q, "http ")); err == nil && statusDoc(code) != "" {
		add("HTTP "+strconv.Itoa(code), statusDoc(code))
	}
	return items
}

func (a *app) termModal() {
	open := bindField(&a.termOpen)
	uikit.Modal(open, locales.LearnTerms(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(a.termName)
			uikit.Prose(a.termText).Selectable()
			uikit.DialogFooter().Children(func() { uikit.PrimaryButton(locales.Close()).AutoFocus().OnClick(func() { open.Set(false) }) })
		})
	})
}

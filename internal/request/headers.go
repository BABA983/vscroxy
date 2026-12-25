package request

import (
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// HeaderBlock writes headers the way the editor takes them back.
func HeaderBlock(h http.Header) string {
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(h)) {
		for _, value := range h[key] {
			b.WriteString(key + ": " + value + "\n")
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// ParseHeaderBlock reads the editor's headers, one "Key: Value" per line.
func ParseHeaderBlock(text string) http.Header {
	h := http.Header{}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		h.Add(key, strings.TrimSpace(value))
	}
	return h
}

// GeneratedHeaderSource says where a generated header's value comes from, so
// the Headers tab can explain it without repeating the sender's rules.
type GeneratedHeaderSource uint8

const (
	GeneratedHost GeneratedHeaderSource = iota
	GeneratedUserAgent
	GeneratedAcceptEncoding
	GeneratedContentType
	GeneratedContentLength
	GeneratedConnection
)

// GeneratedHeader is a request header the HTTP sender adds on its own.
type GeneratedHeader struct {
	Name   string
	Value  string
	Source GeneratedHeaderSource
}

// GeneratedHeaders returns the headers the HTTP sender adds to a request with
// this method, URL, headers, body type and body size, in table order. A
// header the request already has is left out, and the request's own value
// wins, except a Content-Type that does not name the form it sends.
//
// bodySize is the encoded body's length, or a negative number when the body
// will carry a size only the send can calculate, as a multipart boundary
// does; Content-Length then has an empty Value. The send itself supplies the
// exact length, so a test can compare this list with what the origin sees.
//
// These are the replay client's headers: Host from the URL, Go's default
// User-Agent, gzip when no Accept-Encoding or Range is set, the body type's
// Content-Type, Content-Length, and the close this one-request transport
// sends. Both Prepare and the Headers tab call it, so the table and the wire
// agree.
func GeneratedHeaders(method, rawURL string, header http.Header, bodyType string, bodySize int) []GeneratedHeader {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	set := func(name string) bool {
		for key := range header {
			if strings.EqualFold(key, name) {
				return true
			}
		}
		return false
	}
	var out []GeneratedHeader
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" && !set("Host") {
		out = append(out, GeneratedHeader{Name: "Host", Value: u.Host, Source: GeneratedHost})
	}
	if !set("User-Agent") {
		// net/http's request writer uses this when the header is absent.
		out = append(out, GeneratedHeader{Name: "User-Agent", Value: "Go-http-client/1.1", Source: GeneratedUserAgent})
	}
	if !set("Accept-Encoding") && !set("Range") && method != http.MethodHead {
		out = append(out, GeneratedHeader{Name: "Accept-Encoding", Value: "gzip", Source: GeneratedAcceptEncoding})
	}
	written := ""
	for key, values := range header {
		if strings.EqualFold(key, "Content-Type") && len(values) > 0 {
			written = values[0]
		}
	}
	form := bodyType == "URL encoded" || bodyType == "Multipart"
	if _, fits := formContentType(bodyType, written, ""); !set("Content-Type") || form && !fits {
		// A type that does not fit the form is often left from another body
		// type, so the form's own replaces it.
		if contentType := generatedContentType(bodyType); contentType != "" {
			out = append(out, GeneratedHeader{Name: "Content-Type", Value: contentType, Source: GeneratedContentType})
		}
	}
	// net/http writes a length for a body, and also for an empty one on every
	// method but GET and HEAD.
	if bodySize != 0 || method != http.MethodGet && method != http.MethodHead {
		value := ""
		if bodySize >= 0 {
			value = strconv.Itoa(bodySize)
		}
		out = append(out, GeneratedHeader{Name: "Content-Length", Value: value, Source: GeneratedContentLength})
	}
	if !set("Connection") {
		// capture.ReplayWithPolicy disables keep-alives, so net/http writes
		// this on every HTTP/1.1 request.
		out = append(out, GeneratedHeader{Name: "Connection", Value: "close", Source: GeneratedConnection})
	}
	return out
}

// formContentType is the Content-Type a form body sends when the request says
// written, and whether written fits that form. The request owns the type and
// its parameters; the encoder owns the boundary, which only it knows. An empty
// boundary leaves the parameter out.
func formContentType(bodyType, written, boundary string) (string, bool) {
	// A malformed parameter still leaves the media type readable.
	media, params, _ := mime.ParseMediaType(written)
	fits := false
	switch bodyType {
	case "URL encoded":
		if media == generatedContentType(bodyType) {
			return written, true
		}
	case "Multipart":
		if fits = strings.HasPrefix(media, "multipart/"); !fits {
			media, params = generatedContentType(bodyType), nil
		}
		kept := map[string]string{}
		maps.Copy(kept, params)
		delete(kept, "boundary")
		if boundary != "" {
			kept["boundary"] = boundary
		}
		return mime.FormatMediaType(media, kept), fits
	}
	return generatedContentType(bodyType), false
}

// CurlFormContentType is the Content-Type a cURL command with --form options
// must state, or "" when cURL writes the same one itself. cURL adds the
// boundary to the type it is given.
func CurlFormContentType(contentType string) string {
	contentType, _ = formContentType("Multipart", contentType, "")
	if contentType == generatedContentType("Multipart") {
		return ""
	}
	return contentType
}

// generatedContentType is the media type a body type needs when the request
// sets none. A multipart boundary is added by the encoder, so only the media
// type is known before the send.
func generatedContentType(bodyType string) string {
	switch bodyType {
	case "GraphQL":
		return "application/json"
	case "Binary":
		return "application/octet-stream"
	case "URL encoded":
		return "application/x-www-form-urlencoded"
	case "Multipart":
		return "multipart/form-data"
	}
	return ""
}

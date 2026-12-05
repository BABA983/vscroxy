package request

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// SensitiveHeaders are request and response headers whose values are
// credentials or session state. Documentation, repro bundles and session
// replay hide or strip them by default.
var SensitiveHeaders = map[string]bool{
	"Authorization":        true,
	"Proxy-Authorization":  true,
	"Cookie":               true,
	"Set-Cookie":           true,
	"X-Api-Key":            true,
	"X-Auth-Token":         true,
	"Api-Key":              true,
	"X-Amz-Security-Token": true,
}

// IsSensitiveHeader reports whether name carries a credential or session
// state. Names are matched case-insensitively. code is deliberately not here:
// it is an OAuth query parameter, but a JSON or form field named code is often
// the error detail a repro needs to keep.
func IsSensitiveHeader(name string) bool {
	if SensitiveHeaders[http.CanonicalHeaderKey(name)] {
		return true
	}
	lower := strings.ToLower(name)
	return strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") ||
		strings.Contains(lower, "api-key") || strings.Contains(lower, "api_key") || strings.Contains(lower, "apikey") ||
		strings.Contains(lower, "session") || strings.Contains(lower, "signature") || strings.Contains(lower, "credential") ||
		strings.Contains(lower, "auth")
}

// IsSensitiveQuery reports whether a URL query parameter is a credential.
// code is the OAuth authorization code; unlike a body field, it is redacted.
func IsSensitiveQuery(name string) bool {
	return IsSensitiveHeader(name) || strings.EqualFold(name, "code")
}

// RedactURL hides credential query values and URL userinfo passwords. A
// {{variable}} stays as authored: url.String would otherwise percent-encode
// its braces, which reads as noise in documentation and repro bundles.
func RedactURL(raw string) string {
	protected, variables := protectURLVariables(raw)
	u, err := url.Parse(protected)
	if err != nil {
		return restoreURLVariables(protected, variables)
	}
	if u.User != nil {
		if _, set := u.User.Password(); set {
			u.User = url.UserPassword(u.User.Username(), "••••")
		}
	}
	query := u.Query()
	for name := range query {
		if IsSensitiveQuery(name) {
			query.Set(name, "••••")
		}
	}
	u.RawQuery = query.Encode()
	return restoreURLVariables(u.String(), variables)
}

// protectURLVariables replaces {{name}} with an ASCII token URL parsing and
// encoding leave alone, so restoreURLVariables can put the authored text back
// unchanged. Each pair holds the token and the text it stands for.
func protectURLVariables(raw string) (string, [][2]string) {
	var variables [][2]string
	for {
		start := strings.Index(raw, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(raw[start+2:], "}}")
		if end < 0 {
			break
		}
		end += start + 2
		token := "urlvar" + strconv.Itoa(len(variables)) + "x"
		for strings.Contains(raw, token) {
			token += "x"
		}
		variables = append(variables, [2]string{token, raw[start : end+2]})
		raw = raw[:start] + token + raw[end+2:]
	}
	return raw, variables
}

func restoreURLVariables(raw string, variables [][2]string) string {
	for _, variable := range variables {
		raw = strings.ReplaceAll(raw, variable[0], variable[1])
	}
	return raw
}

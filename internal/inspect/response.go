package inspect

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/graphql"
)

// ResponseClock keeps historical results stable when a capture is reopened.
func ResponseClock(res http.Header, at time.Time) (time.Time, string) {
	if dates := res.Values("Date"); len(dates) == 1 {
		if d, err := http.ParseTime(dates[0]); err == nil {
			return d, "Date"
		}
	}
	return at.UTC(), ""
}

// RetryDelay measures from the exchange, never from the time of inspection.
func RetryDelay(res http.Header, clock time.Time) (seconds int64, calculated, ok bool) {
	values := res.Values("Retry-After")
	if len(values) != 1 {
		return 0, false, false
	}
	v := strings.TrimSpace(values[0])
	if n, err := strconv.ParseUint(v, 10, 63); err == nil {
		return int64(n), false, true
	}
	if d, err := http.ParseTime(v); err == nil && !clock.IsZero() {
		return max(0, d.Unix()-clock.Unix()), true, true
	}
	return 0, false, false
}

// QuotaFields keeps simple counters separate from vendor-specific reset clocks.
func QuotaFields(res http.Header) []string {
	var fields []string
	for _, name := range []string{"RateLimit-Limit", "RateLimit-Remaining", "X-RateLimit-Limit", "X-RateLimit-Remaining"} {
		if values := res.Values(name); len(values) == 1 {
			if _, err := strconv.ParseUint(strings.TrimSpace(values[0]), 10, 63); err == nil {
				fields = append(fields, name)
			}
		}
	}
	return fields
}

// ChallengeSchemes never copies challenge parameters, token68 or unknown text.
func ChallengeSchemes(lines []string) []string {
	var schemes []string
	for _, line := range lines {
		for line != "" {
			var part string
			part, line = cutTiming(line, ',')
			name, rest, _ := strings.Cut(strings.TrimSpace(part), " ")
			if strings.HasPrefix(strings.TrimSpace(rest), "=") {
				continue
			}
			for _, scheme := range []string{"Bearer", "Basic", "Digest", "Negotiate", "NTLM"} {
				if strings.EqualFold(name, scheme) && !slices.Contains(schemes, scheme) {
					schemes = append(schemes, scheme)
				}
			}
		}
	}
	return schemes
}

type JWTTime struct {
	Claim   string
	Time    time.Time
	Outside bool
}

// BearerTimes returns only NumericDates. No signature or claim is verified.
func BearerTimes(req http.Header, clock time.Time) ([]JWTTime, bool) {
	values := req.Values("Authorization")
	if len(values) != 1 {
		return nil, false
	}
	scheme, token, _ := strings.Cut(values[0], " ")
	if !strings.EqualFold(scheme, "Bearer") || len(token) > 16<<10 || strings.Count(token, ".") != 2 {
		return nil, false
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	var claims map[string]jsontext.Value
	for i, part := range parts {
		b, err := base64.RawURLEncoding.Strict().DecodeString(part)
		if err != nil || strings.ContainsAny(part, "\r\n") {
			return nil, true
		}
		if i == 0 && (jsontext.Value(b).Kind() != '{' || !jsontext.Value(b).IsValid()) {
			return nil, true
		}
		if i == 1 && json.Unmarshal(b, &claims) != nil {
			return nil, true
		}
	}
	var result []JWTTime
	for _, key := range []string{"iat", "nbf", "exp"} {
		var sec int64
		if v := claims[key]; v.Kind() == '0' && json.Unmarshal(v, &sec) == nil && sec >= -62135596800 && sec <= 253402300799 {
			at := time.Unix(sec, 0).UTC()
			outside := !clock.IsZero() && (key == "exp" && !clock.Before(at) || key == "nbf" && clock.Before(at))
			result = append(result, JWTTime{key, at, outside})
		}
	}
	return result, true
}

const InsightBodyLimit = 128 << 10

type GraphQLResult struct {
	Partial, Incomplete, Inferred bool
	Errors                        int
	Paths                         []string
}

// GraphQLResponse needs an operation, a GraphQL media type or a conventional
// endpoint. An ordinary REST errors array alone isn't evidence of GraphQL.
func GraphQLResponse(method, target, requestType, requestBody, responseType, body string, incomplete bool) GraphQLResult {
	media, _, _ := strings.Cut(responseType, ";")
	declared := strings.EqualFold(strings.TrimSpace(media), "application/graphql-response+json")
	if !declared && len(requestBody) <= InsightBodyLimit && len(target) <= InsightBodyLimit {
		ops, err := graphql.RequestOperations(method, target, requestType, requestBody)
		declared = err == nil && len(ops) > 0
	}
	if !declared {
		if len(target) > InsightBodyLimit {
			return GraphQLResult{}
		}
		u, err := url.Parse(target)
		if err != nil || !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/graphql") {
			return GraphQLResult{}
		}
	}
	r := GraphQLResult{Inferred: !declared, Incomplete: true}
	if incomplete || len(body) > InsightBodyLimit {
		return r
	}
	var envelope struct {
		Data   jsontext.Value `json:"data"`
		Errors []struct {
			Message string         `json:"message"`
			Path    jsontext.Value `json:"path"`
		} `json:"errors"`
	}
	if json.Unmarshal([]byte(body), &envelope) != nil {
		return r
	}
	if len(envelope.Errors) == 0 {
		return GraphQLResult{}
	}
	for _, e := range envelope.Errors {
		if e.Message == "" {
			return r
		}
	}
	r.Incomplete = false
	r.Partial = envelope.Data.Kind() == '{'
	r.Errors = len(envelope.Errors)
	for _, e := range envelope.Errors[:min(r.Errors, 8)] {
		r.Paths = append(r.Paths, errorPath(e.Path))
	}
	return r
}

var graphField = regexp.MustCompile(`^[_a-zA-Z][_a-zA-Z0-9]{0,63}$`)

func errorPath(raw jsontext.Value) string {
	var parts []jsontext.Value
	if len(raw) > 2048 || json.Unmarshal(raw, &parts) != nil || len(parts) > 32 {
		return ""
	}
	var path strings.Builder
	for i, p := range parts {
		var name string
		var index uint32
		switch {
		case p.Kind() == '"' && json.Unmarshal(p, &name) == nil && graphField.MatchString(name):
			if i > 0 {
				path.WriteByte('.')
			}
			path.WriteString(name)
		case i > 0 && p.Kind() == '0' && json.Unmarshal(p, &index) == nil:
			path.WriteString("[" + strconv.FormatUint(uint64(index), 10) + "]")
		default:
			return ""
		}
	}
	return path.String()
}

package inspect

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"
)

// ServerMetric has no start offset. A negative duration means the server
// reported a name or description without a usable duration.
type ServerMetric struct {
	Name, Description string
	Duration          time.Duration
}

// ServerTiming preserves repeated metrics and the order of headers and trailers.
func ServerTiming(headers, trailers http.Header) ([]ServerMetric, bool) {
	var metrics []ServerMetric
	for _, fields := range []http.Header{headers, trailers} {
		for key, values := range fields {
			if !strings.EqualFold(key, "Server-Timing") {
				continue
			}
			for _, line := range values {
				for line != "" {
					var entry string
					entry, line = cutTiming(line, ',')
					name, params, _ := strings.Cut(entry, ";")
					name = strings.TrimSpace(name)
					if !httpguts.ValidHeaderFieldName(name) {
						continue
					}
					if len(metrics) == 64 {
						return metrics, true
					}
					metrics = append(metrics, serverMetric(name, params))
				}
			}
		}
	}
	return metrics, false
}

func serverMetric(name, params string) ServerMetric {
	m := ServerMetric{Name: name, Duration: -1}
	var durationSeen, descriptionSeen bool
	for params != "" {
		var param string
		param, params = cutTiming(params, ';')
		k, v, _ := strings.Cut(param, "=")
		v = strings.TrimSpace(v)
		if strings.HasPrefix(v, `"`) {
			if len(v) < 2 || !strings.HasSuffix(v, `"`) {
				continue
			}
			v = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(v[1 : len(v)-1])
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "desc":
			if !descriptionSeen {
				m.Description, descriptionSeen = v, true
			}
		case "dur":
			if durationSeen {
				continue
			}
			durationSeen = true
			ms, err := strconv.ParseFloat(v, 64)
			ns := ms * float64(time.Millisecond)
			if err == nil && ns >= 0 && ns < math.MaxInt64 {
				m.Duration = time.Duration(math.Round(ns))
			}
		}
	}
	return m
}

// Commas and semicolons inside a quoted description are ordinary text.
func cutTiming(s string, sep byte) (string, string) {
	quoted := false
	for i := 0; i < len(s); i++ {
		switch {
		case quoted && s[i] == '\\':
			i++
		case s[i] == '"':
			quoted = !quoted
		case !quoted && s[i] == sep:
			return s[:i], s[i+1:]
		}
	}
	return s, ""
}

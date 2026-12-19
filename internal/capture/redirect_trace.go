package capture

import (
	"net/http"
	"slices"
	"strings"
)

// RedirectStep contains only display metadata, never URL credentials or queries.
type RedirectStep struct {
	Method, URL string
	Status      int
	Location    string
	// Only the final request's policy fields belong with the final response.
	PolicyHeader http.Header
}

// RedirectTrace follows net/http's response links, including the final exchange
// only when a redirect was actually followed.
func RedirectTrace(resp *http.Response) []RedirectStep {
	if resp.Request == nil || resp.Request.Response == nil {
		return nil
	}
	var steps []RedirectStep
	for r := resp; r != nil && r.Request != nil; r = r.Request.Response {
		u := *r.Request.URL
		u.User, u.RawQuery, u.ForceQuery, u.Fragment = nil, "", false, ""
		step := RedirectStep{Method: r.Request.Method, URL: u.String(), Status: r.StatusCode}
		if r != resp && len(r.Header.Values("Location")) == 1 {
			location, _, _ := strings.Cut(r.Header.Get("Location"), "?")
			location, _, _ = strings.Cut(location, "#")
			if !strings.Contains(location, "@") {
				step.Location = location
			}
		}
		steps = append(steps, step)
	}
	policy := make(http.Header)
	for _, key := range []string{
		"Origin", "Sec-Fetch-Mode", "Access-Control-Request-Method", "Access-Control-Request-Headers",
		"Cache-Control", "If-None-Match", "If-Modified-Since", "Accept", "Accept-Language", "Accept-Encoding",
		"Range", "If-Range", "If-Match", "If-Unmodified-Since", "Connection", "Keep-Alive",
	} {
		if values := resp.Request.Header.Values(key); len(values) > 0 {
			policy[key] = slices.Clone(values)
		}
	}
	steps[0].PolicyHeader = policy
	slices.Reverse(steps)
	return steps
}

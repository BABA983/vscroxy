package store

import "encoding/json/v2"

// The app's file formats. Every file the app owns is one of these; a format
// with no Steps yet is version 1. Compatibility work has started: changing a
// persisted format gives it its own Current here (N+1, as MCPConsents does),
// leaving store.Version alone, and adds one pure Step per version left behind.
// The format's existing testdata/ fixture is the old-version file: keep it (or
// move it to a versioned name) and add a new-version expectation, with a
// migration test in version_test.go; formats_test.go checks each of these.
//
// Not listed here because they are content, not app state: request scripts and
// addons under tools/, hosts text under tools/hosts, response bodies under
// mocks/, a compiled protobuf descriptor set, experiment spill bodies (raw
// request/response bytes; their directory name carries the history format
// version) and the binary key files (vault.key, certificates.key, upstream.key,
// mcp-consents.key). A format version on those would be a comment the tool
// that owns the file does not understand.
//
// Not listed because they are ephemeral state, not settings read across
// launches: control.json (a loopback port and token, published with a hard
// link, removed on exit and reclaimed when stale) and proxy-recovery.json (a
// proxy snapshot written by the recovery helper and removed after restore).
var (
	Settings = &Format{Name: "settings", Current: 3, Steps: []Step{
		// Version 1 did not remember whether the user wanted the system
		// proxy, and had no menu bar cat switch: it started off, as the zero
		// value still does, and the cat animated, as it does by default.
		func(data []byte) ([]byte, error) {
			var doc map[string]any
			if err := json.Unmarshal(data, &doc); err != nil {
				return nil, err
			}
			doc["systemProxyOn"] = false
			doc["trayAnimation"] = true
			doc["version"] = 2
			return json.Marshal(doc)
		},
		// Version 3 remembers the window's zoom. A file without it is 100%,
		// so every existing value keeps its meaning and only the version
		// changes.
		addedMembers(3),
	}}
	Rules          = &Format{Name: "rules", Member: "rules"}
	SSL            = &Format{Name: "ssl"}
	Env            = &Format{Name: "environments"}
	ProjectEnv     = &Format{Name: "project environments"}
	Views          = &Format{Name: "saved capture filters", Member: "filters"}
	APIs           = &Format{Name: "OpenAPI documents", Member: "apis"}
	Breakpoints    = &Format{Name: "breakpoint templates", Member: "templates"}
	NetworkPresets = &Format{Name: "network presets"}
	HostsProfiles  = &Format{Name: "host profiles"}
	Cookies        = &Format{Name: "cookies"}
	AndroidProxy   = &Format{Name: "Android proxy records", Member: "records"}
	Session        = &Format{Name: "session"}
	Collection     = &Format{Name: "collection", Current: 2, Steps: []Step{
		// Version 2 adds Field.ContentType; every existing member keeps its
		// meaning, so the step only moves the version.
		addedMembers(2),
	}}
	Vault              = &Format{Name: "vault"}
	CertificateSecrets = &Format{Name: "certificate passphrases"}
	UpstreamSecrets    = &Format{Name: "upstream proxy passwords"}
	OAuthTokens        = &Format{Name: "OAuth tokens"}
	Experiments        = &Format{Name: "experiment history", Current: 2, Steps: []Step{
		// Version 2 adds Field.ContentType to the draft and baseline requests
		// kept with each attempt, and to the editable drafts.
		addedMembers(2),
	}}
	ProtobufTypes = &Format{Name: "protobuf message types"}
	MCPConsents   = &Format{Name: "MCP consents", Current: 2, Steps: []Step{
		// Version 1 had no shape/full distinction; discard its approvals.
		func([]byte) ([]byte, error) {
			return []byte(`{"format":"vscroxy-mcp-consents","version":2,"approvals":{}}`), nil
		},
	}}
	Queries = &Format{Name: "saved JSON queries", Member: "queries"}
	Tabs    = &Format{Name: "open tabs"}

	Lists = &ListFormat{Name: "host and app lists"}
)

// addedMembers is a Step for a format whose new version only adds optional
// members: existing values keep their meaning, and only the version changes.
func addedMembers(version int) Step {
	return func(data []byte) ([]byte, error) {
		var doc map[string]any
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		doc["version"] = version
		return json.Marshal(doc)
	}
}

// Package request is an authored request and everything
// that turns it into traffic: {{variable}} expansion, auth and form encoding,
// pre-request and post-response scripts, declarative response checks, and
// HTTP/WebSocket sending through the capture proxy. gRPC documents share
// preparation, but their interactive transport lives in package grpcclient.
//
// It knows nothing about the window: the app stores requests, edits them
// and shows an Execution's result.
package request

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"mime/multipart"
	"net/url"
	"strings"

	"github.com/baba983/vscroxy/internal/graphql"
	"github.com/baba983/vscroxy/internal/jsonc"
)

// Request is what a user authors and saves. Names and collection paths are
// editable labels, not asset identities: ID is.
type Request struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	Collection string `json:"collection,omitempty"`
	// ReferenceNames are the former names of this request. A
	// {{response "Name" "/path"}} is written with a display name, but it
	// resolves to this request's stable ID; keeping old names lets a rename
	// leave existing references working.
	ReferenceNames []string `json:"referenceNames,omitempty"`
	// Empty Protocol is HTTP (including the existing ws/wss send). Protocol
	// documents use their interactive clients, not HTTP sends or Runner steps.
	Protocol  string          `json:"protocol,omitempty"`
	GRPC      GRPCConfig      `json:"grpc,omitzero"`
	WebSocket WebSocketConfig `json:"websocket,omitzero"`
	SocketIO  SocketIOConfig  `json:"socketio,omitzero"`
	MQTT      MQTTConfig      `json:"mqtt,omitzero"`
	MCP       MCPConfig       `json:"mcp,omitzero"`
	Method    string          `json:"method"`
	URL       string          `json:"url"`
	// PathVariables are the values of the URL's :name path segments; the
	// URL keeps the segments as written.
	PathVariables []Field `json:"pathVariables,omitempty"`
	// QueryDescriptions are the descriptions of the URL's query rows, in the
	// same order. The URL stays the source of the values, so a description is
	// kept beside it rather than duplicating every key and value.
	QueryDescriptions []string `json:"queryDescriptions,omitempty"`
	Headers           string   `json:"headers,omitempty"`
	// Body is the authored raw body. JSONC comments and trailing commas stay
	// here; Prepare strips them from Prepared.Body for a JSON media type.
	Body     string `json:"body,omitempty"`
	Auth     Auth   `json:"auth,omitzero"`
	BodyMode string `json:"bodyMode,omitempty"`
	// BodyFile is a local path for Binary bodies; only the path is saved.
	BodyFile string      `json:"bodyFile,omitempty"`
	GraphQL  GraphQLBody `json:"graphql,omitzero"`
	Form     []Field     `json:"form,omitempty"`
	// HeaderList keeps the header table's rows: order, duplicates, empty
	// values and disabled rows. Headers stays the Key: Value block the send,
	// export and script paths read, written from the enabled rows.
	HeaderList []Field `json:"headerList,omitempty"`
	// Description is Markdown, shown in the collection's documentation view.
	Description string `json:"description,omitempty"`
	// Settings are this request's transport choices; unset fields inherit.
	Settings Settings `json:"settings,omitzero"`
	// Pre runs before the send and may change it; Post sees the response.
	Pre    string `json:"pre,omitempty"`
	Post   string `json:"post,omitempty"`
	Checks Checks `json:"checks,omitzero"`
	// TokenSources invalidate their environment values before checks or any
	// inherited/authored script can fail. Extraction remains in Post.
	TokenSources []TokenSource `json:"tokenSources,omitempty"`
	// Examples are responses kept with the request, as Postman's are.
	Examples []Example `json:"examples,omitempty"`
}

// GRPCConfig keeps compiled descriptors with the document, so it is portable
// without source paths and does not depend on another tab's loaded schema.
type GRPCConfig struct {
	Method         string `json:"method,omitempty"`
	Schema         []byte `json:"schema,omitempty"`
	TimeoutSeconds int    `json:"timeoutSeconds,omitzero"`
	// Messages is a streaming call's saved request messages, in order, as
	// protojson text with {{variables}}. Empty sends Body once, which is what
	// a unary call does. The interactive client can save what it sent.
	Messages []string `json:"messages,omitempty"`
}

type TokenSource struct {
	Environment string `json:"environment"`
	Variable    string `json:"variable"`
}

// GraphQLBody keeps authored templates separate from the JSON envelope sent.
// Variables is JSON text, not a map, so placeholders and large numbers survive.
// OperationName selects one operation when the document defines several; a
// single named operation is selected automatically. Schema is SDL kept with
// the request, like a gRPC descriptor, so completion needs no network.
type GraphQLBody struct {
	Query         string `json:"query,omitempty"`
	Variables     string `json:"variables,omitempty"`
	OperationName string `json:"operationName,omitempty"`
	Schema        string `json:"schema,omitempty"`
	SchemaSource  string `json:"schemaSource,omitempty"`
	// Transport is graphql-ws or graphql-transport-ws for a subscription;
	// empty sends the document as an HTTP POST.
	Transport string `json:"transport,omitempty"`
	// WaitMS is how long a subscription collects messages, empty for 5 s.
	WaitMS int `json:"waitMs,omitzero"`
}

// Example is a response kept with a request, with the request that got it.
type Example struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Request ExampleRequest `json:"request"`
	Status  int            `json:"status"`
	// DelayMS waits before a mock server answers with this example. Zero
	// answers immediately; mock servers cap it at one minute.
	DelayMS int `json:"delayMs,omitzero"`
	// Headers is the response's Key: Value block.
	Headers string `json:"headers,omitempty"`
	Body    string `json:"body,omitempty"`
}

// ExampleRequest is the request an example came from as authored, with its
// {{variables}}, so no expanded secret is kept with it.
type ExampleRequest struct {
	Method  string `json:"method"`
	URL     string `json:"url"`
	Headers string `json:"headers,omitempty"`
	Body    string `json:"body,omitempty"`
}

// MaxExampleBody is the largest response body an example keeps; Postman's
// limit for an example is the same.
const MaxExampleBody = 5 << 20

type Auth struct {
	Type     string `json:"type,omitempty"`
	Token    string `json:"token,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Key      string `json:"key,omitempty"`
	Value    string `json:"value,omitempty"`
	Location string `json:"location,omitempty"`
	OAuth2   OAuth2 `json:"oauth2,omitzero"`
	// AWS, JWT, OAuth 1.0, Hawk, EdgeGrid, ASAP and NTLM configure the auth
	// types of those names; Digest uses Username and Password.
	AWS      AWSAuth      `json:"aws,omitzero"`
	ASAP     ASAPAuth     `json:"asap,omitzero"`
	JWT      JWTAuth      `json:"jwt,omitzero"`
	OAuth1   OAuth1Auth   `json:"oauth1,omitzero"`
	Hawk     HawkAuth     `json:"hawk,omitzero"`
	EdgeGrid EdgeGridAuth `json:"edgegrid,omitzero"`
	NTLM     NTLMAuth     `json:"ntlm,omitzero"`
}

type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Description documents the row in the table; it is never sent.
	Description string `json:"description,omitempty"`
	// ContentType is a multipart part's own media type. Empty means Auto:
	// a file part's type comes from its extension or bytes, and a text part
	// has no Content-Type header, as a browser writes it.
	ContentType string `json:"contentType,omitempty"`
	File        bool   `json:"file,omitzero"`
	Disabled    bool   `json:"disabled,omitzero"`
	// Revealed is the table's own state, never saved: a masked credential shows
	// in plain text only when the reader asks for this row.
	Revealed bool `json:"-"`
}

// splitPath cuts raw into what comes before its path, the path's segments and
// what follows it (query and fragment). Segments are nil for a URL with no path.
func splitPath(raw string) (head string, segments []string, tail string) {
	start := 0
	if scheme, _, ok := strings.Cut(raw, "://"); ok && !strings.ContainsAny(scheme, "/?#") {
		start = len(scheme) + len("://")
	}
	slash := strings.IndexByte(raw[start:], '/')
	if slash < 0 {
		return raw, nil, ""
	}
	begin, end := start+slash, len(raw)
	if i := strings.IndexAny(raw[begin:], "?#"); i >= 0 {
		end = begin + i
	}
	return raw[:begin], strings.Split(raw[begin:end], "/"), raw[end:]
}

// PathNames lists the :name path segments of raw, in order.
func PathNames(raw string) []string {
	_, segments, _ := splitPath(raw)
	var names []string
	for _, seg := range segments {
		if name, ok := strings.CutPrefix(seg, ":"); ok && name != "" {
			names = append(names, name)
		}
	}
	return names
}

// FillPath replaces each :name path segment of raw with the value of the first
// enabled row called name. A blank value becomes {{name}}, a variable the send
// resolves like any other, and a segment with no row stays as written. The
// values are not expanded here: the caller expands the whole URL once.
func FillPath(raw string, rows []Field) string {
	head, segments, tail := splitPath(raw)
	if segments == nil {
		return raw
	}
	values := map[string]string{}
	for _, r := range rows {
		if _, ok := values[r.Name]; !ok && !r.Disabled {
			values[r.Name] = r.Value
		}
	}
	for i, seg := range segments {
		if name, ok := strings.CutPrefix(seg, ":"); ok {
			if value, ok := values[name]; ok && name != "" {
				segments[i] = cmp.Or(value, "{{"+name+"}}")
			}
		}
	}
	return head + strings.Join(segments, "/") + tail
}

// Prepare is the encoder shared by cURL export, the Code panel and the
// WebSocket/SSE workbenches. It never reads a streamed body, so it stays safe
// on the window's thread; an auth type that must hash the body refuses it.
// Send and Runner run pre-scripts on templates first, then encode with final
// vars through prepareForSend, which may read the files.
func (r Request) Prepare(vars map[string]string) (*Prepared, error) {
	return r.prepare(context.Background(), vars, false)
}

// prepareForSend encodes a request that is about to be sent. Signing a
// streamed body may read its files here, so every caller is a worker
// goroutine or a headless process, never the window's thread.
func (r Request) prepareForSend(ctx context.Context, vars map[string]string) (*Prepared, error) {
	return r.prepare(ctx, vars, true)
}

func (r Request) prepare(ctx context.Context, vars map[string]string, hashStream bool) (*Prepared, error) {
	if r.Protocol != "" {
		return nil, fmt.Errorf("%s documents require their protocol client, not an HTTP send or code export", r.Protocol)
	}
	req := &Prepared{
		Method:   strings.ToUpper(strings.TrimSpace(cmp.Or(ExpandVars(r.Method, vars), "GET"))),
		URL:      strings.TrimSpace(ExpandVars(FillPath(r.URL, r.PathVariables), vars)),
		Body:     ExpandVars(r.Body, vars),
		BodyMode: r.BodyMode,
		Header:   ParseHeaderBlock(ExpandVars(r.Headers, vars)),
	}
	if req.URL == "" {
		return nil, fmt.Errorf("the URL is empty")
	}
	switch r.Auth.Type {
	case "", "None", AuthInherit: // Execute resolves Inherit; without a Context there is no parent.
	case "Bearer":
		req.Set("Authorization", "Bearer "+ExpandVars(r.Auth.Token, vars))
	case "Basic":
		value := ExpandVars(r.Auth.Username, vars) + ":" + ExpandVars(r.Auth.Password, vars)
		req.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(value)))
	case AuthOAuth2:
		// Execute puts the access token in Token; cURL export, the kept one.
		if r.Auth.Token == "" {
			return nil, ErrSignInNeeded
		}
		req.Set("Authorization", cmp.Or(strings.TrimSpace(ExpandVars(r.Auth.OAuth2.HeaderPrefix, vars)), "Bearer")+" "+r.Auth.Token)
	case "API key":
		key, value := ExpandVars(r.Auth.Key, vars), ExpandVars(r.Auth.Value, vars)
		if key == "" {
			return nil, fmt.Errorf("API key name is empty")
		}
		if r.Auth.Location == "Query" {
			u, err := url.Parse(req.URL)
			if err != nil {
				return nil, err
			}
			q, err := url.ParseQuery(u.RawQuery)
			if err != nil {
				return nil, err
			}
			q.Set(key, value)
			u.RawQuery = q.Encode()
			req.URL = u.String()
		} else {
			req.Set(key, value)
		}
	case AuthDigest, AuthNTLM: // Execute answers the server's challenge; there is none yet.
	case AuthAWS, AuthOAuth1, AuthHawk, AuthEdgeGrid, AuthASAP: // Signed below, after the body.
	case AuthJWT:
		if err := r.Auth.JWT.expand(vars).apply(req); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported auth type %q", r.Auth.Type)
	}
	switch r.BodyMode {
	case "None":
		// None keeps the authored body in the document but sends nothing.
		req.Body = ""
	case "", "Raw":
		// The document keeps the authored JSONC. Only the bytes sent to the
		// server drop comments and trailing commas; invalid JSONC is left
		// byte-for-byte as authored.
		if IsJSONBody(req.Header.Get("Content-Type")) {
			req.Body = jsonc.StripComments(req.Body)
		}
	case "GraphQL":
		query := ExpandVars(r.GraphQL.Query, vars)
		if strings.TrimSpace(query) == "" {
			return nil, fmt.Errorf("enter a GraphQL query")
		}
		operationName, err := graphql.SelectOperation(query, r.GraphQL.OperationName)
		if err != nil {
			return nil, err
		}
		variables := strings.TrimSpace(ExpandVars(r.GraphQL.Variables, vars))
		if variables == "" {
			variables = "{}"
		}
		value := jsontext.Value(variables)
		if value.Kind() != '{' || !value.IsValid() {
			return nil, fmt.Errorf("GraphQL variables must be a JSON object after variable expansion")
		}
		data, err := json.Marshal(struct {
			Query         string         `json:"query"`
			OperationName string         `json:"operationName,omitempty"`
			Variables     jsontext.Value `json:"variables"`
		}{query, operationName, value})
		if err != nil {
			return nil, fmt.Errorf("encode GraphQL body: %w", err)
		}
		req.Body = string(data)
		req.Remove("Content-Length")
	case "Binary":
		path := ExpandVars(r.BodyFile, vars)
		if path == "" {
			return nil, fmt.Errorf("choose a binary body file")
		}
		path, err := localRequestPath(path, "binary body file")
		if err != nil {
			return nil, err
		}
		size, err := bodyFileSize(path)
		if err != nil {
			return nil, err
		}
		req.Body, req.BodyFile, req.Stream = "", path, newBinaryStream(path, size)
		req.Remove("Content-Length")
	case "URL encoded":
		values := url.Values{}
		for _, field := range r.Form {
			if field.Disabled || field.Name == "" && field.Value == "" {
				continue
			}
			name, value := ExpandVars(field.Name, vars), ExpandVars(field.Value, vars)
			if field.File {
				return nil, fmt.Errorf("URL encoded bodies cannot contain files")
			}
			values.Add(name, value)
		}
		req.Body = values.Encode()
		if len(req.Body) > 16<<20 {
			return nil, fmt.Errorf("form body exceeds 16 MiB")
		}
		req.Remove("Content-Length")
	case "Multipart":
		fields, parts, err := multipartFields(r.Form, vars)
		if err != nil {
			return nil, err
		}
		req.Form = fields
		if len(parts) > 0 && (hasFilePart(parts) || hasPartContentType(parts)) {
			stream := newMultipartStream(parts)
			if stream.Len() > MaxBodyBytes {
				return nil, &BodyFileError{Kind: BodyTooLarge, Size: stream.Len()}
			}
			req.Stream = stream
			req.Body = ""
			req.boundary = stream.boundary
			req.Remove("Content-Length")
			break
		}
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for _, part := range parts {
			if err := writer.WriteField(part.name, string(part.text)); err != nil {
				return nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		req.Body = body.String()
		if len(req.Body) > 16<<20 {
			return nil, fmt.Errorf("form body exceeds 16 MiB")
		}
		req.boundary = writer.Boundary()
		req.Remove("Content-Length")
	default:
		return nil, fmt.Errorf("unsupported body type %q", r.BodyMode)
	}
	// A streamed body's files are read only for a send. Code generation has no
	// worker to read them on, and the signature it would print is only valid
	// for the bytes on disk at that moment, so it says so instead.
	if req.Stream != nil && !hashStream {
		switch r.Auth.Type {
		case AuthAWS:
			return nil, errors.New("AWS Signature needs the streamed body's hash; send the request instead of generating code for it")
		case AuthEdgeGrid:
			if req.Method == "POST" {
				return nil, errors.New("Akamai EdgeGrid needs the streamed POST body's hash; send the request instead of generating code for it")
			}
		case AuthHawk:
			if r.Auth.Hawk.IncludePayloadHash {
				return nil, errors.New("Hawk's payload hash needs the streamed body; send the request instead of generating code for it")
			}
		case AuthOAuth1:
			if r.Auth.OAuth1.IncludeBodyHash {
				return nil, errors.New("OAuth 1.0's body hash needs the streamed body; send the request instead of generating code for it")
			}
		}
	}
	// The body type adds Content-Type when the request has none, and a form
	// adds its boundary to the one it has. Auth signing runs after this so it
	// sees the header the request will carry.
	bodySize := len(req.Body)
	if req.Stream != nil {
		bodySize = int(req.Stream.Len())
	}
	for _, header := range GeneratedHeaders(req.Method, req.URL, req.Header, r.BodyMode, bodySize) {
		if header.Name == "Content-Type" {
			req.Header.Set(header.Name, header.Value)
		}
	}
	if contentType, fits := formContentType(r.BodyMode, req.Header.Get("Content-Type"), req.boundary); fits {
		req.Header.Set("Content-Type", contentType)
	}
	switch r.Auth.Type {
	case AuthAWS:
		if err := r.Auth.AWS.expand(vars).sign(ctx, req, now()); err != nil {
			return nil, err
		}
	case AuthOAuth1:
		if err := r.Auth.OAuth1.expand(vars).defaults().sign(ctx, req, now()); err != nil {
			return nil, err
		}
	case AuthHawk:
		if err := r.Auth.Hawk.expand(vars).sign(ctx, req); err != nil {
			return nil, err
		}
	case AuthEdgeGrid:
		if err := r.Auth.EdgeGrid.expand(vars).sign(ctx, req); err != nil {
			return nil, err
		}
	case AuthASAP:
		if err := r.Auth.ASAP.expand(vars).apply(req, now()); err != nil {
			return nil, err
		}
	}
	return req, nil
}

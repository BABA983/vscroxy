package app

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/version"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
)

// harFile is the HAR 1.2 document the Export HAR command writes.
type harFile struct {
	Log harLog `json:"log"`
}

type harLog struct {
	Version string     `json:"version"`
	Creator harCreator `json:"creator"`
	Entries []harEntry `json:"entries"`
}

type harCreator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type harEntry struct {
	StartedDateTime string      `json:"startedDateTime"`
	Time            float64     `json:"time"`
	Request         harRequest  `json:"request"`
	Response        harResponse `json:"response"`
	Cache           struct{}    `json:"cache"`
	Timings         harTimings  `json:"timings"`
	// HAR's sequential fields cannot represent overlapping dial attempts or
	// duplex traffic. Retain the exact observed timeline as a private extension.
	Timing *capture.Timing `json:"_captureTiming,omitzero"`
}

type harRequest struct {
	Method      string         `json:"method"`
	URL         string         `json:"url"`
	HTTPVersion string         `json:"httpVersion"`
	Cookies     []struct{}     `json:"cookies"`
	Headers     []harNameValue `json:"headers"`
	QueryString []harNameValue `json:"queryString"`
	PostData    *harPostData   `json:"postData,omitempty"`
	HeadersSize int            `json:"headersSize"`
	BodySize    int            `json:"bodySize"`
}

type harResponse struct {
	Error       string         `json:"_error,omitempty"`
	Status      int            `json:"status"`
	StatusText  string         `json:"statusText"`
	HTTPVersion string         `json:"httpVersion"`
	Cookies     []struct{}     `json:"cookies"`
	Headers     []harNameValue `json:"headers"`
	Content     harContent     `json:"content"`
	RedirectURL string         `json:"redirectURL"`
	HeadersSize int            `json:"headersSize"`
	BodySize    int            `json:"bodySize"`
}

type harContent struct {
	Size     int    `json:"size"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	// Encoding is "base64" when Text is not plain text, as other tools write
	// binary bodies.
	Encoding string `json:"encoding,omitempty"`
	// Comment says what keeps Text from being the decoded body, such as a
	// Content-Encoding the capture does not undo.
	Comment string `json:"comment,omitempty"`
}

type harPostData struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
	Comment  string `json:"comment,omitempty"`
	// Encoding is "base64" when Text is not plain text, as some tools write
	// binary request bodies.
	Encoding string `json:"encoding,omitempty"`
}

type harNameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type harTimings struct {
	Send    float64 `json:"send"`
	Wait    float64 `json:"wait"`
	Receive float64 `json:"receive"`
}

// harFromFlows builds a HAR document from the HTTP flows. WebSocket and SSE
// flows are left out: HAR has no place for their messages.
func harFromFlows(flows []flow) harFile {
	har, _ := harFromFlowsContext(context.Background(), flows)
	return har
}

func harFromFlowsContext(ctx context.Context, flows []flow) (harFile, error) {
	entries := make([]harEntry, 0, len(flows))
	err := walkHAREntries(ctx, flows, func(_ int, entry harEntry) error {
		entries = append(entries, entry)
		return nil
	})
	if err != nil {
		return harFile{}, err
	}
	return harFile{Log: harLog{
		Version: "1.2",
		Creator: harCreator{Name: brand.Name, Version: version.Number},
		Entries: entries,
	}}, nil
}

func walkHAREntries(ctx context.Context, flows []flow, visit func(int, harEntry) error) error {
	for i, f := range flows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.kind != "" {
			continue
		}
		started := f.at
		if started.IsZero() {
			started = time.Now()
		}
		started = started.Add(-time.Duration(f.millis) * time.Millisecond)
		reqHeaders := headerPairs(f.reqHeaders, f.reqHeader)
		respHeaders := headerPairs(f.resHeaders, f.respHeader)
		reqText, reqNotice := f.bodyPreview(false)
		respText, respNotice := f.bodyPreview(true)
		if err := ctx.Err(); err != nil {
			return err
		}
		reqSize, respSize := f.reqSize, f.resSize
		if reqSize == 0 {
			reqSize = len(reqText)
		}
		if respSize == 0 {
			respSize = len(respText)
		}
		entry := harEntry{
			StartedDateTime: started.Format(time.RFC3339Nano),
			Time:            float64(f.millis),
			Request: harRequest{
				Method:      f.method,
				URL:         f.url,
				HTTPVersion: harHTTPVersion(f.conn.proto, f.resProto),
				Headers:     reqHeaders,
				QueryString: queryPairs(f.url),
				HeadersSize: -1,
				BodySize:    reqSize,
			},
			Response: harResponse{
				Error:       f.resError,
				Status:      f.status,
				StatusText:  http.StatusText(f.status),
				HTTPVersion: harHTTPVersion(f.resProto, f.conn.proto),
				Headers:     respHeaders,
				Content: harResponseContent(f, respText, respSize,
					headerValue(respHeaders, "Content-Type"), headerValue(respHeaders, "Content-Encoding")),
				HeadersSize: -1,
				BodySize:    respSize,
			},
			Timings: harTimings{Wait: float64(f.millis)},
			Timing:  f.timing,
		}
		if f.wait > 0 || f.download > 0 {
			entry.Timings.Wait, entry.Timings.Receive = float64(f.wait), float64(f.download)
		}
		content := &entry.Response.Content
		content.Comment = strings.TrimSpace(content.Comment + " " + strings.TrimSpace(respNotice))
		if reqText != "" || reqNotice != "" {
			entry.Request.PostData = &harPostData{
				MimeType: headerValue(reqHeaders, "Content-Type"),
				Text:     reqText,
				Comment:  strings.TrimSpace(reqNotice),
			}
			if !utf8.ValidString(reqText) {
				entry.Request.PostData.Text = base64.StdEncoding.EncodeToString([]byte(reqText))
				entry.Request.PostData.Encoding = "base64"
			}
		}
		if err := visit(i, entry); err != nil {
			return err
		}
	}
	return nil
}

// harHTTPVersion names a captured protocol the way Chrome's HAR export does:
// "HTTP/2.0", not "h2" or a bare minor version. A flow records the client and
// server legs separately, so each side falls back to the other before an
// unknown protocol becomes the HAR default.
func harHTTPVersion(proto, fallback string) string {
	switch version := strings.TrimSpace(cmp.Or(proto, fallback)); strings.ToLower(version) {
	case "":
		return "HTTP/1.1"
	case "http/2", "h2", "h2c":
		return "HTTP/2.0"
	case "http/3", "h3":
		return "HTTP/3.0"
	default:
		return version
	}
}

// harResponseContent gives HAR the decoded body, or the wire bytes when the
// capture could not undo the Content-Encoding. Base64 is the only encoding HAR
// allows for the text field, and the comment says why the bytes are not the
// decoded representation.
func harResponseContent(f flow, body string, size int, mimeType, encoding string) harContent {
	content := harContent{Size: size, MimeType: mimeType, Text: body}
	if f.resBinary && encoding != "" {
		content.Text = base64.StdEncoding.EncodeToString([]byte(body))
		content.Encoding = "base64"
		content.Comment = "Encoded with " + encoding + "; shown as received."
	} else if !utf8.ValidString(body) {
		content.Text = base64.StdEncoding.EncodeToString([]byte(body))
		content.Encoding = "base64"
	}
	return content
}

// readHAR reads a HAR 1.2 file, so a capture another tool wrote can be
// inspected here: the URL, the headers, both bodies and the time each took.
func readHAR(path string) ([]flow, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc harFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Log.Entries) == 0 {
		return nil, errors.New(locales.ProblemSessionEmpty(path))
	}
	flows := make([]flow, 0, len(doc.Log.Entries))
	for _, entry := range doc.Log.Entries {
		if f, ok := harFlow(entry); ok {
			flows = append(flows, f)
		}
	}
	if len(flows) == 0 {
		return nil, errors.New(locales.ProblemSessionNoURL(path))
	}
	return flows, nil
}

// harFlow is a HAR entry as a flow. It reports false when the entry's URL
// has no host; the flow then holds only the method and the URL.
func harFlow(entry harEntry) (flow, bool) {
	method := strings.ToUpper(cmp.Or(entry.Request.Method, "GET"))
	u, err := url.Parse(entry.Request.URL)
	if err != nil || u.Host == "" {
		return flow{method: method, url: entry.Request.URL}, false
	}
	started, err := time.Parse(time.RFC3339Nano, entry.StartedDateTime)
	if err != nil {
		started = time.Time{}
	}
	reqHeader := harHeaders(entry.Request.Headers)
	respHeader := harHeaders(entry.Response.Headers)
	reqBody := ""
	if data := entry.Request.PostData; data != nil {
		reqBody = harBody(harContent{Text: data.Text, Encoding: data.Encoding})
	}
	resBody := harBody(entry.Response.Content)
	size := entry.Response.Content.Size
	if size == 0 {
		size = len(resBody)
	}
	f := flow{
		method:     method,
		scheme:     u.Scheme,
		host:       u.Host,
		path:       u.RequestURI(),
		url:        entry.Request.URL,
		status:     entry.Response.Status,
		bytes:      size,
		millis:     int(entry.Time),
		reqHeaders: request.HeaderBlock(reqHeader),
		resHeaders: request.HeaderBlock(respHeader),
		reqBody:    reqBody,
		resBody:    resBody,
		resError:   entry.Response.Error,
		reqSize:    len(reqBody),
		resSize:    len(resBody),
		reqHeader:  reqHeader,
		respHeader: respHeader,
		at:         started,
	}
	f.wait = int(entry.Timings.Wait)
	f.download = int(entry.Timings.Receive)
	f.timing = entry.Timing
	return f, true
}

// harHeaders turns a HAR header list into the header map the app uses.
func harHeaders(pairs []harNameValue) http.Header {
	h := http.Header{}
	for _, pair := range pairs {
		if name := strings.TrimSpace(pair.Name); name != "" {
			h.Add(name, pair.Value)
		}
	}
	return h
}

// harBody is a response body, decoded when the file carries it as base64.
func harBody(content harContent) string {
	if !strings.EqualFold(content.Encoding, "base64") {
		return content.Text
	}
	decoded, err := base64.StdEncoding.DecodeString(content.Text)
	if err != nil {
		return content.Text
	}
	return string(decoded)
}

func writeHAR(path string, flows []flow) error {
	data, err := json.Marshal(harFromFlows(flows))
	if err != nil {
		return err
	}
	return store.WriteFile(path, append(data, '\n'))
}

// headerPairs prefers the structured headers, and parses the formatted block
// for flows that only have that.
func headerPairs(formatted string, structured http.Header) []harNameValue {
	if len(structured) > 0 {
		pairs := make([]harNameValue, 0, len(structured))
		for _, key := range slices.Sorted(maps.Keys(structured)) {
			for _, value := range structured[key] {
				pairs = append(pairs, harNameValue{Name: key, Value: value})
			}
		}
		return pairs
	}
	var pairs []harNameValue
	for i, line := range strings.Split(formatted, "\n") {
		if i == 0 || line == "" {
			continue
		}
		name, value, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		pairs = append(pairs, harNameValue{Name: name, Value: value})
	}
	return pairs
}

func headerValue(pairs []harNameValue, name string) string {
	for _, pair := range pairs {
		if strings.EqualFold(pair.Name, name) {
			return pair.Value
		}
	}
	return ""
}

func queryPairs(raw string) []harNameValue {
	u, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	var pairs []harNameValue
	for _, key := range slices.Sorted(maps.Keys(u.Query())) {
		for _, value := range u.Query()[key] {
			pairs = append(pairs, harNameValue{Name: key, Value: value})
		}
	}
	return pairs
}

// sessionFile is the saved session: the flows and their WebSocket or SSE
// messages, enough to reopen the table later. A message keeps the whole of
// what the capture retained, spilled or not, so a reopened session shows the
// same payload the live one did.
type sessionFile struct {
	Version      int                        `json:"version"`
	SavedRequest bool                       `json:"savedRequest,omitzero"`
	Title        string                     `json:"title,omitempty"`
	Notes        string                     `json:"notes,omitempty"`
	Created      time.Time                  `json:"created,omitzero"`
	Flows        []sessionFlow              `json:"flows"`
	Frames       map[int][]sessionFrameData `json:"frames,omitempty"`
}

type sessionFlow struct {
	ID              int               `json:"id"`
	Process         string            `json:"process,omitempty"`
	Pinned          bool              `json:"pinned,omitzero"`
	DebugKey        string            `json:"debugKey,omitempty"`
	DebugRun        string            `json:"debugRun,omitempty"`
	ReplayOf        int               `json:"replayOf,omitzero"`
	Actions         []string          `json:"actions,omitempty"`
	Method          string            `json:"method"`
	Scheme          string            `json:"scheme"`
	Host            string            `json:"host"`
	Path            string            `json:"path"`
	URL             string            `json:"url"`
	Status          int               `json:"status"`
	Bytes           int               `json:"bytes"`
	Millis          int               `json:"millis"`
	Timing          *capture.Timing   `json:"timing,omitzero"`
	Wait            int               `json:"wait,omitzero"`
	Download        int               `json:"download,omitzero"`
	ReqHeaders      string            `json:"reqHeaders"`
	ResHeaders      string            `json:"resHeaders"`
	ReqBody         string            `json:"reqBody"`
	ResBody         string            `json:"resBody"`
	ReqBytes        []byte            `json:"reqBytes,omitempty"`
	ResBytes        []byte            `json:"resBytes,omitempty"`
	ReqSize         int               `json:"reqSize,omitzero"`
	ResSize         int               `json:"resSize,omitzero"`
	ReqError        string            `json:"reqError,omitempty"`
	ResError        string            `json:"resError,omitempty"`
	ReqHeader       http.Header       `json:"reqHeader,omitempty"`
	RespHeader      http.Header       `json:"respHeader,omitempty"`
	ReqTrailer      http.Header       `json:"reqTrailer,omitempty"`
	ResTrailer      http.Header       `json:"resTrailer,omitempty"`
	ReqProto        string            `json:"reqProto,omitempty"`
	ResProto        string            `json:"resProto,omitempty"`
	ConnectionLog   string            `json:"connectionLog,omitempty"`
	ConnectionError string            `json:"connectionError,omitempty"`
	ConnectionStage string            `json:"connectionStage,omitempty"`
	Remote          string            `json:"remote,omitempty"`
	HostsMapped     string            `json:"hostsMapped,omitempty"`
	HostProfile     string            `json:"hostProfile,omitempty"`
	At              time.Time         `json:"at"`
	Kind            string            `json:"kind,omitempty"`
	StreamEnd       capture.StreamEnd `json:"streamEnd,omitzero"`

	Security *capture.TLSEvidence `json:"security,omitempty"`
	Hello    *capture.Hello       `json:"hello,omitempty"`

	// Color, Note and Strike are what a person marked the flow with.
	Color  string `json:"color,omitempty"`
	Note   string `json:"note,omitempty"`
	Strike bool   `json:"strike,omitempty"`
}

// sessionFrameData is one message of a saved session: the whole of what the
// capture retained of it, and what says what it is and where it came in the
// stream.
type sessionFrameData struct {
	Seq       int       `json:"seq,omitzero"`
	Direction string    `json:"direction"`
	Kind      string    `json:"kind"`
	Data      string    `json:"data"`
	Payload   []byte    `json:"payload,omitempty"`
	Size      int       `json:"size,omitzero"`
	At        time.Time `json:"at,omitzero"`
	EventID   string    `json:"eventId,omitempty"`
	EventName string    `json:"eventName,omitempty"`
}

func sessionFrom(flows []flow, frames map[int][]frame) sessionFile {
	file, _ := sessionFromContext(context.Background(), flows, frames)
	return file
}

func sessionFromContext(ctx context.Context, flows []flow, frames map[int][]frame) (sessionFile, error) {
	s := sessionFile{Version: 1, Flows: make([]sessionFlow, 0, len(flows))}
	written := make(map[int]struct{}, len(flows))
	for _, f := range flows {
		if err := ctx.Err(); err != nil {
			return sessionFile{}, err
		}
		// Save payloads, not the UI's bounded preview or its display notices.
		for _, side := range []struct {
			body    *string
			file    string
			problem *string
		}{{&f.reqBody, f.reqFile, &f.reqError}, {&f.resBody, f.resFile, &f.resError}} {
			if side.file == "" {
				continue
			}
			data, err := os.ReadFile(side.file)
			if err != nil {
				*side.problem = locales.ProblemReadSpilledBody(err.Error())
				continue
			}
			if err := ctx.Err(); err != nil {
				return sessionFile{}, err
			}
			*side.body = string(data)
		}
		saved := sessionFlow{
			ID: f.id, Method: f.method, Scheme: f.scheme, Host: f.host, Path: f.path, URL: f.url,
			Process:  f.process,
			Pinned:   f.pinned,
			DebugKey: f.debugKey, DebugRun: f.debugRun,
			ReplayOf: f.replayOf,
			Actions:  slices.Clone(f.actions),
			Status:   f.status, Bytes: f.bytes, Millis: f.millis,
			Timing: f.timing, Wait: f.wait, Download: f.download,
			ReqHeaders: f.reqHeaders, ResHeaders: f.resHeaders,
			ReqBody: f.reqBody, ResBody: f.resBody,
			ReqSize: f.reqSize, ResSize: f.resSize,
			ReqError: f.reqError, ResError: f.resError,
			ReqHeader: f.reqHeader.Clone(), RespHeader: f.respHeader.Clone(),
			ReqTrailer: f.reqTrailer.Clone(), ResTrailer: f.resTrailer.Clone(),
			ReqProto: f.conn.proto, ResProto: f.resProto,
			ConnectionLog: f.conn.log, ConnectionError: f.conn.error, ConnectionStage: f.conn.errorStage,
			Security: f.conn.security, Hello: f.conn.hello(),
			Remote: f.conn.remote, HostsMapped: f.dns, HostProfile: f.hostProfile,
			At: f.at, Kind: f.kind, Color: f.color, Note: f.note, Strike: f.strike,
			StreamEnd: f.streamEnd,
		}
		// JSON strings require UTF-8; byte fields use JSON's base64 encoding.
		if !utf8.ValidString(saved.ReqBody) {
			saved.ReqBytes, saved.ReqBody = []byte(saved.ReqBody), ""
		}
		if !utf8.ValidString(saved.ResBody) {
			saved.ResBytes, saved.ResBody = []byte(saved.ResBody), ""
		}
		s.Flows = append(s.Flows, saved)
		written[f.id] = struct{}{}
	}
	if len(frames) > 0 {
		s.Frames = make(map[int][]sessionFrameData, len(frames))
		for id, list := range frames {
			if _, ok := written[id]; !ok {
				// A cleared capture can leave messages behind for Undo while
				// their exchanges are gone. The reader refuses messages without
				// an exchange, so only save messages next to a saved flow.
				continue
			}
			for _, fr := range list {
				if err := ctx.Err(); err != nil {
					return sessionFile{}, err
				}
				// The spill file holds what the message kept: read it now, so
				// the session carries the payload rather than a path to a
				// directory the capture removes when it closes.
				data := fr.payload()
				saved := sessionFrameData{
					Seq:       fr.seq,
					Direction: fr.direction,
					Kind:      fr.kind,
					Data:      data,
					Size:      max(fr.size, len(data)),
					At:        fr.at,
					EventID:   fr.eventID,
					EventName: fr.eventName,
				}
				if !utf8.ValidString(data) {
					saved.Payload, saved.Data = []byte(data), ""
				}
				s.Frames[id] = append(s.Frames[id], saved)
			}
		}
	}
	return s, nil
}

const maxSessionBytes = 48 << 20

func writeSession(path string, flows []flow, frames map[int][]frame) error {
	file, err := sessionForSave(context.Background(), flows, frames, false)
	if err != nil {
		return err
	}
	return writeSessionFile(path, file)
}

func writeSessionFile(path string, file sessionFile) error {
	// A valid version marker alone doesn't mean we can read the old capture.
	if _, err := readSessionFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := json.Marshal(file)
	if err != nil {
		return err
	}
	if len(data)+1 > maxSessionBytes {
		return errors.New(locales.SessionSaveTooLarge())
	}
	// No backup copy: a session can be tens of MiB and its annotations change
	// often. The versioned write still refuses to overwrite a newer file.
	return store.WriteFileVersioned(path, store.Session, append(data, '\n'), "")
}

// readSessionFile reads and checks a session file through the store, so a file
// from a newer vscroxy is refused with store.ErrNewer and left untouched.
// Files are bounded: a session is opened whole.
func readSessionFile(path string) (sessionFile, error) {
	var s sessionFile
	info, err := os.Stat(path)
	if err != nil {
		return s, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSessionBytes {
		return s, errors.New(locales.ProblemSessionFile())
	}
	data, err := store.ReadFile(path, store.Session)
	if err != nil {
		return s, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	type Session sessionFile
	var doc struct {
		*Session
		Format  string     `json:"format"`
		Results []struct{} `json:"results"`
	}
	doc.Session = (*Session)(&s)
	if err := json.Unmarshal(data, &doc); err != nil {
		return s, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	switch {
	case doc.Format == brand.ReproFormat:
		return s, errors.New(locales.NotSessionRepro())
	case doc.Results != nil:
		return s, errors.New(locales.NotSessionReport())
	case doc.Format != "" || s.Flows == nil:
		return s, errors.New(locales.NotSession())
	}
	// Older builds restarted the counter at one after a restore. Keep the
	// first occurrence for references (including frames), and give later
	// rows fresh IDs above all originals. Their inline annotations stay put.
	high := 0
	for _, f := range s.Flows {
		high = max(high, f.ID, f.ReplayOf)
	}
	ids := make(map[int]bool, len(s.Flows))
	for i := range s.Flows {
		f := &s.Flows[i]
		if f.ID <= 0 && f.Method == "" && f.URL == "" && f.Host == "" {
			return s, errors.New(locales.NotSession())
		}
		if ids[f.ID] {
			if high == math.MaxInt {
				return s, errors.New(locales.ProblemSessionDuplicate())
			}
			high++
			f.ID = high
			continue // a newly assigned ID cannot own an old frame list
		}
		ids[f.ID] = true
	}
	for id := range s.Frames {
		if !ids[id] {
			return s, errors.New(locales.ProblemSessionOrphan())
		}
	}
	return s, nil
}

// readSession parses a session file into the flows and frames the table shows.
func readSession(path string) ([]flow, map[int][]frame, error) {
	s, err := readSessionFile(path)
	if err != nil {
		return nil, nil, err
	}
	flows, frames := s.tables()
	return flows, frames, nil
}

// tables turns a checked session file into the flows and frames the table
// shows. Restoring the last session uses the same conversion as opening a
// session by hand, so the two paths cannot disagree about what a file means.
func (s sessionFile) tables() ([]flow, map[int][]frame) {
	flows := make([]flow, 0, len(s.Flows))
	for _, f := range s.Flows {
		flows = append(flows, f.flow())
	}
	frames := make(map[int][]frame, len(s.Frames))
	for id, list := range s.Frames {
		for _, fr := range list {
			if len(fr.Payload) > 0 {
				fr.Data = string(fr.Payload)
			}
			frames[id] = append(frames[id], frame{
				seq:       fr.Seq,
				direction: fr.Direction,
				kind:      fr.Kind,
				data:      fr.Data,
				size:      max(fr.Size, len(fr.Data)),
				kept:      len(fr.Data),
				at:        fr.At,
				eventID:   fr.EventID,
				eventName: fr.EventName,
			})
		}
	}
	return flows, frames
}

// snapshot copies the table's state for a goroutine that writes it out.
func (a *app) snapshot() ([]flow, map[int][]frame) {
	flows := slices.Clone(a.flows)
	for i := range flows {
		flows[i].streamEnd = a.streamEnd(flows[i])
	}
	frames := make(map[int][]frame, len(a.frames))
	for id, list := range a.frames {
		frames[id] = slices.Clone(list)
	}
	return flows, frames
}

type harScope int

const (
	harAll harScope = iota
	harFiltered
	harChosen
)

// Each HTTP exchange is frozen once. All three ranges share its bytes, so
// previewing a small selection need not decode the entire capture.
type harRange struct {
	entries [][]byte
	outside int
	size    int
}

func (r *harRange) add(entry []byte, visible bool) {
	if len(r.entries) > 0 {
		r.size++
	} // comma between entries
	r.entries = append(r.entries, entry)
	r.size += len(entry)
	if !visible {
		r.outside++
	}
}

func (a *app) exportHAR() *progressRun {
	return a.reviewHAR(harAll)
}

func (a *app) reviewHAR(scope harScope) *progressRun {
	flows := slices.Clone(a.flows)
	visible := make([]bool, len(flows))
	for _, i := range a.visible {
		if i >= 0 && i < len(flows) {
			visible[i] = true
		}
	}
	chosen := a.chosen.Keys()
	var ranges [3]harRange
	return a.withProgress(progressOptions{
		title:       locales.ExportHar2(),
		location:    progressNotification,
		cancellable: true,
		finish: func() (string, error) {
			a.exportUI = exportReview{open: true, title: locales.ExportHar2(), file: brand.Name + ".har",
				options: safeExportOptions(), har: &ranges, scope: scope}
			return locales.ExportHar2(), nil
		},
	}, func(ctx context.Context, report func(progressReport)) (string, error) {
		report(progressReport{message: locales.ExportHar2(), percentage: 10})
		header, err := json.Marshal(harFromFlows(nil))
		if err != nil {
			return "", err
		}
		for i := range ranges {
			ranges[i].size = len(header)
		}
		selected := make(map[int]bool, len(chosen))
		for _, id := range chosen {
			selected[id] = true
		}
		return "", walkHAREntries(ctx, flows, func(i int, exchange harEntry) error {
			entry, err := json.Marshal(exchange)
			if err != nil {
				return err
			}
			ranges[harAll].add(entry, visible[i])
			if visible[i] {
				ranges[harFiltered].add(entry, true)
			}
			if selected[flows[i].id] {
				ranges[harChosen].add(entry, visible[i])
			}
			if (i+1)%1000 == 0 {
				report(progressReport{message: locales.ExportHar2(), percentage: 10 + 90*(i+1)/len(flows)})
			}
			return nil
		})
	})
}

// importHAR adds the flows of a HAR file another tool wrote to the table, so a
// capture someone sent can be read the way a live one is.
func (a *app) importHAR() {
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   locales.ImportHar2(),
			Filters: []mygo.FileFilter{{Name: "HAR", Extensions: []string{"har", "json"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.importHARPath(paths[0])
	})
}

// importHARPath reads a HAR file and appends it. Drop handling and the Import
// HAR dialog share it.
func (a *app) importHARPath(path string) {
	flows, err := readHAR(path)
	if err != nil {
		a.fail(locales.Har(), err)
		return
	}
	a.win.Update(func() { a.addHARFlows(flows) })
	a.done(locales.ImportedFlows(len(flows), path))
}

// addHARFlows appends HAR rows, reserving their IDs from the live capture
// counter so traffic captured later cannot collide with them.
func (a *app) addHARFlows(flows []flow) {
	if len(flows) == 0 {
		return
	}
	first := a.reserveFlowIDs(len(flows))
	for i := range flows {
		flows[i].id = first + i
		flows[i].at = importedFinish(flows[i].at, flows[i].millis)
	}
	a.flows = append(a.flows, flows...)
	a.recomputeDecryptedHTTPS()
	a.recount()
	a.applyFilter()
}

// Only Save full capture may trim its private snapshot. Budget spill files
// before reading them, then account for JSON escaping, base64 and metadata.
func sessionForSave(ctx context.Context, flows []flow, frames map[int][]frame, fullCapture bool) (sessionFile, error) {
	type body struct {
		row      int
		response bool
		bytes    int64
	}
	var bodies []body
	var total int64
	for i := range flows {
		if err := ctx.Err(); err != nil {
			return sessionFile{}, err
		}
		f := &flows[i]
		total += textBytes(f.reqHeaders, f.resHeaders)
		for _, m := range frames[f.id] {
			total += int64(max(len(m.data), m.kept))
		}
		for side, part := range []struct{ text, path string }{{f.reqBody, f.reqFile}, {f.resBody, f.resFile}} {
			n := int64(len(part.text))
			if part.path != "" {
				if info, err := os.Stat(part.path); err == nil {
					n = info.Size()
				}
			}
			total += n
			if fullCapture && n > 0 {
				bodies = append(bodies, body{i, side == 1, n})
			}
		}
		if !fullCapture && total > maxSessionBytes {
			return sessionFile{}, errors.New(locales.SessionSaveTooLarge())
		}
	}
	if !fullCapture {
		return sessionFromContext(ctx, flows, frames)
	}
	slices.SortStableFunc(bodies, func(a, b body) int { return cmp.Compare(b.bytes, a.bytes) })
	omitted := 0
	var encoded []sessionFlow
	for {
		for total > maxSessionBytes {
			if omitted == len(bodies) {
				return sessionFile{}, errors.New(locales.SessionSaveTooLarge())
			}
			b := bodies[omitted]
			f := &flows[b.row]
			text, path, size, problem := &f.reqBody, &f.reqFile, &f.reqSize, &f.reqError
			if b.response {
				text, path, size, problem = &f.resBody, &f.resFile, &f.resSize, &f.resError
			}
			*text, *path = "", ""
			*size = max(*size, int(b.bytes))
			*problem = strings.TrimSpace(*problem + " " + locales.SessionBodyOmitted())
			if encoded == nil {
				total -= b.bytes
			} else {
				// A single escaped body can free more than its raw size.
				row := &encoded[b.row]
				value, binary := row.ReqBody, row.ReqBytes
				if b.response {
					value, binary = row.ResBody, row.ResBytes
				}
				quoted, err := json.Marshal(value)
				if err != nil {
					return sessionFile{}, err
				}
				total -= int64(len(quoted) - 2 + base64.StdEncoding.EncodedLen(len(binary)))
			}
			omitted++
		}
		file, err := sessionFromContext(ctx, flows, frames)
		if err != nil {
			return sessionFile{}, err
		}
		file.Created = time.Now()
		file.Title = file.Created.Format("01-02 15:04:05") + " · " + locales.SavedCapture()
		if omitted > 0 {
			file.Notes = locales.SessionOmitted(omitted)
		}
		data, err := json.Marshal(file)
		if err != nil || len(data)+1 <= maxSessionBytes {
			return file, err
		}
		total = int64(len(data) + 1)
		encoded = file.Flows
	}
}

func (a *app) saveSession() *progressRun {
	flows, frames := a.snapshot()
	var file sessionFile
	return a.withProgress(progressOptions{
		title:       locales.SaveSession2(),
		location:    progressNotification,
		cancellable: true,
		finish: func() (string, error) {
			a.keepSession(file)
			return cmp.Or(file.Notes, locales.SavedSession()), nil
		},
	}, func(ctx context.Context, report func(progressReport)) (string, error) {
		report(progressReport{message: locales.SaveSession2(), percentage: 10})
		built, err := sessionForSave(ctx, flows, frames, true)
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		report(progressReport{message: locales.SaveSession2(), percentage: 90})
		file = built
		return "", nil
	})
}

// saveSessionNow is the synchronous form for the local automation endpoint,
// whose command returns a key in the same call.
func (a *app) saveSessionNow() error {
	flows, frames := a.snapshot()
	file, err := sessionForSave(context.Background(), flows, frames, true)
	if err != nil {
		return err
	}
	a.keepSession(file)
	return nil
}

func (a *app) openSession() {
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: locales.OpenSession2(), Multiple: true,
			Filters: []mygo.FileFilter{{Name: locales.FileSession(), Extensions: []string{"json"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		var files []sessionFile
		for _, path := range paths {
			file, err := readSessionFile(path)
			if err != nil {
				a.fail(locales.Session(), err)
				return
			}
			if file.Title == "" {
				file.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			}
			if file.Created.IsZero() {
				file.Created = time.Now()
			}
			files = append(files, file)
		}
		a.win.Update(func() {
			for _, file := range files {
				a.keepSession(file)
			}
		})
	})
}

// replaceSession is a data replacement, not a list refresh. IDs may be reused,
// so discard old selections, body-search answers and detail caches explicitly.
func (a *app) replaceSession(flows []flow, frames map[int][]frame) {
	a.captureGeneration++
	a.markOpen, a.markIDs, a.markNote = false, nil, ""
	a.flows, a.frames = flows, frames
	a.captureCleared = false
	a.picked, a.pickedID, a.detailFor = 0, 0, -1
	a.analysis = captureAnalysis{}
	a.chosen.Clear()
	// An undo from the old capture would insert its rows into this one.
	// Dropping those elements also hides the action on any notice still
	// holding one of them.
	a.clearCaptureUndo()
	// One store for everything this capture owns. Register the current
	// objects rather than their live jobs: each stop is idempotent, so a
	// search or inspect started after the last replacement is reached too.
	if a.sessionStore != nil {
		a.sessionStore.Dispose()
	}
	a.sessionStore = newCaptureSessionStore(a)
	for _, view := range a.views.views {
		view.cache = bodyCache{}
		view.picked, view.pickedID = 0, 0
		view.activity = activityRange{}
	}
	a.messageUI = messagePanel{}
	// The protobuf reader's result belongs to the old capture: its key is a
	// flow id a new session may reuse.
	a.protobuf.stop()
	// An unchanged draft is its capture: read the replaced session's flow
	// into it in place, so what the reader was showing stays chosen.
	if d := a.live; d != nil && !d.dirty() && !d.sentSet && !d.composeWaiting {
		if i := slices.IndexFunc(a.flows, func(g flow) bool { return g.id == a.liveFor }); i >= 0 {
			if r, err := a.flows[i].requestDraft(); err == nil {
				d.load(a, r, "")
				d.setDebugSource(newDebugSource(a.flows[i]))
				d.baseline = d.value()
			}
		}
	}
	a.query, a.filter = "", "all"
	a.activity = activityRange{}
	a.recount()
	a.applyFilter()
}

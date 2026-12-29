package app

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

// flow is one captured request/response pair, the unit the table shows and the
// detail panes inspect. It stands in for what the capture core will produce.
type flow struct {
	id          int
	session     uint64 // in-memory generation; reopening a file can reuse both ID and debugKey
	debugKey    string // stable identity, independent of reused capture IDs
	debugRun    string // exact local send, empty for unrelated traffic
	live        bool   // only new proxy events; imported captures are not setup evidence
	restored    bool   // from the restart snapshot, not a manually opened session
	replayOf    int
	actions     []string
	originals   map[string]string // what rewrite rules replaced, as capture.Flow has it
	method      string
	scheme      string
	host        string
	path        string
	url         string
	status      int
	bytes       int
	millis      int
	reqHeaders  string
	resHeaders  string
	reqBody     string
	reqFile     string
	bodyFile    string // an authored Binary body's source, never read for code
	form        []request.Field
	reqSize     int
	reqWire     int // the request body as it went over the wire
	reqError    string
	resBody     string
	resFile     string
	resSize     int
	resBinary   bool // the body is still encoded; show it as binary
	resError    string
	reqHeader   http.Header
	respHeader  http.Header
	columnData  map[string]*columnCell // UI-owned derived values; never persisted as evidence
	reqTrailer  http.Header
	resTrailer  http.Header
	resProto    string
	at          time.Time
	kind        string
	streamEnd   capture.StreamEnd
	process     string
	processPath string
	dns         string
	hostProfile string // the profile and line that mapped dns, "Staging:2"
	conn        conn
	color       string
	note        string
	strike      bool
	pinned      bool
	wait        int
	download    int
	timing      *capture.Timing // immutable proxy-observed trace snapshot
}

// secure reports the exchange ran over TLS.
func (f flow) secure() bool {
	return f.scheme == "https" || f.scheme == "wss" || f.conn.tls != ""
}

// decryptedHTTPS reports whether the exchange is HTTP(S) content the proxy
// decrypted, rather than a tunnel or a connection that failed before its
// content could be read.
func (f flow) decryptedHTTPS() bool {
	return f.kind != "connect" && f.conn.error == "" &&
		(f.scheme == "https" || f.scheme == "wss")
}

// wireSize is the request body as it went over the wire; a capture that did
// not record it sent the body it shows.
func (f flow) wireSize() int {
	if f.reqWire > 0 {
		return f.reqWire
	}
	return f.reqSize
}

// conn is what an exchange ran over, as the connection panel shows it.
type conn struct {
	security   *capture.TLSEvidence
	tunnel     *capture.Tunnel
	savedHello *capture.Hello
	proto      string
	client     string
	proxy      string
	server     string
	remote     string // the IP address the upstream connection reached
	resolved   string
	lookupMs   int
	tls        string
	cipher     string
	certCN     string
	issuer     string
	certUntil  string
	flows      int
	reused     bool
	dnsFresh   bool
	log        string
	error      string
	errorStage string
}

func (cn conn) hello() *capture.Hello { return cmp.Or(cn.savedHello, cn.tunnel.Hello()) }

// connectionExplanation interprets the recorded stage, not error-message
// substrings. Causes are possibilities, never a diagnosis of the remote host.
type connectionExplanation struct {
	title, summary, causes, steps string
}

func (cn conn) explanation() connectionExplanation {
	switch cn.errorStage {
	case "DNS":
		return connectionExplanation{
			locales.ConnDnsTitle(),
			locales.ConnDnsSummary(),
			locales.ConnDnsCauses(),
			locales.ConnDnsSteps(),
		}
	case "TCP":
		return connectionExplanation{
			locales.ConnTcpTitle(),
			locales.ConnTcpSummary(),
			locales.ConnTcpCauses(),
			locales.ConnTcpSteps(),
		}
	case "TLS client":
		return connectionExplanation{
			locales.ConnClientTlsTitle(),
			locales.ConnClientTlsSummary(brand.DisplayName),
			locales.ConnClientTlsCauses(),
			locales.ConnClientTlsSteps(),
		}
	case "TLS upstream":
		return connectionExplanation{
			locales.ConnServerTlsTitle(),
			locales.ConnServerTlsSummary(brand.DisplayName),
			locales.ConnServerTlsCauses(),
			locales.ConnServerTlsSteps(brand.DisplayName),
		}
	case "CONNECT":
		return connectionExplanation{
			locales.ConnTunnelTitle(),
			locales.ConnTunnelSummary(),
			locales.ConnTunnelCauses(),
			locales.ConnTunnelSteps(),
		}
	case "HTTP":
		return connectionExplanation{
			locales.ConnHttpTitle(),
			locales.ConnHttpSummary(),
			locales.ConnHttpCauses(),
			locales.ConnHttpSteps(),
		}
	default:
		return connectionExplanation{
			locales.ConnOtherTitle(),
			locales.ConnOtherSummary(),
			locales.ConnOtherCauses(),
			locales.ConnOtherSteps(),
		}
	}
}

// connectionDiagnostics stays useful for older sessions with an error but no
// log. Keep the raw log separately copyable; this report adds context and advice.
func (f flow) connectionDiagnostics() string {
	e := f.conn.explanation()
	var out strings.Builder
	fmt.Fprintf(&out, "%s\n\n%s\n%s\n", locales.ConnReportHead(brand.DisplayName, f.method+" "+cmp.Or(f.url, f.scheme+"://"+f.host+f.path),
		cmp.Or(f.process, locales.UnknownLower()), fmt.Sprint(f.status), cmp.Or(f.conn.errorStage, locales.UnknownLower()), f.conn.error), e.title, e.summary)
	if f.kind == "connect" && f.status == 200 {
		fmt.Fprintln(&out, locales.ConnReportConnect())
	}
	fmt.Fprintf(&out, "\n%s\n", locales.ConnReportAdvice(e.causes, e.steps, cmp.Or(f.conn.log, locales.ConnReportNoLog())))
	return out.String()
}

// maxBodyView bounds how much of a spilled body the Body tab reads back.
const maxBodyView = 8 << 20

// requestDraft converts retained, decoded capture bytes, never display text.
// The text editor/JSON store cannot round-trip arbitrary non-UTF-8 bytes or
// request trailers; refuse those rather than silently changing the request.
func (f flow) requestDraft() (savedRequest, error) {
	if f.kind == "connect" || f.method == "CONNECT" {
		return savedRequest{}, errors.New(locales.ProblemTunnelNoRequest())
	}
	if f.reqError != "" {
		return savedRequest{}, errors.New(locales.ProblemRequestBodyReason(f.reqError))
	}
	body := f.reqBody
	if f.reqFile != "" {
		data, err := os.ReadFile(f.reqFile)
		if err != nil {
			return savedRequest{}, fmt.Errorf("%s: %w", locales.ProblemRequestBodyUnavailable(), err)
		}
		body = string(data)
	}
	if f.reqSize > 0 && len(body) != f.reqSize {
		return savedRequest{}, errors.New(locales.ProblemRequestBodyRetained(len(body), f.reqSize))
	}
	if !utf8.ValidString(body) {
		return savedRequest{}, errors.New(locales.ProblemRequestBodyEncoding())
	}
	h := f.reqHeader.Clone()
	if h == nil {
		h = make(http.Header)
		for _, pair := range headerPairs(f.reqHeaders, nil) {
			h.Add(pair.Name, pair.Value)
		}
	}
	if len(f.reqTrailer) != 0 || h.Get("Trailer") != "" {
		return savedRequest{}, errors.New(locales.ProblemRequestTrailers())
	}
	// Capture stores decoded payloads but keeps original wire headers, and a
	// draft is a new request on its own connection.
	h.Del("Content-Encoding")
	h.Del("Content-Length")
	capture.StripHopHeaders(h)
	auth := authFromHeader(h)
	if auth.Type != "" {
		h.Del("Authorization")
	}
	return savedRequest{Name: cmp.Or(f.path, f.url), Method: cmp.Or(f.method, "GET"), URL: f.url,
		Headers: request.HeaderBlock(h), Body: body, Auth: auth}, nil
}

// authFromHeader moves a captured Authorization header into the Auth tab
// when the tab regenerates exactly the same value: one Bearer token, or
// Basic credentials whose canonical base64 decodes to UTF-8 "user:password".
// Anything else stays a plain header, so the draft still sends what was
// captured.
func authFromHeader(h http.Header) request.Auth {
	values := h.Values("Authorization")
	if len(values) != 1 {
		return request.Auth{}
	}
	if token, ok := strings.CutPrefix(values[0], "Bearer "); ok && token != "" && strings.TrimSpace(token) == token {
		return request.Auth{Type: "Bearer", Token: token}
	}
	if encoded, ok := strings.CutPrefix(values[0], "Basic "); ok {
		data, err := base64.StdEncoding.DecodeString(encoded)
		user, password, found := strings.Cut(string(data), ":")
		if err == nil && found && utf8.Valid(data) && base64.StdEncoding.EncodeToString(data) == encoded {
			return request.Auth{Type: "Basic", Username: user, Password: password}
		}
	}
	return request.Auth{}
}

// body returns the body to show: the head the flow holds in memory, or the
// whole body from the spill file when the capture core wrote it out.
func (f flow) body(response bool) string {
	body, notice := f.bodyPreview(response)
	return body + notice
}

// bodyPreview keeps capture/display warnings out of the payload parsed by
// structured readers. Comparisons still include them through body.
func (f flow) bodyPreview(response bool) (body, notice string) {
	head, file, size, problem := f.reqBody, f.reqFile, f.reqSize, f.reqError
	if response {
		head, file, size, problem = f.resBody, f.resFile, f.resSize, f.resError
	}
	if file != "" {
		reader, err := os.Open(file)
		if err != nil {
			notice = locales.SpilledBodyGone(fmt.Sprint(err))
		} else {
			defer reader.Close()
			data, err := io.ReadAll(io.LimitReader(reader, maxBodyView+1))
			head = string(data)
			if err != nil {
				problem = err.Error()
			}
		}
	}
	if len(head) > maxBodyView {
		head = head[:maxBodyView]
		notice += locales.TruncatedBytesShown(maxBodyView, size)
	} else if size > len(head) && problem == "" && notice == "" {
		notice = locales.IncompleteBodyRetained(len(head), size)
	}
	if problem != "" {
		notice += locales.IncompleteBodyNotice(problem)
	}
	return head, notice
}

// contentType is the media type of the body on the side shown, taken from the
// structured headers or the formatted block.
func (f flow) contentType(response bool) string {
	ct, _, _ := strings.Cut(f.bodyContentType(response), ";")
	return strings.ToLower(strings.TrimSpace(ct))
}

// encodedBody reports whether a response's bytes are still encoded because
// their Content-Encoding could not be undone. Those bytes are shown as binary,
// never decoded as a legacy charset: they are not text at all.
func (f flow) encodedBody(side int) bool { return side == 0 && f.resBinary }

// bodyBinary reports whether one side's bytes are not text the viewer may
// format as JSON, pretty or rich text: a binary content type, bytes that are
// not valid UTF-8, NULs, or a response whose encoding stayed undecoded.
func (f flow) bodyBinary(side int, body string) bool {
	if f.encodedBody(side) {
		return true
	}
	if inspect.BinaryContentType(f.bodyContentType(side == 0)) {
		return true
	}
	return !utf8.ValidString(body) || strings.ContainsRune(body, 0)
}

// bodyContentType retains parameters such as a multipart boundary or charset.
func (f flow) bodyContentType(response bool) string {
	h, block := f.reqHeader, f.reqHeaders
	if response {
		h, block = f.respHeader, f.resHeaders
	}
	ct := h.Get("Content-Type")
	if ct == "" {
		for line := range strings.SplitSeq(block, "\n") {
			if name, value, ok := strings.Cut(line, ": "); ok && strings.EqualFold(name, "Content-Type") {
				ct = value
				break
			}
		}
	}
	return strings.TrimSpace(ct)
}

func humanBytes(n int) string { return request.FormatBytes(int64(n)) }

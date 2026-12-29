package playground

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"errors"
	"image/png"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/gorilla/websocket"
	"github.com/vmihailenco/msgpack/v5"
)

func start(t *testing.T) *Server {
	t.Helper()
	s, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// call sends one request and decodes a JSON answer into a map.
func call(t *testing.T, c *http.Client, method, u string, header http.Header, body io.Reader) (*http.Response, map[string]any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, u, body)
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(req.Header, header)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if len(raw) > 0 && strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s %s: %v in %q", method, u, err, raw)
		}
	}
	return res, m
}

func TestEchoTellsBodyKindsApart(t *testing.T) {
	s := start(t)
	c := http.DefaultClient

	var mp bytes.Buffer
	w := multipart.NewWriter(&mp)
	_ = w.WriteField("note", "hi")
	f, _ := w.CreateFormFile("upload", "report.csv")
	_, _ = f.Write([]byte("a,b\n1,2\n"))
	_ = w.Close()
	_, got := call(t, c, "POST", s.URL()+"/post?x=1&x=2&y=3", http.Header{"Content-Type": {w.FormDataContentType()}}, &mp)
	file, _ := got["files"].(map[string]any)["upload"].(map[string]any)
	if file["filename"] != "report.csv" || file["size"] != 8.0 || got["form"].(map[string]any)["note"] != "hi" {
		t.Errorf("multipart echo: files %v form %v", got["files"], got["form"])
	}
	if args := got["args"].(map[string]any); args["y"] != "3" || len(args["x"].([]any)) != 2 {
		t.Errorf("args = %v", args)
	}

	for _, tc := range []struct{ contentType, body, field string }{
		{"application/x-www-form-urlencoded", "a=1&b=two", "form"},
		{"application/json", `{"a":[1,true,null]}`, "json"},
		{"text/plain", `{"looks":"like json"}`, "data"},
	} {
		_, got := call(t, c, "PUT", s.URL()+"/put", http.Header{"Content-Type": {tc.contentType}}, strings.NewReader(tc.body))
		switch tc.field {
		case "form":
			if form := got["form"].(map[string]any); form["b"] != "two" || got["json"] != nil || got["data"] != "" {
				t.Errorf("form body: %v", got)
			}
		case "json":
			if a := got["json"].(map[string]any)["a"].([]any); len(a) != 3 || a[1] != true || got["data"] != "" {
				t.Errorf("JSON body: %v", got)
			}
		case "data":
			if got["data"] != tc.body || got["json"] != nil {
				t.Errorf("text body: %v", got)
			}
		}
	}

	res, _ := call(t, c, "POST", s.URL()+"/get", nil, nil)
	if res.StatusCode != http.StatusMethodNotAllowed || !strings.Contains(res.Header.Get("Allow"), "GET") {
		t.Errorf("POST /get = %d, Allow %q", res.StatusCode, res.Header.Get("Allow"))
	}
	res, _ = call(t, c, "OPTIONS", s.URL()+"/users/7", http.Header{"Origin": {"http://example.test"}}, nil)
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Allow") == "" || res.Header.Get("Access-Control-Allow-Origin") != "http://example.test" {
		t.Errorf("OPTIONS = %d %v", res.StatusCode, res.Header)
	}
	res, err := c.Head(s.URL() + "/get")
	if err != nil || res.StatusCode != 200 || res.ContentLength == 0 {
		t.Errorf("HEAD /get = %v, %v", res, err)
	}
}

func TestStatusRedirectsAndCookies(t *testing.T) {
	s := start(t)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if res, got := call(t, noFollow, "GET", s.URL()+"/status/418", nil, nil); res.StatusCode != 418 || got["text"] != "I'm a teapot" {
		t.Errorf("418: %v", got)
	}
	if res, _ := call(t, noFollow, "GET", s.URL()+"/status/150", nil, nil); res.StatusCode != 400 {
		t.Errorf("150 = %d", res.StatusCode)
	}
	if res, _ := call(t, noFollow, "GET", s.URL()+"/status/429", nil, nil); res.Header.Get("Retry-After") != "1" {
		t.Errorf("429 headers %v", res.Header)
	}
	if res, _ := call(t, noFollow, "GET", s.URL()+"/redirect-to?url=https://example.com/", nil, nil); res.StatusCode != 400 {
		t.Errorf("an outside redirect-to = %d", res.StatusCode)
	}

	hops := 0
	follow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { hops++; return nil }}
	if res, got := call(t, follow, "GET", s.URL()+"/redirect/5", nil, nil); res.StatusCode != 200 || hops != 5 || !strings.HasSuffix(got["url"].(string), "/get") {
		t.Errorf("redirect/5: %d after %d hops at %v", res.StatusCode, hops, got["url"])
	}

	jar, _ := cookiejar.New(nil)
	withJar := &http.Client{Jar: jar}
	_, got := call(t, withJar, "GET", s.URL()+"/cookies/set?flavor=oat&size=big", nil, nil)
	if c := got["cookies"].(map[string]any); c["flavor"] != "oat" || c["size"] != "big" {
		t.Errorf("after set: %v", got)
	}
	_, got = call(t, withJar, "GET", s.URL()+"/cookies/delete?flavor", nil, nil)
	if c := got["cookies"].(map[string]any); len(c) != 1 || c["size"] != "big" {
		t.Errorf("after delete: %v", got)
	}
}

func TestLessonCertificateIsLocalAndUntrusted(t *testing.T) {
	s := start(t)
	if !strings.HasPrefix(s.HTTPS, "127.0.0.1:") {
		t.Fatalf("lesson listener: %s", s.HTTPS)
	}
	conn, err := (&tls.Dialer{}).DialContext(t.Context(), "tcp", s.HTTPS)
	if err == nil {
		conn.Close()
		t.Fatal("the system trusted the lesson certificate")
	}
	unknown, ok := errors.AsType[x509.UnknownAuthorityError](err)
	if !ok || unknown.Cert.VerifyHostname("127.0.0.1") != nil {
		t.Fatalf("want an untrusted issuer for a valid loopback name: %v", err)
	}
}

func TestLessonEdits(t *testing.T) {
	s := start(t)
	base := s.URL() + "/learn/"
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	menu, _ := call(t, c, "GET", base+"menu?seconds=0", nil, nil)
	checked, _ := call(t, c, "GET", base+"menu?seconds=0", http.Header{"If-None-Match": {menu.Header.Get("ETag")}}, nil)
	if menu.Header.Get("Cache-Control") != "max-age=0" || checked.StatusCode != 304 {
		t.Fatalf("stale menu: %v, revalidation: %s", menu.Header, checked.Status)
	}
	for _, code := range []string{"301", "302", "307", "308"} {
		_, got := call(t, c, "POST", base+"move/"+code, http.Header{"Content-Type": {"text/plain"}}, strings.NewReader("tea"))
		method, data := "GET", ""
		if code == "307" || code == "308" {
			method, data = "POST", "tea"
		}
		if got["method"] != method || got["data"] != data {
			t.Errorf("%s: got %v with %v", code, got["method"], got["data"])
		}
	}
	call(t, c, "GET", base+"login?secure=1", nil, nil)
	_, cart := call(t, c, "GET", base+"cart", nil, nil)
	_, news := call(t, c, "GET", base+"news", nil, nil)
	if cart["lessonCookie"] != true || news["lessonCookie"] != false {
		t.Fatalf("secure cookie on loopback: cart=%v news=%v", cart, news)
	}
}

func TestUsersResource(t *testing.T) {
	s := start(t)
	c := http.DefaultClient
	res, got := call(t, c, "GET", s.URL()+"/users?limit=2&page=1", nil, nil)
	if got["total"] != 3.0 || len(got["data"].([]any)) != 2 || !strings.Contains(res.Header.Get("Link"), `page=2&limit=2>; rel="next"`) {
		t.Errorf("page 1: %v, Link %q", got, res.Header.Get("Link"))
	}

	res, got = call(t, c, "GET", s.URL()+"/users/1", nil, nil)
	etag := res.Header.Get("ETag")
	if got["name"] != "Ada Lovelace" || etag == "" {
		t.Fatalf("user 1: %v, ETag %q", got, etag)
	}
	if res, _ := call(t, c, "GET", s.URL()+"/users/1", http.Header{"If-None-Match": {etag}}, nil); res.StatusCode != http.StatusNotModified {
		t.Errorf("If-None-Match = %d", res.StatusCode)
	}

	asJSON := http.Header{"Content-Type": {"application/json"}}
	res, got = call(t, c, "POST", s.URL()+"/users", asJSON, strings.NewReader(`{"name":"Bob","email":"nope"}`))
	if res.StatusCode != 422 || got["fields"].(map[string]any)["email"] == nil {
		t.Errorf("invalid POST = %d %v", res.StatusCode, got)
	}
	res, got = call(t, c, "POST", s.URL()+"/users", asJSON, strings.NewReader(`{"name":"Bob","email":"bob@example.com"}`))
	if res.StatusCode != 201 || res.Header.Get("Location") != "/users/4" || got["role"] != "viewer" {
		t.Fatalf("POST = %d %v %v", res.StatusCode, res.Header, got)
	}
	if _, got = call(t, c, "PATCH", s.URL()+"/users/4", asJSON, strings.NewReader(`{"role":"editor"}`)); got["role"] != "editor" || got["email"] != "bob@example.com" {
		t.Errorf("PATCH: %v", got)
	}
	if res, _ = call(t, c, "PUT", s.URL()+"/users/4", asJSON, strings.NewReader(`{"name":"Bob"}`)); res.StatusCode != 422 {
		t.Errorf("PUT without email = %d", res.StatusCode)
	}
	if res, _ = call(t, c, "DELETE", s.URL()+"/users/4", nil, nil); res.StatusCode != 204 {
		t.Errorf("DELETE = %d", res.StatusCode)
	}
	if res, got = call(t, c, "GET", s.URL()+"/users/4", nil, nil); res.StatusCode != 404 || got["error"] != "user not found" {
		t.Errorf("deleted user = %d %v", res.StatusCode, got)
	}
}

func proxy(t *testing.T) *capture.Server {
	t.Helper()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	return srv
}

// TestAuthWithTheAppsClient sends each auth type the way the app does, so
// the demo credentials in the collection are known to work.
func TestAuthWithTheAppsClient(t *testing.T) {
	s := start(t)
	srv := proxy(t)
	oauth := request.OAuth2{TokenURL: s.URL() + "/oauth/token", ClientID: demoClientID, ClientSecret: demoClientSecret, Scope: "read write"}
	password := oauth
	password.Grant, password.Username, password.Password, password.ClientAuth = request.GrantPassword, demoUser, demoPassword, "Body"
	oauth.Grant = request.GrantClientCredentials
	cases := []struct {
		name, path string
		auth       request.Auth
		want       string
	}{
		{"Basic", "/basic-auth/playground/secret", request.Auth{Type: "Basic", Username: demoUser, Password: demoPassword}, `"authenticated":true`},
		{"Bearer", "/bearer", request.Auth{Type: "Bearer", Token: "abc"}, `"token":"abc"`},
		{"API key header", "/api-key", request.Auth{Type: "API key", Key: "X-API-Key", Value: demoAPIKey}, `"via":"header"`},
		{"API key query", "/api-key", request.Auth{Type: "API key", Key: "api_key", Value: demoAPIKey, Location: "Query"}, `"via":"query"`},
		{"Digest", "/digest-auth/auth/playground/secret?x=1", request.Auth{Type: request.AuthDigest, Username: demoUser, Password: demoPassword}, `"user":"playground"`},
		{"OAuth client credentials", "/oauth/me", request.Auth{Type: request.AuthOAuth2, OAuth2: oauth}, `"scope":"read write"`},
		{"OAuth password", "/oauth/me", request.Auth{Type: request.AuthOAuth2, OAuth2: password}, `"sub":"playground"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := request.Request{Method: "GET", URL: s.URL() + tc.path, Auth: tc.auth}
			out := r.Execute(t.Context(), srv, request.Context{Tokens: &request.Tokens{}}, nil, nil)
			if out.Err != nil {
				t.Fatalf("%s: %v", out.Stage, out.Err)
			}
			if out.Response.Status != 200 || !strings.Contains(out.Response.ResponseBody, tc.want) {
				t.Errorf("%d %s", out.Response.Status, out.Response.ResponseBody)
			}
		})
	}

	wrong := request.Request{Method: "GET", URL: s.URL() + "/digest-auth/auth/playground/secret", Auth: request.Auth{Type: request.AuthDigest, Username: demoUser, Password: "nope"}}
	if out := wrong.Execute(t.Context(), srv, request.Context{}, nil, nil); out.Err != nil || out.Response.Status != 401 {
		t.Errorf("a wrong Digest password: %v %v", out.Err, out.Response)
	}
	if res, got := call(t, http.DefaultClient, "GET", s.URL()+"/oauth/me", http.Header{"Authorization": {"Bearer made-up"}}, nil); res.StatusCode != 401 {
		t.Errorf("an unissued token = %d %v", res.StatusCode, got)
	}
	form := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	for body, want := range map[string]string{
		"grant_type=client_credentials&client_id=playground-client&client_secret=bad":                                    "invalid_client",
		"grant_type=password&client_id=playground-client&client_secret=playground-secret&username=playground&password=x": "invalid_grant",
		"grant_type=implicit&client_id=playground-client&client_secret=playground-secret":                                "unsupported_grant_type",
	} {
		if res, got := call(t, http.DefaultClient, "POST", s.URL()+"/oauth/token", form, strings.NewReader(body)); res.StatusCode != 400 || got["error"] != want {
			t.Errorf("%s: %d %v", body, res.StatusCode, got)
		}
	}
}

func TestFormats(t *testing.T) {
	s := start(t)
	srv := proxy(t)
	for _, path := range []string{"/gzip", "/deflate", "/brotli"} {
		r := request.Request{Method: "GET", URL: s.URL() + path + "?q=1", Headers: "Accept-Encoding: gzip, deflate, br"}
		out := r.Execute(t.Context(), srv, request.Context{}, nil, nil)
		if out.Err != nil {
			t.Fatalf("%s: %s: %v", path, out.Stage, out.Err)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(out.Response.ResponseBody), &got); err != nil || got["method"] != "GET" || got["args"].(map[string]any)["q"] != "1" {
			t.Errorf("%s decoded to %q (%v)", path, out.Response.ResponseBody, err)
		}
		if out.Response.ResponseHeader.Get("Content-Encoding") == "" {
			t.Errorf("%s was not compressed", path)
		}
	}

	res, err := http.Get(s.URL() + "/stream/4")
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	lines := 0
	for sc := bufio.NewScanner(res.Body); sc.Scan(); lines++ {
		var line map[string]any
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil || line["id"] != float64(lines) {
			t.Errorf("line %d: %q", lines, sc.Text())
		}
	}
	res.Body.Close()
	if lines != 4 || time.Since(started) < 250*time.Millisecond {
		t.Errorf("/stream/4 gave %d lines in %s", lines, time.Since(started))
	}

	res, err = http.Get(s.URL() + "/image/png")
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(res.Body)
	res.Body.Close()
	if err != nil || img.Bounds().Dx() != 64 {
		t.Errorf("PNG: %v", err)
	}

	res, err = http.Get(s.URL() + "/msgpack")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	err = msgpack.NewDecoder(res.Body).Decode(&m)
	res.Body.Close()
	if err != nil || m["format"] != "msgpack" || res.Header.Get("Content-Type") != "application/msgpack" {
		t.Errorf("msgpack: %v %v", m, err)
	}

	if res, _ := call(t, http.DefaultClient, "GET", s.URL()+"/bytes/1000", nil, nil); res.ContentLength != 1000 {
		t.Errorf("/bytes/1000 length %d", res.ContentLength)
	}
}

func TestSSEResumesAfterLastEventID(t *testing.T) {
	s := start(t)
	req, _ := http.NewRequestWithContext(t.Context(), "GET", s.URL()+"/sse?count=3&interval=100", nil)
	req.Header.Set("Last-Event-ID", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	var ids, events []string
	for line := range strings.Lines(string(body)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "id: "); ok {
			ids = append(ids, v)
		}
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "event: "); ok {
			events = append(events, v)
		}
	}
	if !strings.HasPrefix(string(body), "retry: 3000\n") || strings.Join(ids, ",") != "2,3" || strings.Join(events, ",") != "tick,tick,done" ||
		!strings.Contains(string(body), `data: {"count":3}`) || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Errorf("stream:\n%s", body)
	}
}

func TestWebSocket(t *testing.T) {
	s := start(t)
	conn, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws://"+s.HTTP+"/ws/echo", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, msg := range []struct {
		kind int
		data []byte
	}{{websocket.TextMessage, []byte("héllo")}, {websocket.BinaryMessage, []byte{0, 1, 2, 255}}} {
		if err := conn.WriteMessage(msg.kind, msg.data); err != nil {
			t.Fatal(err)
		}
		kind, data, err := conn.ReadMessage()
		if err != nil || kind != msg.kind || !bytes.Equal(data, msg.data) {
			t.Errorf("echo of %v: %d %v %v", msg.data, kind, data, err)
		}
	}

	ticker, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws://"+s.HTTP+"/ws/ticker?count=3&interval=100", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ticker.Close()
	if err := ticker.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	var ticks, echoes int
	for {
		_, data, err := ticker.ReadMessage()
		if err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
				t.Errorf("ticker ended with %v", err)
			}
			break
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		switch m["type"] {
		case "tick":
			ticks++
		case "echo":
			if m["data"] == "ping" {
				echoes++
			}
		}
	}
	if ticks != 3 || echoes != 1 {
		t.Errorf("%d ticks, %d echoes", ticks, echoes)
	}
}

// TestCloseEndsLongRequests holds every kind of long-lived request open and
// checks Close ends them; TestMain then checks no goroutine is left.
func TestCloseEndsLongRequests(t *testing.T) {
	s, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	ws, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws://"+s.HTTP+"/ws/echo", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ticker, _, err := websocket.DefaultDialer.DialContext(t.Context(), "ws://"+s.HTTP+"/ws/ticker?count=100&interval=10000", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ticker.Close()
	done := make(chan string, 4)
	for _, path := range []string{"/sse?count=50&interval=5000", "/delay/10", "/drip?duration=10&numbytes=10"} {
		go func() {
			if res, err := http.Get(s.URL() + path); err == nil {
				_, _ = io.Copy(io.Discard, res.Body)
				res.Body.Close()
			}
			done <- path
		}()
	}
	go func() {
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				done <- "/ws/echo"
				return
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(3 * time.Second)
	for range 4 {
		select {
		case <-done:
		case <-timeout:
			t.Fatal("a long request outlived Close")
		}
	}
}

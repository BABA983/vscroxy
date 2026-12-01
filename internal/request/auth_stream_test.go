package request

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countHashReads records how many times a signature opens the body and how
// many bytes it reads through it.
func countHashReads(t *testing.T) (opens, read *atomic.Int64) {
	t.Helper()
	opens, read = &atomic.Int64{}, &atomic.Int64{}
	bodyHashProbe = func(r io.Reader) io.Reader {
		opens.Add(1)
		return &countingReader{reader: r, read: read}
	}
	t.Cleanup(func() { bodyHashProbe = nil })
	return opens, read
}

type countingReader struct {
	reader io.Reader
	read   *atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func fixedAWSClock(t *testing.T) {
	t.Helper()
	clock := now
	now = func() time.Time { return time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC) }
	t.Cleanup(func() { now = clock })
}

// A streamed body signs exactly like the same bytes in Prepared.Body: the
// signature covers the whole body for AWS and the first 128 KiB for EdgeGrid.
func TestStreamSignaturesMatchRawBodies(t *testing.T) {
	const size = 5 << 20
	path, wantSum := largeUpload(t, size)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)
	url := "https://examplebucket.s3.amazonaws.com/key"

	t.Run("aws", func(t *testing.T) {
		fixedAWSClock(t)
		auth := Auth{Type: AuthAWS, AWS: AWSAuth{AccessKey: "AKIDEXAMPLE", SecretKey: "secret", Service: "s3", Region: "eu-west-1"}}
		headers := "Content-Type: application/octet-stream"
		rawReq, err := Request{Method: "PUT", URL: url, BodyMode: "Raw", Body: raw, Headers: headers, Auth: auth}.Prepare(nil)
		if err != nil {
			t.Fatal(err)
		}
		streamReq, err := Request{Method: "PUT", URL: url, BodyMode: "Binary", BodyFile: path, Headers: headers, Auth: auth}.prepareForSend(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if streamReq.Get("X-Amz-Content-Sha256") != wantSum {
			t.Fatalf("X-Amz-Content-Sha256 = %s, want %s", streamReq.Get("X-Amz-Content-Sha256"), wantSum)
		}
		if got, want := streamReq.Get("Authorization"), rawReq.Get("Authorization"); got != want {
			t.Errorf("streamed signature differs from raw\n got %s\nwant %s", got, want)
		}
	})

	t.Run("edgegrid", func(t *testing.T) {
		auth := Auth{Type: AuthEdgeGrid, EdgeGrid: EdgeGridAuth{
			AccessToken: "at", ClientToken: "ct", ClientSecret: "cs",
			Timestamp: "20160804T07:00:00+0000", Nonce: "ec9d20ee-1e9b-4c1f-925a-f0017754f86c",
		}}
		rawReq, err := Request{Method: "POST", URL: "https://control.akamai.com/send", BodyMode: "Raw", Body: raw, Auth: auth}.Prepare(nil)
		if err != nil {
			t.Fatal(err)
		}
		streamReq, err := Request{Method: "POST", URL: "https://control.akamai.com/send", BodyMode: "Binary", BodyFile: path, Auth: auth}.prepareForSend(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := streamReq.Get("Authorization"), rawReq.Get("Authorization"); got != want {
			t.Errorf("streamed signature differs from raw\n got %s\nwant %s", got, want)
		}
	})

	t.Run("hawk", func(t *testing.T) {
		auth := Auth{Type: AuthHawk, Hawk: HawkAuth{
			AuthID: "dh37fgj492je", AuthKey: "werxhqb98rpaxn39848xrunpaw3489ruxnpa98w4rxn",
			Timestamp: "1353832234", Nonce: "j4h3g2", IncludePayloadHash: true,
		}}
		headers := "Content-Type: application/octet-stream"
		rawReq, err := Request{Method: "POST", URL: "https://example.com/upload", BodyMode: "Raw", Body: raw, Headers: headers, Auth: auth}.Prepare(nil)
		if err != nil {
			t.Fatal(err)
		}
		streamReq, err := Request{Method: "POST", URL: "https://example.com/upload", BodyMode: "Binary", BodyFile: path, Headers: headers, Auth: auth}.prepareForSend(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := streamReq.Get("Authorization"), rawReq.Get("Authorization"); got != want {
			t.Errorf("streamed signature differs from raw\n got %s\nwant %s", got, want)
		}
		if !strings.Contains(streamReq.Get("Authorization"), `hash="`) {
			t.Errorf("no payload hash: %s", streamReq.Get("Authorization"))
		}
	})
}

// A 20 MiB multipart stream is hashed before the send and the server's own
// SHA-256 of the received bytes is the header the signature covered.
func TestAWSMultipartStreamMatchesSentBody(t *testing.T) {
	const size = 20 << 20
	path, _ := largeUpload(t, size)
	type received struct {
		header, body string
	}
	got := make(chan received, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- received{header: r.Header.Get("X-Amz-Content-Sha256"), body: fileSum(t, r.Body)}
		w.WriteHeader(201)
	}))
	defer upstream.Close()
	r := Request{Method: "POST", URL: upstream.URL + "/upload", BodyMode: "Multipart",
		Form: []Field{{Name: "note", Value: "hello"}, {Name: "file", Value: path, File: true}},
		Auth: Auth{Type: AuthAWS, AWS: AWSAuth{AccessKey: "AK", SecretKey: "secret", Service: "s3"}}}
	out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil || out.Response == nil || out.Response.Status != 201 {
		t.Fatalf("send: %s: %v", out.Stage, out.Err)
	}
	check := <-got
	if len(check.header) != 64 || check.header != check.body {
		t.Fatalf("X-Amz-Content-Sha256 = %q, received body's SHA-256 = %q", check.header, check.body)
	}
}

// UNSIGNED-PAYLOAD is S3's documented opt-out for a single unsigned chunk over
// HTTPS: signing must not read the file, and plain HTTP must refuse it.
func TestAWSUnsignedPayload(t *testing.T) {
	path, _ := largeUpload(t, 1<<20)
	const header = "X-Amz-Content-Sha256: UNSIGNED-PAYLOAD"
	auth := Auth{Type: AuthAWS, AWS: AWSAuth{AccessKey: "AK", SecretKey: "secret", Service: "s3"}}

	t.Run("https", func(t *testing.T) {
		opens, read := countHashReads(t)
		req, err := Request{Method: "PUT", URL: "https://examplebucket.s3.amazonaws.com/key", BodyMode: "Binary",
			BodyFile: path, Headers: header, Auth: auth}.prepareForSend(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if opens.Load() != 0 || read.Load() != 0 {
			t.Fatalf("signing read the body: %d opens, %d bytes", opens.Load(), read.Load())
		}
		if got := req.Get("X-Amz-Content-Sha256"); got != "UNSIGNED-PAYLOAD" {
			t.Errorf("X-Amz-Content-Sha256 = %q", got)
		}
		if !strings.HasPrefix(req.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			t.Errorf("no AWS signature: %q", req.Get("Authorization"))
		}
	})

	t.Run("http", func(t *testing.T) {
		_, err := Request{Method: "PUT", URL: "http://examplebucket.s3.amazonaws.com/key", BodyMode: "Binary",
			BodyFile: path, Headers: header, Auth: auth}.prepareForSend(t.Context(), nil)
		if err == nil || !strings.Contains(err.Error(), "HTTPS") {
			t.Fatalf("err = %v, want an HTTPS refusal", err)
		}
	})
}

// Hawk's payload hash is optional: without it signing must not read the file.
func TestHawkWithoutPayloadHashDoesNotReadStream(t *testing.T) {
	path, _ := largeUpload(t, 1<<20)
	opens, read := countHashReads(t)
	if _, err := (Request{Method: "POST", URL: "https://example.com/upload", BodyMode: "Binary", BodyFile: path,
		Auth: Auth{Type: AuthHawk, Hawk: HawkAuth{AuthID: "id", AuthKey: "key", Timestamp: "1353832234", Nonce: "j4h3g2"}}}).prepareForSend(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if opens.Load() != 0 || read.Load() != 0 {
		t.Fatalf("signing read the body: %d opens, %d bytes", opens.Load(), read.Load())
	}
}

// EdgeGrid's POST content hash covers only the first 128 KiB, so signing a
// stream reads no more than that.
func TestEdgeGridReadsOnlyMaxBody(t *testing.T) {
	path, _ := largeUpload(t, 5<<20)
	opens, read := countHashReads(t)
	auth := Auth{Type: AuthEdgeGrid, EdgeGrid: EdgeGridAuth{
		AccessToken: "at", ClientToken: "ct", ClientSecret: "cs",
		Timestamp: "20160804T07:00:00+0000", Nonce: "ec9d20ee-1e9b-4c1f-925a-f0017754f86c",
	}}
	req, err := Request{Method: "POST", URL: "https://control.akamai.com/send", BodyMode: "Binary", BodyFile: path, Auth: auth}.prepareForSend(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if opens.Load() != 1 || read.Load() != edgeGridMaxBody {
		t.Fatalf("read %d bytes in %d opens, want %d bytes in 1", read.Load(), opens.Load(), edgeGridMaxBody)
	}
	// The signature covers exactly the file's first 128 KiB: the same bytes in
	// memory produce the same Authorization header.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	prefixReq, err := Request{Method: "POST", URL: "https://control.akamai.com/send", BodyMode: "Raw", Body: string(data[:edgeGridMaxBody]), Auth: auth}.Prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := req.Get("Authorization"), prefixReq.Get("Authorization"); got != want {
		t.Errorf("streamed signature covers more than max_body\n got %s\nwant %s", got, want)
	}
}

// RFC 5849 includes entity-body parameters only for a form-encoded body, so a
// multipart stream signs without them and still sends its files.
func TestOAuth1MultipartStreamSignsAndSends(t *testing.T) {
	path, wantSum := largeUpload(t, 1<<20)
	opens, _ := countHashReads(t)
	type received struct {
		auth  string
		field string
		sum   string
	}
	got := make(chan received, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := received{auth: r.Header.Get("Authorization")}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		out.field = r.FormValue("note")
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		defer file.Close()
		out.sum = fileSum(t, file)
		got <- out
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	r := Request{Method: "POST", URL: upstream.URL + "/upload", BodyMode: "Multipart",
		Form: []Field{{Name: "note", Value: "hello"}, {Name: "file", Value: path, File: true}},
		Auth: Auth{Type: AuthOAuth1, OAuth1: OAuth1Auth{
			ConsumerKey: "ck", ConsumerSecret: "cs", Token: "token", TokenSecret: "ts",
			Timestamp: "137131201", Nonce: "7d8f3e4a",
		}}}
	out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil || out.Response == nil || out.Response.Status != 200 {
		t.Fatalf("send: %s: %v", out.Stage, out.Err)
	}
	if opens.Load() != 0 {
		t.Fatalf("OAuth 1.0 read the multipart body to sign it: %d opens", opens.Load())
	}
	check := <-got
	if !strings.HasPrefix(check.auth, "OAuth ") || !strings.Contains(check.auth, "oauth_signature=") {
		t.Fatalf("Authorization = %q", check.auth)
	}
	if strings.Contains(check.auth, "oauth_body_hash=") {
		t.Fatalf("a body hash was added without the option: %q", check.auth)
	}
	if check.field != "hello" || check.sum != wantSum {
		t.Fatalf("received field %q, file %s; want hello, %s", check.field, check.sum, wantSum)
	}
}

// With the body hash option on, OAuth 1.0 reads the stream and signs its
// SHA-1, as the extension defines for HMAC-SHA1.
func TestOAuth1BodyHashOverStream(t *testing.T) {
	path, _ := largeUpload(t, 1<<20)
	prepared, err := Request{Method: "PUT", URL: "https://example.com/upload", BodyMode: "Binary", BodyFile: path,
		Auth: Auth{Type: AuthOAuth1, OAuth1: OAuth1Auth{
			ConsumerKey: "ck", ConsumerSecret: "cs", SignatureMethod: "HMAC-SHA1",
			Timestamp: "137131201", Nonce: "7d8f3e4a", IncludeBodyHash: true,
		}}}.prepareForSend(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(data)
	want := `oauth_body_hash="` + percentEscape(base64.StdEncoding.EncodeToString(sum[:])) + `"`
	if got := prepared.Get("Authorization"); !strings.Contains(got, want) {
		t.Fatalf("Authorization = %s, want it to contain %s", got, want)
	}
}

func TestOAuth1StreamCannotCarryBodyParameters(t *testing.T) {
	path, _ := largeUpload(t, 1024)
	_, err := Request{Method: "POST", URL: "https://example.com/upload", BodyMode: "Binary", BodyFile: path,
		Auth: Auth{Type: AuthOAuth1, OAuth1: OAuth1Auth{ConsumerKey: "ck", ConsumerSecret: "cs", AddTo: "Body"}}}.prepareForSend(t.Context(), nil)
	if err == nil || !strings.Contains(err.Error(), "streamed body") {
		t.Fatalf("err = %v", err)
	}
}

// Code generation never reads a streamed body; a signature that needs it is
// refused rather than hashed on the window's thread.
func TestPrepareNeverHashesAStream(t *testing.T) {
	path, _ := largeUpload(t, 1<<20)
	opens, _ := countHashReads(t)
	r := Request{Method: "PUT", URL: "https://example.com/key", BodyMode: "Binary", BodyFile: path,
		Auth: Auth{Type: AuthAWS, AWS: AWSAuth{AccessKey: "AK", SecretKey: "secret", Service: "s3"}}}
	if _, err := r.Prepare(nil); err == nil {
		t.Fatal("code generation signed a streamed body")
	}
	r.Auth = Auth{}
	req, err := r.Prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	if req.Stream == nil || opens.Load() != 0 {
		t.Fatalf("Prepare opened the stream %d times", opens.Load())
	}
}

// A redirect replays the body through GetBody but never hashes it again: the
// stream's cache covers both signatures Execute makes.
func TestStreamHashCachedAcrossRedirect(t *testing.T) {
	path, wantSum := largeUpload(t, 5<<20)
	opens, _ := countHashReads(t)
	var mu sync.Mutex
	var bodies, headers []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := fileSum(t, r.Body)
		mu.Lock()
		bodies = append(bodies, sum)
		headers = append(headers, r.Header.Get("X-Amz-Content-Sha256"))
		mu.Unlock()
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	r := Request{Method: "PUT", URL: upstream.URL + "/start", BodyMode: "Binary", BodyFile: path,
		Auth: Auth{Type: AuthAWS, AWS: AWSAuth{AccessKey: "AK", SecretKey: "secret", Service: "s3"}}}
	out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil || out.Response == nil || out.Response.Status != 200 {
		t.Fatalf("redirect: %s: %v", out.Stage, out.Err)
	}
	if opens.Load() != 1 {
		t.Fatalf("hashed the body %d times, want once", opens.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0] != wantSum || bodies[1] != wantSum {
		t.Fatalf("received body hashes %v, want %s twice", bodies, wantSum)
	}
	if headers[0] != wantSum || headers[1] != wantSum {
		t.Fatalf("X-Amz-Content-Sha256 = %v, want %s", headers, wantSum)
	}
}

// A file changed after signing fails before its bytes are sent, and hashing
// again after the change covers the new bytes.
func TestStreamHashInvalidAfterFileChange(t *testing.T) {
	path, _ := largeUpload(t, 4096)
	prepared, err := Request{Method: "PUT", URL: "https://example.com/key", BodyMode: "Binary", BodyFile: path,
		Auth: Auth{Type: AuthAWS, AWS: AWSAuth{AccessKey: "AK", SecretKey: "secret", Service: "s3"}}}.prepareForSend(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	changed := make([]byte, 4096)
	for i := range changed {
		changed[i] = byte(i * 7)
	}
	if err := os.WriteFile(path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := prepared.Stream.Open(); err == nil || !strings.Contains(err.Error(), "changed after the request was signed") {
		t.Fatalf("Open err = %v, want a changed-file refusal", err)
	}
	sum := sha256.Sum256(changed)
	digest, err := prepared.Stream.Hash(t.Context(), sha256.New, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := hex.EncodeToString(digest), hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("rehashed %s, want %s", got, want)
	}
}

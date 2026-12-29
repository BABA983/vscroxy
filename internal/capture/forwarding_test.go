package capture

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/procinfo"
)

func TestOpaqueUpgrade(t *testing.T) {
	for _, protocol := range []string{"SPDY/3.1", "tcp"} {
		t.Run(protocol, func(t *testing.T) {
			origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c, b, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: %s\r\n\r\nready", r.Header.Get("Upgrade"))
				io.CopyN(c, b, 4)
				// Like a piped command: answer only once the input has ended.
				rest, _ := io.ReadAll(b)
				fmt.Fprintf(c, "done:%s", rest)
			}))
			if protocol == "tcp" {
				origin.StartTLS()
			} else {
				origin.Start()
			}
			defer origin.Close()
			s, ca := startServer(t)
			s.SetSSL(SSLConfig{All: true, AllowUntrusted: []string{"127.0.0.1"}})
			client := clientFor(t, s, sslTestRoots(t, ca))
			client.Timeout = 0
			client.Transport.(*http.Transport).ResponseHeaderTimeout = time.Second
			req, err := http.NewRequestWithContext(t.Context(), "POST", origin.URL+"/attach", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", protocol)
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			rw, ok := res.Body.(io.ReadWriter)
			if !ok || res.StatusCode != 101 {
				t.Fatal(res.Status)
			}
			if f := waitFlow(t, s); f.Status != 101 || f.Path != "/attach" {
				t.Fatal(f.Status, f.Path)
			}
			if _, err := io.WriteString(rw, "ping"); err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 9)
			if _, err := io.ReadFull(rw, b); err != nil || string(b) != "readyping" {
				t.Fatal(string(b), err)
			}
			io.WriteString(rw, "last")
			if err := res.Body.(interface{ CloseWrite() error }).CloseWrite(); err != nil {
				t.Fatal(err)
			}
			if rest, err := io.ReadAll(rw); err != nil || string(rest) != "done:last" {
				t.Fatalf("after the client finished sending: %q, %v", rest, err)
			}
		})
	}
}

func TestChunkedResponseBeforeEOF(t *testing.T) {
	release := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprintln(w, "1")
		w.(http.Flusher).Flush()
		<-release
		fmt.Fprintln(w, "2")
	}))
	defer origin.Close()
	defer close(release)
	s, _ := startServer(t)
	client := clientFor(t, s, nil)
	client.Timeout = time.Second
	res, err := client.Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b := make([]byte, 2)
	if _, err := io.ReadFull(res.Body, b); err != nil || string(b) != "1\n" {
		t.Fatal(string(b), err)
	}
	release <- struct{}{}
	rest, err := io.ReadAll(res.Body)
	if err != nil || string(rest) != "2\n" {
		t.Fatal(string(rest), err)
	}
	if f := waitFlow(t, s); f.ResponseBody != "1\n2\n" {
		t.Fatal(f.ResponseBody)
	}
}

func TestPartialOriginResponse(t *testing.T) {
	for _, length := range []string{"12", ""} {
		t.Run("length="+length, func(t *testing.T) {
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if length != "" {
					w.Header().Set("Content-Length", length)
				}
				fmt.Fprint(w, "short")
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			}))
			defer origin.Close()
			s, _ := startServer(t)
			res, err := clientFor(t, s, nil).Get(origin.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, err := io.ReadAll(res.Body)
			f := waitFlow(t, s)
			if res.StatusCode != 200 || string(b) != "short" || err == nil || f.Status != 200 || f.ResponseBody != "short" || f.ResponseBodyError == "" || f.Conn.Error == "" {
				t.Fatalf("client %d %q %v, capture %d %q %q %q", res.StatusCode, b, err, f.Status, f.ResponseBody, f.ResponseBodyError, f.Conn.Error)
			}
		})
	}
}

func TestThrottledPostLength(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Length") != fmt.Sprint(len(b)) || len(r.TransferEncoding) > 0 {
			t.Errorf("%d bytes: length %d, transfer %v", len(b), r.ContentLength, r.TransferEncoding)
		}
	}))
	defer origin.Close()
	s, _ := startServer(t)
	if err := s.SetThrottle(Throttle{UpPerSec: 2048}); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"hi", ""} {
		res, err := clientFor(t, s, nil).Post(origin.URL, "text/plain", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
}

func TestReplayPreservesMissingEncoding(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Values("Accept-Encoding"); v != nil {
			t.Error(v)
		}
		fmt.Fprint(w, "ok")
	}))
	defer origin.Close()
	s, err := New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Even if OS attribution stalls, this process owns the registered dial.
	release := make(chan struct{})
	defer close(release)
	s.lookupBatch = func(endpoints []procinfo.Endpoint) []procinfo.Process {
		<-release
		return make([]procinfo.Process, len(endpoints))
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	_, err = s.Replay(t.Context(), Flow{Method: "GET", URL: origin.URL})
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if row := waitFlow(t, s); row.Process != filepath.Base(exe) || row.ProcessPath != exe {
		t.Error("missing attribution")
	}
}

func TestForwardEarlyHints(t *testing.T) {
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</style.css>; rel=preload")
		w.WriteHeader(103)
		w.Header().Del("Link")
		w.WriteHeader(204)
	}))
	defer origin.Close()
	s, _ := startServer(t)
	hints := make(chan string, 1)
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
		if code == 103 {
			hints <- h.Get("Link")
		}
		return nil
	}})
	req, err := http.NewRequestWithContext(ctx, "GET", origin.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := clientFor(t, s, nil).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 204 || res.Header.Get("Link") != "" {
		t.Fatal(res.Status, res.Header)
	}
	select {
	case link := <-hints:
		if link != "</style.css>; rel=preload" {
			t.Fatal(link)
		}
	default:
		t.Error("no 103")
	}
}

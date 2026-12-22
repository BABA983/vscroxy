package capture

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// An upstream that closes right after an empty answer, such as a sign-in
// redirect, must not take the client's connection with it.
func TestEmptyResponseFromClosingUpstream(t *testing.T) {
	certs := httptest.NewTLSServer(http.NotFoundHandler())
	defer certs.Close()
	s, err := New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.SetSSL(SSLConfig{All: true, AllowUntrusted: []string{"127.0.0.1"}})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	proxyURL := &url.URL{Scheme: "http", Host: s.Addr()}
	client := &http.Client{
		Transport:     &http.Transport{Proxy: http.ProxyURL(proxyURL), TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	for _, answer := range []string{
		"HTTP/1.0 302 Found\r\nLocation: /x\r\nContent-Length: 0\r\n\r\n",
		"HTTP/1.1 302 Found\r\nLocation: /x\r\nContent-Length: 0\r\nConnection: close\r\n\r\n",
		"HTTP/1.1 302 Found\r\nLocation: /x\r\nContent-Length: 0\r\n\r\n", // closes without saying so
		"HTTP/1.1 302 Found\r\nLocation: /x\r\nContent-Length: 2\r\n\r\nhi",
	} {
		for _, scheme := range []string{"http", "https"} {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			address := scheme + "://" + l.Addr().String()
			if scheme == "https" {
				l = tls.NewListener(l, certs.TLS)
			}
			defer l.Close()
			go func() {
				for {
					conn, err := l.Accept()
					if err != nil {
						return
					}
					go func() {
						defer conn.Close()
						if _, err := http.ReadRequest(bufio.NewReader(conn)); err == nil {
							fmt.Fprint(conn, answer)
						}
					}()
				}
			}()
			// The close races with the answer, so one request proves little.
			for i := range 10 {
				client.CloseIdleConnections()
				resp, err := client.Get(address)
				if err != nil {
					t.Errorf("%s, request %d of %q: %v", scheme, i, answer, err)
					break
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/x" {
					t.Errorf("%s: %d %v", scheme, resp.StatusCode, resp.Header)
				}
			}
		}
	}
}

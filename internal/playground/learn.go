package playground

import (
	"bytes"
	"compress/gzip"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func registerLessons(mux *http.ServeMux) {
	mux.HandleFunc("GET /learn/menu", func(w http.ResponseWriter, r *http.Request) {
		age := "60"
		if r.URL.Query().Get("seconds") == "0" {
			age = "0"
		}
		w.Header().Set("Cache-Control", "max-age="+age)
		w.Header().Set("ETag", `"menu-1"`)
		http.ServeContent(w, r, "menu.json", time.Time{}, strings.NewReader(`{"today":"noodles"}`))
	})
	mux.HandleFunc("/learn/cors", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Origin")
		if r.Header.Get("Origin") == "https://shop.example" {
			w.Header().Set("Access-Control-Allow-Origin", "https://shop.example")
		}
		if r.Method == "OPTIONS" {
			w.Header().Set("Access-Control-Allow-Methods", "GET, PUT")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, 200, map[string]int{"stock": 5})
	})
	mux.HandleFunc("GET /learn/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "lesson", Value: "blue", Path: "/learn/cart", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.URL.Query().Get("secure") == "1"})
		w.WriteHeader(http.StatusNoContent)
	})
	for _, path := range []string{"/learn/cart", "/learn/news"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			_, err := r.Cookie("lesson")
			writeJSON(w, 200, map[string]bool{"lessonCookie": err == nil})
		})
	}
	mux.HandleFunc("POST /learn/move/{code}", func(w http.ResponseWriter, r *http.Request) {
		code, _ := strconv.Atoi(r.PathValue("code"))
		switch code {
		case 301, 302, 307, 308:
			http.Redirect(w, r, "/anything", code)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /learn/poem", func(w http.ResponseWriter, r *http.Request) {
		body := bytes.Repeat([]byte("Rain on the roof\n"), 100)
		w.Header().Set("Vary", "Accept-Encoding")
		if r.Header.Get("Accept-Encoding") == "gzip" {
			var buf bytes.Buffer
			z := gzip.NewWriter(&buf)
			_, _ = z.Write(body)
			_ = z.Close()
			body = buf.Bytes()
			w.Header().Set("Content-Encoding", "gzip")
		}
		write(w, "text/plain; charset=utf-8", body)
	})
}

// Each launch gets its own in-memory leaf. Neither the capture CA nor the
// machine's trust settings participate in creating it.
func startLessonTLS() (string, func(), error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", nil, err
	}
	now := time.Now()
	leaf := &x509.Certificate{
		Subject: pkix.Name{CommonName: "Playground"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(1, 0, 0),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		return "", nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /learn/tls", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"version": tls.VersionName(r.TLS.Version), "certificate": leaf.Subject.CommonName, "address": leaf.IPAddresses[0].String()})
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:  log.New(io.Discard, "", 0), // Clients intentionally reject this certificate.
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}},
	}
	go func() { _ = srv.ServeTLS(ln, "", "") }()
	return ln.Addr().String(), func() { _ = srv.Close() }, nil
}

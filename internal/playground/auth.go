package playground

import (
	"cmp"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The demo credentials the Playground collection uses.
const (
	demoUser         = "playground"
	demoPassword     = "secret"
	demoAPIKey       = "playground-key"
	demoClientID     = "playground-client"
	demoClientSecret = "playground-secret"
	digestRealm      = "playground"
	tokenLifetime    = time.Hour
)

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func registerAuth(mux *http.ServeMux) {
	rt := newRoutes(mux)
	rt.handle("/basic-auth/{user}/{pass}", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || !same(user, r.PathValue("user")) || !same(pass, r.PathValue("pass")) {
			w.Header().Set("WWW-Authenticate", `Basic realm="playground"`)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"authenticated": false})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": valid(user)})
	})
	rt.handle("/bearer", func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearer(r)
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, map[string]any{"authenticated": false})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "token": valid(token)})
	})
	rt.handle("/api-key", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case same(r.Header.Get("X-API-Key"), demoAPIKey):
			writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "via": "header"})
		case same(r.URL.Query().Get("api_key"), demoAPIKey):
			writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "via": "query"})
		default:
			writeJSON(w, http.StatusUnauthorized, map[string]any{"authenticated": false, "error": "send X-API-Key: " + demoAPIKey + " or ?api_key=" + demoAPIKey})
		}
	})

	nonceKey := make([]byte, 32)
	rand.Read(nonceKey)
	rt.handle("/digest-auth/{qop}/{user}/{pass}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("qop") != "auth" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "qop must be auth"})
			return
		}
		user := r.PathValue("user")
		if digestValid(r, nonceKey, user, r.PathValue("pass")) {
			writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": valid(user)})
			return
		}
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", qop="auth", algorithm=MD5, nonce="%s", opaque="%s"`,
			digestRealm, newNonce(nonceKey, time.Now()), hex.EncodeToString(nonceKey[:8])))
		writeJSON(w, http.StatusUnauthorized, map[string]any{"authenticated": false})
	})

	tokens := &tokenStore{issued: map[string]issuedToken{}}
	rt.handle("POST /oauth/token", tokens.token)
	rt.handle("/oauth/me", func(w http.ResponseWriter, r *http.Request) {
		token, _ := bearer(r)
		scope, ok := tokens.lookup(token)
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="playground", error="invalid_token"`)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_token"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"sub": demoUser, "scope": scope})
	})
}

func bearer(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	return token, ok && strings.EqualFold(scheme, "Bearer") && token != ""
}

// newNonce is a timestamp signed with key, so the server can check the
// nonces it gave out without remembering them.
func newNonce(key []byte, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(ts))
	return ts + "-" + hex.EncodeToString(mac.Sum(nil)[:16])
}

func nonceFresh(key []byte, nonce string) bool {
	ts, _, ok := strings.Cut(nonce, "-")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if !ok || err != nil {
		return false
	}
	at := time.Unix(sec, 0)
	return hmac.Equal([]byte(nonce), []byte(newNonce(key, at))) && time.Since(at) < 5*time.Minute
}

// digestValid checks an RFC 7616 MD5 answer with qop=auth.
func digestValid(r *http.Request, key []byte, user, pass string) bool {
	scheme, rest, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Digest") {
		return false
	}
	p := digestParams(rest)
	if !strings.EqualFold(cmp.Or(p["algorithm"], "MD5"), "MD5") || p["qop"] != "auth" ||
		p["username"] != user || p["realm"] != digestRealm || p["uri"] != r.URL.RequestURI() ||
		p["nc"] == "" || p["cnonce"] == "" || !nonceFresh(key, p["nonce"]) {
		return false
	}
	h := func(parts ...string) string {
		sum := md5.Sum([]byte(strings.Join(parts, ":")))
		return hex.EncodeToString(sum[:])
	}
	ha1 := h(user, digestRealm, pass)
	ha2 := h(r.Method, p["uri"])
	return same(p["response"], h(ha1, p["nonce"], p["nc"], p["cnonce"], "auth", ha2))
}

// digestParams reads the comma-separated name=value pairs of a Digest
// Authorization header; values may be quoted with backslash escapes.
func digestParams(s string) map[string]string {
	out := map[string]string{}
	for s != "" {
		s = strings.TrimLeft(s, " \t,")
		name, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		name = strings.ToLower(strings.TrimSpace(name))
		rest = strings.TrimLeft(rest, " \t")
		var value strings.Builder
		if strings.HasPrefix(rest, `"`) {
			i := 1
			for ; i < len(rest) && rest[i] != '"'; i++ {
				if rest[i] == '\\' && i+1 < len(rest) {
					i++
				}
				value.WriteByte(rest[i])
			}
			s = rest[min(i+1, len(rest)):]
		} else {
			end := strings.IndexByte(rest, ',')
			if end < 0 {
				end = len(rest)
			}
			value.WriteString(strings.TrimSpace(rest[:end]))
			s = rest[end:]
		}
		out[name] = value.String()
	}
	return out
}

// tokenStore keeps the OAuth 2.0 access tokens /oauth/token issued.
type tokenStore struct {
	mu     sync.Mutex
	issued map[string]issuedToken
}

type issuedToken struct {
	scope   string
	expires time.Time
}

func (s *tokenStore) lookup(token string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.issued[token]
	if !ok || time.Now().After(t.expires) {
		return "", false
	}
	return t.scope, true
}

// token is the RFC 6749 token endpoint for the client_credentials and
// password grants. The client authenticates with a Basic header or in the
// form body.
func (s *tokenStore) token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, description string) {
		writeJSON(w, status, map[string]any{"error": code, "error_description": description})
	}
	if err := r.ParseForm(); err != nil {
		fail(http.StatusBadRequest, "invalid_request", "the body must be application/x-www-form-urlencoded")
		return
	}
	id, secret, basic := r.BasicAuth()
	if basic {
		// RFC 6749 §2.3.1: the Basic credentials are form-encoded first.
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if !same(id, demoClientID) || !same(secret, demoClientSecret) {
		status := http.StatusBadRequest
		if basic { // RFC 6749 §5.2: a client that used the Authorization header gets 401.
			status = http.StatusUnauthorized
			w.Header().Set("WWW-Authenticate", `Basic realm="playground"`)
		}
		fail(status, "invalid_client", "use client_id "+demoClientID+" and client_secret "+demoClientSecret)
		return
	}
	switch grant := r.PostForm.Get("grant_type"); grant {
	case "client_credentials":
	case "password":
		if !same(r.PostForm.Get("username"), demoUser) || !same(r.PostForm.Get("password"), demoPassword) {
			fail(http.StatusBadRequest, "invalid_grant", "wrong username or password")
			return
		}
	case "":
		fail(http.StatusBadRequest, "invalid_request", "grant_type is missing")
		return
	default:
		fail(http.StatusBadRequest, "unsupported_grant_type", "use client_credentials or password")
		return
	}
	scope := valid(cmp.Or(r.PostForm.Get("scope"), "read"))
	token := rand.Text()
	now := time.Now()
	s.mu.Lock()
	for k, t := range s.issued {
		if now.After(t.expires) {
			delete(s.issued, k)
		}
	}
	s.issued[token] = issuedToken{scope: scope, expires: now.Add(tokenLifetime)}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": int(tokenLifetime.Seconds()), "scope": scope})
}

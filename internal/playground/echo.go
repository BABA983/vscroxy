package playground

import (
	"cmp"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// maxBody bounds what an echo reads of a request body.
const maxBody = 10 << 20

// echo is what the echo endpoints answer: the request as the server saw it.
type echo struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Args    map[string]any    `json:"args"`
	Headers map[string]string `json:"headers"`
	Origin  string            `json:"origin"`
	Data    string            `json:"data"`
	JSON    any               `json:"json"`
	Form    map[string]any    `json:"form"`
	Files   map[string]any    `json:"files"`
}

// echoFile describes an uploaded file without its contents.
type echoFile struct {
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

// routes registers handlers and, once per path, an OPTIONS answer and, for
// paths served only for some methods, a 405 answer with Allow. The 405 needs
// its own pattern because playground.go's "/" catch-all would otherwise
// take every other method, and a catch-all "OPTIONS /" would conflict with
// the method-less patterns of the other groups.
type routes struct {
	mux   *http.ServeMux
	paths map[string]*[]string // methods served by each path
}

func newRoutes(mux *http.ServeMux) routes { return routes{mux, map[string]*[]string{}} }

func (rt routes) handle(pattern string, h http.HandlerFunc) {
	rt.mux.HandleFunc(pattern, h)
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = "", pattern
	}
	methods := rt.paths[path]
	if methods == nil {
		methods = &[]string{}
		rt.paths[path] = methods
		rt.mux.HandleFunc("OPTIONS "+path, preflight)
		if method != "" {
			rt.mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
				allow := slices.Clone(*methods)
				if slices.Contains(allow, http.MethodGet) {
					allow = append(allow, http.MethodHead)
				}
				w.Header().Set("Allow", strings.Join(append(allow, http.MethodOptions), ", "))
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": r.Method + " is not allowed here"})
			})
		}
	}
	if method != "" {
		*methods = append(*methods, method)
	}
}

const allowedMethods = "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS"

// preflight answers OPTIONS, including CORS preflight requests.
func preflight(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Allow", allowedMethods)
	h.Set("Access-Control-Allow-Origin", cmp.Or(r.Header.Get("Origin"), "*"))
	h.Set("Access-Control-Allow-Methods", allowedMethods)
	h.Set("Access-Control-Allow-Headers", cmp.Or(r.Header.Get("Access-Control-Request-Headers"), "*"))
	h.Set("Access-Control-Allow-Credentials", "true")
	h.Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

func registerEcho(mux *http.ServeMux) {
	rt := newRoutes(mux)
	answer := func(w http.ResponseWriter, r *http.Request) {
		e, err := echoOf(r)
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "the body is larger than 10 MiB"})
			return
		} else if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, e)
	}
	rt.handle("/anything", answer)
	rt.handle("/anything/{rest...}", answer)
	rt.handle("GET /get", answer) // also HEAD
	rt.handle("POST /post", answer)
	rt.handle("PUT /put", answer)
	rt.handle("PATCH /patch", answer)
	rt.handle("DELETE /delete", answer)

	rt.handle("GET /headers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"headers": echoHeaders(r)})
	})
	rt.handle("/response-headers", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		for name, values := range q {
			if !validHeaderName(name) {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid header name " + strconv.Quote(name)})
				return
			}
			for _, v := range values {
				w.Header().Add(name, strings.Map(func(r rune) rune {
					if r == '\r' || r == '\n' {
						return ' '
					}
					return r
				}, v))
			}
		}
		writeJSON(w, http.StatusOK, flatten(q))
	})
	rt.handle("/status/{code}", func(w http.ResponseWriter, r *http.Request) {
		code, err := strconv.Atoi(r.PathValue("code"))
		if err != nil || code < 200 || code > 599 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "status must be a number from 200 to 599"})
			return
		}
		switch {
		case code >= 300 && code < 400:
			w.Header().Set("Location", "/get")
		case code == http.StatusUnauthorized:
			w.Header().Set("WWW-Authenticate", `Basic realm="playground"`)
		case code == http.StatusTooManyRequests:
			w.Header().Set("Retry-After", "1")
		}
		if code == http.StatusNoContent || code == http.StatusNotModified {
			w.WriteHeader(code)
			return
		}
		writeJSON(w, code, map[string]any{"status": code, "text": http.StatusText(code)})
	})
	rt.handle("/delay/{seconds}", func(w http.ResponseWriter, r *http.Request) {
		s, err := strconv.ParseFloat(r.PathValue("seconds"), 64)
		if err != nil || s < 0 || s > 10 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "delay must be 0 to 10 seconds"})
			return
		}
		if !sleep(r, time.Duration(s*float64(time.Second))) {
			return
		}
		answer(w, r)
	})
	rt.handle("/redirect/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 1 || n > 10 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "n must be 1 to 10"})
			return
		}
		next := "/get"
		if n > 1 {
			next = "/redirect/" + strconv.Itoa(n-1)
		}
		http.Redirect(w, r, next, http.StatusFound)
	})
	rt.handle("/redirect-to", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		status := http.StatusFound
		if s := q.Get("status_code"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 300 || n > 399 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "status_code must be a 3xx status"})
				return
			}
			status = n
		}
		target, err := url.Parse(q.Get("url"))
		if err != nil || q.Get("url") == "" || !localTarget(target) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "url must be a relative path or a loopback URL"})
			return
		}
		w.Header().Set("Location", target.String())
		w.WriteHeader(status)
	})

	rt.handle("GET /cookies", func(w http.ResponseWriter, r *http.Request) {
		cookies := map[string]string{}
		for _, c := range r.Cookies() {
			cookies[c.Name] = c.Value
		}
		writeJSON(w, http.StatusOK, map[string]any{"cookies": cookies})
	})
	rt.handle("GET /cookies/set", func(w http.ResponseWriter, r *http.Request) {
		for name, values := range r.URL.Query() {
			c := &http.Cookie{Name: name, Value: values[0], Path: "/"}
			if c.Valid() != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid cookie " + strconv.Quote(name)})
				return
			}
			http.SetCookie(w, c)
		}
		http.Redirect(w, r, "/cookies", http.StatusFound)
	})
	rt.handle("GET /cookies/delete", func(w http.ResponseWriter, r *http.Request) {
		for name := range r.URL.Query() {
			http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(0, 0)})
		}
		http.Redirect(w, r, "/cookies", http.StatusFound)
	})

	rt.handle("GET /ip", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"origin": origin(r)})
	})
	rt.handle("GET /uuid", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"uuid": uuid.NewString()})
	})
	rt.handle("GET /time", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		writeJSON(w, http.StatusOK, map[string]any{"now": now.Format(time.RFC3339), "unix": now.Unix()})
	})
	rt.handle("GET /user-agent", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"user-agent": valid(r.UserAgent())})
	})
}

// sleep waits d unless the client leaves first; it reports whether the
// whole delay passed.
func sleep(r *http.Request, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.Context().Done():
		return false
	}
}

// localTarget allows relative references and absolute URLs on loopback, so
// /redirect-to cannot send a client anywhere else.
func localTarget(u *url.URL) bool {
	if u.Scheme == "" && u.Host == "" && u.Opaque == "" {
		return true
	}
	switch u.Scheme {
	case "http", "https", "ws", "wss":
	default:
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range []byte(name) {
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`"(),/:;<=>?@[\]{}`, c) >= 0 {
			return false
		}
	}
	return true
}

// valid makes s valid UTF-8, which JSON strings must be.
func valid(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

// flatten turns repeated values into an array and single ones into a string.
func flatten(values map[string][]string) map[string]any {
	out := make(map[string]any, len(values))
	for k, vs := range values {
		if len(vs) == 1 {
			out[valid(k)] = valid(vs[0])
			continue
		}
		list := make([]string, len(vs))
		for i, v := range vs {
			list[i] = valid(v)
		}
		out[valid(k)] = list
	}
	return out
}

func echoHeaders(r *http.Request) map[string]string {
	out := map[string]string{"Host": valid(r.Host)}
	for k, vs := range r.Header {
		out[k] = valid(strings.Join(vs, ", "))
	}
	return out
}

func origin(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func requestURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return valid(scheme + "://" + r.Host + r.URL.RequestURI())
}

// echoOf reads r's body and describes r. Form and multipart bodies fill
// form and files; a JSON body (a JSON media type, or none, and parsable)
// fills json; anything else is data, base64 in a data URL when not text.
func echoOf(r *http.Request) (echo, error) {
	e := echo{
		Method:  r.Method,
		URL:     requestURL(r),
		Args:    flatten(r.URL.Query()),
		Headers: echoHeaders(r),
		Origin:  origin(r),
		Form:    map[string]any{},
		Files:   map[string]any{},
	}
	r.Body = http.MaxBytesReader(nil, r.Body, maxBody)
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch media {
	case "multipart/form-data":
		if err := r.ParseMultipartForm(maxBody); err != nil {
			return e, err
		}
		e.Form = flatten(r.MultipartForm.Value)
		for field, headers := range r.MultipartForm.File {
			files := make([]echoFile, len(headers))
			for i, fh := range headers {
				files[i] = echoFile{Filename: valid(fh.Filename), ContentType: valid(fh.Header.Get("Content-Type")), Size: fh.Size}
			}
			if len(files) == 1 {
				e.Files[valid(field)] = files[0]
			} else {
				e.Files[valid(field)] = files
			}
		}
		return e, nil
	case "application/x-www-form-urlencoded":
		if err := r.ParseForm(); err != nil {
			return e, err
		}
		e.Form = flatten(r.PostForm)
		return e, nil
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return e, err
	}
	if len(body) == 0 {
		return e, nil
	}
	jsonType := media == "" || media == "application/json" || strings.HasSuffix(media, "+json")
	var v any
	if jsonType && json.Unmarshal(body, &v) == nil {
		e.JSON = v
		return e, nil
	}
	if utf8.Valid(body) {
		e.Data = string(body)
	} else {
		e.Data = "data:application/octet-stream;base64," + base64.StdEncoding.EncodeToString(body)
	}
	return e, nil
}

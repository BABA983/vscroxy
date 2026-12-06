package playground

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type user struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// userInput is a POST, PUT or PATCH body; nil fields were not sent.
type userInput struct {
	Name  *string `json:"name"`
	Email *string `json:"email"`
	Role  *string `json:"role"`
}

type userStore struct {
	mu    sync.Mutex
	users []user // by ID
	next  int
}

func registerUsers(mux *http.ServeMux) {
	s := &userStore{users: []user{
		{1, "Ada Lovelace", "ada@example.com", "admin"},
		{2, "Grace Hopper", "grace@example.com", "editor"},
		{3, "Linus Torvalds", "linus@example.com", "viewer"},
	}, next: 4}
	rt := newRoutes(mux)
	rt.handle("GET /users", s.list)
	rt.handle("POST /users", s.create)
	rt.handle("GET /users/{id}", s.get)
	rt.handle("PUT /users/{id}", s.update)
	rt.handle("PATCH /users/{id}", s.update)
	rt.handle("DELETE /users/{id}", s.remove)
}

func (s *userStore) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, limit := 1, 10
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "page must be 1 or more"})
			return
		}
		page = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "limit must be 1 to 100"})
			return
		}
		limit = n
	}
	role := q.Get("role")
	s.mu.Lock()
	var matching []user
	for _, u := range s.users {
		if role == "" || strings.EqualFold(u.Role, role) {
			matching = append(matching, u)
		}
	}
	s.mu.Unlock()
	total := len(matching)
	start := min((page-1)*limit, total)
	data := matching[start:min(start+limit, total)]
	if data == nil {
		data = []user{}
	}
	last := max(1, (total+limit-1)/limit)
	link := func(p int, rel string) string {
		v := strings.Builder{}
		fmt.Fprintf(&v, "</users?page=%d&limit=%d", p, limit)
		if role != "" {
			v.WriteString("&role=" + url.QueryEscape(role))
		}
		v.WriteString(`>; rel="` + rel + `"`)
		return v.String()
	}
	links := []string{link(1, "first")}
	if page > 1 {
		links = append(links, link(min(page-1, last), "prev"))
	}
	if page < last {
		links = append(links, link(page+1, "next"))
	}
	links = append(links, link(last, "last"))
	w.Header().Set("Link", strings.Join(links, ", "))
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	writeJSON(w, http.StatusOK, map[string]any{"data": data, "page": page, "limit": limit, "total": total})
}

// find returns the index of the user r's {id} names, or answers 404.
func (s *userStore) find(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	i := slices.IndexFunc(s.users, func(u user) bool { return u.ID == id })
	if err != nil || i < 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "user not found"})
		return 0, false
	}
	return i, true
}

func (s *userStore) get(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	i, ok := s.find(w, r)
	var u user
	if ok {
		u = s.users[i]
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	body, _ := json.Marshal(u)
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if inm := r.Header.Get("If-None-Match"); inm != "" {
		for tag := range strings.SplitSeq(inm, ",") {
			tag = strings.TrimPrefix(strings.TrimSpace(tag), "W/")
			if tag == etag || tag == "*" {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, u)
}

// decodeUser reads a userInput, or answers 400.
func decodeUser(w http.ResponseWriter, r *http.Request) (userInput, bool) {
	var in userInput
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.UnmarshalRead(r.Body, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the body must be a JSON object: " + err.Error()})
		return in, false
	}
	return in, true
}

// validate answers 422 when u lacks a name or a valid email.
func validate(w http.ResponseWriter, u user) bool {
	fields := map[string]string{}
	if strings.TrimSpace(u.Name) == "" {
		fields["name"] = "name is required"
	}
	switch {
	case strings.TrimSpace(u.Email) == "":
		fields["email"] = "email is required"
	case !strings.Contains(u.Email, "@"):
		fields["email"] = "email must contain @"
	}
	if len(fields) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "validation failed", "fields": fields})
		return false
	}
	return true
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *userStore) create(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeUser(w, r)
	if !ok {
		return
	}
	u := user{Name: deref(in.Name), Email: deref(in.Email), Role: cmp.Or(deref(in.Role), "viewer")}
	if !validate(w, u) {
		return
	}
	s.mu.Lock()
	u.ID = s.next
	s.next++
	s.users = append(s.users, u)
	s.mu.Unlock()
	w.Header().Set("Location", "/users/"+strconv.Itoa(u.ID))
	writeJSON(w, http.StatusCreated, u)
}

// update is PUT, which replaces the user, and PATCH, which changes only the
// fields sent.
func (s *userStore) update(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeUser(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.find(w, r)
	if !ok {
		return
	}
	u := s.users[i]
	if r.Method == http.MethodPut {
		u = user{ID: u.ID, Name: deref(in.Name), Email: deref(in.Email), Role: cmp.Or(deref(in.Role), "viewer")}
	} else {
		if in.Name != nil {
			u.Name = *in.Name
		}
		if in.Email != nil {
			u.Email = *in.Email
		}
		u.Role = cmp.Or(deref(in.Role), u.Role)
	}
	if !validate(w, u) {
		return
	}
	s.users[i] = u
	writeJSON(w, http.StatusOK, u)
}

func (s *userStore) remove(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.find(w, r)
	if !ok {
		return
	}
	s.users = slices.Delete(s.users, i, i+1)
	w.WriteHeader(http.StatusNoContent)
}

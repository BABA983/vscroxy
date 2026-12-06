package playground

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/validator"
)

// GraphQLSchema is the SDL of /graphql, saved with each GraphQL request so the
// editor completes without introspection.
const GraphQLSchema = `"""The playground's read operations."""
type Query {
  """Greets name."""
  hello(name: String = "world"): String!
  """Every user, or those with role."""
  users(role: Role): [User!]!
  """One user, or null when there is none with id."""
  user(id: ID!): User
  """The first limit posts."""
  posts(limit: Int = 10): [Post!]!
  """One post, or null when there is none with id."""
  post(id: ID!): Post
}

type Mutation {
  createPost(input: CreatePostInput!): Post!
  """Adds a like; an unknown id is an error with a path."""
  likePost(id: ID!): Post
}

type Subscription {
  """Counts down from from to 0, one number a second, then completes."""
  countdown(from: Int = 5): Int!
  """Each post likePost likes, until you unsubscribe."""
  postLiked: Post!
}

enum Role {
  ADMIN
  EDITOR
  VIEWER
}

type User {
  id: ID!
  name: String!
  email: String!
  role: Role!
  posts: [Post!]!
}

type Post {
  id: ID!
  title: String!
  body: String!
  likes: Int!
  author: User!
}

input CreatePostInput {
  title: String!
  body: String!
  authorId: ID!
}
`

var gqlSchema = gqlparser.MustLoadSchema(&ast.Source{Name: "playground.graphql", Input: GraphQLSchema})

type gqlUser struct{ ID, Name, Email, Role string }

type gqlPost struct {
	ID, Title, Body, AuthorID string
	Likes                     int
}

// gqlStore is the blog behind /graphql. Users are fixed; posts can be added
// and liked, and every like reaches the postLiked subscribers.
type gqlStore struct {
	mu       sync.Mutex
	posts    []gqlPost
	next     int
	watchers map[chan gqlPost]struct{}
}

var gqlUsers = []gqlUser{
	{"1", "Ada Lovelace", "ada@example.com", "ADMIN"},
	{"2", "Grace Hopper", "grace@example.com", "EDITOR"},
	{"3", "Linus Torvalds", "linus@example.com", "VIEWER"},
}

func newGQLStore() *gqlStore {
	return &gqlStore{next: 5, watchers: map[chan gqlPost]struct{}{}, posts: []gqlPost{
		{"1", "Notes on the Analytical Engine", "The engine might compose elaborate pieces of music.", "1", 42},
		{"2", "Compilers for everyone", "Programs should read like English.", "2", 17},
		{"3", "Just a hobby", "Won't be big and professional like gnu.", "3", 8},
		{"4", "Bernoulli numbers, step by step", "Note G walks through the computation.", "1", 5},
	}}
}

func gqlUserByID(id string) any {
	for _, u := range gqlUsers {
		if u.ID == id {
			return u
		}
	}
	return nil
}

func (s *gqlStore) post(id string) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.posts {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func (s *gqlStore) list(limit int, author string) []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []any
	for _, p := range s.posts {
		if len(out) == limit {
			break
		}
		if author == "" || p.AuthorID == author {
			out = append(out, p)
		}
	}
	return out
}

func (s *gqlStore) create(title, body, author string) gqlPost {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := gqlPost{ID: strconv.Itoa(s.next), Title: title, Body: body, AuthorID: author}
	s.next++
	s.posts = append(s.posts, p)
	return p
}

func (s *gqlStore) like(id string) (gqlPost, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.posts {
		if s.posts[i].ID == id {
			s.posts[i].Likes++
			for ch := range s.watchers {
				select {
				case ch <- s.posts[i]:
				default: // A subscriber that is not keeping up misses a like.
				}
			}
			return s.posts[i], true
		}
	}
	return gqlPost{}, false
}

func (s *gqlStore) watch() (<-chan gqlPost, func()) {
	ch := make(chan gqlPost, 16)
	s.mu.Lock()
	s.watchers[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.watchers, ch)
		s.mu.Unlock()
	}
}

// gqlObject is a response object; it keeps the field order of the query.
type gqlObject []gqlEntry

type gqlEntry struct {
	key   string
	value any
}

func (o gqlObject) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, e := range o {
		if err := enc.WriteToken(jsontext.String(e.key)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, e.value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

type gqlError struct {
	Message   string        `json:"message"`
	Locations []gqlLocation `json:"locations,omitempty"`
	Path      []any         `json:"path,omitempty"`
}

type gqlLocation struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

func gqlErrorOf(err *gqlerror.Error) gqlError {
	out := gqlError{Message: err.Message, Path: gqlPath(err.Path)}
	for _, l := range err.Locations {
		out.Locations = append(out.Locations, gqlLocation{l.Line, l.Column})
	}
	return out
}

func gqlPath(path ast.Path) []any {
	var out []any
	for _, p := range path {
		switch p := p.(type) {
		case ast.PathName:
			out = append(out, string(p))
		case ast.PathIndex:
			out = append(out, int(p))
		}
	}
	return out
}

func gqlErrors(errs ...gqlError) gqlObject {
	return gqlObject{{"errors", errs}}
}

type gqlRequest struct {
	Query         string         `json:"query"`
	OperationName string         `json:"operationName"`
	Variables     map[string]any `json:"variables"`
}

type graphqlServer struct {
	ctx   context.Context
	store *gqlStore
}

func graphqlHandler(ctx context.Context) http.Handler {
	return &graphqlServer{ctx: ctx, store: newGQLStore()}
}

func (g *graphqlServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if websocket.IsWebSocketUpgrade(r) {
		g.serveWebSocket(w, r)
		return
	}
	var req gqlRequest
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		req.Query, req.OperationName = q.Get("query"), q.Get("operationName")
		if v := q.Get("variables"); v != "" {
			if err := json.Unmarshal([]byte(v), &req.Variables); err != nil {
				writeJSON(w, http.StatusBadRequest, gqlErrors(gqlError{Message: "variables must be a JSON object"}))
				return
			}
		}
	case http.MethodPost:
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err == nil {
			err = json.Unmarshal(data, &req)
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, gqlErrors(gqlError{Message: "the body must be a JSON object with query, operationName and variables"}))
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST, OPTIONS")
		writeJSON(w, http.StatusMethodNotAllowed, gqlErrors(gqlError{Message: "use GET or POST"}))
		return
	}
	e, op, errs := g.prepare(req)
	if errs != nil {
		writeJSON(w, http.StatusOK, gqlErrors(errs...))
		return
	}
	switch {
	case op.Operation == ast.Subscription:
		writeJSON(w, http.StatusOK, gqlErrors(gqlError{Message: "subscriptions run over WebSocket: choose graphql-transport-ws or graphql-ws"}))
	case op.Operation == ast.Mutation && r.Method == http.MethodGet:
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, gqlErrors(gqlError{Message: "mutations must use POST"}))
	default:
		writeJSON(w, http.StatusOK, e.run(op, nil))
	}
}

// prepare parses, validates and coerces one request. Errors here mean the
// operation does not run, so the answer has no data.
func (g *graphqlServer) prepare(req gqlRequest) (*gqlExec, *ast.OperationDefinition, []gqlError) {
	if strings.TrimSpace(req.Query) == "" {
		return nil, nil, []gqlError{{Message: "query is required"}}
	}
	doc, list := gqlparser.LoadQuery(gqlSchema, req.Query)
	if len(list) > 0 {
		errs := make([]gqlError, 0, len(list))
		for _, err := range list {
			errs = append(errs, gqlErrorOf(err))
		}
		return nil, nil, errs
	}
	op := doc.Operations.ForName(req.OperationName)
	if op == nil {
		if req.OperationName == "" {
			return nil, nil, []gqlError{{Message: "the document has several operations: set operationName"}}
		}
		return nil, nil, []gqlError{{Message: fmt.Sprintf("no operation named %q", req.OperationName)}}
	}
	vars, err := validator.VariableValues(gqlSchema, op, req.Variables)
	if err != nil {
		if e, ok := errors.AsType[*gqlerror.Error](err); ok {
			return nil, nil, []gqlError{gqlErrorOf(e)}
		}
		return nil, nil, []gqlError{{Message: err.Error()}}
	}
	return &gqlExec{store: g.store, vars: vars}, op, nil
}

// gqlExec runs one validated operation with its coerced variables.
type gqlExec struct {
	store  *gqlStore
	vars   map[string]any
	errors []gqlError
}

// run executes op's selection set on root and builds the response.
func (e *gqlExec) run(op *ast.OperationDefinition, root any) gqlObject {
	e.errors = nil
	typ := gqlSchema.Query
	switch op.Operation {
	case ast.Mutation:
		typ = gqlSchema.Mutation
	case ast.Subscription:
		typ = gqlSchema.Subscription
	}
	var data any
	if obj, ok := e.selection(typ, op.SelectionSet, root, nil); ok {
		data = obj
	}
	out := gqlObject{}
	if len(e.errors) > 0 {
		out = append(out, gqlEntry{"errors", e.errors})
	}
	return append(out, gqlEntry{"data", data})
}

type gqlCollected struct {
	key    string
	fields []*ast.Field
}

// collect groups the fields of set that apply to typ by response key, through
// fragments and @skip/@include, as the spec's CollectFields does.
func (e *gqlExec) collect(typ *ast.Definition, set ast.SelectionSet, out []gqlCollected, visited map[string]bool) []gqlCollected {
	for _, sel := range set {
		switch sel := sel.(type) {
		case *ast.Field:
			if e.skipped(sel.Directives) {
				continue
			}
			key := cmp.Or(sel.Alias, sel.Name)
			if i := slices.IndexFunc(out, func(c gqlCollected) bool { return c.key == key }); i >= 0 {
				out[i].fields = append(out[i].fields, sel)
			} else {
				out = append(out, gqlCollected{key, []*ast.Field{sel}})
			}
		case *ast.InlineFragment:
			if e.skipped(sel.Directives) || sel.TypeCondition != "" && sel.TypeCondition != typ.Name {
				continue
			}
			out = e.collect(typ, sel.SelectionSet, out, visited)
		case *ast.FragmentSpread:
			if e.skipped(sel.Directives) || visited[sel.Name] || sel.Definition == nil || sel.Definition.TypeCondition != typ.Name {
				continue
			}
			visited[sel.Name] = true
			out = e.collect(typ, sel.Definition.SelectionSet, out, visited)
		}
	}
	return out
}

func (e *gqlExec) skipped(directives ast.DirectiveList) bool {
	if d := directives.ForName("skip"); d != nil && d.ArgumentMap(e.vars)["if"] == true {
		return true
	}
	if d := directives.ForName("include"); d != nil && d.ArgumentMap(e.vars)["if"] != true {
		return true
	}
	return false
}

// selection resolves set on parent. ok is false when a non-null field failed,
// so the object itself becomes null.
func (e *gqlExec) selection(typ *ast.Definition, set ast.SelectionSet, parent any, path []any) (any, bool) {
	obj := gqlObject{}
	for _, c := range e.collect(typ, set, nil, map[string]bool{}) {
		f := c.fields[0]
		if f.Name == "__typename" {
			obj = append(obj, gqlEntry{c.key, typ.Name})
			continue
		}
		fieldPath := append(slices.Clip(path), c.key)
		raw, err := e.resolve(typ.Name, parent, f.Name, f.ArgumentMap(e.vars))
		if err != nil {
			e.errors = append(e.errors, gqlError{Message: err.Error(), Locations: []gqlLocation{{f.Position.Line, f.Position.Column}}, Path: fieldPath})
			if f.Definition.Type.NonNull {
				return nil, false
			}
			obj = append(obj, gqlEntry{c.key, nil})
			continue
		}
		var sub ast.SelectionSet
		for _, same := range c.fields {
			sub = append(sub, same.SelectionSet...)
		}
		value, ok := e.complete(f, f.Definition.Type, sub, raw, fieldPath)
		if !ok {
			return nil, false
		}
		obj = append(obj, gqlEntry{c.key, value})
	}
	return obj, true
}

// complete turns a resolved value into its response shape. ok is false when a
// null must propagate to the nearest nullable parent.
func (e *gqlExec) complete(f *ast.Field, t *ast.Type, set ast.SelectionSet, raw any, path []any) (any, bool) {
	if !t.NonNull {
		v, ok := e.completeNullable(f, t, set, raw, path)
		if !ok {
			return nil, true
		}
		return v, true
	}
	v, ok := e.completeNullable(f, &ast.Type{NamedType: t.NamedType, Elem: t.Elem}, set, raw, path)
	if !ok {
		return nil, false
	}
	if v == nil {
		e.errors = append(e.errors, gqlError{Message: "Cannot return null for non-nullable field " + f.Name, Locations: []gqlLocation{{f.Position.Line, f.Position.Column}}, Path: path})
		return nil, false
	}
	return v, true
}

func (e *gqlExec) completeNullable(f *ast.Field, t *ast.Type, set ast.SelectionSet, raw any, path []any) (any, bool) {
	if raw == nil {
		return nil, true
	}
	if t.Elem != nil {
		items, _ := raw.([]any)
		out := make([]any, len(items))
		for i, item := range items {
			v, ok := e.complete(f, t.Elem, set, item, append(slices.Clip(path), i))
			if !ok {
				return nil, false
			}
			out[i] = v
		}
		return out, true
	}
	def := gqlSchema.Types[t.NamedType]
	if def.IsLeafType() {
		return raw, true
	}
	return e.selection(def, set, raw, path)
}

// resolve is the resolver of every field: the blog's, the subscription
// events' and introspection's.
func (e *gqlExec) resolve(typ string, parent any, field string, args map[string]any) (any, error) {
	if strings.HasPrefix(typ, "__") || strings.HasPrefix(field, "__") {
		return gqlIntrospect(typ, parent, field, args), nil
	}
	switch parent := parent.(type) {
	case gqlUser:
		switch field {
		case "id":
			return parent.ID, nil
		case "name":
			return parent.Name, nil
		case "email":
			return parent.Email, nil
		case "role":
			return parent.Role, nil
		case "posts":
			return e.store.list(-1, parent.ID), nil
		}
	case gqlPost:
		switch field {
		case "id":
			return parent.ID, nil
		case "title":
			return parent.Title, nil
		case "body":
			return parent.Body, nil
		case "likes":
			return parent.Likes, nil
		case "author":
			return gqlUserByID(parent.AuthorID), nil
		}
	case map[string]any: // a subscription event
		return parent[field], nil
	}
	switch typ + "." + field {
	case "Query.hello":
		return fmt.Sprintf("Hello, %v!", args["name"]), nil
	case "Query.users":
		var out []any
		for _, u := range gqlUsers {
			if role, ok := args["role"].(string); !ok || u.Role == role {
				out = append(out, u)
			}
		}
		return out, nil
	case "Query.user":
		return gqlUserByID(fmt.Sprint(args["id"])), nil
	case "Query.posts":
		return e.store.list(max(0, gqlInt(args["limit"])), ""), nil
	case "Query.post":
		return e.store.post(fmt.Sprint(args["id"])), nil
	case "Mutation.createPost":
		input, _ := args["input"].(map[string]any)
		author := fmt.Sprint(input["authorId"])
		if gqlUserByID(author) == nil {
			return nil, fmt.Errorf("user %s not found", author)
		}
		return e.store.create(fmt.Sprint(input["title"]), fmt.Sprint(input["body"]), author), nil
	case "Mutation.likePost":
		p, ok := e.store.like(fmt.Sprint(args["id"]))
		if !ok {
			return nil, errors.New("post not found")
		}
		return p, nil
	}
	return nil, fmt.Errorf("no resolver for %s.%s", typ, field)
}

func gqlInt(v any) int {
	switch v := v.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

// gqlIntrospect answers __schema, __type and the fields of the
// introspection types from the parsed schema.
func gqlIntrospect(typ string, parent any, field string, args map[string]any) any {
	named := func(def *ast.Definition) any {
		if def == nil {
			return nil
		}
		return &ast.Type{NamedType: def.Name}
	}
	text := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	deprecated := func(directives ast.DirectiveList) (bool, any) {
		d := directives.ForName("deprecated")
		if d == nil {
			return false, nil
		}
		if r := d.Arguments.ForName("reason"); r != nil {
			return true, r.Value.Raw
		}
		return true, "No longer supported"
	}
	switch typ + "." + field {
	case "Query.__schema":
		return gqlSchema
	case "Query.__type":
		return named(gqlSchema.Types[fmt.Sprint(args["name"])])
	}
	switch p := parent.(type) {
	case *ast.Schema:
		switch field {
		case "description":
			return text(p.Description)
		case "types":
			var out []any
			for _, name := range slices.Sorted(func(yield func(string) bool) {
				for name := range p.Types {
					if !yield(name) {
						return
					}
				}
			}) {
				out = append(out, &ast.Type{NamedType: name})
			}
			return out
		case "queryType":
			return named(p.Query)
		case "mutationType":
			return named(p.Mutation)
		case "subscriptionType":
			return named(p.Subscription)
		case "directives":
			var out []any
			for _, d := range slices.SortedFunc(func(yield func(*ast.DirectiveDefinition) bool) {
				for _, d := range p.Directives {
					if !yield(d) {
						return
					}
				}
			}, func(a, b *ast.DirectiveDefinition) int { return strings.Compare(a.Name, b.Name) }) {
				out = append(out, d)
			}
			return out
		}
	case *ast.Type:
		switch {
		case p.NonNull:
			switch field {
			case "kind":
				return "NON_NULL"
			case "ofType":
				return &ast.Type{NamedType: p.NamedType, Elem: p.Elem}
			}
			return nil
		case p.Elem != nil:
			switch field {
			case "kind":
				return "LIST"
			case "ofType":
				return p.Elem
			}
			return nil
		}
		def := gqlSchema.Types[p.NamedType]
		all := args["includeDeprecated"] == true
		switch field {
		case "kind":
			return map[ast.DefinitionKind]string{ast.Scalar: "SCALAR", ast.Object: "OBJECT", ast.Interface: "INTERFACE", ast.Union: "UNION", ast.Enum: "ENUM", ast.InputObject: "INPUT_OBJECT"}[def.Kind]
		case "name":
			return def.Name
		case "description":
			return text(def.Description)
		case "fields":
			if def.Kind != ast.Object && def.Kind != ast.Interface {
				return nil
			}
			out := []any{}
			for _, f := range def.Fields {
				if dep, _ := deprecated(f.Directives); !strings.HasPrefix(f.Name, "__") && (all || !dep) {
					out = append(out, f)
				}
			}
			return out
		case "interfaces":
			if def.Kind != ast.Object && def.Kind != ast.Interface {
				return nil
			}
			out := []any{}
			for _, name := range def.Interfaces {
				out = append(out, &ast.Type{NamedType: name})
			}
			return out
		case "possibleTypes":
			if def.Kind != ast.Interface && def.Kind != ast.Union {
				return nil
			}
			out := []any{}
			for _, d := range gqlSchema.PossibleTypes[def.Name] {
				out = append(out, named(d))
			}
			return out
		case "enumValues":
			if def.Kind != ast.Enum {
				return nil
			}
			out := []any{}
			for _, v := range def.EnumValues {
				if dep, _ := deprecated(v.Directives); all || !dep {
					out = append(out, v)
				}
			}
			return out
		case "inputFields":
			if def.Kind != ast.InputObject {
				return nil
			}
			out := []any{}
			for _, f := range def.Fields {
				out = append(out, &ast.ArgumentDefinition{Name: f.Name, Description: f.Description, DefaultValue: f.DefaultValue, Type: f.Type, Directives: f.Directives})
			}
			return out
		case "isOneOf":
			if def.Kind != ast.InputObject {
				return nil
			}
			return def.Directives.ForName("oneOf") != nil
		}
		return nil
	case *ast.FieldDefinition:
		switch field {
		case "name":
			return p.Name
		case "description":
			return text(p.Description)
		case "args":
			out := []any{}
			for _, a := range p.Arguments {
				out = append(out, a)
			}
			return out
		case "type":
			return p.Type
		case "isDeprecated":
			dep, _ := deprecated(p.Directives)
			return dep
		case "deprecationReason":
			_, reason := deprecated(p.Directives)
			return reason
		}
	case *ast.ArgumentDefinition:
		switch field {
		case "name":
			return p.Name
		case "description":
			return text(p.Description)
		case "type":
			return p.Type
		case "defaultValue":
			if p.DefaultValue == nil {
				return nil
			}
			return p.DefaultValue.String()
		case "isDeprecated":
			dep, _ := deprecated(p.Directives)
			return dep
		case "deprecationReason":
			_, reason := deprecated(p.Directives)
			return reason
		}
	case *ast.EnumValueDefinition:
		switch field {
		case "name":
			return p.Name
		case "description":
			return text(p.Description)
		case "isDeprecated":
			dep, _ := deprecated(p.Directives)
			return dep
		case "deprecationReason":
			_, reason := deprecated(p.Directives)
			return reason
		}
	case *ast.DirectiveDefinition:
		switch field {
		case "name":
			return p.Name
		case "description":
			return text(p.Description)
		case "locations":
			out := []any{}
			for _, l := range p.Locations {
				out = append(out, string(l))
			}
			return out
		case "args":
			out := []any{}
			for _, a := range p.Arguments {
				out = append(out, a)
			}
			return out
		case "isRepeatable":
			return p.IsRepeatable
		}
	}
	return nil
}

var gqlUpgrader = websocket.Upgrader{
	Subprotocols: []string{"graphql-transport-ws", "graphql-ws"},
	CheckOrigin:  func(*http.Request) bool { return true },
}

// serveWebSocket speaks graphql-transport-ws, or the legacy graphql-ws
// (subscriptions-transport-ws) when the client asks for it. Queries and
// mutations work too: one result, then complete.
func (g *graphqlServer) serveWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := gqlUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	legacy := conn.Subprotocol() == "graphql-ws"
	ctx, cancel := context.WithCancel(g.ctx)
	var wg sync.WaitGroup
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer func() {
		cancel()
		wg.Wait()
		stop()
		conn.Close()
	}()
	var writeMu sync.Mutex
	send := func(v any) error {
		data, err := json.Marshal(v)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteMessage(websocket.TextMessage, data)
	}
	closeWith := func(code int, reason string) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
	}
	var subsMu sync.Mutex
	subs := map[string]context.CancelFunc{}
	acked := false
	conn.SetReadLimit(1 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			if !acked && isTimeout(err) {
				closeWith(4408, "Connection initialisation timeout")
			}
			return
		}
		var msg struct {
			ID      string         `json:"id"`
			Type    string         `json:"type"`
			Payload jsontext.Value `json:"payload"`
		}
		if json.Unmarshal(data, &msg) != nil {
			closeWith(4400, "Invalid message received")
			return
		}
		switch msg.Type {
		case "connection_init":
			if acked {
				closeWith(4429, "Too many initialisation requests")
				return
			}
			acked = true
			_ = conn.SetReadDeadline(time.Time{})
			if send(map[string]any{"type": "connection_ack"}) != nil {
				return
			}
		case "ping":
			if !legacy && send(map[string]any{"type": "pong"}) != nil {
				return
			}
		case "pong":
		case "connection_terminate":
			return
		case "subscribe", "start":
			if msg.Type == "subscribe" == legacy || msg.ID == "" {
				closeWith(4400, "Invalid message received")
				return
			}
			if !acked {
				closeWith(4401, "Unauthorized")
				return
			}
			var req gqlRequest
			if json.Unmarshal(msg.Payload, &req) != nil {
				closeWith(4400, "Invalid subscribe payload")
				return
			}
			subsMu.Lock()
			if subs[msg.ID] != nil {
				subsMu.Unlock()
				closeWith(4409, "Subscriber for "+msg.ID+" already exists")
				return
			}
			subCtx, cancelSub := context.WithCancel(ctx)
			subs[msg.ID] = cancelSub
			subsMu.Unlock()
			id := msg.ID
			wg.Go(func() {
				defer func() {
					subsMu.Lock()
					delete(subs, id)
					subsMu.Unlock()
					cancelSub()
				}()
				g.stream(subCtx, req, id, legacy, send)
			})
		case "complete", "stop":
			// A client also completes a subscription the server already
			// completed; an unknown id is not an error.
			subsMu.Lock()
			if cancelSub := subs[msg.ID]; cancelSub != nil {
				cancelSub()
			}
			subsMu.Unlock()
		default:
			if !legacy {
				closeWith(4400, "Invalid message received")
				return
			}
		}
	}
}

func isTimeout(err error) bool {
	t, ok := err.(interface{ Timeout() bool })
	return ok && t.Timeout()
}

// stream runs one operation for a WebSocket client: a subscription's events
// one result at a time, or a query's single result, then complete.
func (g *graphqlServer) stream(ctx context.Context, req gqlRequest, id string, legacy bool, send func(any) error) {
	next := "next"
	if legacy {
		next = "data"
	}
	e, op, errs := g.prepare(req)
	if errs != nil {
		var payload any = errs
		if legacy {
			payload = errs[0]
		}
		_ = send(map[string]any{"id": id, "type": "error", "payload": payload})
		return
	}
	emit := func(result gqlObject) bool {
		return send(map[string]any{"id": id, "type": next, "payload": result}) == nil
	}
	if op.Operation != ast.Subscription {
		emit(e.run(op, nil))
	} else if !g.subscribe(ctx, e, op, emit) {
		return
	}
	if ctx.Err() == nil {
		_ = send(map[string]any{"id": id, "type": "complete"})
	}
}

// subscribe runs a subscription's event stream until it ends, the client
// stops it or the server closes. It reports whether the stream completed.
func (g *graphqlServer) subscribe(ctx context.Context, e *gqlExec, op *ast.OperationDefinition, emit func(gqlObject) bool) bool {
	fields := e.collect(gqlSchema.Subscription, op.SelectionSet, nil, map[string]bool{})
	if len(fields) == 0 {
		return true
	}
	f := fields[0].fields[0]
	event := func(v any) gqlObject { return e.run(op, map[string]any{f.Name: v}) }
	switch f.Name {
	case "countdown":
		from := gqlInt(f.ArgumentMap(e.vars)["from"])
		if from < 0 || from > 60 {
			return emit(gqlObject{
				{"errors", []gqlError{{Message: "from must be between 0 and 60", Locations: []gqlLocation{{f.Position.Line, f.Position.Column}}, Path: []any{fields[0].key}}}},
				{"data", nil},
			})
		}
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		for n := from; n >= 0; n-- {
			if !emit(event(n)) {
				return false
			}
			if n == 0 {
				break
			}
			timer.Reset(time.Second)
			select {
			case <-timer.C:
			case <-ctx.Done():
				return false
			}
		}
		return true
	case "postLiked":
		liked, unwatch := g.store.watch()
		defer unwatch()
		for {
			select {
			case p := <-liked:
				if !emit(event(p)) {
					return false
				}
			case <-ctx.Done():
				return false
			}
		}
	}
	return true
}

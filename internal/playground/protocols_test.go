package playground

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/grpcclient"
	"github.com/baba983/vscroxy/internal/request"
	"google.golang.org/grpc/codes"
)

// startWithProxy runs a playground and a capture proxy, the way the app sends the
// collection: through the proxy, with the request package's own clients.
func startWithProxy(t *testing.T) (*Server, *capture.Server) {
	t.Helper()
	pg, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Close() })
	proxy, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := proxy.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proxy.Close() })
	return pg, proxy
}

// TestGraphQL covers fragments, variables, directives, aliases, a resolver
// error with its path and partial data, a validation error without data, and
// subscriptions over both WebSocket transports, including one fed by a
// mutation.
func TestGraphQL(t *testing.T) {
	pg, proxy := startWithProxy(t)
	send := func(t *testing.T, body request.GraphQLBody) (map[string]any, string) {
		t.Helper()
		body.Schema = GraphQLSchema
		out := request.Request{Method: "POST", URL: pg.URL() + "/graphql", BodyMode: "GraphQL", GraphQL: body}.Execute(t.Context(), proxy, request.Context{}, nil, nil)
		if out.Err != nil {
			t.Fatalf("%s: %v", out.Stage, out.Err)
		}
		if out.Response.Status != 200 {
			t.Fatalf("status %d: %s", out.Response.Status, out.Response.ResponseBody)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(out.Response.ResponseBody), &got); err != nil {
			t.Fatal(err)
		}
		return got, strings.TrimSpace(out.Response.ResponseBody)
	}
	t.Run("query", func(t *testing.T) {
		_, data := send(t, request.GraphQLBody{Query: `query Posts($withAuthor: Boolean!, $skipBody: Boolean!, $role: Role) {
  posts(limit: 2) { ...PostFields author @include(if: $withAuthor) { name } body @skip(if: $skipBody) }
  editors: users(role: $role) { ... on User { name __typename } }
  nobody: user(id: "99") { name }
}
fragment PostFields on Post { __typename id title }`, Variables: `{"withAuthor": true, "skipBody": true, "role": "EDITOR"}`})
		want := `{"data":{"posts":[{"__typename":"Post","id":"1","title":"Notes on the Analytical Engine","author":{"name":"Ada Lovelace"}},{"__typename":"Post","id":"2","title":"Compilers for everyone","author":{"name":"Grace Hopper"}}],"editors":[{"name":"Grace Hopper","__typename":"User"}],"nobody":null}}`
		if data != want {
			t.Fatalf("got %s", data)
		}
	})
	t.Run("resolver error", func(t *testing.T) {
		_, data := send(t, request.GraphQLBody{Query: "mutation {\n  likePost(id: \"99\") { likes }\n  ok: likePost(id: \"1\") { likes }\n}"})
		want := `{"errors":[{"message":"post not found","locations":[{"line":2,"column":3}],"path":["likePost"]}],"data":{"likePost":null,"ok":{"likes":43}}}`
		if data != want {
			t.Fatalf("got %s", data)
		}
	})
	t.Run("validation error", func(t *testing.T) {
		got, _ := send(t, request.GraphQLBody{Query: "{ users { nickname } }"})
		if _, ok := got["data"]; ok || !strings.Contains(got["errors"].([]any)[0].(map[string]any)["message"].(string), "nickname") {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("introspection", func(t *testing.T) {
		_, data := send(t, request.GraphQLBody{Query: `{ __schema { queryType { name } } __type(name: "CreatePostInput") { kind inputFields { name type { kind ofType { name } } } } }`})
		if !strings.Contains(data, `"queryType":{"name":"Query"}`) || !strings.Contains(data, `{"name":"authorId","type":{"kind":"NON_NULL","ofType":{"name":"ID"}}}`) {
			t.Fatalf("got %s", data)
		}
	})
	for _, transport := range request.GraphQLSubscriptionTransports {
		t.Run("countdown "+transport, func(t *testing.T) {
			t.Parallel()
			out := request.Request{Method: "POST", URL: pg.URL() + "/graphql", BodyMode: "GraphQL", GraphQL: request.GraphQLBody{
				Query: "subscription Countdown($from: Int) { countdown(from: $from) }", Variables: `{"from": 2}`, Transport: transport, WaitMS: 10000,
			}}.Execute(t.Context(), proxy, request.Context{}, nil, nil)
			if out.Err != nil {
				t.Fatalf("%s: %v", out.Stage, out.Err)
			}
			// The window is 10 s; three replies and the server's complete end it early.
			if strings.Join(out.Replies, ",") != `{"data":{"countdown":2}},{"data":{"countdown":1}},{"data":{"countdown":0}}` || out.Response.Millis > 5000 {
				t.Fatalf("replies %q after %d ms", out.Replies, out.Response.Millis)
			}
		})
	}
	t.Run("postLiked", func(t *testing.T) {
		t.Parallel()
		done := make(chan request.Execution, 1)
		go func() {
			done <- request.Request{Method: "POST", URL: pg.URL() + "/graphql", BodyMode: "GraphQL", GraphQL: request.GraphQLBody{
				Query: "subscription { postLiked { id likes author { name } } }", Transport: "graphql-transport-ws", WaitMS: 2000,
			}}.Execute(t.Context(), proxy, request.Context{}, nil, nil)
		}()
		time.Sleep(500 * time.Millisecond) // let the subscription start
		send(t, request.GraphQLBody{Query: `mutation { likePost(id: "3") { likes } }`})
		out := <-done
		if out.Err != nil {
			t.Fatalf("%s: %v", out.Stage, out.Err)
		}
		if len(out.Replies) != 1 || out.Replies[0] != `{"data":{"postLiked":{"id":"3","likes":9,"author":{"name":"Linus Torvalds"}}}}` {
			t.Fatalf("replies %q", out.Replies)
		}
	})
}

// TestSocketIO uses the app's Socket.IO client: the welcome carries the auth,
// echo comes back as an event and an ACK with its binary attachment, time
// answers its ACK, /chat replies, and an unknown namespace is refused.
func TestSocketIO(t *testing.T) {
	pg, proxy := startWithProxy(t)
	dial := func(t *testing.T, ns, auth string) *request.SocketIOConn {
		t.Helper()
		c, err := request.DialSocketIO(t.Context(), proxy.Addr(), &request.Prepared{URL: pg.URL()}, request.SocketIOConfig{Namespace: ns, Auth: auth}, nil, certs.Settings{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	read := func(t *testing.T, c *request.SocketIOConn) request.SocketIOMessage {
		t.Helper()
		m, err := c.Read()
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	c := dial(t, "/", `{"user":"playground"}`)
	if m := read(t, c); m.Event != "welcome" || !strings.Contains(string(m.Args), `"auth":{"user":"playground"}`) || !strings.Contains(string(m.Args), `"sid":"`+c.SID+`"`) {
		t.Fatalf("welcome %+v", m)
	}
	blob := []byte{0xff, 0, 0x49, 0xc3, 0x28}
	args := jsontext.Value(`["hi",{"file":{"_placeholder":true,"num":0}},12345678901234567890]`)
	id, err := c.Emit("echo", args, [][]byte{blob}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, wantACK := range []bool{false, true} {
		m := read(t, c)
		if m.IsACK != wantACK || string(m.Args) != string(args) || len(m.Attachments) != 1 || !bytes.Equal(m.Attachments[0], blob) || wantACK && *m.ACKID != *id || !wantACK && m.Event != "echo" {
			t.Fatalf("echo %+v", m)
		}
	}
	if _, err := c.Emit("time", jsontext.Value(`[]`), nil, true); err != nil {
		t.Fatal(err)
	}
	if m := read(t, c); !m.IsACK || !strings.HasPrefix(string(m.Args), `[{"now":"`+time.Now().UTC().Format("2006-")) {
		t.Fatalf("time %+v", m)
	}

	chat := dial(t, "/chat", "")
	if m := read(t, chat); m.Event != "welcome" || !strings.Contains(string(m.Args), `"namespace":"/chat"`) {
		t.Fatalf("chat welcome %+v", m)
	}
	if _, err := chat.Emit("message", jsontext.Value(`[{"text":"hi"}]`), nil, false); err != nil {
		t.Fatal(err)
	}
	if m := read(t, chat); m.Event != "message" || string(m.Args) != `[{"from":"server","text":"You said: hi"}]` {
		t.Fatalf("chat %+v", m)
	}

	if _, err := request.DialSocketIO(t.Context(), proxy.Addr(), &request.Prepared{URL: pg.URL()}, request.SocketIOConfig{Namespace: "/admin"}, nil, certs.Settings{}, nil); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("unknown namespace: %v", err)
	}
}

// TestMCP uses the app's MCP client over both HTTP transports: the catalog,
// structured output, a tool error, a resource and a prompt.
func TestMCP(t *testing.T) {
	pg, _ := startWithProxy(t)
	// playground.go mounts mcpHandler at /mcp; /mcp/sse is served here
	// directly until it is mounted there too.
	sse := httptest.NewServer(mcpHandler())
	t.Cleanup(sse.Close)
	for _, tc := range []struct{ transport, url string }{
		{request.MCPTransportStreamableHTTP, pg.URL() + "/mcp"},
		{request.MCPTransportSSE, sse.URL + "/mcp/sse"},
	} {
		t.Run(tc.transport, func(t *testing.T) {
			plan, err := request.Request{Protocol: "MCP", URL: tc.url, MCP: request.MCPConfig{Transport: tc.transport}}.PrepareMCP(request.Context{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			c, err := request.DialMCP(t.Context(), plan, request.MCPHandlers{})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			tools, err := c.ListTools(t.Context())
			if err != nil || len(tools) != 4 {
				t.Fatalf("tools %+v %v", tools, err)
			}
			add, err := c.CallTool(t.Context(), "add", jsontext.Value(`{"a":2,"b":40}`))
			if err != nil || add.IsError || !strings.Contains(add.Structured, `"sum": 42`) {
				t.Fatalf("add %+v %v", add, err)
			}
			missing, err := c.CallTool(t.Context(), "get_user", jsontext.Value(`{"id":99}`))
			if err != nil || !missing.IsError || !strings.Contains(missing.Content[0].Text, "user 99 not found") {
				t.Fatalf("get_user %+v %v", missing, err)
			}
			readme, err := c.ReadResource(t.Context(), "playground://readme")
			if err != nil || readme.Content[0].MIMEType != "text/markdown" || !strings.Contains(readme.Content[0].Text, "# Playground") {
				t.Fatalf("readme %+v %v", readme, err)
			}
			prompt, err := c.GetPrompt(t.Context(), "summarize", jsontext.Value(`{"topic":"HTTP caching"}`))
			if err != nil || !strings.Contains(prompt.Content[0].Text, "HTTP caching in three sentences, in a neutral tone") {
				t.Fatalf("prompt %+v %v", prompt, err)
			}
		})
	}
}

// TestGRPC sends all four call kinds with the app's gRPC client and the saved
// schema, checks INVALID_ARGUMENT with its header and trailer, and reflects
// the service back.
func TestGRPC(t *testing.T) {
	pg, proxy := startWithProxy(t)
	call := func(t *testing.T, method, body string, messages ...string) request.Execution {
		t.Helper()
		return request.Request{Protocol: "gRPC", URL: "http://" + pg.GRPC, Body: body,
			GRPC: request.GRPCConfig{Method: "playground.v1.Greeter/" + method, Schema: GRPCSchema(), Messages: messages},
		}.Execute(t.Context(), proxy, request.Context{}, nil, nil)
	}
	messages := func(t *testing.T, out request.Execution) []string {
		t.Helper()
		if out.Err != nil {
			t.Fatalf("%s: %v", out.Stage, out.Err)
		}
		var replies []struct {
			Message string `json:"message"`
			At      string `json:"at"`
		}
		body := out.Response.ResponseBody
		if !strings.HasPrefix(body, "[") {
			body = "[" + body + "]"
		}
		if err := json.Unmarshal([]byte(body), &replies); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range replies {
			if _, err := time.Parse(time.RFC3339, r.At); err != nil {
				t.Fatalf("at %q", r.At)
			}
			got = append(got, r.Message)
		}
		return got
	}
	if got := messages(t, call(t, "SayHello", `{"name":"Ada","language":"zh"}`)); strings.Join(got, "|") != "你好, Ada" {
		t.Fatalf("unary %q", got)
	}
	failed := call(t, "SayHello", `{"name":""}`)
	if failed.GRPC == nil || failed.GRPC.Code != codes.InvalidArgument || failed.GRPC.Message != "name is required" ||
		failed.Response.ResponseHeader.Get("x-playground") != "header" || failed.Response.ResponseHeader.Get("Grpc-Trailer-x-playground-trailer") != "done" {
		t.Fatalf("error %+v %+v", failed.GRPC, failed.Response)
	}
	start := time.Now()
	if got := messages(t, call(t, "LotsOfReplies", `{"name":"Grace","language":"es"}`)); len(got) != 5 || got[4] != "Hola, Grace (5/5)" || time.Since(start) < 1200*time.Millisecond {
		t.Fatalf("server stream %q after %s", got, time.Since(start))
	}
	if got := messages(t, call(t, "LotsOfGreetings", "", `{"name":"Ada"}`, `{"name":"Grace"}`, `{"name":"Linus"}`)); strings.Join(got, "|") != "Hello, Ada, Grace, Linus!" {
		t.Fatalf("client stream %q", got)
	}
	if got := messages(t, call(t, "Chat", "", `{"name":"Ada"}`, `{"name":"Grace"}`)); strings.Join(got, "|") != "Hello, Ada|Hello, Grace" {
		t.Fatalf("bidi %q", got)
	}

	conn, err := grpcclient.Dial("http://"+pg.GRPC, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	schema, err := grpcclient.Reflect(t.Context(), conn, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(schema, []byte("LotsOfGreetings")) {
		t.Fatal("reflection lacks the Greeter service")
	}
}

// TestMQTT connects with the app's MQTT client in both versions: the retained
// sensor readings arrive on subscribe, and an echo request comes back on the
// response topic, with MQTT 5's response topic and correlation data honored.
func TestMQTT(t *testing.T) {
	pg, _ := startWithProxy(t)
	for _, version := range []int{request.MQTT311, request.MQTT5} {
		t.Run(request.MQTTVersionLabel(version), func(t *testing.T) {
			c, err := request.DialMQTT(t.Context(), "mqtt://"+pg.MQTT, request.MQTTConfig{Version: version, ClientID: "test-" + strconv.Itoa(version)}, nil, "", false)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			next := func(t *testing.T) request.MQTTIncoming {
				t.Helper()
				select {
				case m := <-c.Incoming():
					return m
				case <-time.After(5 * time.Second):
					t.Fatal("no message")
				case <-c.Done():
					t.Fatal(c.Err())
				}
				return request.MQTTIncoming{}
			}
			if _, err := c.Subscribe(t.Context(), []request.MQTTSubscription{{Topic: "playground/sensors/#"}}); err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for len(seen) < 2 {
				m := next(t)
				var reading map[string]any
				if !m.Retain || json.Unmarshal(m.Payload, &reading) != nil || reading["at"] == nil {
					t.Fatalf("reading %+v", m)
				}
				seen[m.Topic] = true
			}
			if _, err := c.Subscribe(t.Context(), []request.MQTTSubscription{{Topic: "playground/echo/#", QoS: 1}}); err != nil {
				t.Fatal(err)
			}
			publish := request.MQTTPublish{Topic: "playground/echo/request", QoS: 1, Payload: []byte(`{"hello":"mqtt"}`)}
			want := "playground/echo/response"
			if version == request.MQTT5 {
				want = "playground/echo/mine"
				publish.Properties = request.MQTTMessageProperties{ResponseTopic: want, CorrelationData: "req-1", ContentType: "application/json"}
			}
			if err := c.Publish(t.Context(), publish); err != nil {
				t.Fatal(err)
			}
			for {
				m := next(t)
				if m.Topic != want {
					continue // the request itself and sensor readings
				}
				if string(m.Payload) != `{"hello":"mqtt"}` || version == request.MQTT5 && (string(m.Properties.CorrelationData) != "req-1" || m.Properties.ContentType != "application/json") {
					t.Fatalf("response %+v", m)
				}
				return
			}
		})
	}
}

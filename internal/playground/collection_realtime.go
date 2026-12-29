package playground

import (
	"github.com/baba983/vscroxy/internal/request"
)

func (b *builder) gql(id, en, zh, query, variables string, post string) {
	b.add(id, request.Request{
		Name: b.t(en, zh), Method: "POST", URL: "{{baseUrl}}/graphql", BodyMode: "GraphQL",
		GraphQL: request.GraphQLBody{Query: query, Variables: variables, Schema: GraphQLSchema},
		Post:    b.status("200") + post,
	})
}

func (b *builder) graphql() {
	b.dir("GraphQL", "GraphQL",
		"A small blog API. The schema is saved with each request, so the editor completes fields and arguments without introspection. Subscriptions run over WebSocket.",
		"一个小型博客 API。每个请求都保存了 Schema，因此编辑器无需内省即可补全字段和参数。订阅通过 WebSocket 运行。")
	noErrors := b.test("No errors", "没有错误", `pm.expect(pm.response.json()).to.not.have.property("errors");`)
	b.gql("graphql-hello", "Hello", "Hello", `query Hello {
  hello(name: "Playground")
}`, "", noErrors+b.test("It says hello", "返回了问候", `pm.expect(pm.response.json().data.hello).to.include("Playground");`))
	b.gql("graphql-variables", "Query with variables", "带变量的查询", `query UsersByRole($role: Role) {
  users(role: $role) {
    id
    name
    email
  }
}`, `{
  "role": "ADMIN"
}`, noErrors+b.test("Only admins came back", "只返回了管理员", `pm.expect(pm.response.json().data.users).to.have.lengthOf(1);`))
	b.gql("graphql-nested", "Nested fields and aliases", "嵌套字段与别名", `query UserWithPosts {
  ada: user(id: "1") {
    name
    posts {
      title
      likes
    }
  }
  grace: user(id: "2") {
    name
  }
}`, "", noErrors+b.test("Both aliases resolved", "两个别名都已解析", `var data = pm.response.json().data;
pm.expect(data.ada.name).to.eql("Ada Lovelace");
pm.expect(data.grace.name).to.eql("Grace Hopper");`))
	b.gql("graphql-fragments", "Fragments and directives", "片段与指令", `query Posts($withAuthor: Boolean!) {
  posts(limit: 2) {
    ...PostFields
    author @include(if: $withAuthor) {
      name
    }
  }
}

fragment PostFields on Post {
  __typename
  id
  title
}`, `{
  "withAuthor": true
}`, noErrors+b.test("The fragment and the author are there", "片段和作者都在", `var post = pm.response.json().data.posts[0];
pm.expect(post.__typename).to.eql("Post");
pm.expect(post.author).to.have.property("name");`))
	b.gql("graphql-mutation", "Mutation", "变更", `mutation CreatePost($input: CreatePostInput!) {
  createPost(input: $input) {
    id
    title
    author {
      name
    }
  }
}`, `{
  "input": {
    "title": "Hello from the Playground",
    "body": "Written in the Playground.",
    "authorId": "1"
  }
}`, noErrors+b.test("The post was created", "文章已创建", `var post = pm.response.json().data.createPost;
pm.expect(post.title).to.eql("Hello from the Playground");
pm.collectionVariables.set("postId", post.id);`))
	b.gql("graphql-error", "An error with partial data", "带部分数据的错误", `mutation LikeMissing {
  likePost(id: "99") {
    likes
  }
}`, "", b.test("The error names its path", "错误指明了路径", `var errors = pm.response.json().errors;
pm.expect(errors[0].message).to.include("not found");
pm.expect(errors[0].path).to.eql(["likePost"]);`))
	b.gql("graphql-invalid", "A validation error", "校验错误", `query {
  users {
    nickname
  }
}`, "", b.test("The unknown field is reported", "报告了未知字段", `pm.expect(pm.response.json().errors[0].message).to.include("nickname");`))
	for _, transport := range []struct{ id, name string }{{"graphql-subscription", "graphql-transport-ws"}, {"graphql-subscription-legacy", "graphql-ws"}} {
		b.add(transport.id, request.Request{
			Name: b.t("Subscription", "订阅") + " (" + transport.name + ")", Method: "POST", URL: "{{baseUrl}}/graphql", BodyMode: "GraphQL",
			GraphQL: request.GraphQLBody{Query: `subscription Countdown {
  countdown(from: 3)
}`, Schema: GraphQLSchema, Transport: transport.name, WaitMS: 6000},
			Description: b.t("Counts down from 3, one number a second, then completes. The replies list shows each message.", "从 3 开始每秒倒数一次，然后结束。回复列表会显示每条消息。"),
			Post: b.test("Every number arrived", "每个数字都已收到", `var replies = pm.response.json().join("\n");
[3, 2, 1, 0].forEach(function (n) {
  pm.expect(replies).to.include('"countdown":' + n);
});`),
		})
	}
}

func (b *builder) webSocket() {
	b.dir("WebSocket · SSE · Socket.IO", "WebSocket · SSE · Socket.IO",
		"Realtime connections. Send opens a session; the Messages list shows what went each way.",
		"实时连接。点击发送会打开会话，消息列表显示双向的每条消息。")
	b.sub(request.Folder{Description: b.t(
		"Raw WebSocket. A request sends its saved messages in order and collects the replies; open it as a session to type messages yourself.",
		"原始 WebSocket。请求会按顺序发送保存的消息并收集回复；以会话方式打开即可自己输入消息。")}, "WebSocket", "WebSocket")
	b.add("ws-echo", request.Request{
		Name: b.t("Echo text and binary", "回显文本和二进制"), Method: "GET", URL: "{{wsUrl}}/ws/echo",
		WebSocket: request.WebSocketConfig{Messages: []request.WebSocketMessage{
			{Payload: `{"hello": "{{$randomFirstName}}"}`},
			{Payload: b.t("plain text", "纯文本")},
			{Encoding: "Hex", Payload: "cafe f00d"},
		}, WaitMS: 1000},
		Description: b.t("The server returns every message unchanged. The third is sent as a binary frame.", "服务器原样返回每条消息。第三条以二进制帧发送。"),
		Post: b.status("101") + b.test("Every message came back", "每条消息都已返回", `var replies = pm.response.json();
pm.expect(replies).to.have.lengthOf(3);
pm.expect(replies[1]).to.eql(`+quote(b.t("plain text", "纯文本"))+`);`),
	})
	b.add("ws-ticker", request.Request{
		Name: b.t("Server pushes", "服务器推送"), Method: "GET", URL: "{{wsUrl}}/ws/ticker?count=5&interval=500",
		WebSocket:   request.WebSocketConfig{Messages: []request.WebSocketMessage{{Payload: "ping"}}, WaitMS: 4000},
		Description: b.t("Five ticks half a second apart, plus the echo of what you send, then the server closes.", "每隔半秒推送一次，共五次，同时回显你发送的消息，然后服务器关闭连接。"),
		Post: b.status("101") + b.test("All five ticks arrived", "五次推送都已收到", `var ticks = pm.response.json().filter(function (r) { return JSON.parse(r).type === "tick"; });
pm.expect(ticks).to.have.lengthOf(5);`),
	})
	b.sse()
	b.socketIO()
}

func (b *builder) sse() {
	b.sub(request.Folder{Description: b.t(
		"An ordinary GET whose response is a text/event-stream; the body grows as events arrive.",
		"一个普通的 GET 请求，响应为 text/event-stream；事件到达时响应体随之增长。")}, "Server-sent events", "服务器发送事件")
	b.add("sse", request.Request{
		Name: b.t("Event stream", "事件流"), Method: "GET", URL: "{{baseUrl}}/sse?count=5&interval=500",
		Headers:     "Accept: text/event-stream",
		Description: b.t("Five tick events, then done. The body shows each event as it arrives.", "五个 tick 事件之后是 done。响应体会在每个事件到达时显示它。"),
		Post: b.status("200") + b.test("Five ticks and a done", "五个 tick 和一个 done", `var text = pm.response.text();
pm.expect(text.match(/event: tick/g)).to.have.lengthOf(5);
pm.expect(text).to.include("event: done");`),
	})
	b.add("sse-resume", request.Request{
		Name: b.t("Resume after an event", "从某个事件之后继续"), Method: "GET", URL: "{{baseUrl}}/sse?count=5&interval=200",
		Headers:     "Accept: text/event-stream\nLast-Event-ID: 3",
		Description: b.t("Last-Event-ID tells the server where a reconnecting client left off.", "Last-Event-ID 告诉服务器重连的客户端上次停在哪里。"),
		Post: b.status("200") + b.test("It started after event 3", "从事件 3 之后开始", `var text = pm.response.text();
pm.expect(text).to.not.include("id: 3\n");
pm.expect(text).to.include("id: 4");`),
	})
}

func (b *builder) socketIO() {
	b.sub(request.Folder{Description: b.t(
		"Socket.IO v4 over WebSocket: namespaces, handshake auth, events and acknowledgements.",
		"基于 WebSocket 的 Socket.IO v4：命名空间、握手认证、事件与确认。")}, "Socket.IO", "Socket.IO")
	b.add("socketio-echo", request.Request{
		Name: b.t("Emit with an acknowledgement", "带确认的 emit"), Protocol: "Socket.IO", URL: "{{baseUrl}}",
		SocketIO: request.SocketIOConfig{Event: "echo", WantACK: true, Auth: `{"user": "playground"}`},
		Body:     `["hello", {"from": "playground"}]`,
		Post: b.test("The server echoed and acknowledged", "服务器回显并确认了", `var events = pm.response.json();
pm.expect(events.find(function (e) { return e.event === "welcome"; }).args[0].auth.user).to.eql("playground");
pm.expect(events.find(function (e) { return e.event === "echo"; }).args[0]).to.eql("hello");
pm.expect(events.some(function (e) { return e.acknowledgement; })).to.be.true;`),
		Description: b.t("The server welcomes you with your auth, emits the same arguments back and acknowledges them.",
			"服务器会带着你的认证信息发出欢迎事件，把相同的参数 emit 回来并确认。"),
	})
	b.add("socketio-time", request.Request{
		Name: b.t("Ask for the time", "查询时间"), Protocol: "Socket.IO", URL: "{{baseUrl}}",
		SocketIO: request.SocketIOConfig{Event: "time", WantACK: true}, Body: `[]`,
		Post: b.test("The acknowledgement carries the time", "确认中带有时间", `var ack = pm.response.json().find(function (e) { return e.acknowledgement; });
pm.expect(ack.args[0].now).to.match(/^\d{4}-\d\d-\d\dT/);`),
	})
	b.add("socketio-chat", request.Request{
		Name: b.t("Chat namespace", "聊天命名空间"), Protocol: "Socket.IO", URL: "{{baseUrl}}",
		SocketIO: request.SocketIOConfig{Namespace: "/chat", Event: "message", Messages: []request.SocketIOMessageDoc{
			{Event: "message", Args: `[{"text": "` + b.t("Hi there", "你好") + `"}]`},
			{Event: "message", Args: `[{"text": "` + b.t("How are you?", "最近怎么样？") + `"}]`},
		}},
		Body: `[{"text": "` + b.t("Hi there", "你好") + `"}]`,
		Post: b.test("The server answered both messages", "服务器回复了两条消息", `var replies = pm.response.json().filter(function (e) { return e.event === "message"; });
pm.expect(replies).to.have.lengthOf(2);
pm.expect(replies[0].args[0].from).to.eql("server");`),
		Description: b.t("A second namespace with its own events. The saved messages send in order.", "一个有自己事件的独立命名空间。保存的消息会按顺序发送。"),
	})
}

func (b *builder) grpc() {
	b.dir("gRPC", "gRPC",
		"A Greeter service in all four call kinds. The descriptors are saved with each request; the server also answers reflection, so Load from server works too.",
		"一个包含四种调用方式的 Greeter 服务。每个请求都保存了描述符；服务器也支持反射，因此“从服务器加载”同样可用。")
	schema := GRPCSchema()
	call := func(id, en, zh, method, body string, messages []string, desc, post string) {
		b.add(id, request.Request{
			Name: b.t(en, zh), Protocol: "gRPC", URL: "{{grpcUrl}}",
			GRPC: request.GRPCConfig{Method: "playground.v1.Greeter/" + method, Schema: schema, Messages: messages},
			Body: body, Description: desc, Post: post,
		})
	}
	ok := b.test("Status OK", "状态为 OK", `pm.expect(pm.response.headers.get("Grpc-Status")).to.eql("0");`)
	call("grpc-unary", "Unary: SayHello", "一元调用：SayHello", "SayHello", `{
  "name": "Ada",
  "language": "`+b.t("en", "zh")+`"
}`, nil, b.t("Metadata and trailers come back too: look for x-playground.", "元数据和尾部元数据也会返回：注意 x-playground。"),
		ok+b.test("A greeting with metadata", "带元数据的问候", `pm.expect(pm.response.json().message).to.include("Ada");
pm.expect(pm.response.headers.get("x-playground")).to.eql("header");`))
	b.add("grpc-error", request.Request{
		Name: b.t("Unary: an error status", "一元调用：错误状态"), Protocol: "gRPC", URL: "{{grpcUrl}}",
		GRPC: request.GRPCConfig{Method: "playground.v1.Greeter/SayHello", Schema: schema},
		Body: `{"name": ""}`, Checks: request.Checks{Headers: "Grpc-Status: 3"},
		Description: b.t("An empty name returns INVALID_ARGUMENT. The check expects Grpc-Status: 3, so the request passes when the server rejects the name.",
			"名称为空时，服务器会返回 INVALID_ARGUMENT。检查预期的是 Grpc-Status: 3，因此服务器拒绝空名称时，请求就会通过。"),
	})
	call("grpc-server-stream", "Server streaming: LotsOfReplies", "服务端流：LotsOfReplies", "LotsOfReplies", `{"name": "Grace"}`, nil,
		b.t("Five replies, 300 ms apart.", "五条回复，每条间隔 300 毫秒。"),
		ok+b.test("Five replies", "五条回复", `pm.expect(pm.response.json()).to.have.lengthOf(5);`))
	call("grpc-client-stream", "Client streaming: LotsOfGreetings", "客户端流：LotsOfGreetings", "LotsOfGreetings", "",
		[]string{`{"name": "Ada"}`, `{"name": "Grace"}`, `{"name": "Linus"}`}, b.t("Three saved messages, one combined reply.", "三条保存的消息，一条合并的回复。"),
		ok+b.test("One reply names everyone", "一条回复包含所有人", `pm.expect(pm.response.json().message).to.include("Linus");`))
	call("grpc-bidi", "Bidirectional streaming: Chat", "双向流：Chat", "Chat", "",
		[]string{`{"name": "Ada"}`, `{"name": "Grace"}`}, b.t("The server answers each message as it arrives.", "服务器在每条消息到达时回复它。"),
		ok+b.test("A reply per message", "每条消息一条回复", `pm.expect(pm.response.json()).to.have.lengthOf(2);`))
}

func (b *builder) mqtt() {
	b.dir("MQTT", "MQTT",
		"A broker on this computer. A sensor publishes temperature and humidity every two seconds, and anything sent to playground/echo/request comes back on playground/echo/response.",
		"本机上的一个 Broker。传感器每两秒发布一次温度和湿度，发送到 playground/echo/request 的消息会在 playground/echo/response 上返回。")
	b.add("mqtt-sensors", request.Request{
		Name: b.t("Subscribe to sensors", "订阅传感器"), Protocol: "MQTT", URL: "{{mqttUrl}}",
		MQTT: request.MQTTConfig{Version: 5, ClientID: "playground-sensors-{{$randomInt}}", Topics: []request.MQTTTopic{
			{Name: "playground/sensors/#", Description: b.t("A wildcard covers both sensors", "通配符覆盖两个传感器")},
		}},
		Description: b.t("Connect and watch readings arrive. Both readings are retained, so they show at once.", "连接后观察读数到达。两个读数都是保留消息，所以会立即显示。"),
	})
	b.add("mqtt-echo", request.Request{
		Name: b.t("Request and response", "请求与响应"), Protocol: "MQTT", URL: "{{mqttUrl}}",
		MQTT: request.MQTTConfig{Version: 5, ClientID: "playground-echo-{{$randomInt}}",
			Topics: []request.MQTTTopic{{Name: "playground/echo/response", QoS: 1}},
			Messages: []request.MQTTMessage{
				{Name: b.t("JSON message", "JSON 消息"), Topic: "playground/echo/request", Type: "json", QoS: 1, Payload: `{"hello": "mqtt"}`,
					Properties: request.MQTTMessageProperties{ResponseTopic: "playground/echo/response", CorrelationData: "req-1", ContentType: "application/json"}},
				{Name: b.t("Text message", "文本消息"), Topic: "playground/echo/request", Type: "text", Payload: b.t("Hello, broker", "你好，Broker")},
			},
		},
		Description: b.t("Publish a saved message; the reply arrives on the subscribed response topic with your correlation data.", "发布一条保存的消息；回复会带着你的关联数据出现在已订阅的响应主题上。"),
	})
}

func (b *builder) mcp() {
	b.dir("MCP", "MCP",
		"A Model Context Protocol server with tools, resources and a prompt. Connect lists them all; each request below calls one.",
		"一个提供工具、资源和提示词的 Model Context Protocol 服务器。连接后会列出全部内容，下面每个请求调用其中一个。")
	call := func(id, en, zh string, cfg request.MCPConfig, url string) {
		b.add(id, request.Request{Name: b.t(en, zh), Protocol: "MCP", URL: url, MCP: cfg})
	}
	http := "{{baseUrl}}/mcp"
	call("mcp-echo", "Tool: echo", "工具：echo", request.MCPConfig{Transport: request.MCPTransportStreamableHTTP, Tool: "echo", ToolArgs: `{"text": "hello"}`}, http)
	call("mcp-add", "Tool with structured output: add", "带结构化输出的工具：add", request.MCPConfig{Transport: request.MCPTransportStreamableHTTP, Tool: "add", ToolArgs: `{"a": 2, "b": 40}`}, http)
	call("mcp-tool-error", "A tool error: get_user", "工具错误：get_user", request.MCPConfig{Transport: request.MCPTransportStreamableHTTP, Tool: "get_user", ToolArgs: `{"id": 99}`}, http)
	call("mcp-resource", "Read a resource", "读取资源", request.MCPConfig{Transport: request.MCPTransportStreamableHTTP, ResourceURI: "playground://readme"}, http)
	call("mcp-prompt", "Get a prompt", "获取提示词", request.MCPConfig{Transport: request.MCPTransportStreamableHTTP, Prompt: "summarize", PromptArgs: `{"topic": "HTTP caching", "tone": "friendly"}`}, http)
	call("mcp-sse", "The legacy SSE transport", "旧版 SSE 传输", request.MCPConfig{Transport: request.MCPTransportSSE, Tool: "current_time", ToolArgs: `{}`}, "{{baseUrl}}/mcp/sse")
}

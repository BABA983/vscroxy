package playground

import (
	"strings"

	"github.com/baba983/vscroxy/internal/request"
)

// The Playground collection: one request per feature, grouped the way Postman
// Echo's public collection is, each sent to this package's server. Its
// variables hold the server's addresses; the app writes their Current values
// when the server starts, so the shared file never holds a port.
const (
	VarBaseURL  = "baseUrl"  // http://127.0.0.1:port
	VarHTTPSURL = "httpsUrl" // https://127.0.0.1:port
	VarWSURL    = "wsUrl"    // ws://127.0.0.1:port
	VarGRPCURL  = "grpcUrl"  // http://127.0.0.1:port, plaintext gRPC
	VarMQTTURL  = "mqttUrl"  // mqtt://127.0.0.1:port
)

// IDPrefix starts the ID of every request in the collection.
const IDPrefix = "playground-"

// Variables are the collection's Current values for this server.
func (s *Server) Variables() map[string]string {
	return map[string]string{
		VarBaseURL:  "http://" + s.HTTP,
		VarHTTPSURL: "https://" + s.HTTPS,
		VarWSURL:    "ws://" + s.HTTP,
		VarGRPCURL:  "http://" + s.GRPC,
		VarMQTTURL:  "mqtt://" + s.MQTT,
	}
}

// Collection is the Playground collection named name, in lang ("zh-Hans" or
// anything else for English): its requests in reading order and its folders,
// the collection itself first.
func Collection(name, lang string) ([]request.Request, []request.Folder) {
	b := &builder{zh: strings.HasPrefix(lang, "zh"), root: name}
	b.folders = append(b.folders, request.Folder{
		Path:        name,
		Description: b.t(overviewEN, overviewZH),
		Variables: []request.Variable{
			{Name: VarBaseURL}, {Name: VarHTTPSURL}, {Name: VarWSURL}, {Name: VarGRPCURL}, {Name: VarMQTTURL},
			{Name: "userId", Initial: "1"},
		},
	})
	b.learn()
	b.methods()
	b.headersAndParams()
	b.authentication()
	b.cookies()
	b.responseTypes()
	b.statusAndTiming()
	b.users()
	b.scripts()
	b.graphql()
	b.webSocket() // with SSE and Socket.IO
	b.grpc()
	b.mqtt()
	b.mcp()
	return b.requests, b.folders
}

type builder struct {
	zh       bool
	root     string
	folder   string
	requests []request.Request
	folders  []request.Folder
}

// t picks the reader's language.
func (b *builder) t(en, zh string) string {
	if b.zh {
		return zh
	}
	return en
}

// dir starts a top-level folder; the requests added next go in it.
func (b *builder) dir(en, zh, descEN, descZH string) {
	b.folder = b.root + "/" + b.t(en, zh)
	b.folders = append(b.folders, request.Folder{Path: b.folder, Description: b.t(descEN, descZH)})
}

// sub starts a folder inside the current top-level one.
func (b *builder) sub(f request.Folder, en, zh string) {
	parent := b.folder
	if i := strings.Index(parent[len(b.root)+1:], "/"); i >= 0 {
		parent = parent[:len(b.root)+1+i]
	}
	f.Path = parent + "/" + b.t(en, zh)
	b.folder = f.Path
	b.folders = append(b.folders, f)
}

// add files r under the current folder. A request inherits the folder's auth
// unless it sets its own.
func (b *builder) add(id string, r request.Request) {
	r.ID = IDPrefix + id
	r.Collection = b.folder
	if r.Auth.Type == "" {
		r.Auth.Type = request.AuthInherit
	}
	b.requests = append(b.requests, r)
}

// test is one pm.test block.
func (b *builder) test(en, zh, body string) string {
	return "pm.test(" + quote(b.t(en, zh)) + ", function () {\n  " + strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n  ") + "\n});\n"
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// status200 is the test nearly every request starts with.
func (b *builder) status(code string) string {
	return b.test("Status is "+code, "状态码为 "+code, "pm.response.to.have.status("+code+");")
}

const overviewEN = `# Playground

Every request here goes to a small server the app runs on this computer, so you
can try each feature without an account, a network or a real API. Nothing
leaves 127.0.0.1, and the server forgets everything when the app quits.

**Start here:** pick any request and press **Send**. The exchange also appears
in **Live traffic**, where you can replay, diff, mark and break on it.

| Folder | What it shows |
| --- | --- |
| Learn | 3–5 minutes each: freshness, revalidation, cross-origin requests, cookies, redirects, compression and TLS. Follow Docs, then look for clues in Insights. |
| Request methods | GET, POST (JSON, text, form, multipart), PUT, PATCH, DELETE, HEAD, OPTIONS |
| Headers & parameters | Query and path parameters, headers, dynamic variables |
| Authentication | Basic, Bearer, API key, Digest, OAuth 2.0 and inherited auth |
| Cookies | Set, read and delete cookies across redirects |
| Response types | JSON, XML, HTML, images, binary, compression, streaming |
| Status, redirects & timing | Status codes, redirect chains, slow and dripping responses |
| Users REST API | A stateful CRUD resource with validation and ETags |
| Scripts & tests | Pre-request and test scripts, schema checks, chained requests |
| GraphQL | Queries, variables, fragments, mutations, errors, subscriptions |
| WebSocket · SSE · Socket.IO | Realtime messages, event streams, ACKs and namespaces |
| gRPC | Unary and all three streaming kinds, with reflection |
| MQTT | A broker publishing sensor readings, and request/response |
| MCP | Tools, resources and prompts over Streamable HTTP and SSE |

Run the whole collection from its **Run** menu: every request a run can send
has tests, and all of them pass. The gRPC error example checks for the expected
error status. MQTT and MCP open in their own clients, so a run
leaves them unchecked.

The demo credentials are ` + "`playground` / `secret`" + `, the API key is
` + "`playground-key`" + ` and the OAuth 2.0 client is ` + "`playground-client` / `playground-secret`" + `.
`

const overviewZH = `# 练习场

这里的每个请求都发往应用在本机运行的一个小服务器，无需账号、网络或真实
API 就能体验每项功能。所有流量都不离开 127.0.0.1，应用退出后服务器不保留任何
数据。

**从这里开始：**任选一个请求，点击 **发送**。这次交换也会出现在 **实时流量** 中，
你可以在那里重放、对比、标记或设置断点。

| 文件夹 | 演示内容 |
| --- | --- |
| 动手学 HTTP | 每课 3–5 分钟：缓存有效期、重新验证、跨域请求、Cookie、重定向、压缩和 TLS。跟着「文档」操作，再到「协议洞察」里找线索。 |
| 请求方法 | GET、POST（JSON、文本、表单、multipart）、PUT、PATCH、DELETE、HEAD、OPTIONS |
| 请求头与参数 | 查询参数、路径参数、请求头、动态变量 |
| 认证 | Basic、Bearer、API 密钥、Digest、OAuth 2.0 与继承认证 |
| Cookie | 跨重定向设置、读取和删除 Cookie |
| 响应类型 | JSON、XML、HTML、图片、二进制、压缩、流式响应 |
| 状态码、重定向与耗时 | 状态码、重定向链、慢响应与逐步到达的响应 |
| 用户 REST API | 带校验和 ETag 的有状态增删改查资源 |
| 脚本与测试 | 前置脚本与测试脚本、Schema 校验、请求串联 |
| GraphQL | 查询、变量、片段、变更、错误与订阅 |
| WebSocket · SSE · Socket.IO | 实时消息、事件流、ACK 与命名空间 |
| gRPC | 一元调用与三种流式调用，支持反射 |
| MQTT | 发布传感器读数的 Broker，以及请求/响应 |
| MCP | 通过 Streamable HTTP 和 SSE 调用工具、资源和提示词 |

可以在集合的 **运行** 菜单中运行整个集合：运行能发送的每个请求都带有测试，并且全部通过。
gRPC 错误示例会检查服务器是否返回预期的错误状态。MQTT 和 MCP 在各自的客户端中打开，因此运行时默认不勾选。

演示账号为 ` + "`playground` / `secret`" + `，API 密钥为 ` + "`playground-key`" + `，OAuth 2.0 客户端为
` + "`playground-client` / `playground-secret`" + `。
`

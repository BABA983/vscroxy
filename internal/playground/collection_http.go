package playground

import (
	"github.com/baba983/vscroxy/internal/request"
)

const jsonHeader = "Content-Type: application/json"

func (b *builder) methods() {
	b.dir("Request methods", "请求方法",
		"Each method against the echo endpoints, which answer with what they received: arguments, headers and the parsed body.",
		"用各种方法请求回显端点，服务器会原样返回收到的参数、请求头和解析后的请求体。")
	b.add("get-query", request.Request{
		Name: b.t("GET with query parameters", "带查询参数的 GET"), Method: "GET",
		URL: "{{baseUrl}}/get?search=playground&tag=proxy&tag=client",
		QueryDescriptions: []string{
			b.t("A single value comes back as a string", "单个值以字符串返回"),
			b.t("A repeated key comes back as a list", "重复的键以数组返回"),
			b.t("", ""),
		},
		Description: b.t("Query parameters live in the URL; the Params tab edits the same rows.", "查询参数保存在 URL 中，Params 标签页编辑的是同一组参数。"),
		Post: b.status("200") + b.test("Arguments are echoed", "参数被回显", `var args = pm.response.json().args;
pm.expect(args.search).to.eql("playground");
pm.expect(args.tag).to.eql(["proxy", "client"]);`),
	})
	b.add("post-json", request.Request{
		Name: b.t("POST JSON", "POST JSON"), Method: "POST", URL: "{{baseUrl}}/post", Headers: jsonHeader,
		Body: `{
  // Comments and trailing commas are fine while editing;
  // the app strips them from what it sends.
  "name": "Ada Lovelace",
  "languages": ["en", "fr"],
  "active": true,
}`,
		Description: b.t("A raw JSON body. JSONC comments stay in the document and never reach the server.", "原始 JSON 请求体。JSONC 注释只保留在文档中，不会发送到服务器。"),
		Post: b.status("200") + b.test("The server parsed the JSON", "服务器解析了 JSON", `var body = pm.response.json().json;
pm.expect(body.name).to.eql("Ada Lovelace");
pm.expect(body.languages).to.have.lengthOf(2);`),
	})
	b.add("post-text", request.Request{
		Name: b.t("POST plain text", "POST 纯文本"), Method: "POST", URL: "{{baseUrl}}/post", Headers: "Content-Type: text/plain; charset=utf-8",
		Body: b.t("Hello from the Playground!", "来自练习场的问候！"),
		Post: b.status("200") + b.test("The text is echoed", "文本被回显", `pm.expect(pm.response.json().data).to.include(`+quote(b.t("Playground", "练习场"))+`);`),
	})
	b.add("post-form", request.Request{
		Name: b.t("POST URL-encoded form", "POST URL 编码表单"), Method: "POST", URL: "{{baseUrl}}/post", BodyMode: "URL encoded",
		Form: []request.Field{
			{Name: "username", Value: "playground"},
			{Name: "remember", Value: "true", Description: b.t("A checkbox value", "复选框的值")},
			{Name: "debug", Value: "1", Disabled: true, Description: b.t("Disabled rows are not sent", "禁用的行不会发送")},
		},
		Post: b.status("200") + b.test("Enabled fields arrive, disabled ones do not", "启用的字段送达，禁用的没有", `var form = pm.response.json().form;
pm.expect(form.username).to.eql("playground");
pm.expect(form).to.not.have.property("debug");`),
	})
	b.add("post-multipart", request.Request{
		Name: b.t("POST multipart form", "POST multipart 表单"), Method: "POST", URL: "{{baseUrl}}/post", BodyMode: "Multipart",
		Form: []request.Field{
			{Name: "title", Value: b.t("Quarterly report", "季度报告")},
			{Name: "metadata", Value: `{"pages":12}`, ContentType: "application/json", Description: b.t("A part with its own Content-Type", "带独立 Content-Type 的部分")},
		},
		Description: b.t("Switch a row to File to upload one; the echo lists each file's name and size.", "把某一行切换为文件即可上传，回显会列出每个文件的名称和大小。"),
		Post: b.status("200") + b.test("Both parts arrive", "两个部分都已送达", `var form = pm.response.json().form;
pm.expect(form).to.have.property("title");
pm.expect(JSON.parse(form.metadata).pages).to.eql(12);`),
	})
	b.add("put", request.Request{
		Name: "PUT", Method: "PUT", URL: "{{baseUrl}}/put", Headers: jsonHeader, Body: `{"status": "replaced"}`,
		Post: b.status("200") + b.test("The method is PUT", "方法为 PUT", `pm.expect(pm.response.json().method).to.eql("PUT");`),
	})
	b.add("patch", request.Request{
		Name: "PATCH", Method: "PATCH", URL: "{{baseUrl}}/patch", Headers: jsonHeader, Body: `{"status": "updated"}`,
		Post: b.status("200") + b.test("The method is PATCH", "方法为 PATCH", `pm.expect(pm.response.json().method).to.eql("PATCH");`),
	})
	b.add("delete", request.Request{
		Name: "DELETE", Method: "DELETE", URL: "{{baseUrl}}/delete",
		Post: b.status("200") + b.test("The method is DELETE", "方法为 DELETE", `pm.expect(pm.response.json().method).to.eql("DELETE");`),
	})
	b.add("head", request.Request{
		Name: "HEAD", Method: "HEAD", URL: "{{baseUrl}}/get",
		Description: b.t("HEAD gets the headers a GET would, without the body.", "HEAD 返回与 GET 相同的响应头，但没有响应体。"),
		Post:        b.status("200") + b.test("No body", "没有响应体", `pm.expect(pm.response.text()).to.eql("");`),
	})
	b.add("options", request.Request{
		Name: "OPTIONS", Method: "OPTIONS", URL: "{{baseUrl}}/anything",
		Description: b.t("The preflight a browser sends before a cross-origin request.", "浏览器在跨域请求前发送的预检请求。"),
		Post:        b.status("204") + b.test("Allowed methods are listed", "列出了允许的方法", `pm.response.to.have.header("Allow");`),
	})
}

func (b *builder) headersAndParams() {
	b.dir("Headers & parameters", "请求头与参数",
		"Headers, path parameters, collection variables and the dynamic variables the app fills in at send time.",
		"请求头、路径参数、集合变量，以及应用在发送时填入的动态变量。")
	b.add("request-headers", request.Request{
		Name: b.t("Send custom headers", "发送自定义请求头"), Method: "GET", URL: "{{baseUrl}}/headers",
		Headers: "X-Request-Id: {{$guid}}\nX-Client: playground-collection\nAccept-Language: " + b.t("en-US", "zh-CN"),
		Post: b.status("200") + b.test("The server saw the headers", "服务器收到了请求头", `var headers = pm.response.json().headers;
pm.expect(headers["X-Client"]).to.eql("playground-collection");
pm.expect(headers["X-Request-Id"]).to.have.lengthOf(36);`),
	})
	b.add("response-headers", request.Request{
		Name: b.t("Read response headers", "读取响应头"), Method: "GET", URL: "{{baseUrl}}/response-headers?X-Playground=hello&Cache-Control=no-store",
		Description: b.t("The server sets every query parameter as a response header.", "服务器把每个查询参数设置为响应头。"),
		Post: b.status("200") + b.test("The headers came back", "响应头已返回", `pm.response.to.have.header("X-Playground", "hello");
pm.expect(pm.response.headers.get("Cache-Control")).to.eql("no-store");`),
	})
	b.add("path-variables", request.Request{
		Name: b.t("Path parameters", "路径参数"), Method: "GET", URL: "{{baseUrl}}/users/:id",
		PathVariables: []request.Field{{Name: "id", Value: "2", Description: b.t("Try 1, 2 or 3", "可以试试 1、2 或 3")}},
		Post:          b.status("200") + b.test("User 2 is Grace", "用户 2 是 Grace", `pm.expect(pm.response.json().name).to.eql("Grace Hopper");`),
	})
	b.add("collection-variable", request.Request{
		Name: b.t("Collection variables", "集合变量"), Method: "GET", URL: "{{baseUrl}}/users/{{userId}}",
		Description: b.t("{{userId}} comes from the collection's variables; change it there and send again.", "{{userId}} 来自集合变量；在那里修改后重新发送即可。"),
		Post:        b.status("200") + b.test("The variable chose the user", "变量选中了用户", `pm.expect(String(pm.response.json().id)).to.eql(pm.collectionVariables.get("userId"));`),
	})
	b.add("dynamic-variables", request.Request{
		Name: b.t("Dynamic variables", "动态变量"), Method: "POST", URL: "{{baseUrl}}/post", Headers: jsonHeader,
		Body: `{
  "id": "{{$randomUUID}}",
  "name": "{{$randomFirstName}}",
  "email": "{{$randomEmail}}",
  "city": "{{$randomCity}}",
  "score": {{$randomInt}},
  "at": "{{$isoTimestamp}}"
}`,
		Description: b.t("Each {{$random…}} variable gets a fresh value on every send.", "每个 {{$random…}} 变量在每次发送时都会生成新值。"),
		Post: b.status("200") + b.test("Every value was filled in", "每个值都已填入", `var body = pm.response.json().json;
pm.expect(body.id).to.match(/^[0-9a-f-]{36}$/);
pm.expect(body.email).to.include("@");
pm.expect(body.score).to.be.a("number");`),
	})
}

func (b *builder) authentication() {
	b.dir("Authentication", "认证",
		"Every auth type the app signs with. The credentials are playground / secret, the API key is playground-key.",
		"应用支持的各种认证方式。账号为 playground / secret，API 密钥为 playground-key。")
	basic := request.Auth{Type: "Basic", Username: "playground", Password: "secret"}
	authenticated := b.test("Authenticated", "认证成功", `pm.expect(pm.response.json().authenticated).to.be.true;`)
	b.add("basic", request.Request{
		Name: "Basic", Method: "GET", URL: "{{baseUrl}}/basic-auth/playground/secret", Auth: basic,
		Post: b.status("200") + authenticated,
	})
	b.add("basic-wrong", request.Request{
		Name: b.t("Basic with a wrong password", "密码错误的 Basic"), Method: "GET", URL: "{{baseUrl}}/basic-auth/playground/secret",
		Auth:        request.Auth{Type: "Basic", Username: "playground", Password: "wrong"},
		Checks:      request.Checks{Status: "401"},
		Description: b.t("A 401 with a challenge, as a failing login looks.", "返回带质询的 401，即登录失败时的样子。"),
		Post:        b.status("401") + b.test("The server asks for credentials", "服务器要求提供凭据", `pm.response.to.have.header("WWW-Authenticate");`),
	})
	b.add("bearer", request.Request{
		Name: "Bearer", Method: "GET", URL: "{{baseUrl}}/bearer", Auth: request.Auth{Type: "Bearer", Token: "playground-token"},
		Post: b.status("200") + authenticated,
	})
	b.add("api-key-header", request.Request{
		Name: b.t("API key in a header", "请求头中的 API 密钥"), Method: "GET", URL: "{{baseUrl}}/api-key",
		Auth: request.Auth{Type: "API key", Key: "X-API-Key", Value: "playground-key", Location: "Header"},
		Post: b.status("200") + b.test("Sent as a header", "以请求头发送", `pm.expect(pm.response.json().via).to.eql("header");`),
	})
	b.add("api-key-query", request.Request{
		Name: b.t("API key in the query", "查询参数中的 API 密钥"), Method: "GET", URL: "{{baseUrl}}/api-key",
		Auth: request.Auth{Type: "API key", Key: "api_key", Value: "playground-key", Location: "Query"},
		Post: b.status("200") + b.test("Sent in the query", "以查询参数发送", `pm.expect(pm.response.json().via).to.eql("query");`),
	})
	b.add("digest", request.Request{
		Name: "Digest", Method: "GET", URL: "{{baseUrl}}/digest-auth/auth/playground/secret",
		Auth:        request.Auth{Type: request.AuthDigest, Username: "playground", Password: "secret"},
		Description: b.t("The app answers the server's challenge itself; the Timeline shows both exchanges.", "应用会自动应答服务器的质询，时间线中可以看到两次交换。"),
		Post:        b.status("200") + authenticated,
	})
	b.add("oauth2", request.Request{
		Name: b.t("OAuth 2.0 client credentials", "OAuth 2.0 客户端凭据"), Method: "GET", URL: "{{baseUrl}}/oauth/me",
		Auth: request.Auth{Type: request.AuthOAuth2, OAuth2: request.OAuth2{
			Grant: request.GrantClientCredentials, TokenURL: "{{baseUrl}}/oauth/token",
			ClientID: "playground-client", ClientSecret: "playground-secret", Scope: "read",
		}},
		Description: b.t("The app fetches the token, keeps it until it expires and adds it to the request.", "应用会获取令牌、在过期前保留它，并把它加到请求上。"),
		Post:        b.status("200") + b.test("The token was accepted", "令牌被接受", `pm.expect(pm.response.json().sub).to.be.a("string");`),
	})
	b.add("oauth2-token", request.Request{
		Name: b.t("Get a token by hand", "手动获取令牌"), Method: "POST", URL: "{{baseUrl}}/oauth/token", BodyMode: "URL encoded",
		Form: []request.Field{
			{Name: "grant_type", Value: "password"},
			{Name: "username", Value: "playground"},
			{Name: "password", Value: "secret"},
			{Name: "client_id", Value: "playground-client"},
			{Name: "client_secret", Value: "playground-secret"},
		},
		Description: b.t("The test saves the token in {{accessToken}} for the next request.", "测试脚本会把令牌保存到 {{accessToken}}，供下一个请求使用。"),
		Post: b.status("200") + b.test("A bearer token came back", "返回了 Bearer 令牌", `var token = pm.response.json();
pm.expect(token.token_type).to.eql("Bearer");
pm.collectionVariables.set("accessToken", token.access_token);`),
	})
	b.add("oauth2-use", request.Request{
		Name: b.t("Use the saved token", "使用保存的令牌"), Method: "GET", URL: "{{baseUrl}}/oauth/me",
		Auth: request.Auth{Type: "Bearer", Token: "{{accessToken}}"},
		Post: b.status("200"),
	})
	b.sub(request.Folder{
		Auth:        basic,
		Description: b.t("This folder sets Basic auth once; its requests inherit it.", "这个文件夹统一设置了 Basic 认证，其中的请求会继承它。"),
	}, "Inherited auth", "继承的认证")
	b.add("inherited", request.Request{
		Name: b.t("Inherit auth from the folder", "从文件夹继承认证"), Method: "GET", URL: "{{baseUrl}}/basic-auth/playground/secret",
		Post: b.status("200") + authenticated,
	})
}

func (b *builder) cookies() {
	b.dir("Cookies", "Cookie",
		"The server sets and expires cookies, then redirects to /cookies, which lists what the client sent. Run the three in order.",
		"服务器设置或删除 Cookie 后会重定向到 /cookies，列出客户端发送的 Cookie。请按顺序运行这三个请求。")
	b.add("cookies-set", request.Request{
		Name: b.t("Set cookies", "设置 Cookie"), Method: "GET", URL: "{{baseUrl}}/cookies/set?flavor=chocolate&size=large",
		Post: b.status("200") + b.test("The jar sent them back", "Cookie 罐将它们发回", `pm.expect(pm.response.json().cookies.flavor).to.eql("chocolate");`),
	})
	b.add("cookies-get", request.Request{
		Name: b.t("Read cookies", "读取 Cookie"), Method: "GET", URL: "{{baseUrl}}/cookies",
		Description: b.t("Open Cookies in the request's menu to see and edit the jar.", "在请求菜单中打开 Cookie，可以查看和编辑 Cookie 罐。"),
		Post:        b.status("200") + b.test("Both cookies are kept", "两个 Cookie 都已保存", `pm.expect(pm.response.json().cookies).to.include.keys("flavor", "size");`),
	})
	b.add("cookies-delete", request.Request{
		Name: b.t("Delete a cookie", "删除 Cookie"), Method: "GET", URL: "{{baseUrl}}/cookies/delete?flavor",
		Post: b.status("200") + b.test("flavor is gone", "flavor 已删除", `pm.expect(pm.response.json().cookies).to.not.have.property("flavor");`),
	})
}

func (b *builder) responseTypes() {
	b.dir("Response types", "响应类型",
		"The body viewer picks a view for each type: pretty JSON, XML, a rendered image, hex for binary.",
		"响应体查看器会为每种类型选择合适的视图：格式化 JSON、XML、图片预览、二进制的十六进制视图。")
	contentType := func(want string) string {
		return b.test("Content-Type is "+want, "Content-Type 为 "+want, `pm.expect(pm.response.headers.get("Content-Type")).to.include("`+want+`");`)
	}
	b.add("json", request.Request{
		Name: "JSON", Method: "GET", URL: "{{baseUrl}}/json",
		Description: b.t("Try the JSON tree, a JSONPath or jq filter, and Copy JSON path.", "试试 JSON 树、JSONPath 或 jq 过滤，以及复制 JSON 路径。"),
		Post:        b.status("200") + contentType("application/json"),
	})
	b.add("xml", request.Request{
		Name: "XML", Method: "GET", URL: "{{baseUrl}}/xml",
		Post: b.status("200") + contentType("xml") + b.test("It parses as XML", "可以解析为 XML", `pm.expect(xml2Json(pm.response.text())).to.be.an("object");`),
	})
	b.add("html", request.Request{
		Name: "HTML", Method: "GET", URL: "{{baseUrl}}/html",
		Post: b.status("200") + contentType("text/html") + b.test("cheerio reads it", "cheerio 可以读取", `var $ = cheerio.load(pm.response.text());
pm.expect($("body").length).to.eql(1);`),
	})
	b.add("text", request.Request{Name: b.t("Plain text", "纯文本"), Method: "GET", URL: "{{baseUrl}}/text", Post: b.status("200") + contentType("text/plain")})
	b.add("utf8", request.Request{Name: b.t("UTF-8 in many scripts", "多语言 UTF-8"), Method: "GET", URL: "{{baseUrl}}/encoding/utf8", Post: b.status("200") + contentType("charset=utf-8")})
	b.add("png", request.Request{Name: b.t("PNG image", "PNG 图片"), Method: "GET", URL: "{{baseUrl}}/image/png", Post: b.status("200") + contentType("image/png")})
	b.add("jpeg", request.Request{Name: b.t("JPEG image", "JPEG 图片"), Method: "GET", URL: "{{baseUrl}}/image/jpeg", Post: b.status("200") + contentType("image/jpeg")})
	b.add("svg", request.Request{Name: b.t("SVG image", "SVG 图片"), Method: "GET", URL: "{{baseUrl}}/image/svg", Post: b.status("200") + contentType("image/svg+xml")})
	b.add("bytes", request.Request{
		Name: b.t("Binary bytes", "二进制数据"), Method: "GET", URL: "{{baseUrl}}/bytes/1024",
		Description: b.t("1 KiB of random bytes; the body shows them as hex.", "1 KiB 随机字节，响应体以十六进制显示。"),
		Post:        b.status("200") + contentType("application/octet-stream"),
	})
	b.add("msgpack", request.Request{Name: "MessagePack", Method: "GET", URL: "{{baseUrl}}/msgpack", Post: b.status("200") + contentType("application/msgpack")})
	decoded := b.test("The body was decompressed", "响应体已解压", `pm.expect(pm.response.json().method).to.eql("GET");`)
	b.add("gzip", request.Request{Name: "gzip", Method: "GET", URL: "{{baseUrl}}/gzip", Post: b.status("200") + decoded})
	b.add("deflate", request.Request{Name: "deflate", Method: "GET", URL: "{{baseUrl}}/deflate", Post: b.status("200") + decoded})
	b.add("brotli", request.Request{Name: "Brotli", Method: "GET", URL: "{{baseUrl}}/brotli", Post: b.status("200") + decoded})
	b.add("stream", request.Request{
		Name: b.t("Streamed lines", "流式返回的行"), Method: "GET", URL: "{{baseUrl}}/stream/5",
		Description: b.t("Five JSON lines, flushed 100 ms apart.", "五行 JSON，每隔 100 毫秒发送一行。"),
		Post:        b.status("200") + b.test("Five lines arrived", "收到五行", `pm.expect(pm.response.text().trim().split("\n")).to.have.lengthOf(5);`),
	})
	b.add("large-json", request.Request{
		Name: b.t("Large JSON", "大型 JSON"), Method: "GET", URL: "{{baseUrl}}/large-json?items=2000",
		Description: b.t("Big enough to try body search, folding and the outline.", "足够大，可以试试响应体搜索、折叠和大纲。"),
		Post:        b.status("200") + b.test("It is large", "数据量很大", `pm.expect(pm.response.text().length).to.be.above(50000);`),
	})
}

func (b *builder) statusAndTiming() {
	b.dir("Status, redirects & timing", "状态码、重定向与耗时",
		"Status codes, redirect chains and slow answers, for trying Checks, the Timeline and network conditions.",
		"状态码、重定向链和慢响应，可用来试试检查项、时间线和网络条件。")
	for _, code := range []string{"201", "204", "404", "418", "429", "500", "503"} {
		b.add("status-"+code, request.Request{Name: code, Method: "GET", URL: "{{baseUrl}}/status/" + code, Checks: request.Checks{Status: code}})
	}
	b.add("redirects", request.Request{
		Name: b.t("Three redirects", "三次重定向"), Method: "GET", URL: "{{baseUrl}}/redirect/3",
		Description: b.t("The Timeline lists each hop.", "时间线会列出每一跳。"),
		Post:        b.status("200") + b.test("It ended at /get", "最终到达 /get", `pm.expect(pm.response.json().url).to.include("/get");`),
	})
	b.add("delay", request.Request{
		Name: b.t("A two-second answer", "两秒后响应"), Method: "GET", URL: "{{baseUrl}}/delay/2",
		Post: b.status("200") + b.test("It took about two seconds", "大约耗时两秒", `pm.expect(pm.response.responseTime).to.be.at.least(1900);`),
	})
	b.add("drip", request.Request{
		Name: b.t("A dripping body", "逐步到达的响应体"), Method: "GET", URL: "{{baseUrl}}/drip?duration=2&numbytes=10",
		Description: b.t("Ten bytes spread over two seconds: compare time to first byte with the total.", "十个字节分两秒送达：对比首字节时间与总耗时。"),
		Post:        b.status("200") + b.test("All ten bytes arrived", "十个字节全部送达", `pm.expect(pm.response.text()).to.have.lengthOf(10);`),
	})
}

func (b *builder) users() {
	b.dir("Users REST API", "用户 REST API",
		"A small stateful resource. Run the folder in order: it creates a user, edits it, deletes it and checks it is gone.",
		"一个小型有状态资源。按顺序运行整个文件夹：创建用户、修改、删除，并确认它已被删除。")
	b.add("users-list", request.Request{
		Name: b.t("List users, paginated", "分页列出用户"), Method: "GET", URL: "{{baseUrl}}/users?page=1&limit=2",
		Post: b.status("200") + b.test("One page of two", "每页两条", `var page = pm.response.json();
pm.expect(page.data).to.have.lengthOf(2);
pm.expect(page.total).to.be.at.least(3);`),
	})
	b.add("users-filter", request.Request{
		Name: b.t("Filter by role", "按角色筛选"), Method: "GET", URL: "{{baseUrl}}/users?role=admin",
		Post: b.status("200") + b.test("Only admins", "只有管理员", `pm.response.json().data.forEach(function (user) {
  pm.expect(user.role).to.eql("admin");
});`),
	})
	b.add("users-get", request.Request{
		Name: b.t("Get a user", "获取用户"), Method: "GET", URL: "{{baseUrl}}/users/{{userId}}",
		Post: b.status("200") + b.test("It has an ETag", "带有 ETag", `pm.response.to.have.header("ETag");
pm.collectionVariables.set("userEtag", pm.response.headers.get("ETag"));`),
	})
	b.add("users-conditional", request.Request{
		Name: b.t("Conditional GET", "条件 GET"), Method: "GET", URL: "{{baseUrl}}/users/{{userId}}",
		Headers:     "If-None-Match: {{userEtag}}",
		Description: b.t("Sends the ETag saved by Get a user; nothing changed, so the answer is 304.", "发送“获取用户”保存的 ETag；数据未变化，所以返回 304。"),
		Post:        b.status("304"),
	})
	b.add("users-create", request.Request{
		Name: b.t("Create a user", "创建用户"), Method: "POST", URL: "{{baseUrl}}/users", Headers: jsonHeader,
		Body: `{
  "name": "{{$randomFirstName}}",
  "email": "{{$randomEmail}}",
  "role": "viewer"
}`,
		Post: b.status("201") + b.test("It has an ID and a Location", "返回了 ID 和 Location", `pm.response.to.have.header("Location");
pm.collectionVariables.set("newUserId", pm.response.json().id);`),
	})
	b.add("users-replace", request.Request{
		Name: b.t("Replace the user", "替换用户"), Method: "PUT", URL: "{{baseUrl}}/users/{{newUserId}}", Headers: jsonHeader,
		Body: `{"name": "Margaret Hamilton", "email": "margaret@example.com", "role": "editor"}`,
		Post: b.status("200") + b.test("Replaced", "已替换", `pm.expect(pm.response.json().name).to.eql("Margaret Hamilton");`),
	})
	b.add("users-patch", request.Request{
		Name: b.t("Update one field", "更新单个字段"), Method: "PATCH", URL: "{{baseUrl}}/users/{{newUserId}}", Headers: jsonHeader,
		Body: `{"role": "admin"}`,
		Post: b.status("200") + b.test("Only the role changed", "只修改了角色", `var user = pm.response.json();
pm.expect(user.role).to.eql("admin");
pm.expect(user.name).to.eql("Margaret Hamilton");`),
	})
	b.add("users-delete", request.Request{Name: b.t("Delete the user", "删除用户"), Method: "DELETE", URL: "{{baseUrl}}/users/{{newUserId}}", Post: b.status("204")})
	b.add("users-gone", request.Request{
		Name: b.t("The deleted user is gone", "已删除的用户不存在"), Method: "GET", URL: "{{baseUrl}}/users/{{newUserId}}",
		Checks: request.Checks{Status: "404"},
		Post:   b.status("404"),
	})
	b.add("users-invalid", request.Request{
		Name: b.t("A validation error", "校验错误"), Method: "POST", URL: "{{baseUrl}}/users", Headers: jsonHeader,
		Body:   `{"name": "", "email": "not-an-email"}`,
		Checks: request.Checks{Status: "422"},
		Post:   b.status("422") + b.test("The bad field is named", "指出了出错的字段", `pm.expect(pm.response.json().fields).to.have.property("email");`),
	})
}

func (b *builder) scripts() {
	b.dir("Scripts & tests", "脚本与测试",
		"Pre-request scripts, test scripts and no-code Checks. Scripts run in a Postman-compatible sandbox with lodash, moment, crypto-js, cheerio, ajv and chai built in.",
		"前置脚本、测试脚本和无代码检查项。脚本运行在兼容 Postman 的沙箱中，内置 lodash、moment、crypto-js、cheerio、ajv 和 chai。")
	b.add("checks", request.Request{
		Name: b.t("Checks without code", "无代码检查项"), Method: "GET", URL: "{{baseUrl}}/get?lang=go",
		Description: b.t("The Checks tab tests the status, headers and JSON values without a script.", "检查项标签页无需脚本即可检查状态码、响应头和 JSON 值。"),
		Checks:      request.Checks{Status: "200", Headers: "Content-Type: application/json; charset=utf-8", JSON: `/args/lang = "go"`},
	})
	b.add("schema", request.Request{
		Name: b.t("Validate a JSON schema", "校验 JSON Schema"), Method: "GET", URL: "{{baseUrl}}/users/1",
		Post: b.status("200") + b.test("The user matches the schema", "用户数据符合 Schema", `pm.response.to.have.jsonSchema({
  type: "object",
  required: ["id", "name", "email", "role"],
  properties: {
    id: { type: "integer" },
    email: { type: "string", pattern: "@" },
    role: { enum: ["admin", "editor", "viewer"] }
  }
});`),
	})
	b.add("pre-request", request.Request{
		Name: b.t("Sign a request in a pre-request script", "在前置脚本中签名请求"), Method: "POST", URL: "{{baseUrl}}/post", Headers: jsonHeader,
		Body: `{"order": 42}`,
		Pre: `var CryptoJS = require("crypto-js");
var signature = CryptoJS.HmacSHA256("order-42", "playground-secret").toString();
pm.request.headers.add({ key: "X-Signature", value: signature });
pm.collectionVariables.set("expectedSignature", signature);`,
		Post: b.status("200") + b.test("The server got the signature", "服务器收到了签名", `pm.expect(pm.response.json().headers["X-Signature"]).to.eql(pm.collectionVariables.get("expectedSignature"));`),
	})
	b.add("libraries", request.Request{
		Name: b.t("Use lodash and moment", "使用 lodash 和 moment"), Method: "GET", URL: "{{baseUrl}}/users",
		Post: b.status("200") + b.test("lodash groups the users", "lodash 对用户分组", `var _ = require("lodash");
var byRole = _.groupBy(pm.response.json().data, "role");
pm.expect(_.keys(byRole)).to.include("admin");`) + b.test("moment reads the server's clock", "moment 读取服务器时间", `var moment = require("moment");
pm.expect(moment(pm.response.headers.get("Date"), "ddd, DD MMM YYYY HH:mm:ss").isValid()).to.be.true;`),
	})
	b.add("send-request", request.Request{
		Name: b.t("Send another request from a script", "在脚本中发送另一个请求"), Method: "GET", URL: "{{baseUrl}}/uuid",
		Post: b.status("200") + `pm.sendRequest(pm.collectionVariables.get("baseUrl") + "/time", function (err, res) {
  pm.test(` + quote(b.t("pm.sendRequest got the time", "pm.sendRequest 获取到了时间")) + `, function () {
    pm.expect(err).to.be.null;
    pm.expect(res.json()).to.have.property("unix");
  });
});
`,
	})
	b.add("console", request.Request{
		Name: b.t("Log to the console", "输出到控制台"), Method: "GET", URL: "{{baseUrl}}/ip",
		Description: b.t("console.log output appears in the Console panel.", "console.log 的输出显示在控制台面板中。"),
		Post: `console.log("origin", pm.response.json().origin, "in", pm.response.responseTime, "ms");
` + b.status("200"),
	})
}

package playground

import "github.com/baba983/vscroxy/internal/request"

func (b *builder) learn() {
	b.dir("Learn", "动手学 HTTP",
		"Allow 3–5 minutes per lesson. Follow Docs, then click the change above the response to compare sends. Leave edits unsaved to keep the starting examples.",
		"每课 3–5 分钟。跟着「文档」操作，点击响应上方的变化，对比两次请求。不保存修改就能保留原来的例子。")
	b.add("learn-cache-fresh", request.Request{
		Name: b.t("1 · Fresh or stale?", "1 · 缓存过期了吗？"), Method: "GET", URL: "{{baseUrl}}/learn/menu?seconds=60",
		Description: b.t(`1. Send. In the response Headers, find Cache-Control: max-age=60. A browser can reuse this menu for 60 seconds without asking again.

2. Change 60 to 0 in the URL and send again. Same menu, but now the saved copy needs checking immediately.

3. Click “Freshness limit: 60 s → 0 s” above the response to compare headers. Send always contacts the server. A browser may reuse an image without a second request.`, `1. 点击「发送」，在响应头里找 Cache-Control: max-age=60。60 秒内，浏览器可以直接用缓存里的菜单，不必再问服务器。

2. 把网址里的 60 改成 0，再发送。菜单没变，但缓存一存下来就过期了，再用之前得先核对。

3. 点击响应上方的「缓存有效期：60 秒 → 0 秒」对比响应头。这里每次发送都会访问服务器。浏览器可能直接用缓存里的图片，不再发请求。`),
		Post: b.status("200") + b.test("The menu has a freshness limit", "菜单有缓存有效期", `pm.expect(pm.response.headers.get("Cache-Control")).to.include("max-age=");
pm.expect(pm.response.json().today).to.eql("noodles");`),
	})
	b.add("learn-conditional-menu", request.Request{
		Name: b.t("2 · Ask what changed", "2 · 菜单变了吗？"), Method: "GET", URL: "{{baseUrl}}/learn/menu?seconds=0", Headers: `If-None-Match: "menu-0"`,
		Description: b.t(`1. Send. Our old menu differs, so we get 200 and a body. In the response Headers, ETag identifies this version: "menu-1".

2. In the request Headers, change If-None-Match to "menu-1" with quotes. Send again. The tags match: 304 means reuse the saved body.

3. Click “Status: 200 → 304” above the response to compare bodies. Look for 304 when your browser checks an expired file.`, `1. 发送请求。旧菜单和现在的不同，所以返回 200 和正文。响应头里的 ETag 是版本标记，这次是 "menu-1"。

2. 在请求头里把 If-None-Match 改成 "menu-1"，保留双引号。再发送。版本相同，304 表示可以沿用原来的正文。

3. 点击响应上方的「状态码：200 → 304」对比正文。抓浏览器流量时，看看检查过期文件时有没有 304。`),
		Post: b.test("Only a different version needs a body", "版本不同时才返回正文", `var tag = pm.response.headers.get("ETag");
pm.expect(tag).to.eql('"menu-1"');
var same = pm.request.headers.get("If-None-Match") === tag;
pm.response.to.have.status(same ? 304 : 200);
pm.expect(pm.response.text().length > 0).to.eql(!same);`),
	})
	const origin = "Origin: https://shop.example"
	b.add("learn-cors-simple", request.Request{
		Name: b.t("3a · Who can read?", "3a · 谁能读响应？"), Method: "GET", URL: "{{baseUrl}}/learn/cors", Headers: origin,
		Description: b.t(`1. Send this simple GET. Origin names the page making the request. The response header Access-Control-Allow-Origin lets that page read the stock count.

2. In request Headers, change shop to blog and resend. The permission disappears, yet you see 200. Browsers enforce cross-origin sharing (CORS); this app does not.

3. Click the change above the response to see the missing header. Next, open 3b to ask permission before sending.`, `1. 发送这个简单的 GET 请求。Origin 表示网页来自哪里。响应头 Access-Control-Allow-Origin 允许这个网页读取库存。

2. 在请求头里把 shop 改成 blog，再发送。许可没了，却仍能看到 200。浏览器会执行跨域资源共享（CORS）限制，本应用不会。

3. 点击响应上方的变化，看看少了哪个响应头。打开 3b，试试先问能不能发。`),
		Post: b.status("200") + b.test("Stock is readable here", "这里可以读取库存", `pm.expect(pm.response.json().stock).to.eql(5);`),
	})
	b.add("learn-cors-preflight", request.Request{
		Name: b.t("3b · Check permission", "3b · 跨域预检"), Method: "OPTIONS", URL: "{{baseUrl}}/learn/cors", Headers: origin + "\nAccess-Control-Request-Method: PUT",
		Description: b.t(`1. Send OPTIONS. This is a preflight: a browser asks before sending PUT. In response Headers, Access-Control-Allow-Methods lists GET and PUT.

2. In request Headers, change PUT to DELETE and resend. Still 204, but DELETE is missing from the list. A browser would stop here.

3. Click the change above the response to compare request headers. In your own traffic, look for OPTIONS with no follow-up. Check the allowed origin and methods.`, `1. 发送 OPTIONS。浏览器在发 PUT 前会先问是否允许，这叫预检。响应头 Access-Control-Allow-Methods 列出了 GET 和 PUT。

2. 在请求头里把 PUT 改成 DELETE，再发送。还是 204，但列表里没有 DELETE，浏览器就不会继续发送。

3. 点击响应上方的变化，对比请求头。抓自己的流量时，找找没有后续请求的 OPTIONS，核对允许的来源和方法。`),
		Post: b.status("204") + b.test("Only GET and PUT are listed", "只列出 GET 和 PUT", `pm.expect(pm.response.headers.get("Access-Control-Allow-Methods")).to.eql("GET, PUT");`),
	})
	b.add("learn-cookies-set", request.Request{
		Name: b.t("4a · Set a cookie", "4a · 写入 Cookie"), Method: "GET", URL: "{{baseUrl}}/learn/login?secure=0",
		Description: b.t(`1. Send. Open Cookies on the response side. Set-Cookie asks the client to remember a value for this host under /learn/cart. The value stays masked.

2. In a browser, HttpOnly hides it from page scripts. SameSite=Strict keeps it off cross-site requests. This app has no page context.

3. Send 4b first. Then change 0 to 1 here and resend. Secure turns true: it normally requires HTTPS.`, `1. 发送后打开响应区的「Cookie」。服务器通过 Set-Cookie 让客户端记住一个值，只用于当前主机的 /learn/cart 路径及其子路径。这里默认隐藏了值。

2. 在浏览器里，HttpOnly 不让网页脚本读取它，SameSite=Strict 不让跨站请求带上它。这里没有网页上下文。

3. 先发送 4b。再回来把 0 改成 1，重新发送。Secure 变成了 true，表示通常只能通过 HTTPS 发送。`),
		Post: b.status("204") + b.test("The cookie is scoped to the cart", "Cookie 限于购物车路径", `pm.expect(pm.response.headers.get("Set-Cookie")).to.include("Path=/learn/cart");`),
	})
	b.add("learn-cookies-scope", request.Request{
		Name: b.t("4b · Check the path", "4b · 换个路径"), Method: "GET", URL: "{{baseUrl}}/learn/cart",
		Description: b.t(`1. After 4a with secure=0, send. The body says lessonCookie: true. Change cart to news and resend. Now it says false.

2. Repeat 4a with secure=1. Try cart again over HTTP. Still true! This app treats 127.0.0.1 as secure, unlike an ordinary HTTP site.

3. In Live, compare the Cookie request headers. For a missing login in your own traffic, check the host, path and HTTPS first.`, `1. 用 secure=0 发过 4a 后，发送本请求。正文里的 lessonCookie 是 true。把 cart 改成 news 再发送，就变成了 false。

2. 用 secure=1 重发 4a。再通过 HTTP 访问 cart，居然还是 true！本应用把本机地址 127.0.0.1 视为安全地址，普通 HTTP 网站没有这个例外。

3. 在「实时」里对比请求头里的 Cookie。自己的登录状态丢了？先检查主机、路径和是否用了 HTTPS。`),
		Post: b.status("200") + b.test("The server reports cookie presence", "服务器报告是否收到 Cookie", `pm.expect(pm.response.json()).to.have.property("lessonCookie");`),
	})
	b.add("learn-redirects-post", request.Request{
		Name: b.t("5 · Follow a POST", "5 · 追踪 POST"), Method: "POST", URL: "{{baseUrl}}/learn/move/302", Headers: "Content-Type: text/plain", Body: "tea",
		Description: b.t(`1. Send. A 302 points to a new URL. Read method and data in the final body: this client followed with GET and dropped tea.

2. Change 302 to 307 in the URL and resend. Now POST and tea arrive together. Try 301 and 308, the permanent versions of 302 and 307.

3. In Live, follow the hops. When a form loses data in your traffic, check the first redirect code.`, `1. 点击发送。302 让客户端改去另一个网址。看最终响应正文里的 method 和 data：这里改用了 GET，没带上 tea。

2. 把网址里的 302 改成 307 再发送。这次 POST 和 tea 都到了。再试试 301 和 308，它们分别是 302 和 307 对应的永久重定向。

3. 在「实时」里追踪跳转。抓到表单数据丢失时，先看第一次跳转的状态码。`),
		Post: b.status("200") + b.test("The body travels only with POST", "只有 POST 带正文", `var echo = pm.response.json();
pm.expect(echo.data).to.eql(echo.method === "POST" ? "tea" : "");`),
	})
	b.add("learn-compression-poem", request.Request{
		Name: b.t("6 · Count the bytes", "6 · 压缩省了多少？"), Method: "GET", URL: "{{baseUrl}}/learn/poem", Headers: "Range: bytes=0-",
		HeaderList: []request.Field{{Name: "Range", Value: "bytes=0-"}, {Name: "Accept-Encoding", Value: "gzip", Disabled: true}},
		Description: b.t(`1. Send without Accept-Encoding. Range asks for all bytes and stops the app adding gzip automatically. Find Content-Length in response Headers: 1700 bytes.

2. In request Headers, check Accept-Encoding to allow gzip and resend. Click the change above the response and compare Content-Length in Response headers. The same poem takes fewer bytes because gzip compresses repeated lines.

3. In your traffic, look for Content-Encoding on large text files.`, `1. 发送，先不带 Accept-Encoding。Range 从第一个字节读到末尾，也让应用不自动添加 gzip。响应头 Content-Length 是 1700 字节。

2. 在请求头里勾选 Accept-Encoding，允许使用 gzip，再发送。点击响应上方的变化，在「响应头」里对比 Content-Length。诗没变，但 gzip 把重复的诗行压缩了，传输的字节更少。

3. 抓自己的流量时，看看大文本文件的响应头里有没有 Content-Encoding。`),
		Post: b.status("200") + b.test("The decoded poem is unchanged", "解压后的诗没变", `pm.expect(pm.response.text()).to.eql("Rain on the roof\n".repeat(100));`),
	})
	b.add("learn-tls-handshake", request.Request{
		Name: b.t("7 · Trust the server?", "7 · 证书可信吗？"), Method: "GET", URL: "{{httpsUrl}}/learn/tls", Settings: request.Settings{VerifyTLS: new(false)},
		Description: b.t(`1. Send. Before HTTP, a TLS handshake agrees on encryption and presents a certificate identifying the server. Find the version and certificate name in the body.

2. Only this request skips verification. In More → Settings, turn on TLS verification. Send again. The server signed its own certificate, so trust fails before HTTP. Leave this edit unsaved.

3. Turn verification off again, send, and open Insights → TLS to see the version, cipher and certificate explained. In Live, look for CONNECT: it opens the encrypted tunnel. On decrypted HTTPS traffic, Insights shows both TLS links.`, `1. 发送。传输 HTTP 数据前，双方先通过 TLS 握手商定加密方式，服务器出示证书表明身份。在正文里找到版本和证书名称。

2. 只有这个请求跳过了验证。在「更多 → 设置」里打开「TLS 验证」，再发送。服务器自己签发的证书不受信任，握手失败，HTTP 请求没能送达。不要保存这次修改。

3. 关掉验证再发送一次，打开「协议洞察 → TLS」，看看版本、密码套件和证书分别是什么意思。在「实时」里找 CONNECT，它用来建立隧道，传输加密数据。抓到已解密的 HTTPS 流量时，这里会显示两段 TLS 连接。`),
		Post: b.status("200") + b.test("The local server negotiated TLS", "本机服务器已协商 TLS 版本", `pm.expect(pm.response.json().version).to.include("TLS");
pm.expect(pm.response.json().certificate).to.eql("Playground");`),
	})
}

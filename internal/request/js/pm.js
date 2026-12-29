// The Postman-compatible script API. Go supplies `host` (variables, the
// request, the response, sends, the vault and test results) and Chai; this
// file shapes them into pm.*, console and the legacy globals Postman still
// runs: tests[...], postman.*, responseBody, responseCode and the like.
(function (global, host, chai) {
	"use strict";

	// The browser globals Postman's sandbox and its bundled libraries expect.
	// They point back at the same goja global object.
	if (!global.global) Object.defineProperty(global, "global", { value: global, writable: true, configurable: true });
	if (!global.window) Object.defineProperty(global, "window", { value: global, writable: true, configurable: true });

	// process is the small browser shim bundled libraries read; process.env
	// stays the app's environment for rule scripts, empty otherwise.
	var environment = host.env ? host.env : {};
	global.process = {
		env: Object.freeze(environment),
		browser: true,
		version: "",
		versions: {},
		platform: "browser",
		argv: [],
		pid: 0,
		cwd: function () { return "/"; },
		nextTick: function (fn) {
			var args = Array.prototype.slice.call(arguments, 1);
			Promise.resolve().then(function () { fn.apply(null, args); });
		},
	};
	// uuid's browser build uses crypto.getRandomValues; Go fills it.
	global.crypto = {
		getRandomValues: function (array) { return host.random(array); },
	};

	function text(v) {
		if (v === undefined || v === null) return "";
		if (typeof v === "string") return v;
		if (typeof v === "object") {
			try { return JSON.stringify(v); } catch (e) { return String(v); }
		}
		return String(v);
	}

	function format(values) {
		var parts = [];
		for (var i = 0; i < values.length; i++) {
			var v = values[i];
			parts.push(typeof v === "string" ? v : v instanceof Error ? String(v) : text(v));
		}
		return parts.join(" ");
	}

	function errorText(e) {
		if (e && typeof e === "object" && e.message !== undefined) {
			return (e.name && e.name !== "AssertionError" ? e.name + ": " : "") + e.message;
		}
		return text(e);
	}

	// Chai exposes expected and actual on assertion errors that carry a diff.
	// Keep a readable copy for the app instead of the one-line error message:
	// object keys are sorted so a run always shows the same side by side.
	var diffLimit = 64 * 1024;
	var diffMarker = "\n... [truncated]";

	function clipped(text) {
		return text.length <= diffLimit ? text : text.slice(0, diffLimit - diffMarker.length) + diffMarker;
	}

	function pretty(value, depth, stack) {
		if (value === null) return "null";
		if (typeof value !== "object" || typeof value === "function") return String(value);
		if (stack.indexOf(value) >= 0) return '"[Circular]"';
		if (Array.isArray(value)) {
			if (!value.length) return "[]";
			stack.push(value);
			var items = value.map(function (item) { return indent(depth + 1) + pretty(item, depth + 1, stack); });
			stack.pop();
			return "[\n" + items.join(",\n") + "\n" + indent(depth) + "]";
		}
		stack.push(value);
		var keys = Object.keys(value).sort();
		stack.pop();
		if (!keys.length) return "{}";
		stack.push(value);
		var lines = keys.map(function (key) {
			return indent(depth + 1) + JSON.stringify(key) + ": " + pretty(value[key], depth + 1, stack);
		});
		stack.pop();
		return "{\n" + lines.join(",\n") + "\n" + indent(depth) + "}";
	}

	function indent(depth) {
		var out = "";
		for (var i = 0; i < depth; i++) out += "  ";
		return out;
	}

	function diffText(value) {
		if (typeof value === "string") return clipped(value);
		if (value !== null && typeof value === "object" && typeof value.toJSON === "function") {
			try { value = value.toJSON(); } catch (e) { return clipped(String(value)); }
		}
		if (value !== null && typeof value === "object") {
			try { return clipped(pretty(value, 0, [])); } catch (e) { return clipped(String(value)); }
		}
		return clipped(String(value));
	}

	function diffOf(err) {
		if (!err || typeof err !== "object" || err.name !== "AssertionError" || err.showDiff !== true) return null;
		return { expected: diffText(err.expected), actual: diffText(err.actual), hasDiff: true };
	}

	// A variable scope. Only writable scopes get set, unset and clear.
	function scope(name, writable) {
		var s = {
			has: function (key) { return host.get(name, text(key)) !== undefined; },
			get: function (key) { return host.get(name, text(key)); },
			toObject: function () { return host.object(name); },
			replaceIn: function (template) { return host.replaceIn(text(template)); },
		};
		s.toJSON = s.toObject;
		if (writable) {
			s.set = function (key, value) { host.set(name, text(key), value, text(value)); };
			s.unset = function (key) { host.unset(name, text(key)); };
			s.clear = function () { host.clear(name); };
		}
		return s;
	}

	// A read-only view of [key, value] pairs with Postman's PropertyList calls.
	// Header names are case-insensitive; query keys and cookie names are not.
	function pairList(read, exact) {
		function all() {
			var pairs = read(), out = [];
			for (var i = 0; i < pairs.length; i++) out.push({ key: pairs[i][0], value: pairs[i][1] });
			return out;
		}
		function find(key) {
			var wanted = text(key), lower = wanted.toLowerCase(), list = all();
			for (var i = 0; i < list.length; i++) {
				var got = text(list[i].key);
				if (exact ? got === wanted : got.toLowerCase() === lower) return list[i];
			}
		}
		return {
			all: all,
			get: function (key) { var h = find(key); return h ? h.value : undefined; },
			one: function (key) { return find(key); },
			has: function (key, value) {
				var h = find(key);
				return !!h && (arguments.length < 2 || h.value === text(value));
			},
			count: function () { return all().length; },
			each: function (fn) { all().forEach(fn); },
			map: function (fn) { return all().map(fn); },
			filter: function (fn) { return all().filter(fn); },
			toObject: function () {
				var out = {}, list = all();
				for (var i = 0; i < list.length; i++) out[list[i].key] = list[i].value;
				return out;
			},
			toString: function () {
				return all().map(function (h) { return h.key + ": " + h.value; }).join("\n");
			},
		};
	}

	// header accepts {key, value}, "Key: value" or (key, value).
	function header(h, value) {
		if (typeof h === "string" && value !== undefined) return { key: h, value: text(value) };
		if (typeof h === "string") {
			var at = h.indexOf(":");
			return at < 0 ? { key: h.trim(), value: "" } : { key: h.slice(0, at).trim(), value: h.slice(at + 1).trim() };
		}
		return { key: text(h && h.key), value: text(h && h.value) };
	}

	function headerList(read, add, upsert, remove) {
		var list = pairList(read);
		if (add) {
			list.add = function (h, v) { h = header(h, v); add(h.key, h.value); };
			list.upsert = function (h, v) { h = header(h, v); upsert(h.key, h.value); };
			list.remove = function (key) { remove(typeof key === "object" ? text(key.key) : text(key)); };
			list.clear = function () { list.all().forEach(function (h) { remove(h.key); }); };
		}
		return list;
	}

	// Query parameters are kept as written: Postman neither decodes nor encodes.
	function splitURL(raw) {
		var hash = "", query = null, at = raw.indexOf("#");
		if (at >= 0) { hash = raw.slice(at); raw = raw.slice(0, at); }
		at = raw.indexOf("?");
		if (at >= 0) { query = raw.slice(at + 1); raw = raw.slice(0, at); }
		var params = [];
		if (query) {
			query.split("&").forEach(function (part) {
				if (part === "") return;
				var eq = part.indexOf("=");
				params.push(eq < 0 ? [part, null] : [part.slice(0, eq), part.slice(eq + 1)]);
			});
		}
		return { base: raw, params: params, hash: hash };
	}

	function joinURL(u) {
		var q = u.params.map(function (p) { return p[1] === null ? p[0] : p[0] + "=" + p[1]; }).join("&");
		return u.base + (u.params.length ? "?" + q : "") + u.hash;
	}

	function makeURL(get, set) {
		function edit(fn) { var u = splitURL(get()); fn(u); set(joinURL(u)); }
		function location() {
			var u = splitURL(get()), base = u.base, at = base.indexOf("://");
			var rest = at >= 0 ? base.slice(at + 3) : base, slash = rest.indexOf("/");
			var hostport = slash < 0 ? rest : rest.slice(0, slash);
			var path = slash < 0 ? undefined : rest.slice(slash).slice(1).split("/");
			var auth = hostport.lastIndexOf("@");
			if (auth >= 0) hostport = hostport.slice(auth + 1);
			var host = hostport, port;
			var colon = hostport.lastIndexOf(":");
			if (colon >= 0 && hostport.indexOf("]") < colon) {
				host = hostport.slice(0, colon);
				port = hostport.slice(colon + 1);
			}
			var hostParts = host;
			if (host.charAt(0) === "[" && host.indexOf("]") > 0) hostParts = [host];
			else if (host === "") hostParts = undefined;
			else hostParts = host.split(".");
			return { protocol: at >= 0 ? base.slice(0, at) : "", host: hostParts, port: port,
				path: path, hash: u.hash ? u.hash.slice(1) : undefined, params: u.params };
		}
		function rebuild(loc) {
			var host = loc.host === undefined ? "" : Array.isArray(loc.host) ? loc.host.join(".") : text(loc.host);
			var path = loc.path === undefined ? "" : "/" + (Array.isArray(loc.path) ? loc.path.join("/") : text(loc.path));
			var port = loc.port === undefined || loc.port === null || loc.port === "" ? "" : ":" + loc.port;
			var hash = loc.hash === undefined || loc.hash === "" ? "" : "#" + loc.hash;
			var query = (loc.params || []).map(function (p) { return p[1] === null ? p[0] : p[0] + "=" + p[1]; }).join("&");
			set((loc.protocol ? loc.protocol + "://" : "") + host + port + path + (query ? "?" + query : "") + hash);
		}
		function pathValue(value) {
			if (value === undefined || value === null) return undefined;
			if (Array.isArray(value)) return value.map(function (v) { return text(v); });
			return text(value).replace(/^\/+/, "").split("/");
		}
		var query = pairList(function () {
			return splitURL(get()).params.map(function (p) { return [p[0], p[1] === null ? "" : p[1]]; });
		}, true);
		query.add = function (p, v) { p = typeof p === "string" && v === undefined ? splitURL("?" + p).params[0] || [p, null] : [text(p.key !== undefined ? p.key : p), text(p.value !== undefined ? p.value : v)]; edit(function (u) { u.params.push(p); }); };
		query.upsert = function (p, v) {
			var key = text(p.key !== undefined ? p.key : p), value = text(p.value !== undefined ? p.value : v);
			edit(function (u) {
				for (var i = 0; i < u.params.length; i++) if (u.params[i][0] === key) { u.params[i][1] = value; return; }
				u.params.push([key, value]);
			});
		};
		query.remove = function (key) {
			key = text(typeof key === "object" ? key.key : key);
			edit(function (u) { u.params = u.params.filter(function (p) { return p[0] !== key; }); });
		};
		query.clear = function () { edit(function (u) { u.params = []; }); };
		var variables = pairList(function () {
			var path = location().path || [];
			return path.filter(function (part) { return part.charAt(0) === ":"; }).map(function (part) { return [part.slice(1), ""]; });
		}, true);
		return {
			query: query,
			variables: variables,
			toString: function () { return get(); },
			toJSON: function () { return get(); },
			getRaw: function () { return get(); },
			update: function (raw) { set(text(raw)); },
			getHost: function () { var host = location().host; return host ? host.join(".") : ""; },
			getPath: function () { var path = location().path; return path === undefined ? "/" : "/" + path.join("/"); },
			getPathWithQuery: function () { var path = this.getPath(), query = this.getQueryString(); return query ? path + "?" + query : path; },
			getQueryString: function () { return joinURL({ base: "", params: splitURL(get()).params, hash: "" }).slice(1); },
			getRemote: function () { var loc = location(), host = loc.host ? loc.host.join(".") : ""; return loc.port ? host + ":" + loc.port : host; },
			get protocol() { return location().protocol; },
			set protocol(v) { var loc = location(); loc.protocol = text(v).replace(/:\/\/$/, ""); rebuild(loc); },
			get host() { return location().host; },
			set host(v) { var loc = location(); loc.host = Array.isArray(v) ? v.map(function (p) { return text(p); }) : text(v).split("."); rebuild(loc); },
			get port() { return location().port; },
			set port(v) { var loc = location(); loc.port = text(v); rebuild(loc); },
			get path() { return location().path; },
			set path(v) { var loc = location(); loc.path = pathValue(v); rebuild(loc); },
			get hash() { return location().hash; },
			set hash(v) { var loc = location(); loc.hash = text(v).replace(/^#/, ""); rebuild(loc); },
			addQueryParams: function (params) { [].concat(params).forEach(function (p) { query.add(p); }); },
			removeQueryParams: function (keys) { [].concat(keys).forEach(function (k) { query.remove(k); }); },
		};
	}

	function readOnlyRequest() { throw new Error("pm.request is read-only in this script phase"); }

	function makeRequest(r) {
		var set = r.readOnly ? readOnlyRequest : r.set;
		var url = makeURL(function () { return r.get("url"); }, function (v) { set("url", v); });
		var headers = headerList(r.headers, r.readOnly ? readOnlyRequest : r.add,
			r.readOnly ? readOnlyRequest : r.upsert, r.readOnly ? readOnlyRequest : r.remove);
		function body() {
			var mode = r.mode ? r.mode() : "";
			if (mode === "Multipart" && r.form) {
				var formdata = r.form();
				return {
					mode: "formdata",
					formdata: formdata,
					get raw() { return r.get("body"); },
					set raw(v) { set("body", text(v)); },
					toString: function () {
						return formdata.map(function (f) { return f.key + "=" + (f.type === "file" ? f.src : f.value); }).join("&");
					},
					update: function (v) { set("body", typeof v === "object" && v !== null && "raw" in v ? text(v.raw) : text(v)); },
					isEmpty: function () { return formdata.length === 0; },
				};
			}
			return {
				mode: "raw",
				get raw() { return r.get("body"); },
				set raw(v) { set("body", text(v)); },
				toString: function () { return r.get("body"); },
				update: function (v) { set("body", typeof v === "object" && v !== null && "raw" in v ? text(v.raw) : text(v)); },
				isEmpty: function () { return r.get("body") === ""; },
			};
		}
		var request = {
			get method() { return r.get("method"); },
			set method(v) { set("method", text(v)); },
			get url() { return url; },
			set url(v) { set("url", typeof v === "object" && v !== null && v.raw !== undefined ? text(v.raw) : text(String(v))); },
			headers: headers,
			get body() { return body(); },
			set body(v) { body().update(v); },
			// bodyBase64 reads the exact request bytes, including a binary body
			// that body.raw cannot show.
			bodyBase64: function () { return r.bodyBase64(); },
			addHeader: headers.add || function () {},
			removeHeader: headers.remove || function () {},
			upsertHeader: headers.upsert || function () {},
			addQueryParams: url.addQueryParams,
			removeQueryParams: url.removeQueryParams,
			toJSON: function () { return { method: r.get("method"), url: r.get("url"), header: headers.all(), body: body() }; },
		};
		if (r.auth) request.auth = makeAuth(r.auth);
		return request;
	}

	// makeAuth is pm.request.auth: type is a Postman name (bearer, basic, apikey,
	// digest, noauth), and get/set read and write a field such as token.
	function makeAuth(a) {
		return {
			get type() { return a.type(); },
			set type(v) { a.setType(text(v)); },
			get: function (name) { return a.get(text(name)); },
			set: function (name, value) { a.set(text(name), text(value)); },
		};
	}

	function parseJSON(body) {
		try { return JSON.parse(body); } catch (e) { throw new SyntaxError("The response body is not JSON: " + e.message); }
	}

	// Match chai-postman's Ajv defaults without exposing the validator as a
	// global. A fresh instance per assertion keeps options and schemas local.
	var Ajv;
	chai.Assertion.addMethod("jsonSchema", function (schema, options) {
		new chai.Assertion(schema).to.be.an("object");
		if (!Ajv) Ajv = host.ajv();
		var ajv = new Ajv(Object.assign({ allErrors: true, logger: false }, options));
		var validate = ajv.compile(schema);
		// These assertions are synchronous; a Promise must never count as a pass.
		if (validate.$async) throw new Error("Asynchronous JSON schemas are not supported");
		var valid = validate(this._obj);
		this.assert(valid,
			"expected data to satisfy schema but found following errors: \n" + ajv.errorsText(validate.errors),
			"expected data to not satisfy schema", true, valid);
	});

	// jsonPath reads "a.b[0].c" from a parsed body; found is false when absent.
	function jsonPath(value, path) {
		var parts = String(path).replace(/\[(\d+)\]/g, ".$1").split(".").filter(Boolean);
		for (var i = 0; i < parts.length; i++) {
			if (value === null || typeof value !== "object" || !(parts[i] in value)) return { found: false };
			value = value[parts[i]];
		}
		return { found: true, value: value };
	}

	// assertions are pm.response.to.*: the Postman Chai plugin's response checks.
	function assertions(res, negate) {
		var a = {};
		["to", "be", "have", "a", "an", "and", "is", "with", "that", "which", "has"].forEach(function (word) {
			Object.defineProperty(a, word, { get: function () { return a; } });
		});
		Object.defineProperty(a, "not", { get: function () { return assertions(res, !negate); } });
		function check(pass, message) {
			if (pass === negate) throw new chai.AssertionError((negate ? "expected response not " : "expected response ") + message);
		}
		function between(lo, hi, label) {
			return function () { check(res.code >= lo && res.code <= hi, "to be " + label + " but got status " + res.code); return a; };
		}
		function exactly(code, label) {
			return function () { check(res.code === code, "to be " + label + " (" + code + ") but got status " + res.code); return a; };
		}
		var getters = {
			ok: exactly(200, "OK"), accepted: exactly(202, "accepted"), badRequest: exactly(400, "a bad request"),
			unauthorized: exactly(401, "unauthorized"), unauthorised: exactly(401, "unauthorised"),
			forbidden: exactly(403, "forbidden"), notFound: exactly(404, "not found"), rateLimited: exactly(429, "rate limited"),
			info: between(100, 199, "informational"), success: between(200, 299, "successful"),
			redirection: between(300, 399, "a redirection"), clientError: between(400, 499, "a client error"),
			serverError: between(500, 599, "a server error"), error: between(400, 599, "an error"),
			json: function () {
				var parsed = true;
				try { JSON.parse(res.text()); } catch (e) { parsed = false; }
				check(parsed, "to have a JSON body");
				return a;
			},
			withBody: function () { check(res.text() !== "", "to have a body"); return a; },
		};
		Object.keys(getters).forEach(function (name) { Object.defineProperty(a, name, { get: getters[name] }); });
		a.status = function (want) {
			if (typeof want === "number") check(res.code === want, "to have status code " + want + " but got " + res.code);
			else check(res.status === text(want), "to have status reason " + text(want) + " but got " + res.status);
			return a;
		};
		a.header = function (key, value) {
			if (arguments.length < 2) check(res.headers.has(key), "to have header " + key);
			else check(res.headers.get(key) === text(value), "to have header " + key + ": " + text(value) + " but got " + text(res.headers.get(key)));
			return a;
		};
		a.body = function (want) {
			var body = res.text();
			if (arguments.length === 0) check(body !== "", "to have a body");
			else if (want instanceof RegExp) check(want.test(body), "body to match " + want);
			else check(body === text(want), "body to equal " + text(want));
			return a;
		};
		a.jsonBody = function (path, value) {
			var body;
			try { body = JSON.parse(res.text()); } catch (e) { check(false, "to have a JSON body"); return a; }
			if (arguments.length === 0) { check(true, "to have a JSON body"); return a; }
			if (typeof path === "object") { check(chai.util.eql(body, path), "JSON body to deeply equal " + text(path)); return a; }
			var got = jsonPath(body, path);
			if (arguments.length < 2) check(got.found, "JSON body to have " + path);
			else check(got.found && chai.util.eql(got.value, value), "JSON body " + path + " to equal " + text(value) + " but got " + text(got.value));
			return a;
		};
		a.responseTime = { below: function (ms) { check(res.responseTime < ms, "time to be below " + ms + " ms but took " + res.responseTime); return a; } };
		a.jsonSchema = function (schema, options) {
			var assertion = new chai.Assertion(res.json());
			if (negate) assertion = assertion.not;
			assertion.jsonSchema(schema, options);
			return a;
		};
		return a;
	}

	// makeWebSocket is pm.websocket in a message script: frames sent to the
	// server after this message, and an optional close.
	function makeWebSocket(w) {
		return {
			send: function (v) { return w.send(text(v)); },
			sendBase64: function (v) { return w.sendBase64(text(v)); },
			close: function (code, reason) {
				return w.close(code === undefined ? 1000 : Number(code), reason === undefined ? "" : text(reason));
			},
		};
	}

	// makeResponse is pm.response. A rule script's response is editable: code
	// can be assigned, headers changed and setBody replaces the body.
	// responseCookies is pm.response.cookies: each Set-Cookie header's name and
	// value, split at the first "=", without its attributes.
	function responseCookies(read) {
		var list = [], pairs = read();
		for (var i = 0; i < pairs.length; i++) {
			if (String(pairs[i][0]).toLowerCase() !== "set-cookie") continue;
			var pair = String(pairs[i][1]).split(";")[0], eq = pair.indexOf("=");
			if (eq > 0) list.push([pair.slice(0, eq).trim(), pair.slice(eq + 1).trim()]);
		}
		return pairList(function () { return list; }, true);
	}

	function makeResponse(r) {
		var res = {
			code: r.code,
			status: r.status,
			responseTime: r.time,
			responseSize: r.size,
			headers: headerList(r.headers, r.add, r.upsert, r.remove),
			text: function () { return r.body; },
			// bodyBase64 reads the exact bytes, including a binary body that
			// text() cannot show.
			bodyBase64: function () { return r.bodyBase64(); },
			json: function () { return parseJSON(r.body); },
			reason: function () { return r.status; },
			size: function () { return { body: r.body.length, total: r.size }; },
			cookies: responseCookies(r.headers),
		};
		res.stream = r.body;
		if (r.setCode) {
			Object.defineProperty(res, "code", {
				enumerable: true,
				get: function () { return r.code; },
				set: function (v) { r.status = r.setCode(Number(v)); r.code = Number(v); res.status = r.status; },
			});
			res.setBody = function (v) {
				r.body = typeof v === "string" ? v : JSON.stringify(v);
				r.setBody(r.body);
				res.stream = r.body;
			};
		}
		Object.defineProperty(res, "to", { get: function () { return assertions(res, false); } });
		return res;
	}

	// sendDefinition turns pm.sendRequest's argument into what host.send takes.
	function sendDefinition(def) {
		if (typeof def === "string") return { method: "GET", url: def, header: [], mode: "Raw", body: "", form: [] };
		var url = def.url;
		if (url && typeof url === "object") url = url.raw !== undefined ? url.raw : String(url);
		var headers = [], h = def.header !== undefined ? def.header : def.headers;
		function addHeader(one) {
			if (!one || one.disabled) return;
			one = header(one);
			if (one.key) headers.push([one.key, one.value]);
		}
		if (typeof h === "string") h = h.split("\n");
		if (Array.isArray(h)) {
			h.forEach(addHeader);
		} else if (h && typeof h === "object") {
			if (h.key !== undefined) addHeader(h);
			else if (typeof h.each === "function") h.each(addHeader);
			else if (typeof h.all === "function") h.all().forEach(addHeader);
			else if (typeof h.toObject === "function") {
				var pairs = h.toObject();
				Object.keys(pairs).forEach(function (k) { headers.push([k, text(pairs[k])]); });
			} else {
				Object.keys(h).forEach(function (k) { headers.push([k, text(h[k])]); });
			}
		}
		var out = { method: text(def.method || "GET"), url: text(url), header: headers, mode: "Raw", body: "", form: [] };
		var body = def.body;
		if (typeof body === "string") out.body = body;
		else if (body && typeof body === "object") {
			var fields = function (list, files) {
				return (list || []).filter(function (f) { return !f.disabled; }).map(function (f) {
					var file = files && f.type === "file";
					return { name: text(f.key), value: text(file ? f.src : f.value), file: !!file, contentType: f.contentType === undefined ? "" : text(f.contentType) };
				});
			};
			if (body.mode === "urlencoded") { out.mode = "URL encoded"; out.form = fields(body.urlencoded, false); }
			else if (body.mode === "formdata") { out.mode = "Multipart"; out.form = fields(body.formdata, true); }
			else if (body.mode === "graphql") {
				var gql = body.graphql || {};
				out.body = JSON.stringify({ query: gql.query, variables: typeof gql.variables === "string" ? JSON.parse(gql.variables || "{}") : gql.variables || {} });
				if (!headers.some(function (one) { return one[0].toLowerCase() === "content-type"; })) headers.push(["Content-Type", "application/json"]);
			} else out.body = text(body.raw);
		}
		return out;
	}

	var results = [];
	function record(name, fn) {
		var entry = { name: text(name), pass: false, error: "", skipped: false, pending: true, expected: "", actual: "", hasDiff: false };
		results.push(entry);
		function settle(err) {
			if (!entry.pending) return;
			entry.pending = false;
			entry.pass = !err;
			entry.error = err ? errorText(err) : "";
			var diff = diffOf(err);
			if (diff) {
				entry.expected = diff.expected;
				entry.actual = diff.actual;
				entry.hasDiff = true;
				}
				}
				try {
			if (typeof fn !== "function") settle(new TypeError("pm.test needs a function"));
			else if (fn.length > 0) fn(function (err) { settle(err); });
			else {
				var out = fn();
				if (out && typeof out.then === "function") out.then(function () { settle(); }, settle);
				else settle();
			}
		} catch (e) {
			settle(e);
		}
	}

	var location = Array.prototype.slice.call(host.info.location);
	var pm = {
		info: {
			eventName: host.info.eventName,
			iteration: host.info.iteration,
			iterationCount: host.info.iterationCount,
			requestName: host.info.requestName,
			requestId: host.info.requestId,
		},
		environment: scope("environment", true),
		globals: scope("globals", true),
		collectionVariables: scope("collectionVariables", true),
		variables: scope("variables", true),
		iterationData: scope("iterationData", false),
		expect: chai.expect,
		test: function (name, fn) { record(name, fn); return pm; },
		sendRequest: function (def, callback) {
			var res, failure = null;
			try {
				var d = sendDefinition(def);
				res = makeResponse(host.send(d.method, d.url, d.header, d.mode, d.body, d.form));
			} catch (e) { failure = e; }
			if (typeof callback === "function") callback(failure, res);
			return failure ? Promise.reject(failure) : Promise.resolve(res);
		},
		execution: {
			location: location,
			skipRequest: function () { host.skip(); },
			setNextRequest: function (name) { host.next(name === null || name === undefined ? null : text(name)); },
			runRequest: function (id, options) {
				var res, failure = null;
				try {
					var overrides = (options && options.variables) || {};
					var pairs = Object.keys(overrides).map(function (k) { return [k, text(overrides[k])]; });
					var got = host.runRequest(text(id || ""), pairs);
					res = got === null ? null : makeResponse(got);
				} catch (e) { failure = e; }
				return failure ? Promise.reject(failure) : Promise.resolve(res);
			},
		},
		cookies: (function () {
			var list = pairList(host.cookies, true);
			return { has: function (n) { return list.has(n); }, get: function (n) { return list.get(n); }, toObject: list.toObject,
				jar: function () { return cookieJar; } };
		})(),
		vault: {
			get: function (name) { try { return Promise.resolve(host.vault("get", text(name), "")); } catch (e) { return Promise.reject(e); } },
			set: function (name, value) { try { host.vault("set", text(name), text(value)); return Promise.resolve(); } catch (e) { return Promise.reject(e); } },
			unset: function (name) { try { host.vault("unset", text(name), ""); return Promise.resolve(); } catch (e) { return Promise.reject(e); } },
		},
		visualizer: { set: function () { host.log("warning", "pm.visualizer is not supported; the template was ignored"); }, clear: function () {} },
		// Rule scripts may mark the capture row they act on.
		[host.appName]: host.mark ? {
			mark: function (color, strike) { host.mark(color ? text(color) : "", !!strike); },
		} : undefined,
		require: function (name) { return global.require(name); },
	};
	// cookieJar is pm.cookies.jar(): each method takes an optional callback
	// (error, value), runs at once and returns a Promise, as pm.sendRequest does.
	var cookieJar = {
		get: function (url, name, callback) { return jarCall("get", url, name, "", callback); },
		getAll: function (url, callback) { return jarCall("getAll", url, "", "", callback); },
		set: function (url, name, value, callback) { return jarCall("set", url, name, value, callback); },
		unset: function (url, name, callback) { return jarCall("unset", url, name, "", callback); },
		clear: function (url, callback) { return jarCall("clear", url, "", "", callback); },
	};
	function jarCall(op, url, name, value, callback) {
		var result, failure = null;
		try { result = host.jar(op, text(url), text(name), text(value)); } catch (e) { failure = e; }
		if (typeof callback === "function") callback(failure, result);
		return failure ? Promise.reject(failure) : Promise.resolve(result);
	}
	pm.environment.name = host.info.environment;
	pm.test.skip = function (name) { results.push({ name: text(name), pass: true, skipped: true, error: "", pending: false, expected: "", actual: "", hasDiff: false }); return pm; };
	pm.test.index = function () { return results.length; };
	pm.execution.location.current = location[location.length - 1];
	pm.expect.fail = chai.assert.fail;
	if (host.request) pm.request = makeRequest(host.request);
	if (host.request && host.request.readOnly) {
		var mockRequest = pm.request;
		Object.defineProperty(pm, "request", { get: function () { return mockRequest; }, set: readOnlyRequest });
	}
	if (host.response) pm.response = makeResponse(host.response);
	if (host.websocket) pm.websocket = makeWebSocket(host.websocket);
	if (host.mockState) {
		pm.mock = { state: {
			get: function (key) { return host.mockState.get(text(key)); },
			set: function (key, value) { host.mockState.set(text(key), text(value)); },
			unset: function (key) { host.mockState.unset(text(key)); },
			clear: function () { host.mockState.clear(); },
			toObject: function () { return host.mockState.object(); },
			replaceIn: function (template) {
				return text(template).replace(/\{\{([^{}]+)\}\}/g, function (whole, name) {
					var value = host.mockState.get(text(name).trim());
					return value === undefined ? whole : text(value);
				});
			}
		} };
	}
	global.pm = pm;

	global.console = {
		log: function () { host.log("log", format(arguments)); },
		info: function () { host.log("log", format(arguments)); },
		debug: function () { host.log("log", format(arguments)); },
		warn: function () { host.log("warning", format(arguments)); },
		error: function () { host.log("error", format(arguments)); },
		clear: function () {},
	};
	var lodash, cryptojs, moment, addons = {}, modules = {};
	// builtin resolves the Postman sandbox's built-in modules. The ones with
	// host setup are special; the rest are compiled bundles loaded on first
	// require and cached for this script only.
	function builtin(name) {
		if (name === "chai") return chai;
		if (name === "atob") return global.atob;
		if (name === "btoa") return global.btoa;
		if (name === "lodash") return lodash || (lodash = host.lodash());
		if (name === "crypto-js") return cryptojs || (cryptojs = host.cryptojs());
		if (name === "moment") return moment || (moment = host.moment());
		if (name === "xml2Json") return global.xml2Json;
		if (Object.prototype.hasOwnProperty.call(modules, name)) return modules[name];
		var loaded = host.library(name);
		if (loaded !== undefined) {
			modules[name] = loaded;
			return loaded;
		}
	}
	global.require = function (name) {
		name = text(name);
		var value = builtin(name);
		if (value !== undefined) return value;
		// An addon: the user's module, run once per script. One that requires
		// itself while loading gets what it has exported so far, as in Node.
		if (Object.prototype.hasOwnProperty.call(addons, name)) return addons[name].exports;
		var load = host.addon(name);
		if (typeof load === "function") {
			var module = { exports: {} };
			addons[name] = module;
			try {
				load(module, module.exports, global.require);
			} catch (e) {
				delete addons[name];
				throw e;
			}
			return module.exports;
		}
		throw new Error("require(\"" + name + "\") is not available: use a Postman sandbox library or an addon in Tools → Scripts → Addons");
	};
	global.atob = host.atob;
	global.btoa = host.btoa;
	global.setTimeout = host.setTimeout;
	global.setInterval = host.setInterval;
	global.setImmediate = host.setImmediate;
	global.clearTimeout = host.clearTimeout;
	global.clearInterval = host.clearInterval;
	global.clearImmediate = host.clearImmediate;
	global.queueMicrotask = function (fn) {
		var args = Array.prototype.slice.call(arguments, 1);
		Promise.resolve().then(function () { fn.apply(null, args); });
	};

	// Postman's legacy library globals. They load on first access, like the
	// require names they mirror, and then become ordinary values.
	function lazy(name, load) {
		Object.defineProperty(global, name, {
			configurable: true,
			enumerable: false,
			get: function () {
				// Clear the getter before loading: a bundle that reads the
				// global while it initializes must not re-enter it.
				Object.defineProperty(global, name, { value: undefined, writable: true, configurable: true });
				var value = load();
				Object.defineProperty(global, name, { value: value, writable: true, configurable: true });
				return value;
			},
			set: function (value) {
				Object.defineProperty(global, name, { value: value, writable: true, configurable: true });
			},
		});
	}
	lazy("Buffer", function () { return host.library("buffer").Buffer; });
	lazy("_", function () { return global.require("lodash"); });
	lazy("CryptoJS", function () { return global.require("crypto-js"); });
	lazy("tv4", function () { return global.require("tv4"); });
	lazy("cheerio", function () { return global.require("cheerio"); });
	lazy("Backbone", function () { return global.require("backbone"); });
	global.xml2Json = function (value) {
		var xml2js = global.require("xml2js"), result = {};
		xml2js.parseString(value, { explicitArray: false, async: false, trim: true, mergeAttrs: false },
			function (_, parsed) { result = parsed; });
		return result;
	};

	// Legacy Postman globals.
	global.tests = {};
	global.postman = {
		setEnvironmentVariable: pm.environment.set,
		getEnvironmentVariable: pm.environment.get,
		clearEnvironmentVariable: pm.environment.unset,
		setGlobalVariable: pm.globals.set,
		getGlobalVariable: pm.globals.get,
		clearGlobalVariable: pm.globals.unset,
		setNextRequest: pm.execution.setNextRequest,
		getResponseHeader: function (name) {
			if (!host.response) return null;
			var wanted = text(name).toLowerCase(), list = pm.response.headers.all(), found = null;
			for (var i = 0; i < list.length; i++) {
				if (text(list[i].key).toLowerCase() === wanted) found = list[i].value;
			}
			return found;
		},
		getResponseCookie: function (name) {
			if (!host.response) return null;
			var cookie = pm.response.cookies.one(name);
			return cookie ? { name: cookie.key, value: cookie.value } : null;
		},
	};
	if (host.response) {
		global.responseBody = host.response.body;
		global.responseCode = { code: host.response.code, name: host.response.status, detail: host.response.status };
		global.responseTime = host.response.time;
		global.responseHeaders = pm.response.headers.toObject();
	}

	// finish reports every test: pm.test and tests[...] alike.
	return function finish() {
		Object.keys(global.tests).forEach(function (name) {
			results.push({ name: name, pass: !!global.tests[name], error: "", skipped: false, pending: false, expected: "", actual: "", hasDiff: false });
		});
		return results.map(function (r) {
			return r.pending ? { name: r.name, pass: false, error: "The test did not finish", skipped: false, expected: "", actual: "", hasDiff: false } : r;
		});
	};
});

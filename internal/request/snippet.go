package request

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/http/httpguts"
)

// SnippetLanguages lists the languages Snippet writes, in menu order.
var SnippetLanguages = []string{
	"JavaScript (fetch)", "Node.js (fetch)", "PowerShell", "Node.js (axios)",
	"Python (requests)", "Go (net/http)", "HTTPie",
	"Swift (URLSession)", "Kotlin (OkHttp)", "Java (java.net.http)",
	"C# (HttpClient)", "PHP (cURL)", "Ruby (Net::HTTP)", "Rust (reqwest)",
	"Dart (http)", "C (libcurl)", "Objective-C (NSURLSession)", "wget",
	"PHP (Guzzle)", "C# (RestSharp)",
}

// errBinarySnippet is returned when a language cannot carry a body without
// a source file to read it from.
var errBinarySnippet = errors.New("the body is binary; copy it as cURL instead")

// snippetSkip are the headers every client computes itself. Host is kept
// only when it names another host than the URL does.
var snippetSkip = map[string]bool{
	"Content-Length":    true,
	"Host":              true,
	"Connection":        true,
	"Transfer-Encoding": true,
	"Proxy-Connection":  true,
	"Keep-Alive":        true,
	"Te":                true,
	"Upgrade":           true,
}

// snippetHeader is a header and all its values, in the order sent.
type snippetHeader struct {
	name   string
	values []string
}

// Snippet writes code that sends req in language.
func Snippet(language string, req *Prepared) (string, error) {
	if req.BodyFile != "" && req.Body == "" && !snippetReadsFile(language) {
		return "", errBinarySnippet
	}
	if !utf8.ValidString(req.Body) && (req.BodyFile == "" || !snippetReadsFile(language)) {
		return "", errBinarySnippet
	}
	method := cmp.Or(req.Method, "GET")
	if !httpguts.ValidHeaderFieldName(method) {
		return "", fmt.Errorf("invalid HTTP method %q", method)
	}
	var headers []snippetHeader
	for _, name := range slices.Sorted(maps.Keys(req.Header)) {
		values := req.Header[name]
		if !httpguts.ValidHeaderFieldName(name) {
			return "", fmt.Errorf("invalid request header name %q", name)
		}
		for _, v := range values {
			if !httpguts.ValidHeaderFieldValue(v) {
				return "", fmt.Errorf("invalid value for request header %s", name)
			}
		}
		canonical := http.CanonicalHeaderKey(name)
		if isMultipart(req) && canonical == "Content-Type" {
			// The multipart client writes its own boundary; a prepared
			// Content-Type carries a boundary this snippet cannot reuse.
			continue
		}
		if len(values) == 0 || snippetSkip[canonical] && !(canonical == "Host" && otherHost(req.URL, values[0])) {
			continue
		}
		if canonical == "Host" {
			values = values[:1]
		}
		headers = append(headers, snippetHeader{name, values})
	}
	switch language {
	case "JavaScript (fetch)":
		return fetchSnippet(method, req, headers, false)
	case "Node.js (fetch)":
		return fetchSnippet(method, req, headers, true)
	case "PowerShell":
		return powerShellSnippet(method, req, headers)
	case "Node.js (axios)":
		return axiosSnippet(method, req, headers), nil
	case "Python (requests)":
		return pythonSnippet(method, req, headers)
	case "Go (net/http)":
		return goSnippet(method, req, headers), nil
	case "HTTPie":
		return httpieSnippet(method, req, headers)
	case "Swift (URLSession)":
		return swiftSnippet(method, req, headers)
	case "Kotlin (OkHttp)":
		return kotlinSnippet(method, req, headers)
	case "Java (java.net.http)":
		return javaSnippet(method, req, headers)
	case "C# (HttpClient)":
		return csharpSnippet(method, req, headers)
	case "PHP (cURL)":
		return phpSnippet(method, req, headers)
	case "Ruby (Net::HTTP)":
		return rubySnippet(method, req, headers)
	case "Rust (reqwest)":
		return rustSnippet(method, req, headers)
	case "Dart (http)":
		return dartSnippet(method, req, headers)
	case "C (libcurl)":
		return cSnippet(method, req, headers)
	case "Objective-C (NSURLSession)":
		return objcSnippet(method, req, headers)
	case "wget":
		return wgetSnippet(method, req, headers)
	case "PHP (Guzzle)":
		return guzzleSnippet(method, req, headers)
	case "C# (RestSharp)":
		return restsharpSnippet(method, req, headers)
	}
	return "", fmt.Errorf("no code snippet for %q", language)
}

// otherHost reports whether a Host header names another host than rawURL.
func otherHost(rawURL, host string) bool {
	u, err := url.Parse(rawURL)
	return err != nil || !strings.EqualFold(u.Host, host)
}

// has reports whether the request carries the header named.
func has(headers []snippetHeader, name string) bool {
	return slices.ContainsFunc(headers, func(h snippetHeader) bool { return strings.EqualFold(h.name, name) })
}

// joined is a header's values as the one value a client that cannot repeat
// headers sends, the way HTTP allows a list to be combined.
func joined(h snippetHeader, language string) (string, error) {
	switch {
	case len(h.values) == 1:
		return h.values[0], nil
	case strings.EqualFold(h.name, "Cookie"):
		return strings.Join(h.values, "; "), nil
	case strings.EqualFold(h.name, "Set-Cookie"):
		return "", fmt.Errorf("%s cannot repeat the Set-Cookie header; copy it as cURL instead", language)
	}
	return strings.Join(h.values, ", "), nil
}

func fetchSnippet(method string, req *Prepared, headers []snippetHeader, node bool) (string, error) {
	if (req.Body != "" || isMultipart(req)) && (strings.EqualFold(method, "GET") || strings.EqualFold(method, "HEAD")) {
		return "", fmt.Errorf("fetch cannot send a body with %s; copy it as cURL instead", method)
	}
	var b strings.Builder
	if node {
		version := "18+"
		if isMultipart(req) || req.BodyFile != "" {
			version = "20+" // openAsBlob streams a file into FormData or a body.
		}
		b.WriteString("// Node.js " + version + "; save as .mjs. No browser cookie jar or CORS restrictions.\n")
		if req.BodyFile != "" && !isMultipart(req) {
			b.WriteString("import { openAsBlob } from \"node:fs\";\n\n")
		}
	}
	if isMultipart(req) {
		rows := multipartRows(req)
		hasFiles := slices.ContainsFunc(rows, func(row multipartRow) bool { return row.File })
		if node {
			if hasFiles {
				b.WriteString("import { openAsBlob } from \"node:fs\";\n\n")
			}
			b.WriteString("const form = new FormData();\n")
			for _, row := range rows {
				switch {
				case row.File && row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", await openAsBlob(" + cQuote(row.Value, true, false) + ", { type: " + cQuote(row.ContentType, true, true) + " }), " + cQuote(row.Filename, true, false) + ");\n")
				case row.File:
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", await openAsBlob(" + cQuote(row.Value, true, false) + "), " + cQuote(row.Filename, true, false) + ");\n")
				case row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", new Blob([" + cQuote(row.Value, true, true) + "], { type: " + cQuote(row.ContentType, true, true) + " }));\n")
				default:
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", " + cQuote(row.Value, true, true) + ");\n")
				}
			}
		} else {
			fileCount := 0
			if hasFiles {
				b.WriteString("// Browsers cannot read a local path. Choose each file in an <input type=\"file\"> with these ids:\n")
				for _, row := range rows {
					if row.File {
						b.WriteString("//   file-" + fmt.Sprint(fileCount) + ": " + row.Value + "\n")
						fileCount++
					}
				}
			}
			b.WriteString("const form = new FormData();\n")
			fileCount = 0
			for _, row := range rows {
				switch {
				case row.File && row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", new File([document.querySelector(\"#file-" + fmt.Sprint(fileCount) + "\").files[0]], " + cQuote(row.Filename, true, false) + ", { type: " + cQuote(row.ContentType, true, true) + " }));\n")
					fileCount++
				case row.File:
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", document.querySelector(\"#file-" + fmt.Sprint(fileCount) + "\").files[0], " + cQuote(row.Filename, true, false) + ");\n")
					fileCount++
				case row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", new Blob([" + cQuote(row.Value, true, true) + "], { type: " + cQuote(row.ContentType, true, true) + " }));\n")
				default:
					b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", " + cQuote(row.Value, true, true) + ");\n")
				}
			}
		}
		b.WriteString("\n")
	}
	b.WriteString("const response = await fetch(" + cQuote(req.URL, true, false) + ", {\n")
	b.WriteString("  method: " + cQuote(method, true, false) + ",\n")
	if len(headers) > 0 {
		b.WriteString("  headers: {\n")
		for _, h := range headers {
			if strings.EqualFold(h.name, "Host") {
				return "", errors.New("fetch cannot set the Host header; copy it as cURL instead")
			}
			value, err := joined(h, "fetch")
			if err != nil {
				return "", err
			}
			b.WriteString("    " + cQuote(h.name, true, false) + ": " + cQuote(value, true, true) + ",\n")
		}
		b.WriteString("  },\n")
	}
	switch {
	case isMultipart(req):
		b.WriteString("  body: form,\n")
	case req.BodyFile != "":
		b.WriteString("  body: await openAsBlob(" + cQuote(req.BodyFile, true, false) + "),\n")
	case req.Body != "":
		body := jsString(req.Body)
		if !has(headers, "Content-Type") {
			// fetch labels a string body text/plain; bytes go unlabeled.
			body = "new TextEncoder().encode(" + body + ")"
		}
		b.WriteString("  body: " + body + ",\n")
	}
	b.WriteString("  redirect: \"manual\",\n")
	b.WriteString("});\n")
	b.WriteString("console.log(response.status, await response.text());\n")
	return b.String(), nil
}

func axiosSnippet(method string, req *Prepared, headers []snippetHeader) string {
	var b strings.Builder
	if isMultipart(req) {
		b.WriteString("const axios = require(\"axios\");\n")
		b.WriteString("const FormData = require(\"form-data\");\n")
		if slices.ContainsFunc(multipartRows(req), func(row multipartRow) bool { return row.File }) {
			b.WriteString("const fs = require(\"fs\");\n")
		}
		b.WriteString("\n")
		b.WriteString("const form = new FormData();\n")
		for _, row := range multipartRows(req) {
			switch {
			case row.File && row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
				b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", fs.createReadStream(" + cQuote(row.Value, true, false) + "), { filename: " + cQuote(row.Filename, true, false) + ", contentType: " + cQuote(row.ContentType, true, true) + " });\n")
			case row.File:
				b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", fs.createReadStream(" + cQuote(row.Value, true, false) + "), " + cQuote(row.Filename, true, false) + ");\n")
			case row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
				b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", " + cQuote(row.Value, true, true) + ", { contentType: " + cQuote(row.ContentType, true, true) + " });\n")
			default:
				b.WriteString("form.append(" + cQuote(row.Name, true, false) + ", " + cQuote(row.Value, true, true) + ");\n")
			}
		}
		b.WriteString("\nconst headers = {\n")
		for _, h := range headers {
			b.WriteString("  " + cQuote(h.name, true, false) + ": ")
			if len(h.values) == 1 {
				b.WriteString(cQuote(h.values[0], true, true))
			} else {
				quoted := make([]string, len(h.values))
				for i, v := range h.values {
					quoted[i] = cQuote(v, true, true)
				}
				b.WriteString("[" + strings.Join(quoted, ", ") + "]")
			}
			b.WriteString(",\n")
		}
		b.WriteString("  ...form.getHeaders(),\n};\n\n")
		b.WriteString("axios.request({\n")
		b.WriteString("  method: " + cQuote(method, true, false) + ",\n")
		b.WriteString("  url: " + cQuote(req.URL, true, false) + ",\n")
		b.WriteString("  headers,\n")
		b.WriteString("  data: form,\n")
		b.WriteString("  transformRequest: (data) => data,\n")
		b.WriteString("  transformResponse: (data) => data,\n")
		b.WriteString("  validateStatus: () => true,\n")
		b.WriteString("  maxRedirects: 0,\n")
		b.WriteString("}).then((response) => {\n")
		b.WriteString("  console.log(response.status, response.data);\n")
		b.WriteString("});\n")
		return b.String()
	}
	b.WriteString("const axios = require(\"axios\");\n")
	if req.BodyFile != "" {
		b.WriteString("const fs = require(\"fs\");\n")
	}
	b.WriteString("\naxios.request({\n")
	b.WriteString("  method: " + cQuote(method, true, false) + ",\n")
	b.WriteString("  url: " + cQuote(req.URL, true, false) + ",\n")
	// axios labels POST, PUT and PATCH as a form unless told the request has
	// no Content-Type.
	noType := !has(headers, "Content-Type") && slices.Contains([]string{"post", "put", "patch"}, strings.ToLower(method))
	if len(headers) > 0 || noType {
		b.WriteString("  headers: {\n")
		typed := false
		for _, h := range headers {
			if noType && !typed && strings.ToLower(h.name) > "content-type" {
				b.WriteString("    \"Content-Type\": false,\n")
				typed = true
			}
			b.WriteString("    " + cQuote(h.name, true, false) + ": ")
			if len(h.values) == 1 {
				b.WriteString(cQuote(h.values[0], true, true))
			} else {
				// Node sends each element of an array as its own header line.
				quoted := make([]string, len(h.values))
				for i, v := range h.values {
					quoted[i] = cQuote(v, true, true)
				}
				b.WriteString("[" + strings.Join(quoted, ", ") + "]")
			}
			b.WriteString(",\n")
		}
		if noType && !typed {
			b.WriteString("    \"Content-Type\": false,\n")
		}
		b.WriteString("  },\n")
	}
	if req.BodyFile != "" {
		b.WriteString("  data: fs.createReadStream(" + cQuote(req.BodyFile, true, false) + "),\n")
	} else if req.Body != "" {
		b.WriteString("  data: " + jsString(req.Body) + ",\n")
	}
	b.WriteString("  transformRequest: (data) => data,\n")
	b.WriteString("  transformResponse: (data) => data,\n")
	b.WriteString("  validateStatus: () => true,\n")
	b.WriteString("  maxRedirects: 0,\n")
	b.WriteString("}).then((response) => {\n")
	b.WriteString("  console.log(response.status, response.data);\n")
	b.WriteString("});\n")
	return b.String()
}

func pythonSnippet(method string, req *Prepared, headers []snippetHeader) (string, error) {
	var b strings.Builder
	b.WriteString("import requests\n\n")
	b.WriteString("url = " + cQuote(req.URL, false, false) + "\n")
	args := ""
	if len(headers) > 0 {
		b.WriteString("headers = {\n")
		for _, h := range headers {
			value, err := joined(h, "Python requests")
			if err != nil {
				return "", err
			}
			b.WriteString("    " + cQuote(h.name, false, false) + ": " + cQuote(value, false, true) + ",\n")
		}
		b.WriteString("}\n")
		args += ", headers=headers"
	}
	switch {
	case isMultipart(req):
		b.WriteString("files = [\n")
		for _, row := range multipartRows(req) {
			switch {
			case row.File && row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
				b.WriteString("    (" + pythonString(row.Name) + ", (" + pythonString(row.Filename) + ", open(" + pythonString(row.Value) + ", \"rb\"), " + pythonString(row.ContentType) + ")),\n")
			case row.File:
				b.WriteString("    (" + pythonString(row.Name) + ", (" + pythonString(row.Filename) + ", open(" + pythonString(row.Value) + ", \"rb\"))),\n")
			case row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream"):
				b.WriteString("    (" + pythonString(row.Name) + ", (None, " + pythonString(row.Value) + ", " + pythonString(row.ContentType) + ")),\n")
			default:
				b.WriteString("    (" + pythonString(row.Name) + ", (None, " + pythonString(row.Value) + ")),\n")
			}
		}
		b.WriteString("]\n")
		args += ", files=files"
	case req.Body != "":
		// Bytes, so requests sends the body as it is and labels nothing.
		b.WriteString("data = " + pythonString(req.Body) + ".encode()\n")
		args += ", data=data"
	}
	b.WriteString("\nresponse = requests.request(" + cQuote(method, false, false) + ", url" + args + ", allow_redirects=False)\n")
	b.WriteString("print(response.status_code, response.text)\n")
	return b.String(), nil
}

func goSnippet(method string, req *Prepared, headers []snippetHeader) string {
	if isMultipart(req) {
		return goMultipartSnippet(method, req, headers)
	}
	var b strings.Builder
	b.WriteString("package main\n\nimport (\n\t\"fmt\"\n\t\"io\"\n\t\"net/http\"\n")
	body := "nil"
	if req.Body != "" {
		b.WriteString("\t\"strings\"\n")
		body = "strings.NewReader(" + goString(req.Body) + ")"
	}
	if req.BodyFile != "" {
		b.WriteString("\t\"os\"\n")
	}
	b.WriteString(")\n\nfunc main() {\n")
	if req.BodyFile != "" {
		b.WriteString("\tfile, err := os.Open(" + strconv.Quote(req.BodyFile) + ")\n")
		b.WriteString("\tif err != nil {\n\t\tpanic(err)\n\t}\n")
		b.WriteString("\tdefer file.Close()\n")
		b.WriteString("\tinfo, err := file.Stat()\n")
		b.WriteString("\tif err != nil {\n\t\tpanic(err)\n\t}\n")
		body = "file"
	}
	b.WriteString("\treq, err := http.NewRequest(" + strconv.Quote(method) + ", " + strconv.Quote(req.URL) + ", " + body + ")\n")
	b.WriteString("\tif err != nil {\n\t\tpanic(err)\n\t}\n")
	if req.BodyFile != "" {
		b.WriteString("\treq.ContentLength = info.Size()\n")
	}
	for _, h := range headers {
		if strings.EqualFold(h.name, "Host") {
			// net/http sends req.Host and ignores a Host header.
			b.WriteString("\treq.Host = " + strconv.Quote(h.values[0]) + "\n")
			continue
		}
		for _, v := range h.values {
			b.WriteString("\treq.Header.Add(" + strconv.Quote(h.name) + ", " + strconv.Quote(v) + ")\n")
		}
	}
	b.WriteString(`	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		panic(err)
	}
	fmt.Println(resp.Status)
	fmt.Println(string(data))
}
`)
	return b.String()
}

func goMultipartSnippet(method string, req *Prepared, headers []snippetHeader) string {
	var b strings.Builder
	b.WriteString("package main\n\nimport (\n\t\"bytes\"\n\t\"fmt\"\n\t\"io\"\n\t\"mime/multipart\"\n\t\"net/http\"\n")
	if slices.ContainsFunc(multipartRows(req), func(row multipartRow) bool { return row.File || row.ContentType != "" }) {
		b.WriteString("\t\"net/textproto\"\n")
	}
	if slices.ContainsFunc(multipartRows(req), func(row multipartRow) bool { return row.File }) {
		b.WriteString("\t\"os\"\n")
	}
	b.WriteString(")\n\n")
	b.WriteString("func main() {\n")
	b.WriteString("\tvar body bytes.Buffer\n")
	b.WriteString("\twriter := multipart.NewWriter(&body)\n")
	for _, row := range multipartRows(req) {
		contentType := row.ContentType
		if row.File && contentType == "" {
			contentType = "application/octet-stream"
		}
		if row.File || contentType != "" {
			b.WriteString("\tpart, err := writer.CreatePart(textproto.MIMEHeader{\n")
			b.WriteString("\t\t\"Content-Disposition\": {" + strconv.Quote(multipartDisposition(row)) + "},\n")
			if contentType != "" {
				b.WriteString("\t\t\"Content-Type\": {" + strconv.Quote(contentType) + "},\n")
			}
			b.WriteString("\t})\n")
			b.WriteString("\tif err != nil {\n\t\tpanic(err)\n\t}\n")
			if row.File {
				b.WriteString("\tfile, err := os.Open(" + strconv.Quote(row.Value) + ")\n")
				b.WriteString("\tif err != nil {\n\t\tpanic(err)\n\t}\n")
				b.WriteString("\tif _, err := io.Copy(part, file); err != nil {\n\t\tpanic(err)\n\t}\n")
				b.WriteString("\tfile.Close()\n")
			} else {
				b.WriteString("\tif _, err := io.WriteString(part, " + strconv.Quote(row.Value) + "); err != nil {\n\t\tpanic(err)\n\t}\n")
			}
		} else {
			b.WriteString("\tif err := writer.WriteField(" + strconv.Quote(row.Name) + ", " + strconv.Quote(row.Value) + "); err != nil {\n\t\tpanic(err)\n\t}\n")
		}
	}
	b.WriteString("\tif err := writer.Close(); err != nil {\n\t\tpanic(err)\n\t}\n")
	b.WriteString("\treq, err := http.NewRequest(" + strconv.Quote(method) + ", " + strconv.Quote(req.URL) + ", &body)\n")
	b.WriteString("\tif err != nil {\n\t\tpanic(err)\n\t}\n")
	b.WriteString("\treq.Header.Set(\"Content-Type\", writer.FormDataContentType())\n")
	for _, h := range headers {
		if strings.EqualFold(h.name, "Host") {
			b.WriteString("\treq.Host = " + strconv.Quote(h.values[0]) + "\n")
			continue
		}
		for _, v := range h.values {
			b.WriteString("\treq.Header.Add(" + strconv.Quote(h.name) + ", " + strconv.Quote(v) + ")\n")
		}
	}
	b.WriteString(`	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		panic(err)
	}
	fmt.Println(resp.Status)
	fmt.Println(string(data))
}
`)
	return b.String()
}

func httpieSnippet(method string, req *Prepared, headers []snippetHeader) (string, error) {
	args := []string{"http --ignore-stdin " + shellWord(method) + " " + shellWord(req.URL)}
	if isMultipart(req) {
		for _, h := range headers {
			for _, v := range h.values {
				args = append(args, shellWord(h.name+":"+v))
			}
		}
		for _, row := range multipartRows(req) {
			if row.File {
				item := row.Name + "@" + row.Value
				if row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream") {
					item += ";type=" + row.ContentType
				}
				args = append(args, shellWord(item))
				continue
			}
			item := row.Name + "=" + row.Value
			if row.Value != "" && strings.ContainsRune("@<=", rune(row.Value[0])) {
				// HTTPie reads a leading @, < or = as a file, header or query
				// item; a backslash keeps it a form value.
				item = row.Name + `=\` + row.Value
			}
			if row.ContentType != "" && !strings.EqualFold(row.ContentType, "application/octet-stream") {
				item += ";type=" + row.ContentType
			}
			args = append(args, shellWord(item))
		}
		return strings.Join(args, " \\\n  ") + "\n", nil
	}
	for _, h := range headers {
		for _, v := range h.values {
			if v != strings.TrimSpace(v) {
				return "", fmt.Errorf("HTTPie trims the value of the %s header; copy it as cURL instead", h.name)
			}
			// HTTPie reads a backslash before a separator as an escape, and
			// a value starting with = or @ as another kind of item.
			for i := range len(v) - 1 {
				if v[i] == '\\' && strings.IndexByte(":;=@", v[i+1]) >= 0 {
					return "", fmt.Errorf("HTTPie cannot send the value of the %s header; copy it as cURL instead", h.name)
				}
			}
			switch {
			case v == "":
				args = append(args, shellWord(h.name+";"))
			case v[0] == '=' || v[0] == '@':
				args = append(args, shellWord(h.name+`:\`+v))
			default:
				args = append(args, shellWord(h.name+":"+v))
			}
		}
	}
	// An empty value stops HTTPie sending its own default.
	defaults := []string{"Accept", "Accept-Encoding", "User-Agent"}
	if req.Body != "" {
		defaults = append(defaults, "Content-Type")
	}
	for _, name := range defaults {
		if !has(headers, name) {
			args = append(args, name+":")
		}
	}
	if req.BodyFile != "" {
		args = append(args, shellWord("@"+req.BodyFile))
		return strings.Join(args, " \\\n  ") + "\n", nil
	}
	control := func(r rune) bool { return r < ' ' && r != '\n' && r != '\t' || r == 0x7f }
	if req.Body == "" || !strings.ContainsFunc(req.Body, control) {
		if req.Body != "" {
			args = append(args, "--raw="+shellQuote(req.Body))
		}
		return strings.Join(args, " \\\n  ") + "\n", nil
	}
	// A terminal can change a pasted carriage return or escape even inside
	// quotes, so printf writes those from escapes to HTTPie's stdin.
	var b strings.Builder
	for _, r := range req.Body {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\r':
			b.WriteString(`\r`)
		case control(r):
			fmt.Fprintf(&b, `\0%03o`, r)
		default:
			b.WriteRune(r)
		}
	}
	args[0] = strings.Replace(args[0], " --ignore-stdin", "", 1)
	return "printf '%b' " + shellQuote(b.String()) + " | " + strings.Join(args, " \\\n  ") + "\n", nil
}

// cQuote writes s as a double-quoted JavaScript or Python string. Header
// values are bytes on the wire, and both languages send a string's
// characters below 256 as single bytes, so latin1 escapes each byte above
// ASCII on its own.
func cQuote(s string, js, latin1 bool) string {
	var b strings.Builder
	b.WriteByte('"')
	if latin1 {
		for i := range len(s) {
			if s[i] >= utf8.RuneSelf {
				fmt.Fprintf(&b, `\x%02x`, s[i])
			} else {
				b.WriteString(cEscape(rune(s[i]), js, false))
			}
		}
	} else {
		for _, r := range s {
			b.WriteString(cEscape(r, js, false))
		}
	}
	b.WriteByte('"')
	return b.String()
}

// cEscape is r inside a JavaScript or Python string literal; multiline ones
// keep newlines and tabs as they are.
func cEscape(r rune, js, multiline bool) string {
	switch {
	case r == '\\':
		return `\\`
	case multiline && (r == '\n' || r == '\t'):
		return string(r)
	case r == '\n':
		return `\n`
	case r == '\t':
		return `\t`
	case r == '\r':
		return `\r`
	case r == '"' && !multiline:
		return `\"`
	case strconv.IsPrint(r):
		return string(r)
	case r < 0x100:
		return fmt.Sprintf(`\x%02x`, r)
	case r < 0x10000:
		return fmt.Sprintf(`\u%04x`, r)
	case js:
		return fmt.Sprintf(`\u{%x}`, r)
	}
	return fmt.Sprintf(`\U%08x`, r)
}

// jsString is a body as a JavaScript string, a template literal when it
// has lines.
func jsString(s string) string {
	if !strings.Contains(s, "\n") {
		return cQuote(s, true, false)
	}
	var b strings.Builder
	b.WriteByte('`')
	for i, r := range s {
		switch {
		case r == '`':
			b.WriteString("\\`")
		case r == '$' && strings.HasPrefix(s[i+1:], "{"):
			b.WriteString(`\$`)
		default:
			b.WriteString(cEscape(r, true, true))
		}
	}
	b.WriteByte('`')
	return b.String()
}

// pythonString is a body as a Python string, triple-quoted when it has
// lines and no """ to end it early.
func pythonString(s string) string {
	if !strings.Contains(s, "\n") || strings.Contains(s, `"""`) {
		return cQuote(s, false, false)
	}
	var b strings.Builder
	b.WriteString(`"""`)
	for i, r := range s {
		if r == '"' && i == len(s)-1 {
			b.WriteString(`\"`)
		} else {
			b.WriteString(cEscape(r, false, true))
		}
	}
	b.WriteString(`"""`)
	return b.String()
}

// goString is a body as a Go string, a raw string when it has lines and
// nothing a raw string cannot hold.
func goString(s string) string {
	raw := strings.Contains(s, "\n") && !strings.ContainsFunc(s, func(r rune) bool {
		return r == '`' || r != '\n' && r != '\t' && !strconv.IsPrint(r)
	})
	if raw {
		return "`" + s + "`"
	}
	return strconv.Quote(s)
}

// shellWord is s as one POSIX shell word, quoted only when it needs to be.
func shellWord(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:,=@%+", r))
	}) {
		return s
	}
	return shellQuote(s)
}

// shellQuote quotes s for a POSIX shell, so a body with quotes survives.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

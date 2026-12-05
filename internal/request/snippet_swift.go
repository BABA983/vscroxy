package request

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/baba983/vscroxy/internal/brand"
)

func swiftSnippet(method string, req *Prepared, headers []snippetHeader) (string, error) {
	if err := requireUTF8Headers("Swift", headers); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("// Swift 5+; FoundationNetworking supplies URLSession on Linux.\n")
	b.WriteString("import Foundation\n")
	b.WriteString("#if canImport(FoundationNetworking)\nimport FoundationNetworking\n#endif\n\n")
	b.WriteString(`final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

`)
	if isMultipart(req) {
		b.WriteString(`let boundary = "Boundary-` + brand.Name + `"
var body = Data()

func headerEscape(_ value: String) -> String {
    value.replacingOccurrences(of: "[[BB]]", with: "[[BBBB]]").replacingOccurrences(of: "[[B]]"", with: "[[BBB]]"")
}
func addField(_ name: String, _ value: String, _ contentType: String?) {
    body.append(Data("--[[B]](boundary)[[B]]r[[B]]n".utf8))
    body.append(Data("Content-Disposition: form-data; name=[[B]]"[[B]](headerEscape(name))[[B]]"[[B]]r[[B]]n".utf8))
    if let contentType = contentType {
        body.append(Data("Content-Type: [[B]](contentType)[[B]]r[[B]]n".utf8))
    }
    body.append(Data("[[B]]r[[B]]n".utf8))
    body.append(Data(value.utf8))
    body.append(Data("[[B]]r[[B]]n".utf8))
}
func addFile(_ name: String, _ path: String, _ filename: String, _ contentType: String) {
    guard let data = try? Data(contentsOf: URL(fileURLWithPath: path)) else {
        fatalError("cannot read [[B]](path)")
    }
    body.append(Data("--[[B]](boundary)[[B]]r[[B]]n".utf8))
    body.append(Data("Content-Disposition: form-data; name=[[B]]"[[B]](headerEscape(name))[[B]]"; filename=[[B]]"[[B]](headerEscape(filename))[[B]]"[[B]]r[[B]]nContent-Type: [[B]](contentType)[[B]]r[[B]]n[[B]]r[[B]]n".utf8))
    body.append(data)
    body.append(Data("[[B]]r[[B]]n".utf8))
}

`)
	}
	b.WriteString("guard let url = URL(string: " + swiftQuote(req.URL) + ") else {\n    fatalError(\"invalid URL\")\n}\n")
	b.WriteString("var request = URLRequest(url: url)\n")
	b.WriteString("request.httpMethod = " + swiftQuote(method) + "\n")
	for _, h := range headers {
		values, err := snippetHeaderValues(h, "Swift")
		if err != nil {
			return "", err
		}
		for _, value := range values {
			if strings.EqualFold(h.name, "Host") {
				b.WriteString("request.setValue(" + swiftQuote(value) + ", forHTTPHeaderField: \"Host\")\n")
			} else {
				b.WriteString("request.addValue(" + swiftQuote(value) + ", forHTTPHeaderField: " + swiftQuote(h.name) + ")\n")
			}
		}
	}
	if isMultipart(req) {
		for _, row := range multipartRows(req) {
			if row.File {
				b.WriteString("addFile(" + swiftQuote(row.Name) + ", " + swiftQuote(row.Value) + ", " + swiftQuote(row.Filename) + ", " + swiftQuote(cmp.Or(row.ContentType, "application/octet-stream")) + ")\n")
			} else {
				b.WriteString("addField(" + swiftQuote(row.Name) + ", " + swiftQuote(row.Value) + ", " + swiftOptionalString(row.ContentType) + ")\n")
			}
		}
		b.WriteString("body.append(Data(\"--[[B]](boundary)--[[B]]r[[B]]n\".utf8))\n")
		b.WriteString("request.setValue(\"multipart/form-data; boundary=[[B]](boundary)\", forHTTPHeaderField: \"Content-Type\")\n")
		b.WriteString("request.httpBody = body\n")
	} else if req.BodyFile != "" {
		b.WriteString("guard let body = try? Data(contentsOf: URL(fileURLWithPath: " + swiftQuote(req.BodyFile) + ")) else {\n    fatalError(\"cannot read request body\")\n}\n")
		b.WriteString("request.httpBody = body\n")
	} else if req.Body != "" {
		b.WriteString("request.httpBody = Data(" + swiftQuote(req.Body) + ".utf8)\n")
	}
	b.WriteString(`
let delegate = NoRedirects()
let session = URLSession(configuration: .default, delegate: delegate, delegateQueue: nil)
let semaphore = DispatchSemaphore(value: 0)
session.dataTask(with: request) { data, response, error in
    if let error = error {
        print(error)
    } else {
        if let response = response as? HTTPURLResponse {
            print(response.statusCode)
        }
        if let data = data {
            print(String(decoding: data, as: UTF8.self))
        }
    }
    semaphore.signal()
}.resume()
semaphore.wait()
`)
	out := b.String()
	if isMultipart(req) {
		bs := string(rune(92))
		out = strings.NewReplacer(
			"[[BBBB]]", bs+bs+bs+bs,
			"[[BBB]]", bs+bs+bs,
			"[[BB]]", bs+bs,
			"[[B]]", bs,
		).Replace(out)
	}
	return out, nil
}

// swiftQuote writes s as a Swift string literal. Non-ASCII and control
// characters use \u{...}, so the source stays ASCII and the string keeps
// the same Unicode scalars.
func swiftQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r >= 0x20 && r <= 0x7e {
				b.WriteRune(r)
			} else {
				fmt.Fprintf(&b, `\u{%x}`, r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// swiftOptionalString writes a Swift string literal, or nil for no value.
func swiftOptionalString(value string) string {
	if value == "" {
		return "nil"
	}
	return swiftQuote(value)
}

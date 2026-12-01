package request

import (
	"net/http"
	"strings"
	"testing"
)

// apifoxMultipart is the request from the failing Apifox export: a file field
// followed by a text field, and a Content-Type the generator must not reuse.
func apifoxMultipart() *Prepared {
	return &Prepared{
		Method:   "POST",
		URL:      "https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo",
		BodyMode: "Multipart",
		Form: []Field{
			{Name: "file", Value: "/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4", File: true},
			{Name: "ownerId", Value: "ONR202611270001"},
		},
		Header: http.Header{
			"Content-Type":          {"multipart/form-data; boundary=prepared-boundary"},
			"X-Smartcloud-Tenantid": {"TNT49193"},
		},
	}
}

func TestMultipartSnippetPythonRequests(t *testing.T) {
	got, err := Snippet("Python (requests)", apifoxMultipart())
	if err != nil {
		t.Fatal(err)
	}
	want := `import requests

url = "https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo"
headers = {
    "X-Smartcloud-Tenantid": "TNT49193",
}
files = [
    ("file", ("CleanShot 2026-11-25 at 16.03.07.mp4", open("/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4", "rb"))),
    ("ownerId", (None, "ONR202611270001")),
]

response = requests.request("POST", url, headers=headers, files=files, allow_redirects=False)
print(response.status_code, response.text)
`
	if got != want {
		t.Fatalf("python =\n%s\nwant\n%s", got, want)
	}
}

func TestMultipartSnippetFetch(t *testing.T) {
	for _, tc := range []struct {
		language string
		want     string
	}{
		{"JavaScript (fetch)", `// Browsers cannot read a local path. Choose each file in an <input type="file"> with these ids:
//   file-0: /Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4
const form = new FormData();
form.append("file", document.querySelector("#file-0").files[0], "CleanShot 2026-11-25 at 16.03.07.mp4");
form.append("ownerId", "ONR202611270001");

const response = await fetch("https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo", {
  method: "POST",
  headers: {
    "X-Smartcloud-Tenantid": "TNT49193",
  },
  body: form,
  redirect: "manual",
});
console.log(response.status, await response.text());
`},
		{"Node.js (fetch)", `// Node.js 20+; save as .mjs. No browser cookie jar or CORS restrictions.
import { openAsBlob } from "node:fs";

const form = new FormData();
form.append("file", await openAsBlob("/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4"), "CleanShot 2026-11-25 at 16.03.07.mp4");
form.append("ownerId", "ONR202611270001");

const response = await fetch("https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo", {
  method: "POST",
  headers: {
    "X-Smartcloud-Tenantid": "TNT49193",
  },
  body: form,
  redirect: "manual",
});
console.log(response.status, await response.text());
`},
	} {
		t.Run(tc.language, func(t *testing.T) {
			got, err := Snippet(tc.language, apifoxMultipart())
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("%s =\n%s\nwant\n%s", tc.language, got, tc.want)
			}
		})
	}
}

func TestMultipartSnippetPowerShell(t *testing.T) {
	got, err := Snippet("PowerShell", apifoxMultipart())
	if err != nil {
		t.Fatal(err)
	}
	want := `# PowerShell 7+; -Form writes its own multipart boundary.
$form = [ordered]@{
  "file" = Get-Item "/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4"
  "ownerId" = "ONR202611270001"
}
$request = @{
  Uri = "https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo"
  Method = "POST"
  Form = $form
  MaximumRedirection = 0
  SkipHttpErrorCheck = $true
  SkipHeaderValidation = $true
  Headers = @{
    "X-Smartcloud-Tenantid" = "TNT49193"
  }
}
$response = Invoke-WebRequest @request
$response.StatusCode
$response.Content
`
	if got != want {
		t.Fatalf("PowerShell =\n%s\nwant\n%s", got, want)
	}
}

// TestMultipartSnippetSpecialTextValue keeps a leading @ from becoming a file
// upload and a semicolon from becoming a field modifier.
func TestMultipartSnippetSpecialTextValue(t *testing.T) {
	req := &Prepared{Method: "POST", URL: "https://example.test/upload", BodyMode: "Multipart",
		Form: []Field{{Name: "note", Value: "@literal;still"}}, Header: http.Header{}}
	for _, tc := range []struct{ language, want string }{
		{"Python (requests)", `import requests

url = "https://example.test/upload"
files = [
    ("note", (None, "@literal;still")),
]

response = requests.request("POST", url, files=files, allow_redirects=False)
print(response.status_code, response.text)
`},
		{"JavaScript (fetch)", `const form = new FormData();
form.append("note", "@literal;still");

const response = await fetch("https://example.test/upload", {
  method: "POST",
  body: form,
  redirect: "manual",
});
console.log(response.status, await response.text());
`},
	} {
		t.Run(tc.language, func(t *testing.T) {
			got, err := Snippet(tc.language, req)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("%s =\n%s\nwant\n%s", tc.language, got, tc.want)
			}
		})
	}
}

// TestMultipartSnippetsAreDeterministic checks every language twice. The file
// path does not exist, so a generator that opened it would fail here.
func TestMultipartSnippetsAreDeterministic(t *testing.T) {
	req := apifoxMultipart()
	for _, language := range SnippetLanguages {
		t.Run(language, func(t *testing.T) {
			first, err := Snippet(language, req)
			if language == "wget" {
				if err == nil || !strings.Contains(err.Error(), "multipart") {
					t.Fatalf("wget err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			second, err := Snippet(language, req)
			if err != nil || first != second {
				t.Fatalf("second render differs: %v", err)
			}
			if strings.Contains(first, "prepared-boundary") {
				t.Fatalf("reused the prepared boundary:\n%s", first)
			}
			if !strings.Contains(first, "/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4") {
				t.Fatalf("lost the file path:\n%s", first)
			}
		})
	}
}

// typedMultipart has an explicit file type and a text part with its own type.
func typedMultipart() *Prepared {
	return &Prepared{
		Method: "POST", URL: "https://example.test/upload", BodyMode: "Multipart",
		Form: []Field{
			{Name: "file", Value: "/tmp/tiny.mp4", File: true, ContentType: "video/mp4"},
			{Name: "meta", Value: "hello", ContentType: "text/plain"},
		},
		Header: http.Header{},
	}
}

// TestMultipartSnippetsCarryPartContentTypes checks every generator that can
// set a part header, so a copied client uploads the same types the app sends.
func TestMultipartSnippetsCarryPartContentTypes(t *testing.T) {
	for _, tc := range []struct {
		language string
		want     []string
	}{
		{"Python (requests)", []string{`open("/tmp/tiny.mp4", "rb"), "video/mp4"`, `(None, "hello", "text/plain")`}},
		{"JavaScript (fetch)", []string{`new File([document.querySelector("#file-0").files[0]], "tiny.mp4", { type: "video/mp4" })`, `new Blob(["hello"], { type: "text/plain" })`}},
		{"Node.js (fetch)", []string{`openAsBlob("/tmp/tiny.mp4", { type: "video/mp4" })`, `new Blob(["hello"], { type: "text/plain" })`}},
		{"Node.js (axios)", []string{`{ filename: "tiny.mp4", contentType: "video/mp4" }`, `{ contentType: "text/plain" }`}},
		{"Go (net/http)", []string{`"Content-Type": {"video/mp4"}`, `"Content-Type": {"text/plain"}`, "CreatePart"}},
		{"HTTPie", []string{`file@/tmp/tiny.mp4;type=video/mp4`, `meta=hello;type=text/plain`}},
		{"Swift (URLSession)", []string{`addFile("file", "/tmp/tiny.mp4", "tiny.mp4", "video/mp4")`, `addField("meta", "hello", "text/plain")`}},
		{"Kotlin (OkHttp)", []string{`asRequestBody("video/mp4".toMediaType())`, `toRequestBody("text/plain".toMediaType())`}},
		{"Java (java.net.http)", []string{`fileHeader("file", "tiny.mp4", "video/mp4")`, `fieldHeader("meta", "text/plain")`}},
		{"C# (HttpClient)", []string{`new MediaTypeHeaderValue("video/mp4")`, `new MediaTypeHeaderValue("text/plain")`}},
		{"PHP (cURL)", []string{`new CURLFile("/tmp/tiny.mp4", "video/mp4", "tiny.mp4")`}},
		{"Ruby (Net::HTTP)", []string{`content_type: "video/mp4"`}},
		{"Rust (reqwest)", []string{`.mime_str("video/mp4")`, `.mime_str("text/plain")`}},
		{"Dart (http)", []string{`MediaType.parse("video/mp4")`, `MediaType.parse("text/plain")`}},
		{"C (libcurl)", []string{`curl_mime_type(field, "video/mp4")`, `curl_mime_type(field, "text/plain")`}},
		{"Objective-C (NSURLSession)", []string{`addFile(@"file", @"/tmp/tiny.mp4", @"tiny.mp4", @"video/mp4")`, `addField(@"meta", @"hello", @"text/plain")`}},
		{"PHP (Guzzle)", []string{`'Content-Type' => "video/mp4"`, `'Content-Type' => "text/plain"`}},
		{"C# (RestSharp)", []string{`AddFile("file", "/tmp/tiny.mp4", "video/mp4")`}},
	} {
		t.Run(tc.language, func(t *testing.T) {
			got, err := Snippet(tc.language, typedMultipart())
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(got, want) {
					t.Errorf("%s is missing %q:\n%s", tc.language, want, got)
				}
			}
		})
	}
}

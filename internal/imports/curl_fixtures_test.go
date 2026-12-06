package imports

import (
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
)

// The commands below are adapted from curlconverter's
// test/fixtures/curl_commands/ directory (MIT, Copyright (c) 2014-2016 Nick
// Carneiro; https://github.com/curlconverter/curlconverter). Their expected
// values come from curl's manual and from HTTP itself, not from vscroxy's
// output. Each command was reduced to the HTTP request curl documents.
func TestParseCurlconverterFixtures(t *testing.T) {
	type formWant struct {
		name        string
		value       string
		file        bool
		contentType string
	}
	for _, tc := range []struct {
		name     string
		command  string
		method   string
		url      string
		body     string
		headers  map[string]string
		warnings []string
		form     []formWant
		verify   *bool
		follow   bool
	}{
		{
			name:     "browser headers",
			command:  `curl 'http://localhost:28139/' -H 'Accept-Encoding: gzip, deflate, sdch' -H 'Accept-Language: en-US,en;q=0.8' -H 'User-Agent: Mozilla/5.0 (Macintosh; Intel Mac OS X 10_10_1) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/39.0.2171.95 Safari/537.36' -H 'Accept: text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8' -H 'Referer: http://www.wikipedia.org/' -H 'Cookie: GeoIP=US:Albuquerque:35.1241:-106.7675:v4; uls-previous-languages=%5B%22en%22%5D' -H 'Connection: keep-alive' --compressed`,
			method:   "GET",
			url:      "http://localhost:28139/",
			headers:  map[string]string{"Accept-Encoding": "gzip, deflate, sdch", "Accept-Language": "en-US,en;q=0.8", "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8", "Referer": "http://www.wikipedia.org/", "Cookie": "GeoIP=US:Albuquerque:35.1241:-106.7675:v4; uls-previous-languages=%5B%22en%22%5D", "Connection": "keep-alive"},
			warnings: []string{"--compressed is ignored"},
		},
		{
			name:    "complex query",
			command: `curl 'http://localhost:28139/house-sitting/?page=1&available=&available=1&location=0&city%5Bid%5D=0&date=2017-03-03&dateend=2017-06-24&stopover='`,
			method:  "GET",
			url:     "http://localhost:28139/house-sitting/?page=1&available=&available=1&location=0&city%5Bid%5D=0&date=2017-03-03&dateend=2017-06-24&stopover=",
		},
		{
			name:     "quoted header",
			command:  `curl 'http://localhost:28139' -H 'sec-ch-ua: " Not A;Brand";v="99", "Chromium";v="92"' --compressed`,
			method:   "GET",
			url:      "http://localhost:28139",
			headers:  map[string]string{"Sec-Ch-Ua": `" Not A;Brand";v="99", "Chromium";v="92"`},
			warnings: []string{"--compressed is ignored"},
		},
		{
			name:    "json chunks join",
			command: `curl --json '{ "drink":' --json ' "coffe" }' http://localhost:28139`,
			method:  "POST",
			url:     "http://localhost:28139",
			body:    `{ "drink": "coffe" }`,
			headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"},
		},
		{
			name:     "json with headers and k",
			command:  `curl -v -H "Content-Type: application/json" -H "X-API-Version: 200" -d '{"userName":"username123","password":"password123", "authLoginDomain":"local"}' -X POST -k http://localhost:28139/rest/login-sessions`,
			method:   "POST",
			url:      "http://localhost:28139/rest/login-sessions",
			body:     `{"userName":"username123","password":"password123", "authLoginDomain":"local"}`,
			headers:  map[string]string{"Content-Type": "application/json", "X-API-Version": "200"},
			verify:   new(false),
			warnings: []string{"--verbose is ignored"},
		},
		{
			name:     "urlencoded with authored content type",
			command:  `curl 'http://localhost:28139/echo/html/' -H 'Origin: http://fiddle.jshell.net' -H 'Accept-Encoding: gzip, deflate' -H 'Content-Type: application/x-www-form-urlencoded; charset=UTF-8' -H 'Accept: */*' -H 'Referer: http://fiddle.jshell.net/_display/' -H 'X-Requested-With: XMLHttpRequest' -H 'Connection: keep-alive' --data 'msg1=wow&msg2=such' --compressed`,
			method:   "POST",
			url:      "http://localhost:28139/echo/html/",
			body:     "msg1=wow&msg2=such",
			headers:  map[string]string{"Content-Type": "application/x-www-form-urlencoded; charset=UTF-8", "X-Requested-With": "XMLHttpRequest", "Origin": "http://fiddle.jshell.net", "Referer": "http://fiddle.jshell.net/_display/"},
			warnings: []string{"--compressed is ignored"},
		},
		{
			name:    "attached method and repeated data",
			command: `curl -XPATCH http://localhost:28139/patch -d item[]=1 -d item[]=2 -d item[]=3`,
			method:  "PATCH",
			url:     "http://localhost:28139/patch",
			body:    "item[]=1&item[]=2&item[]=3",
			headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		},
		{
			name:    "put basic auth json",
			command: `curl -X PUT http://localhost:28139/test/_security -u "admin:123" -d '{"admins":{"names":[], "roles":[]}, "readers":{"names":["joe"],"roles":[]}}'`,
			method:  "PUT",
			url:     "http://localhost:28139/test/_security",
			body:    `{"admins":{"names":[], "roles":[]}, "readers":{"names":["joe"],"roles":[]}}`,
			headers: map[string]string{"Authorization": "Basic YWRtaW46MTIz", "Content-Type": "application/x-www-form-urlencoded"},
		},
		{
			name:    "get basic auth",
			command: `curl "http://localhost:28139/" -u "some_username:some_password"`,
			method:  "GET",
			url:     "http://localhost:28139/",
			headers: map[string]string{"Authorization": "Basic c29tZV91c2VybmFtZTpzb21lX3Bhc3N3b3Jk"},
		},
		{
			name:    "delete",
			command: `curl -X "DELETE" "http://localhost:28139/page"`,
			method:  "DELETE",
			url:     "http://localhost:28139/page",
		},
		{
			name: "patch with multiline json",
			command: `curl 'http://localhost:28139/go/api/agents/adb9540a-b954-4571-9d9b-2f330739d4da' \
      -u 'username:password' \
      -H 'Accept: application/vnd.go.cd.v4+json' \
      -H 'Content-Type: application/json' \
      -X PATCH \
      -d '{
        "hostname": "agent02.example.com",
        "agent_config_state": "Enabled",
        "resources": ["Java","Linux"],
        "environments": ["Dev"]
        }'`,
			method:  "PATCH",
			url:     "http://localhost:28139/go/api/agents/adb9540a-b954-4571-9d9b-2f330739d4da",
			body:    "{\n        \"hostname\": \"agent02.example.com\",\n        \"agent_config_state\": \"Enabled\",\n        \"resources\": [\"Java\",\"Linux\"],\n        \"environments\": [\"Dev\"]\n        }",
			headers: map[string]string{"Authorization": "Basic dXNlcm5hbWU6cGFzc3dvcmQ=", "Accept": "application/vnd.go.cd.v4+json", "Content-Type": "application/json"},
		},
		{
			name:    "referer and user agent",
			command: `curl http://localhost:28139 -G -H "X-Requested-With: XMLHttpRequest" -e "https://website.com" -A "SimCity"`,
			method:  "GET",
			url:     "http://localhost:28139",
			headers: map[string]string{"X-Requested-With": "XMLHttpRequest", "Referer": "https://website.com", "User-Agent": "SimCity"},
		},
		{
			name:     "trace and include are ignored",
			command:  `curl --trace-ascii log2.txt --user-agent "Mozilla Android6.1" -i --header "x-msisdn:XXXXXXXXXXXXX" -L "http://localhost:28139/vc/moviesmagic?p=5&pub=testmovie&tkn=817263812"`,
			method:   "GET",
			url:      "http://localhost:28139/vc/moviesmagic?p=5&pub=testmovie&tkn=817263812",
			headers:  map[string]string{"User-Agent": "Mozilla Android6.1", "X-Msisdn": "XXXXXXXXXXXXX"},
			warnings: []string{"--trace-ascii is ignored", "--include is ignored"},
			follow:   true,
		},
		{
			name:    "at in data is literal",
			command: `curl 'http://localhost:28139/post' --data-ascii 'msg1=wow&msg2=such&msg3=@rawmsg'`,
			method:  "POST",
			url:     "http://localhost:28139/post",
			body:    "msg1=wow&msg2=such&msg3=@rawmsg",
			headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		},
		{
			name:    "single quotes in data",
			command: `curl -X POST http://localhost:28139/ --data "foo='bar'"`,
			method:  "POST",
			url:     "http://localhost:28139/",
			body:    "foo='bar'",
			headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		},
		{
			name:    "escaped double quotes in data",
			command: `curl -X POST http://localhost:28139/ --data "foo=\"bar\""`,
			method:  "POST",
			url:     "http://localhost:28139/",
			body:    `foo="bar"`,
			headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
		},
		{
			name:    "multipart post",
			command: `curl http://localhost:28139/api/2.0/files/content -H "Authorization: Bearer ACCESS_TOKEN" -X POST -F attributes='{"name":"tigers.jpeg", "parent":{"id":"11446498"}}' -F file=@myfile.jpg`,
			method:  "POST",
			url:     "http://localhost:28139/api/2.0/files/content",
			headers: map[string]string{"Authorization": "Bearer ACCESS_TOKEN"},
			form: []formWant{
				{name: "attributes", value: `{"name":"tigers.jpeg", "parent":{"id":"11446498"}}`},
				{name: "file", value: "myfile.jpg", file: true},
			},
		},
		{
			name:    "multipart with headers",
			command: `curl http://localhost:28139/api/2.0/files/content -H "Authorization: Bearer ACCESS_TOKEN" -X POST -H 'X-Nice: Header' -F attributes='{"name":"tigers.jpeg", "parent":{"id":"11446498"}}' -F file=@myfile.jpg`,
			method:  "POST",
			url:     "http://localhost:28139/api/2.0/files/content",
			headers: map[string]string{"Authorization": "Bearer ACCESS_TOKEN", "X-Nice": "Header"},
			form: []formWant{
				{name: "attributes", value: `{"name":"tigers.jpeg", "parent":{"id":"11446498"}}`},
				{name: "file", value: "myfile.jpg", file: true},
			},
		},
		{
			name:    "multipart type modifier",
			command: `curl -v -X POST http://localhost:28139/v1/customer/disputes/PP-D-21692/provide-evidence -H "Content-Type: multipart/related; boundary=----WebKitFormBoundary7MA4YWxkTrZu0gW" -H "Authorization: Bearer A21AA" -F 'input={"evidences": [{"evidence_type": "PROOF_OF_FULFILLMENT"}], "notes": "Test"};type=application/json' -F 'file1=@NewDoc.pdf'`,
			method:  "POST",
			url:     "http://localhost:28139/v1/customer/disputes/PP-D-21692/provide-evidence",
			headers: map[string]string{"Content-Type": "multipart/related; boundary=----WebKitFormBoundary7MA4YWxkTrZu0gW", "Authorization": "Bearer A21AA"},
			form: []formWant{
				{name: "input", value: `{"evidences": [{"evidence_type": "PROOF_OF_FULFILLMENT"}], "notes": "Test"}`, contentType: "application/json"},
				{name: "file1", value: "NewDoc.pdf", file: true},
			},
			warnings: []string{"--verbose is ignored"},
		},
		{
			name:    "quoted file path unescapes backslashes",
			command: `curl --location 'http://localhost:28139/api/v1/files/upload' --form 'file=@"/Users/myuser/Desktop/weird\\dir/ss.png"'`,
			method:  "POST",
			url:     "http://localhost:28139/api/v1/files/upload",
			form:    []formWant{{name: "file", value: `/Users/myuser/Desktop/weird\dir/ss.png`, file: true}},
			follow:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, warnings, err := ParseCurl(tc.command)
			if err != nil {
				t.Fatalf("%v (warnings %q)", err, warnings)
			}
			if got.Method != tc.method || got.URL != tc.url || got.Body != tc.body {
				t.Fatalf("request = %s %s body %q; want %s %s body %q", got.Method, got.URL, got.Body, tc.method, tc.url, tc.body)
			}
			headers := request.ParseHeaderBlock(got.Headers)
			for name, want := range tc.headers {
				if value := headers.Get(name); value != want {
					t.Errorf("%s header = %q, want %q", name, value, want)
				}
			}
			if tc.verify != nil {
				if got.Settings.VerifyTLS == nil || *got.Settings.VerifyTLS != *tc.verify {
					t.Errorf("verify TLS = %v, want %v", got.Settings.VerifyTLS, *tc.verify)
				}
			}
			if got.Settings.Follows() != tc.follow {
				t.Errorf("follow redirects = %v, want %v", got.Settings.Follows(), tc.follow)
			}
			if tc.form != nil {
				if got.BodyMode != "Multipart" || len(got.Form) != len(tc.form) {
					t.Fatalf("form = %+v (mode %q), want %d fields", got.Form, got.BodyMode, len(tc.form))
				}
				for i, want := range tc.form {
					if got.Form[i].Name != want.name || got.Form[i].Value != want.value || got.Form[i].File != want.file || got.Form[i].ContentType != want.contentType {
						t.Errorf("field %d = %+v, want %+v", i, got.Form[i], want)
					}
				}
			}
			for _, want := range tc.warnings {
				if !strings.Contains(strings.Join(warnings, "\n"), want) {
					t.Errorf("warnings %q missing %q", warnings, want)
				}
			}
		})
	}
}

//go:fix inline
func boolPtr(b bool) *bool { return new(b) }

package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/imports"
	"github.com/baba983/vscroxy/internal/request"
)

func multipartCurlPrepared() *request.Prepared {
	return &request.Prepared{
		Method:   "POST",
		URL:      "https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo",
		BodyMode: "Multipart",
		Form: []request.Field{
			{Name: "file", Value: "/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4", File: true},
			{Name: "ownerId", Value: "ONR202611270001"},
		},
		Header: http.Header{
			"Content-Type":          {"multipart/form-data; boundary=prepared-boundary"},
			"X-Smartcloud-Tenantid": {"TNT49193"},
		},
	}
}

func TestSidebarCurlMultipartSnapshots(t *testing.T) {
	for _, tc := range []struct{ format, want string }{
		{"cURL", `curl --location 'https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo' \
  --request 'POST' \
  --header 'X-Smartcloud-Tenantid: TNT49193' \
  --form 'file=@"/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4"' \
  --form 'ownerId="ONR202611270001"'`},
		{"cURL (CMD)", `curl.exe --location ^"https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo^" ^
  --request ^"POST^" ^
  --header ^"X-Smartcloud-Tenantid: TNT49193^" ^
  --form ^"file=^@^\^"/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4^\^"^" ^
  --form ^"ownerId=^\^"ONR202611270001^\^"^"`},
	} {
		t.Run(tc.format, func(t *testing.T) {
			got, err := sidebarSnippetText(multipartCurlPrepared(), tc.format)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("sidebar %s =\n%s\nwant\n%s", tc.format, got, tc.want)
			}
			if strings.Contains(got, "prepared-boundary") || strings.Contains(got, "--data") {
				t.Fatalf("sidebar %s kept the encoded body:\n%s", tc.format, got)
			}
		})
	}
}

func TestRequestCopyCurlMultipartSnapshots(t *testing.T) {
	for _, tc := range []struct{ format, want string }{
		{"cURL", `curl -q --path-as-is -X 'POST' -H 'X-Smartcloud-Tenantid: TNT49193' -H 'Accept:' -H 'User-Agent:' --form 'file=@"/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4"' --form 'ownerId="ONR202611270001"' --url 'https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo'`},
		{"cURL (CMD)", `curl.exe -q --path-as-is -X ^"POST^" -H ^"X-Smartcloud-Tenantid: TNT49193^" -H ^"Accept:^" -H ^"User-Agent:^" --form ^"file=^@^\^"/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4^\^"^" --form ^"ownerId=^\^"ONR202611270001^\^"^" --url ^"https://dc.dlife.cn/smartcloud/portal/service/resource/api/file/uploadVideo^"`},
	} {
		t.Run(tc.format, func(t *testing.T) {
			got, err := requestCopyTextPrepared(multipartCurlPrepared(), tc.format, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("copy %s =\n%s\nwant\n%s", tc.format, got, tc.want)
			}
		})
	}
}

func TestCurlMultipartSpecialValueUsesFormString(t *testing.T) {
	req := &request.Prepared{Method: "POST", URL: "https://example.test/upload", BodyMode: "Multipart",
		Form: []request.Field{{Name: "note", Value: "@literal;still"}}, Header: http.Header{}}
	for _, tc := range []struct{ format, want string }{
		{"cURL", "--form-string 'note=@literal;still'"},
		{"cURL (CMD)", "--form-string ^\"note=^@literal;still^\""},
	} {
		got, err := sidebarSnippetText(req, tc.format)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, tc.want) {
			t.Fatalf("%s =\n%s", tc.format, got)
		}
	}
	powerShell, err := request.Snippet("PowerShell", req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(powerShell, `"note" = "@literal;still"`) {
		t.Fatalf("PowerShell =\n%s", powerShell)
	}
}

// TestCurlMultipartRoundTrip reimports both generated commands. The form rows
// survive, and the pasted boundary is gone.
func TestCurlMultipartRoundTrip(t *testing.T) {
	for _, format := range []string{"cURL", "cURL (CMD)"} {
		t.Run(format, func(t *testing.T) {
			command, err := requestCopyTextPrepared(multipartCurlPrepared(), format, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := imports.ParseCurl(command)
			if err != nil {
				t.Fatalf("parse:\n%s\n%v", command, err)
			}
			if got.BodyMode != "Multipart" || len(got.Form) != 2 || got.Form[0].Name != "file" || !got.Form[0].File ||
				got.Form[0].Value != "/Users/baba/Downloads/CleanShot 2026-11-25 at 16.03.07.mp4" ||
				got.Form[1].Name != "ownerId" || got.Form[1].Value != "ONR202611270001" {
				t.Fatalf("round trip fields = %+v", got.Form)
			}
			if request.ParseHeaderBlock(got.Headers).Get("Content-Type") != "" {
				t.Fatalf("round trip kept a Content-Type: %+v", got.Headers)
			}
		})
	}
}

// TestCurlKeepsAnotherMultipartType states a multipart type cURL would not
// choose itself, and leaves the boundary to cURL.
func TestCurlKeepsAnotherMultipartType(t *testing.T) {
	req := multipartCurlPrepared()
	req.Header.Set("Content-Type", "multipart/mixed; boundary=prepared-boundary")
	copied, err := requestCopyTextPrepared(req, "cURL", nil)
	if err != nil {
		t.Fatal(err)
	}
	shown, err := sidebarSnippetText(req, "cURL")
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{copied, shown} {
		if !strings.Contains(command, "'Content-Type: multipart/mixed'") || strings.Contains(command, "prepared-boundary") {
			t.Errorf("command does not state multipart/mixed alone:\n%s", command)
		}
		got, _, err := imports.ParseCurl(command)
		if err != nil {
			t.Fatal(err)
		}
		if contentType := request.ParseHeaderBlock(got.Headers).Get("Content-Type"); contentType != "multipart/mixed" {
			t.Errorf("reimported Content-Type %q", contentType)
		}
	}
}

// TestRightSidebarMultipartCodeIsStable renders the Code panel twice. The
// prepared request gets a new random multipart boundary each frame, but the
// generated text must not, or the editor would be rebuilt every frame.
func TestRightSidebarMultipartCodeIsStable(t *testing.T) {
	a, d := rightSidebarApp(t)
	path := filepath.Join(t.TempDir(), "upload.bin")
	if err := os.WriteFile(path, []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	d.bodyMode = "Multipart"
	d.composeBody = ""
	d.loadHeaders("", nil)
	d.formFields = []request.Field{{Name: "ownerId", Value: "ONR202611270001"}, {Name: "file", Value: path, File: true}}
	a.rightSidebar.tab = 1
	a.rightSidebar.codeFormat = "cURL"
	a.rightSidebar.codeKeep = true
	tt := newTester(t, a.view, 1500, 900)
	setLocale(t, tt, "en-US")
	tt.Frame()
	tt.Frame()
	first := a.rightSidebar.codeView
	if first == nil || !strings.Contains(first.Buffer.String(), "--form") {
		t.Fatalf("code panel = %v", first)
	}
	text := first.Buffer.String()
	if strings.Contains(text, "multipart/form-data; boundary=") || strings.Contains(text, "--data") {
		t.Fatalf("code panel kept the encoded body:\n%s", text)
	}
	tt.Frame()
	tt.Frame()
	if a.rightSidebar.codeView != first || a.rightSidebar.codeView.Buffer.String() != text {
		t.Fatalf("Code panel rebuilt an identical multipart snippet")
	}
}

// TestCurlMultipartCarriesPartTypes writes the type modifier for a part whose
// type is not octet-stream, and importing the command restores it.
func TestCurlMultipartCarriesPartTypes(t *testing.T) {
	req := multipartCurlPrepared()
	req.Form[0].ContentType, req.Form[1].ContentType = "video/mp4", "text/plain"
	for _, format := range []string{"cURL", "cURL (CMD)"} {
		t.Run(format, func(t *testing.T) {
			command, err := requestCopyTextPrepared(req, format, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(command, ";type=video/mp4") || !strings.Contains(command, ";type=text/plain") {
				t.Fatalf("%s =\\n%s\\nwant both part types", format, command)
			}
			got, _, err := imports.ParseCurl(command)
			if err != nil {
				t.Fatalf("parse:\\n%s\\n%v", command, err)
			}
			if len(got.Form) != 2 || got.Form[0].ContentType != "video/mp4" || got.Form[1].ContentType != "text/plain" {
				t.Fatalf("round trip fields = %+v", got.Form)
			}
		})
	}
}

// TestCurlMultipartOmitsTheDefaultType keeps the command short when the file
// falls back to application/octet-stream, as the request sends.
func TestCurlMultipartOmitsTheDefaultType(t *testing.T) {
	req := multipartCurlPrepared()
	req.Form[0].ContentType = "application/octet-stream"
	command, err := requestCopyTextPrepared(req, "cURL", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(command, ";type=") {
		t.Fatalf("default type was written:\\n%s", command)
	}
}

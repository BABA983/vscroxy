package app

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// hugePNG is a valid PNG header declaring width×height with no pixel data.
// DecodeConfig reads the header alone, which is enough for the size check.
func hugePNG(width, height uint32) []byte {
	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")
	data := make([]byte, 13)
	binary.BigEndian.PutUint32(data[0:], width)
	binary.BigEndian.PutUint32(data[4:], height)
	data[8], data[9] = 8, 6 // 8-bit RGBA
	binary.Write(&buf, binary.BigEndian, uint32(len(data)))
	buf.WriteString("IHDR")
	buf.Write(data)
	binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("IHDR"), data...)))
	binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.WriteString("IEND")
	binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE([]byte("IEND")))
	return buf.Bytes()
}

func TestDecodePreviewImageChecksDeclaredSize(t *testing.T) {
	if _, err := decodePreviewImage(hugePNG(60000, 60000)); err == nil {
		t.Fatal("decoded an image declaring 60000×60000")
	} else {
		var tooLarge imageTooLargeError
		if !errors.As(err, &tooLarge) || tooLarge.width != 60000 || tooLarge.height != 60000 {
			t.Fatalf("got %v, want a size error for 60000×60000", err)
		}
	}
	if _, err := decodePreviewImage(hugePNG(0xFFFFFFFF, 0xFFFFFFFF)); err == nil {
		t.Fatal("accepted a size that overflows the pixel count")
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	tiny, err := decodePreviewImage(png)
	if err != nil || tiny == nil {
		t.Fatalf("valid 1×1 PNG: %v", err)
	}
}

// TestImageResponseOpensInPreview covers the default for a decodable image:
// Preview, not Hex, while Hex stays in the format menu.
func TestImageResponseOpensInPreview(t *testing.T) {
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.flows[0].resBody = string(png)
	a.flows[0].resSize = len(png)
	a.flows[0].respHeader = http.Header{"Content-Type": {"image/png"}}
	openResponseBody(a)
	f := a.flows[0]
	if mode := a.autoBodyMode(f, 0, string(png)); mode != bodyModePreview {
		t.Fatalf("image auto mode = %d, want Preview", mode)
	}
	tt := ui.NewTester(a.view, 1100, 800)
	tt.Frame()
	if a.imageBmp[0] == nil {
		t.Fatalf("the image did not open in Preview: %q", a.imageErr[0])
	}
	modes := a.bodyModes(f, 0)
	if !slices.Contains(modes, locales.Hex()) || !slices.Contains(modes, locales.Base64()) {
		t.Fatalf("image modes do not offer Hex and Base64: %v", modes)
	}
}

// TestEditorImageResponseOpensInPreview covers the editor's response pane for
// a decodable image: Auto shows the picture, with Preview named in its format
// switch.
func TestEditorImageResponseOpensInPreview(t *testing.T) {
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/logo"}, "")
	d := a.requestDocument
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {"image/png"}}, ResponseBody: string(png), ResponseBodySize: len(png)}
	d.sendOutcome = "Response received"
	d.responseArrived()
	if !d.responseAutoPreview() {
		t.Fatal("Auto does not preview the image response")
	}
	tt := ui.NewTester(a.view, 1100, 800)
	tt.Frame()
	if d.responseImageBmp == nil {
		t.Fatalf("the image did not open in Preview: %q", d.responseImageErr)
	}
	if !tt.HasText(locales.Preview()) {
		t.Fatalf("the format switch does not name Preview: %v", tt.Texts())
	}
}

// TestEditorResponseOffersBase64 checks the request editor's format menu has
// Base64 next to Hex, for a text body too, and that choosing it shows the
// exact bytes encoded.
func TestEditorResponseOffersBase64(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/data"}, "")
	d := a.requestDocument
	body := `{"ok":true}`
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: body, ResponseBodySize: len(body)}
	d.sendOutcome = "Response received"
	d.responseArrived()
	formats, _ := responseFormatsOf(d)
	at := slices.Index(formats, "Base64")
	if at < 0 {
		t.Fatalf("response formats do not offer Base64: %v", formats)
	}
	d.responseView = at
	tt := ui.NewTester(a.view, 1100, 800)
	tt.Frame()
	want := base64.StdEncoding.EncodeToString([]byte(body))
	if !tt.HasText(want) {
		t.Fatalf("Base64 view is missing %q: %v", want, tt.Texts())
	}
}

func TestImagePreviewRefusesHugeDeclaredCanvas(t *testing.T) {
	a := workspaceApp()
	a.flows[0].resBody = string(hugePNG(60000, 60000))
	a.flows[0].respHeader = http.Header{"Content-Type": {"image/png"}}
	openResponseBody(a)
	tt := ui.NewTester(a.view, 1280, 800)
	if a.imageBmp[0] != nil || !strings.Contains(a.imageErr[0], "60,000×60,000") {
		t.Fatalf("huge image preview: bitmap=%v error=%q", a.imageBmp[0] != nil, a.imageErr[0])
	}
	if !tt.HasText("60,000×60,000") {
		t.Fatal("the size limit hint is not shown")
	}
	if err := tt.Click("Show as text"); err != nil {
		t.Fatal(err)
	}
	if a.bodyMode[0] != 1 {
		t.Fatalf("Show as text chose mode %d", a.bodyMode[0])
	}
}

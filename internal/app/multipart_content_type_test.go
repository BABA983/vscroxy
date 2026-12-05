package app

import (
	"fmt"
	"image"
	"image/draw"
	"os"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func multipartContentTypeApp(t *testing.T) *app {
	t.Helper()
	a := snapshotApp()
	openDraft(a, a.flows[0])
	d := a.requestDocument
	d.bodyMode, a.composeTab = "Multipart", composeTabBody
	d.formFields = []request.Field{
		{Name: "ownerId", Value: "ONR202611270001"},
		{Name: "file", Value: "/Users/baba/Downloads/tiny.mp4", File: true, ContentType: "video/mp4"},
		{Name: "caption", Value: "Launch clip", ContentType: "text/plain"},
		{Name: "notes", Value: "Optional notes"},
	}
	return a
}

// TestMultipartContentTypeColumnTogglesFromTheTableMenu checks the column is
// hidden until the table's menu turns it on, and that its cells edit the
// row's content type.
func TestMultipartContentTypeColumnTogglesFromTheTableMenu(t *testing.T) {
	a := multipartContentTypeApp(t)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en-US")
	tt.Frame()
	if tt.HasText(locales.ContentTypeOfRow(locales.Field(), 2)) {
		t.Fatal("the Content type column is shown before the menu turns it on")
	}
	if err := tt.Click(locales.TableOptions()); err != nil {
		t.Fatalf("open the table menu: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem(locales.ContentType()); err != nil {
		t.Fatalf("choose the Content type column: %v", err)
	}
	tt.Frame()
	if !a.showFieldContentTypes {
		t.Fatal("the menu did not turn on the Content type column")
	}
	if !tt.HasText(locales.ContentTypeOfRow(locales.Field(), 2)) {
		t.Fatalf("the content type cell for row 2 is missing: %v", tt.Texts())
	}
	label := locales.ContentTypeOfRow(locales.Field(), 2)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("video/webm")
	if got := a.requestDocument.formFields[1].ContentType; got != "video/webm" {
		t.Fatalf("edited content type = %q, want video/webm", got)
	}
}

// TestMultipartContentTypeScreenshots renders the multipart table with its
// Content type column at 1x and 3x, light and dark. Set
// VSCROXY_MULTIPART_CONTENT_TYPE_SCREENSHOTS to an output directory.
func TestMultipartContentTypeScreenshots(t *testing.T) {
	dir := os.Getenv("VSCROXY_MULTIPART_CONTENT_TYPE_SCREENSHOTS")
	if dir == "" {
		t.Skip("set VSCROXY_MULTIPART_CONTENT_TYPE_SCREENSHOTS to an output directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, scale := range []int{1, 3} {
		for _, dark := range []bool{false, true} {
			appearance := "light"
			if dark {
				appearance = "dark"
			}
			t.Run(fmt.Sprintf("%s-%dx", appearance, scale), func(t *testing.T) {
				a := multipartContentTypeApp(t)
				a.showFieldContentTypes = true
				var ctx *ui.Context
				tt := ui.NewTester(func(c *ui.Context) { ctx = c; a.view(c) }, 1440, 900)
				tt.SetLocale("en-US")
				tt.SetDark(dark)
				tt.SetScale(float32(scale))
				tt.Move(1, 1)
				tt.Frame()
				tt.Frame()
				if !tt.HasText(locales.ContentTypeOfRow(locales.Field(), 2)) {
					t.Fatalf("the Content type column is not shown: %v", tt.Texts())
				}
				pane := a.editorReqPane.Bounds(ctx)
				crop := image.Rect(int(pane.X)*scale, int(pane.Y)*scale,
					int(pane.X+pane.W)*scale, int(pane.Y+pane.H)*scale).Intersect(tt.Image().Bounds())
				out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
				draw.Draw(out, out.Bounds(), tt.Image(), crop.Min, draw.Src)
				writeFeatureScreenshot(t, dir, fmt.Sprintf("multipart-content-type-%s-%dx.png", appearance, scale), out)
			})
		}
	}
}

// TestMultipartContentTypeSurvivesLibrarySave checks the new field is written
// to a collection file and read back with the request.
func TestMultipartContentTypeSurvivesLibrarySave(t *testing.T) {
	a := workspaceApp()
	a.library.root, a.library.backupDir = t.TempDir(), t.TempDir()
	r := savedRequest{Request: request.Request{
		ID: "upload", Name: "Upload", Collection: "Shop", Method: "POST", URL: "https://example.test/upload",
		BodyMode: "Multipart", Form: []request.Field{
			{Name: "file", Value: "/tmp/tiny.mp4", File: true, ContentType: "video/mp4"},
			{Name: "meta", Value: "hi", ContentType: "text/plain"},
		},
	}}
	if err := a.writeLibrary([]savedRequest{r}, nil); err != nil {
		t.Fatal(err)
	}
	list, _, _, err := loadLibrary(a.library.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || len(list[0].Form) != 2 || list[0].Form[0].ContentType != "video/mp4" || list[0].Form[1].ContentType != "text/plain" {
		t.Fatalf("saved form = %+v", list)
	}
}

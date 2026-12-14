package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// maxURLImport is the largest document a URL import reads. A larger response
// is refused rather than truncated into a misleading collection.
const maxURLImport = 32 << 20

func (a *app) urlImportPanel(t *ui.Theme, d *importDrafts, preview *ui.Signal[*importPlan]) {
	problem, busy := ui.NewSignal(""), ui.NewSignal(false)
	load := a.previewLoader(locales.Url(), busy, problem, preview, nil)
	ui.ScrollView().Style(s.MinHeight(0), s.Grow(1), s.Gap(t.Space(uikit.SpaceXL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
		uikit.Hint(locales.ImportUrlHint())
		uikit.FormRow(locales.Url(), "", problem.Get, func() {
			uikit.Input(d.url).Placeholder("https://example.com/collection.json").Disabled(busy.Get).OnChange(func() { problem.Set("") }).
				Label(locales.Url()).AutoFocus()
		})
	})
	uikit.DialogFooter().Children(func() {
		uikit.SecondaryButton(locales.Cancel()).OnClick(func() { d.open.Set(false) })
		uikit.PrimaryButtonBusy(locales.Preview(), busy.Get).Disabled(func() bool { return busy.Get() || strings.TrimSpace(d.url.Get()) == "" }).OnClick(func() {
			raw := strings.TrimSpace(d.url.Peek())
			load(func(ctx context.Context) (*importPlan, error) {
				transport := http.DefaultTransport.(*http.Transport).Clone()
				transport.Proxy = nil // Never loop back through vscroxy's own proxy.
				client := &http.Client{Timeout: 30 * time.Second, Transport: transport}
				fetched, fetchedName, err := downloadImportURLContext(ctx, client, raw)
				if err != nil {
					return nil, err
				}
				return readImport(fetched, fetchedName)
			})
		})
	})
}

// downloadImportURLContext fetches one import document. It refuses a non-HTTP
// URL, a non-2xx answer and anything over maxURLImport instead of truncating.
func downloadImportURLContext(ctx context.Context, client *http.Client, raw string) ([]byte, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, "", fmt.Errorf("%s", locales.ImportUrlNeedsHttp())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", fmt.Errorf("the server answered %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxURLImport+1))
	if err != nil {
		return nil, "", err
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if len(data) > maxURLImport {
		return nil, "", fmt.Errorf("%s", locales.ImportUrlTooLarge())
	}
	name := path.Base(u.Path)
	if name == "." || name == "/" || name == "" {
		name = "import"
	}
	return data, name, nil
}

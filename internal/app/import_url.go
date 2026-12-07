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

func (a *app) openImportURL() {
	a.urlImportOpen, a.urlImportText, a.urlImportProblem, a.urlImportBusy = true, "", "", false
	a.invalidate()
}

func (a *app) urlImportModal(t *ui.Theme) {
	open := bound(&a.urlImportOpen)
	uikit.Modal(open, locales.ImportFromUrl2(), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ImportFromUrl2())
			text := bound(&a.urlImportText)
			// A problem belongs to the document that caused it; typing a new
			// one clears it.
			ui.Watch(text.Get, func(value, before string) {
				if value != before && a.urlImportProblem != "" {
					a.urlImportProblem = ""
					changed()
				}
			})
			ui.ScrollView().Style(s.MinHeight(0), s.Shrink(1), s.Gap(t.Space(uikit.SpaceXL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Hint(locales.ImportUrlHint())
				uikit.FormRow(locales.Url(), "", see(func() string { return a.urlImportProblem }), func() {
					uikit.Input(text).Placeholder("https://example.com/collection.json").
						Label(locales.Url()).AutoFocus()
				})
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				busy := see(func() bool { return a.urlImportBusy })
				disabled := see(func() bool {
					return a.urlImportBusy || strings.TrimSpace(text.Get()) == ""
				})
				uikit.PrimaryButtonBusy(locales.ImportAction(), busy).Disabled(disabled).OnClick(act(func() {
					a.fetchImportURL()
				}))
			})
		})
	})
}

// fetchImportURL reads the document as one cancellable progress task, then
// merges it through the same path as a dropped file.
func (a *app) fetchImportURL() {
	raw := strings.TrimSpace(a.urlImportText)
	a.urlImportBusy, a.urlImportProblem = true, ""
	var data []byte
	var name string
	a.withProgress(progressOptions{
		title:       locales.ImportURLTask(),
		location:    progressNotification,
		cancellable: true,
		settle:      func() { a.urlImportBusy = false },
		finish: func() (string, error) {
			a.urlImportOpen = false
			return a.resultNotice(func() { a.importData(data, name) })
		},
	}, func(ctx context.Context, report func(progressReport)) (string, error) {
		report(progressReport{message: locales.ImportURLTask(), percentage: 10})
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil // Never loop back through vscroxy's own proxy.
		client := &http.Client{Timeout: 30 * time.Second, Transport: transport}
		fetched, fetchedName, err := downloadImportURLContext(ctx, client, raw)
		if err != nil {
			a.publishProgress(func() { a.urlImportProblem = err.Error() })
			return "", err
		}
		report(progressReport{message: locales.ImportURLTask(), percentage: 80})
		data, name = fetched, fetchedName
		return "", nil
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

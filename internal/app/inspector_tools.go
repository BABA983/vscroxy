package app

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

type quickDecoder struct {
	open                         bool
	kind, input, inputFor, error string
	inputEditor, result          *editor.State
	fields                       []inspect.FormField
	image                        *ui.Bitmap
	mediaType                    string
}

func (a *app) openDecoder(reader *editor.State, fallback string) {
	if reader != nil {
		if selected := reader.SelectedText(); selected != "" {
			fallback = selected
		}
	}
	// The source is a snapshot, never a binding back into a request/editor.
	a.decoder = quickDecoder{open: true, kind: "Base64", input: fallback}
}

func (a *app) decoderMenu(reader *editor.State) {
	reader.ContextMenu = func(m *ui.Menu) {
		if m.Item(locales.DecodeSelection()).Disabled(reader.SelectedText() == "").Chosen() {
			a.openDecoder(reader, "")
		}
	}
}

// bodyMenu adds the body reader's own commands: the JSON node under the caret,
// copied as its path, value or key, and Decode selection. The breadcrumb cache
// is read here, so opening the menu walks a tree the frame already parsed
// rather than parsing the body again.
func (a *app) bodyMenu(c *ui.Context, reader *editor.State, crumbs *jsonBreadcrumbs, key string, provided jsonCrumbSource) {
	reader.ContextMenu = func(m *ui.Menu) {
		path := a.jsonPathTrack(crumbs, key, reader, provided)
		if len(path.Segments) > 0 {
			if m.Item(locales.CopyJsonPath()).Chosen() {
				a.copyJSONPath(c, path.JSONPath)
			}
			if m.Item(locales.CopyJsonValue()).Disabled(path.Value == "").Chosen() {
				c.Services().WriteClipboard(path.Value)
				a.done(locales.JsonValueCopied())
			}
			if m.Item(locales.CopyJsonKey()).Disabled(path.Key == "").Chosen() {
				c.Services().WriteClipboard(path.Key)
				a.done(locales.JsonKeyCopied())
			}
			m.Separator()
		}
		if m.Item(locales.DecodeSelection()).Disabled(reader.SelectedText() == "").Chosen() {
			a.openDecoder(reader, "")
		}
	}
}

func (a *app) decoderModal(c *ui.Context) {
	u := &a.decoder
	if !u.open {
		return
	}
	t := c.Theme()
	_, height := c.Size()
	uikit.Modal(c, &u.open, locales.DecodeText2(), func() {
		uikit.DialogColumn(c, uikit.DialogMedium).Height(min(530, height-70)).Children(func() {
			uikit.DialogTitle(c, locales.DecodeText2())
			ui.Row(c).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
				uikit.SelectLabels(c, &u.kind, []string{"Base64", "Base64 image", "JWT", "JSON", "XML", "Key-value", "URL component", "URL query", "Unix seconds", "Unix milliseconds"}, optionLabel).Label(locales.Decoder()).Width(185)
				uikit.Meta(c, locales.LocalPreviewDoesNotChange()).Grow(1)
			})
			ui.Column(c).Height(110).Children(func() {
				authoredText(c, &u.input, &u.inputEditor, &u.inputFor, locales.DecodeInput(), "")
			})
			if u.error != "" {
				uikit.ErrorText(c, u.error)
			}
			switch {
			case len(u.fields) > 0:
				decodedFields(c, u.fields)
			case u.image != nil:
				decodedImage(c, u.image, u.mediaType)
			case u.result != nil:
				requestCodeEditor(c, u.result)
			default:
				uikit.Hint(c, locales.ChooseAnEncodingAndDecode()).Grow(1)
			}
			uikit.DialogFooter(c).Children(func() {
				ui.Row(c).Disabled(u.result == nil || u.image != nil).Children(func() {
					if uikit.SecondaryButton(c, locales.CopyResult()).Clicked() {
						c.Services().WriteClipboard(u.result.Buffer.String())
					}
				})
				ui.Spacer(c)
				if uikit.SecondaryButton(c, locales.Close()).Clicked() {
					u.open = false
				}
				if uikit.PrimaryButton(c, locales.Decode()).Clicked() {
					decoded, err := inspect.DecodeValue(u.kind, u.input)
					u.error, u.result, u.fields, u.image, u.mediaType = "", nil, nil, nil, ""
					if err != nil {
						u.error = err.Error()
					} else {
						u.fields, u.mediaType = decoded.Fields, decoded.MediaType
						text := decoded.Text
						if len(decoded.Fields) > 0 {
							var lines strings.Builder
							for _, field := range decoded.Fields {
								lines.WriteString(field.Key + "\t" + field.Value + "\n")
							}
							text = lines.String()
						}
						if len(decoded.Image) > 0 {
							bitmap, err := decodePreviewImage(decoded.Image)
							if err != nil {
								var tooLarge imageTooLargeError
								if errors.As(err, &tooLarge) {
									u.error = locales.ImagePreviewTooLarge(tooLarge.width, tooLarge.height, previewImagePixels>>20)
								} else {
									u.error = locales.CannotDecodeImage(err.Error())
								}
							} else {
								u.image = bitmap
							}
						}
						if text != "" {
							u.result = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, SoftWrap: true, Label: locales.DecodedResult()}
						}
					}
				}
			})
		})
	})
}

// decodedFields shows key-value pairs as a table instead of one text blob.
func decodedFields(c *ui.Context, fields []inspect.FormField) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).MinHeight(0).Padding(t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceXS)).Children(func() {
		for _, field := range fields {
			ui.Row(c).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Children(func() {
				uikit.Caption(c, field.Key).Width(uikit.WidthFieldWide).TextColor(uikit.Colors(t).MutedForeground)
				uikit.Caption(c, field.Value).Grow(1)
			})
		}
	})
}

// decodedImage shows a Base64 picture at the dialog's width, never larger
// than its source.
func decodedImage(c *ui.Context, bitmap *ui.Bitmap, mediaType string) {
	t := c.Theme()
	width, height := bitmap.Size()
	ui.Column(c).Grow(1).AlignItems(ui.Center).Padding(t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).Children(func() {
		ui.Image(c, bitmap).MaxWidthPercent(100).MaxHeight(320)
		uikit.Meta(c, fmt.Sprintf("%s · %d×%d", mediaType, width, height))
	})
}

// parseResponseCookies reads every Set-Cookie line, keeping repeated names
// and counting the lines that do not parse.
func parseResponseCookies(headers http.Header) ([]*http.Cookie, int) {
	var cookies []*http.Cookie
	invalid := 0
	for _, line := range headers.Values("Set-Cookie") {
		cookie, err := http.ParseSetCookie(line)
		if err != nil {
			invalid++
		} else {
			cookies = append(cookies, cookie)
		}
	}
	return cookies, invalid
}

// cookieView reads only this exchange's headers, not the live cookie jar.
// Preserve repeated names and Set-Cookie lines; never split them on commas.
// The cookies are a read-only table like Postman's: request cookies name and
// value, response cookies their attributes too. Values stay masked until the
// reader reveals them, as dots alone.
func (a *app) cookieView(c *ui.Context, headers http.Header, response bool, reveal *bool, save func(), width float32) {
	t := c.Theme()
	var cookies []*http.Cookie
	invalid := 0
	if response {
		cookies, invalid = parseResponseCookies(headers)
	} else {
		for _, line := range headers.Values("Cookie") {
			parsed, err := http.ParseCookie(line)
			if err != nil {
				invalid++
			} else {
				cookies = append(cookies, parsed...)
			}
		}
	}
	ui.Column(c).Fill().Children(func() {
		// One row, never wrapped, as Postman puts its cookie table's actions
		// above it: the count takes the room it needs and the actions keep
		// their own. Under 360 points the save action moves into ⋯ so the
		// row still reads on one line in a narrow request pane.
		count := locales.CookiesCaptured(len(cookies))
		if !response {
			count = locales.CookieCount(len(cookies))
		}
		ui.Row(c).Height(uikit.HeightControl).FillWidth().Padding(0, t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Bind(&a.cookieBar).Children(func() {
			uikit.Small(c, count).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()

			// Bare: a link has no chip face; the row's 8-point gap is its only chrome.
			manage := ui.ButtonBase(c).Label(locales.ManageCookies())
			manage.Height(uikit.HeightControlSmall).Padding(0).AlignItems(ui.Center).Shrink(0)
			manage.Children(func() {
				uikit.Small(c, locales.ManageCookies()).TextColor(t.Accent).SingleLine()
			})
			if manage.Clicked() {
				a.openCookies()
			}
			label, icon := locales.RevealCookieValues(), lucide.Eye()
			if *reveal {
				label, icon = locales.HideCookieValues(), lucide.EyeOff()
			}
			ui.Row(c).Shrink(0).Disabled(len(cookies) == 0).Children(func() {
				revealButton := uikit.ToolbarButton(c, label, label, false).Size(24, 24).Padding(0).
					Radius(uikit.RadiusInner).Justify(ui.Center).AlignItems(ui.Center)
				revealButton.Children(func() {
					ui.Icon(c, icon).Size(uikit.IconInline, uikit.IconInline)
				})
				if revealButton.Clicked() {
					*reveal = !*reveal
				}
			})
			saveToJar := func() {
				if save == nil || len(cookies) == 0 {
					return
				}
				if uikit.SecondaryButton(c, locales.SaveCookiesToJar()).Height(uikit.HeightControlSmall).Clicked() {
					save()
				}
			}
			switch {
			case save == nil || len(cookies) == 0:
			case width < 360:
				uikit.MoreButton(c, locales.MoreCookieActions(), locales.MoreCookieActions(), func(m *ui.Menu) {
					if m.Item(locales.SaveCookiesToJar()).Chosen() {
						save()
					}
				})
			default:
				saveToJar()
			}
		})
		if invalid > 0 {
			uikit.Caption(c, locales.InvalidCookies(invalid)).TextColor(t.Warning).Padding(0, t.Space(uikit.SpaceL))
		}
		if len(cookies) == 0 {
			uikit.Hint(c, locales.NoCookiesRecordedOnThis()).Padding(t.Space(uikit.SpaceL))
			return
		}
		// The table scrolls under the pane's thin bar, which takes its own
		// gutter; a column fits only inside what is left.
		width = max(0, width-2*t.Space(uikit.SpaceL)-uikit.ScrollbarInset(t))
		// Name and Value always fit. Postman's other columns join them as
		// the pane has room, ending with SameSite: a narrow split pane is
		// still readable rather than a row cut off at the edge.
		used := float32(100 + 80) // Name, Value's minimum
		// A request Cookie header has no Domain or Path attribute; the
		// columns belong to Set-Cookie lines only.
		domain := response && used+80 <= width
		if domain {
			used += 80
		}
		path := response && used+56 <= width
		if path {
			used += 56
		}
		expires := response && used+100 <= width
		if expires {
			used += 100
		}
		httpOnly := response && used+68 <= width
		if httpOnly {
			used += 68
		}
		secure := response && used+58 <= width
		if secure {
			used += 58
		}
		sameSite := response && used+74 <= width
		columns := []uikit.KeyValueColumn{
			{Title: locales.Name(), Width: 100, Cell: func(row int, _, _ ui.Element) {
				cookie := cookies[row]
				uikit.Tip(c, uikit.Body(c, cookie.Name).TextColor(t.Text).SingleLine().MinWidth(0).Selectable(), cookie.Name)
			}},
			{Title: locales.Value(), Grow: 1, MinWidth: 80, Cell: func(row int, _, _ ui.Element) {
				cookie := cookies[row]
				value := cookie.Value
				if !*reveal {
					value = cookieDots(cookie.Value)
				}
				ink := t.TextMuted
				if *reveal {
					ink = t.Text
				}
				text := uikit.Body(c, value).TextColor(ink).SingleLine().MinWidth(0).Selectable()
				if *reveal && cookie.Value != "" {
					uikit.Tip(c, text, cookie.Value)
				}
			}},
		}
		if domain {
			columns = append(columns, uikit.KeyValueColumn{Title: locales.Domain(), Grow: 1, MinWidth: 80, Cell: func(row int, _, _ ui.Element) {
				cookieCell(c, cookies[row].Domain)
			}})
		}
		if path {
			columns = append(columns, uikit.KeyValueColumn{Title: locales.Path(), Width: 56, Cell: func(row int, _, _ ui.Element) {
				cookieCell(c, cookies[row].Path)
			}})
		}
		if expires {
			columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieExpires(), Width: 100, Cell: func(row int, _, _ ui.Element) {
				cookie := cookies[row]
				if cookie.Expires.IsZero() {
					cookieCell(c, locales.Session())
					return
				}
				at := cookie.Expires.UTC().Format("2006-01-02 15:04")
				uikit.Tip(c, uikit.Body(c, at).TextColor(t.Text).SingleLine().MinWidth(0).Selectable(), cookie.Expires.UTC().Format(time.RFC3339))
			}})
		}
		if httpOnly {
			columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieHttpOnlyColumn(), Width: 68, Cell: func(row int, _, _ ui.Element) {
				cookieFlag(c, cookies[row].HttpOnly)
			}})
		}
		if secure {
			columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieSecureColumn(), Width: 58, Cell: func(row int, _, _ ui.Element) {
				cookieFlag(c, cookies[row].Secure)
			}})
		}
		if sameSite {
			columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieSameSite(), Width: 74, Cell: func(row int, _, _ ui.Element) {
				cookieCell(c, cookieSameSite(cookies[row].SameSite))
			}})
		}
		uikit.KeyValueTable(c, uikit.KeyValueTableOptions{
			Key: "cookies-" + strconv.FormatBool(response), Rows: len(cookies),
			Columns: columns,
		}).Padding(0, t.Space(uikit.SpaceL))
	})
}

// cookieDots is a masked cookie value in this table: bullets alone, as
// Postman shows them, with no "masked" word to spend a column on. A long
// value is cut to a readable run; the empty value stays empty.
func cookieDots(value string) string {
	n := utf8.RuneCountInString(value)
	if n == 0 {
		return ""
	}
	return strings.Repeat("•", min(max(n, 8), 32))
}

// cookieCell is one plain, selectable cell of the cookie table: an em dash
// where the cookie has no value for it, and a tip with the whole text.
func cookieCell(c *ui.Context, value string) {
	if value == "" {
		uikit.Meta(c, "—").Selectable()
		return
	}
	uikit.Tip(c, uikit.Body(c, value).TextColor(c.Theme().Text).SingleLine().MinWidth(0).Selectable(), value)
}

// cookieFlag is a boolean cookie attribute as the table reads it: true or
// false, exactly as Postman shows HttpOnly and Secure.
func cookieFlag(c *ui.Context, on bool) {
	uikit.Body(c, strconv.FormatBool(on)).TextColor(c.Theme().Text).Selectable()
}

// cookieSameSite is a cookie's SameSite attribute as a cell reads it. The
// names are the protocol's own tokens, not interface copy.
func cookieSameSite(sameSite http.SameSite) string {
	switch sameSite {
	case http.SameSiteLaxMode:
		return "Lax"
	case http.SameSiteStrictMode:
		return "Strict"
	case http.SameSiteNoneMode:
		return "None"
	default:
		return "Default"
	}
}

package app

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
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
	a.invalidate()
}

// bodyPointer is where the pointer last was in a body's editor.
type bodyPointer struct {
	reader *editor.State
	at     ui.Point
}

// bodyMenu adds the body reader's own commands: the JSON node under the pointer,
// copied as its path, value or key, and Decode selection. The breadcrumb cache
// is read here, so opening the menu walks a tree the frame already parsed
// rather than parsing the body again. edit, if any, adds its own item for that
// node first.
func (a *app) bodyMenu(reader *editor.State, crumbs *jsonBreadcrumbs, key string, provided jsonCrumbSource, source string, doc *requestDocument, edit func(*ui.Menu, jsonc.BreadcrumbPath)) {
	c := ui.Current()
	// The menu opens before the editor hears the secondary press, which
	// leaves the caret where it was: remember the pointer to move it. A key
	// means the menu key would open the menu at the caret.
	reader.OnInput = func(ev editor.InputEvent) bool {
		switch ev.Kind {
		case editor.InputPointerMove:
			a.bodyPointer = bodyPointer{reader, ui.Point{X: ev.X, Y: ev.Y}}
		case editor.InputKeyDown:
			a.bodyPointer = bodyPointer{}
		}
		return false
	}
	reader.ContextMenu = func(m *ui.Menu) {
		if p := a.bodyPointer; p.reader == reader {
			if at, ok := reader.OffsetAt(p.at); ok {
				if s := reader.Selection(); at < min(s.Anchor, s.Head) || at > max(s.Anchor, s.Head) {
					reader.Select(at, at)
				}
			}
		}
		path, edit := a.jsonPathTrack(crumbs, key, reader, provided), edit
		if len(path.Segments) > 0 {
			if edit != nil && jsontext.Value(crumbs.text).IsValid() {
				edit(m, path)
				edit = nil
			}
			m.Item(locales.CopyJsonPath()).Icon(menuIcon(lucide.Route())).OnClick(func() {
				a.copyJSONPath(path.JSONPath)
			})
			m.Item(locales.CopyJsonValue()).Icon(menuIcon(lucide.Copy())).Disabled(path.Value == "").OnClick(func() {
				c.WriteClipboard(path.Value)
				a.done(locales.JsonValueCopied())
			})
			m.Item(locales.CopyJsonKey()).Icon(menuIcon(lucide.KeyRound())).Disabled(path.Key == "").OnClick(func() {
				c.WriteClipboard(path.Key)
				a.done(locales.JsonKeyCopied())
			})
			if len(path.Segments) > 1 && jsontext.Value(crumbs.text).IsValid() {
				var pointer jsontext.Pointer
				for _, part := range path.Segments[1:] {
					name := part.Segment.Key
					if part.Segment.IsIndex {
						name = strconv.Itoa(part.Segment.Index)
					}
					pointer = pointer.AppendToken(name)
				}
				a.jsonFieldMenu(m, customColumn{Source: source, Name: string(pointer)}, path.Value, doc)
			}
			m.Separator()
		}
		if edit != nil {
			edit(m, jsonc.BreadcrumbPath{})
		}
		m.Item(locales.DecodeSelection()).Icon(menuIcon(lucide.Binary())).Disabled(reader.SelectedText() == "").OnClick(func() {
			a.openDecoder(reader, "")
		})
	}
}

func (a *app) decoderModal() {
	c := ui.Current()
	u := &a.decoder
	open := bindField(&u.open)
	t := ui.Untrack(c.Theme)
	size := c.Size()
	uikit.Modal(open, locales.DecodeText2(), func() {
		state := ui.NewSignal(uint64(0))
		uikit.DialogColumn(uikit.DialogMedium).Style(s.Height(func() float32 { return min(530, size.Get().Height-70) })).Children(func() {
			uikit.DialogTitle(locales.DecodeText2())
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
				uikit.SelectLabels(bindField(&u.kind), []string{"Base64", "Base64 image", "JWT", "JSON", "XML", "Key-value", "URL component", "URL query", "Unix seconds", "Unix milliseconds"}, optionLabel).Label(locales.Decoder()).Style(s.Width(185))
				uikit.Meta(locales.LocalPreviewDoesNotChange()).Style(s.Grow(1))
			})
			ui.Column().Style(s.Height(110)).Children(func() {
				authoredText(&u.input, &u.inputEditor, &u.inputFor, locales.DecodeInput(), "")
			})
			ui.Show(observeValue(func() bool { return u.error != "" }).Get, func() {
				uikit.ErrorText(observeField(&u.error).Get)
			})
			ui.DynamicOn(state.Get, func(uint64) {
				switch {
				case len(u.fields) > 0:
					decodedFields(u.fields)
				case u.image != nil:
					decodedImage(u.image, u.mediaType)
				case u.result != nil:
					requestCodeEditor(u.result)
				default:
					uikit.Hint(locales.ChooseAnEncodingAndDecode()).Style(s.Grow(1))
				}
			})
			uikit.DialogFooter().Children(func() {
				ui.Row().Disabled(observeValue(func() bool { return u.result == nil || u.image != nil }).Get).Children(func() {
					uikit.SecondaryButton(locales.CopyResult()).OnClick(act(func() {
						if u.result != nil {
							c.WriteClipboard(u.result.Buffer.String())
						}
					}))
				})
				ui.Spacer()
				uikit.SecondaryButton(locales.Close()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.Decode()).OnClick(act(func() {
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
								if tooLarge, ok := errors.AsType[imageTooLargeError](err); ok {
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
					state.Set(state.Peek() + 1)
				}))
			})
		})
	})
}

// decodedFields shows key-value pairs as a table instead of one text blob.
func decodedFields(fields []inspect.FormField) {
	t := ui.Untrack(ui.Current().Theme)
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceM)), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		for _, field := range fields {
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
				uikit.Caption(field.Key).Style(s.Width(uikit.WidthFieldWide), s.TextColor(uikit.P.MutedForeground))
				uikit.Caption(field.Value).Style(s.Grow(1))
			})
		}
	})
}

// decodedImage shows a Base64 picture at the dialog's width, never larger
// than its source.
func decodedImage(bitmap *ui.Bitmap, mediaType string) {
	t := ui.Untrack(ui.Current().Theme)
	width, height := bitmap.Size()
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
		ui.Image(func() ui.ImageSource { return bitmap }).Style(s.MaxWidth(s.Percent(100)), s.MaxHeight(320))
		uikit.Meta(fmt.Sprintf("%s · %d×%d", mediaType, width, height))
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
func (a *app) cookieView(headers http.Header, response bool, reveal *bool, save func(), width float32) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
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
	revealed := ui.NewSignal(*reveal)
	ui.Watch(revealed.Get, func(value, before bool) {
		if value == before {
			return
		}
		*reveal = value
		changed()
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// One row, never wrapped, as Postman puts its cookie table's actions
		// above it: the count takes the room it needs and the actions keep
		// their own. Under 360 points the save action moves into ⋯ so the
		// row still reads on one line in a narrow request pane.
		count := locales.CookiesCaptured(len(cookies))
		if !response {
			count = locales.CookieCount(len(cookies))
		}
		ui.Row().Style(s.Height(uikit.HeightControl), s.Width(s.Fill), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Ref(&a.cookieBar).Children(func() {
			uikit.Small(count).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))

			// Bare: a link has no chip face; the row's 8-point gap is its only chrome.
			manage := ui.ButtonBase().Label(locales.ManageCookies()).
				Style(s.Height(uikit.HeightControlSmall), s.Padding(0), s.Align(s.Center), s.Shrink(0))
			manage.Children(func() {
				uikit.Small(locales.ManageCookies()).Style(s.TextColor(s.Palette.Accent), s.SingleLine(true))
			})
			manage.OnClick(act(func() {
				a.openCookies()
			}))
			ui.Row().Style(s.NoShrink(true)).Disabled(len(cookies) == 0).Children(func() {
				ui.DynamicOn(observeValue(func() bool { return *reveal }).Get, func(on bool) {
					label, icon := locales.RevealCookieValues(), lucide.Eye()
					if on {
						label, icon = locales.HideCookieValues(), lucide.EyeOff()
					}
					revealButton := uikit.ToolbarButton(label, label, false).
						Style(s.Width(24), s.Height(24), s.Padding(0), s.Radius(uikit.RadiusInner), s.Justify(s.Center), s.Align(s.Center))
					revealButton.Children(func() {
						ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
					})
					revealButton.OnClick(func() {
						revealed.Set(!revealed.Peek())
					})
				})
			})
			saveToJar := func() {
				if save == nil || len(cookies) == 0 {
					return
				}
				uikit.SecondaryButton(locales.SaveCookiesToJar()).Style(s.Height(uikit.HeightControlSmall)).OnClick(act(save))
			}
			switch {
			case save == nil || len(cookies) == 0:
			case width < 360:
				uikit.MoreButton(locales.MoreCookieActions(), locales.MoreCookieActions(), func(m *ui.Menu) {
					m.Item(locales.SaveCookiesToJar()).OnClick(act(save))
				})
			default:
				saveToJar()
			}
		})
		if invalid > 0 {
			uikit.Caption(locales.InvalidCookies(invalid)).Style(s.TextColor(s.Palette.Warning), s.Padding(0, t.Space(uikit.SpaceL)))
		}
		if len(cookies) == 0 {
			uikit.Hint(locales.NoCookiesRecordedOnThis()).Style(s.Padding(t.Space(uikit.SpaceL)))
			return
		}
		// The table scrolls under the pane's thin bar, which takes its own
		// gutter; a column fits only inside what is left.
		width = max(0, width-2*t.Space(uikit.SpaceL)-t.ScrollbarStyle.TrackWidth)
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
		ui.DynamicOn(observeValue(func() bool { return *reveal }).Get, func(reveal bool) {
			columns := []uikit.KeyValueColumn{
				{Title: locales.Name(), Width: 100, Cell: func(row int, _, _ ui.Element) {
					cookie := cookies[row]
					uikit.Tip(uikit.Body(cookie.Name).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0)).Selectable(), cookie.Name)
				}},
				{Title: locales.Value(), Grow: 1, MinWidth: 80, Cell: func(row int, _, _ ui.Element) {
					cookie := cookies[row]
					value := cookie.Value
					if !reveal {
						value = cookieDots(cookie.Value)
					}
					ink := s.Palette.TextMuted
					if reveal {
						ink = s.Palette.Text
					}
					text := uikit.Body(value).Style(s.TextColor(ink), s.SingleLine(true), s.MinWidth(0)).Selectable()
					if reveal && cookie.Value != "" {
						uikit.Tip(text, cookie.Value)
					}
				}},
			}
			if domain {
				columns = append(columns, uikit.KeyValueColumn{Title: locales.Domain(), Grow: 1, MinWidth: 80, Cell: func(row int, _, _ ui.Element) {
					cookieCell(cookies[row].Domain)
				}})
			}
			if path {
				columns = append(columns, uikit.KeyValueColumn{Title: locales.Path(), Width: 56, Cell: func(row int, _, _ ui.Element) {
					cookieCell(cookies[row].Path)
				}})
			}
			if expires {
				columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieExpires(), Width: 100, Cell: func(row int, _, _ ui.Element) {
					cookie := cookies[row]
					if cookie.Expires.IsZero() {
						cookieCell(locales.Session())
						return
					}
					at := cookie.Expires.UTC().Format("2006-01-02 15:04")
					uikit.Tip(uikit.Body(at).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0)).Selectable(), cookie.Expires.UTC().Format(time.RFC3339))
				}})
			}
			if httpOnly {
				columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieHttpOnlyColumn(), Width: 68, Cell: func(row int, _, _ ui.Element) {
					cookieFlag(cookies[row].HttpOnly)
				}})
			}
			if secure {
				columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieSecureColumn(), Width: 58, Cell: func(row int, _, _ ui.Element) {
					cookieFlag(cookies[row].Secure)
				}})
			}
			if sameSite {
				columns = append(columns, uikit.KeyValueColumn{Title: locales.CookieSameSite(), Width: 74, Cell: func(row int, _, _ ui.Element) {
					cookieCell(cookieSameSite(cookies[row].SameSite))
				}})
			}
			uikit.KeyValueTable(uikit.KeyValueTableOptions{
				Key: "cookies-" + strconv.FormatBool(response), Rows: func() int { return len(cookies) },
				Columns: columns,
			}).Style(s.Padding(0, t.Space(uikit.SpaceL)))
		})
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
func cookieCell(value string) {
	if value == "" {
		uikit.Meta("—").Selectable()
		return
	}
	uikit.Tip(uikit.Body(value).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0)).Selectable(), value)
}

// cookieFlag is a boolean cookie attribute as the table reads it: true or
// false, exactly as Postman shows HttpOnly and Secure.
func cookieFlag(on bool) {
	uikit.Body(strconv.FormatBool(on)).Style(s.TextColor(s.Palette.Text)).Selectable()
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

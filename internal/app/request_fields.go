package app

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/uikit"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// payloadArea keeps clipboard line endings in text sent as bytes. MyGo calls
// OnPaste for both the keyboard and the edit menu, before normalizing to LF.
func payloadArea(value *ui.Signal[string], label string) *ui.TextAreaElement {
	area := uikit.TextArea(value, label)
	c := ui.Current()
	return area.OnPaste(func(text string) bool {
		if !strings.ContainsRune(text, '\r') {
			return false
		}
		start, end := area.TextSelection()
		old := value.Peek()
		next := old[:runeToByte(old, start)] + text + old[runeToByte(old, end):]
		// Let the editor record the undo step. A signal correction joins
		// that edit; move the caret once the longer value is installed.
		area.ReplaceText(start, end, text)
		value.Set(next)
		caret := start + utf8.RuneCountInString(text)
		c.Post(func() { area.SetTextSelection(caret, caret) })
		return true
	})
}

// numberText seeds a number field's text from its value the first time the
// field is drawn. A caller that resets the value from elsewhere resets the
// text with it.
func numberText(text *string, value float64) {
	if *text == "" {
		*text = strconv.Itoa(int(value))
	}
}

// pathEditor edits the values of the URL's :name path segments. The names come
// from the URL, so there are no rows to add or remove; a blank value is sent as
// {{name}}.
func (a *app) pathEditor(d *requestDocument, t *ui.Theme) {
	// The names come from the URL; a name added or removed makes the rows
	// anew, while a value typed into one is bound.
	ui.DynamicOn(derive(func() string { return strings.Join(request.PathNames(d.composeURL), "\x00") }).Get, func(string) {
		d.pathRows = pathRowsFor(d.composeURL, d.pathRows)
		if len(d.pathRows) == 0 {
			return
		}
		noun := locales.Parameter()
		ui.Column().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Label(locales.PathParameters())
			for i := range d.pathRows {
				r := &d.pathRows[i]
				ui.Row().Key(fmt.Sprintf("path-row-%d", i)).Style(style.Height(uikit.HeightRow), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
					ui.Row().Style(style.Width(uikit.WidthNarrow), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
						uikit.DataBody(":"+r.Name).Style(style.SingleLine(true), style.Shrink(1))
						a.unicodeMarker(fmt.Sprintf("path-name-hint-%d", i), r.Name, false)
					})
					ui.Box().Style(style.Basis(0), style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							a.variableGridInput(fmt.Sprintf("path-value-%d", i), &r.Value, locales.Value(), locales.ValueOfRow(noun, i+1), d.composeCollection, false, true).Style(style.Grow(1), style.MinWidth(0))
							a.unicodeMarker(fmt.Sprintf("path-value-hint-%d", i), r.Value, false)
						})
					})
				})
			}
		})
	})
}

// pathRowsFor keeps the value of each :name segment of url, in URL order, from
// the rows that already hold it. A name the URL no longer has is dropped, and a
// name with no row is blank.
func pathRowsFor(url string, rows []request.Field) []request.Field {
	var out []request.Field
	for _, name := range request.PathNames(url) {
		if slices.ContainsFunc(out, func(f request.Field) bool { return f.Name == name }) {
			continue
		}
		value := ""
		if at := slices.IndexFunc(rows, func(f request.Field) bool { return f.Name == name }); at >= 0 {
			value = rows[at].Value
		}
		out = append(out, request.Field{Name: name, Value: value})
	}
	return out
}

func (a *app) paramsEditor(d *requestDocument, t *ui.Theme) {
	a.pathEditor(d, t)
	// The rows follow a URL changed elsewhere, as the address bar's edits.
	// The table's own edits write the URL and mark it as read, so they never
	// remake the rows the reader is typing in.
	revision := ui.NewSignal(0)
	// The first mount reads a URL that no table has read yet; later edits
	// elsewhere follow the same way, while an edit here marks the URL read.
	refresh := func() {
		rows, err := queryRowsFor(d.composeURL, d.queryRows)
		d.querySource, d.queryError = d.composeURL, ""
		if err != nil {
			d.queryError = err.Error()
			return
		}
		d.queryRows = rows
	}
	if d.querySource != d.composeURL {
		refresh()
	}
	first := true
	ui.Watch(observeField(&d.composeURL).Get, func(v, _ string) {
		if first {
			first = false
			return
		}
		if d.querySource == v {
			return
		}
		refresh()
		revision.Set(revision.Peek() + 1)
		changed()
	})
	ui.Show(observeValue(func() bool { return d.queryError != "" }), func() {
		uikit.ErrorText(observeField(&d.queryError).Get)
	})
	update := func() {
		encode := a.inheritance(d.composeCollection).InheritSettings(d.settings).EncodesURL()
		var parts []string
		for _, row := range d.queryRows {
			if row.Disabled || row.Name == "" && row.Value == "" {
				continue
			}
			if encode {
				parts = append(parts, escapeQueryField(row.Name)+"="+escapeQueryField(row.Value))
			} else {
				parts = append(parts, row.Name+"="+row.Value)
			}
		}
		// URL.String would escape authored templates such as {{baseUrl}}.
		base, fragment, hasFragment := strings.Cut(d.composeURL, "#")
		base, _, _ = strings.Cut(base, "?")
		if len(parts) > 0 {
			base += "?" + strings.Join(parts, "&")
		}
		if hasFragment {
			base += "#" + fragment
		}
		d.composeURL = base
		d.querySource = d.composeURL
	}
	ui.DynamicOn(derive(revision.Get).Get, func(int) {
		if d.queryError != "" {
			return
		}
		bulk := ui.NewSignal(false)
		ui.Show(bulk, func() {
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				uikit.Small(locales.QueryParams())
				ui.Spacer()
				uikit.LinkButton(locales.KeyValueEdit()).OnClick(func() { bulk.Set(false) })
			})
			uikit.Hint(locales.BulkQueryHint())
			previous := d.queryRows
			text := bulkQueryText(previous)
			seen := text
			state := &editor.State{Buffer: editor.NewBuffer(text), NoScrollPastEnd: true, SoftWrap: true, Label: locales.BulkQueryEditor()}
			followEditor(&text, &state, &seen, func() {
				d.queryRows = bulkQueryRows(text, previous)
				update()
			})
			requestCodeEditor(state)
		}, func() {
			caption := ""
			if len(d.pathRows) > 0 {
				caption = locales.QueryParams()
			}
			a.requestFieldsEditor(&d.queryRows, fieldsOptions{collection: d.composeCollection, caption: caption,
				headerEnd: func() { uikit.LinkButton(locales.BulkEdit()).OnClick(func() { bulk.Set(true) }) },
				key:       "parameter", focus: d.unicodeHandle, description: true, measure: &d.fieldTablePane, seen: &d.fieldTableWidth,
				onChange: update}, locales.Parameter())
		})
	})
}

func escapeQueryField(text string) string {
	var b strings.Builder
	start := 0
	for _, ref := range request.VariableRefs(text) {
		b.WriteString(url.QueryEscape(text[start:ref.Start]))
		b.WriteString(text[ref.Start:ref.End])
		start = ref.End
	}
	b.WriteString(url.QueryEscape(text[start:]))
	return b.String()
}

// Escape the line syntax, not URL data: a literal + stays a plus, and a
// newline in a decoded value must never turn into another parameter.
var bulkEscape = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
var bulkUnescape = strings.NewReplacer("%25", "%", "%0D", "\r", "%0A", "\n")

func bulkQueryText(rows []request.Field) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		key := strings.ReplaceAll(bulkEscape.Replace(row.Name), ":", "%3A")
		if strings.HasPrefix(key, "//") {
			key = "%2F" + key[1:]
		}
		if row.Disabled {
			key = "//" + key
		}
		lines[i] = key + ":" + bulkEscape.Replace(row.Value)
	}
	return strings.Join(lines, "\n")
}

func bulkQueryRows(text string, previous []request.Field) []request.Field {
	var rows []request.Field
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		line, disabled := strings.CutPrefix(line, "//")
		key, value, _ := strings.Cut(line, ":")
		key = strings.ReplaceAll(strings.ReplaceAll(key, "%3A", ":"), "%2F", "/")
		rows = append(rows, request.Field{Name: bulkUnescape.Replace(key), Value: bulkUnescape.Replace(value), Disabled: disabled})
	}
	keepFieldDescriptions(rows, previous)
	return rows
}

// queryRowsFor reads a URL's query rows in their written order and carries a
// description from the previous rows by key occurrence. A key that was
// renamed loses its description, as the row is a new one.
func queryRowsFor(raw string, previous []request.Field) ([]request.Field, error) {
	rows, err := parseQueryRows(raw)
	if err != nil {
		return nil, err
	}
	return restoreFieldRows(rows, previous), nil
}

// Disabled rows aren't in the URL or header block. Keep their positions and
// leave their descriptions out of the enabled occurrences of the same key.
func restoreFieldRows(rows, previous []request.Field) []request.Field {
	if !slices.ContainsFunc(previous, func(row request.Field) bool { return row.Disabled }) {
		keepFieldDescriptions(rows, previous)
		return rows
	}
	enabled := slices.DeleteFunc(slices.Clone(previous), func(row request.Field) bool { return row.Disabled })
	keepFieldDescriptions(rows, enabled)
	out := make([]request.Field, 0, len(rows)+len(previous)-len(enabled))
	for _, row := range previous {
		if row.Disabled {
			out = append(out, row)
		} else if len(rows) > 0 {
			out, rows = append(out, rows[0]), rows[1:]
		}
	}
	return append(out, rows...)
}

func keepFieldDescriptions(rows, previous []request.Field) {
	descriptions := map[string][]string{}
	for _, row := range previous {
		descriptions[row.Name] = append(descriptions[row.Name], row.Description)
	}
	seen := map[string]int{}
	for i := range rows {
		name := rows[i].Name
		if at := seen[name]; at < len(descriptions[name]) {
			rows[i].Description = descriptions[name][at]
		}
		seen[name]++
	}
}

// parseQueryRows reads the URL's query pairs, preserving order, duplicates
// and escapes. net/url's Query() sorts keys and loses that order.
func parseQueryRows(raw string) ([]request.Field, error) {
	base, _, _ := strings.Cut(raw, "#")
	_, query, _ := strings.Cut(base, "?")
	var rows []request.Field
	for part := range strings.SplitSeq(query, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		key, err := url.QueryUnescape(key)
		if err != nil {
			return nil, err
		}
		value, err = url.QueryUnescape(value)
		if err != nil {
			return nil, err
		}
		rows = append(rows, request.Field{Name: key, Value: value})
	}
	return rows, nil
}

// queryDescriptionsFor aligns the table's descriptions with the URL's query
// pairs. A row no longer in the URL contributes nothing.
func queryDescriptionsFor(raw string, rows []request.Field) []string {
	parsed, err := parseQueryRows(raw)
	if err != nil {
		return nil
	}
	descriptions := map[string][]string{}
	for _, row := range rows {
		if row.Disabled || row.Name == "" {
			continue
		}
		descriptions[row.Name] = append(descriptions[row.Name], row.Description)
	}
	seen := map[string]int{}
	out := make([]string, len(parsed))
	any := false
	for i, row := range parsed {
		at := seen[row.Name]
		if at < len(descriptions[row.Name]) {
			out[i] = descriptions[row.Name][at]
			any = any || out[i] != ""
		}
		seen[row.Name]++
	}
	if !any {
		return nil
	}
	return out
}

// fieldsOptions says what a row table edits: file parts carry a File flag,
// and header values are masked while their key is a credential.
type fieldsOptions struct {
	file bool
	// fileRoom reserves the Value cell's file-toggle room even when the
	// table is a URL-encoded one. Both form body modes then decide the
	// Description column from the same width, so switching mode does not
	// make a column appear or disappear at the same pane size.
	fileRoom bool
	secret   bool
	// description adds the row's documentation column.
	description bool
	// contentType adds the multipart table's optional per-part Content type
	// column when the reader turns it on.
	contentType bool
	collection  string
	// caption names the table above its grid, as "Query Params" or "Headers".
	caption string
	// headerEnd draws the table's own actions at the end of the last titled
	// header cell, as Postman puts Bulk Edit there instead of on a toolbar.
	headerEnd func()
	// captionEnd draws the table's own actions at the end of its caption row,
	// where they never crowd a column heading.
	captionEnd func()
	// key is the locale-independent name used for row focus handles and the
	// table's own empty-row state.
	key string
	// focus hands a row cell its element, so a send warning can open it.
	focus func(string) *ui.Element
	// measure receives the table's laid-out width, which decides whether the
	// Description column fits. seen keeps the last non-zero width while the
	// table is not mounted, so a mode switch does not flash a column.
	measure *ui.Element
	seen    *float32
	// filters are the captured values a row's context menu offers, by name.
	filters map[string][]string
	// header turns on the Headers table's completion of standard names in the
	// Key cell and of common values in the Value cell.
	header bool
	// generated are the Headers tab's read-only auto headers, drawn above the
	// user's rows. override adds one as an editable header.
	generated []request.GeneratedHeader
	override  func(name string)
	// onChange runs after a cell's edit, an add or a remove, so the screen
	// that owns the rows can write what they now say: the URL's query, the
	// headers block. It runs on the UI thread, in the handler.
	onChange func()
}

// fieldsKey is stable across languages: a localized noun labels the row, but
// the handle a warning opens must keep its name when the app's locale changes.
func fieldsKey(opts fieldsOptions, noun, part string, row int) string {
	return fmt.Sprintf("%s-%s-%d", cmp.Or(opts.key, noun), part, row)
}

// Fields are rows rather than a map: duplicate names, disabled entries and file
// parts all survive saving. Only Send/export reads a selected file. The table
// itself is the kit's grid: its trailing empty row adds a row when typed into.
func (a *app) requestFieldsEditor(rows *[]request.Field, opts fieldsOptions, noun string) bool {
	t := ui.Untrack(ui.Current().Theme)
	edit := opts.onChange
	if edit == nil {
		edit = func() {}
	}
	auto := len(opts.generated)
	// A grid cell's minimum describes its content; each editable titled
	// column also keeps GridCellPadding at both sides.
	cellInset := 2 * t.Space(uikit.GridCellPadding)
	keyGrow, valueGrow, keyMin, valueMin := float32(1), float32(2), float32(uikit.WidthNarrow), float32(uikit.WidthPicker)
	contentTypeMin := float32(uikit.WidthPicker)
	if opts.header {
		// Header names are the longer half of a row, and a generated row also
		// carries its info button. Give the key a little more of the width
		// than a query or form table needs, while the calculated Content-Length
		// value still fits.
		keyGrow = 1.3
	}
	// The value cell also holds its row actions: the mask/file toggle and the
	// delete action. Keep their room inside the column minimum, so a wide
	// value can never squeeze them into its text. A table with no masked or
	// file row spends the second action's room on the Description column.
	valueMin += uikit.HeightRowAction + t.Space(uikit.SpaceXS)
	if opts.file || opts.fileRoom || opts.secret && slices.ContainsFunc(*rows, func(r request.Field) bool { return sensitiveHeader(r.Name) }) {
		valueMin += uikit.HeightRowAction + t.Space(uikit.SpaceXS)
	}
	window := ui.Current().Size()
	// The table's own width decides whether the Description column fits, and
	// follows the pane as it is resized or the divider moves. The readers are
	// made once here, not in the memo: each one a binding reads follows the
	// element.
	var tableSize ui.Reader[ui.Size]
	if opts.measure != nil {
		tableSize = a.workbench.layoutSize(opts.measure.Size())
	}
	paneSize := a.workbench.layoutSize(a.editorReqPane.Size())
	type gridLayout struct{ description, contentType, compact bool }
	layout := derive(func() gridLayout {
		tableWidth := float32(0)
		if tableSize != nil {
			tableWidth = tableSize.Get().Width
		}
		if tableWidth == 0 {
			tableWidth = paneSize.Get().Width - 2*t.Space(uikit.SpaceL)
		}
		grid := gridLayout{contentType: opts.contentType && a.showFieldContentTypes}
		if tableWidth <= 0 {
			grid.description = opts.description && window.Get().Width >= uikit.WidthWide*6+uikit.HeightControl*2
			return grid
		}
		left := tableWidth - 2*uikit.HairlineWidth - uikit.HeightControl - keyMin - valueMin - 2*cellInset
		if grid.contentType {
			left -= contentTypeMin + cellInset
		}
		grid.compact = left < 0
		grid.description = opts.description && left >= uikit.WidthNarrow+cellInset
		return grid
	})

	ui.DynamicOn(layout.Get, func(grid gridLayout) {
		// In a tight split let text truncate before clipping the row actions.
		keyMin, valueMin, contentTypeMin := keyMin, valueMin, contentTypeMin
		captionEnd, headerEnd := opts.captionEnd, opts.headerEnd
		if grid.compact {
			keyMin, valueMin, contentTypeMin = 0, valueMin-uikit.WidthPicker, 0
			if headerEnd != nil {
				captionEnd, headerEnd = headerEnd, nil
			}
		}
		// The rows are made again when one is added or removed: a cell keeps
		// the field it edits while the count is the same.
		ui.DynamicOn(observeValue(func() int { return len(*rows) }).Get, func(int) {
			columns := []uikit.KeyValueColumn{
				{
					Width: uikit.HeightControl,
					Cell: func(row int, line, _ ui.Element) {
						if row < auto {
							// A generated row has no switch: overriding it is the
							// only way to make it the user's own.
							return
						}
						r := &(*rows)[row-auto]
						on := ui.NewSignal(!r.Disabled)
						line.Style(style.Dynamic(func() style.Attr {
							if !on.Get() && !line.FocusWithin() {
								return style.Opacity(0.6)
							}
							return style.Attr{}
						}))
						settingWatch(on, func(v bool) {
							r.Disabled = !v
							edit()
							changed()
						})
						ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							uikit.Tip(uikit.OutlineCheckbox(on, "").Label(locales.EnableRow(noun, row-auto+1)), locales.UncheckedRowsStayHereAnd())
						})
					},
				},
				{
					Title: locales.Key(), Grow: keyGrow, MinWidth: keyMin,
					Cell: func(row int, _ ui.Element, cell ui.Element) {
						if row < auto {
							a.generatedHeaderKey(t, opts, row)
							return
						}
						r := &(*rows)[row-auto]
						ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							keyName := fieldsKey(opts, noun, "key", row-auto+1)
							var headers []headerCompletion
							if opts.header {
								headers = append(headers, headerCompletion{kind: completeHeaderName})
							}
							sig, in, el := a.gridField(keyName, &r.Name, locales.Key(), locales.KeyOfRow(noun, row-auto+1), opts.collection, false, false, headers...)
							if opts.focus != nil {
								if f := opts.focus(keyName); f != nil {
									el.Ref(f)
								}
							}
							settingWatch(sig, func(string) {
								edit()
								changed()
							})
							field := uikit.TruncatedCell(in, observeField(&r.Name).Get, false, t.Space(uikit.GridCellPadding), style.Palette.Background)
							cellBorder(t, cell, field, false, false)
							if opts.header {
								ui.DynamicOn(observeValue(func() [2]string { return [2]string{r.Name, r.Value} }).Get, func(pair [2]string) {
									if headerDoc(pair[0]) != "" {
										info := ui.Icon(lucide.Info()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.MarginEnd(t.Space(uikit.SpaceS)), style.TextColor(style.Palette.TextMuted))
										headerContext{request: true}.tip(info, pair[0], pair[1])
									}
								})
							}
							if values, ok := opts.filters[r.Name]; ok {
								// The capture's own values are what a filter can
								// search for, as the reader offers them.
								uikit.ContextMenu(field, a.headerFilterMenu(r.Name, values))
							}
							a.unicodeMarker(fmt.Sprintf("%s-key-hint-%d", noun, row-auto+1), r.Name, false)
						})
					},
				},
				{
					Title: locales.Value(), Grow: valueGrow, MinWidth: valueMin,
					Cell: func(row int, line, cell ui.Element) {
						if row < auto {
							a.generatedHeaderValue(t, opts, row)
							return
						}
						r := &(*rows)[row-auto]
						// Masked until the reader reveals this row with its eye: the
						// keyboard alone never shows a credential, so tabbing
						// through a table cannot put one on a shared screen.
						secret := opts.secret && sensitiveHeader(r.Name)
						// The eye changes the row without remaking it: the cell
						// is made once and follows a signal.
						revealed := ui.NewSignal(r.Revealed)
						masked := func() bool { return secret && !revealed.Get() }
						hovered := ui.NewSignal(false)
						line.OnHover(hovered.Set)
						ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							valueKey := fieldsKey(opts, noun, "value", row-auto+1)
							var headers []headerCompletion
							if opts.header {
								headers = append(headers, headerCompletion{kind: completeHeaderValue, header: &r.Name})
							}
							sig, in, el := a.gridField(valueKey, &r.Value, locales.Value(), locales.ValueOfRow(noun, row-auto+1), opts.collection, masked(), false, headers...)
							if opts.focus != nil {
								if f := opts.focus(valueKey); f != nil {
									el.Ref(f)
								}
							}
							in.Password(derive(masked).Get)
							settingWatch(sig, func(string) {
								edit()
								changed()
							})
							fill := style.Palette.Background
							if secret && r.Revealed {
								// The cell tint is composited the same way under the
								// ellipsis patch, so the cut leaves no seam.
								fill = style.Palette.Accent.Alpha(0.06).Over(t.Background)
							}
							el.Style(style.Dynamic(func() style.Attr {
								if secret && revealed.Get() {
									return style.Background(style.Palette.Accent.Alpha(0.06))
								}
								return style.Attr{}
							}))
							// A long value reads in full on hover, without the click
							// that would move the keyboard into it.
							value := uikit.TruncatedCell(in, observeField(&r.Value).Get, derive(masked).Get, t.Space(uikit.GridCellPadding), fill)
							cellBorder(t, cell, value, false, false)
							value.Style(style.Dynamic(func() style.Attr {
								if masked() {
									return style.TextColor(style.Palette.TextMuted)
								}
								return style.Attr{}
							}))
							// Scan the raw value even when masked; the hint then names
							// only code points, kinds and positions.
							a.unicodeMarker(fmt.Sprintf("%s-value-hint-%d", noun, row-auto+1), r.Value, masked())
							if opts.file {
								toggle := uikit.RowIconButton(locales.FilePartLabel(row-auto+1), locales.SendAsFile(), fileInputIcon)
								if r.File {
									toggle.Style(style.Background(style.Palette.Accent.Alpha(0.18)), style.TextColor(style.Palette.Accent))
								}
								toggle.OnClick(act(func() {
									r.File = !r.File
									edit()
								}))
							}
							if secret {
								reveal := uikit.RowIconButton(locales.RevealRow(noun, row-auto+1), locales.CredentialsAreMaskedByDefault(), eyeIcon).Style(style.Shrink(0))
								reveal.Label(derive(func() string {
									if revealed.Get() {
										return locales.HideRow(noun, row-auto+1)
									}
									return locales.RevealRow(noun, row-auto+1)
								}).Get)
								reveal.Style(style.Dynamic(func() style.Attr {
									if revealed.Get() {
										return style.TextColor(style.Palette.Accent)
									}
									return style.Attr{}
								}))
								reveal.OnClick(act(func() {
									r.Revealed = !r.Revealed
									revealed.Set(r.Revealed)
								}))
							}
							label := locales.RemoveRow(noun, row-auto+1)
							button := uikit.RowIconButton(label, label, closeIcon).Style(style.Shrink(0))
							// Keep the control mounted, named and in the Tab order even
							// while quiet. Any focus in the row reveals its action.
							button.Style(style.Dynamic(func() style.Attr {
								if hovered.Get() || line.FocusWithin() {
									return style.Attr{}
								}
								return style.Opacity(0)
							}))
							button.OnClick(act(func() {
								*rows = slices.Delete(*rows, row-auto, row-auto+1)
								edit()
							}))
						})
					},
				},
			}
			contentTypeColumn := -1
			if grid.contentType {
				contentTypeColumn = len(columns)
				columns = append(columns, uikit.KeyValueColumn{
					Title: locales.ContentType(), Grow: 1, MinWidth: contentTypeMin,
					Cell: func(row int, _ ui.Element, cell ui.Element) {
						if row < auto {
							return
						}
						r := &(*rows)[row-auto]
						ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							key := fieldsKey(opts, noun, "content-type", row-auto+1)
							sig, in, el := a.gridField(key, &r.ContentType, locales.Auto(), locales.ContentTypeOfRow(noun, row-auto+1), opts.collection, false, false)
							if opts.focus != nil {
								if f := opts.focus(key); f != nil {
									el.Ref(f)
								}
							}
							settingWatch(sig, func(string) {
								edit()
								changed()
							})
							field := uikit.TruncatedCell(in, observeField(&r.ContentType).Get, false, t.Space(uikit.GridCellPadding), style.Palette.Background)
							cellBorder(t, cell, field, false, false)
							a.unicodeMarker(fmt.Sprintf("%s-content-type-hint-%d", noun, row-auto+1), r.ContentType, false)
						})
					},
				})
			}
			descriptionColumn := -1
			if grid.description {
				descriptionColumn = len(columns)
				columns = append(columns, uikit.KeyValueColumn{
					Title: locales.Description(), Grow: 2, MinWidth: uikit.WidthNarrow,
					Cell: func(row int, _ ui.Element, cell ui.Element) {
						if row < auto {
							return
						}
						r := &(*rows)[row-auto]
						ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							key := fieldsKey(opts, noun, "description", row-auto+1)
							sig, in, el := a.gridField(key, &r.Description, locales.Description(), locales.DescriptionOfRow(noun, row-auto+1), opts.collection, false, false)
							if opts.focus != nil {
								if f := opts.focus(key); f != nil {
									el.Ref(f)
								}
							}
							settingWatch(sig, func(string) {
								edit()
								changed()
							})
							field := uikit.TruncatedCell(in, observeField(&r.Description).Get, false, t.Space(uikit.GridCellPadding), style.Palette.Background)
							cellBorder(t, cell, field, false, false)
							a.unicodeMarker(fmt.Sprintf("%s-description-hint-%d", noun, row-auto+1), r.Description, false)
						})
					},
				})
			}
			var emptyRowText map[int]string
			if descriptionColumn >= 0 || contentTypeColumn >= 0 {
				emptyRowText = map[int]string{}
				if contentTypeColumn >= 0 {
					emptyRowText[contentTypeColumn] = locales.Auto()
				}
				if descriptionColumn >= 0 {
					emptyRowText[descriptionColumn] = locales.Description()
				}
			}
			uikit.KeyValueTable(uikit.KeyValueTableOptions{
				Key:              "kv:" + cmp.Or(opts.key, noun),
				Caption:          opts.caption,
				CaptionEnd:       captionEnd,
				HeaderEnd:        headerEnd,
				Columns:          columns,
				Rows:             func() int { return auto + len(*rows) },
				KeyColumn:        1,
				ValueColumn:      2,
				KeyPlaceholder:   locales.Key(),
				ValuePlaceholder: locales.Value(),
				KeyLabel:         locales.KeyOfRow(noun, len(*rows)+1),
				ValueLabel:       locales.ValueOfRow(noun, len(*rows)+1),
				EmptyRowText:     emptyRowText,
				Measure:          opts.measure,
				OnAdd: func(key, value string, valueCell bool) {
					*rows = append(*rows, request.Field{Name: key, Value: value})
					edit()
					changed()
					if opts.focus != nil {
						part := "key"
						if valueCell {
							part = "value"
						}
						if el := opts.focus(fieldsKey(opts, noun, part, len(*rows))); el != nil {
							el.Focus()
						}
					}
				},
			})
		})
	})
	return false
}

// placeholderInput is a field with the variables' help and a placeholder, for
// the screens that are not the auth form.
func (a *app) placeholderInput(key string, value *string, placeholder, label, collection string, mono bool) ui.Element {
	in := uikit.InputControl(bindField(value)).Placeholder(placeholder)
	if mono {
		in.Style(style.Font(uikit.FontMono))
	}
	el := in.Label(label)
	a.attachVariables(in, key, value, label, collection, false, nil)
	return uikit.FieldFace(el)
}

// gridField builds a table cell's input with the variables' help, and returns
// its signal, the text input and the element the cell truncates and outlines.
func (a *app) gridField(key string, value *string, placeholder, label, collection string, mask, mono bool, headers ...headerCompletion) (*ui.Signal[string], *ui.TextInputElement, ui.Element) {
	sig := bindField(value)
	in := uikit.GridInput(sig).Placeholder(placeholder)
	if mono {
		in.Style(style.Font(uikit.FontMono))
	}
	var header *headerCompletion
	if len(headers) > 0 {
		header = &headers[0]
	}
	el := in.Label(label)
	a.attachVariables(in, key, value, label, collection, mask, header)
	return sig, in, el
}

// cellBorder lights the grid cell around a focused input, so the outline
// lands on the table's own lines instead of around an inset field. A revealed
// credential is the one cell that says so with a tint; at rest a cell is only
// its text.
func cellBorder(t *ui.Theme, cell, field ui.Element, masked, revealed bool) {
	if revealed {
		field.Style(style.Background(style.Palette.Accent.Alpha(0.06)))
	}
	// A border on the cell, not a stroke over it: the cell's own box is the
	// grid's line, row actions included. It follows the focus inside it.
	cell.Style(style.FocusWithin(style.BorderWidth(uikit.HairlineWidth), style.BorderColor(style.Palette.Accent)))
	if masked {
		field.Style(style.TextColor(style.Palette.TextMuted))
	}
}

// hasSecretHeader reports whether a table holds a value worth masking.
func hasSecretHeader(rows []request.Field) bool {
	return slices.ContainsFunc(rows, func(row request.Field) bool {
		return !row.Disabled && row.Value != "" && sensitiveHeader(row.Name)
	})
}

// toggleHeaderMode swaps the table and the Key: Value block, keeping the rows
// the block cannot carry.
func toggleHeaderMode(d *requestDocument) {
	if d.headerBulk {
		d.headerBeforeBulk = nil
	} else {
		d.headerBeforeBulk = slices.Clone(d.headerRows)
		d.composeHeaders = headerRowsText(d.headerRows)
		d.headerFor = d.composeHeaders
	}
	d.headerBulk = !d.headerBulk
}

// headerRowsText is the Key: Value block saved, sent and copied: the enabled
// rows in their order, duplicates included.
func headerRowsText(rows []request.Field) string {
	var b strings.Builder
	for _, row := range rows {
		if row.Disabled || row.Name == "" {
			continue
		}
		b.WriteString(row.Name + ": " + row.Value + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// headerRowsKept drops the blank row a new table starts with, so an empty
// table never makes a document look edited.
func headerRowsKept(rows []request.Field) []request.Field {
	kept := slices.DeleteFunc(slices.Clone(rows), func(row request.Field) bool {
		return row.Name == "" && row.Value == "" && !row.Disabled
	})
	if len(kept) == 0 {
		return nil // the table's blank row is not an edit of a request without headers
	}
	return kept
}

// parseHeaderRows reads that block back into rows, keeping order and repeats.
func parseHeaderRows(text string) []request.Field {
	var rows []request.Field
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) == "" {
			continue
		}
		rows = append(rows, request.Field{Name: strings.TrimSpace(key), Value: strings.TrimSpace(value)})
	}
	return rows
}

// generatedHeaders is the Headers tab's list of headers the sender adds for
// the draft. Prepare feeds request.GeneratedHeaders the encoded send, so this
// reads the same wire rules from the document on screen. A WebSocket or a
// protocol document sends through its own client and has none.
func (a *app) generatedHeaders(d *requestDocument) []request.GeneratedHeader {
	if d == nil || d.headerBulk || d.protocol != "" || a.isWebSocket(d) {
		return nil
	}
	vars := a.inheritance(d.composeCollection).Values(a.activeVars())
	rawURL := request.ExpandVars(request.FillPath(d.composeURL, pathRowsFor(d.composeURL, d.pathRows)), vars)
	headers := request.ParseHeaderBlock(request.ExpandVars(d.composeHeaders, vars))
	return request.GeneratedHeaders(request.ExpandVars(d.composeMethod, vars), rawURL, headers, d.bodyMode, d.draftBodySize())
}

// draftBodySize says whether the draft will send a body. The Headers tab
// shows Content-Length as calculated at send, so it needs the presence, not
// the bytes; a negative size is a body the send will measure itself.
func (d *requestDocument) draftBodySize() int {
	switch d.bodyMode {
	case "None":
		return 0
	case "Raw":
		if d.composeBody == "" {
			return 0
		}
	case "GraphQL":
		if strings.TrimSpace(d.graphql.Query) == "" {
			return 0
		}
	case "Binary":
		if strings.TrimSpace(d.bodyFile) == "" {
			return 0
		}
	case "URL encoded":
		if !slices.ContainsFunc(d.formFields, func(field request.Field) bool {
			return !field.Disabled && (field.Name != "" || field.Value != "")
		}) {
			return 0
		}
	case "Multipart":
		// The closing boundary is part of every multipart body.
	default:
		return 0
	}
	return -1
}

// overrideGeneratedHeader adds a generated header to the user's rows, so it
// becomes editable and the generated copy disappears.
func (a *app) overrideGeneratedHeader(d *requestDocument, name string) {
	d.headerRows = append([]request.Field{{Name: name}}, d.headerRows...)
	d.composeHeaders = headerRowsText(d.headerRows)
	d.headerFor = d.composeHeaders
}

// autoHeaderHelp explains where a generated header comes from.
func autoHeaderHelp(source request.GeneratedHeaderSource) string {
	switch source {
	case request.GeneratedHost:
		return locales.AutoHeaderHostHelp()
	case request.GeneratedUserAgent:
		return locales.AutoHeaderUserAgentHelp()
	case request.GeneratedAcceptEncoding:
		return locales.AutoHeaderAcceptEncodingHelp()
	case request.GeneratedContentType:
		return locales.AutoHeaderContentTypeHelp()
	case request.GeneratedContentLength:
		return locales.AutoHeaderContentLengthHelp()
	case request.GeneratedConnection:
		return locales.AutoHeaderConnectionHelp()
	}
	return ""
}

// autoHeadersChip opens or closes the generated rows. It is 22 high with six
// points of side padding, meta type and a 12-point eye.
func (a *app) autoHeadersChip(expanded bool, count func() int) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	label, icon := func() string { return locales.HiddenHeaders(count()) }, lucide.EyeOff()
	if expanded {
		label, icon = func() string { return locales.HideAutoGeneratedHeaders() }, lucide.Eye()
	}
	// Bare: the chip's spec is a 6-point inset at 22 high, which ChipButton's 8-point inset cannot make.
	b := uikit.Tip(ui.ButtonBase().Label(label), locales.AutoGeneratedHeaders())
	// The chip's inset hangs into the pane's padding, so its eye lines up
	// with the table's edge below it rather than six points inside it.
	b.Style(style.Height(uikit.HeightControlSmall), style.Padding(0, t.Space(uikit.SpaceS)), style.MarginStart(-t.Space(uikit.SpaceS)), style.Gap(t.Space(uikit.SpaceXS)),
		style.Radius(uikit.RadiusControl), style.Align(style.Center), style.FontSize(uikit.Scaled(uikit.TextMeta)), style.TextColor(style.Palette.TextMuted),
		style.Hover(style.Background(uikit.P.MutedHover), style.TextColor(style.Palette.Text)))
	b.Children(func() {
		ui.Icon(icon).Style(style.Width(12), style.Height(12))
		ui.Text(label).Style(style.FontSize(uikit.Scaled(uikit.TextMeta)))
	})
	b.OnClick(act(func() { a.showAutoHeaders = !a.showAutoHeaders }))
	return b
}

// generatedHeaderKey draws a generated row's name and its info button. The
// row has no switch; its context menu turns it into an editable header.
func (a *app) generatedHeaderKey(t *ui.Theme, opts fieldsOptions, row int) {
	header := opts.generated[row]
	// The same face and inset as an editable cell, so a generated name
	// lines up with the user's names below it.
	line := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, t.Space(uikit.GridCellPadding), 0, t.Space(uikit.GridCellPadding)), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		key := uikit.Body(header.Name).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1))
		headerContext{request: true}.tip(key, header.Name, header.Value)
		info := ui.Icon(lucide.Info()).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.TextColor(style.Palette.TextMuted)).
			Label(autoHeaderHelp(header.Source))
		uikit.Tip(info, autoHeaderHelp(header.Source))
	})
	generatedHeaderMenu(opts, line, header.Name)
}

// generatedHeaderValue draws a generated row's value read-only. A value the
// send calculates says so instead of pretending to know it.
func (a *app) generatedHeaderValue(t *ui.Theme, opts fieldsOptions, row int) {
	header := opts.generated[row]
	value := header.Value
	if header.Source == request.GeneratedContentLength {
		value = locales.CalculatedWhenRequestIsSent()
	}
	line := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(0, t.Space(uikit.GridCellPadding), 0, t.Space(uikit.GridCellPadding)), style.Align(style.Center)).Children(func() {
		text := uikit.Body(value).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		if value != "" {
			uikit.Tip(text, value)
		}
	})
	generatedHeaderMenu(opts, line, header.Name)
}

// generatedHeaderMenu offers Override from anywhere on a generated row.
func generatedHeaderMenu(opts fieldsOptions, element ui.Element, name string) {
	if opts.override == nil {
		return
	}
	uikit.ContextMenu(element, func(m *ui.Menu) {
		m.Item(locales.Override()).OnClick(act(func() { opts.override(name) }))
	})
}

// headerEditor edits headers as rows, so order, duplicates, empty values and
// disabled rows all survive. Bulk edit shows the Key: Value block for pasting.
func (a *app) headerEditor(d *requestDocument, t *ui.Theme) {
	// The rows follow a block changed elsewhere: an import, a script or the
	// bulk editor. The table's own edits write the block and mark it read.
	revision := ui.NewSignal(0)
	if d.headerFor != d.composeHeaders {
		rows := restoreFieldRows(parseHeaderRows(d.composeHeaders), d.headerBeforeBulk)
		d.headerRows = append(d.headerRows[:0], rows...)
		d.headerFor = d.composeHeaders
	}
	first := true
	ui.Watch(observeField(&d.composeHeaders).Get, func(v, _ string) {
		if first {
			first = false
			return
		}
		if d.headerFor == v {
			return
		}
		// Reuse the row slice so a live document's fields keep their
		// addresses, and with them the variable handles keyed by them.
		rows := restoreFieldRows(parseHeaderRows(v), d.headerBeforeBulk)
		d.headerRows = append(d.headerRows[:0], rows...)
		d.headerFor = v
		revision.Set(revision.Peek() + 1)
		changed()
	})
	ui.DynamicOn(observeField(&d.headerBulk).Get, func(bulk bool) {
		if bulk {
			ui.Row().Style(style.Height(uikit.HeightControl), style.Align(style.Center)).Children(func() {
				uikit.Small(locales.Headers()).Style(style.TextColor(style.Palette.Text))
				ui.Spacer()
				uikit.LinkButton(locales.KeyValueEdit()).OnClick(act(func() { a.toggleHeaderBulk(d) }))
			})
			// The editor keeps the block verbatim; the marker reads the raw text
			// rather than its soft-wrapped display.
			a.unicodeMarker("bulk-headers", d.composeHeaders, false)
			// The block reads in the same editor as the body: line numbers,
			// find and undo, one Key: Value per line.
			if d.bulkEditor == nil {
				d.bulkEditor = &editor.State{Buffer: editor.NewBuffer(d.composeHeaders), NoScrollPastEnd: true, SoftWrap: true, Label: locales.RequestHeaders()}
				d.bulkFor = d.composeHeaders
			}
			followEditor(&d.composeHeaders, &d.bulkEditor, &d.bulkFor, nil)
			a.installUnicodeHover(d.bulkEditor)
			a.wireVariableEditor(d.bulkEditor, d.composeCollection)
			a.appendUnicodeDiagnostics(d.bulkEditor, d.composeHeaders)
			requestCodeEditor(d.bulkEditor, d.unicodeHandle("header-bulk"))
			a.bindQuickFixShortcut(d.unicodeHandle("header-bulk"))
			a.trackEditorQuickFix(d, problemFieldHeaderRaw, d.bulkEditor)
			a.quickFixHandleMenu(d.unicodeHandle("header-bulk"), d.bulkEditor)
			return
		}
		write := func() {
			d.composeHeaders = headerRowsText(d.headerRows)
			d.headerFor = d.composeHeaders
		}
		// The generated rows come and go with the request's headers and
		// body, so the table is made again when they do, but only while
		// they are shown: collapsed, typing a header that replaces one only
		// moves the chip's count, and remaking the table would take the
		// cell being typed in away.
		ui.DynamicOn(derive(func() string {
			generated := a.generatedHeaders(d)
			key := strconv.Itoa(revision.Get()) + ":" + strconv.FormatBool(a.showAutoHeaders) + ":" + strconv.FormatBool(len(generated) > 0)
			if a.showAutoHeaders {
				key += ":" + fmt.Sprint(generated)
			}
			return key
		}).Get,

			func(string) {
				generated := a.generatedHeaders(d)
				bulkEdit := func() {
					uikit.LinkButton(locales.BulkEdit()).OnClick(act(func() { a.toggleHeaderBulk(d) }))
				}
				options := fieldsOptions{secret: true, description: true, collection: d.composeCollection, header: true,
					measure: &d.fieldTablePane, seen: &d.fieldTableWidth, key: "header", focus: d.unicodeHandle, filters: a.capturedHeaders(), onChange: write}
				if len(generated) == 0 {
					options.headerEnd = bulkEdit
					a.requestFieldsEditor(&d.headerRows, options, locales.NounHeader())
					return
				}
				options.override = func(name string) { a.overrideGeneratedHeader(d, name) }
				ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					ui.Row().Style(style.Height(uikit.HeightControlSmall), style.Align(style.Center)).Children(func() {
						a.autoHeadersChip(a.showAutoHeaders, derive(func() int { return len(a.generatedHeaders(d)) }).Get)
						ui.Spacer()
						bulkEdit()
					})
					if a.showAutoHeaders {
						options.generated = generated
					}
					a.requestFieldsEditor(&d.headerRows, options, locales.NounHeader())
				})
			})
	})
}

// toggleHeaderBulk opens the block, asking first when it would put a
// credential on the screen.
func (a *app) toggleHeaderBulk(d *requestDocument) {
	if d.headerBulk || !hasSecretHeader(d.headerRows) {
		toggleHeaderMode(d)
		return
	}
	d.headerWarn = true
}

// authTypes are the auth a request or folder sets itself, in the order
// Postman's type menu lists them.
var authTypes = []string{"API key", "Basic", "Bearer", request.AuthDigest, request.AuthHawk, request.AuthJWT,
	request.AuthOAuth1, request.AuthOAuth2, request.AuthEdgeGrid, request.AuthASAP, request.AuthAWS, request.AuthNTLM, "None"}

// authTypeIcon is a type's glyph in the picker, after Postman's menu:
// each type led by a small outline mark of its own.
func authTypeIcon(typeName string) *ui.SVG {
	switch typeName {
	case "API key":
		return lucide.KeyRound()
	case "Basic":
		return lucide.IdCard()
	case "Bearer":
		return lucide.KeySquare()
	case request.AuthDigest:
		return lucide.Lock()
	case request.AuthHawk:
		return lucide.Bird()
	case request.AuthJWT:
		return lucide.Zap()
	case request.AuthOAuth1:
		return lucide.UserRound()
	case request.AuthOAuth2:
		return lucide.UsersRound()
	case request.AuthEdgeGrid:
		return lucide.Globe()
	case request.AuthASAP:
		return lucide.ShieldCheck()
	case request.AuthAWS:
		return lucide.Cloud()
	case request.AuthNTLM:
		return lucide.VenetianMask()
	case "None":
		return lucide.Ban()
	}
	return nil
}

// authTypeSelect is the type picker both auth editors share: Postman's
// shape, an Inherited group naming the resolved type over every type
// with its icon, the trigger carrying the chosen type's icon and name.
func (a *app) authTypeSelect(auth *request.Auth, collection string, types []string) ui.Element {
	// The Inherited option names and pictures the type it resolves to,
	// whatever the auth currently is.
	resolvedType := func() string {
		resolved, _ := a.inheritance(collection).InheritAuth(request.Auth{Type: request.AuthInherit})
		return resolved.Type
	}
	label := func(v string) string {
		if v == request.AuthInherit {
			return optionLabel(resolvedType())
		}
		return optionLabel(v)
	}
	icon := func(v string) *ui.SVG {
		if v == request.AuthInherit {
			return authTypeIcon(resolvedType())
		}
		return authTypeIcon(v)
	}
	header, first := "", ""
	if len(types) > 0 && types[0] == request.AuthInherit {
		header, first = locales.Inherited(), request.AuthInherit
	}
	return uikit.SelectTyped(bindField(&auth.Type), types, header, first, label, icon).Label(locales.AuthorizationType())
}

// authHelpText is the sentence under the type picker naming what the
// type does when the request sends, as Postman's auth column carries.
func authHelpText(typeName string) string {
	switch typeName {
	case "API key":
		return locales.AuthHelpApiKey()
	case "Basic":
		return locales.AuthHelpBasic()
	case "Bearer":
		return locales.AuthHelpBearer()
	case request.AuthDigest:
		return locales.AuthHelpDigest()
	case request.AuthHawk:
		return locales.AuthHelpHawk()
	case request.AuthJWT:
		return locales.AuthHelpJwt()
	case request.AuthOAuth1:
		return locales.AuthHelpOAuth1()
	case request.AuthOAuth2:
		return locales.AuthHelpOAuth2()
	case request.AuthEdgeGrid:
		return locales.AuthHelpEdgeGrid()
	case request.AuthASAP:
		return locales.AuthHelpAsap()
	case request.AuthAWS:
		return locales.AuthHelpAws()
	case request.AuthNTLM:
		return locales.AuthHelpNtlm()
	case "None":
		return locales.AuthHelpNone()
	}
	return ""
}

// resolvedAuthType is the type the auth sends as: its own, or the
// nearest parent's when it inherits.
func (a *app) resolvedAuthType(auth request.Auth, collection string) string {
	resolved, _ := a.inheritance(collection).InheritAuth(auth)
	return resolved.Type
}

// authEditor edits the request's own authorization, or shows the one it
// inherits from its collection or folder read-only.
func (a *app) authEditor(d *requestDocument, t *ui.Theme) {
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
		columns := func() ui.Element {
			if a.editorPaneWidthAt(a.editorReqPane, draftPercent) < 460 {
				return ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceL)))
			}
			return ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Start))
		}()
		columns.Children(func() {
			ui.Column().Style(style.Width(uikit.WidthFieldWide), style.NoShrink(true), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					uikit.Label(locales.AuthType())
					ui.Spacer()
					ui.Show(observeValue(func() bool { return d.auth.Type != request.AuthInherit }).Get, func() {
						back := uikit.LinkButton(locales.UseParentAuth())
						back.OnClick(act(func() { d.auth.Type = request.AuthInherit }))
					}, func() {
						uikit.Badge(locales.Inherited(), t.TextMuted)
					})
				})
				ui.DynamicOn(derive(func() string { return a.resolvedAuthType(request.Auth{Type: request.AuthInherit}, d.composeCollection) }).Get, func(string) {
					a.authTypeSelect(&d.auth, d.composeCollection, append([]string{request.AuthInherit}, authTypes...)).Style(style.Width(style.Fill))
				})
				ui.DynamicOn(derive(func() string { return a.resolvedAuthType(d.auth, d.composeCollection) }).Get, func(typeName string) {
					if text := authHelpText(typeName); text != "" {
						uikit.Hint(text)
					}
				})
				ui.Show(observeValue(func() bool { return d.auth.Type != request.AuthInherit && d.auth.Type != "None" }).Get, func() {
					uikit.Hint(locales.PreferVariablesOrVaultName())
				})
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				// A parent edit can change the read-only fields without changing
				// the type. Track the library revision, never credential values.
				ui.DynamicOn(derive(func() string {
					parent, from := a.inheritance(d.composeCollection).InheritAuth(request.Auth{Type: request.AuthInherit})
					return d.auth.Type + ":" + optionLabel(parent.Type) + ":" + from + ":" + strconv.Itoa(a.requestGen)
				}).Get,

					func(key string) {
						parent, from := a.inheritance(d.composeCollection).InheritAuth(request.Auth{Type: request.AuthInherit})
						if d.auth.Type == request.AuthInherit {
							text := locales.NoAuthSet()
							if from != "" {
								text = locales.UsesAuthFrom(optionLabel(parent.Type), from)
							}
							ui.Column().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Start)).Children(func() {
								uikit.Hint(text)
								if path := cmp.Or(from, d.composeCollection); path != "" {
									uikit.LinkButton(settingsLabel(path)).OnClick(act(func() { a.openFolder(path) }))
								}
							})
							ui.Column().Disabled(true).Children(func() {
								ui.Form(func() { a.authFieldRows(&parent, d.composeCollection, &d.asapExpiryText, d.unicodeHandle) })
							})
						} else {
							if from != "" && parent.Type != "None" {
								uikit.Hint(locales.AuthOverrideSource(optionLabel(parent.Type), from))
							}
							ui.Form(func() { a.authFieldRows(&d.auth, d.composeCollection, &d.asapExpiryText, d.unicodeHandle) })
						}
					})
			})
		})
		ui.Show(observeValue(func() bool { return d.auth.Type == request.AuthOAuth2 }), func() {
			a.savedOAuthTokens()
		})
	})
}

// authFields edits one Auth in a Form: its type, then the fields that type
// uses. The request tab puts the type beside the fields instead.
func (a *app) authFields(auth *request.Auth, types []string, collection string, asapExpiryText *string, focus ...func(string) *ui.Element) {
	t := ui.Untrack(ui.Current().Theme)
	if auth.Type != request.AuthInherit {
		uikit.Meta(locales.PreferVariablesOrVaultName())
	}
	ui.Form(func() {
		ui.Field(locales.TypeText(), func() {
			parent, _, _ := strings.CutLast(collection, "/")
			a.authTypeSelect(auth, parent, types).Style(style.Width(uikit.WidthWide))
		})
		a.authFieldRows(auth, collection, asapExpiryText, focus...)
	}).Style(style.Gap(t.Space(uikit.SpaceL)))
}

// authInput, authPassword and authArea are the auth form's fields with the
// variables' help and, for the password and private key fields, a masked
// hover. They pin placeholder text where the field has one.
func (a *app) authInput(value *string, placeholder, label, collection string) ui.Element {
	in := uikit.InputControl(bindField(value)).Placeholder(placeholder)
	el := in.Label(label)
	a.attachVariables(in, "auth-"+label, value, label, collection, false, nil)
	return uikit.FieldFace(el)
}

func (a *app) authPassword(value *string, placeholder, label, collection string) ui.Element {
	in := uikit.InputControl(bindField(value)).Placeholder(placeholder).Password(true)
	el := in.Label(label)
	a.attachVariables(in, "auth-"+label, value, label, collection, true, nil)
	return uikit.FieldFace(el)
}

func (a *app) authArea(value *string, placeholder, label, collection string) ui.Element {
	in := uikit.TextArea(bindField(value), label).Placeholder(placeholder)
	a.attachVariablesArea(in, value, label, collection, false)
	return in.Element
}

func (a *app) authSensitiveArea(value *string, placeholder, label, collection string) ui.Element {
	in := uikit.TextArea(bindField(value), label).Placeholder(placeholder)
	a.attachVariablesArea(in, value, label, collection, true)
	return in.Element
}

// authFieldRows draws the fields the chosen type uses, inside a Form so their
// labels line up with the control beside them.
func (a *app) authFieldRows(auth *request.Auth, collection string, asapExpiryText *string, focus ...func(string) *ui.Element) {
	bind := func(element ui.Element, label string) ui.Element {
		if len(focus) > 0 && focus[0] != nil {
			if el := focus[0]("auth-" + label); el != nil {
				element.Ref(el)
			}
		}
		return element
	}
	input := func(value *string, placeholder, label string) ui.Element {
		return bind(a.authInput(value, placeholder, label, collection), label).Style(style.Width(style.Fill))
	}
	area := func(value *string, placeholder, label string) ui.Element {
		return bind(a.authArea(value, placeholder, label, collection), label).Style(style.Width(style.Fill))
	}
	password := func(value *string, placeholder, label string) ui.Element {
		return bind(a.authPassword(value, placeholder, label, collection), label).Style(style.Width(style.Fill))
	}
	sensitiveArea := func(value *string, placeholder, label string) ui.Element {
		return bind(a.authSensitiveArea(value, placeholder, label, collection), label).Style(style.Width(style.Fill))
	}
	// The fields a type uses depend on the type and, in a few, on what was
	// chosen inside them; each such change makes the form anew. The text in
	// the fields is bound, so typing in one keeps it.
	ui.DynamicOn(derive(func() string {
		key := auth.Type
		switch auth.Type {
		case request.AuthOAuth1:
			key += ":" + auth.OAuth1.SignatureMethod
		case request.AuthJWT:
			key += ":" + auth.JWT.Algorithm + ":" + auth.JWT.AddTo
		case request.AuthHawk:
			key += ":" + auth.Hawk.Algorithm + ":" + strconv.FormatBool(auth.Hawk.User != "")
		}
		return key
	}).Get,

		func(kind string) {
			switch auth.Type {
			case "Bearer":
				ui.Field(locales.BearerToken(), func() {
					password(&auth.Token, locales.Token(), "Bearer token")
				})
			case "Basic":
				ui.Field(locales.Username(), func() { input(&auth.Username, "", "Username") })
				ui.Field(locales.Password(), func() { password(&auth.Password, "", "Password") })
			case "API key":
				ui.Field(locales.ApiKeyName(), func() { input(&auth.Key, "", "API key name") })
				ui.Field(locales.ApiKeyValue(), func() { password(&auth.Value, "", "API key value") })
				ui.Field(locales.Location(), func() {
					location := bindField(&auth.Location)
					settingWatch(location, func(v string) {
						auth.Location = v
						changed()
					})
					uikit.SelectLabels(location, []string{"Header", "Query"}, optionLabel).Label(locales.ApiKeyLocation()).Style(style.Width(style.Fill))
				})
			case request.AuthOAuth2:
				a.oauthFields(auth, collection)
			case request.AuthOAuth1:
				o := &auth.OAuth1
				if o.SignatureMethod == "" {
					o.SignatureMethod = request.OAuth1Methods[0]
				}
				ui.Field(locales.ConsumerKey(), func() { input(&o.ConsumerKey, "", "Consumer key") })
				ui.Field(locales.ConsumerSecret(), func() {
					password(&o.ConsumerSecret, "{{vault:oauth1_secret}}", "Consumer secret")
				})
				ui.Field(locales.Token2(), func() { input(&o.Token, locales.OptionalForTwoLeggedAuth(), "Token") })
				ui.Field(locales.TokenSecret(), func() { password(&o.TokenSecret, "", "Token secret") })
				ui.Field(locales.SignatureMethod(), func() {
					sig := bindField(&o.SignatureMethod)
					settingWatch(sig, func(v string) {
						o.SignatureMethod = v
						changed()
					})
					uikit.Select(sig, request.OAuth1Methods).Style(style.Width(180))
				})
				if strings.HasPrefix(o.SignatureMethod, "RSA-") {
					ui.Field(locales.PrivateKey(), func() {
						sensitiveArea(&o.PrivateKey, "-----BEGIN PRIVATE KEY----- … or {{vault:oauth1_key}}", "Private key").Style(style.Height(72), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
					})
				}
				ui.Field(locales.AddAuthorizationTo(), func() {
					addTo := ui.NewSignal(oAuth1AddToLabel(o.AddTo))
					settingWatch(addTo, func(v string) {
						o.AddTo = oAuth1AddToValue(v)
						changed()
					})
					uikit.SelectLabels(addTo, []string{"Header", "Query", "Body", "Automatic"}, optionLabel).Style(style.Width(180))
				}).Description(locales.AutomaticUsesAFormBody())
				ui.Field(locales.BodyHash(), func() {
					uikit.Checkbox(bindField(&o.IncludeBodyHash), locales.HashNonFormBody())
				}).Description(locales.AddsOauthBodyHashForm())
				ui.Field(locales.EmptyParameters(), func() {
					uikit.Checkbox(bindField(&o.AddEmptyParamsToSign), locales.IncludeInSignature())
				})
				ui.Field(locales.Timestamp(), func() {
					input(&o.Timestamp, locales.Now(), "Timestamp").Style(style.Width(uikit.WidthFieldWide))
				})
				ui.Field(locales.Nonce(), func() {
					input(&o.Nonce, locales.Random(), "Nonce").Style(style.Width(uikit.WidthFieldWide))
				})
				ui.Field(locales.Version(), func() {
					input(&o.Version, "1.0", "Version").Style(style.Width(uikit.WidthNarrow))
				})
				ui.Field(locales.Realm(), func() { input(&o.Realm, locales.Optional(), "Realm") })
				ui.Field(locales.CallbackUrl(), func() { input(&o.Callback, locales.OptionalOauthCallback(), "Callback URL") })
				ui.Field(locales.Verifier(), func() { input(&o.Verifier, locales.OptionalOauthVerifier(), "Verifier") })
			case request.AuthDigest:
				ui.Field(locales.Username(), func() { input(&auth.Username, "", "Username") })
				ui.Field(locales.Password(), func() { password(&auth.Password, "", "Password") }).
					Description(locales.TheFirstSendGetsThe())
			case request.AuthNTLM:
				n := &auth.NTLM
				ui.Field(locales.Username(), func() { input(&n.Username, "", "Username") }).
					Description(locales.NtlmUsernameHint())
				ui.Field(locales.Password(), func() {
					password(&n.Password, "{{vault:ntlm_password}}", "Password")
				})
				ui.Field(locales.Domain(), func() { input(&n.Domain, locales.Optional(), "Domain") })
				ui.Field(locales.Workstation(), func() { input(&n.Workstation, locales.OptionalWorkstationExample(), "Workstation") })
				ui.Field(locales.Retry(), func() {
					uikit.Checkbox(bindField(&n.DisableRetry), locales.DisableRetryingTheRequest())
				}).Description(locales.NtlmDisableRetryHint())
			case request.AuthAWS:
				aws := &auth.AWS
				ui.Field(locales.AccessKey(), func() { input(&aws.AccessKey, "", "Access key") })
				ui.Field(locales.SecretKey(), func() {
					password(&aws.SecretKey, "{{vault:aws_secret}}", "Secret key")
				})
				ui.Field(locales.Region(), func() {
					input(&aws.Region, "us-east-1", "Region").Style(style.Width(260))
				})
				ui.Field(locales.Service(), func() {
					input(&aws.Service, "e.g. execute-api or s3", "Service").Style(style.Width(260))
				})
				ui.Field(locales.SessionToken(), func() {
					password(&aws.SessionToken, locales.Optional(), "Session token")
				})
			case request.AuthJWT:
				jwt := &auth.JWT
				if jwt.Algorithm == "" {
					jwt.Algorithm = request.JWTAlgorithms[0]
				}
				ui.Field(locales.Algorithm(), func() {
					algorithm := bindField(&jwt.Algorithm)
					settingWatch(algorithm, func(v string) {
						jwt.Algorithm = v
						changed()
					})
					uikit.Select(algorithm, request.JWTAlgorithms).Style(style.Width(uikit.WidthField))
				})
				if strings.HasPrefix(jwt.Algorithm, "HS") {
					ui.Field(locales.Secret(), func() {
						password(&jwt.Secret, "{{vault:jwt_secret}}", "Secret")
					})
					ui.Field("", func() { uikit.Checkbox(bindField(&jwt.SecretBase64), locales.SecretIsBase64()) })
				} else {
					ui.Field(locales.PrivateKey(), func() {
						sensitiveArea(&jwt.PrivateKey, "-----BEGIN PRIVATE KEY----- … or {{vault:jwt_key}}", "Private key").Style(style.Height(72), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
					})
				}
				ui.Field(locales.Payload(), func() {
					area(&jwt.Payload, "{\"sub\": \"{{user_id}}\"}", "Payload").Style(style.Height(72), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
				})
				ui.Field(locales.ExtraHeader(), func() {
					input(&jwt.Header, locales.OptionalEGKidKey(), "Extra header").Style(style.Font(uikit.FontMono))
				})
				ui.Field(locales.AddTokenTo(), func() {
					addTo := ui.NewSignal(jwtAddToLabel(jwt.AddTo))
					settingWatch(addTo, func(v string) {
						jwt.AddTo = jwtAddToValue(v)
						changed()
					})
					uikit.SelectLabels(addTo, []string{"Header", "Query"}, optionLabel).Style(style.Width(uikit.WidthField))
				})
				if jwt.AddTo == "Query" {
					ui.Field(locales.QueryParameter(), func() {
						input(&jwt.QueryParam, "token", "Query parameter").Style(style.Width(uikit.WidthFieldWide))
					})
				} else {
					ui.Field(locales.HeaderPrefix(), func() {
						input(&jwt.Prefix, locales.Bearer(), "Header prefix").Style(style.Width(150))
					})
				}
			case request.AuthHawk:
				h := &auth.Hawk
				if h.Algorithm == "" {
					h.Algorithm = request.HawkAlgorithms[0]
				}
				ui.Field(locales.AuthId(), func() { input(&h.AuthID, "", "Auth ID") })
				ui.Field(locales.AuthKey(), func() {
					password(&h.AuthKey, "{{vault:hawk_key}}", "Auth key")
				})
				ui.Field(locales.Algorithm(), func() {
					algorithm := bindField(&h.Algorithm)
					settingWatch(algorithm, func(v string) {
						h.Algorithm = v
						changed()
					})
					uikit.Select(algorithm, request.HawkAlgorithms).Style(style.Width(uikit.WidthField))
				})
				ui.Field(locales.PayloadHash(), func() {
					uikit.Checkbox(bindField(&h.IncludePayloadHash), locales.IncludePayloadHash())
				}).Description(locales.CoversContentTypeAndThe())
				ui.Field(locales.Timestamp(), func() {
					input(&h.Timestamp, locales.Now(), "Timestamp").Style(style.Width(uikit.WidthFieldWide))
				})
				ui.Field(locales.Nonce(), func() {
					input(&h.Nonce, locales.Random(), "Nonce").Style(style.Width(uikit.WidthFieldWide))
				})
				ui.Field(locales.Ext(), func() { input(&h.ExtraData, locales.ApplicationSpecificDataOptional(), "ext") })
				ui.Field(locales.App(), func() { input(&h.App, locales.OzApplicationIdOptional(), "App") })
				ui.Field(locales.Delegation(), func() { input(&h.Delegation, locales.OzDelegatedByIdOptional(), "Delegation") })
				if h.User != "" {
					ui.Field(locales.User(), func() { input(&h.User, "", "User") }).
						Description(locales.KeptForPostmanTheRequest())
				}
			case request.AuthASAP:
				s := &auth.ASAP
				if s.Algorithm == "" {
					s.Algorithm = request.ASAPAlgorithms[0]
				}
				ui.Field(locales.Algorithm(), func() {
					algorithm := bindField(&s.Algorithm)
					settingWatch(algorithm, func(v string) {
						s.Algorithm = v
						changed()
					})
					uikit.Select(algorithm, request.ASAPAlgorithms).Style(style.Width(uikit.WidthField))
				})
				ui.Field(locales.Issuer(), func() { input(&s.Issuer, "", "Issuer") })
				ui.Field(locales.Audience(), func() { input(&s.Audience, "", "Audience") })
				ui.Field(locales.KeyId(), func() { input(&s.KeyID, "", "Key ID") })
				ui.Field(locales.PrivateKey(), func() {
					sensitiveArea(&s.PrivateKey, "-----BEGIN PRIVATE KEY----- … or {{vault:asap_key}}", "Private key").Style(style.Height(72), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
				})
				ui.Field(locales.Subject(), func() {
					input(&s.Subject, locales.OptionalDefaultsToTheIssuer(), "Subject")
				})
				ui.Field(locales.AdditionalClaims(), func() {
					area(&s.Claims, `{"custom": "{{value}}"}`, "Additional claims").Style(style.Height(72), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
				})
				ui.Field(locales.Expiry(), func() {
					expiry := ui.NewSignal(float64(cmp.Or(s.Expiry, 3600)))
					numberText(asapExpiryText, expiry.Peek())
					text := bindField(asapExpiryText)
					uikit.NumberField(text, expiry, 1, 86400, 1, "s", locales.Expiry(), "", func() {
						s.Expiry = int(expiry.Peek())
						changed()
					})
					uikit.Meta(locales.AsapExpiryHint())
				})
			case request.AuthEdgeGrid:
				e := &auth.EdgeGrid
				ui.Field(locales.AccessToken(), func() { input(&e.AccessToken, "", "Access token") })
				ui.Field(locales.ClientToken(), func() { input(&e.ClientToken, "", "Client token") })
				ui.Field(locales.ClientSecret(), func() {
					password(&e.ClientSecret, "{{vault:edgegrid_secret}}", "Client secret")
				})
				ui.Field(locales.BaseUrl(), func() {
					input(&e.BaseURL, locales.RequestHostByDefault(), "Base URL")
				}).Description(locales.TheHostTheSignatureCovers())
				ui.Field(locales.Timestamp(), func() {
					input(&e.Timestamp, locales.Now(), "Timestamp").Style(style.Width(uikit.WidthWide))
				})
				ui.Field(locales.Nonce(), func() {
					input(&e.Nonce, locales.RandomUuid(), "Nonce").Style(style.Width(uikit.WidthWide))
				})
				ui.Field(locales.HeadersToSign(), func() {
					input(&e.HeadersToSign, locales.CommaSeparatedEGX(), "Headers to sign")
				}).Description(locales.NamesAreSignedInThis())
			}
		})
}

// oAuth1AddToLabel and its value translate the stored place to the select's
// words, and back.
func oAuth1AddToLabel(value string) string {
	switch value {
	case "":
		return "Header"
	case "Auto":
		return "Automatic"
	case "Body", "Query":
		return value
	}
	return "Header"
}

func oAuth1AddToValue(label string) string {
	switch label {
	case "Header":
		return ""
	case "Automatic":
		return "Auto"
	}
	return label
}

// jwtAddToLabel and jwtAddToValue are the same for a JWT's place.
func jwtAddToLabel(value string) string {
	if value == "Query" {
		return "Query"
	}
	return "Header"
}

func jwtAddToValue(label string) string {
	if label == "Query" {
		return "Query"
	}
	return ""
}

// bodyEditorKey changes when the Body tab shows a different editor: another
// mode, another GraphQL tab, or a subscription that adds the transport row.
func (a *app) bodyEditorKey(d *requestDocument) string {
	if a.isWebSocket(d) {
		return "ws"
	}
	subscription := false
	if d.bodyMode == "GraphQL" {
		ops, _ := d.graphqlOperations()
		for _, op := range ops {
			subscription = subscription || op.Type == "subscription"
		}
	}
	return fmt.Sprintf("%s:%d:%d:%s:%t", d.bodyMode, d.bodyRead, d.graphqlTab, d.graphql.Transport, subscription)
}

func (a *app) requestBodyEditor(d *requestDocument, t *ui.Theme) {
	ui.DynamicOn(derive(func() string { return a.bodyEditorKey(d) }).Get, func(string) {
		a.requestBodyEditorBody(d, t)
	})
}

func (a *app) requestBodyEditorBody(d *requestDocument, t *ui.Theme) {
	if a.isWebSocket(d) {
		a.webSocketMessagesEditor(d, t)
		return
	}
	if d.bodyMode == "None" {
		ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			uikit.Hint(locales.ThisRequestDoesNotHaveABody())
		})
		return
	}
	// The body type and JSON formatting sit on the editor's tab row, which
	// already names the Body tab they belong to.
	if d.bodyMode == "Raw" {
		// Reading is a view of the same bytes: the editor is the default,
		// and the rest are what the capture's readers used to show.
		if d.bodyRead > 0 {
			a.draftBodyView(d)
			return
		}
		a.requestBodyText(d)
	} else if d.bodyMode == "GraphQL" {
		ui.Row().Children(func() {
			uikit.SubTabs(bindField(&d.graphqlTab), locales.Body(), locales.Query(), locales.Variables())
		})
		a.graphqlSchemaRow(d)
		ops, _ := d.graphqlOperations()
		subscription := false
		for _, op := range ops {
			subscription = subscription || op.Type == "subscription"
		}
		if subscription {
			transport := d.graphql.Transport
			label := "HTTP POST"
			if transport != "" {
				label = transport
			}
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				uikit.Meta(locales.GraphqlTransport()).Style(style.Grow(1))
				transportChoice := ui.NewSignal(label)
				settingWatch(transportChoice, func(v string) {
					if v == "HTTP POST" {
						d.graphql.Transport = ""
					} else {
						d.graphql.Transport = v
					}
					changed()
				})
				uikit.Select(transportChoice, []string{"HTTP POST", "graphql-ws", "graphql-transport-ws"}).Style(style.Width(190))
				if d.graphql.Transport != "" {
					wait := ui.NewSignal(float64(cmp.Or(d.graphql.WaitMS, 5000)))
					numberText(&d.graphqlWaitText, wait.Peek())
					text := bindField(&d.graphqlWaitText)
					uikit.NumberField(text, wait, 100, 60000, 100, "ms", locales.WaitMilliseconds(), "", func() {
						d.graphql.WaitMS = int(wait.Peek())
						changed()
					})
				}
			})
			if d.graphql.Transport != "" {
				uikit.Hint(locales.GraphqlSubscriptionHint())
			}
		}
		if d.graphqlTab == 1 {
			uikit.Hint(locales.JsonObjectVariablesSupportedBlank())
			jsonPayload(&d.graphql.Variables, &d.varsEditor, &d.varsFor, locales.GraphqlVariables())
			a.wireVariableEditor(d.varsEditor, d.composeCollection)
			// The marks follow the text as it is typed and the variables it
			// names as they are defined.
			vars := d.varsEditor
			a.watchRequestDiagnostics(d, vars, false, func() {
				a.setVariableDiagnostics(vars, d.composeCollection)
			})
		} else {
			uikit.Hint(locales.QueryOrMutationVariablesSupported())
			a.authoredTextOutlinedHint(&d.graphql.Query, &d.queryEditor, &d.queryFor,
				locales.GraphqlQuery(), "GraphQL", "", outlineTarget{key: "draft:graphql", kind: outlineGraphQL},
				d.unicodeHandle("graphql-query"))
			a.wireGraphQLQueryEditor(d)
			a.installUnicodeHover(d.queryEditor)
			// The marks follow the query as it is typed, the schema and the
			// variables it names.
			query := d.queryEditor
			a.watchRequestDiagnostics(d, query, true, func() {
				a.setGraphQLDiagnostics(d)
				a.appendUnicodeDiagnostics(query, d.graphql.Query)
			})
		}
	} else if d.bodyMode == "Binary" {
		uikit.Meta(locales.BinaryFileUpTo16())
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
			a.placeholderInput("body-file", &d.bodyFile, locales.LocalPathOrUploadPath(), locales.BinaryBodyFile(), d.composeCollection, true).
				Style(style.Grow(1), style.MinWidth(uikit.WidthNarrow))
			uikit.SecondaryButton(locales.ChooseFile()).Label(locales.ChooseBinaryBodyFile()).OnClick(act(func() {
				if a.win == nil {
					return
				}
				win, before := a.win, d.bodyFile
				go guarded(func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.ChooseBinaryBodyFile()})
					win.Update(func() {
						if err != nil {
							a.fail(locales.ChooseBinaryBodyFile(), err)
						} else if len(paths) > 0 && slices.Contains(a.documents, d) && d.bodyMode == "Binary" && d.bodyFile == before {
							d.bodyFile = paths[0]
							changed()
						}
					})
				})
			}))
		})
		uikit.Hint(locales.OnlyThePathIsSaved())
	} else {
		caption := locales.UrlEncoded()
		opts := fieldsOptions{file: d.bodyMode == "Multipart", fileRoom: true, description: true, contentType: d.bodyMode == "Multipart", collection: d.composeCollection,
			measure: &d.fieldTablePane, seen: &d.fieldTableWidth, caption: caption, key: "field", focus: d.unicodeHandle}
		if d.bodyMode == "Multipart" {
			opts.caption = locales.FormData()
			opts.captionEnd = func() {
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
					attach := uikit.ToolbarButton(locales.AttachFile(), locales.AddAFilePartOnly(), false).Children(func() {
						ui.Icon(fileInputIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
						uikit.Body(locales.AttachFile())
					})
					attach.OnClick(act(func() {
						if a.win == nil {
							return
						}
						go guarded(func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.AttachRequestFile()})
							if err == nil && len(paths) > 0 {
								a.win.Update(func() {
									d.formFields = append(d.formFields, request.Field{Name: "file", Value: paths[0], File: true})
									changed()
								})
							}
						})
					}))
					uikit.MoreMenu(locales.TableOptions(), func(m *ui.Menu) {
						m.Item(locales.ContentType()).Checked(a.showFieldContentTypes).OnClick(act(func() {
							a.showFieldContentTypes = !a.showFieldContentTypes
						}))
					})
				})
			}
		}
		a.requestFieldsEditor(&d.formFields, opts, locales.Field())
	}
}

// webSocketMessagesEditor is the Body tab of a ws/wss request: the messages the
// saved request sends, in order, and the reply window after each one.
func (a *app) webSocketMessagesEditor(d *requestDocument, t *ui.Theme) {
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Wrap(true), style.Align(style.Center)).Children(func() {
			uikit.Meta(locales.WebSocketMessagesHelp()).Style(style.Grow(1), style.MinWidth(uikit.WidthFieldWide))
			numberText(&d.wsWaitText, d.wsWait)
			text, value := bindField(&d.wsWaitText), bindField(&d.wsWait)
			uikit.NumberField(text, value, 0, 60000, 100, "ms", locales.WebSocketReplyWindowMs(), "", func() {
				d.wsWait = value.Peek()
				changed()
			})
		})
		// A message row holds the fields the reader types in; only adding or
		// removing one makes the list anew.
		ui.DynamicOn(observeValue(func() int { return len(d.wsMessages) }).Get, func(int) {
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				for i := range d.wsMessages {
					message := &d.wsMessages[i]
					row := ui.Row().Key(i).Style(style.Align(style.Start), style.Gap(t.Space(uikit.SpaceM)))
					row.Children(func() {
						uikit.Caption(strconv.Itoa(i+1)).
							Style(style.TextColor(style.Palette.TextMuted), style.Width(t.Space(uikit.SpaceL)), style.Padding(t.Space(uikit.SpaceM), 0))
						if message.Encoding == "" {
							message.Encoding = "Text"
						}
						encoding := bindField(&message.Encoding)
						uikit.SelectLabels(encoding, []string{"Text", "Hex", "Base64"}, optionLabel).
							Label(locales.WebsocketMessageEncoding()).Style(style.Width(104))
						payloadArea(bindField(&message.Payload), locales.WebSocketMessageOf(i+1)).Placeholder(locales.TextHexBytesOrPadded()).
							Style(style.Height(54), style.Font(uikit.FontMono), style.Grow(1), style.MinWidth(0))
						label := locales.RemoveMessage(i + 1)
						uikit.RowIconButton(label, label, closeIcon).OnClick(act(func() {
							d.wsMessages = slices.Delete(d.wsMessages, i, i+1)
						}))
					})
				}
				ui.Row().Style(style.MinHeight(uikit.HeightRow)).Children(func() {
					add := uikit.ToolbarButton(locales.AddMessage(), locales.AddMessage(), false).Children(func() {
						ui.Icon(plusIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline))
						uikit.Body(locales.AddMessage())
					})
					add.OnClick(act(func() {
						d.wsMessages = append(d.wsMessages, request.WebSocketMessage{})
					}))
				})
			})
		})
	})
}

// draftBodyFormats are the ways the Body view can show the draft's bytes: the
// editor first, then the read-only representations its content type and bytes
// offer. The list is stable while the body is, so the menu keeps its choice.
func (a *app) draftBodyFormats(d *requestDocument) []string {
	formats := []string{locales.EditBody(), locales.Pretty(), locales.Hex()}
	ct := draftContentType(d)
	switch {
	case strings.HasPrefix(ct, "image/"), strings.Contains(ct, "html"):
		formats = append(formats, locales.Preview())
	}
	if looksProto(d.composeBody, ct) {
		formats = append(formats, "Protobuf")
	}
	if format := inspect.BodyFormat(ct); format != "" {
		formats = append(formats, format)
	}
	return formats
}

// draftContentType is the Content-Type the draft would send.
func draftContentType(d *requestDocument) string {
	for _, row := range parseHeaderRows(d.composeHeaders) {
		if !row.Disabled && strings.EqualFold(row.Name, "Content-Type") {
			return strings.ToLower(strings.TrimSpace(row.Value))
		}
	}
	return ""
}

// draftBodyFormat names the Raw body's content type as the editor's format
// select shows it. A custom type reads as Text; choosing a format writes the
// matching Content-Type header.
func draftBodyFormat(d *requestDocument) string {
	ct := draftContentType(d)
	switch {
	case strings.Contains(ct, "json"):
		return locales.Json()
	case strings.Contains(ct, "xml"):
		return locales.Xml()
	default:
		return locales.Text()
	}
}

// setDraftBodyFormat writes the Content-Type a Raw body format implies, in the
// header table as well as the text the request sends.
func (a *app) setDraftBodyFormat(d *requestDocument, format string) {
	value := "text/plain"
	switch format {
	case locales.Json():
		value = "application/json"
	case locales.Xml():
		value = "application/xml"
	}
	rows := d.headerRows
	if rows == nil {
		rows = parseHeaderRows(d.composeHeaders)
	}
	found := false
	for i := range rows {
		if strings.EqualFold(strings.TrimSpace(rows[i].Name), "Content-Type") {
			rows[i].Name, rows[i].Value, rows[i].Disabled = "Content-Type", value, false
			found = true
			break
		}
	}
	if !found {
		rows = append(rows, request.Field{Name: "Content-Type", Value: value})
	}
	d.headerRows = rows
	d.composeHeaders = headerRowsText(rows)
	d.headerFor = d.composeHeaders
}

// looksProto reports whether a body is protobuf: its content type says so, or
// its bytes decode as one.
func looksProto(body, contentType string) bool {
	if grpcContentType(contentType) || strings.Contains(contentType, "protobuf") {
		return true
	}
	if body == "" || len(body) > 512<<10 {
		return false
	}
	_, err := decodeProto([]byte(body))
	return err == nil
}

// draftFlow is the draft as the readers take it: its bytes and headers, so a
// structured or protobuf view reads what Send would send.
func draftFlow(d *requestDocument) flow {
	h := make(http.Header)
	for _, row := range parseHeaderRows(d.composeHeaders) {
		if !row.Disabled && row.Name != "" {
			h.Add(row.Name, row.Value)
		}
	}
	f := flow{id: d.id, method: d.composeMethod, url: d.composeURL, kind: "http",
		reqBody: d.composeBody, reqHeader: h, reqSize: len(d.composeBody)}
	// A reader that infers from the target reads the draft's own address, as
	// a captured flow carries it: the gRPC method in the path names the
	// message type a protobuf body decodes as.
	if u, err := url.Parse(d.composeURL); err == nil && u.Host != "" {
		f.scheme, f.host, f.path = u.Scheme, u.Host, cmp.Or(u.Path, "/")
	}
	return f
}

// draftBodyView shows the draft's body in the chosen read-only form. Nothing
// here writes to the draft: the bytes stay the editor's.
func (a *app) draftBodyView(d *requestDocument) {
	formats := a.draftBodyFormats(d)
	view := min(max(d.bodyRead, 0), len(formats)-1)
	body, ct := d.composeBody, draftContentType(d)
	switch {
	case view <= 0:
		a.requestBodyText(d)
	case formats[view] == "Protobuf":
		if a.protobufReadElsewhere(1) {
			return
		}
		a.protobufReader(draftFlow(d), 1)
	case formats[view] == inspect.BodyFormat(ct):
		a.structured[1].view(a, inspectionBody{text: body}, ct, !a.bodyNoWrap[1])
	case formats[view] == locales.Preview():
		a.previewBody(draftFlow(d), body, 1)
	case formats[view] == locales.Hex():
		a.hexBody(body, 1)
	default:
		if a.bodyPrettyFor[1] != body {
			a.bodyPrettyFor[1], a.bodyText[1] = body, nil
		}
		a.prettyBody(&a.jsonCrumbs[1], "draft", body, 1, a.jsonReaderFor(1, "draft", body, ct))
	}
}

// Keep the full pane width for code when a response is beside the request.
func (a *app) requestScriptsEditor(d *requestDocument, t *ui.Theme) {
	phase := bindField(&d.scriptTab)
	ui.Row().Style(style.Height(uikit.HeightControl), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
		uikit.TabStrip(func() {
			ui.DynamicOn(derive(func() [2]bool {
				return [2]bool{strings.TrimSpace(d.composePre) != "", strings.TrimSpace(d.composePost) != ""}
			}).Get, func(dots [2]bool) {
				uikit.CountedTabsWithDots(phase, "", []string{locales.PreRequest(), locales.PostResponse()}, nil, dots[:])
			})
		}).Style(style.Grow(1), style.Height(style.Fill))
		uikit.ToolbarSelect(locales.InsertSnippet(), func(m *ui.Menu) {
			kind, field, st, text, seen := "pre", problemFieldPre, d.preEditor, &d.composePre, &d.preFor
			if d.scriptTab == 1 {
				kind, field, st, text, seen = "post", problemFieldPost, d.postEditor, &d.composePost, &d.postFor
			}
			scriptSnippetMenu(kind, func(snippet *editor.Snippet) {
				// A menu edit can precede the editor's next selection event.
				if st.InsertSnippet(snippet) {
					*text = documentText(st.Buffer)
					*seen = *text
					d.unicodeHandle(field).Focus()
					changed()
				}
			})(m)
		}).Label(locales.InsertSnippet())
	})
	ui.DynamicOn(observeField(&d.scriptTab).Get, func(int) { a.requestScriptText(d) })
}

// requestScriptText edits the pre-request or post-response script in the same
// reader as the body: line numbers, JavaScript highlighting, find and undo.
// The document's string stays the source of truth for running and saving.
func (a *app) requestScriptText(d *requestDocument) {
	if d.scriptTab == 1 {
		a.authoredTextOutlinedHint(&d.composePost, &d.postEditor, &d.postFor,
			locales.PostResponseScript(), "JavaScript", locales.PostResponseScriptPlaceholder(),
			outlineTarget{key: "draft:script:post", kind: outlineScript},
			d.unicodeHandle(problemFieldPost))
		a.installUnicodeHover(d.postEditor)
		a.wireVariableEditor(d.postEditor, d.composeCollection)
		a.bindQuickFixShortcut(d.unicodeHandle(problemFieldPost))
		a.trackEditorQuickFix(d, problemFieldPost, d.postEditor)
		a.quickFixHandleMenu(d.unicodeHandle(problemFieldPost), d.postEditor)
	} else {
		a.authoredTextOutlinedHint(&d.composePre, &d.preEditor, &d.preFor,
			locales.PreRequestScript(), "JavaScript", locales.PreRequestScriptPlaceholder(),
			outlineTarget{key: "draft:script:pre", kind: outlineScript},
			d.unicodeHandle(problemFieldPre))
		a.installUnicodeHover(d.preEditor)
		a.wireVariableEditor(d.preEditor, d.composeCollection)
		a.bindQuickFixShortcut(d.unicodeHandle(problemFieldPre))
		a.trackEditorQuickFix(d, problemFieldPre, d.preEditor)
		a.quickFixHandleMenu(d.unicodeHandle(problemFieldPre), d.preEditor)
	}
}

// authoredText edits a template in the body's reader; *text stays the source of
// truth, and seen is what the reader was last built from.
func authoredText(text *string, state **editor.State, seen *string, label, language string) {
	requestCodeEditor(authoredEditor(text, state, seen, label, language))
}

func jsonPayload(text *string, state **editor.State, seen *string, label string) {
	st := authoredEditor(text, state, seen, label, "json")
	var focus ui.Element
	st.ContextMenu = payloadMenu(st, &focus, nil)
	requestCodeEditor(st, &focus)
}

func authoredEditor(text *string, state **editor.State, seen *string, label, language string) *editor.State {
	if *state == nil {
		buf := editor.NewBuffer(*text)
		buf.SetLanguage(editor.LanguageNamed(language))
		*state = &editor.State{Buffer: buf, NoScrollPastEnd: true, SoftWrap: true, Label: label}
		*seen = *text
	}
	followEditor(text, state, seen, nil)
	return *state
}

// MyGo's built-in Paste and State.Insert adopt the target's line endings.
// Insert the entire clipboard at each selection as one undoable edit instead.
func payloadMenu(st *editor.State, focus *ui.Element, extra func(*ui.Menu)) func(*ui.Menu) {
	c := ui.Current()
	return func(m *ui.Menu) {
		m.Item(locales.PasteVerbatim()).Disabled(st.ReadOnly).OnClick(func() {
			text := c.Clipboard().Text()
			if text == "" {
				return
			}
			sels := st.Selections()
			edits := make([]editor.Edit, len(sels))
			width := len(text) - strings.Count(text, "\r\n")
			delta := 0
			for i, sel := range sels {
				edits[i] = editor.Edit{Start: sel.Start(), End: sel.End(), Text: text}
				end := sel.Start() + delta + width
				sels[i] = editor.Selection{Anchor: end, Head: end}
				delta += width - (sel.End() - sel.Start())
			}
			st.Buffer.EditWithLineEndings(edits...)
			st.SetSelections(sels...)
			focus.Focus()
		})
		if extra != nil {
			extra(m)
		}
	}
}

// Buffer.String uses LF offsets for the view. WriteTo restores each original
// ending, so a one-character edit doesn't rewrite unrelated payload bytes.
func documentText(buf *editor.Buffer) string {
	if buf.LineEnding() == "\n" && !buf.MixedLineEndings() {
		return buf.String()
	}
	var text strings.Builder
	text.Grow(buf.Len())
	buf.WriteTo(&text)
	return text.String()
}

// replaceDocument is an undoable edit within one document. Loading another
// resource needs a fresh buffer or Reset, never an edit of the previous one.
func replaceDocument(buf *editor.Buffer, text string) {
	buf.EditWithLineEndings(editor.Edit{End: buf.Len(), Text: text})
}

// followEditor keeps an editor's buffer and the document's text together: an
// edit in the reader writes the text and ticks the model, and a text changed
// elsewhere replaces the buffer. edited runs after an edit, for the work the
// screen does with the new text.
func followEditor(text *string, state **editor.State, seen *string, edited func()) {
	st := *state
	// A text changed while this editor was not shown replaces its buffer as
	// the editor is built again: the bindings below go with a view that may
	// have been disposed in between.
	syncText := func(v string) {
		if *state == st && *seen != v {
			replaceDocument(st.Buffer, v)
			*seen = v
		}
	}
	syncText(*text)
	ui.Watch(st.Version, func(_, _ uint64) {
		if *state != st {
			return
		}
		if current := documentText(st.Buffer); current != *text {
			*text, *seen = current, current
			if edited != nil {
				edited()
			}
			changed()
		}
	})
	ui.Watch(observeValue(func() string { return *text }).Get, func(v, _ string) { syncText(v) })
}

// The outline and the editor share one buffer and focus target.
func (a *app) authoredTextOutlinedHint(text *string, state **editor.State, seen *string,
	label, language, placeholder string, target outlineTarget, focus *ui.Element) {
	st := authoredEditor(text, state, seen, label, language)
	st.Placeholder = placeholder
	if target.kind == outlineGraphQL {
		st.ContextMenu = payloadMenu(st, focus, nil)
	}
	target.focus = func() { focus.Focus() }
	a.outlineEditor(st, target, func() { requestCodeEditor(st, focus) })
}

// requestBodyText edits the raw body in the same reader the inspector uses:
// line numbers, JSON highlighting, find and undo. The document's string stays
// the source of truth for saving, sending and copying.
func (a *app) requestBodyText(d *requestDocument) {
	if d.bodyEditor == nil {
		buf := editor.NewBuffer(d.composeBody)
		if looksJSON(d.composeBody) {
			buf.SetLanguage(editor.LanguageNamed("json"))
		}
		d.bodyEditor = &editor.State{Buffer: buf, NoScrollPastEnd: true, SoftWrap: true, Label: locales.RequestBody()}
		d.bodyFor = d.composeBody
	}
	// The request body keeps no path bar: its tool row and the text are all
	// that belongs above the editor. The path is still tracked and offered in
	// the body's menu, so Copy JSONPath knows the node under the caret.
	a.jsonPathTrack(&d.jsonCrumbs, "draft", d.bodyEditor, jsonCrumbSource{})
	a.bodyMenu(d.bodyEditor, &d.jsonCrumbs, "draft", jsonCrumbSource{})
	bodyFocus := d.unicodeHandle("body")
	d.bodyEditor.ContextMenu = payloadMenu(d.bodyEditor, bodyFocus, d.bodyEditor.ContextMenu)
	followEditor(&d.composeBody, &d.bodyEditor, &d.bodyFor, func() {
		d.problemBodyGen++
		if looksJSON(d.composeBody) && d.bodyEditor.Buffer.Language() == nil {
			d.bodyEditor.Buffer.SetLanguage(editor.LanguageNamed("json"))
		}
	})
	a.outlineEditor(d.bodyEditor, outlineTarget{key: "draft", kind: outlineJSON,
		crumbs: &d.jsonCrumbs, focus: func() { bodyFocus.Focus() }}, func() {
		// ContextMenuBase replaces the target's right-click handler. Anchor
		// quick fixes on the wrapper so the editor keeps its own menu.
		box := requestCodeEditor(d.bodyEditor, bodyFocus)
		a.quickFixContextMenu(box, d.bodyEditor)
		bodyFocus.OnShortcut(ui.Cmd, ui.KeyPeriod, func() {
			a.trackEditorQuickFix(d, problemFieldBody, d.bodyEditor)
			if target := a.problems.caret; target != nil && target.state == d.bodyEditor {
				a.openQuickFixMenu(*target)
			}
		})
	})
	a.rawBodyStatus(d, bodyFocus)
	a.trackEditorQuickFix(d, problemFieldBody, d.bodyEditor)
	a.wireVariableEditor(d.bodyEditor, d.composeCollection)
	body := d.bodyEditor
	a.watchRequestDiagnostics(d, body, false, func() {
		a.setVariableDiagnostics(body, d.composeCollection)
	})
}

// State.Version also wakes on selection changes. Only a new buffer version
// needs a scan, and only the presence of referenced names affects the marks,
// not their values, the saved baseline or a send finishing in another tab.
func (a *app) watchRequestDiagnostics(d *requestDocument, st *editor.State, query bool, refresh func()) {
	version := ui.NewMemo(st.Version)
	refs := ui.NewMemoFunc(func() []request.VariableRef {
		version.Get()
		return request.VariableRefs(st.Buffer.String())
	}, slices.Equal[[]request.VariableRef])
	type inputs struct {
		version                   uint64
		language, schema, defined string
	}
	ui.Watch(derive(func() inputs {
		key := inputs{version: version.Get(), language: a.language}
		if query {
			key.schema = d.graphql.Schema
		}
		if names := refs.Get(); len(names) != 0 {
			set := a.variableHintSet(d.composeCollection)
			var defined strings.Builder
			for _, ref := range names {
				if _, ok := set.hint(ref.Name); ok {
					defined.WriteByte('1')
				} else {
					defined.WriteByte('0')
				}
			}
			key.defined = defined.String()
		}
		return key
	}).Get,

		func(_, _ inputs) { refresh() })
}

// Authored body, scripts, bulk headers and saved examples share one editor
// surface. The editor still owns editing, scrolling, find and accessibility.
func requestCodeEditor(state *editor.State, focus ...*ui.Element) ui.Element {
	c := ui.Current()
	t := c.Theme()
	state.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	// The caret's own marks belong to the keyboard; the focus as the editor is
	// made is what the options can read, and a focus change paints once more.
	state.Theme = uikit.EditorThemeFor(t, state.Focused())
	// The editor sits on the panel itself: an input is a well or a field on
	// chrome, and this is neither, so it draws no box of its own.
	return ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		view := editor.View(state).Style(style.Grow(1), style.Width(style.Fill), style.Height(style.Fill)).FocusRing(true)
		if len(focus) > 0 && focus[0] != nil {
			view.Ref(focus[0])
		}
	})
}

// looksJSON is the cheap test that decides the body editor's highlighting and
// whether formatting can apply; the formatter itself validates the bytes.
func looksJSON(body string) bool {
	trimmed := strings.TrimSpace(body)
	return strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")
}

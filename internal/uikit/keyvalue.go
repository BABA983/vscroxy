package uikit

import (
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// KeyValueColumn is one column of a KeyValueTable. Title is the column's
// heading, empty for the narrow leading, reveal, file and action columns.
// Width fixes a column; Grow shares the rest with the other flexible columns.
// Cell draws one row's content; line is the row itself, so a cell can reveal
// its action only while the row is hovered or focused, and cell is the grid
// cell around it, whose outline a focused input lights.
type KeyValueColumn struct {
	Title    string
	Width    float32
	Grow     float32
	MinWidth float32
	Cell     func(row int, line, cell ui.Element)
}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// KeyValueTableOptions is the shared grid of key/value rows used by Params,
// Headers and the form bodies. The grid draws the outer hairline, the header
// row, the row and column rules, and the trailing empty row; the screen draws
// the cells.
type KeyValueTableOptions struct {
	// Key keeps the empty row's typed key and value across frames. It must be
	// unique among the tables on screen.
	Key     string
	Caption string
	// CaptionEnd draws the table's own actions at the end of the caption row,
	// clear of the column headings whose text they would otherwise crowd.
	CaptionEnd func()
	// HeaderEnd draws the table's own actions at the end of the last titled
	// header cell, such as Bulk Edit in Description (or Value when there is
	// no Description). Data rows keep the full column width.
	HeaderEnd func()
	Columns   []KeyValueColumn
	// Rows is the number of saved rows. OnAdd adds one more: the empty row
	// that adds a row when its Key or Value is typed into.
	Rows int
	// OnAdd receives the typed key and value. valueCell says the value was
	// the cell typed into, so the caller can focus the same cell in the row it
	// adds.
	OnAdd            func(key, value string, valueCell bool)
	KeyColumn        int
	ValueColumn      int
	KeyPlaceholder   string
	ValuePlaceholder string
	KeyLabel         string
	ValueLabel       string
	// EmptyRowText gives a column that has no input in the trailing row, such
	// as Description, the same muted placeholder the Key and Value cells show.
	EmptyRowText map[int]string
	// Measure receives the grid's laid-out width, which a caller can read on
	// the next frame to decide whether an optional column fits.
	Measure *ui.Handle
	// NoScroll leaves the rows in the caller's scroll, for a table that shares
	// its scroll with other content.
	NoScroll bool
}

// KeyValueTable draws the key/value grid. The caption sits above the outer
// hairline; the header row keeps its place while the rows scroll, unless the
// caller owns the scroll with NoScroll.
func KeyValueTable(o KeyValueTableOptions) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	column := ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM)))
	if !o.NoScroll {
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		column.Grow(1).MinHeight(0)
	}
	column.Children(func() {
		if o.Caption != "" || o.CaptionEnd != nil {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				if o.Caption != "" {
					Small(o.Caption).Style(s.TextColor(s.Palette.Text))
				}
				if o.CaptionEnd != nil {
					ui.Spacer()
					o.CaptionEnd()
				}
			})
		}
		// A table without a row to add is read-only: its rows grow with what
		// they show, so a wrapped header value pushes the next row and the
		// rule below it down instead of drawing over them. Editable rows keep
		// one control height so their inputs line up.
		readOnly := o.OnAdd == nil
		// The table is as tall as its rows, so its hairline closes under the
		// trailing row instead of running down the pane. A long table scrolls
		// inside the pane and keeps its header in place.
		draw := func() {
			// The header is sticky and carries the table's top edge, so the
			// hairline stays under the scroll bar's viewport when rows scroll
			// under it. The table's own box, which scrolls away, keeps only its
			// other three edges.
			// HeaderEnd belongs to the last titled column's heading, as Postman puts
			// Bulk edit at the end of Description (or Value when Description does
			// not fit). It never takes a column of its own, so rows keep their full
			// width and the grid gains no empty action lane.
			titleCell := -1
			for i, col := range o.Columns {
				if col.Title != "" {
					titleCell = i
				}
			}
			// TODO(mygo 1.0): .BorderColor(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			table := ui.Column().Key(o.Key).Style(s.Width(s.Fill), s.BorderColor(p.Border), s.Radius(RadiusControl), s.Overflow(s.Clip), s.BorderWidth(0, HairlineWidth, HairlineWidth, HairlineWidth))
			if o.Measure != nil {
				// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
				table.Bind(o.Measure)
			}
			table.Children(func() {
				// TODO(mygo 1.0): .BorderColor(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				header := ui.Row().Style(s.Width(s.Fill), s.Height(HeightGridRow), s.Align(s.Stretch), s.BorderColor(p.Border), s.Background(s.Palette.
					Background), s.Position(s.Sticky), s.Top(0), s.BorderWidth(HairlineWidth, 0, HairlineWidth, 0))
				header.Children(func() {
					for i, col := range o.Columns {
						cell := gridCell(col, i > 0, p.Border, false)
						cell.Children(func() {
							if col.Title != "" {
								// TODO(mygo 1.0): .Padding(t.Space(GridCellPadding)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
								ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, t.Space(GridCellPadding))).Children(func() {
									Small(col.Title).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
									if i == titleCell && o.HeaderEnd != nil {
										o.HeaderEnd()
									}
								})
							}
						})
					}
				})
				for row := 0; row < o.Rows; row++ {
					// TODO(mygo 1.0): .BorderColor(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					line := ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.BorderColor(p.Border), s.BorderWidth(0, 0, HairlineWidth, 0))
					if readOnly {
						// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
						line.MinHeight(HeightGridRow)
					} else {
						// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
						line.Height(HeightGridRow)
					}
					line.Children(func() {
						for i, col := range o.Columns {
							cell := gridCell(col, i > 0, p.Border, readOnly)
							if col.Cell != nil {
								cell.Children(func() { col.Cell(row, line, cell) })
							}
						}
					})
				}
				if o.OnAdd != nil {
					o.emptyRow(table)
				}
			})
		}
		if o.NoScroll {
			draw()
			return
		}
		// The scroll bar floats over the container's end. Keep the table's
		// full width for its header and cells and leave the bar's gutter
		// outside it, so no column's text is ever drawn under the bar. The
		// gutter reaches into the pane's own side padding rather than
		// narrowing the table: the table's edge then lines up with the URL
		// row and the controls above it, and the bar sits at the pane's edge.
		// The bar is the kit's thin overlay thumb, not the editor's square
		// block: a dense row of values keeps its quiet edge.
		bar := OverlayScrollbar(t)
		// TODO(mygo 1.0): .MarginEnd(-bar.TrackWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MarginEnd(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingEnd(bar.TrackWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingEnd(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.MarginEnd(-bar.TrackWidth), s.PaddingEnd(bar.TrackWidth)).ScrollbarStyle(bar).
			Children(draw)
	})
	return column
}

// gridCell is one column of a header or data row. Every cell after the first
// carries the column's rule, so the grid is drawn by its cells rather than by
// overlaid lines.
func gridCell(col KeyValueColumn, rule bool, border s.Color, readOnly bool) ui.Element {
	// A dense cell's input carries the text inset itself, so the cell has no
	// side padding and its focus outline lands on the grid lines. The narrow
	// leading and action columns stay centered in their fixed width. MinWidth
	// describes the content, so the column asks for room for the inset too.
	c := ui.Current()
	inset := float32(0)
	if !readOnly && col.Title != "" {
		inset = c.Theme().Space(GridCellPadding)
	}
	// TODO(mygo 1.0): .MinWidth(col.MinWidth + 2*inset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	cell := ui.Box().Style(s.Height(s.Fill), s.MinWidth(col.MinWidth+2*inset), s.Align(s.Center))
	if readOnly {
		// A read-only cell starts at the row's top with the same vertical
		// room a one-line control has, so its text can grow downward, and
		// at the start of the row with the same horizontal inset as the
		// column's title and its editable cells, so text lines up under
		// the title instead of centering in its column.
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		cell.Justify(s.Start).AlignItems(s.Start).Padding(c.Theme().Space(SpaceXS), c.Theme().Space(SpaceM))
	} else {
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		cell.Justify(s.Center)
	}
	if col.Width > 0 {
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		cell.Width(col.Width).Shrink(0)
	} else {
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Basis is an attribute now: put s.Basis(…) in the element's Style, given a signal or a function of the state
		cell.Basis(0).Grow(col.Grow)
	}
	if rule {
		// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
		cell.BorderWidth(0, 0, 0, HairlineWidth).BorderColor(border)
	}
	return cell
}

// truncatedCut is the longest prefix of a cell's text that still leaves room
// for an ellipsis. It is kept in the field's own state, so a cell measures
// again only after its text or width changes.
type truncatedCut struct {
	text                 string
	avail                float32
	truncated            bool
	lo                   int
	prefixW              float32
	ellipsisW, ellipsisH float32
}

// truncateGap keeps the patch clear of the last kept glyph, whose ink can
// overhang its advance, as a g's tail does.
const truncateGap = 1.5

// TruncatedCell ends an unfocused grid cell's text with an ellipsis where it
// does not fit, and gives the whole value as its tip. It paints over the
// glyphs after the longest whole-rune prefix that fits with an ellipsis,
// instead of replacing the input, so the field keeps its focus, caret,
// selection and place in Tab's order; the visible prefix keeps the field's
// own colors, variable references included. inset is the field's text inset:
// its border plus padding. fill is the cell's background at rest, under the
// field. The suffix is painted in that background, so the next glyph is not
// left as a sliver, and the patch stops inside the row's hairlines so it
// never breaks a grid line. A masked value shows bullets and keeps its text
// out of the tip.
func TruncatedCell(field ui.Element, value string, masked bool, inset float32, fill s.Color) ui.Element {
	c := ui.Current()
	if value == "" || field.Focused() {
		return field
	}
	avail := field.Bounds().W - 2*inset
	if avail <= 0 {
		return field
	}

	text, ink := value, s.Palette.Text
	if masked {
		text, ink = strings.Repeat("•", utf8.RuneCountInString(value)), s.Palette.TextMuted
	}
	size := Scaled(TextSmall)
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	cut := ui.Local(field, "truncated-cell", func() truncatedCut { return truncatedCut{} })
	if cut.text != text || cut.avail != avail {
		*cut = truncatedCut{text: text, avail: avail}
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		fullW, _ := c.MeasureText(0, ui.Span{Text: text, Style: s.FontSize(size)})
		if cut.truncated = fullW > avail; cut.truncated {
			cut.ellipsisW, cut.ellipsisH = c.MeasureText(0, ui.Span{Text: "…", Style: s.FontSize(size)})
			runes := []rune(text)
			// The longest prefix whose width plus the ellipsis fits the text
			// box. Widths grow with the prefix, so a binary search finds it
			// without measuring every rune of a long value.
			lo, hi := 0, len(runes)
			for lo < hi {
				mid := (lo + hi + 1) / 2
				w, _ := c.MeasureText(0, ui.Span{Text: string(runes[:mid]), Style: s.FontSize(size)})
				if w+truncateGap+cut.ellipsisW <= avail {
					lo = mid
				} else {
					hi = mid - 1
				}
			}
			for lo > 0 && unicode.IsSpace(runes[lo-1]) {
				lo--
			}
			cut.lo = lo
			cut.prefixW, _ = c.MeasureText(0, ui.Span{Text: string(runes[:lo]), Style: s.FontSize(size)})
		}
	}
	if !cut.truncated {
		return field
	}
	if !masked {
		// A password shows no ranges. For every other input, paint the suffix
		// in the cell's background so the cut rune's next glyph cannot leave
		// its left ink beside the patch.
		field.TextRanges(ui.TextRange{Start: cut.lo, End: utf8.RuneCountInString(text), Color: fill})
	}
	field.DrawOver(func(p *ui.Painter, r ui.Rect) {
		// Keep truncateGap between the last kept glyph and the patch: a
		// glyph whose ink overhangs its advance, as a g's tail can, must not
		// be cut. Masked bullets keep their symmetric advances, so their
		// patch starts at the cut to hide the next bullet entirely.
		ellipsisX := r.X + inset + cut.prefixW + truncateGap
		patchX := ellipsisX
		if masked {
			patchX = r.X + inset + cut.prefixW
		}
		y := r.Y + HairlineWidth
		h := max(r.H-2*HairlineWidth, 0)
		if end := r.X + r.W; patchX < end {
			p.Fill(ui.Rect{X: patchX, Y: y, W: end - patchX, H: h}, fill, 0)
		}
		p.Text(ellipsisX, y+max((h-cut.ellipsisH)/2, 0), "…", size, ink)
	})
	// The tip is for the pointer: a focused cell already scrolls its text
	// with the caret, and a tip on focus would cover the row above it.
	if masked || !field.Hovered() {
		return field
	}
	return Tip(field, value)
}

// emptyRow is the trailing row that adds a row when typed into. It keeps its
// typed text in the table's own state, so no screen needs a draft row.
func (o KeyValueTableOptions) emptyRow(table ui.Element) {
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	newKey := ui.Local(table, "new-key", func() string { return "" })
	newValue := ui.Local(table, "new-value", func() string { return "" })
	line := ui.Row().Style(s.Width(s.Fill), s.Height(HeightGridRow), s.Align(s.Stretch))
	var keyInput, valueInput ui.Element
	haveKey, haveValue := false, false
	line.Children(func() {
		for i, col := range o.Columns {
			cell := gridCell(col, i > 0, Colors(t).Border, false)
			switch i {
			case o.KeyColumn:
				cell.Children(func() {
					keyInput = emptyGridInput(newKey, o.KeyPlaceholder, o.KeyLabel)
					haveKey = true
				})
			case o.ValueColumn:
				cell.Children(func() {
					valueInput = emptyGridInput(newValue, o.ValuePlaceholder, o.ValueLabel)
					haveValue = true
				})
			default:
				if text := o.EmptyRowText[i]; text != "" {
					cell.Children(func() {
						emptyGridPlaceholder(text)
					})
				}
			}
		}
	})
	if !haveKey && !haveValue {
		return
	}
	changedKey, changedValue := haveKey && keyInput.Changed(), haveValue && valueInput.Changed()
	if !changedKey && !changedValue {
		return
	}
	if *newKey == "" && *newValue == "" {
		return
	}
	o.OnAdd(*newKey, *newValue, changedValue)
	*newKey, *newValue = "", ""
	// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
	c.Invalidate()
}

// emptyGridInput is the placeholder cell of the trailing row. It is the
// saved rows' face-less input, so the next row looks like the one above it.
func emptyGridInput(value *string, placeholder, label string) ui.Element {
	return GridInput(value).Label(label).Placeholder(placeholder).Style(s.Width(s.Fill), s.MinWidth(0))
}

// emptyGridPlaceholder is the trailing row's read-only cell. It uses the same
// small type and vertical centering as emptyGridInput, so a Description
// placeholder lines up with Key and Value without becoming an input that adds
// a row.
func emptyGridPlaceholder(text string) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): .Padding(c.Theme().Space(GridCellPadding)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, c.Theme().Space(GridCellPadding)), s.Align(s.Center)).Children(func() {
		Small(text).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}

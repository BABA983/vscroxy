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

// KeyValueTableOptions is the shared grid of key/value rows used by Params,
// Headers and the form bodies. The grid draws the outer hairline, the header
// row, the row and column rules, and the trailing empty row; the screen draws
// the cells.
type KeyValueTableOptions struct {
	// Key keys the table's element, which keeps the empty row's typed key
	// and value. It must be unique among the tables on screen.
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
	// Rows is the number of saved rows, which the table follows: a row is
	// made as its index first shows and kept while it stays, so a cell
	// shows what changes in it through bindings. OnAdd adds one more: the
	// empty row that adds a row when its Key or Value is typed into. Nil
	// is no saved rows.
	Rows func() int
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
	// Measure receives the grid's element, whose Size a caller follows to
	// decide whether an optional column fits.
	Measure *ui.Element
	// NoScroll leaves the rows in the caller's scroll, for a table that shares
	// its scroll with other content.
	NoScroll bool
}

// KeyValueTable draws the key/value grid. The caption sits above the outer
// hairline; the header row keeps its place while the rows scroll, unless the
// caller owns the scroll with NoScroll.
func KeyValueTable(o KeyValueTableOptions) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	column := ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(SpaceM)))
	if !o.NoScroll {
		column.Style(s.Grow(1), s.MinHeight(0))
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
			table := ui.Column().Key(o.Key).Style(s.Width(s.Fill))
			if o.Measure != nil {
				table.Ref(o.Measure)
			}
			table.Children(func() {
				// The sticky backing masks the scrolling side rules outside the two rounded corners.
				ui.Column().Style(s.Position(s.Sticky), s.Top(0), s.Width(s.Fill), s.Background(P.Background)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(HeightGridRow), s.Align(s.Stretch), s.BorderColor(P.Border), s.Background(P.Window),
						s.Radius(RadiusControl, RadiusControl, 0, 0), s.BorderWidth(HairlineWidth), s.Overflow(s.Clip)).Children(func() {
						for i, col := range o.Columns {
							// Keep padding on the same flex item as in the data rows so
							// columns with different grow factors share the same divider.
							cell := gridCell(col, i > 0, readOnly)
							if readOnly {
								cell.Style(s.Padding(0, t.Space(GridCellPadding)))
							}
							cell.Children(func() {
								if col.Title != "" {
									heading := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center))
									if !readOnly {
										heading.Style(s.Padding(0, t.Space(GridCellPadding)))
									}
									heading.Children(func() {
										Small(col.Title).Style(s.FontWeight(WeightMedium), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
										if i == titleCell && o.HeaderEnd != nil {
											o.HeaderEnd()
										}
									})
								}
							})
						}
					})
				})
				body := ui.Column().Style(s.Width(s.Fill), s.BorderColor(P.Border), s.Radius(0, 0, RadiusControl, RadiusControl),
					s.Overflow(s.Clip), s.BorderWidth(0, HairlineWidth, HairlineWidth, HairlineWidth))
				if readOnly {
					// The table's edge closes the last row. An editable
					// table ends in its empty row, which has no line.
					body.Dividers(s.Rule{Width: HairlineWidth, Color: P.Border})
				}
				body.Children(func() {
					rows := func() []int {
						n := 0
						if o.Rows != nil {
							n = o.Rows()
						}
						indices := make([]int, n)
						for i := range indices {
							indices[i] = i
						}
						return indices
					}
					ui.For(rows, func(row int) int { return row }, func(row int) {
						line := ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch))
						if readOnly {
							line.Style(s.MinHeight(HeightGridRow))
						} else {
							line.Style(s.Height(HeightGridRow), s.BorderColor(P.Border), s.BorderWidth(0, 0, HairlineWidth, 0))
						}
						line.Children(func() {
							for i, col := range o.Columns {
								cell := gridCell(col, i > 0, readOnly)
								if col.Cell != nil {
									cell.Children(func() { col.Cell(row, line, cell) })
								}
							}
						})
					})
					if o.OnAdd != nil {
						o.emptyRow()
					}
				})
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
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.MarginEnd(-bar.TrackWidth), s.PaddingEnd(bar.TrackWidth)).ScrollbarStyle(bar).
			Children(draw)
	})
	return column
}

// gridCell is one column of a header or data row. Every cell after the first
// carries the column's rule, so the grid is drawn by its cells rather than by
// overlaid lines.
func gridCell(col KeyValueColumn, rule bool, readOnly bool) ui.Element {
	// A dense cell's input carries the text inset itself, so the cell has no
	// side padding and its focus outline lands on the grid lines. The narrow
	// leading and action columns stay centered in their fixed width. MinWidth
	// describes the content, so the column asks for room for the inset too.
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	inset := float32(0)
	if !readOnly && col.Title != "" {
		inset = t.Space(GridCellPadding)
	}
	cell := ui.Box().Style(s.Height(s.Fill), s.MinWidth(col.MinWidth+2*inset), s.Align(s.Center))
	if readOnly {
		// A read-only cell starts at the row's top with the same vertical
		// room a one-line control has, so its text can grow downward, and
		// at the start of the row with the same horizontal inset as the
		// column's title and its editable cells, so text lines up under
		// the title instead of centering in its column.
		cell.Style(s.Justify(s.Start), s.Align(s.Start), s.Padding(t.Space(SpaceXS), t.Space(SpaceM)))
	} else {
		cell.Style(s.Justify(s.Center))
	}
	if col.Width > 0 {
		cell.Style(s.Width(col.Width), s.NoShrink(true))
	} else {
		cell.Style(s.Basis(0), s.Grow(col.Grow))
	}
	if rule {
		cell.Style(s.BorderWidth(0, 0, 0, HairlineWidth), s.BorderColor(P.Border))
	}
	return cell
}

// truncatedCut is where a cell's text is cut: the longest prefix that
// still leaves room for an ellipsis, measured again only after the text, its
// width or the focus change.
type truncatedCut struct {
	truncated, masked    bool
	lo                   int
	prefixW              float32
	ellipsisW, ellipsisH float32
}

// truncateGap keeps the patch clear of the last kept glyph, whose ink can
// overhang its advance, as a g's tail does.
const truncateGap = 1.5

// gridText is the type of a GridInput: the interface font at the small size.
// Text shaped outside an element does not inherit the theme's font, so what
// measures or paints over a cell names it.
func gridText() s.Attr { return s.Of(s.Font(FontUI), s.FontSize(Scaled(TextSmall))) }

// cutText measures where text cut to avail points ends, with an ellipsis
// after it, in the small type of a grid cell.
func cutText(text string, avail float32) truncatedCut {
	font := gridText()
	width := func(str string) float32 { return ui.ShapeText(str, font, 0).Width }
	var cut truncatedCut
	if cut.truncated = width(text) > avail; !cut.truncated {
		return cut
	}
	ellipsis := ui.ShapeText("…", font, 0)
	cut.ellipsisW, cut.ellipsisH = ellipsis.Width, ellipsis.Height
	runes := []rune(text)
	// The longest prefix whose width plus the ellipsis fits the text box.
	// Widths grow with the prefix, so a binary search finds it without
	// measuring every rune of a long value.
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if width(string(runes[:mid]))+truncateGap+cut.ellipsisW <= avail {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	for lo > 0 && unicode.IsSpace(runes[lo-1]) {
		lo--
	}
	cut.lo = lo
	cut.prefixW = width(string(runes[:lo]))
	return cut
}

// TruncatedCell ends an unfocused grid cell's text with an ellipsis where it
// does not fit, and gives the whole value as its tip. It paints over the
// glyphs after the longest whole-rune prefix that fits with an ellipsis,
// instead of replacing the input, so the field keeps its focus, caret,
// selection and place in Tab's order; the visible prefix keeps the field's
// own colors, variable references included. value is the field's text and
// masked whether it shows as bullets, each a constant or a binding the cell
// follows. inset is the field's text inset: its border plus padding. fill is
// the cell's background at rest, under the field. The suffix is painted in
// that background, so the next glyph is not left as a sliver, and the patch
// stops inside the row's hairlines so it never breaks a grid line. A masked
// value shows bullets and keeps its text out of the tip.
func TruncatedCell[V ui.StringValue, M ui.BoolValue](field *ui.TextInputElement, value V, masked M, inset float32, fill s.Color) ui.Element {
	text, hidden := String(value), Bool(masked)
	size := field.Size()
	cut := ui.NewMemo(func() truncatedCut {
		v := text()
		avail := size.Get().Width - 2*inset
		if v == "" || field.Focused() || avail <= 0 {
			return truncatedCut{}
		}
		if hidden() {
			k := cutText(strings.Repeat("•", utf8.RuneCountInString(v)), avail)
			k.masked = true
			return k
		}
		return cutText(v, avail)
	})
	// A password shows no ranges. For every other input, paint the suffix
	// in the cell's background so the cut rune's next glyph cannot leave
	// its left ink beside the patch.
	field.TextRanges(func() []ui.TextRange {
		if k := cut.Get(); k.truncated && !k.masked {
			return []ui.TextRange{{Start: k.lo, End: utf8.RuneCountInString(text()), Color: fill}}
		}
		return nil
	})
	var shown truncatedCut
	ui.Watch(cut.Get, func(k, _ truncatedCut) {
		shown = k
		field.Repaint()
	})
	field.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !shown.truncated {
			return
		}
		// Keep truncateGap between the last kept glyph and the patch: a
		// glyph whose ink overhangs its advance, as a g's tail can, must not
		// be cut. Masked bullets keep their symmetric advances, so their
		// patch starts at the cut to hide the next bullet entirely.
		ellipsisX := r.X + inset + shown.prefixW + truncateGap
		patchX := ellipsisX
		ink := s.Palette.Text
		if shown.masked {
			patchX, ink = r.X+inset+shown.prefixW, s.Palette.TextMuted
		}
		y := r.Y + HairlineWidth
		h := max(r.H-2*HairlineWidth, 0)
		if end := r.X + r.W; patchX < end {
			p.Fill(ui.Rect{X: patchX, Y: y, W: end - patchX, H: h}, fill, 0)
		}
		p.Text(p.ShapeText("…", gridText(), 0), ellipsisX, y+max((h-shown.ellipsisH)/2, 0), ink)
	})
	// The tip is for the pointer, and only while the text is cut: a focused
	// cell already scrolls its text with the caret, and a tip on focus would
	// cover the row above it.
	ui.TooltipBase(field.Element, func() string {
		if k := cut.Get(); !k.truncated || k.masked {
			return ""
		}
		return text()
	}, func(tip ui.Element) {
		TipSurface(tip)
		ui.Text(text).Style(s.FontSize(Scaled(TextSmall)), s.LineHeight(LineSmall), s.TextColor(s.Palette.Text))
	})
	return field.Element
}

// emptyRow is the trailing row that adds a row when typed into. It keeps its
// typed text in its own state, so no screen needs a draft row.
func (o KeyValueTableOptions) emptyRow() {
	newKey, newValue := ui.NewSignal(""), ui.NewSignal("")
	// What is typed into either cell becomes a saved row at once, and the
	// row empties again for the next one.
	add := func(valueCell bool) func() {
		return func() {
			key, value := newKey.Peek(), newValue.Peek()
			if key == "" && value == "" {
				return
			}
			o.OnAdd(key, value, valueCell)
			newKey.Set("")
			newValue.Set("")
		}
	}
	line := ui.Row().Style(s.Width(s.Fill), s.Height(HeightGridRow), s.Align(s.Stretch))
	line.Children(func() {
		for i, col := range o.Columns {
			cell := gridCell(col, i > 0, false)
			switch i {
			case o.KeyColumn:
				cell.Children(func() {
					emptyGridInput(newKey, o.KeyPlaceholder, o.KeyLabel).OnChange(add(false))
				})
			case o.ValueColumn:
				cell.Children(func() {
					emptyGridInput(newValue, o.ValuePlaceholder, o.ValueLabel).OnChange(add(true))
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
}

// emptyGridInput is the placeholder cell of the trailing row. It is the
// saved rows' face-less input, so the next row looks like the one above it.
func emptyGridInput(value *ui.Signal[string], placeholder, label string) ui.Element {
	return GridInput(value).Placeholder(placeholder).Label(label).Style(s.Width(s.Fill), s.MinWidth(0))
}

// emptyGridPlaceholder is the trailing row's read-only cell. It uses the same
// small type and vertical centering as emptyGridInput, so a Description
// placeholder lines up with Key and Value without becoming an input that adds
// a row.
func emptyGridPlaceholder(text string) ui.Element {
	c := ui.Current()
	return ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, ui.Untrack(c.Theme).Space(GridCellPadding)), s.Align(s.Center)).Children(func() {
		Small(text).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}

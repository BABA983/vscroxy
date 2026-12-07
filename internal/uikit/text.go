package uikit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Text roles. A screen says what a piece of text is and the role decides its
// size, weight and color; layout (Grow, SingleLine, Tooltip…) goes in the
// element's Style as usual. Data in a role's size is Font(FontMono) on top of
// it. Each takes a string, or a function, signal or memo of one, which the
// text follows.

// Heading titles a dialog, a pane or the request an inspector shows.
func Heading[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(Scaled(TextTitle)), style.FontWeight(style.Weight(WeightMedium)), style.LineHeight(LineTitle))
}

// Display titles a first-run guide or a command palette: the one line a
// person reads before anything else on the surface.
func Display[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(Scaled(TextDisplay)), style.FontWeight(style.Weight(WeightMedium)), style.LineHeight(LineDisplay))
}

// Body is ordinary reading text. It keeps the color around it, so it reads
// right inside buttons and selected rows. Its 13/20 leading is the desktop
// scale's; controls and table cells still fit their fixed heights.
func Body[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(Scaled(TextBody)), style.LineHeight(LineBody))
}

// BodyStrong is body text that must stand out from the lines around it: the
// lead of a group or the value a row is about. It is 13 at weight 500.
func BodyStrong[V ui.StringValue](s V) ui.Element {
	return Body(s).Style(style.FontWeight(style.Weight(WeightMedium)))
}

// Small is secondary interface text: a popover description, a field hint or
// a second line in a menu. It is smaller than a body but still prose.
func Small[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(Scaled(TextSmall)), style.LineHeight(LineSmall))
}

// Prose is body text that reads as a paragraph, with the leading long
// sentences and CJK need. Body is already 13/20; prose adds a little more.
func Prose[V ui.StringValue](s V) ui.Element {
	return Body(s).Style(style.LineHeight(LineProse))
}

// Mono is wire data: a URL, a header value, a path, a number. Monospace is
// never used for a label a person reads as interface.
func Mono[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.Font(FontMono), style.FontSize(Scaled(TextData)))
}

// DataBody is wire data at body size: a header value, a path, a field's
// monospace text. A sentence about the data is Body.
func DataBody[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.Font(FontMono), style.FontSize(Scaled(TextBody)), style.LineHeight(LineBody))
}

// DataMeta is wire data at the meta size: a count, a size or a cell in a dense
// table that is data rather than prose.
func DataMeta[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.Font(FontMono), style.FontSize(Scaled(TextMeta)), style.LineHeight(LineMeta))
}

// Hint explains: a sentence under a control or in an empty pane. It is the
// small prose role, so it carries the looser leading Chinese and long English
// sentences need without taking a body line's height.
func Hint[V ui.StringValue](s V) ui.Element {
	return Small(s).Style(style.LineHeight(LineProse), style.TextColor(style.Palette.TextMuted))
}

// Caption is a fact set in the body's color, at the meta size: a line that
// belongs with the text around it rather than reading as a note on it.
func Caption[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(Scaled(TextMeta)), style.LineHeight(LineMeta))
}

// Meta is a secondary fact: a count, a timestamp, a size. Tabular figures
// keep changing numbers from shifting the text around them.
func Meta[V ui.StringValue](s V) ui.Element {
	return ui.Text(s).Style(style.FontSize(Scaled(TextMeta)), style.LineHeight(LineMeta), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted))
}

// Label names a field or a group of them.
func Label[V ui.StringValue](s V) ui.Element {
	return Meta(s).Style(style.FontWeight(style.Weight(WeightMedium)))
}

// ErrorText is an error sentence no field can carry: the failure a page or a
// pane reports where there is no control to mark. A field's own error goes
// through FormRow, which binds it to the control.
func ErrorText[V ui.StringValue](s V) ui.Element {
	return Small(s).Style(style.TextColor(style.Palette.Danger))
}

// Code is wire data that runs over several lines: a header block, a raw
// message, a snippet a person copies. Monospace is for data only; a sentence
// about the data is Hint.
func Code[V ui.StringValue](s V) ui.Element {
	return Mono(s).Style(style.LineHeight(LineSmall))
}

package uikit

// Sizes only these components use: a pane header's monospace line, the
// response cards and their waterfall, the activity sparkline, a list's marker
// box, a switch's track, a tall form's label column and the slack a settings
// label is measured with.
const (
	responseMetaLine = 14
	// The response cards are as wide as Postman's: the status, the time, the
	// size and the network facts each need their own width, and the window
	// clamps them.
	statusCardWidth   = 280
	timeCardWidth     = 400
	sizeCardWidth     = 260
	networkCardWidth  = 320
	cardHeaderHeight  = 20
	detailRowHeight   = 22
	detailIndent      = 22 // a detail row lines up under the header's title
	detailKeyWidth    = 112
	statusPillPadY    = 2
	statusPillPadX    = 6
	statusMeaningLine = 18
	// The time card's waterfall: fixed name and value columns, a bar of 8 in
	// each 22-point row, and a track that keeps room for a staircase.
	waterfallRowHeight = 22
	waterfallBarHeight = 8
	waterfallBarRadius = 2
	waterfallLabel     = 132
	waterfallValue     = 64
	sparklineWidth     = 56
	sparklineHeight    = 14
	rowMarkerBox       = 4
	formTallLabelWidth = 96
	switchHeight       = 20
	settingsLabelSlack = 4
)

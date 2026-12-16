package uikit

import (
	"reflect"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// P is the palette as colors that follow the window's theme as they paint:
// each role is Light's color in a light window and Dark's in a dark one,
// so a style holding P.Muted needs no binding to change with the theme.
// Concrete colors of one theme stay Light and Dark, for blending.
var P = adaptivePalette(Light, Dark)

// adaptivePalette pairs every color of light with dark's for the same role.
func adaptivePalette(light, dark Palette) Palette {
	var p Palette
	lv, dv, pv := reflect.ValueOf(light), reflect.ValueOf(dark), reflect.ValueOf(&p).Elem()
	for i := range pv.NumField() {
		l, d := lv.Field(i).Interface().(s.Color), dv.Field(i).Interface().(s.Color)
		pv.Field(i).Set(reflect.ValueOf(s.LightDark(l, d)))
	}
	return p
}

// Bool reads a BoolValue: a bool, or a function, signal or memo of one.
// Read in a binding, it follows the value.
func Bool[V ui.BoolValue](v V) func() bool {
	switch x := any(v).(type) {
	case func() bool:
		return x
	case *ui.Signal[bool]:
		return x.Get
	case *ui.Memo[bool]:
		return x.Get
	case *ui.Async[bool]:
		return x.Get
	}
	b := reflect.ValueOf(v).Bool()
	return func() bool { return b }
}

// paintBool keeps a custom drawing current without watching a literal.
func paintBool[V ui.BoolValue](el ui.Element, v V) func() bool {
	read := Bool(v)
	if reflect.ValueOf(v).Kind() == reflect.Bool {
		return read
	}
	var current bool
	ui.Watch(read, func(value, _ bool) {
		current = value
		el.Repaint()
	})
	return func() bool { return current }
}

// String reads a StringValue as Bool reads a BoolValue.
func String[V ui.StringValue](v V) func() string {
	switch x := any(v).(type) {
	case func() string:
		return x
	case *ui.Signal[string]:
		return x.Get
	case *ui.Memo[string]:
		return x.Get
	}
	str := reflect.ValueOf(v).String()
	return func() string { return str }
}

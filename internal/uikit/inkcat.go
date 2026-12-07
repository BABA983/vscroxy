package uikit

import (
	"math"
	"reflect"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// InkFinish is how long the flourish lasts once an InkCat finishes: a band
// of iridescent light sweeps across the ink while Iridescence washes the
// card, and both are gone by its end.
const InkFinish = 1500 * time.Millisecond

// InkCat is the app icon's cat filling with ink: level is how full it is,
// from 0 to 1, and the ink pours in, settles and ripples on the way. When
// finished turns true, a band of iridescent light sweeps across the cat
// over InkFinish. The cat stands on the surface itself, in the theme's ink:
// black on Light, white on Dark. With the desktop asking for less motion
// the ink stands still at its level and the sweep does not run. level and
// finished are values or bindings the cat follows.
func InkCat[L ui.FloatValue, F ui.BoolValue](size float32, level L, finished F) ui.Element {
	full := floatOf(level)
	shown := ui.AnimateTo(func() float32 { return min(max(full(), 0), 1) },
		ui.Animation{Spring: ui.SpringOptions{Duration: 900 * time.Millisecond}})
	sweep := finishProgress(Bool(finished))
	box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Role(ui.RoleImage)
	// Draw follows no signal: paint the cat again as either value moves.
	ui.Effect(func() {
		shown.Get()
		sweep.Get()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		seconds, swept := float32(0), sweep.Peek()
		if !p.Preferences().ReduceMotion {
			seconds = float32(p.Now().UnixMilli()%600_000) / 1000
			p.AnimationFrame()
		} else {
			swept = 0
		}
		paintInkCat(p, r, Colors(p.Theme()), shown.Peek(), swept, seconds)
	})
	return box
}

// floatOf reads a FloatValue as Bool reads a BoolValue.
func floatOf[V ui.FloatValue](v V) func() float32 {
	switch x := any(v).(type) {
	case func() float64:
		return func() float32 { return float32(x()) }
	case *ui.Signal[float64]:
		return func() float32 { return float32(x.Get()) }
	case *ui.Memo[float64]:
		return func() float32 { return float32(x.Get()) }
	case *ui.Async[float64]:
		return func() float32 { return float32(x.Get()) }
	}
	f := float32(reflect.ValueOf(v).Convert(reflect.TypeFor[float64]()).Float())
	return func() float32 { return f }
}

// finishProgress runs from 0 to 1 over InkFinish once finished turns true,
// and goes back to 0 at once when it turns false. A value finished from the
// start rests at 1, where the sweep does not show.
func finishProgress(finished func() bool) *ui.Animated {
	start := float32(0)
	if ui.Untrack(finished) {
		start = 1
	}
	x := ui.NewAnimated(start, ui.Animation{Duration: InkFinish, Ease: ui.Linear})
	ui.Watch(finished, func(on, _ bool) {
		if on {
			x.Set(1)
		} else {
			x.Jump(0)
		}
	})
	return x
}

// Iridescence washes e's dialog with a holographic bloom once on turns
// true: pastel light spreads from the cat over the whole card, then fades
// over InkFinish. e is the content of a Modal, so the card is e grown by
// DialogPadding; the bloom starts where an InkCat at the top of e sits. on is
// a bool or a binding.
func Iridescence[O ui.BoolValue](e ui.Element, on O) ui.Element {
	bloom := finishProgress(Bool(on))
	ui.Effect(func() {
		bloom.Get()
		e.Repaint()
	})
	return e.Draw(func(p *ui.Painter, r ui.Rect) {
		progress := bloom.Peek()
		if progress <= 0 || progress >= 1 || p.Preferences().ReduceMotion {
			return
		}
		dark := float32(0)
		if p.Theme().Dark {
			dark = 1
		}
		card := ui.Rect{X: r.X - DialogPadding, Y: r.Y - DialogPadding, W: r.W + 2*DialogPadding, H: r.H + 2*DialogPadding}
		bloomShader.Draw(p, card, shader.Options{Radius: RadiusDialog, Uniforms: map[string]any{
			"Progress": progress, "Dark": dark, "Time": float32(p.Now().UnixMilli()%600_000) / 1000,
		}})
		p.AnimationFrame()
	})
}

// bloomShader is Iridescence's light: hues that turn around the cat in
// pastel, spreading out as a ring with a soft front and fading as it goes.
var bloomShader = shader.MustCompile(`package main

var Progress float
var Dark float
var Time float

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	d := (pos - vec2(size.x*0.5, size.y*0.36)) / size.x
	dist := length(d)
	reach := 0.12 + Progress*1.1
	inside := smoothstep(reach, reach-0.3, dist)
	rise := smoothstep(0.0, 0.18, Progress)
	fall := 1.0 - smoothstep(0.35, 1.0, Progress)
	a := inside * rise * fall * mix(0.9, 0.5, Dark)

	hue := d.x*0.55 - d.y*0.75 + Progress*0.25 + Time*0.05
	col := 0.5 + 0.5*cos(6.28318*(vec3(hue)+vec3(0.0, 0.33, 0.67)))
	col = mix(col, vec3(1), mix(0.55, 0.15, Dark)) * mix(1.0, 0.7, Dark)
	return vec4(col*a, a)
}
`)

// inkShader fills the cat. Level is the ink's height as a share of the cat's
// box; its surface waves most when half full and stills at either end. While
// it fills, a stream pours into the head and rings the surface where it lands.
// Inside, the ink drifts in slow swirls, a little blue as fountain-pen ink is,
// with a sheen just under the surface. Sweep moves a band of foil light from
// left to right across the ink as it runs from 0 to 1.
var inkShader = shader.MustCompile(`package main

var Time float
var Level float
var Sweep float
var Ink vec4
var Empty vec4

func hash(p vec2) float {
	return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453)
}

func noise(p vec2) float {
	i := floor(p)
	f := fract(p)
	u := f * f * (3.0 - 2.0*f)
	a := hash(i)
	b := hash(i + vec2(1, 0))
	c := hash(i + vec2(0, 1))
	d := hash(i + vec2(1, 1))
	return mix(mix(a, b, u.x), mix(c, d, u.x), u.y)
}

func Fragment(dst vec4, pos vec2) vec4 {
	size := rectSize()
	uv := pos / size
	level := clamp(Level, 0.0, 1.0)
	filling := step(0.002, level) * step(level, 0.995)
	pour := 0.51 + 0.006*sin(uv.y*23.0+Time*7.0)

	calm := 0.028*sin(3.14159*level) + 0.003
	land := abs(uv.x - pour)
	rings := sin(land*70.0-Time*11.0) * exp(-land*14.0) * 0.5 * filling
	wave := sin(uv.x*9.0+Time*2.2)*0.6 + sin(uv.x*17.0-Time*3.1)*0.3 + (noise(vec2(uv.x*6.0, Time*0.7))-0.5)*0.8
	surface := 1.0 - level + calm*(wave+rings)

	edge := 1.2 / size.y
	inside := smoothstep(surface-edge, surface+edge, uv.y)
	stream := (1.0 - smoothstep(0.008, 0.008+1.2/size.x, abs(uv.x-pour))) * step(uv.y, surface) * step(0.45, uv.y) * filling
	inked := max(inside, stream)

	q := vec2(uv.x*3.5, uv.y*3.5-Time*0.18)
	warp := vec2(noise(q*1.7+vec2(Time*0.3, 0)), noise(q*1.3-vec2(0, Time*0.2)))
	swirl := noise(q + warp*1.6)
	tone := mix(Ink.rgb, Ink.rgb+(vec3(0.05, 0.07, 0.16)*sign(0.5-Ink.r)), swirl*swirl)

	below := uv.y - surface
	sheen := exp(-below*below/0.00025) * 0.12 * step(0.0, below) * step(0.01, level)
	color := mix(Empty.rgb, tone+vec3(sheen), inked)

	run := step(0.0001, Sweep) * step(Sweep, 0.9999)
	glow := sin(3.14159 * Sweep)
	across := uv.x*0.8 + (1.0-uv.y)*0.35
	at := -0.25 + Sweep*1.6
	band := exp(-(across-at)*(across-at)/0.006)
	hue := uv.x*0.9 - uv.y*0.6 + Sweep*0.8
	foil := 0.62 + 0.38*cos(6.28318*(vec3(hue)+vec3(0.0, 0.33, 0.67)))
	color = mix(color, foil, inked*run*clamp(glow*0.28+band*0.95, 0.0, 1.0))
	return vec4(color, 1)
}
`)

// paintInkCat draws the cat filled to level and its eyes into r, a square,
// from the icon's 1024-unit drawing, in the palette's ink over its surface.
func paintInkCat(p *ui.Painter, r ui.Rect, pal *Palette, level, sweep, seconds float32) {
	s := min(r.W, r.H) / 1024
	at := func(x, y float32) (float32, float32) { return r.X + x*s, r.Y + y*s }
	ink, white := pal.Foreground, pal.Background
	p.Clip(r, 0, func() {
		inkShader.FillPath(p, catPath(at), shader.Options{Uniforms: map[string]any{
			"Time": seconds, "Level": level, "Sweep": sweep, "Ink": ink, "Empty": white.Mix(ink, 0.13),
		}})
		// Both eyes look up at the tail, as the icon's do.
		for _, eye := range [2]struct{ cx, cy, rx, ry, turn, px, py, prx, pry, gx, gy float32 }{
			{322, 842, 160, 122, -15, 414, 800, 31, 84, 405, 762},
			{706, 798, 144, 128, -18, 778, 744, 31, 82, 769, 706},
		} {
			lid := ellipsePath(at, eye.cx, eye.cy, eye.rx, eye.ry, eye.turn)
			p.FillPath(lid, white)
			p.ClipPath(lid, func() {
				p.FillPath(ellipsePath(at, eye.px, eye.py, eye.prx, eye.pry, 8), ink)
				p.FillPath(ellipsePath(at, eye.gx, eye.gy, 9, 14, 8), white)
			})
		}
	})
}

// catPath is the icon's head, ears and tail in one silhouette.
func catPath(at func(x, y float32) (float32, float32)) *ui.Path {
	var path ui.Path
	move := func(x, y float32) { path.MoveTo(at(x, y)) }
	curve := func(a, b, c, d, e, f float32) {
		x1, y1 := at(a, b)
		x2, y2 := at(c, d)
		x3, y3 := at(e, f)
		path.CubeTo(x1, y1, x2, y2, x3, y3)
	}
	// The tail: thin at the base, thick at the hook, like a question mark.
	move(853, 584)
	curve(880, 500, 892, 400, 866, 294)
	curve(848, 232, 808, 188, 768, 188)
	curve(735, 188, 712, 205, 706, 229)
	curve(700, 262, 672, 284, 641, 282)
	curve(600, 280, 578, 245, 578, 204)
	curve(578, 120, 670, 56, 776, 56)
	curve(900, 56, 1004, 200, 1004, 351)
	curve(1004, 480, 975, 640, 935, 765)
	path.LineTo(at(880, 720))
	path.Close()
	// The head and ears.
	move(8, 1032)
	curve(14, 900, 34, 770, 66, 650)
	curve(80, 597, 82, 530, 94, 494)
	curve(100, 482, 112, 482, 124, 488)
	curve(190, 520, 252, 566, 306, 616)
	curve(400, 578, 520, 562, 617, 581)
	curve(664, 528, 716, 474, 772, 444)
	curve(786, 436, 798, 440, 804, 454)
	curve(826, 496, 842, 540, 853, 584)
	curve(880, 640, 915, 700, 931, 760)
	curve(975, 850, 1000, 940, 1010, 1032)
	path.Close()
	return &path
}

// ellipsePath is an ellipse turned by turn degrees, in four cubic arcs.
func ellipsePath(at func(x, y float32) (float32, float32), cx, cy, rx, ry, turn float32) *ui.Path {
	const k = 0.5522848 // a quarter circle's control distance
	sin, cos := math.Sincos(float64(turn) * math.Pi / 180)
	pt := func(x, y float32) (float32, float32) {
		return at(cx+x*float32(cos)-y*float32(sin), cy+x*float32(sin)+y*float32(cos))
	}
	var path ui.Path
	path.MoveTo(pt(rx, 0))
	quads := [4][6]float32{
		{rx, k * ry, k * rx, ry, 0, ry},
		{-k * rx, ry, -rx, k * ry, -rx, 0},
		{-rx, -k * ry, -k * rx, -ry, 0, -ry},
		{k * rx, -ry, rx, -k * ry, rx, 0},
	}
	for _, q := range quads {
		x1, y1 := pt(q[0], q[1])
		x2, y2 := pt(q[2], q[3])
		x3, y3 := pt(q[4], q[5])
		path.CubeTo(x1, y1, x2, y2, x3, y3)
	}
	path.Close()
	return &path
}

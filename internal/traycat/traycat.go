// Package traycat draws the menu bar cat: the full cat with its tail, as the
// approved prototype draws it (tray-tail.html). The prototype's geometry,
// timings and amplitudes are the specification; this package only rasterizes
// them, so every frame is reproducible from cat.svg and Go code.
package traycat

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
	"text/template"

	"github.com/egoist/mygo/ui"
)

// Size is the icon at Retina menu bar pixels: 21 by 19 points, the size the
// prototype shows in a 22-point menu bar. MyGo scales it to 18 points tall.
var Size = image.Point{X: 42, Y: 38}

//go:embed cat.svg
var catSVG string

var catTemplate = template.Must(template.New("cat").Parse(catSVG))

// Impulse is one flick of the tail. At is when it starts and Amp how far the
// tip moves, in the prototype's units; Weights is how much of it each joint
// takes.
type Impulse struct {
	At      float64
	Amp     float64
	Weights [9]float64
}

// TipWeights whips the upper tail, strongest at the tip: the prototype's
// TIP_W. A flick from rest.
var TipWeights = [9]float64{0, 0, .08, .2, .4, .6, .8, 1, 1}

// AllWeights moves the whole tail, for the breakpoint's follow-through: the
// prototype's ALL_W.
var AllWeights = [9]float64{.5, .5, .5, .5, .5, .5, .5, .5, .5}

// Frame is one drawing. Times are seconds; the tail's impulses and T share an
// epoch, so a frame can be drawn at any moment of a reaction.
type Frame struct {
	T        float64
	Impulses []Impulse
	// Body is the pose about the bottom center, as the prototype's
	// bodyPose: y offset, x scale, y scale. Zero is standing still.
	Body [3]float64
	// Dilation is how wide the pupils are: 0 is a slit, 1 wide open.
	Dilation float64
	// Closed draws the sleeping eyes.
	Closed bool
}

// Renderer draws frames. It keeps the eyes' gaze between frames, as the
// prototype's eye() follows the tail tip a frame behind. It is not safe for
// concurrent use; the app draws from the main thread.
type Renderer struct {
	gaze    [2][2]float64
	gazeSet [2]bool
}

// NewRenderer returns a renderer whose eyes start looking at the tail.
func NewRenderer() *Renderer { return &Renderer{} }

// PNG renders frame at the pixel size of Size (or bigger for a preview) as a
// template image: RGB is the ink (black for macOS, which tints it; black or
// white for Windows and Linux) and the eye holes and highlights are
// transparent.
func (r *Renderer) PNG(f Frame, size image.Point, ink color.RGBA) ([]byte, error) {
	data, err := r.svg(f, size)
	if err != nil {
		return nil, err
	}
	doc, err := ui.ParseSVG(data)
	if err != nil {
		return nil, err
	}
	img := doc.Image(size.X, size.Y, nil)
	out := image.NewRGBA(img.Bounds())
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			// The rendered pixel is black ink over transparency. Composed on
			// white, its luminance is ink plus what the alpha lets through;
			// the template's alpha is the ink's coverage. White holes and
			// highlights, and their antialiased edges, become transparent.
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			lum := (299*float64(r16) + 587*float64(g16) + 114*float64(b16)) / 1000
			mask := 65535 - (lum + (65535 - float64(a16)))
			m := uint32(max(0, min(65535, mask)))
			a := uint8(m * 255 / 65535)
			out.SetRGBA(x, y, color.RGBA{
				R: uint8(uint32(ink.R) * m / 65535),
				G: uint8(uint32(ink.G) * m / 65535),
				B: uint8(uint32(ink.B) * m / 65535),
				A: a,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// svg fills cat.svg for one frame.
func (r *Renderer) svg(f Frame, size image.Point) ([]byte, error) {
	tip, tail := tailPath(f.T, f.Impulses)
	eyes := make([]eye, 0, 2)
	for i, e := range sockets {
		eye := eye{
			ID: e.id, CX: num(e.cx), CY: num(e.cy),
			RX: num(e.rx), RY: num(e.ry), Rot: num(e.rot),
		}
		if !f.Closed {
			open := 1 + 0.07*f.Dilation
			erx, ery := e.rx*(1+0.03*f.Dilation), e.ry*open
			eye.RX, eye.RY = num(erx), num(ery)
			prx, pry := lerp(e.slitW, e.wideW, f.Dilation), lerp(e.slitH, e.wideH, f.Dilation)
			// The gaze points at the tail tip, pushed to the farthest point
			// that keeps a rim of white around the pupil.
			angle := -e.rot * math.Pi / 180
			vx, vy := tip[0]-e.cx, tip[1]-e.cy
			lx := vx*math.Cos(angle) - vy*math.Sin(angle)
			ly := vx*math.Sin(angle) + vy*math.Cos(angle)
			m := math.Hypot(lx, ly)
			if m == 0 {
				m = 1
			}
			ax, ay := math.Max(0, erx-prx-6), math.Max(0, ery-pry+14)
			k := 1.0
			if ax > 0 || ay > 0 {
				k = 1 / math.Sqrt(sq(lx/m/ax)+sq(ly/m/ay)+1e-9)
			}
			ox, oy := lx/m*k, ly/m*k
			if r.gazeSet[i] && !still(f) {
				// A frame behind, as the prototype's eye() follows.
				r.gaze[i][0] += (ox - r.gaze[i][0]) * .6
				r.gaze[i][1] += (oy - r.gaze[i][1]) * .6
			} else {
				// A still image looks straight at the tail.
				r.gaze[i][0], r.gaze[i][1] = ox, oy
				r.gazeSet[i] = true
			}
			ox, oy = r.gaze[i][0], r.gaze[i][1]
			back := e.rot * math.Pi / 180
			px := e.cx + ox*math.Cos(back) - oy*math.Sin(back)
			py := e.cy + ox*math.Sin(back) + oy*math.Cos(back)
			hr := lerp(10, 22, f.Dilation)
			eye.PX, eye.PY = num(px), num(py)
			eye.PRX, eye.PRY = num(prx), num(pry)
			eye.PupilRot = num(lerp(8, 0, f.Dilation))
			eye.HX = num(px - prx*lerp(.3, .38, f.Dilation))
			eye.HY = num(py - pry*lerp(.45, .4, f.Dilation))
			eye.HRX, eye.HRY = num(hr), num(hr*lerp(1.5, 1, f.Dilation))
		}
		eyes = append(eyes, eye)
	}
	var buf bytes.Buffer
	err := catTemplate.Execute(&buf, struct {
		Width, Height          int
		Body                   string
		Tail, TipX, TipY, TipR string
		Closed                 bool
		Eyes                   []eye
	}{
		Width: size.X, Height: size.Y,
		Body:   bodyTransform(f.Body),
		Tail:   tail,
		TipX:   num(tip[0]),
		TipY:   num(tip[1]),
		TipR:   num(tailWidth[len(tailWidth)-1] / 2),
		Closed: f.Closed,
		Eyes:   eyes,
	})
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type eye struct {
	ID, CX, CY, RX, RY, Rot    string
	PX, PY, PRX, PRY, PupilRot string
	HX, HY, HRX, HRY           string
}

type socket struct {
	id                         string
	cx, cy, rx, ry, rot        float64
	slitW, slitH, wideW, wideH float64
}

var sockets = []socket{
	{id: "l", cx: 322, cy: 842, rx: 160, ry: 122, rot: -15, slitW: 30, slitH: 84, wideW: 84, wideH: 90},
	{id: "r", cx: 706, cy: 798, rx: 144, ry: 128, rot: -18, slitW: 30, slitH: 82, wideW: 80, wideH: 94},
}

// The tail as a chain of joints, base (hidden behind the head) to hook, and
// each joint's width, from the prototype.
var (
	joints    = [10][2]float64{{890, 760}, {900, 600}, {915, 450}, {915, 320}, {885, 205}, {820, 125}, {740, 105}, {670, 135}, {640, 200}, {650, 250}}
	tailWidth = []float64{50, 70, 95, 120, 130, 130, 125, 115, 105, 100}
)

const jointLag = 0.035 // seconds per joint: the base leads, the tip trails

// tailPath is the prototype's tailPath: impulses bend each joint, the base
// first, and the outline follows the widths.
func tailPath(t float64, impulses []Impulse) ([2]float64, string) {
	n := len(joints) - 1
	bend := make([]float64, n)
	for _, p := range impulses {
		for i := 0; i < n; i++ {
			bend[i] += p.Amp * p.Weights[i] * snap(t-p.At-float64(i)*jointLag)
		}
	}
	x, y := joints[0][0], joints[0][1]
	acc := 0.0
	points := make([][2]float64, 1, n+1)
	points[0] = [2]float64{x, y}
	for i := 0; i < n; i++ {
		acc += bend[i]
		dx, dy := joints[i+1][0]-joints[i][0], joints[i+1][1]-joints[i][1]
		angle := math.Atan2(dy, dx) + acc
		length := math.Hypot(dx, dy)
		x += length * math.Cos(angle)
		y += length * math.Sin(angle)
		points = append(points, [2]float64{x, y})
	}
	left, right := make([][2]float64, 0, n+1), make([][2]float64, 0, n+1)
	for k := 0; k <= n; k++ {
		a := points[max(0, k-1)]
		b := points[min(n, k+1)]
		nx, ny := -(b[1] - a[1]), b[0]-a[0]
		m := math.Hypot(nx, ny)
		if m == 0 {
			m = 1
		}
		nx, ny = nx/m, ny/m
		left = append(left, [2]float64{points[k][0] + nx*tailWidth[k]/2, points[k][1] + ny*tailWidth[k]/2})
		right = append(right, [2]float64{points[k][0] - nx*tailWidth[k]/2, points[k][1] - ny*tailWidth[k]/2})
	}
	// The outline runs down the left, across the tip, and back up the right.
	var d strings.Builder
	d.WriteString("M" + point(left[0]))
	d.WriteString(curve(left))
	rev := make([][2]float64, len(right))
	for i := range right {
		rev[i] = right[len(right)-1-i]
	}
	d.WriteString("L" + point(rev[0]))
	d.WriteString(curve(rev))
	d.WriteString("Z")
	return points[n], d.String()
}

// snap is the prototype's flick: a snap, an overshoot, and a settle over
// about eight frames.
func snap(t float64) float64 {
	if t < 0 {
		return 0
	}
	return math.Exp(-t/0.32) * math.Sin(2*math.Pi*t/0.6)
}

// curve joins points with quadratic segments through their midpoints, as the
// prototype's curve().
func curve(points [][2]float64) string {
	var d strings.Builder
	for i := 1; i < len(points)-1; i++ {
		mx, my := (points[i][0]+points[i+1][0])/2, (points[i][1]+points[i+1][1])/2
		d.WriteString("Q" + num(points[i][0]) + " " + num(points[i][1]) + " " + num(mx) + " " + num(my))
	}
	d.WriteString("L" + point(points[len(points)-1]))
	return d.String()
}

func point(p [2]float64) string { return num(p[0]) + " " + num(p[1]) }

// bodyTransform is the prototype's crouch, pounce and landing: a scale about
// the bottom center, then the pose's y offset.
func bodyTransform(body [3]float64) string {
	y, sx, sy := body[0], body[1], body[2]
	if sx == 0 || sy == 0 {
		sx, sy = 1, 1
	}
	return "translate(" + num(520*(1-sx)) + " " + num(1060*(1-sy)+y) + ") scale(" + num(sx) + " " + num(sy) + ")"
}

// BodyPose is the prototype's bodyPose for a breakpoint, elapsed seconds
// after the pause: crouch, hold, spring, pounce, land, settle, then hold the
// catch. A still image (animation off, or Reduce Motion) holds the catch.
func BodyPose(elapsed float64) [3]float64 {
	t := elapsed
	switch {
	case t < 0.33:
		k := math.Min(1, t/0.33)
		return [3]float64{90 * k, 1 + 0.08*k, 1 - 0.1*k}
	case t < 0.66:
		return [3]float64{90, 1.08, 0.9}
	case t < 0.75:
		return [3]float64{120, 1.12, 1.18}
	case t < 0.84:
		return [3]float64{110, 1.2, 1.2}
	case t < 0.92:
		return [3]float64{45, 1.15, 1.1}
	case t < 1.0:
		return [3]float64{30, 1.1, 1.1}
	}
	return [3]float64{30, 1.1, 1.1}
}

// still reports a frame with nothing moving, whose eyes look straight at the
// tail tip rather than following it.
func still(f Frame) bool {
	for _, p := range f.Impulses {
		if f.T-p.At < 2 {
			return false
		}
	}
	return true
}

func sq(v float64) float64         { return v * v }
func lerp(a, b, k float64) float64 { return a + (b-a)*k }
func num(v float64) string         { return strconv.FormatFloat(v, 'f', 1, 64) }

// Command tray-cat draws the menu bar cat's frames as PNGs, the same frames
// the app rasterizes at runtime from internal/traycat. It is for reviewing
// the icon, and for the still images the icon's instructions mention; the app
// embeds no PNGs.
//
//	go run ./scripts/tray-cat -out /tmp/tray-cat
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	"github.com/baba983/vscroxy/internal/traycat"
)

func main() {
	out := flag.String("out", "", "directory for the PNGs (required)")
	scale := flag.Int("scale", 2, "pixels per menu bar point of the previews")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "tray-cat: -out is required")
		os.Exit(2)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "tray-cat:", err)
		os.Exit(1)
	}
	ink := color.RGBA{A: 255}
	size := image.Point{X: traycat.Size.X * *scale, Y: traycat.Size.Y * *scale}
	renderer := traycat.NewRenderer()
	save := func(name string, f traycat.Frame) {
		data, err := renderer.PNG(f, size, ink)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tray-cat:", name, err)
			os.Exit(1)
		}
		path := filepath.Join(*out, name+".png")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "tray-cat:", err)
			os.Exit(1)
		}
		fmt.Printf("%s %d bytes\n", path, len(data))
	}
	save("still-stopped", traycat.Frame{Closed: true})
	for _, d := range []float64{0, 0.2, 0.4, 0.6, 0.8, 1} {
		save(fmt.Sprintf("still-%02d", int(d*10)), traycat.Frame{Dilation: d})
	}
	save("still-hold", traycat.Frame{Dilation: 1, Body: traycat.BodyPose(9)})
	sheet(*out, "flick", renderer, size, ink, 12, func(t float64) traycat.Frame {
		return traycat.Frame{T: t, Dilation: 0.6, Impulses: []traycat.Impulse{{At: 0, Amp: .36, Weights: traycat.TipWeights}}}
	})
	sheet(*out, "pounce", renderer, size, ink, 12, func(t float64) traycat.Frame {
		return traycat.Frame{T: t, Dilation: 1, Body: traycat.BodyPose(t), Impulses: pounce()}
	})
}

// pounce is the breakpoint's two twitches and its follow-through, as the
// prototype's setState('breakpoint') flicks them; the sides alternate.
func pounce() []traycat.Impulse {
	return []traycat.Impulse{
		{At: 0, Amp: -.24, Weights: traycat.TipWeights},
		{At: .2, Amp: .24, Weights: traycat.TipWeights},
		{At: .8, Amp: -.16, Weights: traycat.AllWeights},
	}
}

// sheet draws frames at 1/12 second into one row, as a review strip.
func sheet(out, name string, renderer *traycat.Renderer, size image.Point, ink color.RGBA, frames int, frame func(float64) traycat.Frame) {
	strip := image.NewRGBA(image.Rect(0, 0, size.X*frames, size.Y))
	draw.Draw(strip, strip.Bounds(), image.Transparent, image.Point{}, draw.Src)
	for i := 0; i < frames; i++ {
		data, err := renderer.PNG(frame(float64(i)/12), size, ink)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tray-cat:", name, err)
			os.Exit(1)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			fmt.Fprintln(os.Stderr, "tray-cat:", name, err)
			os.Exit(1)
		}
		draw.Draw(strip, image.Rect(i*size.X, 0, (i+1)*size.X, size.Y), img, image.Point{}, draw.Over)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, strip); err != nil {
		fmt.Fprintln(os.Stderr, "tray-cat:", err)
		os.Exit(1)
	}
	file := filepath.Join(out, name+".png")
	if err := os.WriteFile(file, buf.Bytes(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "tray-cat:", err)
		os.Exit(1)
	}
	fmt.Printf("%s %d frames\n", file, frames)
}

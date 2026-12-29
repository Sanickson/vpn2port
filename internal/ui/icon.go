package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"fyne.io/fyne/v2"
)

var (
	gray   = color.NRGBA{140, 140, 140, 255}
	green  = color.NRGBA{46, 160, 67, 255}
	orange = color.NRGBA{219, 147, 24, 255}
	red    = color.NRGBA{207, 54, 54, 255}
)

// icon рисует значок: кольцо с точкой («порт») цветом состояния.
func icon(name string, c color.NRGBA) fyne.Resource {
	const size = 64
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			d := math.Hypot(float64(x)+0.5-size/2, float64(y)+0.5-size/2)
			// покрытие кольца и точки с плавным краем
			a := max(min(29-d, d-19, 1), min(11-d, 1), 0)
			img.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, uint8(a * 255)})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return fyne.NewStaticResource(name+".png", b.Bytes())
}

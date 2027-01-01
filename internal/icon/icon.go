// Package icon рисует значок программы без оконной библиотеки: он нужен и фону, и окну.
package icon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

var (
	Gray   = color.NRGBA{140, 140, 140, 255}
	Green  = color.NRGBA{46, 160, 67, 255}
	Orange = color.NRGBA{219, 147, 24, 255}
	Red    = color.NRGBA{207, 54, 54, 255}
)

const size = 64

// PNG это кольцо с точкой («порт») цветом состояния.
func PNG(c color.NRGBA) []byte {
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
	return b.Bytes()
}

// Shape это значок пункта меню.
type Shape int

const (
	Dot    Shape = iota // обычный случай
	Arrows              // VPN включён и держат его только программы
)

// arrows это две встречные стрелки, как в строке VPN в окне; координаты в сетке 24x24.
var arrows = [][][2]float64{
	{{16, 3}, {21, 8}, {16, 13}, {16, 9.5}, {3, 9.5}, {3, 6.5}, {16, 6.5}},
	{{8, 11}, {8, 14.5}, {21, 14.5}, {21, 17.5}, {8, 17.5}, {8, 21}, {3, 16}},
}

// inside сообщает, закрашена ли точка (x, y) значка.
func (s Shape) inside(x, y float64) bool {
	if s != Arrows {
		return math.Hypot(x-size/2, y-size/2) <= 20
	}
	x, y = x*24/size, y*24/size
	for _, polygon := range arrows {
		in := false
		for i, a := range polygon {
			b := polygon[(i+1)%len(polygon)]
			if (a[1] > y) != (b[1] > y) && x < a[0]+(y-a[1])/(b[1]-a[1])*(b[0]-a[0]) {
				in = !in
			}
		}
		if in {
			return true
		}
	}
	return false
}

// Mark рисует значок пункта меню цветом состояния, со сглаживанием по 4x4 точкам.
func Mark(shape Shape, c color.NRGBA) []byte {
	const n = 4
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			hit := 0
			for i := range n * n {
				if shape.inside(float64(x)+(float64(i%n)+0.5)/n, float64(y)+(float64(i/n)+0.5)/n) {
					hit++
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, uint8(255 * hit / (n * n))})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// ICO это тот же значок для трея Windows: файл .ico с PNG внутри.
func ICO(c color.NRGBA) []byte { return WrapICO(PNG(c)) }

// WrapICO заворачивает PNG 64x64 в .ico.
func WrapICO(data []byte) []byte {
	var b bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&b, le, [3]uint16{0, 1, 1}) // заголовок: значок, одна картинка
	_ = binary.Write(&b, le, [4]uint8{size, size, 0, 0})
	_ = binary.Write(&b, le, [2]uint16{1, 32}) // плоскости, бит на точку
	_ = binary.Write(&b, le, [2]uint32{uint32(len(data)), 6 + 16})
	b.Write(data)
	return b.Bytes()
}

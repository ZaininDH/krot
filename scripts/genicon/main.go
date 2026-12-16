// Command genicon — иконка инсталлятора krot: глиф агента («кольцо с точкой»,
// internal/agent.Glyph) в фирменных цветах панели, все размеры Windows-иконки.
// Пропорции повторяют 16-пиксельный глиф: кольцо — 62.5%–75% радиуса, точка —
// 25%; больше 16 px рисуется с 4-кратным суперсэмплингом (гладкие края).
//
// Запуск: go run ./scripts/genicon > cmd/krot-setup/icon.ico
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
)

var (
	accent = color.RGBA{111, 143, 196, 255} // #6f8fc4 — акцент панели
	light  = color.RGBA{169, 186, 214, 255} // #a9bad6 — точка глифа
	clear  = color.RGBA{0, 0, 0, 0}
)

const ss = 4 // суперсэмплинг

// render — глиф размера n×n px.
func render(n int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	big := image.NewRGBA(image.Rect(0, 0, n*ss, n*ss))
	half := float64(n) * ss / 2
	ro := 0.75 * half  // внешний радиус кольца
	ri := 0.625 * half // внутренний
	dr := 0.25 * half  // точка
	ro2, ri2, dr2 := ro*ro, ri*ri, dr*dr
	for y := 0; y < n*ss; y++ {
		for x := 0; x < n*ss; x++ {
			dx, dy := float64(x)+0.5-half, float64(y)+0.5-half
			r2 := dx*dx + dy*dy
			switch {
			case r2 >= ri2 && r2 <= ro2:
				big.Set(x, y, accent)
			case r2 <= dr2:
				big.Set(x, y, light)
			default:
				big.Set(x, y, clear)
			}
		}
	}
	// box-даунсэмплинг с учётом альфы: цвет — средневзвешенный, альфа — доля
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a int
			for dy := 0; dy < ss; dy++ {
				for dx := 0; dx < ss; dx++ {
					c := big.RGBAAt(x*ss+dx, y*ss+dy)
					ca := int(c.A)
					r += int(c.R) * ca
					g += int(c.G) * ca
					b += int(c.B) * ca
					a += ca
				}
			}
			if a == 0 {
				img.Set(x, y, clear)
				continue
			}
			img.Set(x, y, color.RGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(a / (ss * ss))})
		}
	}
	return img
}

func main() {
	sizes := []int{16, 24, 32, 48, 64, 96, 128, 256}
	var blobs [][]byte
	for _, n := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, render(n)); err != nil {
			log.Fatal(err)
		}
		blobs = append(blobs, buf.Bytes())
	}
	out := new(bytes.Buffer)
	// ICONDIR: reserved, type(1), count
	binary.Write(out, binary.LittleEndian, uint16(0))
	binary.Write(out, binary.LittleEndian, uint16(1))
	binary.Write(out, binary.LittleEndian, uint16(len(sizes)))
	// ICONDIRENTRY на каждый размер + смещение данных
	offset := uint32(6 + 16*len(sizes))
	for i, n := range sizes {
		wh := uint8(n)
		if n >= 256 {
			wh = 0 // 0 означает 256
		}
		binary.Write(out, binary.LittleEndian, wh)            // ширина
		binary.Write(out, binary.LittleEndian, wh)            // высота
		binary.Write(out, binary.LittleEndian, uint8(0))      // палитра
		binary.Write(out, binary.LittleEndian, uint8(0))      // reserved
		binary.Write(out, binary.LittleEndian, uint16(1))     // planes
		binary.Write(out, binary.LittleEndian, uint16(32))    // bpp
		binary.Write(out, binary.LittleEndian, uint32(len(blobs[i])))
		binary.Write(out, binary.LittleEndian, offset)
		offset += uint32(len(blobs[i]))
	}
	for _, b := range blobs {
		out.Write(b)
	}
	if _, err := os.Stdout.Write(out.Bytes()); err != nil {
		log.Fatal(err)
	}
}
package agent

// Значок лотка. Рисуется здесь, а не в Windows-коде: пиксели и маска —
// обычные байты, и их можно проверить тестом. Лоток берёт pix для
// CreateDIBSection и mask для CreateBitmap.
//
// Фон обязан быть прозрачным: непрозрачная подложка в лотке Windows 11
// выглядит чёрным квадратом, и значок сливается с панелью.

import (
	"image"
	"image/color"
)

// IconSize: размер значка лотка. 16 px — стандарт Windows, больше рисовать
// нельзя: система сжимает и glyph теряет читаемость.
const IconSize = 16

// Акцент панели (тёмная база + фиолетовый) перенесён в значок: тот же сигнал,
// что и в интерфейсе.
// Акцент панели (нейтральная серая база, приглушённый стальной) перенесён в
// значок: тот же сигнал, что в интерфейсе. Насыщенный фиолетовый оператор
// назвал слишком ярким.
var (
	iconAccent = color.RGBA{111, 143, 196, 255}
	iconLight  = color.RGBA{169, 186, 214, 255}
	iconClear  = color.RGBA{0, 0, 0, 0}
)

// Glyph: значок — кольцо с точкой: читается и на 16 px, и в чёрном, и в
// светлом лотке, потому что фон прозрачный.
func Glyph() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, IconSize, IconSize))
	c := float64(IconSize-1) / 2
	for y := 0; y < IconSize; y++ {
		for x := 0; x < IconSize; x++ {
			dx, dy := float64(x)-c, float64(y)-c
			r2 := dx*dx + dy*dy
			switch {
			case r2 >= 25 && r2 <= 36:
				img.Set(x, y, iconAccent) // кольцо
			case r2 <= 4:
				img.Set(x, y, iconLight) // точка
			default:
				img.Set(x, y, iconClear)
			}
		}
	}
	return img
}

// IconPix: пиксели в порядке B,G,R,A — как просит CreateDIBSection
// (biSizeImage = w*h*4, строки сверху вниз при отрицательной высоте).
func IconPix(img image.Image) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			o := (y*w + x) * 4
			pix[o] = byte(b >> 8)
			pix[o+1] = byte(g >> 8)
			pix[o+2] = byte(r >> 8)
			pix[o+3] = byte(a >> 8)
		}
	}
	return pix
}

// IconMask: монокромная маска, где единица — прозрачный пиксель. Строки
// выравниваются по байту, биты идут от старшего — так packing у
// CreateBitmap и монохромного DIB.
func IconMask(img image.Image) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	row := (w + 7) / 8
	mask := make([]byte, row*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a>>8 == 0 {
				mask[y*row+x/8] |= 1 << (7 - uint(x%8))
			}
		}
	}
	return mask
}

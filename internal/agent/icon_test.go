package agent

import "testing"

// Значок лотка: фон обязан быть прозрачным. Непрозрачная подложка в лотке
// Windows — чёрный квадрат, значок не читается (проверено глазами на
// MeowPC: виден чёрный blob вместо значка).
func TestGlyphIsTransparentWithVisibleRing(t *testing.T) {
	img := Glyph()
	if b := img.Bounds(); b.Dx() != IconSize || b.Dy() != IconSize {
		t.Fatalf("размер %dx%d, нужно %d", b.Dx(), b.Dy(), IconSize)
	}
	c := IconSize / 2
	if _, _, _, a := img.At(0, 0).RGBA(); a>>8 != 0 {
		t.Fatalf("угол непрозрачный: a=%d", a>>8)
	}
	if r, g, b, a := img.At(c-6, c).RGBA(); a>>8 != 255 {
		t.Fatalf("кольцо слева от центра отсутствует: a=%d", a>>8)
	} else if !(b > r && b > g) {
		t.Fatalf("кольцо не акцентное (синеватое): r=%d g=%d b=%d", r>>8, g>>8, b>>8)
	}
	if r, g, b, _ := img.At(c, c).RGBA(); r < 190 || g < 150 || b < 200 {
		t.Fatalf("точка не светлая: r=%d g=%d b=%d", r>>8, g>>8, b>>8)
	}
}

// Порядок байтов для CreateDIBSection — B,G,R,A; маска — старший бит первым,
// единица = прозрачный пиксель.
func TestIconPixAndMaskLayout(t *testing.T) {
	img := Glyph()
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	pix := IconPix(img)
	if len(pix) != w*h*4 {
		t.Fatalf("pix %d байт, нужно %d", len(pix), w*h*4)
	}
	// угол: alpha 0
	if pix[3] != 0 {
		t.Fatalf("pix[3] = %d, нужен 0", pix[3])
	}
	// кольцо: цвет и alpha
	c := IconSize / 2
	o := (c*(w) + (c - 6)) * 4
	if pix[o+3] != 255 {
		t.Fatalf("кольцо: alpha %d", pix[o+3])
	}
	r, g, b, _ := img.At(c-6, c).RGBA()
	if pix[o] != byte(b>>8) || pix[o+1] != byte(g>>8) || pix[o+2] != byte(r>>8) {
		t.Fatalf("порядок не BGRA: pix=%x", pix[o:o+4])
	}
	mask := IconMask(img)
	row := (w + 7) / 8
	if len(mask) != row*h {
		t.Fatalf("маска %d байт, нужно %d", len(mask), row*h)
	}
	// первая строка целиком прозрачна → все биты маски равны 1
	for i := 0; i < row; i++ {
		if mask[i] != 0xFF {
			t.Fatalf("строка 0: mask[%d] = %08b, нужен FF", i, mask[i])
		}
	}
	// пиксель кольца (x = c-6) лежит в бите 7-(c-6)%8 первого байта строки c
	bit := 7 - uint((c-6)%8)
	if mask[c*row]&(1<<bit) != 0 {
		t.Fatalf("пиксель кольца помечен прозрачным: mask[%d] = %08b", c*row, mask[c*row])
	}
}

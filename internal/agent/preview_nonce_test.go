// Guard: запрос снимка несёт номер. Лоток сравнивает номер со своей отметкой,
// и повторный запрос того же режима и пути исполняется, а не пропускается
// (проверено: второй «popup …» лоток пропустил, потому что содержимое флага
// совпало с отметкой).
package agent

import "testing"

func TestPreviewNonceRoundTrip(t *testing.T) {
	flag := PreviewFlagRun("menu", "C:\\x\\y.png", "123")
	if n := ParsePreviewNonce(flag); n != "123" {
		t.Fatalf("номер = %q, ожидается 123", n)
	}
	if mode, out := ParsePreviewFlag(flag); mode != "menu" || out != "C:\\x\\y.png" {
		t.Fatalf("режим %q путь %q", mode, out)
	}
	if n := ParsePreviewNonce(PreviewFlagText("popup", "p.png")); n != "" {
		t.Fatalf("номер у флага без номера = %q", n)
	}
	if mode, out := ParsePreviewFlag(PreviewFlagText("popup", "p.png")); mode != "popup" || out != "p.png" {
		t.Fatalf("старый флаг читается как %q %q", mode, out)
	}
}

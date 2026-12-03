// Guard: снимок исполняется один раз. Флаг в ProgramData лоток под обычным
// пользователем не удаляет, поэтому он помечается режимом «done». Без этого
// каждый таймер снимка открывает меню (проверено на живой машине).
package agent

import "testing"

func TestPreviewFlagDoneIsNotACapture(t *testing.T) {
	mode, out := ParsePreviewFlag(PreviewFlagText("done", ""))
	if mode != "done" {
		t.Fatalf("режим = %q, ожидается done", mode)
	}
	if out != "" {
		t.Fatalf("путь = %q, ожидается пустой", out)
	}
	if m, _ := ParsePreviewFlag("menu C:\\x\\y.png"); m != "menu" {
		t.Fatalf("menu читается как %q", m)
	}
}

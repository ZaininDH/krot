// Guard: снимок исполняется один раз. Флаг в ProgramData лоток под обычным
// пользователем не удаляет, поэтому он помечается режимом «done». Без этого
// каждый таймер снимка открывает меню (проверено на живой машине).
package agent

import "testing"

func TestPreviewDoneMarkIsSeparateFile(t *testing.T) {
	flag := PreviewFlagPath("d")
	done := PreviewDonePath("d")
	if flag == done {
		t.Fatal("отметка и флаг — один файл: флаг создаёт служба, лоток его не перезаписывает")
	}
	if m, _ := ParsePreviewFlag("menu C:\\x\\y.png"); m != "menu" {
		t.Fatalf("menu читается как %q", m)
	}
}

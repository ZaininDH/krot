// Guard: установка обязана гарантировать чистый ImagePath службы. Значение с
// литеральными обратными слэшами перед кавычками SCM не парсит и отказывает в
// старте службы кодом 5 (инцидент KR-NFXV 2026-12-23: служба регистрировалась,
// но не стартовала; чистый формат «<путь>» run — стартует).
package agent

import (
	"os"
	"strings"
	"testing"
)

func TestInstallGuaranteesImagePath(t *testing.T) {
	path := strings.Join([]string{"..", "..", "cmd", "krot-agent", "main_windows.go"}, string(os.PathSeparator))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func setImagePath")
	if i < 0 {
		t.Fatal("setImagePath не найден: формат ImagePath не гарантирован")
	}
	j := strings.Index(src[i:], "\n}")
	if j < 0 {
		t.Fatal("setImagePath не читается")
	}
	block := src[i : i+j]
	if !strings.Contains(block, `SetStringValue("ImagePath"`) {
		t.Error("setImagePath не пишет ImagePath прямо в ключ службы")
	}
	if !strings.Contains(block, `" run`) {
		t.Error("ImagePath без аргумента run: служба не запустится")
	}
	// установка обязана вызвать setImagePath после регистрации службы
	k := strings.Index(src, "registerService(dst)")
	if k < 0 {
		t.Fatal("вызов registerService не найден")
	}
	after := src[k:]
	if len(after) > 500 {
		after = after[:500]
	}
	if !strings.Contains(after, "setImagePath(dst)") {
		t.Error("установка не гарантирует ImagePath после регистрации службы")
	}
}
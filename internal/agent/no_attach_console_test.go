// Guard: диагностика не цепляется к консоли родителя. Агент собран без консоли
// (-H=windowsgui), и AttachConsole(ATTACH_PARENT_PROCESS) перебивает переданный
// redirect: вывод команды уходит в экранbuffer консоли cmd, а файл `> log`
// остаётся пустым (проверено: version через cmd дал 0 байт). Команды, чей
// результат читается удалённо, не должны вызывать attachConsole.
//
// Снимок окна лотка (tray-preview / win-test) из агента снят: окно снимка не
// становилось видимым (IsWindowVisible = 0) и при клике перехватывало ввод.
package agent

import (
	"os"
	"strings"
	"testing"
)

func TestDiagnosticCommandsDoNotAttachConsole(t *testing.T) {
	path := strings.Join([]string{"..", "..", "cmd", "krot-agent", "main.go"}, string(os.PathSeparator))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func printsToConsole")
	if i < 0 {
		t.Fatal("printsToConsole не найден")
	}
	j := strings.Index(src[i:], "\n}")
	if j < 0 {
		t.Fatal("printsToConsole не читается")
	}
	block := src[i : i+j]
	for _, cmd := range []string{"tray-probe", "tray-kill", "tray-launch"} {
		if !strings.Contains(block, `"`+cmd+`"`) {
			t.Errorf("%s attaches the parent console: remote redirect reads nothing", cmd)
		}
	}
}

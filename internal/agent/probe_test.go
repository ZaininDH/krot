// Guard: диагностика лотка пишется на диск. Агент собирается без консоли
// (-H=windowsgui), и его stdout никуда не приходит: redirect `>` в cmd даёт
// пустой файл (проверено: install/probe писали в stdout, журнал остался пустым).
// Команды поиска и снятия лотка обязаны писать в файл журнала.
package agent

import (
	"os"
	"strings"
	"testing"
)

func TestTrayProbeWritesToLogFile(t *testing.T) {
	path := strings.Join([]string{"..", "..", "cmd", "krot-agent", "main.go"}, string(os.PathSeparator))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, cmd := range []string{"tray-probe", "tray-kill"} {
		i := strings.Index(src, `case "`+cmd+`"`)
		if i < 0 {
			t.Fatalf("команда %s не найдена", cmd)
		}
		end := strings.Index(src[i:], "return")
		if end < 0 {
			t.Fatalf("ветка %s не читается", cmd)
		}
		branch := src[i : i+end]
		if !strings.Contains(branch, "ProbeLogPath") {
			t.Errorf("ветка %s не пишет в ProbeLogPath: stdout GUI-бинарника не читается", cmd)
		}
	}
}

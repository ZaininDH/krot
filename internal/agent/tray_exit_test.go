// Guard: лоток выходит по флагу службы. PostQuitMessage кладёт WM_QUIT в очередь
// нити, которая его вызвала; флаг проверяет гортина, цикл сообщений сидит на
// главной нити — лоток стоял с флагом выхода, значок не снимался, и новый лоток
// не поднимался («значок уже показан в этом сеансе»). Выход обязан идти через
// сообщение окну лотка. Проверка читает исходники: на Linux окон нет.
package agent

import (
	"os"
	"strings"
	"testing"
)

func TestTrayExitGoesThroughWindowMessage(t *testing.T) {
	path := strings.Join([]string{"..", "..", "cmd", "krot-agent", "tray_windows.go"}, string(os.PathSeparator))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "procPostMessageW.Call(trayWnd, wmClose") {
		t.Fatal("выход по флагу не постит закрытие окна лотка: ProcPostMessageW(trayWnd, wmClose) отсутствует")
	}
	// цикл сообщений начинается с `var m msg`; PostQuitMessage до него значит,
	// что кто-то вне окна пытается завершить цикл чужой нити
	loop := strings.Index(src, "var m msg")
	if loop < 0 {
		t.Fatal("оконный цикл лотка не найден")
	}
	// декларация procPostQuitMessage не вызов: ищем вызов .Call(
	if i := strings.Index(src[:loop], "procPostQuitMessage.Call("); i >= 0 {
		t.Errorf("PostQuitMessage вызывается до оконного цикла (%d), он завершает нить, а не лоток", i)
	}
}

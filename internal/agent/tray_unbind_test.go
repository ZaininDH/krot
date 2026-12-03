// Guard: ручная установка снимает лоток cooperation, а не TerminateProcess.
// Принудительный выход не снимает значок: в лотке остаётся призрак (запись
// видна, клики не доходят), и новый лоток поднимается поверх него.
package agent

import (
	"os"
	"strings"
	"testing"
)

func TestManualInstallUnbindsTrayCooperatively(t *testing.T) {
	path := strings.Join([]string{"..", "..", "cmd", "krot-agent", "main_windows.go"}, string(os.PathSeparator))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func platformInstall")
	if i < 0 {
		t.Fatal("platformInstall не найден")
	}
	j := strings.Index(src[i:], "InstallExe(")
	if j < 0 {
		t.Fatal("установка не вызывает InstallExe")
	}
	branch := src[i : i+j]
	if !strings.Contains(branch, "platformUnbindExe(") {
		t.Error("ручная установка снимает лоток принудительно: нужен cooperative выход (platformUnbindExe)")
	}
}

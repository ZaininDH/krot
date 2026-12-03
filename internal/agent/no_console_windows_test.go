// Guard: агент собирается без консоли (-H=windowsgui) и лоток живёт в сеансе
// пользователя. Консольный бинарник, запущенный из GUI-процесса, получает
// собственное окно — при ручной отправке репорта мелькало пустое окно
// PowerShell. Каждый подпроцесс агента обязан подавлять окно; проверка
// читает исходники, потому что окно мелькает только на живом рабочем столе.
package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// guiHelpers: запуск_GUI-подсистемы окна не создаёт
var guiHelpers = []string{"rundll32"}

func TestSubprocessesSuppressTheirWindows(t *testing.T) {
	dirs := []string{".", filepath.Join("..", "..", "cmd", "krot-agent")}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(string(b), "\n")
			for i, ln := range lines {
				if !strings.Contains(ln, "exec.Command(") || strings.HasPrefix(strings.TrimSpace(ln), "//") {
					continue
				}
				skip := false
				for _, h := range guiHelpers {
					if strings.Contains(ln, `"`+h+`"`) {
						skip = true
					}
				}
				if skip {
					continue
				}
				window := false
				for j := i - 3; j <= i+6 && j < len(lines); j++ {
					if j < 0 {
						continue
					}
					if strings.Contains(lines[j], "CREATE_NO_WINDOW") || strings.Contains(lines[j], "HideWindow") {
						window = true
					}
				}
				if !window {
					t.Errorf("%s:%d подпроцесс без подавления окна: %s",
						filepath.Join(dir, e.Name()), i+1, strings.TrimSpace(ln))
				}
			}
		}
	}
}

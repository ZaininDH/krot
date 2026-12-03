// Guard: GetLastError читается safely. X/sys возвращает error, и когда кода
// ошибки нет — nil; прямое приведение `windows.GetLastError().(windows.Errno)`
// паникует (проверено на живой машине: лоток падал в диагностике создания
// окна, и значок не поднимался). Все обращения кLastError обязаны использовать
// двухзначную форму с ok.
package agent

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestGetLastErrorIsReadSafely(t *testing.T) {
	dir := strings.Join([]string{"..", "..", "cmd", "krot-agent"}, string(os.PathSeparator))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`windows\.GetLastError\(\)\.\(`)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		b, err := os.ReadFile(dir + string(os.PathSeparator) + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, loc := range re.FindAllStringIndex(src, -1) {
			start := loc[0] - 12
			if start < 0 {
				start = 0
			}
			if !strings.Contains(src[start:loc[0]], "ok :=") {
				t.Errorf("%s: приведение GetLastError без ok — nil паникует, позиция %d",
					e.Name(), loc[0])
			}
		}
	}
}

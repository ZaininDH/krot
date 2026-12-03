// Guard: процедуры берутся из нужных dll. DestroyIcon живёт в user32.dll;
// объявление его в gdi32 даёт панику LazyProc при выходе лотка («Failed to
// find DestroyIcon procedure in gdi32.dll») — проверено на живой машине, лоток
// падал при кооперативном выходе по флагу службы.
package agent

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

var procDLL = map[string]string{
	"DestroyIcon":         "user32",
	"CreateIconIndirect":  "user32",
	"SetTimer":            "user32",
	"GetSystemMetrics":    "user32",
	"EndMenu":             "user32",
	"CreateDIBSection":    "gdi32",
	"CreateBitmap":        "gdi32",
	"Shell_NotifyIconW":   "shell32",
	"SetPreferredAppMode": "",
}

func TestProcsComeFromRightDLL(t *testing.T) {
	dir := strings.Join([]string{"..", "..", "cmd", "krot-agent"}, string(os.PathSeparator))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(\w+)\s*=\s*(shell32|user32|gdi32|kernel32)\.NewProc\("(\w+)"\)`)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		b, err := os.ReadFile(dir + string(os.PathSeparator) + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			want, ok := procDLL[m[3]]
			if !ok || want == "" {
				continue
			}
			if m[2] != want {
				t.Errorf("%s: %s объявлен в %s, ожидается %s", e.Name(), m[3], m[2], want)
			}
		}
	}
}

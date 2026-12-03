// Guard: коды сообщений соответствуют Windows SDK. Проверено на живой машине:
// wmTimer был 0x111 (это WM_COMMAND), и WM_TIMER (0x113) уходил в
// DefWindowProc — таймер снимка никогда не вызывал checkPreviewFlag.
// wmMeasureItem был 0x002D (WM_DELETEITEM), wmDrawItem 0x002F
// (WM_CHARTOITEM), и owner-draw строки меню рисовала система: полоса без текста.
package agent

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var wantMsg = map[string]uint32{
	"wmDestroy":       0x0002,
	"wmClose":         0x0010,
	"wmTimer":         0x0113,
	"wmUserTray":      0x0400,
	"wmLButtonUp":     0x0202,
	"wmRButtonUp":     0x0204,
	"wmLButtonDblClk": 0x0203,
	"wmMeasureItem":   0x002C,
	"wmDrawItem":      0x002B,
	"mfGrayed":        0x1,
	"mfSeparator":     0x800,
	"mfOwnerDraw":     0x1000,
	"odsSelected":     0x0001,
	"odsChecked":      0x0008,
	"odsDisabled":     0x0004,
	"tpmRightBtn":     0x2,
	"tpmRetup":        0x100,
	"nimAdd":          0,
	"nimModify":       1,
	"nimDelete":       2,
	"nimSetVer":       4,
}

func TestMessageConstantsMatchSDK(t *testing.T) {
	path := strings.Join([]string{"..", "..", "cmd", "krot-agent", "tray_windows.go"}, string(os.PathSeparator))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(\w+)\s*=\s*(0x[0-9a-fA-F]+)`)
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		want, ok := wantMsg[m[1]]
		if !ok {
			continue
		}
		v, err := strconv.ParseUint(m[2], 0, 32)
		if err != nil {
			t.Fatal(err)
		}
		got := uint32(v)
		if got != want {
			t.Errorf("%s = %s, ожидается %#x", m[1], m[2], want)
		}
	}
}

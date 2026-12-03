//go:build windows

package agent

// Сборка дампа на Windows: PowerShell-скрипт вшит в бинарник, вызов один.
// Нормализация fingerprint и сборка снимка — в collect.go / internal/model.

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"unicode/utf16"

	"github.com/ZaininDH/krot/internal/model"
	"golang.org/x/sys/windows"
)

//go:embed collect.ps1
var collectScript string

// CollectRaw: один запуск PowerShell, дампом возвращается JSON со всеми
// модулями. Пустой вывод — collector не отработал: агент сообщает ошибку,
// enroll и репорт не делаются. Окно создаётся подавленным: агент собран без
// консоли, и консольный бинарник, запущенный из него, получает собственное
// окно — лоток работает в сеансе пользователя, и при каждой ручной отправке
// мелькало пустое окно PowerShell.
func CollectRaw() ([]byte, error) {
	cmd := "[Console]::OutputEncoding=[System.Text.Encoding]::UTF8; " + collectScript
	proc := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass", "-Command", cmd)
	proc.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := proc.Output()
	if err != nil {
		return nil, fmt.Errorf("collector не отработал: %v", err)
	}
	raw := toUTF8(out)
	if len(raw) == 0 {
		return nil, fmt.Errorf("collector вернул пустой вывод")
	}
	return raw, nil
}

func toUTF8(b []byte) []byte {
	switch {
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return utf16Decode(b[2:])
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		return b[3:]
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return b[2:]
	}
	return b
}

func utf16Decode(b []byte) []byte {
	if len(b)%2 != 0 {
		b = b[:len(b)-1]
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	return []byte(string(utf16.Decode(units)))
}

// CollectFingerprint: fingerprint из того же дампа (spec §7).
func CollectFingerprint() (model.Fingerprint, error) {
	raw, err := CollectRaw()
	if err != nil {
		return model.Fingerprint{}, err
	}
	return FingerprintFromDump(raw)
}

// hostName — часть enroll (spec §7).
func hostName() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return h
}

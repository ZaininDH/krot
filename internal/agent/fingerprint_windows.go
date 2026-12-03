//go:build windows

package agent

// Сборка fingerprint из WMI: PowerShell + ConvertTo-Json. Нормализация и хеш
// — в internal/model (одна функция для агента и сервера, spec §7).

import (
	"encoding/binary"
	"os"
	"os/exec"
	"unicode/utf16"

	"github.com/ZaininDH/krot/internal/model"
)

var wmiQueries = []string{
	`Get-CimInstance -ClassName CSProduct | ConvertTo-Json -Compress`,
	`Get-CimInstance -ClassName Win32_NetworkAdapter | Select-Object MACAddress,PhysicalAdapter,InterfaceType,Name | ConvertTo-Json -Compress`,
	`Get-CimInstance -ClassName Win32_DiskDrive | Select-Object SerialNumber,Model,Size,DeviceID | ConvertTo-Json -Compress`,
}

// powershell: вывод — UTF-8, UTF-16LE с BOM или без; агент приводит к UTF-8,
// иначе кириллица в WMI-значениях не разбирается.
func powershell(cmd string) ([]byte, error) {
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", cmd).Output()
	if err != nil {
		return nil, err
	}
	return toUTF8(out), nil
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

// CollectFingerprint: три запроса WMI. Пустой дамп — «модуль не собран»:
// fingerprint становится невалидным, enroll не делается (spec §18).
func CollectFingerprint() (model.Fingerprint, error) {
	var parts [][]byte
	for _, q := range wmiQueries {
		out, err := powershell(q)
		if err != nil {
			return model.Fingerprint{}, err
		}
		parts = append(parts, out)
	}
	return FingerprintFromWMI(parts[0], parts[1], parts[2])
}

// hostname — часть enroll (spec §7).
func hostName() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return h
}

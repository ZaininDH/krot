package agent

// Fingerprint — идентичность машины (spec §7): SMBIOS UUID, MAC физических
// интерфейсов, серийники дисков. Он собирается из того же дампа collector'а,
// что и снимок: второй PowerShell не запускается. Нормализация и хеш живут в
// internal/model — одна функция для агента и сервера.

import (
	"encoding/json"
	"fmt"

	"github.com/ZaininDH/krot/internal/model"
)

// сырая запись интерфейса: physical отсекает виртуальные адаптеры
// (Hyper-V, Loop, isatap), которым не принадлежит MAC физического интерфейса
type rawIface struct {
	Name      string `json:"name"`
	MAC       string `json:"mac"`
	IPv4      string `json:"ipv4"`
	Gateway   string `json:"gateway"`
	IsPrimary bool   `json:"is_primary"`
	SpeedMbps int    `json:"speed_mbps"`
	DHCP      bool   `json:"dhcp"`
	Physical  bool   `json:"physical"`
}

// FingerprintFromDump: board.uuid, network[].mac (физика), disks[].serial.
// Значения остаются как в WMI (UUID с тире, MAC с разделителями); нормализацию
// делает model. Пустые значения не становятся значениями.
func FingerprintFromDump(raw []byte) (model.Fingerprint, error) {
	var d struct {
		Board   model.Board `json:"board"`
		Network []rawIface  `json:"network"`
		Disks   []rawDisk   `json:"disks"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return model.Fingerprint{}, fmt.Errorf("дамп collector'а не разбирается: %v", err)
	}

	fp := model.Fingerprint{SMBIOSUUID: d.Board.UUID}
	seen := map[string]bool{}
	add := func(list *[]string, v string) {
		key := normalizedKey(v)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		*list = append(*list, v)
	}

	for _, n := range d.Network {
		if !n.Physical {
			continue
		}
		add(&fp.MACs, n.MAC)
	}
	for _, dsk := range d.Disks {
		add(&fp.DiskSerials, dsk.Serial)
	}

	if err := fp.Validate(); err != nil {
		return model.Fingerprint{}, fmt.Errorf("fingerprint cannot identify the machine: %v", err)
	}
	return fp, nil
}

// normalizedKey: значение после нормализации; пустое (пробелы) даёт «» и не
// становится значением — серийник из одних пробелов («Virtual Disk»).
func normalizedKey(v string) string {
	n := model.Fingerprint{MACs: []string{v}}.Normalize()
	if len(n.MACs) == 0 {
		return ""
	}
	return n.MACs[0]
}

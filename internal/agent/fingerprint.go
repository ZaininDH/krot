package agent

// Fingerprint — идентичность машины (spec §7). Собранное в агенте совпадает с
// тем, что считает сервер: нормализация и хеш живут в internal/model, функция
// одна. Агент читает WMI через PowerShell и разбирает ConvertTo-Json.

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/ZaininDH/krot/internal/model"
)

// items: ConvertTo-Json отдаёт один объект для единственного экземпляра и
// массив для нескольких. Оба варианта сводятся к списку.
func items(raw []byte) ([]map[string]any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	if raw[0] == '[' {
		var arr []map[string]any
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, fmt.Errorf("wmi json: %v", err)
		}
		return arr, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("wmi json: %v", err)
	}
	return []map[string]any{obj}, nil
}

// wmiString: значение свойства WMI — строка, число, bool или null;
// приводим к строке, null даёт пустую.
func wmiString(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return fmt.Sprintf("%.0f", x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return ""
}

func wmiBool(m map[string]any, key string) bool {
	if v, ok := m[key]; ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return false
}

func wmiNumber(m map[string]any, key string) float64 {
	if v, ok := m[key]; ok {
		if f, ok := v.(float64); ok {
			return f
		}
	}
	return 0
}

// интерфейсы, которые считаются физическими: ethernet (6) и 802.11 (26).
// Виртуальные адаптеры Hyper-V имеют PhysicalAdapter=false; ISATAP и tunnel
// не дают MACа физического интерфейса.
func physicalInterface(t float64) bool {
	return t == 6 || t == 26
}

// FingerprintFromWMI: CSProduct (SMBIOS UUID), Win32_NetworkAdapter (MAC),
// Win32_DiskDrive (серийники). Пустые значения отбрасываются, списки
// дедуплицируются; нормализацию и хеш делает model.Fingerprint.
func FingerprintFromWMI(csproduct, adapters, disks []byte) (model.Fingerprint, error) {
	var fp model.Fingerprint

	for _, row := range mustItems(csproduct) {
		if fp.SMBIOSUUID == "" {
			fp.SMBIOSUUID = wmiString(row, "UUID")
		}
	}

	// значения остаются как в WMI (читаемый UUID с тире, MAC с двоеточиями);
	// дедупликация — по нормализованному ключу, нормализация одна (model)
	seen := map[string]bool{}
	add := func(list *[]string, v string) {
		key := normalizedKey(v)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		*list = append(*list, v)
	}

	for _, row := range mustItems(adapters) {
		if !wmiBool(row, "PhysicalAdapter") {
			continue
		}
		if !physicalInterface(wmiNumber(row, "InterfaceType")) {
			continue
		}
		add(&fp.MACs, wmiString(row, "MACAddress"))
	}

	for _, row := range mustItems(disks) {
		add(&fp.DiskSerials, wmiString(row, "SerialNumber"))
	}

	if err := fp.Validate(); err != nil {
		return model.Fingerprint{}, fmt.Errorf("fingerprint cannot identify the machine: %w", err)
	}
	return fp, nil
}

// normalizedKey: значение после нормализации; пустое (пробелы) даёт «» и
// не становится значением — серийник из одних пробелов («Virtual Disk»).
func normalizedKey(v string) string {
	n := model.Fingerprint{MACs: []string{v}}.Normalize()
	if len(n.MACs) == 0 {
		return ""
	}
	return n.MACs[0]
}

// mustItems: дамп не разбирается — агент сообщает ошибку модуля, а не падает.
// Пустой дамп означает «модуль не собран», он не создаёт fingerprint.
func mustItems(raw []byte) []map[string]any {
	list, err := items(raw)
	if err != nil {
		return nil
	}
	return list
}

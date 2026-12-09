package agent

// Сборка снимка: PowerShell-скрипт отдаёт один JSON со всеми модулями, здесь он
// превращается в каноническое тело репорта (spec §4). Отсутствие ключа в дампе
// = модуль не собран: он не попадает в тело, в modules[] его нет, и он записан
// в errors[]. Тело проверяется тем же кодом, которым сервер проверяет репорт
// (model.DecodeSnapshot) — агент не отправляет то, что сервер не примет.

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/ZaininDH/krot/internal/model"
)

// сырые формы модулей: имена полей как в дампе PowerShell
type rawMemSlot struct {
	SizeMB int64  `json:"size_mb"`
	MemTyp int    `json:"mem_type"`
	Speed  int    `json:"speed"`
	Serial string `json:"serial"`
}

type rawMemory struct {
	TotalMB int64        `json:"total_mb"`
	UsedMB  int64        `json:"used_mb"`
	Slots   []rawMemSlot `json:"slots"`
}

type rawDisk struct {
	Name   string `json:"name"`
	Serial string `json:"serial"`
	SizeMB int64  `json:"size_mb"`
	FreeMB int64  `json:"free_mb"`
	Bus    string `json:"bus"`
	System bool   `json:"system"`
}

type rawMonitor struct {
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	EDID         []int  `json:"edid"`
}

type rawUser struct {
	Name      string `json:"name"`
	LastLogon string `json:"last_logon"`
	Admin     bool   `json:"admin"`
}

// память: число SMBIOSMemoryType переводится в имя. Значение 26 на живой плате
// (HUANANZHI X99-QD4, DDR4) совпадает с таблицей CIM; 34 — DDR5 (значение
// SMBIOS 3.2). Неизвестное число пишется как есть, чтобы панель не врала.
var memoryTypes = map[int]string{
	0: "", 1: "Other", 2: "DRAM", 3: "SDRAM", 4: "Cache DRAM", 5: "EDO", 6: "EDRAM",
	7: "VRAM", 8: "SRAM", 9: "RAM", 10: "ROM", 11: "Flash", 12: "EEPROM", 13: "FEPROM",
	14: "EPROM", 15: "CDRAM", 16: "3DRAM", 17: "SDRAM", 18: "SGRAM", 19: "RDRAM",
	20: "DDR", 21: "DDR2", 22: "DDR2 FB-DIMM", 24: "DDR3", 25: "FBD2", 26: "DDR4",
	34: "DDR5",
}

// BuildSnapshot: дамп collector'а → снимок, готовый к отправке. agentVersion
// должен быть x.y.z, collectedAt — ISO-8601 с Z (spec §4).
func BuildSnapshot(raw []byte, agentVersion, collectedAt string) (*model.Snapshot, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, fmt.Errorf("дамп collector'а не разбирается: %v", err)
	}

	given := map[string]model.ModuleError{}
	if rawErrs, ok := keys["errors"]; ok {
		var list []model.ModuleError
		if err := json.Unmarshal(rawErrs, &list); err == nil {
			for _, e := range list {
				given[e.Module] = e
			}
		}
	}

	collected := make([]string, 0, len(model.Modules))
	var errs []model.ModuleError
	body := map[string]json.RawMessage{}

	// имена дисков: FriendlyName — ключ diff (model.identityKey disks → name),
	// две одинаковые модели на одном контроллере дадут одно имя; к повторяющемуся
	// имени добавляется серийник
	nameCount := map[string]int{}
	if rawDisks, ok := keys["disks"]; ok {
		var list []rawDisk
		if json.Unmarshal(rawDisks, &list) == nil {
			for _, d := range list {
				nameCount[d.Name]++
			}
		}
	}

	for _, m := range model.Modules {
		val, ok := keys[m]
		if !ok {
			e, has := given[m]
			if !has {
				e = model.ModuleError{Module: m, Code: "not_collected", Message: "модуль не собран"}
			}
			e.Module = m
			if e.Code == "" {
				e.Code = "not_collected"
			}
			if e.Message == "" {
				e.Message = "модуль не собран"
			}
			errs = append(errs, e)
			continue
		}
		canonical, err := canonicalModule(m, val, nameCount)
		if err != nil {
			errs = append(errs, model.ModuleError{Module: m, Code: "bad_dump", Message: err.Error()})
			continue
		}
		body[m] = canonical
		collected = append(collected, m)
	}

	if len(collected) == 0 {
		return nil, fmt.Errorf("ни один модуль не собран: репорт не отправляется")
	}

	body["agent_version"], _ = json.Marshal(agentVersion)
	body["collected_at"], _ = json.Marshal(collectedAt)
	body["modules"], _ = json.Marshal(collected)
	body["errors"], _ = json.Marshal(errs)

	full, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if len(full) > model.MaxBody {
		return nil, fmt.Errorf("тело %d байт, предел %d", len(full), model.MaxBody)
	}
	// агент проверяет себя серверным декодером: тело, которое DecodeSnapshot
	// не принимает, отправлять нельзя
	return model.DecodeSnapshot(full)
}

// canonicalModule: разбирает модуль дампа и отдаёт его канонические байты —
// только поля модели, в порядке модели. Лишние поля дампа (mem_type, bus, edid)
// переводятся, а не копируются.
func canonicalModule(m string, raw json.RawMessage, nameCount map[string]int) (json.RawMessage, error) {
	switch m {
	case "base":
		var v model.Base
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "cpu":
		var v model.CPU
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "memory":
		var v rawMemory
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		mem := model.Memory{TotalMB: int(v.TotalMB), UsedMB: int(v.UsedMB)}
		for _, s := range v.Slots {
			name, ok := memoryTypes[s.MemTyp]
			if !ok {
				name = fmt.Sprintf("type-%d", s.MemTyp)
			}
			mem.Slots = append(mem.Slots, model.Slot{SizeMB: int(s.SizeMB), Type: name, Speed: s.Speed, Serial: s.Serial})
		}
		return json.Marshal(mem)
	case "board":
		var v model.Board
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "bios":
		var v model.BIOS
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "gpu":
		var v []model.GPU
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "disks":
		var v []rawDisk
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		var out []model.Disk
		for _, d := range v {
			name := d.Name
			if nameCount[d.Name] > 1 && d.Serial != "" {
				name = d.Name + " " + d.Serial
			}
			out = append(out, model.Disk{Name: name, Serial: d.Serial, SizeMB: d.SizeMB,
				FreeMB: d.FreeMB, Type: d.Bus, System: d.System})
		}
		return json.Marshal(out)
	case "monitors":
		var v []rawMonitor
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		var out []model.Monitor
		for _, m := range v {
			out = append(out, model.Monitor{Manufacturer: m.Manufacturer, Model: m.Model,
				Serial: m.Serial, EDIDHash: EDIDHash(m.EDID)})
		}
		return json.Marshal(out)
	case "network":
		var v []model.Iface
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "rustdesk":
		var v model.RustDesk
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "users":
		var v []rawUser
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		var out []model.User
		for _, u := range v {
			out = append(out, model.User{Name: u.Name, LastLogon: u.LastLogon, IsAdmin: u.Admin})
		}
		return json.Marshal(out)
	case "disk_health":
		var v []model.DiskHealth
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	case "security":
		var v model.Security
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
	return nil, fmt.Errorf("модуль %s неизвестен", m)
}

// EDIDHash: байты EDID → sha256, первые 16 знаков. Пустой EDID (на части плат
// он закрыт) даёт пустую строку: монитор записывается производителем и
// серийником, diff по нему не сводится.
func EDIDHash(edid []int) string {
	if len(edid) == 0 {
		return ""
	}
	b := make([]byte, 0, len(edid))
	for _, v := range edid {
		b = append(b, byte(v))
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))[:16]
}

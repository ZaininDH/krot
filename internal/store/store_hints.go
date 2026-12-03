package store

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/ZaininDH/krot/internal/model"
)

// DeviceHint — короткая сводка для таблицы панели: CPU, объём памяти,
// свободное место, пользователь, RustDesk ID, город/помещение и владелец.
// Считается одним пакетом запросов: панель не делает запрос на устройство.
type DeviceHint struct {
	DeviceID     int64  `json:"device_id"`
	CPU          string `json:"cpu"`
	MemoryMB     int    `json:"memory_mb"`
	UsedMB       int    `json:"used_mb"`
	FreeMB       int    `json:"free_mb"`
	TotalMB      int    `json:"total_mb"`
	AgentVersion string `json:"agent_version"`
	User         string `json:"user"`
	RustdeskID   string `json:"rustdesk_id"`
	RustdeskVer  string `json:"rustdesk_version"`
	City         string `json:"city"`
	Room         string `json:"room"`
	Owner        string `json:"owner"`
	LocationID   int64  `json:"location_id"`
	OwnerID      int64  `json:"owner_id"`
}

// DeviceHints возвращает подсказки по списку устройств. Пустой список —
// пустая карта, без запроса. Отсутствие данных — пустая подсказка: панель
// показывает «—», и это не то же самое, что ноль (spec §15).
func (s *sqlStore) DeviceHints(ids []int64) (map[int64]DeviceHint, error) {
	out := map[int64]DeviceHint{}
	if len(ids) == 0 {
		return out, nil
	}
	marks := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		marks[i] = "?"
		args[i] = id
	}
	in := "(" + strings.Join(marks, ",") + ")"
	for _, id := range ids {
		out[id] = DeviceHint{DeviceID: id}
	}

	// железо: body модулей разбирается по модулю
	rows, err := s.query("SELECT device_id, module, body FROM hardware WHERE device_id IN "+in, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var module, body string
		if err := rows.Scan(&id, &module, &body); err != nil {
			rows.Close()
			return nil, err
		}
		h := out[id]
		switch module {
		case "cpu":
			var v struct {
				Name string `json:"name"`
			}
			if json.Unmarshal([]byte(body), &v) == nil {
				h.CPU = v.Name
			}
		case "memory":
			var v struct {
				TotalMB int `json:"total_mb"`
				UsedMB  int `json:"used_mb"`
			}
			if json.Unmarshal([]byte(body), &v) == nil {
				h.MemoryMB, h.UsedMB, h.TotalMB = v.TotalMB, v.UsedMB, v.TotalMB
			}
		case "disks":
			var v []struct {
				FreeMB int `json:"free_mb"`
				SizeMB int `json:"size_mb"`
			}
			if json.Unmarshal([]byte(body), &v) == nil {
				for _, d := range v {
					h.FreeMB += d.FreeMB
					h.TotalMB += d.SizeMB
				}
			}
		case "base":
			var v struct {
				LoggedUser string `json:"logged_user"`
			}
			if json.Unmarshal([]byte(body), &v) == nil {
				h.User = v.LoggedUser
			}
		case "rustdesk":
			var v struct {
				ID      string `json:"id"`
				Version string `json:"version"`
			}
			if json.Unmarshal([]byte(body), &v) == nil {
				h.RustdeskID, h.RustdeskVer = v.ID, v.Version
			}
		}
		out[id] = h
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// версия агента: из последнего принятого снимка. Версия в теле репорта,
	// отдельного столбца для неё нет — тело и есть источник.
	rows, err = s.query("SELECT device_id, payload FROM snapshot s WHERE s.device_id IN "+in+
		" AND s.collected_at = (SELECT MAX(collected_at) FROM snapshot WHERE device_id = s.device_id)", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var payload []byte
		if err := rows.Scan(&id, &payload); err != nil {
			rows.Close()
			return nil, err
		}
		var v struct {
			AgentVersion string `json:"agent_version"`
		}
		// payload снимка лежит gzip-ом: версия читается из канонического тела
		body, err := model.Gunzip(payload)
		if err == nil && json.Unmarshal(body, &v) == nil {
			h := out[id]
			h.AgentVersion = v.AgentVersion
			out[id] = h
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// поля-справочники: значения person и location нужны по id
	rows, err = s.query("SELECT fv.device_id, fd.type, fv.value FROM field_value fv "+
		"JOIN field_def fd ON fd.id = fv.field_def_id WHERE fv.device_id IN "+in, args...)
	if err != nil {
		return nil, err
	}
	locIDs, ownerIDs := map[int64][]int64{}, map[int64][]int64{}
	for rows.Next() {
		var id int64
		var typ, value string
		if err := rows.Scan(&id, &typ, &value); err != nil {
			rows.Close()
			return nil, err
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			continue
		}
		switch typ {
		case "location":
			locIDs[id] = append(locIDs[id], n)
		case "person":
			ownerIDs[id] = append(ownerIDs[id], n)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	names, err := s.nameMap("location", "city, room")
	if err != nil {
		return nil, err
	}
	for id, list := range locIDs {
		if len(list) == 0 {
			continue
		}
		h := out[id]
		h.LocationID = list[0]
		if parts, ok := names[list[0]]; ok {
			h.City, h.Room = parts[0], parts[1]
		}
		out[id] = h
	}
	people, err := s.nameMap("person", "name")
	if err != nil {
		return nil, err
	}
	for id, list := range ownerIDs {
		if len(list) == 0 {
			continue
		}
		h := out[id]
		h.OwnerID = list[0]
		if parts, ok := people[list[0]]; ok {
			h.Owner = parts[0]
		}
		out[id] = h
	}
	return out, nil
}

// nameMap — id → значения справочника. location даёт пару (город, помещение),
// person — одно имя.
func (s *sqlStore) nameMap(table, cols string) (map[int64][]string, error) {
	rows, err := s.query("SELECT id, " + cols + " FROM " + table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var id int64
		var a, b string
		if cols == "name" {
			if err := rows.Scan(&id, &a); err != nil {
				return nil, err
			}
			out[id] = []string{a}
			continue
		}
		if err := rows.Scan(&id, &a, &b); err != nil {
			return nil, err
		}
		out[id] = []string{a, b}
	}
	return out, rows.Err()
}

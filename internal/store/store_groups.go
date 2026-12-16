package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// Группы устройств: ручной справочник («Офис МСК», «Дом»). Удаление расцепляет
// машины (group_id = 0), а не удаляет их — образцом linked_device_id, без FK.

func (s *sqlStore) ListGroups() ([]DeviceGroup, error) {
	rows, err := s.query("SELECT id, name, description, position FROM device_group ORDER BY position, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeviceGroup
	for rows.Next() {
		var g DeviceGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.Position); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *sqlStore) AddGroup(g DeviceGroup) (DeviceGroup, error) {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" {
		return DeviceGroup{}, fmt.Errorf("имя группы обязательно")
	}
	if g.Position == 0 {
		var max sql.NullInt64
		if err := s.queryRow("SELECT MAX(position) FROM device_group").Scan(&max); err != nil {
			return DeviceGroup{}, err
		}
		if max.Valid {
			g.Position = max.Int64 + 1
		} else {
			g.Position = 1
		}
	}
	id, err := s.insertID("INSERT INTO device_group (name, description, position) VALUES (?,?,?)",
		g.Name, g.Description, g.Position)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return DeviceGroup{}, ErrDuplicate
		}
		return DeviceGroup{}, err
	}
	g.ID = id
	return g, nil
}

func (s *sqlStore) UpdateGroup(g DeviceGroup) error {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" {
		return fmt.Errorf("имя группы обязательно")
	}
	_, err := s.exec("UPDATE device_group SET name = ?, description = ?, position = ? WHERE id = ?",
		g.Name, g.Description, g.Position, g.ID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return ErrDuplicate
		}
		return err
	}
	return nil
}

// DeleteGroup расцепляет машины: group_id обнуляется, сами устройства целы.
func (s *sqlStore) DeleteGroup(id int64) error {
	_, err := s.exec("UPDATE device SET group_id = 0 WHERE group_id = ?", id)
	if err != nil {
		return err
	}
	_, err = s.exec("DELETE FROM device_group WHERE id = ?", id)
	return err
}

func (s *sqlStore) SetDeviceGroup(deviceID, groupID int64) error {
	if groupID != 0 {
		var n int
		if err := s.queryRow("SELECT COUNT(*) FROM device_group WHERE id = ?", groupID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
	}
	_, err := s.exec("UPDATE device SET group_id = ? WHERE id = ?", groupID, deviceID)
	return err
}

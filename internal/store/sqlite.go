package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// sqlStore — реализация Store поверх *sql.DB. Один код на обе базы:
// диалект решает rebind (?,?,… против $1,$2,…) и текст схемы.
type sqlStore struct {
	db      *sql.DB
	dialect string
}

// Open открывает базу и применяет миграции. dsn для SQLite — путь к файлу.
func Open(dialect, dsn string) (Store, error) {
	switch dialect {
	case "sqlite":
		d, err := sql.Open("sqlite", dsn+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
		if err != nil {
			return nil, err
		}
		if err := migrate(d, "sqlite"); err != nil {
			d.Close()
			return nil, err
		}
		return &sqlStore{db: d, dialect: "sqlite"}, nil
	case "postgres":
		return openPostgres(dsn)
	}
	return nil, fmt.Errorf("unknown dialect %q", dialect)
}

func (s *sqlStore) Driver() string { return s.dialect }

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

func (s *sqlStore) exec(q string, args ...any) (sql.Result, error) {
	return s.db.Exec(rebind(s.dialect, q), args...)
}

func (s *sqlStore) queryRow(q string, args ...any) *sql.Row {
	return s.db.QueryRow(rebind(s.dialect, q), args...)
}

// insertID — вставка ряда и возврат суррогатного ключа. SQLite отвечает
// LastInsertId; pgx его не поддерживает, там id забирается через RETURNING id.
func (s *sqlStore) insertID(q string, args ...any) (int64, error) {
	if s.dialect == "sqlite" {
		res, err := s.exec(q, args...)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	var id int64
	if err := s.queryRow(q+" RETURNING id", args...).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *sqlStore) query(q string, args ...any) (*sql.Rows, error) {
	return s.db.Query(rebind(s.dialect, q), args...)
}

const deviceCols = "id, agent_uuid, source, state, code, hostname, block_reason, last_report_at, " +
	"seen_public_ip, seen_geo, linked_device_id, group_id, created_at, approved_at"

func scanDevice(sc interface{ Scan(...any) error }) (Device, error) {
	var d Device
	err := sc.Scan(&d.ID, &d.AgentUUID, &d.Source, &d.State, &d.Code, &d.Hostname, &d.BlockReason,
		&d.LastReportAt, &d.PublicIP, &d.SeenGeo, &d.LinkedID, &d.GroupID, &d.CreatedAt, &d.ApprovedAt)
	return d, err
}

func (s *sqlStore) queryDevice(q string, args ...any) (Device, error) {
	d, err := scanDevice(s.queryRow(q, args...))
	if err == sql.ErrNoRows {
		return Device{}, ErrNotFound
	}
	return d, err
}

// NewDevice создаёт устройство в состоянии pending; agent_uuid уникален.
func (s *sqlStore) NewDevice(d Device) (Device, error) {
	if d.Code == "" {
		return Device{}, fmt.Errorf("code is required")
	}
	if d.State == "" {
		d.State = "pending"
	}
	if d.CreatedAt == "" {
		d.CreatedAt = nowUTC()
	}
	id, err := s.insertID("INSERT INTO device (agent_uuid, source, state, code, hostname, block_reason, "+
		"last_report_at, seen_public_ip, seen_geo, linked_device_id, created_at, approved_at) "+
		"VALUES (?,?,?,?,?,?,?,?,?,?,?,?)",
		d.AgentUUID, d.Source, d.State, d.Code, d.Hostname, d.BlockReason, d.LastReportAt,
		d.PublicIP, d.SeenGeo, d.LinkedID, d.CreatedAt, d.ApprovedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return Device{}, ErrDuplicate
		}
		return Device{}, err
	}
	return s.queryDevice("SELECT "+deviceCols+" FROM device WHERE id = ?", id)
}

func (s *sqlStore) DeviceByCode(code string) (Device, error) {
	return s.queryDevice("SELECT "+deviceCols+" FROM device WHERE code = ?", code)
}

func (s *sqlStore) DeviceByID(id int64) (Device, error) {
	return s.queryDevice("SELECT "+deviceCols+" FROM device WHERE id = ?", id)
}

func (s *sqlStore) DeviceByAgentUUID(uuid string) (Device, error) {
	return s.queryDevice("SELECT "+deviceCols+" FROM device WHERE agent_uuid = ?", uuid)
}

// SetAgentUUID: переустановка агента на известной машине даёт новый uuid;
// код машины и история снимков остаются (spec §18).
func (s *sqlStore) SetAgentUUID(id int64, uuid string) error {
	_, err := s.exec("UPDATE device SET agent_uuid = ? WHERE id = ?", uuid, id)
	return err
}

func (s *sqlStore) Approve(id int64, at string) error {
	_, err := s.exec("UPDATE device SET state = 'active', approved_at = ? WHERE id = ?", at, id)
	return err
}

func (s *sqlStore) Block(id int64, reason string) error {
	_, err := s.exec("UPDATE device SET state = 'blocked', block_reason = ? WHERE id = ?", reason, id)
	return err
}

func (s *sqlStore) Unblock(id int64) error {
	_, err := s.exec("UPDATE device SET state = 'active', block_reason = '' WHERE id = ?", id)
	return err
}

func (s *sqlStore) Link(id, target int64) error {
	_, err := s.exec("UPDATE device SET linked_device_id = ? WHERE id = ?", target, id)
	return err
}

func (s *sqlStore) Unlink(id int64) error {
	_, err := s.exec("UPDATE device SET linked_device_id = 0 WHERE id = ?", id)
	return err
}

func (s *sqlStore) CountDevices() (int, error) {
	var n int
	err := s.queryRow("SELECT COUNT(*) FROM device").Scan(&n)
	return n, err
}

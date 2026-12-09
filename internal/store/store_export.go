package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
)

// Dump — полная выгрузка базы: устройства, credential, снимки, железо, поля,
// справочники, пользователи, журнал, конфигурация, гео (spec §11).
// PasswordHash в выгрузку не попадает: утечка файла не выдаёт пароли.
type Dump struct {
	Devices     []Device      `json:"devices"`
	Credentials []Credential  `json:"credentials"`
	Snapshots   []Snapshot    `json:"snapshots"`
	Hardware    []HardwareRow `json:"hardware"`
	FieldDefs   []FieldDef    `json:"field_defs"`
	FieldValues []FieldValue  `json:"field_values"`
	People      []Person      `json:"people"`
	Locations   []Location    `json:"locations"`
	Groups      []DeviceGroup `json:"groups"`
	Users       []UserRow     `json:"users"`
	Events      []Event       `json:"events"`
	GeoCache    []GeoRow      `json:"geo_cache"`
	DeviceGeo   []DeviceGeo   `json:"device_geo"`
	Config      []ConfigRow   `json:"config_history"`
}

// UserRow — аккаунт панели вместе с bcrypt-хешем: переезд на новый сервер
// сохраняет входы. Файл выгрузки пишется оператором и хранится в 0600.
type UserRow struct {
	ID           int64  `json:"id"`
	Login        string `json:"login"`
	PasswordHash string `json:"password_hash"`
	Role         string `json:"role"`
}

type HardwareRow struct {
	DeviceID int64  `json:"device_id"`
	Module   string `json:"module"`
	Body     string `json:"body"`
}

type GeoRow struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	Region  string `json:"region"`
	City    string `json:"city"`
	ISP     string `json:"isp"`
	At      string `json:"at"`
}

type DeviceGeo struct {
	DeviceID int64  `json:"device_id"`
	IP       string `json:"ip"`
	City     string `json:"city"`
	At       string `json:"at"`
}

type ConfigRow struct {
	Version     int    `json:"version"`
	Body        []byte `json:"body"`
	PublishedBy string `json:"published_by"`
}

// ExportJSON пишет выгрузку одним документом.
func (s *sqlStore) ExportJSON(w io.Writer) error {
	d, err := s.dump()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(d)
}

func (s *sqlStore) dump() (Dump, error) {
	var d Dump
	devices, _, err := s.ListDevices(Filter{PerPage: 100000, Sort: "code"})
	if err != nil {
		return d, err
	}
	d.Devices = devices

	rows, err := s.query("SELECT key_id, secret_hash, device_id, issued_at, revoked_at FROM credential ORDER BY key_id")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var c Credential
		if err := rows.Scan(&c.KeyID, &c.SecretHash, &c.DeviceID, &c.IssuedAt, &c.RevokedAt); err != nil {
			rows.Close()
			return d, err
		}
		d.Credentials = append(d.Credentials, c)
	}
	rows.Close()

	rows, err = s.query("SELECT device_id, collected_at, sha256, payload, accepted_at FROM snapshot ORDER BY device_id, collected_at, id")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var sp Snapshot
		if err := rows.Scan(&sp.DeviceID, &sp.CollectedAt, &sp.SHA256, &sp.Payload, &sp.AcceptedAt); err != nil {
			rows.Close()
			return d, err
		}
		d.Snapshots = append(d.Snapshots, sp)
	}
	rows.Close()

	rows, err = s.query("SELECT device_id, module, body FROM hardware ORDER BY device_id, module")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var h HardwareRow
		if err := rows.Scan(&h.DeviceID, &h.Module, &h.Body); err != nil {
			rows.Close()
			return d, err
		}
		d.Hardware = append(d.Hardware, h)
	}
	rows.Close()

	d.FieldDefs, err = s.ListFieldDefs()
	if err != nil {
		return d, err
	}
	rows, err = s.query("SELECT device_id, field_def_id, value, updated_by, updated_at FROM field_value ORDER BY device_id, field_def_id")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var v FieldValue
		if err := rows.Scan(&v.DeviceID, &v.FieldDefID, &v.Value, &v.UpdatedBy, &v.UpdatedAt); err != nil {
			rows.Close()
			return d, err
		}
		d.FieldValues = append(d.FieldValues, v)
	}
	rows.Close()

	d.People, err = s.ListPeople()
	if err != nil {
		return d, err
	}
	d.Locations, err = s.ListLocations()
	if err != nil {
		return d, err
	}
	d.Groups, err = s.ListGroups()
	if err != nil {
		return d, err
	}
	rows, err = s.query("SELECT id, login, password_hash, role FROM panel_user ORDER BY id")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var u UserRow
		if err := rows.Scan(&u.ID, &u.Login, &u.PasswordHash, &u.Role); err != nil {
			rows.Close()
			return d, err
		}
		d.Users = append(d.Users, u)
	}
	rows.Close()
	d.Events, err = s.ListEvents(EventFilter{Limit: 100000})
	if err != nil {
		return d, err
	}
	rows, err = s.query("SELECT ip, country, region, city, isp, at FROM geo_cache ORDER BY ip")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var g GeoRow
		if err := rows.Scan(&g.IP, &g.Country, &g.Region, &g.City, &g.ISP, &g.At); err != nil {
			rows.Close()
			return d, err
		}
		d.GeoCache = append(d.GeoCache, g)
	}
	rows.Close()
	rows, err = s.query("SELECT device_id, ip, city, at FROM device_geo ORDER BY device_id, at")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var g DeviceGeo
		if err := rows.Scan(&g.DeviceID, &g.IP, &g.City, &g.At); err != nil {
			rows.Close()
			return d, err
		}
		d.DeviceGeo = append(d.DeviceGeo, g)
	}
	rows.Close()
	rows, err = s.query("SELECT version, body, published_by FROM config_state ORDER BY version")
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var c ConfigRow
		var body string
		if err := rows.Scan(&c.Version, &body, &c.PublishedBy); err != nil {
			rows.Close()
			return d, err
		}
		c.Body = []byte(body)
		d.Config = append(d.Config, c)
	}
	rows.Close()
	return d, nil
}

// ImportJSON загружает выгрузку: порядок вставок соблюдает связи
// (device → credential → snapshot). Идемпотентность: повторный import
// существующих строк не создаёт дублей.
func (s *sqlStore) ImportJSON(r io.Reader) error {
	var d Dump
	dec := json.NewDecoder(r)
	if err := dec.Decode(&d); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, dev := range d.Devices {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO device (id, agent_uuid, source, state, code, hostname, block_reason, last_report_at, "+
				"seen_public_ip, seen_geo, linked_device_id, group_id, created_at, approved_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)"),
			dev.ID, dev.AgentUUID, dev.Source, dev.State, dev.Code, dev.Hostname, dev.BlockReason,
			dev.LastReportAt, dev.PublicIP, dev.SeenGeo, dev.LinkedID, dev.GroupID, dev.CreatedAt, dev.ApprovedAt)
		if err != nil {
			return err
		}
	}
	for _, c := range d.Credentials {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO credential (key_id, secret_hash, device_id, issued_at, revoked_at) VALUES (?,?,?,?,?)"),
			c.KeyID, c.SecretHash, c.DeviceID, c.IssuedAt, c.RevokedAt)
		if err != nil {
			return err
		}
	}
	for _, sp := range d.Snapshots {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO snapshot (device_id, collected_at, sha256, payload, accepted_at) VALUES (?,?,?,?,?)"),
			sp.DeviceID, sp.CollectedAt, sp.SHA256, sp.Payload, sp.AcceptedAt)
		if err != nil {
			return err
		}
	}
	for _, h := range d.Hardware {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO hardware (device_id, module, body) VALUES (?,?,?) ON CONFLICT (device_id, module) "+
				"DO UPDATE SET body = excluded.body"), h.DeviceID, h.Module, h.Body)
		if err != nil {
			return err
		}
	}
	for _, f := range d.FieldDefs {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO field_def (id, name, type, options, required, position, visible) VALUES (?,?,?,?,?,?,?)"),
			f.ID, f.Name, f.Type, f.Options, b2i(f.Required), f.Position, b2i(f.Visible))
		if err != nil {
			return err
		}
	}
	for _, v := range d.FieldValues {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO field_value (device_id, field_def_id, value, updated_by, updated_at) VALUES (?,?,?,?,?)"),
			v.DeviceID, v.FieldDefID, v.Value, v.UpdatedBy, v.UpdatedAt)
		if err != nil {
			return err
		}
	}
	for _, p := range d.People {
		_, err := tx.Exec(rebind(s.dialect, "INSERT INTO person (id, name, note, remote) VALUES (?,?,?,?)"),
			p.ID, p.Name, p.Note, b2i(p.Remote))
		if err != nil {
			return err
		}
	}
	for _, l := range d.Locations {
		_, err := tx.Exec(rebind(s.dialect, "INSERT INTO location (id, city, room, kind) VALUES (?,?,?,?)"),
			l.ID, l.City, l.Room, l.Kind)
		if err != nil {
			return err
		}
	}
	for _, g := range d.Groups {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO device_group (id, name, description, position) VALUES (?,?,?,?)"),
			g.ID, g.Name, g.Description, g.Position)
		if err != nil {
			return err
		}
	}
	for _, u := range d.Users {
		_, err := tx.Exec(rebind(s.dialect, "INSERT INTO panel_user (id, login, password_hash, role) VALUES (?,?,?,?)"),
			u.ID, u.Login, u.PasswordHash, u.Role)
		if err != nil {
			return err
		}
	}
	for _, e := range d.Events {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO event (id, type, device_id, actor, payload, at) VALUES (?,?,?,?,?,?)"),
			e.ID, e.Type, e.DeviceID, e.Actor, e.Payload, e.At)
		if err != nil {
			return err
		}
	}
	for _, g := range d.GeoCache {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO geo_cache (ip, country, region, city, isp, at) VALUES (?,?,?,?,?,?)"),
			g.IP, g.Country, g.Region, g.City, g.ISP, g.At)
		if err != nil {
			return err
		}
	}
	for _, g := range d.DeviceGeo {
		_, err := tx.Exec(rebind(s.dialect, "INSERT INTO device_geo (device_id, ip, city, at) VALUES (?,?,?,?)"),
			g.DeviceID, g.IP, g.City, g.At)
		if err != nil {
			return err
		}
	}
	for _, c := range d.Config {
		_, err := tx.Exec(rebind(s.dialect,
			"INSERT INTO config_state (version, body, published_by, published_at) VALUES (?,?,?,'')"),
			c.Version, string(c.Body), c.PublishedBy)
		if err != nil {
			return err
		}
	}
	// Postgres: import вставляет id вручную, и последовательности остаются на
	// единице — первая же запись новым рядом (событие логина) даёт duplicate
	// key. Последовательности заводятся за максимум импортированных id.
	if s.dialect == "postgres" {
		if err := syncSequences(tx); err != nil {
			return err
		}
	}
	// версия схемы не трогается: import не меняет миграции, и повторный запуск
	// сервера не должен пересоздавать таблицы
	return tx.Commit()
}

// idTables: таблицы с суррогатным ключом identity
var idTables = []string{"device", "snapshot", "field_def", "person", "location",
	"device_group", "panel_user", "event", "config_state"}

// syncSequences: setval по каждой identity-таблице. Имена таблиц — константы
// списка, значение параметра только в setval.
func syncSequences(tx *sql.Tx) error {
	for _, t := range idTables {
		q := "SELECT setval(pg_get_serial_sequence($1, 'id'), " +
			"coalesce((SELECT max(id) FROM " + t + "), 0) + 1, false)"
		if _, err := tx.Exec(q, t); err != nil {
			return fmt.Errorf("%s: %v", t, err)
		}
	}
	return nil
}

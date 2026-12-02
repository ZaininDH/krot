package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// AppendEvent — журнал пишется в той же транзакции, что изменение
// (spec §13). Payload — JSON с old/new, автор — пользователь панели или "agent".
func (s *sqlStore) AppendEvent(e Event) error {
	if e.At == "" {
		e.At = nowUTC()
	}
	_, err := s.exec("INSERT INTO event (type, device_id, actor, payload, at) VALUES (?,?,?,?,?)",
		e.Type, e.DeviceID, e.Actor, e.Payload, e.At)
	return err
}

func (s *sqlStore) ListEvents(f EventFilter) ([]Event, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	conds := []string{}
	args := []any{}
	if f.DeviceID > 0 {
		conds = append(conds, "device_id = ?")
		args = append(args, f.DeviceID)
	}
	if f.Type != "" {
		conds = append(conds, "type = ?")
		args = append(args, f.Type)
	}
	if f.Actor != "" {
		conds = append(conds, "actor = ?")
		args = append(args, f.Actor)
	}
	if f.Since != "" {
		conds = append(conds, "at >= ?")
		args = append(args, f.Since)
	}
	if f.Until != "" {
		conds = append(conds, "at <= ?")
		args = append(args, f.Until)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	rows, err := s.query("SELECT id, type, device_id, actor, payload, at FROM event"+where+
		" ORDER BY at DESC, id DESC LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.Type, &e.DeviceID, &e.Actor, &e.Payload, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ConfigState — последняя опубликованная конфигурация. Монотонность версии
// проверяется здесь: публикация ниже принятой отвергается (spec §8).
func (s *sqlStore) SaveConfigState(version int, body []byte, publishedBy string) error {
	cur, _, _, err := s.ConfigState()
	if err != nil {
		return err
	}
	if version <= cur {
		return fmt.Errorf("config_version %d не выше принятого %d: %w", version, cur, ErrVersionRegress)
	}
	_, err = s.exec("INSERT INTO config_state (version, body, published_by, published_at) VALUES (?,?,?,?)",
		version, string(body), publishedBy, nowUTC())
	return err
}

func (s *sqlStore) ConfigState() (int, []byte, string, error) {
	var v int
	var body string
	var by string
	row := s.queryRow("SELECT version, body, published_by FROM config_state ORDER BY version DESC LIMIT 1")
	err := row.Scan(&v, &body, &by)
	if err == sql.ErrNoRows {
		return 0, nil, "", nil
	}
	if err != nil {
		return 0, nil, "", err
	}
	return v, []byte(body), by, nil
}

// GeoCache: IP → город. Кеш живёт 24 ч (решает geo.Service), запись идемпотентна.
func (s *sqlStore) SaveGeoCache(ip, country, region, city, isp, at string) error {
	_, err := s.exec("INSERT INTO geo_cache (ip, country, region, city, isp, at) VALUES (?,?,?,?,?,?) "+
		"ON CONFLICT (ip) DO UPDATE SET country = excluded.country, region = excluded.region, "+
		"city = excluded.city, isp = excluded.isp, at = excluded.at",
		ip, country, region, city, isp, at)
	return err
}

// GeoCache — город из кеша; запись старше ttlSec недействительна (spec §12:
// кеш живёт 24 ч, смена провайдера меняет город).
func (s *sqlStore) GeoCache(ip string, ttlSec int) (string, bool, error) {
	if ttlSec <= 0 {
		ttlSec = 86400
	}
	cutoff := time.Now().UTC().Add(-time.Duration(ttlSec) * time.Second).Format(time.RFC3339)
	var city string
	err := s.queryRow("SELECT city FROM geo_cache WHERE ip = ? AND at >= ?", ip, cutoff).Scan(&city)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return city, err == nil, err
}

// SetDeviceGeo отмечает наблюдения машины: каждый репорт даёт пару (ip, city),
// по ним считается «где машина наблюдалась раньше» (spec §12).
func (s *sqlStore) SetDeviceGeo(deviceID int64, ip, city string) error {
	_, err := s.exec("INSERT INTO device_geo (device_id, ip, city, at) VALUES (?,?,?,?)",
		deviceID, ip, city, nowUTC())
	return err
}

// LastGeoCities — города, в которых машину видели чаще всего: базовая линия
// для события machine_left_office.
func (s *sqlStore) LastGeoCities(deviceID int64, limit int) ([]string, error) {
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.query("SELECT city, COUNT(*) FROM device_geo WHERE device_id = ? AND city <> '' "+
		"GROUP BY city ORDER BY COUNT(*) DESC, city LIMIT ?", deviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		var n int
		if err := rows.Scan(&c, &n); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ErrVersionRegress — конфигурация или релиз ниже принятого (анти-откат).
var ErrVersionRegress = fmt.Errorf("version regress")

var _ = sql.ErrNoRows

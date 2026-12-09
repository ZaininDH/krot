package store

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// Credential. Ключ ищется по key_id, секрет сравнивается по sha256.
func (s *sqlStore) AddCredential(c Credential) error {
	_, err := s.exec("INSERT INTO credential (key_id, secret_hash, device_id, issued_at, revoked_at) "+
		"VALUES (?,?,?,?,?)", c.KeyID, c.SecretHash, c.DeviceID, c.IssuedAt, c.RevokedAt)
	if err != nil && (strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key")) {
		return ErrDuplicate
	}
	return err
}

func (s *sqlStore) CredentialByKeyID(keyID string) (Credential, error) {
	var c Credential
	err := s.queryRow("SELECT key_id, secret_hash, device_id, issued_at, revoked_at FROM credential "+
		"WHERE key_id = ?", keyID).Scan(&c.KeyID, &c.SecretHash, &c.DeviceID, &c.IssuedAt, &c.RevokedAt)
	if err == sql.ErrNoRows {
		return Credential{}, ErrNotFound
	}
	return c, err
}

func (s *sqlStore) RevokeCredential(keyID, at string) error {
	_, err := s.exec("UPDATE credential SET revoked_at = ? WHERE key_id = ?", at, keyID)
	return err
}

// Fingerprint. hash уникален: по нему панель находит машину до одобрения.
// CredentialByDevice — активный ключ устройства: отзыв по коду машины.
func (s *sqlStore) CredentialByDevice(deviceID int64) (Credential, error) {
	var c Credential
	err := s.queryRow("SELECT key_id, secret_hash, device_id, issued_at, revoked_at FROM credential "+
		"WHERE device_id = ? AND revoked_at = '' ORDER BY issued_at DESC LIMIT 1", deviceID).
		Scan(&c.KeyID, &c.SecretHash, &c.DeviceID, &c.IssuedAt, &c.RevokedAt)
	if err == sql.ErrNoRows {
		return Credential{}, ErrNotFound
	}
	return c, err
}

func (s *sqlStore) AddFingerprint(deviceID int64, canonical, hash string) error {
	_, err := s.exec("INSERT INTO fingerprint (device_id, canonical, hash) VALUES (?,?,?) "+
		"ON CONFLICT (device_id) DO UPDATE SET canonical = excluded.canonical, hash = excluded.hash",
		deviceID, canonical, hash)
	if err != nil && (strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key")) {
		return ErrDuplicate
	}
	return err
}

func (s *sqlStore) DeviceByFingerprintHash(hash string) (Device, bool, error) {
	d, err := s.queryDevice("SELECT "+deviceCols+" FROM device WHERE id = (SELECT device_id FROM fingerprint WHERE hash = ?)", hash)
	if err == ErrNotFound {
		return Device{}, false, nil
	}
	return d, err == nil, err
}

// Snapshot: дедуп по (device, sha256, collected_at). Возвращает true, когда
// запись новая; false — повтор, ничего не пишется (spec §7).
func (s *sqlStore) AddSnapshot(sp Snapshot) (bool, error) {
	res, err := s.exec("INSERT INTO snapshot (device_id, collected_at, sha256, payload, accepted_at) "+
		"VALUES (?,?,?,?,?)", sp.DeviceID, sp.CollectedAt, sp.SHA256, sp.Payload, sp.AcceptedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return false, nil
		}
		return false, err
	}
	_ = res
	return true, nil
}

func (s *sqlStore) CountSnapshots(deviceID int64) (int, error) {
	var n int
	err := s.queryRow("SELECT COUNT(*) FROM snapshot WHERE device_id = ?", deviceID).Scan(&n)
	return n, err
}

// ListSnapshots — новые сначала; карточка показывает diff последних двух.
func (s *sqlStore) ListSnapshots(deviceID int64, limit int) ([]Snapshot, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.query("SELECT device_id, collected_at, sha256, payload, accepted_at FROM snapshot "+
		"WHERE device_id = ? ORDER BY collected_at DESC, id DESC LIMIT ?", deviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Snapshot
	for rows.Next() {
		var sp Snapshot
		if err := rows.Scan(&sp.DeviceID, &sp.CollectedAt, &sp.SHA256, &sp.Payload, &sp.AcceptedAt); err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// Hardware — текущее железо из последних принятых модулей.
func (s *sqlStore) SetHardwareModule(deviceID int64, module string, body []byte) error {
	_, err := s.exec("INSERT INTO hardware (device_id, module, body) VALUES (?,?,?) "+
		"ON CONFLICT (device_id, module) DO UPDATE SET body = excluded.body",
		deviceID, module, string(body))
	return err
}

func (s *sqlStore) LatestHardware(deviceID int64) (map[string]json.RawMessage, error) {
	rows, err := s.query("SELECT module, body FROM hardware WHERE device_id = ? ORDER BY module", deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var m, b string
		if err := rows.Scan(&m, &b); err != nil {
			return nil, err
		}
		out[m] = json.RawMessage(b)
	}
	return out, rows.Err()
}

// UpdateReport отмечает доставку: last_report_at берётся максимумом
// (queued-события старше нового репорта). hostname и publicIP обновляются,
// если присланы непустыми: переименование машины видно на панели со следующего
// репорта.
func (s *sqlStore) UpdateReport(deviceID int64, at, publicIP, hostname string) error {
	_, err := s.exec("UPDATE device SET last_report_at = CASE WHEN last_report_at < ? THEN ? ELSE last_report_at END, "+
		"seen_public_ip = CASE WHEN ? <> '' THEN ? ELSE seen_public_ip END, "+
		"hostname = CASE WHEN ? <> '' THEN ? ELSE hostname END WHERE id = ?",
		at, at, publicIP, publicIP, hostname, hostname, deviceID)
	return err
}

func (s *sqlStore) FirstSnapshotAt(deviceID int64) (string, error) {
	var at string
	err := s.queryRow("SELECT MIN(collected_at) FROM snapshot WHERE device_id = ?", deviceID).Scan(&at)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return at, err
}

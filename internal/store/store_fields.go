package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// Поля: определение + значения. Значения пишет только оператор; агент пишет
// в snapshot и hardware (spec §18).

func (s *sqlStore) AddFieldDef(f FieldDef) (FieldDef, error) {
	if f.Name == "" {
		return FieldDef{}, fmt.Errorf("field name is required")
	}
	if f.Type == "" {
		return FieldDef{}, fmt.Errorf("field type is required")
	}
	res, err := s.exec("INSERT INTO field_def (name, type, options, required, position, visible) "+
		"VALUES (?,?,?,?,?,?)", f.Name, f.Type, f.Options, b2i(f.Required), f.Position, b2i(f.Visible))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return FieldDef{}, ErrDuplicate
		}
		return FieldDef{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return FieldDef{}, err
	}
	f.ID = id
	return f, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *sqlStore) ListFieldDefs() ([]FieldDef, error) {
	rows, err := s.query("SELECT id, name, type, options, required, position, visible FROM field_def " +
		"ORDER BY position, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FieldDef
	for rows.Next() {
		var f FieldDef
		var req, vis int
		if err := rows.Scan(&f.ID, &f.Name, &f.Type, &f.Options, &req, &f.Position, &vis); err != nil {
			return nil, err
		}
		f.Required, f.Visible = req != 0, vis != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *sqlStore) UpdateFieldDef(f FieldDef) error {
	_, err := s.exec("UPDATE field_def SET name = ?, type = ?, options = ?, required = ?, position = ?, "+
		"visible = ? WHERE id = ?", f.Name, f.Type, f.Options, b2i(f.Required), f.Position, b2i(f.Visible), f.ID)
	return err
}

// DeleteFieldDef запрещён, когда значения поле уже использованы (spec §5.5).
func (s *sqlStore) DeleteFieldDef(id int64) error {
	n, err := s.CountFieldValues(id)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("поле используется в %d записях: %w", n, ErrNotDeletable)
	}
	_, err = s.exec("DELETE FROM field_value WHERE field_def_id = ?", id)
	if err != nil {
		return err
	}
	_, err = s.exec("DELETE FROM field_def WHERE id = ?", id)
	return err
}

func (s *sqlStore) SetFieldValue(v FieldValue) error {
	_, err := s.exec("INSERT INTO field_value (device_id, field_def_id, value, updated_by, updated_at) "+
		"VALUES (?,?,?,?,?) ON CONFLICT (device_id, field_def_id) DO UPDATE SET value = excluded.value, "+
		"updated_by = excluded.updated_by, updated_at = excluded.updated_at",
		v.DeviceID, v.FieldDefID, v.Value, v.UpdatedBy, v.UpdatedAt)
	return err
}

func (s *sqlStore) ListFieldValues(deviceID int64) ([]FieldValue, error) {
	rows, err := s.query("SELECT device_id, field_def_id, value, updated_by, updated_at FROM field_value "+
		"WHERE device_id = ? ORDER BY field_def_id", deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FieldValue
	for rows.Next() {
		var v FieldValue
		if err := rows.Scan(&v.DeviceID, &v.FieldDefID, &v.Value, &v.UpdatedBy, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Люди и местоположения: удаление запрещено, пока на строку ссылается устройство.

func (s *sqlStore) NewPerson(p Person) (Person, error) {
	if p.Name == "" {
		return Person{}, fmt.Errorf("person name is required")
	}
	res, err := s.exec("INSERT INTO person (name, note, remote) VALUES (?,?,?)", p.Name, p.Note, b2i(p.Remote))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return Person{}, ErrDuplicate
		}
		return Person{}, err
	}
	p.ID, err = res.LastInsertId()
	return p, err
}

func (s *sqlStore) ListPeople() ([]Person, error) {
	rows, err := s.query("SELECT id, name, note, remote FROM person ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		var p Person
		var r int
		if err := rows.Scan(&p.ID, &p.Name, &p.Note, &r); err != nil {
			return nil, err
		}
		p.Remote = r != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

// PersonByID — существование справочной строки: значение поля person.
func (s *sqlStore) PersonByID(id int64) (Person, error) {
	var p Person
	var r int
	err := s.queryRow("SELECT id, name, note, remote FROM person WHERE id = ?", id).Scan(&p.ID, &p.Name, &p.Note, &r)
	if err == sql.ErrNoRows {
		return Person{}, ErrNotFound
	}
	p.Remote = r != 0
	return p, err
}

// LocationByID — существование справочной строки: значение поля location.
func (s *sqlStore) LocationByID(id int64) (Location, error) {
	var l Location
	err := s.queryRow("SELECT id, city, room, kind FROM location WHERE id = ?", id).Scan(&l.ID, &l.City, &l.Room, &l.Kind)
	if err == sql.ErrNoRows {
		return Location{}, ErrNotFound
	}
	return l, err
}

func (s *sqlStore) UpdatePerson(p Person) error {
	_, err := s.exec("UPDATE person SET name = ?, note = ?, remote = ? WHERE id = ?", p.Name, p.Note, b2i(p.Remote), p.ID)
	return err
}

func (s *sqlStore) DeletePerson(id int64) error {
	n, err := s.CountPeopleRefs(id)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("человек назначен владельцем %d устройств: %w", n, ErrNotDeletable)
	}
	_, err = s.exec("DELETE FROM person WHERE id = ?", id)
	return err
}

func (s *sqlStore) NewLocation(l Location) (Location, error) {
	if l.City == "" || l.Room == "" {
		return Location{}, fmt.Errorf("city and room are required")
	}
	res, err := s.exec("INSERT INTO location (city, room, kind) VALUES (?,?,?)", l.City, l.Room, l.Kind)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return Location{}, ErrDuplicate
		}
		return Location{}, err
	}
	l.ID, err = res.LastInsertId()
	return l, err
}

func (s *sqlStore) ListLocations() ([]Location, error) {
	rows, err := s.query("SELECT id, city, room, kind FROM location ORDER BY city, room")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Location
	for rows.Next() {
		var l Location
		if err := rows.Scan(&l.ID, &l.City, &l.Room, &l.Kind); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	for i := range out {
		out[i].Usage, _ = s.CountLocationRefs(out[i].ID)
	}
	return out, rows.Err()
}

func (s *sqlStore) UpdateLocation(l Location) error {
	_, err := s.exec("UPDATE location SET city = ?, room = ?, kind = ? WHERE id = ?", l.City, l.Room, l.Kind, l.ID)
	return err
}

func (s *sqlStore) DeleteLocation(id int64) error {
	n, err := s.CountLocationRefs(id)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("в помещение назначено %d устройств: %w", n, ErrNotDeletable)
	}
	_, err = s.exec("DELETE FROM location WHERE id = ?", id)
	return err
}

// Пользователи панели. PasswordHash не выходит из базы: export исключает его.

func (s *sqlStore) NewUser(login, hash, role string) (PanelUser, error) {
	res, err := s.exec("INSERT INTO panel_user (login, password_hash, role) VALUES (?,?,?)", login, hash, role)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "duplicate key") {
			return PanelUser{}, ErrDuplicate
		}
		return PanelUser{}, err
	}
	id, err := res.LastInsertId()
	return PanelUser{ID: id, Login: login, Role: role}, err
}

func (s *sqlStore) ListUsers() ([]PanelUser, error) {
	rows, err := s.query("SELECT id, login, role FROM panel_user ORDER BY login")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PanelUser
	for rows.Next() {
		var u PanelUser
		if err := rows.Scan(&u.ID, &u.Login, &u.Role); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *sqlStore) UserByLogin(login string) (PanelUser, error) {
	var u PanelUser
	err := s.queryRow("SELECT id, login, password_hash, role FROM panel_user WHERE login = ?", login).
		Scan(&u.ID, &u.Login, &u.PasswordHash, &u.Role)
	if err == sql.ErrNoRows {
		return PanelUser{}, ErrNotFound
	}
	return u, err
}

// UserByID — пользователь по id: сессия хранит только id.
func (s *sqlStore) UserByID(id int64) (PanelUser, error) {
	var u PanelUser
	err := s.queryRow("SELECT id, login, password_hash, role FROM panel_user WHERE id = ?", id).
		Scan(&u.ID, &u.Login, &u.PasswordHash, &u.Role)
	if err == sql.ErrNoRows {
		return PanelUser{}, ErrNotFound
	}
	return u, err
}

func (s *sqlStore) UpdateUserRole(id int64, role string) error {
	_, err := s.exec("UPDATE panel_user SET role = ? WHERE id = ?", role, id)
	return err
}

func (s *sqlStore) UpdateUserPassword(id int64, hash string) error {
	_, err := s.exec("UPDATE panel_user SET password_hash = ? WHERE id = ?", hash, id)
	return err
}

func (s *sqlStore) DeleteUser(id int64) error {
	_, err := s.exec("DELETE FROM panel_user WHERE id = ?", id)
	return err
}

func (s *sqlStore) CountFieldValues(defID int64) (int, error) {
	var n int
	err := s.queryRow("SELECT COUNT(*) FROM field_value WHERE field_def_id = ? AND value <> ''", defID).Scan(&n)
	return n, err
}

func (s *sqlStore) CountPeopleRefs(personID int64) (int, error) {
	var n int
	err := s.queryRow("SELECT COUNT(*) FROM field_value fv JOIN field_def f ON f.id = fv.field_def_id "+
		"WHERE f.type = 'person' AND fv.value = ?", fmt.Sprint(personID)).Scan(&n)
	return n, err
}

func (s *sqlStore) CountLocationRefs(locID int64) (int, error) {
	var n int
	err := s.queryRow("SELECT COUNT(*) FROM field_value fv JOIN field_def f ON f.id = fv.field_def_id "+
		"WHERE f.type = 'location' AND fv.value = ?", fmt.Sprint(locID)).Scan(&n)
	return n, err
}

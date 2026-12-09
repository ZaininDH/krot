package store

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// ListDevices — список с фильтрами и поиском. q ищет hostname, RustDesk ID,
// серийник, MAC, IPv4 и залогиненного пользователя: всё это лежит в модулях
// hardware, отдельной колонки для каждого нет (spec §5.1).
func (s *sqlStore) ListDevices(f Filter) ([]Device, int, error) {
	per := f.PerPage
	if per <= 0 {
		per = 50
	}
	page := f.Page
	if page <= 1 {
		page = 1
	}
	conds := []string{}
	args := []any{}
	if f.State != "" {
		conds = append(conds, "d.state = ?")
		args = append(args, f.State)
	}
	if f.Q != "" {
		conds = append(conds, "(d.hostname LIKE ? OR EXISTS (SELECT 1 FROM hardware h WHERE h.device_id = d.id AND h.body LIKE ?))")
		args = append(args, "%"+f.Q+"%", "%"+f.Q+"%")
	}
	if f.Owner > 0 {
		conds = append(conds, "EXISTS (SELECT 1 FROM field_value fv JOIN field_def fd ON fd.id = fv.field_def_id "+
			"WHERE fv.device_id = d.id AND fd.type = 'person' AND CAST(fv.value AS INTEGER) = ?)")
		args = append(args, f.Owner)
	}
	if f.City != "" || f.Room != "" {
		sub := "EXISTS (SELECT 1 FROM field_value fv JOIN field_def fd ON fd.id = fv.field_def_id " +
			"JOIN location l ON l.id = CAST(fv.value AS INTEGER) WHERE fv.device_id = d.id AND fd.type = 'location'"
		if f.City != "" {
			sub += " AND l.city = ?"
			args = append(args, f.City)
		}
		if f.Room != "" {
			sub += " AND l.room = ?"
			args = append(args, f.Room)
		}
		conds = append(conds, sub+")")
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := s.queryRow("SELECT COUNT(*) FROM device d"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	sort := sanitizeSort(f.Sort)
	rows, err := s.query("SELECT "+deviceColsWith("d.")+" FROM device d"+where+" ORDER BY "+sort+" LIMIT ? OFFSET ?",
		append(args, per, (page-1)*per)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := scanInto(rows, &d); err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// sanitizeSort: список разрешённых колонок, сортировка не попадает в SQL как текст.
func sanitizeSort(sort string) string {
	switch sort {
	case "hostname", "hostname DESC":
		return "d.hostname"
	case "code":
		return "d.code"
	case "state":
		return "d.state"
	case "created_at", "created_at DESC":
		return "d.created_at DESC"
	default:
		return "d.last_report_at DESC, d.id DESC"
	}
}

func deviceColsWith(prefix string) string {
	cols := strings.Split(deviceCols, ", ")
	for i, c := range cols {
		cols[i] = prefix + c
	}
	return strings.Join(cols, ", ")
}

// scanInto читает Device из строки; колонки в том же порядке, что deviceCols.
func scanInto(sc interface{ Scan(...any) error }, d *Device) error {
	return sc.Scan(&d.ID, &d.AgentUUID, &d.Source, &d.State, &d.Code, &d.Hostname, &d.BlockReason,
		&d.LastReportAt, &d.PublicIP, &d.SeenGeo, &d.LinkedID, &d.GroupID, &d.CreatedAt, &d.ApprovedAt)
}

// Summary — сводка: машины по городам и помещениям, offline-лист, события
// «machine left office», доля машин без данных 24+ ч (spec §5.8).
// AllCodes — все занятые коды: проверка занятости и близости при выдаче.
func (s *sqlStore) AllCodes() ([]string, error) {
	rows, err := s.query("SELECT code FROM device ORDER BY code")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *sqlStore) Summary() (Summary, error) {
	var sm Summary
	rows, err := s.query("SELECT l.city, l.room, l.kind, COUNT(*) FROM location l " +
		"JOIN field_value fv ON fv.field_def_id IN (SELECT id FROM field_def WHERE type = 'location') " +
		"AND CAST(fv.value AS INTEGER) = l.id GROUP BY l.city, l.room, l.kind ORDER BY l.city, l.room")
	if err != nil {
		return sm, err
	}
	defer rows.Close()
	for rows.Next() {
		var c CityCount
		if err := rows.Scan(&c.City, &c.Room, &c.Kind, &c.Count); err != nil {
			return sm, err
		}
		sm.ByCity = append(sm.ByCity, c)
	}
	sm.Total, _ = s.CountDevices()
	cutoff := time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)
	offline, err := s.query("SELECT id, code, hostname, last_report_at FROM device WHERE last_report_at < ? "+
		"OR last_report_at = '' ORDER BY last_report_at, id", cutoff)
	if err != nil {
		return sm, err
	}
	defer offline.Close()
	for offline.Next() {
		var o Offline
		if err := offline.Scan(&o.ID, &o.Code, &o.Hostname, &o.LastAt); err != nil {
			return sm, err
		}
		sm.Offline = append(sm.Offline, o)
	}
	day := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	var nodata int
	if err := s.queryRow("SELECT COUNT(*) FROM device WHERE last_report_at < ? OR last_report_at = ''", day).Scan(&nodata); err != nil {
		return sm, err
	}
	if sm.Total > 0 {
		sm.NoDataShare = float64(nodata) / float64(sm.Total)
	}
	ev, err := s.ListEvents(EventFilter{Type: "machine_left_office", Limit: 30})
	sm.LeftOffice = ev
	return sm, err
}

// ExportCSV — фиксированные колонки + колонка на каждое видимое поле.
// Значения в кавычках, кавычка внутри удваивается; UTF-8 с BOM (spec §10).
func (s *sqlStore) ExportCSV(w io.Writer) error {
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return err
	}
	defs, err := s.ListFieldDefs()
	if err != nil {
		return err
	}
	var visible []FieldDef
	for _, d := range defs {
		if d.Visible {
			visible = append(visible, d)
		}
	}
	head := []string{"code", "hostname", "source", "state", "city", "room", "group", "owner", "user", "rustdesk_id", "last_report_at"}
	for _, d := range visible {
		head = append(head, d.Name)
	}
	if _, err := fmt.Fprintln(w, strings.Join(csvQuote(head), ",")); err != nil {
		return err
	}
	groupNames := map[int64]string{}
	groups, err := s.ListGroups()
	if err != nil {
		return err
	}
	for _, g := range groups {
		groupNames[g.ID] = g.Name
	}
	rows, err := s.query("SELECT " + deviceCols + " FROM device ORDER BY code")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var d Device
		if err := scanInto(rows, &d); err != nil {
			return err
		}
		vals := map[int64]string{}
		for _, fv := range mustValues(s, d.ID) {
			vals[fv.FieldDefID] = fv.Value
		}
		hw, _ := s.LatestHardware(d.ID)
		cols := []string{d.Code, d.Hostname, d.Source, d.State}
		cols = append(cols, csvLocation(s, d.ID)...)
		cols = append(cols, groupNames[d.GroupID])
		cols = append(cols, csvOwner(s, d.ID))
		cols = append(cols, csvUser(hw))
		cols = append(cols, csvRustDesk(hw))
		cols = append(cols, d.LastReportAt)
		for _, def := range visible {
			cols = append(cols, vals[def.ID])
		}
		if _, err := fmt.Fprintln(w, strings.Join(csvQuote(cols), ",")); err != nil {
			return err
		}
	}
	return rows.Err()
}

func csvQuote(cols []string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = `"` + strings.ReplaceAll(c, `"`, `""`) + `"`
	}
	return out
}

func mustValues(s *sqlStore, deviceID int64) []FieldValue {
	v, _ := s.ListFieldValues(deviceID)
	return v
}

// csvLocation — город и помещение из поля типа location.
func csvLocation(s *sqlStore, deviceID int64) []string {
	rows, err := s.query("SELECT l.city, l.room FROM field_value fv JOIN field_def fd ON fd.id = fv.field_def_id "+
		"JOIN location l ON l.id = CAST(fv.value AS INTEGER) WHERE fv.device_id = ? AND fd.type = 'location'", deviceID)
	if err != nil {
		return []string{"", ""}
	}
	defer rows.Close()
	if rows.Next() {
		var city, room string
		if err := rows.Scan(&city, &room); err == nil {
			return []string{city, room}
		}
	}
	return []string{"", ""}
}

func csvOwner(s *sqlStore, deviceID int64) string {
	rows, err := s.query("SELECT p.name FROM field_value fv JOIN field_def fd ON fd.id = fv.field_def_id "+
		"JOIN person p ON p.id = CAST(fv.value AS INTEGER) WHERE fv.device_id = ? AND fd.type = 'person'", deviceID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	if rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			return name
		}
	}
	return ""
}

func csvUser(hw map[string]json.RawMessage) string {
	var base struct {
		LoggedUser string `json:"logged_user"`
	}
	if b, ok := hw["base"]; ok && json.Unmarshal(b, &base) == nil {
		return base.LoggedUser
	}
	return ""
}

func csvRustDesk(hw map[string]json.RawMessage) string {
	var rd struct {
		ID string `json:"id"`
	}
	if b, ok := hw["rustdesk"]; ok && json.Unmarshal(b, &rd) == nil {
		return rd.ID
	}
	return ""
}

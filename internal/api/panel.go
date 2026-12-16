package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// registerPanel — чтение панели и сессия. registerAdmin — изменения:
// они требуют роли operator (spec §10).
func (s *Server) registerPanel(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/login", RateLimit(s.limiter, "login", http.HandlerFunc(s.login)))
	mux.Handle("POST /api/v1/logout", http.HandlerFunc(s.logout))
	mux.Handle("GET /api/v1/session", s.RequireSession(false, http.HandlerFunc(s.session)))
	mux.Handle("GET /api/v1/devices", s.RequireSession(false, http.HandlerFunc(s.devices)))
	mux.Handle("GET /api/v1/devices/{code}", s.RequireSession(false, http.HandlerFunc(s.deviceDetail)))
	mux.Handle("GET /api/v1/summary", s.RequireSession(false, http.HandlerFunc(s.summary)))
	mux.Handle("GET /api/v1/events", s.RequireSession(false, http.HandlerFunc(s.events)))
	mux.Handle("GET /api/v1/export.csv", s.RequireSession(false, http.HandlerFunc(s.exportCSV)))
	mux.Handle("GET /api/v1/fields", s.RequireSession(false, http.HandlerFunc(s.fieldDefs)))
	mux.Handle("GET /api/v1/people", s.RequireSession(false, http.HandlerFunc(s.people)))
	mux.Handle("GET /api/v1/locations", s.RequireSession(false, http.HandlerFunc(s.locations)))
	mux.Handle("GET /api/v1/groups", s.RequireSession(false, http.HandlerFunc(s.groups)))
	mux.Handle("GET /api/v1/users", s.RequireSession(false, http.HandlerFunc(s.users)))
	mux.Handle("GET /api/v1/config", s.RequireSession(false, http.HandlerFunc(s.configState)))
	mux.Handle("GET /api/v1/releases", s.RequireSession(false, http.HandlerFunc(s.releaseList)))
	mux.Handle("GET /api/v1/setup", s.RequireSession(false, http.HandlerFunc(s.setupInfo)))
}

func (s *Server) registerAdmin(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/devices/{code}/approve", s.RequireSession(true, http.HandlerFunc(s.approve)))
	mux.Handle("POST /api/v1/devices/{code}/block", s.RequireSession(true, http.HandlerFunc(s.block)))
	mux.Handle("POST /api/v1/devices/{code}/unblock", s.RequireSession(true, http.HandlerFunc(s.unblock)))
	mux.Handle("POST /api/v1/devices/{code}/revoke", s.RequireSession(true, http.HandlerFunc(s.revoke)))
	mux.Handle("POST /api/v1/devices/{code}/link", s.RequireSession(true, http.HandlerFunc(s.link)))
	mux.Handle("POST /api/v1/devices/{code}/unlink", s.RequireSession(true, http.HandlerFunc(s.unlink)))
	mux.Handle("POST /api/v1/devices/{code}/fields", s.RequireSession(true, http.HandlerFunc(s.setField)))
	mux.Handle("POST /api/v1/fields", s.RequireSession(true, http.HandlerFunc(s.addFieldDef)))
	mux.Handle("PUT /api/v1/fields/{id}", s.RequireSession(true, http.HandlerFunc(s.updateFieldDef)))
	mux.Handle("DELETE /api/v1/fields/{id}", s.RequireSession(true, http.HandlerFunc(s.deleteFieldDef)))
	mux.Handle("POST /api/v1/people", s.RequireSession(true, http.HandlerFunc(s.addPerson)))
	mux.Handle("PUT /api/v1/people/{id}", s.RequireSession(true, http.HandlerFunc(s.updatePerson)))
	mux.Handle("DELETE /api/v1/people/{id}", s.RequireSession(true, http.HandlerFunc(s.deletePerson)))
	mux.Handle("POST /api/v1/locations", s.RequireSession(true, http.HandlerFunc(s.addLocation)))
	mux.Handle("PUT /api/v1/locations/{id}", s.RequireSession(true, http.HandlerFunc(s.updateLocation)))
	mux.Handle("DELETE /api/v1/locations/{id}", s.RequireSession(true, http.HandlerFunc(s.deleteLocation)))
	mux.Handle("POST /api/v1/groups", s.RequireSession(true, http.HandlerFunc(s.addGroup)))
	mux.Handle("PUT /api/v1/groups/{id}", s.RequireSession(true, http.HandlerFunc(s.updateGroup)))
	mux.Handle("DELETE /api/v1/groups/{id}", s.RequireSession(true, http.HandlerFunc(s.deleteGroup)))
	mux.Handle("POST /api/v1/devices/{code}/group", s.RequireSession(true, http.HandlerFunc(s.setDeviceGroup)))
	mux.Handle("POST /api/v1/users", s.RequireSession(true, http.HandlerFunc(s.addUser)))
	mux.Handle("PUT /api/v1/users/{id}", s.RequireSession(true, http.HandlerFunc(s.updateUser)))
	mux.Handle("DELETE /api/v1/users/{id}", s.RequireSession(true, http.HandlerFunc(s.deleteUser)))
	mux.Handle("POST /api/v1/config", s.RequireSession(true, http.HandlerFunc(s.publishConfig)))
	mux.Handle("POST /api/v1/releases", s.RequireSession(true, http.HandlerFunc(s.publishRelease)))
	mux.Handle("POST /api/v1/setup", s.RequireSession(true, http.HandlerFunc(s.uploadSetup)))
}

// body разбирает JSON тела в target; ошибки пишутся сразу.
func (s *Server) body(w http.ResponseWriter, r *http.Request, target any) bool {
	raw, ok := DecodeStrict(w, r, target)
	if !ok {
		return false
	}
	if err := json.Unmarshal(raw, target); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return false
	}
	return true
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.Filter{
		State:   q.Get("state"),
		City:    q.Get("city"),
		Room:    q.Get("room"),
		Q:       q.Get("q"),
		Sort:    q.Get("sort"),
		Page:    intQuery(q.Get("page")),
		PerPage: intQuery(q.Get("per_page")),
		Owner:   intQuery(q.Get("owner")),
	}
	list, total, err := s.st.ListDevices(f)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	defs, err := s.st.ListFieldDefs()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	// подсказки таблицы: CPU, память, свободное место, пользователь, RustDesk,
	// город и владелец — одним пакетом на весь список, не по устройству
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	hints, err := s.st.DeviceHints(ids)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"devices": list, "total": total, "fields": defs, "hints": hints})
}

func intQuery(v string) int {
	n, _ := strconv.Atoi(v)
	return n
}

// deviceDetail — карточка: устройство, значения полей, текущее железо,
// последние снимки (diff считается на панели из двух последних).
func (s *Server) deviceDetail(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	dev, err := s.st.DeviceByCode(code)
	if err == store.ErrNotFound {
		WriteError(w, r, ErrUnknownDevice.WithMessage("кода "+code+" нет"))
		return
	}
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	values, err := s.st.ListFieldValues(dev.ID)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	hw, err := s.st.LatestHardware(dev.ID)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	snaps, err := s.st.ListSnapshots(dev.ID, 10)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	first, _ := s.st.FirstSnapshotAt(dev.ID)
	threshold := time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)
	online := dev.LastReportAt != "" && dev.LastReportAt >= threshold
	WriteJSON(w, r, map[string]any{
		"device": dev, "fields": values, "hardware": hw, "snapshots": snapshotsView(snaps),
		"first_snapshot_at": first, "online": online,
	})
}

// snapshotsView — снимки без payload: gzip-тело в ответ панели не передаётся,
// нужен состав и хеш.
func snapshotsView(snaps []store.Snapshot) []map[string]any {
	var out []map[string]any
	for _, sp := range snaps {
		var head struct {
			AgentVersion string `json:"agent_version"`
		}
		// payload gzip-ом: версия в каноническом теле
		if body, err := model.Gunzip(sp.Payload); err == nil {
			_ = json.Unmarshal(body, &head)
		}
		out = append(out, map[string]any{
			"collected_at": sp.CollectedAt, "sha256": sp.SHA256,
			"accepted_at": sp.AcceptedAt, "size": len(sp.Payload),
			"agent_version": head.AgentVersion,
		})
	}
	return out
}

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	sm, err := s.st.Summary()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, sm)
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.EventFilter{
		DeviceID: int64(intQuery(q.Get("device_id"))),
		Type:     q.Get("type"),
		Actor:    q.Get("actor"),
		Since:    q.Get("since"),
		Until:    q.Get("until"),
		Limit:    intQuery(q.Get("limit")),
	}
	list, err := s.st.ListEvents(f)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"events": list})
}

func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="krot.csv"`)
	if err := s.st.ExportCSV(w); err != nil {
		WriteError(w, r, toAPI(err))
	}
}

func (s *Server) fieldDefs(w http.ResponseWriter, r *http.Request) {
	defs, err := s.st.ListFieldDefs()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"fields": defs})
}

func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListPeople()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"people": list})
}

func (s *Server) locations(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListLocations()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"locations": list})
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListUsers()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"users": list})
}

// approve: код постоянный, запись появляется в журнале (spec §18).
func (s *Server) approve(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	at := nowUTC()
	if err := s.st.Approve(dev.ID, at); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "approve", DeviceID: dev.ID, Actor: UserFrom(r).Login, At: at})
	WriteJSON(w, r, map[string]any{"state": "active", "code": dev.Code})
}

func (s *Server) block(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !s.body(w, r, &body) {
		return
	}
	if body.Reason == "" {
		WriteError(w, r, ErrFieldValidation.WithMessage("reason обязателен: причина блока человек читает на карточке"))
		return
	}
	if err := s.st.Block(dev.ID, body.Reason); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "block", DeviceID: dev.ID, Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"reason": body.Reason})})
	WriteJSON(w, r, map[string]any{"state": "blocked"})
}

func (s *Server) unblock(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	if err := s.st.Unblock(dev.ID); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "unblock", DeviceID: dev.ID, Actor: UserFrom(r).Login})
	WriteJSON(w, r, map[string]any{"state": "active"})
}

// revoke отзывает активный credential устройства; агент узнаёт об этом при
// следующем репорте (spec §9).
func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	cred, err := s.st.CredentialByDevice(dev.ID)
	if err == store.ErrNotFound {
		WriteError(w, r, ErrUnknownDevice.WithMessage("активного credential у машины нет"))
		return
	}
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	if err := s.st.RevokeCredential(cred.KeyID, nowUTC()); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "credential_revoked", DeviceID: dev.ID, Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"key_id": cred.KeyID})})
	WriteJSON(w, r, map[string]any{"revoked": cred.KeyID})
}

// link связывает ручную и агентную запись; при разрыве обе остаются (spec §1).
func (s *Server) link(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	var body struct {
		TargetCode string `json:"target_code"`
	}
	if !s.body(w, r, &body) {
		return
	}
	target, err := s.st.DeviceByCode(body.TargetCode)
	if err == store.ErrNotFound {
		WriteError(w, r, ErrFieldValidation.WithMessage("кода "+body.TargetCode+" нет"))
		return
	}
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	if target.ID == dev.ID {
		WriteError(w, r, ErrFieldValidation.WithMessage("машина не связывается сама с собой"))
		return
	}
	if err := s.st.Link(dev.ID, target.ID); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "link", DeviceID: dev.ID, Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"linked": target.Code})})
	WriteJSON(w, r, map[string]any{"linked": target.Code})
}

func (s *Server) unlink(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	if err := s.st.Unlink(dev.ID); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "unlink", DeviceID: dev.ID, Actor: UserFrom(r).Login})
	WriteJSON(w, r, map[string]any{"linked": ""})
}

// setField — значение поля пишет только оператор; агентные поля (hardware)
// здесь не принимаются (spec §18).
func (s *Server) setField(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	var body struct {
		FieldID int64  `json:"field_id"`
		Value   string `json:"value"`
	}
	if !s.body(w, r, &body) {
		return
	}
	defs, err := s.st.ListFieldDefs()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	var def *store.FieldDef
	for i := range defs {
		if defs[i].ID == body.FieldID {
			def = &defs[i]
			break
		}
	}
	if def == nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("поля с id "+strconv.FormatInt(body.FieldID, 10)+" нет"))
		return
	}
	if err := model.ValidateFieldValue(def.Type, body.Value, splitOptions(def.Options)); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	if model.IsReferenceType(def.Type) && body.Value != "" {
		id, _ := strconv.ParseInt(body.Value, 10, 64)
		if def.Type == "person" {
			if _, err := s.st.PersonByID(id); err == store.ErrNotFound {
				WriteError(w, r, ErrFieldValidation.WithMessage("человека с id "+body.Value+" нет в справочнике"))
				return
			}
		}
		if def.Type == "location" {
			if _, err := s.st.LocationByID(id); err == store.ErrNotFound {
				WriteError(w, r, ErrFieldValidation.WithMessage("помещения с id "+body.Value+" нет в справочнике"))
				return
			}
		}
	}
	old := ""
	values, _ := s.st.ListFieldValues(dev.ID)
	for _, v := range values {
		if v.FieldDefID == body.FieldID {
			old = v.Value
		}
	}
	at := nowUTC()
	if err := s.st.SetFieldValue(store.FieldValue{DeviceID: dev.ID, FieldDefID: body.FieldID,
		Value: body.Value, UpdatedBy: UserFrom(r).Login, UpdatedAt: at}); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "field_updated", DeviceID: dev.ID, Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"field": def.Name, "old": old, "new": body.Value}), At: at})
	WriteJSON(w, r, map[string]any{"field_id": body.FieldID, "value": body.Value})
}

func splitOptions(options string) []string {
	var out []string
	cur := ""
	for _, c := range options {
		if c == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(c)
	}
	out = append(out, cur)
	var nonEmpty []string
	for _, o := range out {
		if o != "" {
			nonEmpty = append(nonEmpty, o)
		}
	}
	return nonEmpty
}

func (s *Server) addFieldDef(w http.ResponseWriter, r *http.Request) {
	var f store.FieldDef
	if !s.body(w, r, &f) {
		return
	}
	if f.Name == "" {
		WriteError(w, r, ErrFieldValidation.WithMessage("имя поля обязательно"))
		return
	}
	if !isFieldType(f.Type) {
		WriteError(w, r, ErrFieldValidation.WithMessage("тип поля: text/number/select/bool/date/person/location"))
		return
	}
	if f.Type == "select" && len(splitOptions(f.Options)) == 0 {
		WriteError(w, r, ErrFieldValidation.WithMessage("select требует список значений"))
		return
	}
	def, err := s.st.AddFieldDef(f)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "field_def_added", Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"name": def.Name, "type": def.Type})})
	WriteJSON(w, r, def)
}

func isFieldType(t string) bool {
	for _, x := range model.FieldTypes {
		if x == t {
			return true
		}
	}
	return false
}

func (s *Server) updateFieldDef(w http.ResponseWriter, r *http.Request) {
	var f store.FieldDef
	if !s.body(w, r, &f) {
		return
	}
	if !isFieldType(f.Type) {
		WriteError(w, r, ErrFieldValidation.WithMessage("тип поля не входит в список"))
		return
	}
	if err := s.st.UpdateFieldDef(f); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "field_def_updated", Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"name": f.Name})})
	WriteJSON(w, r, map[string]any{"id": f.ID})
}

func (s *Server) deleteFieldDef(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("id поля — число"))
		return
	}
	if err := s.st.DeleteFieldDef(id); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "field_def_deleted", Actor: UserFrom(r).Login})
	WriteJSON(w, r, map[string]any{"deleted": id})
}

func (s *Server) addPerson(w http.ResponseWriter, r *http.Request) {
	var p store.Person
	if !s.body(w, r, &p) {
		return
	}
	created, err := s.st.NewPerson(p)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "person_added", Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"name": created.Name})})
	WriteJSON(w, r, created)
}

func (s *Server) updatePerson(w http.ResponseWriter, r *http.Request) {
	var p store.Person
	if !s.body(w, r, &p) {
		return
	}
	p.ID, _ = strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.st.UpdatePerson(p); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, p)
}

func (s *Server) deletePerson(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("id — число"))
		return
	}
	if err := s.st.DeletePerson(id); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "person_deleted", Actor: UserFrom(r).Login})
	WriteJSON(w, r, map[string]any{"deleted": id})
}

func (s *Server) addLocation(w http.ResponseWriter, r *http.Request) {
	var l store.Location
	if !s.body(w, r, &l) {
		return
	}
	switch l.Kind {
	case "office", "remote", "storage", "other":
	default:
		WriteError(w, r, ErrFieldValidation.WithMessage("kind: office/remote/storage/other"))
		return
	}
	created, err := s.st.NewLocation(l)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, created)
}

func (s *Server) updateLocation(w http.ResponseWriter, r *http.Request) {
	var l store.Location
	if !s.body(w, r, &l) {
		return
	}
	l.ID, _ = strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.st.UpdateLocation(l); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, l)
}

func (s *Server) deleteLocation(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("id — число"))
		return
	}
	if err := s.st.DeleteLocation(id); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "location_deleted", Actor: UserFrom(r).Login})
	WriteJSON(w, r, map[string]any{"deleted": id})
}

// addUser: панель создаёт аккаунты; пароль проходит bcrypt, из ответа
// MinPasswordLength: панель и CLI Require одно и то же — пароль аккаунта
// панели не короче 10 знаков (spec §10).
const MinPasswordLength = 10

// хеш не выходит (spec §10).
func (s *Server) addUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if !s.body(w, r, &body) {
		return
	}
	if body.Login == "" || len(body.Password) < MinPasswordLength {
		WriteError(w, r, ErrFieldValidation.WithMessage("пароль: не короче 10 знаков, login обязателен"))
		return
	}
	if body.Role != "viewer" && body.Role != "operator" {
		WriteError(w, r, ErrFieldValidation.WithMessage("role: viewer/operator"))
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	user, err := s.st.NewUser(body.Login, string(hash), body.Role)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "user_added", Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"login": user.Login, "role": user.Role})})
	WriteJSON(w, r, map[string]any{"login": user.Login, "role": user.Role})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Role     string `json:"role"`
		Password string `json:"password"`
	}
	if !s.body(w, r, &body) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("id — число"))
		return
	}
	if body.Role != "" {
		if body.Role != "viewer" && body.Role != "operator" {
			WriteError(w, r, ErrFieldValidation.WithMessage("role: viewer/operator"))
			return
		}
		if err := s.st.UpdateUserRole(id, body.Role); err != nil {
			WriteError(w, r, toAPI(err))
			return
		}
	}
	if body.Password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
		if err != nil {
			WriteError(w, r, toAPI(err))
			return
		}
		if err := s.st.UpdateUserPassword(id, string(hash)); err != nil {
			WriteError(w, r, toAPI(err))
			return
		}
	}
	WriteJSON(w, r, map[string]any{"id": id})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("id — число"))
		return
	}
	if err := s.st.DeleteUser(id); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "user_deleted", Actor: UserFrom(r).Login})
	WriteJSON(w, r, map[string]any{"deleted": id})
}

// deviceByCode — устройство по коду из пути; 404 с понятным сообщением.
func (s *Server) deviceByCode(w http.ResponseWriter, r *http.Request) (store.Device, bool) {
	dev, err := s.st.DeviceByCode(r.PathValue("code"))
	if err == store.ErrNotFound {
		WriteError(w, r, ErrUnknownDevice.WithMessage("кода "+r.PathValue("code")+" нет"))
		return store.Device{}, false
	}
	if err != nil {
		WriteError(w, r, toAPI(err))
		return store.Device{}, false
	}
	return dev, true
}

// event записывает журнал; ошибка журнала не срывает запрос, но видна
// (журнал — часть транзакции изменения, spec §13).
func (s *Server) event(w http.ResponseWriter, r *http.Request, e store.Event) {
	if e.At == "" {
		e.At = nowUTC()
	}
	if e.Actor == "" {
		e.Actor = UserFrom(r).Login
	}
	if err := s.st.AppendEvent(e); err != nil {
		WriteError(w, r, toAPI(err))
	}
}

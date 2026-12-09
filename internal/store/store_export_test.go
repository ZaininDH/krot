package store

import (
	"bytes"
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestExportImportMovesDevicesAndCredentials(t *testing.T) {
	src := openTemp(t)
	d1, err := src.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-ABCD", Hostname: "MEOW-PC"})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.AddCredential(Credential{KeyID: "abcd1234", SecretHash: HashSecret("secret"),
		DeviceID: d1.ID, IssuedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.AddSnapshot(Snapshot{DeviceID: d1.ID, CollectedAt: "2026-12-02T10:03:11Z",
		SHA256: "aa", Payload: []byte("gz"), AcceptedAt: "2026-12-02T10:03:12Z"}); err != nil {
		t.Fatal(err)
	}
	if err := src.SetHardwareModule(d1.ID, "cpu", []byte(`{"name":"Xeon"}`)); err != nil {
		t.Fatal(err)
	}
	def, err := src.AddFieldDef(FieldDef{Name: "владелец", Type: "person"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = src.NewPerson(Person{Name: "Иван"})
	if err != nil {
		t.Fatal(err)
	}
	g, err := src.AddGroup(DeviceGroup{Name: "Офис МСК", Description: "столица"})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.SetDeviceGroup(d1.ID, g.ID); err != nil {
		t.Fatal(err)
	}
	if err := src.SetFieldValue(FieldValue{DeviceID: d1.ID, FieldDefID: def.ID, Value: "1",
		UpdatedBy: "boss", UpdatedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.NewUser("boss", "$2a$10$hash", "operator"); err != nil {
		t.Fatal(err)
	}
	if err := src.AppendEvent(Event{Type: "approve", DeviceID: d1.ID, Actor: "boss", At: "2026-12-02T11:00:00Z"}); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := src.ExportJSON(&buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "$2a$10$hash") == false {
		t.Fatal("bcrypt hash missing from the dump: moving servers loses logins")
	}

	dst := openTemp(t)
	if err := dst.ImportJSON(strings.NewReader(buf.String())); err != nil {
		t.Fatal(err)
	}
	got, err := dst.DeviceByCode("KR-ABCD")
	if err != nil {
		t.Fatalf("device lost: %v", err)
	}
	if got.ID != d1.ID {
		t.Fatalf("id changed %d -> %d: links and credential break", d1.ID, got.ID)
	}
	cred, err := dst.CredentialByKeyID("abcd1234")
	if err != nil || cred.DeviceID != got.ID {
		t.Fatalf("credential lost: %v", err)
	}
	hw, _ := dst.LatestHardware(got.ID)
	if string(hw["cpu"]) != `{"name":"Xeon"}` {
		t.Fatalf("hardware lost: %s", hw["cpu"])
	}
	values, _ := dst.ListFieldValues(got.ID)
	if len(values) != 1 || values[0].Value != "1" {
		t.Fatalf("field value lost: %v", values)
	}
	groups, err := dst.ListGroups()
	if err != nil || len(groups) != 1 {
		t.Fatalf("groups lost on import: %v %v", groups, err)
	}
	if groups[0].Name != "Офис МСК" || groups[0].Description != "столица" || groups[0].ID != g.ID {
		t.Fatalf("group changed on import: %+v", groups[0])
	}
	if got.GroupID != g.ID {
		t.Fatalf("device group_id lost on import: %+v", got)
	}
	user, err := dst.UserByLogin("boss")
	if err != nil || user.PasswordHash != "$2a$10$hash" {
		t.Fatalf("login lost on import: %v", err)
	}
	events, _ := dst.ListEvents(EventFilter{DeviceID: got.ID})
	if len(events) != 1 {
		t.Fatalf("event journal lost: %v", events)
	}
	n, _ := dst.CountSnapshots(got.ID)
	if n != 1 {
		t.Fatalf("snapshot count %d", n)
	}

	// повторный import не удваивает записи
	if err := dst.ImportJSON(strings.NewReader(buf.String())); err == nil {
		t.Fatal("re-import created duplicates without error")
	}
	n, _ = dst.CountDevices()
	if n != 1 {
		t.Fatalf("device count after re-import: %d", n)
	}
}

// Postgres: импорт задаёт id вручную, и последовательности надо заводить за
// максимум. Без setval первая же запись новым рядом даёт duplicate key.
// Тест живёт только при заданном DSN (нужна поднятая база).
func TestPostgresImportThenInsert(t *testing.T) {
	dsn := os.Getenv("KROT_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("KROT_TEST_PG_DSN не задан")
	}
	resetPostgres(t, dsn)
	src := openTemp(t)
	dev, err := src.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-ABCD", Hostname: "MEOW-PC"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.NewUser("boss", "$2a$10$hash", "operator"); err != nil {
		t.Fatal(err)
	}
	if err := src.AppendEvent(Event{Type: "approve", DeviceID: dev.ID, Actor: "boss", At: "2026-12-02T11:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := src.ExportJSON(&buf); err != nil {
		t.Fatal(err)
	}
	dst, err := Open("postgres", dsn)
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	if err := dst.ImportJSON(strings.NewReader(buf.String())); err != nil {
		t.Fatalf("import: %v", err)
	}
	// запись после импорта: событие и пользователь идут из sequence
	if err := dst.AppendEvent(Event{Type: "login", Actor: "boss", At: "2026-12-03T04:00:00Z"}); err != nil {
		t.Fatalf("event после импорта: %v", err)
	}
	u, err := dst.NewUser("viewer", "$2a$10$hash", "viewer")
	if err != nil {
		t.Fatalf("user после импорта: %v", err)
	}
	if u.ID < 2 {
		t.Fatalf("sequence не заведена: id %d", u.ID)
	}
}

// resetPostgres: schema public пересоздаётся. DSN обязан указывать на
// одноразовую тестовую базу — она вычищается целиком.
func resetPostgres(t *testing.T, dsn string) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec("DROP SCHEMA public CASCADE"); err != nil {
		t.Fatalf("drop schema: %v", err)
	}
	if _, err := db.Exec("CREATE SCHEMA public"); err != nil {
		t.Fatalf("create schema: %v", err)
	}
}

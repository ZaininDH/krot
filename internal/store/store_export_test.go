package store

import (
	"bytes"
	"strings"
	"testing"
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

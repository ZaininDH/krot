package store

import (
	"bytes"
	"compress/gzip"
	"path/filepath"
	"strconv"
	"testing"
)

// Таблица панелиneeds: CPU, RAM, свободное место, пользователь, RustDesk ID,
// город/помещение и владелец. Данные приходят из hardware и из полей
// справочников — панель не должна делать N запросов на устройство.
func TestDeviceHints(t *testing.T) {
	s, err := Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	d, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-HINT"})
	other, _ := s.NewDevice(Device{AgentUUID: "u2", Source: "manual", Code: "KR-OTHER"})

	if err := s.SetHardwareModule(d.ID, "cpu", []byte(`{"name":"Xeon E5-2666 v3","cores":10,"logical":10,"speed_mhz":2900}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHardwareModule(d.ID, "memory", []byte(`{"total_mb":16384,"used_mb":7168,"slots":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHardwareModule(d.ID, "disks", []byte(`[{"name":"NVMe","serial":"W5D8","size_mb":242688,"free_mb":22528,"type":"ssd","system":true},{"name":"HDD","serial":"Q9","size_mb":1000000,"free_mb":100000,"type":"hdd","system":false}]`)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHardwareModule(d.ID, "base", []byte(`{"hostname":"MEOW-PC","os_name":"Windows 11","os_build":"10.0.26100","arch":"amd64","uptime_sec":4122,"logged_user":"Meow","console_user":"Meow"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHardwareModule(d.ID, "rustdesk", []byte(`{"id":"1111111111","version":"1.2.6"}`)); err != nil {
		t.Fatal(err)
	}
	// версия агента берётся из последнего снимка: два снимка, старый и новый.
	// payload в базе лежит gzip-ом, как в production.
	gz := func(s string) []byte {
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		zw.Write([]byte(s))
		zw.Close()
		return buf.Bytes()
	}
	if _, err := s.AddSnapshot(Snapshot{DeviceID: d.ID, CollectedAt: "2026-12-02T10:00:00Z",
		SHA256: "aaa", AcceptedAt: "2026-12-02T10:00:01Z",
		Payload: gz(`{"agent_version":"1.0.33","collected_at":"2026-12-02T10:00:00Z"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSnapshot(Snapshot{DeviceID: d.ID, CollectedAt: "2026-12-02T12:00:00Z",
		SHA256: "bbb", AcceptedAt: "2026-12-02T12:00:01Z",
		Payload: gz(`{"agent_version":"1.0.34","collected_at":"2026-12-02T12:00:00Z"}`)}); err != nil {
		t.Fatal(err)
	}

	ownerDef, _ := s.AddFieldDef(FieldDef{Name: "владелец", Type: "person"})
	locDef, _ := s.AddFieldDef(FieldDef{Name: "место", Type: "location"})
	p, _ := s.NewPerson(Person{Name: "Матвей"})
	l, _ := s.NewLocation(Location{City: "Москва", Room: "кабинет 3", Kind: "office"})
	if err := s.SetFieldValue(FieldValue{DeviceID: d.ID, FieldDefID: ownerDef.ID, Value: strconv.FormatInt(p.ID, 10), UpdatedBy: "boss", UpdatedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFieldValue(FieldValue{DeviceID: d.ID, FieldDefID: locDef.ID, Value: strconv.FormatInt(l.ID, 10), UpdatedBy: "boss", UpdatedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}

	hints, err := s.DeviceHints([]int64{d.ID, other.ID})
	if err != nil {
		t.Fatal(err)
	}
	h := hints[d.ID]
	if h.CPU != "Xeon E5-2666 v3" {
		t.Fatalf("cpu %q", h.CPU)
	}
	if h.MemoryMB != 16384 {
		t.Fatalf("memory %d", h.MemoryMB)
	}
	// занятое память таблицe нужен отдельно: free_mb — сумма дисков, память
	// по нему не считается (и даёт отрицательное занятое).
	if h.UsedMB != 7168 {
		t.Fatalf("used_mb должен прийти из модуля memory, получил %d", h.UsedMB)
	}
	if h.FreeMB != 122528 {
		t.Fatalf("free_mb должен быть суммой дисков, получил %d", h.FreeMB)
	}
	if h.User != "Meow" {
		t.Fatalf("user %q", h.User)
	}
	if h.RustdeskID != "1111111111" || h.RustdeskVer != "1.2.6" {
		t.Fatalf("rustdesk %+v", h)
	}
	if h.AgentVersion != "1.0.34" {
		t.Fatalf("версия агента берётся из последнего снимка, получил %q", h.AgentVersion)
	}
	if h.City != "Москва" || h.Room != "кабинет 3" {
		t.Fatalf("location %+v", h)
	}
	if h.Owner != "Матвей" {
		t.Fatalf("owner %q", h.Owner)
	}
	// второе устройство ничего не собрало: пустая подсказка, а не отсутствие
	// записи и не ноль вместо пустого (spec §18).
	o := hints[other.ID]
	if o.CPU != "" || o.FreeMB != 0 || o.User != "" || o.AgentVersion != "" {
		t.Fatalf("пустая подсказка должна быть пустой: %+v", o)
	}
	if len(hints) != 2 {
		t.Fatalf("hints для %d устройств, нужно 2", len(hints))
	}
	// пустой список не даёт запроса и не даёт ошибки
	if m, err := s.DeviceHints(nil); err != nil || len(m) != 0 {
		t.Fatalf("пустой список: %v %v", m, err)
	}
}

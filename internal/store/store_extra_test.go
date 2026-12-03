package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openTemp(t *testing.T) Store {
	db, err := Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestCredentialLookupAndRevoke(t *testing.T) {
	s := openTemp(t)
	d, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-AAAA"})
	if err := s.AddCredential(Credential{KeyID: "a1b2c3d4", SecretHash: HashSecret("s"), DeviceID: d.ID, IssuedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	c, err := s.CredentialByKeyID("a1b2c3d4")
	if err != nil || c.DeviceID != d.ID || c.RevokedAt != "" {
		t.Fatalf("credential %+v err %v", c, err)
	}
	if err := s.RevokeCredential("a1b2c3d4", "2026-12-03T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	c, _ = s.CredentialByKeyID("a1b2c3d4")
	if c.RevokedAt == "" {
		t.Fatal("revoked_at not set")
	}
	if _, err := s.CredentialByKeyID("deadbeef"); err != ErrNotFound {
		t.Fatalf("unknown key: %v", err)
	}
}

func TestSnapshotDedup(t *testing.T) {
	s := openTemp(t)
	d, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-BBBB"})
	sp := Snapshot{DeviceID: d.ID, CollectedAt: "2026-12-02T10:03:11Z", SHA256: "aa", Payload: []byte("x"), AcceptedAt: "2026-12-02T10:03:12Z"}
	if ok, err := s.AddSnapshot(sp); err != nil || !ok {
		t.Fatalf("first snapshot: ok=%v err=%v", ok, err)
	}
	if ok, err := s.AddSnapshot(sp); err != nil || ok {
		t.Fatalf("duplicate must report ok=false, err=nil: ok=%v err=%v", ok, err)
	}
	sp2 := sp
	sp2.CollectedAt = "2026-12-02T12:03:11Z"
	if ok, err := s.AddSnapshot(sp2); err != nil || !ok {
		t.Fatalf("new time is a new event: ok=%v err=%v", ok, err)
	}
	n, _ := s.CountSnapshots(d.ID)
	if n != 2 {
		t.Fatalf("count %d", n)
	}
}

func TestHardwareUpsert(t *testing.T) {
	s := openTemp(t)
	d, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-CCCC"})
	if err := s.SetHardwareModule(d.ID, "disks", []byte(`[{"serial":"W5D8"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHardwareModule(d.ID, "disks", []byte(`[{"serial":"W5D8"},{"serial":"Z9"}]`)); err != nil {
		t.Fatal(err)
	}
	hw, err := s.LatestHardware(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(hw["disks"]) != `[{"serial":"W5D8"},{"serial":"Z9"}]` {
		t.Fatalf("upsert kept the old body: %s", hw["disks"])
	}
}

func TestConfigStateMonotonic(t *testing.T) {
	s := openTemp(t)
	v, body, by, err := s.ConfigState()
	if err != nil || v != 0 || body != nil {
		t.Fatalf("empty state: %d %v %v", v, body, err)
	}
	if err := s.SaveConfigState(15, []byte(`{"config_version":15}`), "boss"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveConfigState(15, []byte(`{}`), "boss"); !errors.Is(err, ErrVersionRegress) {
		t.Fatalf("same version accepted: %v", err)
	}
	if err := s.SaveConfigState(14, []byte(`{}`), "boss"); !errors.Is(err, ErrVersionRegress) {
		t.Fatalf("lower version accepted: %v", err)
	}
	v, body, by, _ = s.ConfigState()
	if v != 15 || string(body) != `{"config_version":15}` || by != "boss" {
		t.Fatalf("state %d %s %s", v, body, by)
	}
}

func TestFingerprintLookup(t *testing.T) {
	s := openTemp(t)
	d, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-DDDD"})
	if err := s.AddFingerprint(d.ID, "4E6F|0AE0AF44|W5D8", "hash1"); err != nil {
		t.Fatal(err)
	}
	got, found, err := s.DeviceByFingerprintHash("hash1")
	if err != nil || !found || got.ID != d.ID {
		t.Fatalf("lookup %+v found=%v err=%v", got, found, err)
	}
	if _, found, _ := s.DeviceByFingerprintHash("other"); found {
		t.Fatal("unknown hash matched")
	}
	// повторный enroll той же машины обновляет hash, не создаёт вторую запись
	if err := s.AddFingerprint(d.ID, "4E6F|0AE0AF44|W5D8,Z9", "hash2"); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := s.DeviceByFingerprintHash("hash2"); !found {
		t.Fatal("updated hash not found")
	}
	n, _ := s.CountDevices()
	if n != 1 {
		t.Fatalf("device count %d", n)
	}
}

func TestGeoHistoryAndDeletionGuards(t *testing.T) {
	s := openTemp(t)
	d, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-EEEE"})
	def, err := s.AddFieldDef(FieldDef{Name: "местоположение", Type: "location", Required: true, Position: 1, Visible: true})
	if err != nil {
		t.Fatal(err)
	}
	loc, err := s.NewLocation(Location{City: "Москва", Room: "Офис 1", Kind: "office"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetFieldValue(FieldValue{DeviceID: d.ID, FieldDefID: def.ID, Value: "1", UpdatedBy: "boss", UpdatedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLocation(loc.ID); err == nil {
		t.Fatal("location with devices deleted")
	}
	if err := s.DeleteFieldDef(def.ID); err == nil {
		t.Fatal("field with values deleted")
	}
	for i := 0; i < 3; i++ {
		if err := s.SetDeviceGeo(d.ID, "203.0.113.9", "Москва"); err != nil {
			t.Fatal(err)
		}
	}
	cities, err := s.LastGeoCities(d.ID, 3)
	if err != nil || len(cities) != 1 || cities[0] != "Москва" {
		t.Fatalf("baseline %v err %v", cities, err)
	}
	fresh := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	if err := s.SaveGeoCache("203.0.113.9", "Россия", "Москва", "Москва", "Selectel", fresh); err != nil {
		t.Fatal(err)
	}
	city, ok, err := s.GeoCache("203.0.113.9", 86400)
	if err != nil || !ok || city != "Москва" {
		t.Fatalf("geo cache %s ok=%v err=%v", city, ok, err)
	}
	if _, ok, _ := s.GeoCache("198.51.100.7", 86400); ok {
		t.Fatal("unknown ip reported as cached")
	}
	// запись старше 24 ч недействительна: сменился провайдер — город меняется
	if err := s.SaveGeoCache("198.51.100.7", "", "", "Казань", "", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.GeoCache("198.51.100.7", 86400); ok {
		t.Fatal("stale geo cache entry accepted")
	}
}

package store

import (
	"path/filepath"
	"testing"
)

func TestDeviceLifecycle(t *testing.T) {
	db, err := Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.NewDevice(Device{AgentUUID: "a1", Hostname: "MEOW-PC", Source: "agent", Code: "KR-7F3K"})
	if err != nil {
		t.Fatal(err)
	}
	if d.State != "pending" {
		t.Fatalf("state=%q want pending", d.State)
	}
	got, err := db.DeviceByCode("KR-7F3K")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != d.ID {
		t.Fatalf("id %d != %d", got.ID, d.ID)
	}
	if _, err := db.NewDevice(Device{AgentUUID: "a1", Code: "KR-AAAA"}); err == nil {
		t.Fatal("duplicate agent_uuid accepted")
	}
	if err := db.Approve(d.ID, "2026-12-02T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	got, _ = db.DeviceByCode("KR-7F3K")
	if got.State != "active" || got.ApprovedAt == "" {
		t.Fatalf("approve: %+v", got)
	}
}

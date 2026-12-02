package model

import "testing"

func TestFingerprintCanonicalAndHash(t *testing.T) {
	a := Fingerprint{SMBIOSUUID: "4E6F9C2A-1111", MACs: []string{"0A:E0:AF:44:11:22", "D4:AB:CD:00:00:01"}, DiskSerials: []string{"W5D8", "Z9"}}
	b := Fingerprint{SMBIOSUUID: "4e6f9c2a-1111", MACs: []string{"d4:ab:cd:00:00:01", "0a:e0:af:44:11:22"}, DiskSerials: []string{"Z9", "W5D8"}}
	if a.Canonical() != b.Canonical() {
		t.Fatalf("canonical differs\n%s\n%s", a.Canonical(), b.Canonical())
	}
	if a.Hash() != b.Hash() {
		t.Fatalf("hash differs %s %s", a.Hash(), b.Hash())
	}
	if len(a.Hash()) != 64 {
		t.Fatalf("hash length %d", len(a.Hash()))
	}
	if a.Canonical() != "4E6F9C2A1111|0AE0AF441122,D4ABCD000001|W5D8,Z9" {
		t.Fatalf("canonical form %q", a.Canonical())
	}
	// только серийники: UUID и MAC нет — опознать машину нельзя
	c := Fingerprint{DiskSerials: []string{"W5D8"}}
	if c.Canonical() == a.Canonical() {
		t.Fatal("partial fingerprint matches full")
	}
	if err := c.Validate(); err != ErrEmptyFingerprint {
		t.Fatalf("uuid+no mac must be rejected: %v", err)
	}
	// MAC без UUID опознаётся
	m := Fingerprint{MACs: []string{"0A:E0:AF:44:11:22"}}
	if err := m.Validate(); err != nil {
		t.Fatalf("mac-only fingerprint rejected: %v", err)
	}
	if err := a.Validate(); err != nil {
		t.Fatalf("full fingerprint rejected: %v", err)
	}
	d := Fingerprint{MACs: []string{"", "  ", "0A:E0:AF:44:11:22"}}
	if d.Canonical() != "|0AE0AF441122|" {
		t.Fatalf("empty entries kept: %q", d.Canonical())
	}
}

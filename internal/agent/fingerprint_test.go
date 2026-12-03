package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ZaininDH/krot/internal/model"
)

// дамп с виртуальными интерфейсами и пустыми серийниками: гипер-v, ISATAP и
// «Virtual Disk» не должны дать ни MAC, ни серийник (spec §7)
const dumpWithVirtual = `{"board":{"uuid":"7A21C9F0-1111-2222-3333-444455556666"},
 "network":[
  {"name":"Ethernet","mac":"0A-E0-AF-A4-09-83","physical":true},
  {"name":"Wi-Fi","mac":"d4:ab:cd:aa:3f:34","physical":true},
  {"name":"vEthernet (Default Switch)","mac":"00-15-5D-00-09-00","physical":false},
  {"name":"isatap.example.local","mac":"","physical":false}
 ],
 "disks":[{"name":"SSD 970 EVO","serial":"W5D8A1B2C3"},{"name":"Virtual Disk","serial":"   "},
          {"name":"HDD ST1000","serial":"K1X9","bus":"SATA","size_mb":0,"free_mb":0,"system":false}],
 "errors":[]}`

// Агент собирает тот же fingerprint, что сервер: виртуальные интерфейсы и
// пустые серийники не попадают.
func TestFingerprintFromDump(t *testing.T) {
	fp, err := FingerprintFromDump([]byte(dumpWithVirtual))
	if err != nil {
		t.Fatalf("FingerprintFromDump: %v", err)
	}
	if fp.SMBIOSUUID != "7A21C9F0-1111-2222-3333-444455556666" {
		t.Fatalf("uuid: %q", fp.SMBIOSUUID)
	}
	if len(fp.MACs) != 2 {
		t.Fatalf("macs: %v (виртуальный адаптер и адаптер без MAC не должны попасть)", fp.MACs)
	}
	if len(fp.DiskSerials) != 2 {
		t.Fatalf("serials: %v (серийник из пробелов не должен попасть)", fp.DiskSerials)
	}
	// канонический вид: регистр и разделители нормализуются, порядок полей фиксирован
	want := "7A21C9F0111122223333444455556666|0AE0AFA40983,D4ABCDAA3F34|K1X9,W5D8A1B2C3"
	if fp.Canonical() != want {
		t.Fatalf("canonical:\n %q\n %q", fp.Canonical(), want)
	}
	if err := fp.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

// Хеш агента = хеш сервера для одинаковых значений: fingerprint — единая функция.
func TestFingerprintMatchesServerHash(t *testing.T) {
	fp, err := FingerprintFromDump([]byte(dumpWithVirtual))
	if err != nil {
		t.Fatal(err)
	}
	server := model.Fingerprint{
		SMBIOSUUID:  "7a21c9f0-1111-2222-3333-444455556666",
		MACs:        []string{"D4:AB:CD:AA:3F:34", "0A:E0:AF:A4:09:83"},
		DiskSerials: []string{"W5D8A1B2C3", "K1X9"},
	}
	if fp.Hash() != server.Hash() {
		t.Fatalf("хеш агент %s, сервер %s", fp.Hash(), server.Hash())
	}
}

// UUID фальшивый (03000200-… — константа дешёвых плат), MAC настоящий:
// fingerprint остаётся уникальным по MAC, даже когда UUID ничего не говорит.
func TestFingerprintFromRealDump(t *testing.T) {
	fp, err := FingerprintFromDump(fixture(t, fixMeow))
	if err != nil {
		t.Fatal(err)
	}
	if fp.SMBIOSUUID != "03000200-0400-0500-0006-000700080009" {
		t.Fatalf("uuid: %q", fp.SMBIOSUUID)
	}
	if len(fp.MACs) != 1 || fp.MACs[0] != "0A-E0-AF-A4-09-83" {
		t.Fatalf("macs: %v", fp.MACs)
	}
	if len(fp.DiskSerials) != 3 {
		t.Fatalf("serials: %v", fp.DiskSerials)
	}
}

// UUID пуст и MAC нет — машину опознать нельзя, enroll не делается (spec §7).
func TestFingerprintNeedsUUIDOrMAC(t *testing.T) {
	dump := `{"board":{"uuid":""},"network":[{"name":"Loop","mac":"","physical":true}],"disks":[{"serial":"ABC"}]}`
	_, err := FingerprintFromDump([]byte(dump))
	if err == nil {
		t.Fatal("пустой fingerprint принят")
	}
	if !strings.Contains(err.Error(), "machine") {
		t.Fatalf("ошибка: %v", err)
	}
}

// UUID есть, MAC нет — этого достаточно (spec §7: UUID и MAC опознают машину)
func TestFingerprintAcceptsUUIDOnly(t *testing.T) {
	dump := `{"board":{"uuid":"7A21C9F0-1111-2222-3333-444455556666"},"network":[],"disks":[]}`
	fp, err := FingerprintFromDump([]byte(dump))
	if err != nil {
		t.Fatal(err)
	}
	if fp.Canonical() != "7A21C9F0111122223333444455556666||" {
		t.Fatalf("canonical: %q", fp.Canonical())
	}
}

// дамп не разбирается — enroll не делается, агент сообщает ошибку
func TestFingerprintGarbageDump(t *testing.T) {
	_, err := FingerprintFromDump([]byte("{"))
	if err == nil {
		t.Fatal("битый дамп принят")
	}
}

// один MAC в двух записях (адаптер и его alias) не удваивает fingerprint
func TestFingerprintDedupsMACs(t *testing.T) {
	dump := `{"board":{"uuid":""},"network":[{"name":"Ethernet","mac":"0A-E0-AF-A4-09-83","physical":true},
	 {"name":"alias","mac":"0a:e0:af:a4:09:83","physical":true}],"disks":[]}`
	fp, err := FingerprintFromDump([]byte(dump))
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.MACs) != 1 {
		t.Fatalf("macs: %v", fp.MACs)
	}
}

// helpers

// дамп без board.uuid — проверка, что fingerprint строится по MAC
func dumpWithoutUUID(t *testing.T) []byte {
	t.Helper()
	var d map[string]json.RawMessage
	if err := json.Unmarshal([]byte(dumpWithVirtual), &d); err != nil {
		t.Fatal(err)
	}
	delete(d, "board")
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

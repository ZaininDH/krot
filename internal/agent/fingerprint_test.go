package agent

import (
	"strings"
	"testing"

	"github.com/ZaininDH/krot/internal/model"
)

// Дампы PowerShell (ConvertTo-Json), снятые с реальной машины: имена свойств
// как в WMI, один объект или массив — как решает ConvertTo-Json.
const wmiCSProduct = `{"UUID":"7A21C9F0-1111-2222-3333-444455556666","Name":"CSProduct","Vendor":"Dell Inc."}`

const wmiAdapters = `[
 {"MACAddress":"0A:E0:AF:A4:09:83","PhysicalAdapter":true,"InterfaceType":6,"Name":"Ethernet","NetConnectionStatus":2},
 {"MACAddress":"d4:ab:cd:aa:3f:34","PhysicalAdapter":true,"InterfaceType":26,"Name":"Wi-Fi","NetConnectionStatus":2},
 {"MACAddress":"00:15:5D:00:09:00","PhysicalAdapter":false,"InterfaceType":6,"Name":"Hyper-V Virtual Ethernet Adapter","NetConnectionStatus":2},
 {"PhysicalAdapter":true,"InterfaceType":6,"Name":"isatap.example.local","NetConnectionStatus":2}
]`

const wmiDisks = `[
 {"SerialNumber":"W5D8A1B2C3","Model":"SSD 970 EVO","Size":480100244736,"DeviceID":"DISK #1"},
 {"SerialNumber":"           ","Model":"Virtual Disk","Size":0,"DeviceID":"DISK #2"},
 {"SerialNumber":"K1X9","Model":"HDD ST1000","Size":1000000000000,"DeviceID":"DISK #3"}
]`

// Агент собирает тот же fingerprint, что сервер: виртуальные интерфейсы и
// пустые серийники не попадают (spec §7).
func TestFingerprintFromWMI(t *testing.T) {
	fp, err := FingerprintFromWMI([]byte(wmiCSProduct), []byte(wmiAdapters), []byte(wmiDisks))
	if err != nil {
		t.Fatalf("FingerprintFromWMI: %v", err)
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
	fp, err := FingerprintFromWMI([]byte(wmiCSProduct), []byte(wmiAdapters), []byte(wmiDisks))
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

// UUID пуст и MAC нет — машину опознать нельзя, enroll не делается (spec §7).
func TestFingerprintNeedsUUIDOrMAC(t *testing.T) {
	cs := `{"UUID":"","Name":"CSProduct"}`
	only := `[{"MACAddress":"00:15:5D:00:09:00","PhysicalAdapter":false,"InterfaceType":6}]`
	_, err := FingerprintFromWMI([]byte(cs), []byte(only), []byte(wmiDisks))
	if err == nil {
		t.Fatal("пустой fingerprint принят")
	}
	if !strings.Contains(err.Error(), "machine") {
		t.Fatalf("ошибка: %v", err)
	}
}

// Dumps из PowerShell, где CSProduct — массив (несколько экземпляров):
// берётся первый, агент не падает.
func TestFingerprintToleratesArrayCSProduct(t *testing.T) {
	cs := `[{"UUID":"7A21C9F0-1111-2222-3333-444455556666"}]`
	fp, err := FingerprintFromWMI([]byte(cs), []byte(wmiAdapters), []byte(wmiDisks))
	if err != nil {
		t.Fatal(err)
	}
	if fp.SMBIOSUUID == "" {
		t.Fatal("uuid потерян из массива")
	}
}

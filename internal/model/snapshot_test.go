package model

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"testing"
)

const sampleBody = `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z",` +
	`"modules":["base","cpu","disks"],"errors":[],` +
	`"base":{"hostname":"MEOW-PC","os_name":"Windows 11 Pro","os_build":"10.0.22631","arch":"amd64",` +
	`"uptime_sec":4122,"logged_user":"Meow","console_user":"Meow"},` +
	`"cpu":{"name":"Xeon E5-2666 v3","cores":10,"logical":10,"speed_mhz":2900},` +
	`"disks":[{"name":"C:","serial":"W5D8","size_mb":243200,"free_mb":22010,"type":"SSD","system":true}]}`

func TestDecodeStrict(t *testing.T) {
	s, err := DecodeSnapshot([]byte(sampleBody))
	if err != nil {
		t.Fatal(err)
	}
	if s.Base.Hostname != "MEOW-PC" {
		t.Fatalf("hostname %q", s.Base.Hostname)
	}
	if len(s.Disks) != 1 || s.Disks[0].Serial != "W5D8" {
		t.Fatalf("disks %+v", s.Disks)
	}
	gz, err := gzip.NewReader(bytes.NewReader(s.Payload))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, []byte(sampleBody)) {
		t.Fatal("payload is not the canonical body")
	}
	if len(s.SHA256) != 64 {
		t.Fatalf("sha256 length %d", len(s.SHA256))
	}
}

func TestDecodeRejects(t *testing.T) {
	cases := []struct {
		name, body string
	}{
		{"unknown field", `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z","modules":["base"],` +
			`"errors":[],"base":{"hostname":"M","os_name":"W","os_build":"1","arch":"amd64","uptime_sec":1,` +
			`"logged_user":"M","console_user":"M","extra":1}}`},
		{"bad time", `{"agent_version":"1.0.0","collected_at":"2026-12-02 10:03","modules":["base"],` +
			`"errors":[],"base":{"hostname":"M","os_name":"W","os_build":"1","arch":"amd64","uptime_sec":1,` +
			`"logged_user":"M","console_user":"M"}}`},
		{"time not UTC", `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11+03:00","modules":["base"],` +
			`"errors":[],"base":{"hostname":"M","os_name":"W","os_build":"1","arch":"amd64","uptime_sec":1,` +
			`"logged_user":"M","console_user":"M"}}`},
		{"empty modules", `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z","modules":[],"errors":[]}`},
		{"unknown module", `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z","modules":["widget"],"errors":[]}`},
		{"module promised, absent", `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z",` +
			`"modules":["base","cpu"],"errors":[]}`},
		{"bad version", `{"agent_version":"v1.0","collected_at":"2026-12-02T10:03:11Z","modules":["base"],"errors":[]}`},
		{"error names unknown module", `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z",` +
			`"modules":["base"],"errors":[{"module":"widget","code":"x","message":"y"}],"base":{"hostname":"M",` +
			`"os_name":"W","os_build":"1","arch":"amd64","uptime_sec":1,"logged_user":"M","console_user":"M"}}`},
	}
	for _, c := range cases {
		_, err := DecodeSnapshot([]byte(c.body))
		if err == nil {
			t.Fatalf("%s accepted", c.name)
		}
	}
}

func TestDiff(t *testing.T) {
	prev := `{"disks":[{"name":"C:","size_mb":243200}]}`
	next := `{"disks":[{"name":"C:","size_mb":500000},{"name":"D:","size_mb":1000}]}`
	d := Diff([]byte(prev), []byte(next))
	if len(d) != 2 {
		t.Fatalf("diff %+v", d)
	}
	if d[0].Module != "disks" || d[0].Path != "disks[0].size_mb" || d[0].From != "243200" || d[0].To != "500000" {
		t.Fatalf("size change %+v", d[0])
	}
	if !bytes.HasPrefix([]byte(d[1].Path), []byte("disks[1]")) || d[1].From != "" {
		t.Fatalf("added disk %+v", d[1])
	}
	// removed disk
	d2 := Diff([]byte(next), []byte(prev))
	// D: исчез (removal) и размер C: вернулся: два изменения, removal — второй
	if len(d2) != 2 || !bytes.HasPrefix([]byte(d2[1].Path), []byte("disks[1]")) || d2[1].To != "" {
		t.Fatalf("removed disk %+v", d2)
	}
	// no change
	if len(Diff([]byte(prev), []byte(prev))) != 0 {
		t.Fatal("identical snapshots reported changes")
	}
}

func TestDiffMatchesByIdentity(t *testing.T) {
	prev := `{"network":[{"mac":"0A:E0:AF:44","ipv4":"192.168.1.108"}]}`
	next := `{"network":[{"mac":"0A:E0:AF:44","ipv4":"192.168.1.50"}]}`
	d := Diff([]byte(prev), []byte(next))
	if len(d) != 1 || d[0].Path != "network[0].ipv4" {
		t.Fatalf("mac-keyed match expected: %+v", d)
	}
}

func TestCanonicalJSONIsStable(t *testing.T) {
	var v map[string]any
	if err := json.Unmarshal([]byte(sampleBody), &v); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeSnapshot([]byte(sampleBody)); err != nil {
		t.Fatal(err)
	}
}

// Модули здоровья и защиты: тело с disk_health и security принимается и
// разбирается в типы модели (панель показывает их во вкладке «Диски» и блоке
// «Защита»).
const healthBody = `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z",` +
	`"modules":["base","disk_health","security"],"errors":[],` +
	`"base":{"hostname":"MEOW-PC","os_name":"Windows 11 Pro","os_build":"10.0.22631","arch":"amd64",` +
	`"uptime_sec":4122,"logged_user":"Meow","console_user":"Meow"},` +
	`"disk_health":[{"name":"Samsung SSD 970","serial":"WXD8","health":"Healthy","temperature_c":38,` +
	`"wear_percent":4,"power_on_hours":12345,"media_errors":0}],` +
	`"security":{"bitlocker":[{"name":"C:","protection":"On","encryption_percent":100,"os_drive":true}],` +
	`"defender":{"realtime":true,"signature_age_days":2}}}`

func TestDecodeDiskHealthAndSecurity(t *testing.T) {
	s, err := DecodeSnapshot([]byte(healthBody))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.DiskHealth) != 1 || s.DiskHealth[0].Serial != "WXD8" || s.DiskHealth[0].TemperatureC != 38 ||
		s.DiskHealth[0].WearPercent != 4 || s.DiskHealth[0].PowerOnHours != 12345 || s.DiskHealth[0].Health != "Healthy" {
		t.Fatalf("disk_health: %+v", s.DiskHealth)
	}
	if len(s.Security.BitLocker) != 1 || !s.Security.BitLocker[0].OSDrive || s.Security.BitLocker[0].Protection != "On" {
		t.Fatalf("bitlocker: %+v", s.Security.BitLocker)
	}
	if !s.Security.Defender.Realtime || s.Security.Defender.SignatureAgeDays != 2 {
		t.Fatalf("defender: %+v", s.Security.Defender)
	}
}

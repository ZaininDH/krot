package agent

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/ZaininDH/krot/internal/model"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("фиксированный дамп %s: %v", name, err)
	}
	return b
}

const (
	fixMeow = "meow-raw.json"
	fixTime = "2026-12-03T00:40:08Z"
	fixVer  = "1.0.0"
)

// Дамп живой MeowPC разбирается в снимок, который принимает сервер:
// все модули на борту, ни один не потерян, значения совпадают с тем, что показала машина.
func TestCollectFullDump(t *testing.T) {
	s, err := BuildSnapshot(fixture(t, fixMeow), fixVer, fixTime)
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if len(s.Modules) != len(model.Modules) {
		t.Fatalf("модулей %d, ожидалось %d", len(s.Modules), len(model.Modules))
	}
	if len(s.Errors) != 0 {
		t.Fatalf("ошибки: %v", s.Errors)
	}
	if s.AgentVersion != fixVer || s.CollectedAt != fixTime {
		t.Fatalf("версия/время: %s %s", s.AgentVersion, s.CollectedAt)
	}
	if s.Base.Hostname != "DESKTOP-DF6TRRN" || s.Base.OSBuild != "10.0.26100" {
		t.Fatalf("base: %+v", s.Base)
	}
	if s.Base.LoggedUser != "Meow" || s.Base.ConsoleUser != "Meow" {
		t.Fatalf("пользователи: %+v", s.Base)
	}
	if s.CPU.Cores != 10 || s.CPU.Logical != 20 || s.CPU.SpeedMHz != 2901 {
		t.Fatalf("cpu: %+v", s.CPU)
	}
	if s.Memory.TotalMB != 24477 || len(s.Memory.Slots) != 3 {
		t.Fatalf("memory: %+v", s.Memory)
	}
	if s.Memory.Slots[0].Type != "DDR4" {
		t.Fatalf("тип памяти: %q (SMBIOSMemoryType 26 = DDR4)", s.Memory.Slots[0].Type)
	}
	if len(s.Disks) != 3 {
		t.Fatalf("дисков %d", len(s.Disks))
	}
	var sys model.Disk
	for _, d := range s.Disks {
		if d.System {
			sys = d
		}
	}
	if sys.FreeMB != 28885 {
		t.Fatalf("свободно на системном диске %d MB (фикстура) (фикстура)", sys.FreeMB)
	}
	if len(s.Network) != 1 || s.Network[0].MAC != "0A-E0-AF-A4-09-83" || !s.Network[0].IsPrimary {
		t.Fatalf("network: %+v", s.Network)
	}
	if s.RustDesk.ID != "262408579" || s.RustDesk.Version != "1.5.3+71" {
		t.Fatalf("rustdesk: %+v", s.RustDesk)
	}
	if len(s.Monitors) != 2 {
		t.Fatalf("мониторов %d", len(s.Monitors))
	}
	if len(s.Users) != 5 {
		t.Fatalf("пользователей %d", len(s.Users))
	}
	admins := map[string]bool{}
	for _, u := range s.Users {
		admins[u.Name] = u.IsAdmin
	}
	if !admins["Meow"] || !admins["Администратор"] || admins["Гость"] {
		t.Fatalf("администраторы: %v (группа на русской системе — совпадение по SID)", admins)
	}
}

// Сервер разбирает то, что построил агент: тело каноническое, хеш = sha256 тела.
// Агент проверяет себя тем же кодом, которым сервер проверяет репорт.
func TestCollectedBodyIsWhatServerAccepts(t *testing.T) {
	s, err := BuildSnapshot(fixture(t, fixMeow), fixVer, fixTime)
	if err != nil {
		t.Fatal(err)
	}
	round, err := model.DecodeSnapshot(s.Body)
	if err != nil {
		t.Fatalf("сервер не принимает тело агента: %v", err)
	}
	want := fmt.Sprintf("%x", sha256.Sum256(s.Body))
	if s.SHA256 != want || round.SHA256 != want {
		t.Fatalf("хеш агента %s, сервера %s, sha256 %s", s.SHA256, round.SHA256, want)
	}
	if len(s.Payload) == 0 {
		t.Fatal("gzip-payload пустой")
	}
}

// Модуль, который не собрался, не попадает в тело: его нет в modules[]
// и он записан в errors[] (spec §18: «пустой» и «не собралось» — разные случаи).
func TestMissingModuleGoesToErrors(t *testing.T) {
	raw := dropModule(t, fixture(t, fixMeow), "cpu")
	s, err := BuildSnapshot(raw, fixVer, fixTime)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range s.Modules {
		if m == "cpu" {
			t.Fatal("cpu в modules[], хотя он не собран")
		}
	}
	found := false
	for _, e := range s.Errors {
		if e.Module == "cpu" {
			found = true
			if e.Code == "" || e.Message == "" {
				t.Fatalf("ошибка cpu без кода/сообщения: %+v", e)
			}
		}
	}
	if !found {
		t.Fatalf("cpu не записан в errors[]: %v", s.Errors)
	}
	if _, ok := jsonField(s.Body, "cpu"); ok {
		t.Fatal("несобранный модуль попал в тело")
	}
	if len(s.Modules) != len(model.Modules)-1 {
		t.Fatalf("модулей %d", len(s.Modules))
	}
	// тело, где модуль обещан и отсутствует, сервер отвергает
	if _, err := model.DecodeSnapshot(s.Body); err != nil {
		t.Fatalf("сервер не принимает: %v", err)
	}
}

// RustDesk не установлен — это собранная запись с причиной, а не потерянный модуль.
func TestRustDeskNotInstalled(t *testing.T) {
	body := fixture(t, fixMeow)
	raw := dropModule(t, body, "rustdesk")
	var d map[string]json.RawMessage
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	d["errors"] = []byte(`[{"module":"rustdesk","code":"not_installed","message":"RustDesk.exe не найден"}]`)
	merged, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	s, err := BuildSnapshot(merged, fixVer, fixTime)
	if err != nil {
		t.Fatal(err)
	}
	if s.RustDesk.ID != "" {
		t.Fatalf("id: %q", s.RustDesk.ID)
	}
	bad := true
	for _, e := range s.Errors {
		if e.Module == "rustdesk" && e.Code == "not_installed" {
			bad = false
		}
	}
	if bad {
		t.Fatalf("причина не записана: %v", s.Errors)
	}
}

// Два диска одной модели: имя — ключ diff (identityKey disks → name), имена
// не должны повторяться, иначе diff сваливает два диска в один.
func TestDiskNamesUniqueWhenModelRepeats(t *testing.T) {
	s, err := BuildSnapshot(fixture(t, fixMeow), fixVer, fixTime)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, d := range s.Disks {
		if seen[d.Name] {
			t.Fatalf("имена дисков повторяются: %q — два одинаковых FriendlyName", d.Name)
		}
		seen[d.Name] = true
	}
	if len(s.Disks) < 2 {
		t.Fatal("в фикстуре меньше двух дисков")
	}
}

// EDID есть — hash считается; EDID нет — поле пустое, монитор всё равно записан.
func TestMonitorsEDIDHash(t *testing.T) {
	raw := withMonitorEDID(t, fixture(t, fixMeow))
	s, err := BuildSnapshot(raw, fixVer, fixTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Monitors) == 0 {
		t.Fatal("мониторы потеряны")
	}
	if s.Monitors[0].EDIDHash == "" {
		t.Fatal("hash EDID не посчитан")
	}
	if len(s.Monitors[0].EDIDHash) < 8 {
		t.Fatalf("hash: %q", s.Monitors[0].EDIDHash)
	}
	if s.Monitors[1].EDIDHash != "" {
		t.Fatalf("у монитора без EDID hash: %q", s.Monitors[1].EDIDHash)
	}
}

// дамп не разбирается — агент сообщает ошибку, а не падает
func TestCollectGarbageRaw(t *testing.T) {
	_, err := BuildSnapshot([]byte("{"), fixVer, fixTime)
	if err == nil {
		t.Fatal("битое тело принято")
	}
}

// helpers

func dropModule(t *testing.T, raw []byte, name string) []byte {
	t.Helper()
	var d map[string]json.RawMessage
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	delete(d, name)
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func jsonField(body []byte, name string) (json.RawMessage, bool) {
	var d map[string]json.RawMessage
	if json.Unmarshal(body, &d) != nil {
		return nil, false
	}
	v, ok := d[name]
	return v, ok
}

func withMonitorEDID(t *testing.T, raw []byte) []byte {
	t.Helper()
	var d struct {
		Monitors []struct {
			Manufacturer string `json:"manufacturer"`
			Model        string `json:"model"`
			Serial       string `json:"serial"`
			EDID         []int  `json:"edid"`
		} `json:"monitors"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Monitors) < 2 {
		t.Fatal("в фикстуре меньше двух мониторов")
	}
	d.Monitors[0].EDID = []int{0, 0xff, 0x87, 0x70, 0x41, 0x0e, 0x12, 0x04}
	d.Monitors[1].EDID = nil
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

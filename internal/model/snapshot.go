package model

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// MaxBody — предел тела репорта и конфигурации (spec §9: >1 MiB = 413).
const MaxBody = 1 << 20

// Modules — тринадцать модулей сбора. Список зашит: агент и сервер
// говорят на одном наборе имён.
var Modules = []string{"base", "cpu", "memory", "board", "bios", "gpu", "disks", "monitors",
	"network", "rustdesk", "users", "disk_health", "security"}

// ModuleError — модуль, который не собрался. «Пустой снимок» и «не собралось»
// — разные случаи (spec §18), панель показывает их по-разному.
type ModuleError struct {
	Module  string `json:"module"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Base struct {
	Hostname    string `json:"hostname"`
	OSName      string `json:"os_name"`
	OSBuild     string `json:"os_build"`
	Arch        string `json:"arch"`
	UptimeSec   int64  `json:"uptime_sec"`
	LoggedUser  string `json:"logged_user"`
	ConsoleUser string `json:"console_user"`
}

type CPU struct {
	Name     string `json:"name"`
	Cores    int    `json:"cores"`
	Logical  int    `json:"logical"`
	SpeedMHz int    `json:"speed_mhz"`
}

type Slot struct {
	SizeMB int    `json:"size_mb"`
	Type   string `json:"type"`
	Speed  int    `json:"speed"`
	Serial string `json:"serial"`
}

type Memory struct {
	TotalMB int    `json:"total_mb"`
	UsedMB  int    `json:"used_mb"`
	Slots   []Slot `json:"slots"`
}

type Board struct {
	Manufacturer string `json:"manufacturer"`
	Product      string `json:"product"`
	Serial       string `json:"serial"`
	UUID         string `json:"uuid"`
}

type BIOS struct {
	Manufacturer string `json:"manufacturer"`
	Version      string `json:"version"`
	ReleaseDate  string `json:"release_date"`
}

type GPU struct {
	Name          string `json:"name"`
	VramMB        int    `json:"vram_mb"`
	DriverVersion string `json:"driver_version"`
}

type Disk struct {
	Name   string `json:"name"`
	Serial string `json:"serial"`
	SizeMB int64  `json:"size_mb"`
	FreeMB int64  `json:"free_mb"`
	Type   string `json:"type"`
	System bool   `json:"system"`
}

// DiskHealth — здоровье накопителя: SMART-счётчики, которые Windows отдаёт
// через Get-StorageReliabilityCounter. TemperatureC == 0 — датчик не отдал.
type DiskHealth struct {
	Name           string `json:"name"`
	Serial         string `json:"serial"`
	Health         string `json:"health"`
	TemperatureC   int    `json:"temperature_c"`
	WearPercent    int    `json:"wear_percent"`
	PowerOnHours   int64  `json:"power_on_hours"`
	MediaErrors    int64  `json:"media_errors"`
	AvailableSpare int    `json:"available_spare"`
}

// BitLockerVolume — том с BitLocker: защита включена и насколько зашифрован.
type BitLockerVolume struct {
	Name              string `json:"name"`
	Protection        string `json:"protection"`
	EncryptionPercent int    `json:"encryption_percent"`
	OSDrive           bool   `json:"os_drive"`
}

// DefenderStatus — состояние защитника Windows.
type DefenderStatus struct {
	Realtime         bool `json:"realtime"`
	SignatureAgeDays int  `json:"signature_age_days"`
}

// Security — защита машины: шифрование томов и антивирус.
type Security struct {
	BitLocker []BitLockerVolume `json:"bitlocker"`
	Defender  DefenderStatus    `json:"defender"`
}

type Monitor struct {
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	NativeW      int    `json:"native_w"`
	NativeH      int    `json:"native_h"`
	EDIDHash     string `json:"edid_hash"`
}

type Iface struct {
	Name      string `json:"name"`
	MAC       string `json:"mac"`
	IPv4      string `json:"ipv4"`
	Gateway   string `json:"gateway"`
	IsPrimary bool   `json:"is_primary"`
	SpeedMbps int    `json:"speed_mbps"`
	DHCP      bool   `json:"dhcp"`
}

type RustDesk struct {
	ID         string `json:"id"`
	Version    string `json:"version"`
	ConfigPath string `json:"config_path"`
}

type User struct {
	Name      string `json:"name"`
	LastLogon string `json:"last_logon"`
	IsAdmin   bool   `json:"is_admin"`
}

// Snapshot — разобранный репорт. Payload и SHA256 вычисляются из
// канонических байтов тела: те же байты дают тот же хеш (дедуп spec §7).
type Snapshot struct {
	AgentVersion string        `json:"agent_version"`
	CollectedAt  string        `json:"collected_at"`
	Modules      []string      `json:"modules"`
	Errors       []ModuleError `json:"errors"`
	Base         Base          `json:"base"`
	CPU          CPU           `json:"cpu"`
	Memory       Memory        `json:"memory"`
	Board        Board         `json:"board"`
	BIOS         BIOS          `json:"bios"`
	GPU          []GPU         `json:"gpu"`
	Disks        []Disk        `json:"disks"`
	Monitors     []Monitor     `json:"monitors"`
	Network      []Iface       `json:"network"`
	RustDesk     RustDesk      `json:"rustdesk"`
	Users        []User        `json:"users"`
	DiskHealth   []DiskHealth  `json:"disk_health"`
	Security     Security      `json:"security"`

	Body    []byte `json:"-"` // канонические байты тела
	Payload []byte `json:"-"` // gzip тела
	SHA256  string `json:"-"`
}

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// DecodeSnapshot разбирает тело репорта. Ошибки типизированы: API отображает
// их в invalid_json / body_too_large.
func DecodeSnapshot(body []byte) (*Snapshot, error) {
	if len(body) > MaxBody {
		return nil, ErrTooLarge
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var s Snapshot
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnknownField, err)
	}
	if !versionRe.MatchString(s.AgentVersion) {
		return nil, fmt.Errorf("%w: agent_version %q", ErrBadVersion, s.AgentVersion)
	}
	if !stringsSuffixZ(s.CollectedAt) {
		return nil, fmt.Errorf("%w: collected_at %q", ErrBadTime, s.CollectedAt)
	}
	if _, err := time.Parse(time.RFC3339, s.CollectedAt); err != nil {
		return nil, fmt.Errorf("%w: collected_at %q", ErrBadTime, s.CollectedAt)
	}
	if len(s.Modules) == 0 {
		return nil, fmt.Errorf("%w: modules is empty", ErrBadModule)
	}
	var generic map[string]any
	if err := json.Unmarshal(body, &generic); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnknownField, err)
	}
	known := map[string]bool{}
	for _, m := range Modules {
		known[m] = true
	}
	for _, m := range s.Modules {
		if !known[m] {
			return nil, fmt.Errorf("%w: %s", ErrBadModule, m)
		}
		if _, ok := generic[m]; !ok {
			return nil, fmt.Errorf("%w: module %s promised, absent", ErrBadModule, m)
		}
	}
	for _, e := range s.Errors {
		if !known[e.Module] {
			return nil, fmt.Errorf("%w: error names %s", ErrBadModule, e.Module)
		}
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(body); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	s.Body = append([]byte(nil), body...)
	s.Payload = buf.Bytes()
	s.SHA256 = fmt.Sprintf("%x", sha256.Sum256(body))
	return &s, nil
}

func stringsSuffixZ(s string) bool { return len(s) > 0 && s[len(s)-1] == 'Z' }

// Ошибки разбора. API отображает их в код invalid_json (кроме ErrTooLarge).
var (
	ErrUnknownField = fmt.Errorf("unknown field")
	ErrBadTime      = fmt.Errorf("bad timestamp")
	ErrBadModule    = fmt.Errorf("bad module set")
	ErrBadVersion   = fmt.Errorf("bad agent_version")
	ErrTooLarge     = fmt.Errorf("body too large")
)

// Change — одно изменение между двумя снимками.
type Change struct {
	Module string `json:"module"`
	Path   string `json:"path"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// identityKey — по какому полю сопоставлять элементы массива: диск по имени,
// интерфейс по MAC, монитор по EDID, слот памяти по серийнику, GPU и
// пользователя по имени.
var identityKey = map[string]string{
	"disks": "name", "network": "mac", "monitors": "edid_hash", "gpu": "name", "users": "name",
	// модуль memory — объект, внутри массив slots: слот опознаётся по серийнику
	"memory": "serial",
}

// Diff сравнивает два тела снимков по модулям. Возвращает изменения в порядке
// модулей из Modules; добавленный элемент имеет from == "", удалённый to == "".
func Diff(prev, next []byte) []Change {
	pm, nm := generic(prev), generic(next)
	var out []Change
	for _, mod := range Modules {
		pv, pok := pm[mod]
		nv, nok := nm[mod]
		switch {
		case !pok && !nok:
			continue
		case !pok:
			out = append(out, Change{Module: mod, Path: mod, From: "", To: summary(nv)})
		case !nok:
			out = append(out, Change{Module: mod, Path: mod, From: summary(pv), To: ""})
		default:
			out = append(out, diffValue(mod, mod, pv, nv)...)
		}
	}
	return out
}

func generic(body []byte) map[string]any {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return map[string]any{}
	}
	return m
}

func diffValue(module, path string, pv, nv any) []Change {
	switch a := pv.(type) {
	case map[string]any:
		b, ok := nv.(map[string]any)
		if !ok {
			return []Change{{module, path, summary(a), summary(nv)}}
		}
		var out []Change
		keys := []string{}
		for k := range a {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if _, ok := b[k]; !ok {
				out = append(out, Change{module, path + "." + k, summary(a[k]), ""})
				continue
			}
			out = append(out, diffValue(module, path+"."+k, a[k], b[k])...)
		}
		added := []string{}
		for k := range b {
			if _, ok := a[k]; !ok {
				added = append(added, k)
			}
		}
		sort.Strings(added)
		for _, k := range added {
			out = append(out, Change{module, path + "." + k, "", summary(b[k])})
		}
		return out
	case []any:
		b, ok := nv.([]any)
		if !ok {
			return []Change{{module, path, summary(a), summary(nv)}}
		}
		key := identityKey[module]
		var out []Change
		// matching: identity key when available, position otherwise
		nextIdx := map[string]int{}
		if key != "" {
			for i, el := range b {
				if v := identityValue(el, key); v != "" {
					nextIdx[v] = i
				}
			}
		}
		used := map[int]bool{}
		for i, el := range a {
			t := -1
			if key != "" {
				if j, ok := nextIdx[identityValue(el, key)]; ok {
					t = j
				}
			} else if i < len(b) {
				t = i
			}
			if t < 0 {
				out = append(out, Change{module, fmt.Sprintf("%s[%d]", path, i), summary(el), ""})
				continue
			}
			used[t] = true
			out = append(out, diffValue(module, fmt.Sprintf("%s[%d]", path, t), el, b[t])...)
		}
		for i := range b {
			if !used[i] {
				out = append(out, Change{module, fmt.Sprintf("%s[%d]", path, i), "", summary(b[i])})
			}
		}
		return out
	default:
		fs, ts := scalar(pv), scalar(nv)
		if fs != ts {
			return []Change{{module, path, fs, ts}}
		}
		return nil
	}
}

func identityValue(el any, key string) string {
	if m, ok := el.(map[string]any); ok {
		if v, ok := m[key]; ok {
			return scalar(v)
		}
	}
	return ""
}

// summary — компактный JSON элемента для карточки; добавление/удаление
// сравнивать побайтово незачем, человеку нужен состав.
func summary(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case map[string]any, []any:
		b, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(b)
	default:
		return scalar(v)
	}
}

// scalar нормализует число: 243200 и 243200.0 дают одно значение.
func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return ""
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// Gunzip разжимает payload снимка: diff сравнивает канонические тела.
func Gunzip(payload []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(zr)
}

// ModuleBody возвращает тело модуля из тела снимка; «модуль не собран» —
// ok == false, это не то же самое, что пустой модуль (spec §18).
func (s *Snapshot) ModuleBody(mod string) ([]byte, bool) {
	var generic map[string]json.RawMessage
	if json.Unmarshal(s.Body, &generic) != nil {
		return nil, false
	}
	b, ok := generic[mod]
	if !ok {
		return nil, false
	}
	return b, true
}

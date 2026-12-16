// Package store — доступ к базе устройств. Единственный способ обращаться к
// данным: интерфейс Store. Прикладные модули не знают, SQLite это или PostgreSQL.
package store

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Device — одна запись учёта. Агентные и заведённые руками машины живут в
// одной таблице, различаются полем Source (spec §1).
type Device struct {
	ID           int64  `json:"id"`
	AgentUUID    string `json:"agent_uuid"`
	Source       string `json:"source"`
	State        string `json:"state"`
	Code         string `json:"code"`
	Hostname     string `json:"hostname"`
	BlockReason  string `json:"block_reason"`
	LastReportAt string `json:"last_report_at"`
	PublicIP     string `json:"seen_public_ip"`
	SeenGeo      string `json:"seen_geo"`
	LinkedID     int64  `json:"linked_device_id"`
	GroupID      int64  `json:"group_id"`
	CreatedAt    string `json:"created_at"`
	ApprovedAt   string `json:"approved_at"`
}

// Credential — ключ устройства. Храним только sha256 секрета: утечка базы не
// даёт рабочий токен (spec §9).
type Credential struct {
	KeyID      string `json:"key_id"`
	SecretHash string `json:"secret_hash"`
	DeviceID   int64  `json:"device_id"`
	IssuedAt   string `json:"issued_at"`
	RevokedAt  string `json:"revoked_at"`
}

// Snapshot — принятый снимок железа. Payload = gzip канонического JSON.
type Snapshot struct {
	DeviceID    int64  `json:"device_id"`
	CollectedAt string `json:"collected_at"`
	SHA256      string `json:"sha256"`
	Payload     []byte `json:"payload"`
	AcceptedAt  string `json:"accepted_at"`
}

// FieldDef — настраиваемое поле (spec §3).
type FieldDef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Options  string `json:"options"`
	Required bool   `json:"required"`
	Position int    `json:"position"`
	Visible  bool   `json:"visible"`
}

// FieldValue — значение поля одной машины.
type FieldValue struct {
	DeviceID   int64  `json:"device_id"`
	FieldDefID int64  `json:"field_def_id"`
	Value      string `json:"value"`
	UpdatedBy  string `json:"updated_by"`
	UpdatedAt  string `json:"updated_at"`
}

// Person и Location — справочники; Location двухуровневый (город → помещение).
type Person struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Note   string `json:"note"`
	Remote bool   `json:"remote"`
}

type Location struct {
	ID    int64  `json:"id"`
	City  string `json:"city"`
	Room  string `json:"room"`
	Kind  string `json:"kind"`
	Usage int    `json:"devices"`
}

// DeviceGroup — ручная группа машин («Офис МСК», «удалёнка»). Позиция задаёт
// порядок секций в списке; описание показывается под заголовком секции.
type DeviceGroup struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Position    int64  `json:"position"`
}

// PanelUser — аккаунт панели. PasswordHash не выходит из базы (export его
// исключает, spec §11).
type PanelUser struct {
	ID           int64  `json:"id"`
	Login        string `json:"login"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
}

// Event — журнал (spec §13).
type Event struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	DeviceID int64  `json:"device_id"`
	Actor    string `json:"actor"`
	Payload  string `json:"payload"`
	At       string `json:"at"`
}

// Store — все обращения к базе. Методы добавляются по мере задач плана;
// порядок совпадает с порядком задач.
type Store interface {
	NewDevice(Device) (Device, error)
	DeviceByCode(code string) (Device, error)
	DeviceByID(id int64) (Device, error)
	DeviceByAgentUUID(uuid string) (Device, error)
	SetAgentUUID(id int64, uuid string) error
	Approve(id int64, at string) error
	Block(id int64, reason string) error
	Unblock(id int64) error
	Link(id, target int64) error
	Unlink(id int64) error
	CountDevices() (int, error)
	AllCodes() ([]string, error)
	ListDevices(filter Filter) ([]Device, int, error)
	DeviceHints(ids []int64) (map[int64]DeviceHint, error)

	AddCredential(Credential) error
	CredentialByKeyID(keyID string) (Credential, error)
	RevokeCredential(keyID string, at string) error
	CredentialByDevice(deviceID int64) (Credential, error)

	AddFingerprint(deviceID int64, canonical, hash string) error
	DeviceByFingerprintHash(hash string) (Device, bool, error)

	AddSnapshot(Snapshot) (bool, error)
	CountSnapshots(deviceID int64) (int, error)
	ListSnapshots(deviceID int64, limit int) ([]Snapshot, error)
	SetHardwareModule(deviceID int64, module string, body []byte) error
	LatestHardware(deviceID int64) (map[string]json.RawMessage, error)
	UpdateReport(deviceID int64, at, publicIP, hostname string) error
	FirstSnapshotAt(deviceID int64) (string, error)

	AddFieldDef(FieldDef) (FieldDef, error)
	ListFieldDefs() ([]FieldDef, error)
	UpdateFieldDef(FieldDef) error
	DeleteFieldDef(id int64) error
	SetFieldValue(FieldValue) error
	ListFieldValues(deviceID int64) ([]FieldValue, error)

	NewPerson(Person) (Person, error)
	ListPeople() ([]Person, error)
	PersonByID(id int64) (Person, error)
	UpdatePerson(Person) error
	DeletePerson(id int64) error
	NewLocation(Location) (Location, error)
	ListLocations() ([]Location, error)
	LocationByID(id int64) (Location, error)
	UpdateLocation(Location) error
	DeleteLocation(id int64) error

	ListGroups() ([]DeviceGroup, error)
	AddGroup(DeviceGroup) (DeviceGroup, error)
	UpdateGroup(DeviceGroup) error
	DeleteGroup(id int64) error
	SetDeviceGroup(deviceID, groupID int64) error

	NewUser(login, hash, role string) (PanelUser, error)
	ListUsers() ([]PanelUser, error)
	UserByLogin(login string) (PanelUser, error)
	UserByID(id int64) (PanelUser, error)
	UpdateUserRole(id int64, role string) error
	UpdateUserPassword(id int64, hash string) error
	DeleteUser(id int64) error

	AppendEvent(Event) error
	ListEvents(filter EventFilter) ([]Event, error)

	SaveConfigState(version int, body []byte, publishedBy string) error
	ConfigState() (int, []byte, string, error)

	SaveRelease(channel, version string, body, sig []byte, publishedBy string) error
	LatestRelease(channel string) (ReleaseRow, error)
	ReleaseBy(channel, version string) (ReleaseRow, error)
	ListReleases() ([]ReleaseRow, error)

	SaveGeoCache(ip, country, region, city, isp string, at string) error
	GeoCache(ip string, ttlSec int) (string, bool, error)
	LastGeoCities(deviceID int64, limit int) ([]string, error)
	SetDeviceGeo(deviceID int64, ip, city string) error

	CountFieldValues(defID int64) (int, error)
	CountPeopleRefs(personID int64) (int, error)
	CountLocationRefs(locID int64) (int, error)

	ExportJSON(w io.Writer) error
	ImportJSON(r io.Reader) error
	Summary() (Summary, error)
	ExportCSV(w io.Writer) error

	Driver() string
}

// Filter — список устройств. Q — подстрока по hostname, пользователю,
// RustDesk ID, серийнику, MAC, IPv4.
type Filter struct {
	State, City, Room, Q, Sort string
	Owner, Page, PerPage       int
}

type EventFilter struct {
	DeviceID int64
	Type     string
	Actor    string
	Since    string
	Until    string
	Limit    int
}

type Summary struct {
	ByCity      []CityCount `json:"by_city"`
	Offline     []Offline   `json:"offline"`
	LeftOffice  []Event     `json:"machine_left_office"`
	NoDataShare float64     `json:"no_data_share"`
	Total       int         `json:"total"`
}

type CityCount struct {
	City  string `json:"city"`
	Room  string `json:"room"`
	Count int    `json:"count"`
	Kind  string `json:"kind"`
}

type Offline struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Hostname string `json:"hostname"`
	LastAt   string `json:"last_report_at"`
}

// Ошибки уровня хранилища. API отображает их в коды spec §9.
var (
	ErrDuplicate    = errors.New("duplicate")
	ErrNotFound     = errors.New("not found")
	ErrNotDeletable = errors.New("row is referenced")
)

func HashSecret(secret string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(secret))) }

// rebind переводит "?" в $N для PostgreSQL; SQLite использует "?".
func rebind(dialect, q string) string {
	if dialect == "sqlite" {
		return q
	}
	var b strings.Builder
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

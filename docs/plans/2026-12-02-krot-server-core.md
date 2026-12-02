# Krot Server Core — Implementation Plan (Phase 1)

> **For agentic workers:** REQUIRED SUB-SKILL: Use executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Krot server: one Go binary that stores devices, credentials, snapshots, fields and events in SQLite, exposes the agent API (`/api/v1/*`) and the panel API (`/api/v1/admin/*`), signs and publishes the fleet configuration, and runs as a container on Enigma port 8010.

**Architecture:** Single Go module `github.com/ZaininDH/krot`. Storage is behind a `Store` interface with SQLite and PostgreSQL implementations sharing portable SQL. HTTP handlers are `net/http` only (no framework): `internal/api/agentapi.go` (enroll/report/healthz), `internal/api/adminapi.go` (panel), `internal/api/middleware.go` (request id, client IP, limits). Signing is `crypto/ed25519` with three key roles (root/config/release) and monotonic versions.

**Tech Stack:** Go 1.24.9; `modernc.org/sqlite` (pure Go, cross-compiles to Windows); `golang.org/x/crypto/bcrypt`; `github.com/jackc/pgx/v5` (PostgreSQL `Store`); `github.com/osch/maxminddb-golang` (GeoLite2). Tests: Go `testing` + `net/http/httptest`.

**Spec:** `docs/specs/2026-12-02-krot-design.md` is the source of requirements. This plan implements the server half. The Windows agent is a separate plan (Phase 2), the panel UI a separate plan (Phase 3).

**Conventions every task follows:**
- JSON: `snake_case`, ISO-8601 UTC with `Z`, strict decode (unknown field → `400 invalid_json`), request body > 1 MiB → `413`.
- Errors: exactly the ten codes of spec §9, format `{"error":{"code":…,"message":…,"request_id":…}}`.
- Commit after every task: `git add -A && git commit -m "…"`. Run `go test ./...` before committing.
- Secrets never enter the repo: `/root/.secrets/krot/` (0600) and `/root/.secrets/github.json`.

---

## File Structure

```
/opt/krot/
├── go.mod                          module github.com/ZaininDH/krot
├── cmd/krot/main.go              CLI + serve wiring (flags, subcommands)
├── internal/store/store.go       Store interface + types + rebind helper
├── internal/store/sqlite.go      SQLite Store
├── internal/store/postgres.go    PostgreSQL Store
├── internal/store/migrations.go  versioned migrations, dialect-specific schema
├── internal/model/snapshot.go    snapshot JSON, strict decode, sha256, diff
├── internal/model/fingerprint.go fingerprint hash + canonical form
├── internal/model/fields.go      field value validation by type
├── internal/keys/keys.go         key roles, keygen, sign, verify, root authoring
├── internal/config/config.go     fleet config model, publish, config_state
├── internal/geo/geo.go           GeoLite2 lookup, geo_cache, machine_left_office
├── internal/api/middleware.go    request id, client IP, body limit, auth, csrf
├── internal/api/agentapi.go      POST /enroll, POST /report, GET /healthz
├── internal/api/adminapi.go      /admin/* handlers
├── internal/api/errors.go        the ten codes + JSON writer
├── internal/api/ratelimit.go     per-IP sliding window (1 min)
├── internal/events/events.go     append + filtered listing
├── web/index.html                placeholder page replaced by panel in Phase 3
└── scripts/e2e.sh                curl E2E against a live server
```

Each file has one responsibility. `adminapi.go` stays under ~500 lines: if a group of handlers grows past that, split it into `adminfields.go` / `adminauth.go` at the point of growth, not in advance.

---

### Task 1: Module, types, migrations, SQLite Store

**Files:**
- Create: `go.mod`, `internal/store/store.go`, `internal/store/migrations.go`, `internal/store/sqlite.go`
- Test: `internal/store/store_test.go`

- [ ] **Step 1: init the module**

```bash
cd /opt/krot && go mod init github.com/ZaininDH/krot && go get modernc.org/sqlite@v1.63.0
```

- [ ] **Step 2: write the failing test** (`internal/store/store_test.go`)

```go
package store

import (
    "path/filepath"
    "testing"
)

func TestDeviceLifecycle(t *testing.T) {
    db, err := Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
    if err != nil { t.Fatal(err) }
    d, err := db.NewDevice(Device{AgentUUID: "a1", Hostname: "MEOW-PC", Source: "agent", Code: "KR-7F3K"})
    if err != nil { t.Fatal(err) }
    if d.State != "pending" { t.Fatalf("state=%q want pending", d.State) }
    got, err := db.DeviceByCode("KR-7F3K")
    if err != nil { t.Fatal(err) }
    if got.ID != d.ID { t.Fatalf("id %d != %d", got.ID, d.ID) }
    if _, err := db.NewDevice(Device{AgentUUID: "a1", Code: "KR-AAAA"}); err == nil {
        t.Fatal("duplicate agent_uuid accepted")
    }
    if err := db.Approve(d.ID, "2026-12-02T10:00:00Z"); err != nil { t.Fatal(err) }
    got, _ = db.DeviceByCode("KR-7F3K")
    if got.State != "active" || got.ApprovedAt == "" { t.Fatalf("approve: %+v", got) }
}
```

- [ ] **Step 3: run to confirm it fails**

Run: `go test ./internal/store/ -v`
Expected: compile failure `undefined: Open`, `undefined: Device`.

- [ ] **Step 4: types and interface** (`internal/store/store.go`)

```go
package store

import "crypto/sha256"

type Device struct {
    ID           int64  `json:"id"`
    AgentUUID    string `json:"agent_uuid"`
    Source       string `json:"source"`   // agent | manual
    State        string `json:"state"`     // pending | active | blocked
    Code         string `json:"code"`
    Hostname     string `json:"hostname"`
    BlockReason  string `json:"block_reason"`
    LastReportAt string `json:"last_report_at"`
    PublicIP     string `json:"seen_public_ip"`
    SeenGeo      string `json:"seen_geo"`
    LinkedID     int64  `json:"linked_device_id"`
    CreatedAt    string `json:"created_at"`
    ApprovedAt   string `json:"approved_at"`
}

type Credential struct {
    KeyID      string `json:"key_id"`
    SecretHash string `json:"secret_hash"`
    DeviceID   int64  `json:"device_id"`
    IssuedAt   string `json:"issued_at"`
    RevokedAt  string `json:"revoked_at"`
}

func HashSecret(secret string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(secret))) }
```

The `Store` interface declares the methods in the order tasks add them. Task 1 opens it with:

```go
type Store interface {
    NewDevice(Device) (Device, error)
    DeviceByCode(code string) (Device, error)
    DeviceByID(id int64) (Device, error)
    Approve(id int64, at string) error
    Block(id int64, reason string) error
    Unlink(id int64) error
    AddCredential(Credential) error
    CredentialByKeyID(keyID string) (Credential, error)
    RevokeCredential(keyID string, at string) error
    AddSnapshot(s Snapshot) (bool, error) // false = duplicate
    LatestHardware(deviceID int64) (map[string]json.RawMessage, error)
}

type Snapshot struct {
    DeviceID    int64  `json:"device_id"`
    CollectedAt string `json:"collected_at"`
    SHA256      string `json:"sha256"`
    Payload     []byte `json:"payload"` // gzip JSON
    AcceptedAt  string `json:"accepted_at"`
}
```

- [ ] **Step 5: migrations** (`internal/store/migrations.go`)

`schemaVersion` starts at 0. `migrate(db)` reads `meta.schema_version`, applies migrations in order inside a transaction, records the new version. Migration 0001 creates the tables of spec §3 with portable SQL: no `rowid`, no `INSERT OR REPLACE`; upserts use `ON CONFLICT … DO UPDATE` (SQLite ≥ 3.24, PostgreSQL both). Integer primary keys are written as `INTEGER PRIMARY KEY` (SQLite) and `BIGINT GENERATED BY DEFAULT AS IDENTITY` (Postgres), so the schema text is stored per dialect in a `map[string]string` keyed by dialect and version. Tables: `meta`, `device`, `credential`, `fingerprint`, `snapshot`, `hardware`, `field_def`, `field_value`, `person`, `location`, `panel_user`, `event`, `geo_cache`, `config_state`.

- [ ] **Step 6: rebind helper**

```go
// rebind converts "?" placeholders to $N for postgres; SQLite uses "?".
func rebind(dialect string, q string) string {
    if dialect == "sqlite" { return q }
    var b strings.Builder; n := 0
    for _, r := range q {
        if r == '?' { n++; fmt.Fprintf(&b, "$%d", n) } else { b.WriteRune(r) }
    }
    return b.String()
}
```

- [ ] **Step 7: SQLite Store** (`internal/store/sqlite.go`)

`Open(dialect, dsn)` opens `sql.Open("sqlite", dsn)` with `?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)`, runs `migrate`. Methods implement the interface; `NewDevice` sets `State="pending"` and `CreatedAt=now()` and rejects empty `Code` and duplicate `agent_uuid` (unique index → return the existing-row error as `ErrDuplicate`).

- [ ] **Step 8: run tests, then commit**

Run: `go test ./internal/store/ -v` → PASS
```bash
git add -A && git commit -m "Store: интерфейс, миграции, SQLite, жизненный цикл устройства"
```

---

### Task 2: Snapshot decode, sha256, diff

**Files:**
- Create: `internal/model/snapshot.go`
- Test: `internal/model/snapshot_test.go`

- [ ] **Step 1: failing test** (`internal/model/snapshot_test.go`)

```go
package model

import (
    "bytes"
    "compress/gzip"
    "io"
    "strings"
    "testing"
)

func TestDecodeStrict(t *testing.T) {
    body := []byte(`{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z",` +
        `"modules":["base","cpu"],"errors":[],"base":{"hostname":"MEOW-PC","os_name":"Windows 11 Pro",` +
        `"os_build":"10.0.22631","arch":"amd64","uptime_sec":4122,"logged_user":"Meow","console_user":"Meow"},` +
        `"cpu":{"name":"Xeon E5-2666 v3","cores":10,"logical":10,"speed_mhz":2900}}`)
    s, err := DecodeSnapshot(body)
    if err != nil { t.Fatal(err) }
    if s.Base.Hostname != "MEOW-PC" { t.Fatalf("hostname %q", s.Base.Hostname) }
    if _, err := DecodeSnapshot(append(body[:len(body)-1], `,"extra":1}`...)); err == nil {
        t.Fatal("unknown field accepted")
    }
    if _, err := DecodeSnapshot([]byte(strings.Replace(string(body), `"collected_at":"2026-12-02T10:03:11Z"`,
        `"collected_at":"2026-12-02 10:03"`, 1))); err == nil {
        t.Fatal("bad timestamp accepted")
    }
    gz, err := gzip.NewReader(bytes.NewReader(s.Payload))
    if err != nil { t.Fatal(err) }
    raw, _ := io.ReadAll(gz)
    if !bytes.Equal(raw, body) { t.Fatal("payload is not the canonical body") }
}

func TestDiff(t *testing.T) {
    prev := []byte(`{"disks":[{"name":"C:","size_mb":243200}]}`)
    next := []byte(`{"disks":[{"name":"C:","size_mb":500000},{"name":"D:","size_mb":1000}]}`)
    d := Diff(prev, next)
    if len(d) != 2 { t.Fatalf("diff %+v", d) }
    if d[0].Path != "disks[0].size_mb" || d[0].From != "243200" || d[0].To != "500000" {
        t.Fatalf("size change %+v", d[0])
    }
    if d[1].Path != "disks[1]" || d[1].From != "" { t.Fatalf("added disk %+v", d[1]) }
}
```

Run: `go test ./internal/model/ -v` → compile failure `undefined: DecodeSnapshot`.

- [ ] **Step 2: types and strict decode** (`internal/model/snapshot.go`)

```go
package model

const MaxBody = 1 << 20 // 1 MiB

type ModuleError struct { Module string `json:"module"`; Code string `json:"code"`; Message string `json:"message"` }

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
    Payload      []byte        `json:"-"` // gzip of the canonical body
}
```

The sub-types mirror spec §4 field names exactly (`Base`, `CPU`, `Memory`, `Slot`, `Board`, `BIOS`, `GPU`, `Disk`, `Monitor`, `Iface`, `RustDesk`, `User`) — copy the JSON from spec §4 into Go structs with matching `json` tags, no extra fields.

Decode rules: `json.Decoder` with `DisallowUnknownFields`; `collected_at` parsed with `time.Parse(time.RFC3339, s)` and must be UTC (`s` ends with `Z`); `agent_version` non-empty and matches `^\d+\.\d+\.\d+$`; `modules` non-empty and every name in the eleven known modules (`base,cpu,memory,board,bios,gpu,disks,monitors,network,rustdesk,users`); a module in `modules` must be present in the body, and every entry of `errors` names a known module. `Payload = gzip(body)`; `SHA256 = hex(sha256(body))` (the raw request bytes, so the same bytes re-sent hash identically).

Return typed errors: `ErrUnknownField`, `ErrBadTime`, `ErrBadModule`, `ErrTooLarge` — the API layer maps them to `invalid_json` / `body_too_large`.

- [ ] **Step 3: diff**

```go
type Change struct { Module string `json:"module"`; Path string `json:"path"`; From string `json:"from"`; To string `json:"to"` }

// Diff compares two snapshot bodies (JSON bytes) module by module.
// Scalars: report when the value differs. Arrays: match elements by
// identity key (disk.name, network.mac, monitor.edid_hash, memory slot serial,
// gpu.name, users.name); report added (from=""), removed (to="") and changed
// scalar fields inside matched elements.
func Diff(prev, next []byte) []Change
```

Implementation: decode both into `map[string]any` generically, walk the eleven module keys in the known order, flatten to `path` → `value` (scalar leaves only), use the identity keys above for array elements, then emit changes. Values are compared as strings (numbers normalized with `strconv.FormatFloat`). Empty result is not an error.

- [ ] **Step 4: run tests, commit**

Run: `go test ./internal/model/ -v` → PASS
```bash
git add -A && git commit -m "Снимок: строгий разбор, sha256, diff модулей"
```

---

### Task 3: Fingerprint

**Files:**
- Create: `internal/model/fingerprint.go`
- Modify: `internal/store/store.go` (add `SetFingerprint`, `DeviceByFingerprintHash`), `internal/store/sqlite.go`
- Test: `internal/model/fingerprint_test.go`

- [ ] **Step 1: failing test**

```go
package model

import "testing"

func TestFingerprintCanonicalAndHash(t *testing.T) {
    a := Fingerprint{SMBIOSUUID: "4E6F9C2A-1111", MACs: []string{"0A:E0:AF:44:11:22", "D4:AB:CD:00:00:01"}, DiskSerials: []string{"W5D8", "Z9"}}
    b := Fingerprint{SMBIOSUUID: "4e6f9c2a-1111", MACs: []string{"d4:ab:cd:00:00:01", "0a:e0:af:44:11:22"}, DiskSerials: []string{"Z9", "W5D8"}}
    if a.Canonical() != b.Canonical() { t.Fatalf("canonical differs\n%s\n%s", a.Canonical(), b.Canonical()) }
    if a.Hash() != b.Hash() { t.Fatalf("hash differs %s %s", a.Hash(), b.Hash()) }
    if len(a.Hash()) != 64 { t.Fatalf("hash length %d", len(a.Hash())) }
    if c := Fingerprint{MACs: []string{"0A:E0:AF:44:11:22"}}; c.Canonical() == a.Canonical() {
        t.Fatal("partial fingerprint matches full")
    }
}
```

Run: `go test ./internal/model/ -v` → `undefined: Fingerprint`.

- [ ] **Step 2: implementation** (`internal/model/fingerprint.go`)

```go
package model

// Canonical normalizes: UUID and MAC uppercase, MAC colons stripped,
// serials uppercased, empty entries dropped, MACs and serials sorted.
// Canonical form is "uuid|mac1,mac2|serial1,serial2".
func (f Fingerprint) Canonical() string {
    norm := func(s string) string {
        s = strings.ToUpper(s)
        s = strings.ReplaceAll(s, ":", "")
        s = strings.ReplaceAll(s, "-", "")
        return strings.TrimSpace(s)
    }
    uuid := norm(f.SMBIOSUUID)
    var macs, serials []string
    for _, m := range f.MACs { if n := norm(m); n != "" { macs = append(macs, n) } }
    for _, s := range f.DiskSerials { if n := norm(s); n != "" { serials = append(serials, n) } }
    sort.Strings(macs); sort.Strings(serials)
    return uuid + "|" + strings.Join(macs, ",") + "|" + strings.Join(serials, ",")
}

func (f Fingerprint) Hash() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(f.Canonical()))) }
```

Rule to write into the code comment: a fingerprint with an empty UUID **and** no MAC is not stored — `ErrEmptyFingerprint` — because it cannot identify a machine.

- [ ] **Step 3: Store methods**

Add to `Store`: `SetFingerprint(deviceID int64, fp model.Fingerprint) error` (upsert by device_id, unique `hash`) and `DeviceByFingerprintHash(hash string) (Device, bool, error)`. The API uses the second one to answer "this machine is already registered" **before** approving (spec §5 screen 3) and to propose a manual/agent pair (screen 4).

- [ ] **Step 4: tests, commit**

Run: `go test ./internal/model/ ./internal/store/ -v` → PASS
```bash
git add -A && git commit -m "Fingerprint: канонический вид, hash, поиск устройства по железу"
```

---

### Task 4: Field value validation

**Files:**
- Create: `internal/model/fields.go`
- Modify: `internal/store/store.go` (`FieldDef`, `FieldValue`, `ListFieldDefs`, `SetFieldValue`, `ListPeople`, `NewPerson`, `ListLocations`, `NewLocation`)
- Test: `internal/model/fields_test.go`

- [ ] **Step 1: failing test** (`internal/model/fields_test.go`)

```go
package model

import (
    "strings"
    "testing"
)

func TestValidateFieldValue(t *testing.T) {
    opts := []string{"в работе", "в складе", "в ремонте", "списано"}
    cases := []struct {
        ftype, value string
        ok   bool
    }{
        {"text", "ok", true},
        {"text", "", true},            // empty is a valid empty value
        {"text", strings.Repeat("a", 600), false},
        {"number", "42", true},
        {"number", "42.5", true},
        {"number", "", true},
        {"number", "abc", false},
        {"number", "NaN", false},
        {"bool", "true", true},
        {"bool", "false", true},
        {"bool", "да", false},
        {"date", "2026-12-02", true},
        {"date", "2026-12-2", false},
        {"select", "в складе", true},
        {"select", "цвет", false},
        {"person", "12", true},
        {"person", "0", false},
        {"location", "7", true},
        {"location", "", true},
    }
    for _, c := range cases {
        err := ValidateFieldValue(c.ftype, c.value, opts)
        if c.ok != (err == nil) { t.Fatalf("%s %q: err=%v", c.ftype, c.value, err) }
    }
}
```

Run: `go test ./internal/model/ -v` → `undefined: ValidateFieldValue`.

- [ ] **Step 2: implementation** (`internal/model/fields.go`)

```go
// ValidateFieldValue checks a value against the field type. Empty string is
// always accepted (spec §18: "пустое поле ≠ 0"); a reference type accepts
// empty, and a non-empty value must reference an existing row.
func ValidateFieldValue(ftype, value string, options []string) error
```

`text`: ≤ 500 runes. `number`: `strconv.ParseFloat` and `!math.IsNaN(f) && !math.IsInf(f,0)`. `bool`: only `"true"`, `"false"`. `date`: `time.Parse("2006-01-02", value)`. `select`: value ∈ `options` (options stored as newline-separated text in `field_def.options`). `person` / `location`: value parses as positive int64; existence is checked by the store (`ErrMissingRef` → `field_validation` with message naming the row), not here.

- [ ] **Step 3: Store additions**

`FieldDef{ID, Name, Type, Options, Required, Position, Visible}` — `Required` blocks empty value in `PUT /admin/devices/{id}/fields`. `FieldValue{DeviceID, FieldDefID, Value, UpdatedBy, UpdatedAt}`. `SetFieldValue` validates through `ValidateFieldValue` plus reference existence, writes `field_value` (upsert), appends `field_change` event with old and new value. `ListFieldDefs` ordered by `position`. `NewPerson{name, note, remote}`, `NewLocation{city, room, kind}` (parent city row created on demand; `kind ∈ office,remote,storage,other`).

- [ ] **Step 4: tests, commit**

Run: `go test ./internal/model/ ./internal/store/ -v` → PASS
```bash
git add -A && git commit -m "Поля: типы, валидация значений, справочники людей и местоположений"
```

---

### Task 5: Error codes, middleware, rate limits

**Files:**
- Create: `internal/api/errors.go`, `internal/api/middleware.go`, `internal/api/ratelimit.go`
- Test: `internal/api/api_test.go`

- [ ] **Step 1: failing test** (`internal/api/api_test.go`)

```go
package api

import (
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
)

func TestErrorShapeAndRequestID(t *testing.T) {
    w := httptest.NewRecorder()
    r := httptest.NewRequest("GET", "/api/v1/healthz", nil)
    w.Header().Set("X-Request-Id", NewRequestID())
    WriteError(w, r, ErrUnknownDevice)
    if w.Code != 404 { t.Fatalf("code %d", w.Code) }
    body := w.Body.String()
    for _, want := range []string{`"code":"unknown_device"`, `"request_id":"`} {
        if !strings.Contains(body, want) { t.Fatalf("body %s missing %s", body, want) }
    }
    if w.Header().Get("X-Request-Id") == "" { t.Fatal("no X-Request-Id on response") }
}

func TestRateLimit(t *testing.T) {
    lim := NewRateLimiter(20, time.Minute)
    for i := 0; i < 20; i++ {
        if !lim.Allow("1.2.3.4") { t.Fatalf("allowed at %d of 20", i) }
    }
    if lim.Allow("1.2.3.4") { t.Fatal("21st request allowed") }
    if lim.RetryAfter("1.2.3.4") <= 0 { t.Fatal("no Retry-After") }
}
```

Run: `go test ./internal/api/ -v` → `undefined: WriteError`.

- [ ] **Step 2: the ten codes** (`internal/api/errors.go`)

```go
type APIError struct { Code string; HTTP int; Message string }

var (
    ErrInvalidJSON      = APIError{"invalid_json", 400, "тело не прошло разбор"}
    ErrUnknownDevice    = APIError{"unknown_device", 404, "credential нет в базе"}
    ErrDevicePending    = APIError{"device_pending", 403, "одобрения нет"}
    ErrDeviceBlocked    = APIError{"device_blocked", 403, "машина заблокирована"}
    ErrCredentialExpired= APIError{"credential_expired", 401, "credential отозван"}
    ErrCredentialMismatch=APIError{"credential_mismatch", 403, "credential другого устройства"}
    ErrFieldValidation  = APIError{"field_validation", 422, "значение не проходит тип поля"}
    ErrRateLimited      = APIError{"rate_limited", 429, "превышен лимит"}
    ErrBodyTooLarge     = APIError{"body_too_large", 413, "тело больше 1 MiB"}
    ErrReleaseUnavail   = APIError{"release_unavailable", 503, "канал не читается"}
)

// WriteError writes {"error":{"code":…,"message":…,"request_id":…}} and mirrors
// the request id into the X-Request-Id response header (spec §9).
func WriteError(w http.ResponseWriter, r *http.Request, e APIError) { … }
// WithMessage returns a copy with a human-readable message (block reason,
// field name, reference row) — the agent parses `code`, a person reads `message`.
func (e APIError) WithMessage(msg string) APIError { … }
```

`message` is Russian; `code` is stable ASCII. `Content-Type: application/json; charset=utf-8` on every response, JSON decode uses `DisallowUnknownFields`.

- [ ] **Step 3: middleware** (`internal/api/middleware.go`)

- `WithRequestID(next)`: read `X-Request-Id` from the request (agents may send one); if absent, generate `krt-<8 hex>`; store in context, set the response header.
- `ClientIP(r)`: take the **last** entry of `X-Forwarded-For` (NPM is the only writer of that header on this deployment; the last entry is the one NPM appended), strip port, validate with `net.ParseIP`. No `X-Forwarded-For` → `RemoteAddr`.
- `BodyLimit(h)`: `http.MaxBytesReader(w, r.Body, MaxBody)`; exceeding it → `413`.
- `RequireBearer(store)`: parse `Authorization: Bearer krt1_<keyid>_<secret>` — exactly that shape (`^krt1_[0-9a-f]{8}_[0-9a-f]{48}$`); look up `key_id`; compare `sha256(secret)` with `secret_hash` (constant-time, `subtle.ConstantTimeCompare`); missing key → `unknown_device`, revoked → `credential_expired`; then check device state: `pending` → `device_pending`, `blocked` → `device_blocked` (message = `block_reason`). Put `Device` in context.
- `RequirePanel(store)`: session cookie `krot_session` (`httpOnly`, `SameSite=Strict`, `Path=/`); mutation requests (`POST/PUT/DELETE`) require header `X-CSRF` equal to the per-session token stored with the session; `viewer` role on a mutation → 403; no session → 401. The ten codes are fixed, so the panel reuses `credential_expired` (401) for a missing/expired session, with `message` naming the panel case. `operator` can edit, approve, revoke; `viewer` reads only.
- `WithLimits`: apply `RateLimiter` per endpoint name + IP: `enroll` 20/min, `report` 120/min, `login` 10/min. On exceed: `429` + `Retry-After: <seconds>`.

- [ ] **Step 4: tests, commit**

Run: `go test ./internal/api/ -v` → PASS
```bash
git add -A && git commit -m "API: десять кодов ошибок, middleware, лимиты"
```

---

### Task 6: Agent API — enroll, report, healthz

**Files:**
- Create: `internal/api/agentapi.go`, `internal/api/server.go`
- Modify: `internal/store/store.go` (`FirstSnapshotAt(deviceID)`, `SetHardwareModule`, `UpdateReport(deviceID, at, publicIP)`)
- Test: `internal/api/agentapi_test.go`

- [ ] **Step 1: failing test** (`internal/api/agentapi_test.go`)

```go
package api

import (
    "encoding/json"
    "net/http/httptest"
    "path/filepath"
    "strings"
    "testing"
)

func newTestServer(t *testing.T) *Server {
    st, err := store.Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
    if err != nil { t.Fatal(err) }
    return NewServer(st, nil, nil)
}

const snap = `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z","modules":["base","cpu"],` +
    `"errors":[],"base":{"hostname":"MEOW-PC","os_name":"Windows 11 Pro","os_build":"10.0.22631",` +
    `"arch":"amd64","uptime_sec":4122,"logged_user":"Meow","console_user":"Meow"},` +
    `"cpu":{"name":"Xeon E5-2666 v3","cores":10,"logical":10,"speed_mhz":2900}}`

func TestEnrollThenReport(t *testing.T) {
    s := newTestServer(t)
    w := httptest.NewRecorder()
    s.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/enroll", strings.NewReader(
        `{"agent_uuid":"11111111-2222","hostname":"MEOW-PC","fingerprint":{"smbios_uuid":"4E6F","macs":["0A:E0:AF:44:11:22"],"disk_serials":["W5D8"]}}`)))
    if w.Code != 200 { t.Fatalf("enroll %d %s", w.Code, w.Body) }
    var er struct { DeviceID int64 `json:"device_id"`; Code string `json:"code"`; Credential string `json:"credential"` }
    json.Unmarshal(w.Body.Bytes(), &er)
    if er.Code[:3] != "KR-" || len(er.Code) != 7 { t.Fatalf("code %q", er.Code) }
    if !strings.HasPrefix(er.Credential, "krt1_") { t.Fatalf("credential %q", er.Credential) }

    w = httptest.NewRecorder()
    s.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/report", strings.NewReader(`{"report":`+snap+`,"queued":[]}`)))
    if w.Code != 403 || !strings.Contains(w.Body.String(), `"device_pending"`) {
        t.Fatalf("pending report: %d %s", w.Code, w.Body)
    }
    s.Store.Approve(er.DeviceID, "2026-12-02T10:00:00Z")
    w = httptest.NewRecorder()
    req := httptest.NewRequest("POST", "/api/v1/report", strings.NewReader(`{"report":`+snap+`,"queued":[]}`))
    req.Header.Set("Authorization", "Bearer "+er.Credential)
    s.ServeHTTP(w, req)
    if w.Code != 200 { t.Fatalf("report %d %s", w.Code, w.Body) }
    var rr struct { Accepted string `json:"accepted"`; ConfigVersion int `json:"config_version"` }
    json.Unmarshal(w.Body.Bytes(), &rr)
    if rr.Accepted != "new" { t.Fatalf("accepted %q", rr.Accepted) }

    w = httptest.NewRecorder() // same bytes again
    req2 := httptest.NewRequest("POST", "/api/v1/report", strings.NewReader(`{"report":`+snap+`,"queued":[]}`))
    req2.Header.Set("Authorization", "Bearer "+er.Credential)
    s.ServeHTTP(w, req2)
    json.Unmarshal(w.Body.Bytes(), &rr)
    if rr.Accepted != "duplicate" { t.Fatalf("dedup: %q", rr.Accepted) }

    hw, _ := s.Store.LatestHardware(er.DeviceID)
    if !strings.Contains(string(hw["cpu"]), "E5-2666") { t.Fatalf("hardware %v", hw) }
}

func TestReportQueueAtomic(t *testing.T) {
    s := newTestServer(t)
    // enroll + approve, then send a batch with one broken queued item:
    // nothing must be applied, response 400 invalid_json
}

func TestReportBodyTooLarge(t *testing.T) {
    s := newTestServer(t)
    r := httptest.NewRequest("POST", "/api/v1/report", strings.NewReader(strings.Repeat("a", MaxBody+1)))
    r.Header.Set("Authorization", "Bearer krt1_00000000_" + strings.Repeat("0", 48))
    w := httptest.NewRecorder()
    s.ServeHTTP(w, r)
    if w.Code != 413 || !strings.Contains(w.Body.String(), `"body_too_large"`) {
        t.Fatalf("413 expected: %d %s", w.Code, w.Body)
    }
}
```

Run: `go test ./internal/api/ -v` → `undefined: NewServer`.

- [ ] **Step 2: Server** (`internal/api/server.go`)

```go
type Server struct {
    Store     store.Store
    Cfg       *config.Service   // fleet config + publisher (Task 9)
    Geo       *geo.Service      // nil until Task 13
    Panel     *panel.Auth       // Task 10
    mux       *http.ServeMux
}

func NewServer(st store.Store, cfg *config.Service, g *geo.Service) *Server {
    s := &Server{Store: st, Cfg: cfg, Geo: g}
    s.routes()
    return s
}
// routes: /api/v1/enroll, /api/v1/report, /api/v1/healthz, /api/v1/admin/*, / (static)
// agent routes wrapped: BodyLimit → WithRequestID → RateLimit(name) → RequireBearer (report only)
```

`GET /api/v1/healthz` → `{"status":"ok","version":<build version>,"driver":"sqlite","server_at":"<UTC ISO>","config_version":N}`. No auth, no rate limit.

- [ ] **Step 3: enroll** (`agentapi.go`)

Body: `{"agent_uuid":…,"hostname":…,"fingerprint":{…}}`. `agent_uuid` non-empty ≤ 64 chars, `hostname` non-empty ≤ 128. Idempotent on `agent_uuid` (spec §18: identity survives reinstall):

- new `agent_uuid` → create device `state=pending`, generate `code` (`KR-` + 4 chars from base32 alphabet `ABCDEFGHIJKLMNOPQRSTUVWXYZ234567`, retried on collision), generate credential `krt1_<4 bytes hex>_<24 bytes hex>`, store `sha256(secret)`, store fingerprint, append `event{type:"enroll",device_id,actor:"agent"}` → `200 {"device_id":…,"code":"KR-7F3K","credential":"krt1…"}`;
- `agent_uuid` known → `200` with `device_id`, `code`, `"credential":""` and `message:"credential выдавался ранее"`; the agent keeps the credential from the first enrollment;
- fingerprint hash already present on a **different** device → response `200` with `warning:"машина уже зарегистрирована под кодом KR-XXXX"` (the panel shows it before approval, spec §5 screen 3). Enrollment is not blocked.

- [ ] **Step 4: report**

Body `{"report":{…},"queued":[{…},…]}`. Steps, in order, all inside one transaction:

1. decode every item with `DecodeSnapshot` (queued items are raw snapshot bodies the agent stored); any decode failure → `400 invalid_json`, nothing written;
2. for each item in `queued` oldest-first, then `report`: `AddSnapshot` (dedup by `(device_id, sha256, collected_at)`); accepted items update `hardware` module rows (`SetHardwareModule(deviceID, module, json)` for each module present) and `device.last_report_at = max(collected_at)`;
3. first accepted snapshot of the device → `event{type:"report"}`;
4. `device.seen_public_ip`/`seen_geo` from `ClientIP(r)` via `Geo` (Task 13);
5. commit and respond `200 {"accepted":"new"|"duplicate","config_version":N,"interval_sec":7200,"modules":[…],"known_modules":[…],"queue_limit":500,"queue_age_hours":168}` (`accepted` = `duplicate` only when every item was a duplicate).

The response tells the agent what to do next (interval, module set, queue limits), so the agent has one round trip per cycle.

- [ ] **Step 5: tests, commit**

Run: `go test ./internal/api/ -v` → PASS, including `TestReportQueueAtomic` (assert snapshot count unchanged and `last_report_at` unchanged after the broken batch).
```bash
git add -A && git commit -m "Агентский API: enroll, report с очередью, healthz"
```

---

### Task 7: Key roles, signing, verification, rotation

**Files:**
- Create: `internal/keys/keys.go`
- Test: `internal/keys/keys_test.go`

- [ ] **Step 1: failing test** (`internal/keys/keys_test.go`)

```go
package keys

import (
    "encoding/hex"
    "os"
    "path/filepath"
    "testing"
)

func TestSignVerifyAndRotation(t *testing.T) {
    dir := t.TempDir()
    for _, role := range []string{"root", "config", "release"} {
        if err := Keygen(dir, role); err != nil { t.Fatal(err) }
    }
    body := []byte(`{"config_version":15,"endpoints":["https://krot.zaininlab.ru"]}`)
    sig, err := Sign(dir, "config", body)
    if err != nil { t.Fatal(err) }
    trust, err := LoadTrust(dir) // root.json built by BuildTrust
    if err != nil { t.Fatal(err) }
    if err := Verify(trust, "config", sig, body); err != nil { t.Fatalf("verify: %v", err) }
    body[0] = '{' // tamper
    if err := Verify(trust, "config", sig, body); err == nil { t.Fatal("tampered body accepted") }

    // rotation: new config key authorized by root
    newPub, err := Rotate(dir, "config", "root")
    if err != nil { t.Fatal(err) }
    trust, _ = LoadTrust(dir)
    if err := Verify(trust, "config", sig, body); err == nil { t.Fatal("old key accepted after rotation") }
    sig2, _ := Sign(dir, "config", body)
    if err := Verify(trust, "config", sig2, body); err != nil { t.Fatalf("new key: %v", err) }
    _ = hex.EncodeToString(newPub)
    _, err = Sign(dir, "root_missing", body)
    if err == nil { t.Fatal("signing with a role that has no key") }
    os.Chmod(filepath.Join(dir, "config.key"), 0o600)
}
```

Run: `go test ./internal/keys/ -v` → `undefined: Keygen`.

- [ ] **Step 2: implementation** (`internal/keys/keys.go`)

`crypto/ed25519` only. Files under a key directory (0600, created with `os.MkdirAll(dir, 0o700)`):

- `root.key`, `root.pub` — root pair, private never leaves the key directory;
- `config.key`, `config.pub`, `release.key`, `release.pub`;
- `root.json` — the trust file the agent ships with: `{"root_pub":"<hex>","keys":[{"role":"config","pub":"<hex>","authorized_by":"root","sig":"<hex>","since":1},{"role":"release",…}]}` where `sig` is `ed25519.Sign(rootPriv, sha256(role ‖ pub))`. `BuildTrust(dir)` writes it; signature verification on load: recompute `sha256("config"+pub)` and `ed25519.Verify(rootPub, that, sig)`.

API:
```go
func Keygen(dir, role string) error
func Sign(dir, role string, body []byte) ([]byte /*64-byte sig*/, error)
func BuildTrust(dir string) ([]byte, error)
func LoadTrust(dir string) (*Trust, error)
func Verify(trust *Trust, role string, sig, body []byte) error
func Rotate(dir, role, by string) ([]byte, error) // generate new role key, sign it with `by`, rewrite root.json
```

`Verify` returns `ErrUnknownRole`, `ErrSignature` (used by the agent as `signature_mismatch`). Rotation of root itself is out of scope: spec §8 says root rotation means reinstalling agents, and this plan documents that in the CLI help text.

- [ ] **Step 3: anti-rollback** (shared with Task 8; put the check in `keys/verify.go`)

```go
// CheckMonotonic rejects a version lower than the last accepted one.
func CheckMonotonic(last, incoming int) error // ErrVersionRegress
```

The agent stores the last accepted `config_version` and last accepted release version in `config.json`/`state.sqlite`; the server does the same for the config it publishes (`config_state.config_version`).

- [ ] **Step 4: tests, commit**

Run: `go test ./internal/keys/ -v` → PASS
```bash
git add -A && git commit -m "Ключи: root/config/release, подпись, проверка, ротация, анти-откат"
```

---

### Task 8: Fleet configuration, publish, `/admin/config`

**Files:**
- Create: `internal/config/config.go`, `internal/config/publish.go`
- Modify: `internal/store/store.go` (`ConfigState`, `SaveConfigState`), `internal/api/adminapi.go`
- Test: `internal/config/config_test.go`

- [ ] **Step 1: failing test** (`internal/config/config_test.go`)

```go
package config

import (
    "net/http"
    "net/http/httptest"
    "path/filepath"
    "strings"
    "testing"
)

func TestPublishSignedConfig(t *testing.T) {
    dir := filepath.Join(t.TempDir(), "keys")
    for _, r := range []string{"root", "config", "release"} { Keygen(dir, r) }
    gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        if r.Method == "GET" { w.Write([]byte(`{"sha":"aaa","content":""}`)); return }
        body, _ := io.ReadAll(r.Body)
        if !strings.Contains(r.Header.Get("Authorization"), "Bearer tok") { w.WriteHeader(401); return }
        if !strings.Contains(string(body), `"config.sig"`) { t.Error("sig not published") }
        w.Write([]byte(`{"commit":{"sha":"bbb"}}`) )
    }))
    defer gh.Close()
    svc := New(dir, gh.URL, "ZaininDH", "krot", "tok", storeOpen(t))
    cfg := FleetConfig{ConfigVersion: 15, Endpoints: []string{"https://krot.zaininlab.ru"},
        IntervalSec: 7200, Modules: []string{"base","cpu"}, Tray: true,
        QueueLimit: 500, QueueAgeHours: 168, Channel: "stable", Sources: []string{"https://github.com/ZaininDH/krot"}}
    if err := svc.Publish(cfg, "zaininlabad"); err != nil { t.Fatal(err) }
    saved, _ := svc.Current()
    if saved.ConfigVersion != 16 { t.Fatalf("version %d: publish must bump", saved.ConfigVersion) }
    // second publish with the same content must bump too
    // publish with a lower version must return ErrVersionRegress
}
```

Run: `go test ./internal/config/ -v` → `undefined: New`.

- [ ] **Step 2: model** (`config.go`)

```go
type FleetConfig struct {
    SchemaVersion int      `json:"schema_version"`  // 1
    ConfigVersion int      `json:"config_version"`
    FleetID       string   `json:"fleet_id"`
    Endpoints     []string `json:"endpoints"`        // first = primary
    Sources       []string `json:"sources"`          // where to read config: GitHub + mirrors
    Inventory     struct { IntervalSec int `json:"interval_sec"`; Modules []string `json:"modules"`; Tray bool `json:"tray"` } `json:"inventory"`
    Queue         struct { Limit int `json:"limit"`; AgeHours int `json:"age_hours"` } `json:"queue"`
    Updates       struct { Channel string `json:"channel"`; CheckIntervalSec int `json:"check_interval_sec"` } `json:"updates"`
}
```

Defaults from spec §8: `interval_sec=7200`, `queue.limit=500`, `queue.age_hours=168`, `updates.check_interval_sec=14400`, `channel="stable"`, all eleven modules. Validation: every endpoint `https://`, no duplicates, first endpoint required; `interval_sec` ∈ [300, 86400]; module names from the known set; `queue.limit` ∈ [1, 5000]. No field is secret: credential, private keys, MaxMind key, GitHub token are **not** representable in this struct (spec §18).

- [ ] **Step 3: publish** (`publish.go`)

`Publish(cfg, author)`:
1. `cfg.ConfigVersion = store.ConfigState().ConfigVersion + 1`; if the caller passed a lower version → `ErrVersionRegress`;
2. canonical JSON of `cfg` (marshal with sorted keys via `encoding/json` on a struct, then `json.Marshal` — no custom canonicalization needed because the struct field order is fixed);
3. `sig := keys.Sign(dir, "config", body)`;
4. GitHub Contents API, three `PUT` calls in one publish: `config.json`, `config.sig` (base64 of the 64-byte signature), `root.json`. Each `PUT /repos/{owner}/{repo}/contents/{path}` with `{"message":"config v15 by zaininlabad","branch":"main","data":<base64>,"sha":<current sha from GET>}`; the commit message names the panel author (spec §10: history of config = git history). Read token from `/root/.secrets/github.json` (login + token), never logged;
5. store `config_state{config_version, config_json, published_at, published_by}`;
6. return the new version.

`Current()` reads `config_state`. `GET /admin/config` returns the stored config; `PUT /admin/config` validates the body, calls `Publish`, and returns `{"config_version":N,"published":true}`.

- [ ] **Step 4: tests, commit**

Run: `go test ./internal/config/ -v` → PASS (fake GitHub via httptest; the real GitHub publish is exercised in Task 15 by `scripts/e2e.sh`).
```bash
git add -A && git commit -m "Конфигурация парка: модель, публикация подписанного конфига, /admin/config"
```

---

### Task 9: Panel accounts, login, CSRF

**Files:**
- Create: `internal/panel/auth.go`
- Modify: `internal/store/store.go` (`NewUser`, `UserByLogin`, `CountUsers`), `internal/api/adminapi.go`
- Test: `internal/panel/auth_test.go`

- [ ] **Step 1: failing test** (`internal/panel/auth_test.go`)

```go
package panel

import (
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
)

func TestLoginSessionAndCSRF(t *testing.T) {
    st := openTemp(t) // store.Open("sqlite", temp) as in Task 6
    a := NewAuth(st)
    if err := a.NewUser("login", "secret12", "operator"); err != nil { t.Fatal(err) }
    w := httptest.NewRecorder()
    a.Login(w, httptest.NewRequest("POST", "/api/v1/admin/login",
        strings.NewReader(`{"login":"login","password":"secret12","client_ip":"1.2.3.4"}`)))
    if w.Code != 200 { t.Fatalf("login %d %s", w.Code, w.Body) }
    ck := w.Header().Get("Set-Cookie")
    if !strings.Contains(ck, "HttpOnly") || !strings.Contains(ck, "SameSite=Strict") {
        t.Fatalf("cookie %q", ck)
    }
    // mutation without X-CSRF must fail
    req := httptest.NewRequest("POST", "/api/v1/admin/devices/1/approve", strings.NewReader(`{}`))
    req.Header.Add("Cookie", ck)
    w2 := httptest.NewRecorder()
    if a.Check(w2, req, true) == nil { t.Fatal("CSRF not enforced") }
    req.Header.Set("X-CSRF", a.SessionCSRF(sessionFrom(ck))) // sessionFrom parses the cookie token
    w2 = httptest.NewRecorder()
    if a.Check(w2, req, true) != nil { t.Fatal("CSRF valid rejected") }
    // 11th login in a minute from one IP must be refused
    for i := 0; i < 10; i++ { a.Login(httptest.NewRecorder(), loginReq("1.2.3.4")) }
    if a.Login(httptest.NewRecorder(), loginReq("1.2.3.4")).Code != 429 { t.Fatal("login limit not applied") }
}
```

Run: `go test ./internal/panel/ -v` → `undefined: NewAuth`.

- [ ] **Step 2: implementation** (`panel/auth.go`)

- `NewUser(login, password, role)`: bcrypt (`bcrypt.DefaultCost`), login `^[a-z0-9._-]{3,32}$`, password ≥ 10 chars; role ∈ `viewer,operator`; first account via CLI `krot admin add <login> <role>` (spec §9).
- `Login`: bcrypt compare; success → session `{token (32 random bytes hex), user_id, role, csrf (32 hex), created}` in memory (map + mutex) + cookie `krot_session=<token>; Path=/; HttpOnly; SameSite=Strict` (no `Secure` flag: the server is plain HTTP behind NPM, TLS terminates at NPM; set `Secure` when `X-Forwarded-Proto: https`). Sessions expire after 12 h and are stored in memory only — restart requires re-login, no session table.
- `Check(w, r, mutating)`: session lookup, role, `X-CSRF` compare (constant-time).
- Login rate limit: 10/min per client IP (`RateLimiter` from Task 5).
- Logout: `POST /admin/logout` clears the cookie (`Max-Age=-1`) and the session.

- [ ] **Step 3: tests, commit**

Run: `go test ./internal/panel/ -v` → PASS
```bash
git add -A && git commit -m "Панель: аккаунты (bcrypt), сессии, CSRF, лимит входа"
```

---

### Task 10: Panel API — devices

**Files:**
- Create: `internal/api/adminapi.go`
- Modify: `internal/store/store.go` (`ListDevices(filter)`, `SearchDevices(q)`, `ExportCSV(w)`, `Summary()`)
- Test: `internal/api/adminapi_test.go`

- [ ] **Step 1: failing test** (`adminapi_test.go`, uses `newTestServer` from Task 6 plus a session helper `login(t, s, "operator")`)

```go
func TestAdminDeviceFlow(t *testing.T) {
    s := newTestServer(t)
    s.Store.NewUser("boss", "secret12", "operator")
    ck := login(t, s, "boss", "secret12")
    // enroll through the agent API, then approve via the panel
    w := post(t, s, "/api/v1/enroll", `{"agent_uuid":"u1","hostname":"MEOW-PC","fingerprint":{"smbios_uuid":"4E6F","macs":["0A:E0:AF:44:11:22"],"disk_serials":["W5D8"]}}`, ck)
    devID := jsonInt(w.Body, "device_id")
    w = post(t, s, fmt.Sprintf("/api/v1/admin/devices/%d/approve", devID),
        `{"owner":1,"location":1}`, ck) // 422 when person/location missing
    if w.Code != 422 { t.Fatalf("approve with missing refs: %d %s", w.Code, w.Body) }
    s.Store.NewPerson("Иван", "", false); s.Store.NewLocation("Москва", "Офис 1", "office")
    w = post(t, s, fmt.Sprintf("/api/v1/admin/devices/%d/approve", devID), `{"owner":1,"location":1}`, ck)
    if w.Code != 200 { t.Fatalf("approve %d %s", w.Code, w.Body) }
    d, _ := s.Store.DeviceByID(1)
    if d.State != "active" { t.Fatalf("state %s", d.State) }
    // viewer cannot mutate
    s.Store.NewUser("guest", "secret12", "viewer")
    ckv := login(t, s, "guest", "secret12")
    w = post(t, s, "/api/v1/admin/devices/1/block", `{"reason":"уволен"}`, ckv)
    if w.Code != 403 { t.Fatalf("viewer mutation %d", w.Code) }
    // manual device, search, CSV
    post(t, s, "/api/v1/admin/devices", `{"hostname":"Printer-1","source":"manual","fields":{"description":"HP"},"field_defs":[1]}`, ck)
    w = get(t, s, "/api/v1/admin/devices?q=Printer", ck)
    if !strings.Contains(w.Body.String(), "Printer-1") { t.Fatalf("search %s", w.Body) }
    w = get(t, s, "/api/v1/admin/export.csv", ck)
    if !strings.Contains(w.Body.String(), "MEOW-PC") { t.Fatalf("csv %s", w.Body) }
}
```

Run: `go test ./internal/api/ -v` → `undefined: login`.

- [ ] **Step 2: endpoints** (all under `RequirePanel`, spec §9 list)

| Endpoint | Behaviour |
|---|---|
| `POST /admin/login` | Task 9 |
| `GET /admin/devices?state=&city=&room=&owner=&q=&sort=&page=&per_page=50` | list; `q` matches hostname, user, RustDesk ID, disk serial, MAC, IPv4 substring; `total` in response |
| `GET /admin/devices/{id}` | card: identity (`code`, `agent_uuid`, fingerprint hash), field defs + values, `hardware` modules, `events`, `diff` between last two snapshots, `rustdesk://<id>` link, delivery state (`last_report_at`, `config_rejected` reason if any) |
| `POST /admin/devices` | manual device: `source=manual`, `state=active` immediately, `code` generated, fields set in one call |
| `POST /admin/devices/{id}/approve` | `owner` (person id) and `location` (room id) required; `422 field_validation` when a referenced row does not exist; sets `approved_at`, appends `event{approve}` |
| `POST /admin/devices/{id}/reject` | `reason` required (≥ 3 chars), appends `event{reject}`, device state stays `pending` and is marked `rejected` in the event payload |
| `POST /admin/devices/{id}/block` · `/unblock` | `reason` required for block; appends `event{block}`; report requests get `device_blocked` |
| `POST /admin/devices/{id}/credential/revoke` | sets `revoked_at`, appends `event{credential_revoke}`, returns `{"revoked":true}` |
| `POST /admin/devices/{id}/link` · `/unlink` | link to `target_id`; panel shows the pair only when fingerprint hash matches; `unlink` keeps both records (spec §18) |
| `PUT /admin/devices/{id}/fields` | `{"values":[{"field_def_id":1,"value":"…"}]}`; validated per Task 4, each change appends `field_change` with old and new value |
| `GET /admin/summary` | counts by city and room, `offline` list (no report > 3 h), `machine_left_office` events, share of devices without data 24+ h |
| `GET /admin/export.csv` | CSV: fixed columns (code, hostname, source, state, city, room, owner, user, rustdesk_id, last_report_at) + one column per visible `field_def`; values quoted, commas escaped; UTF-8 with BOM |

- [ ] **Step 3: tests, commit**

Run: `go test ./internal/api/ -v` → PASS
```bash
git add -A && git commit -m "Панель API: устройства, одобрение, блокировка, отзыв, связка, поля, CSV"
```

---

### Task 11: Directories, events, panel users

**Files:**
- Create: `internal/events/events.go`
- Modify: `internal/api/adminapi.go` (directories), `internal/store/store.go` (`AppendEvent`, `ListEvents(filter)`)
- Test: `internal/api/directories_test.go`

- [ ] **Step 1: failing test**

```go
func TestDirectoriesAndEvents(t *testing.T) {
    s := newTestServer(t)
    s.Store.NewUser("boss", "secret12", "operator")
    ck := login(t, s, "boss", "secret12")
    w := post(t, s, "/api/v1/admin/fields", `{"name":"инвентарный номер","type":"text","required":false,"position":1,"visible":true}`, ck)
    if w.Code != 200 { t.Fatalf("field %d %s", w.Code, w.Body) }
    w = post(t, s, "/api/v1/admin/fields", `{"name":"состояние","type":"select","options":"в работе\nв складе","required":true}`, ck)
    if w.Code != 200 { t.Fatalf("select %d %s", w.Code, w.Body) }
    w = post(t, s, "/api/v1/admin/fields", `{"name":"x","type":"widget"}`, ck)
    if w.Code != 400 { t.Fatalf("bad type %d", w.Code) }
    w = post(t, s, "/api/v1/admin/locations", `{"city":"Москва","room":"Офис 1","kind":"office"}`, ck)
    w = post(t, s, "/api/v1/admin/locations", `{"city":"Москва","room":"Удалённый","kind":"remote"}`, ck)
    if w.Code != 200 { t.Fatalf("remote room %d %s", w.Code, w.Body) }
    w = post(t, s, "/api/v1/admin/locations", `{"city":"Москва","room":"X","kind":"garage"}`, ck)
    if w.Code != 400 { t.Fatalf("bad kind %d", w.Code) }
    w = get(t, s, "/api/v1/admin/events?device_id=1&type=field_change", ck)
    if !strings.Contains(w.Body.String(), `"events"`) { t.Fatalf("events %s", w.Body) }
}
```

Run: `go test ./internal/api/ -v` → missing routes (404).

- [ ] **Step 2: CRUD endpoints**

`POST/PUT/DELETE /admin/fields`, `/admin/people`, `/admin/locations`, `/admin/users`; `GET` for each (ordered: fields by `position`, people by `name`, locations by `city` then `room`). Deletion rules: a `field_def` with stored values is not deletable — `422 field_validation` with message naming the count; a `person` referenced by a device is not deletable; a `location` with devices is not deletable. `PUT /admin/users` changes role and password (a user changes their own password; only `operator` creates users; `viewer` mutation is blocked by `RequirePanel`).

`event` types from spec §13 (append at the point of the action, one `AppendEvent(tx, type, deviceID, actor, payloadJSON)` call per mutation, inside the same transaction as the write). `GET /admin/events?device_id=&type=&actor=&since=&until=&limit=200` ordered by time desc. `config_published` and `config_rejected` events have `payload` with `config_version` and `reason`.

- [ ] **Step 3: tests, commit**

Run: `go test ./internal/api/ -v` → PASS
```bash
git add -A && git commit -m "Справочники, пользователи панели, журнал событий"
```

---

### Task 12: Geo (offline GeoLite2) and `machine_left_office`

**Files:**
- Create: `internal/geo/geo.go`
- Modify: `internal/store/store.go` (`GeoCache`, `SetDeviceGeo`, `LastPublicIPs(deviceID)`), `internal/api/agentapi.go` (report calls `geo.Look`)
- Test: `internal/geo/geo_test.go`

- [ ] **Step 1: failing test** (`geo_test.go`)

```go
func TestGeoEvent(t *testing.T) {
    g := New(nil, st) // no database → Look returns "" and no event, must not crash
    if g.Look("192.168.1.108") != "" { t.Fatal("private ip must not resolve") }
    g.Look("203.0.113.9")
    g.Look("203.0.113.9")
    g.Device(1, "198.51.100.7")
    if len(g.LeftOffice(1)) != 1 { t.Fatalf("left office events %v", g.LeftOffice(1)) }
}
```

Run: `go test ./internal/geo/ -v` → `undefined: New`.

- [ ] **Step 2: implementation** (`geo.go`)

- `Look(ip)`: RFC1918 / CGNAT ranges and `127.0.0.0/8` → `""` (a machine seen from the LAN has no public geo, and that is not an error). Otherwise, if `geo_cache` has the IP and it is younger than 24 h, return the cached city; else read the MaxMind DB (`maxminddb.Open(path)`, `City(country_name, subdivisions[0].name, city_name, accuracy_range)`); store cache row (ip, country, region, city, isp, at).
- `Device(deviceID, ip)`: compare `ip` with the device's observed set. If the new IP resolves to a city that differs from the city observed ≥ 3 times before → `event{machine_left_office}` with `{from_city,to_city,from_ip,to_ip}`; append once per change, not per report.
- CLI `krot geo-update` downloads `GeoLite2-City.mmdb` from `https://geoip.mmdb.maxmind.com/` using the license key in `/root/.secrets/maxmind.json`, writes to `/var/lib/krot/GeoLite2-City.mmdb` (0644), prints the `created` date from the DB. Missing key → non-zero exit with the message "ключа MaxMind нет". The MaxMind license (CC-BY-SA 4.0) is noted in the file header comment.
- Third-party lookups: none. The client IP is never sent outside the server.

- [ ] **Step 3: tests, commit**

Run: `go test ./internal/geo/ ./internal/api/ -v` → PASS
```bash
git add -A && git commit -m "Гео: GeoLite2 офлайн, кеш, событие machine_left_office"
```

---

### Task 13: CLI, serve wiring, export/import, migrate-db

**Files:**
- Create: `cmd/krot/main.go`, `cmd/krot/cli.go`, `cmd/krot/static.go`, `internal/dbcopy/copy.go`
- Test: `internal/dbcopy/copy_test.go`

- [ ] **Step 1: failing test** (`internal/dbcopy/copy_test.go`)

```go
func TestExportImportRoundTrip(t *testing.T) {
    a := open(t, "a.db")
    a.NewDevice(store.Device{AgentUUID: "u1", Hostname: "MEOW-PC", Code: "KR-7F3K"})
    a.AddCredential(store.Credential{KeyID: "a1b2c3d4", SecretHash: store.HashSecret("s"), DeviceID: 1, IssuedAt: "2026-12-02T10:00:00Z"})
    a.AddSnapshot(store.Snapshot{DeviceID: 1, CollectedAt: "2026-12-02T10:03:11Z", SHA256: "aa", Payload: []byte("x"), AcceptedAt: "2026-12-02T10:03:12Z"})
    dump := dbcopy.Export(a)
    b := open(t, "b.db")
    if err := dbcopy.Import(b, dump); err != nil { t.Fatal(err) }
    d, err := b.DeviceByCode("KR-7F3K")
    if err != nil { t.Fatal("device lost") }
    c, err := b.CredentialByKeyID("a1b2c3d4")
    if err != nil || c.DeviceID != d.ID { t.Fatal("credential lost") }
    hw, _ := b.LatestHardware(d.ID)
    if len(hw) == 0 { t.Fatal("hardware lost") }
    _ = b.Approve(d.ID, "2026-12-02T10:00:00Z")
    // export must not contain any private key, GitHub token, MaxMind key or password hash
    if strings.Contains(string(dump), "secret12") || strings.Contains(string(dump), "github_pat_") {
        t.Fatal("secret in dump")
    }
}
```

Run: `go test ./internal/dbcopy/ -v` → `undefined: Export`.

- [ ] **Step 2: export/import** (`dbcopy/copy.go`)

`Export(store) []byte`: one JSON object with `devices`, `credentials`, `fingerprints`, `hardware`, `field_defs`, `field_values`, `people`, `locations`, `panel_users` (login, role, **bcrypt hash excluded from the file** — the dump is a file on disk, so password hashes are omitted and `panel_users` carries only `login` + `role`; users are created by CLI on the target), `events`, `config_state`, `geo_cache`. `Import(store, dump)` applies in dependency order inside one transaction, preserving IDs. Counters verified after import: `len(devices)`, `len(credentials)`, `len(snapshots)` compared to the source; on mismatch → error, transaction rolled back. Dump contains no `panel_user` password hash, no private key, no GitHub/MaxMind token.

`krot export --out krot.json` and `krot import krot.json` in `cli.go`. This is the migration channel for devices, credentials and history (spec §11).

- [ ] **Step 3: migrate-db**

`krot migrate-db --to postgres --dsn "postgres://…" --db /var/lib/krot/krot.db`: open both stores, export from source, `Import` into the target, print per-table counts on both sides (`device`, `snapshot`, `field_value`, `event`) and fail on any mismatch. The target schema is created by the same migrations (Task 1).

- [ ] **Step 4: CLI and serve** (`cmd/krot/main.go`)

```go
// krot serve --listen :8010 --db /var/lib/krot/krot.db --keys /var/lib/krot/keys
//            --gh-token /root/.secrets/github.json --geo /var/lib/krot/GeoLite2-City.mmdb
func main() {
    switch os.Args[1] {
    case "serve": serve()
    case "admin": adminAdd()      // krot admin add <login> <viewer|operator>, password via KROT_PASSWORD env
    case "keygen": keygen()       // --dir, roles root|config|release; root goes to
                                  // /root/.secrets/krot (0600, outside the container),
                                  // config/release to /var/lib/krot/keys
    case "sign":  sign()          // --role config --in config.json --out config.sig
    case "verify": verify()       // --role config --in config.json --sig config.sig --trust root.json
    case "publish": publish()      // --config config.json --author <login>
    case "geo-update": geoUpdate()
    case "export": exportDump()
    case "import": importDump()
    case "migrate-db": migrateDB()
    default: usage()  // prints the ten error codes and the key rules of spec §18
    }
}
```

`serve()`: open store, `config.Service`, `geo.Service`, `panel.Auth`, `http.Server{Addr: listen, Handler: api.NewServer(...).ServeHTTP, ReadHeaderTimeout: 5s, ReadTimeout: 10s, WriteTimeout: 30s}`. Static panel: `//go:embed all:web` in `cmd/krot/static.go`, served at `/` (Phase 3 replaces `web/index.html`; the placeholder prints the version, the API base and a link to `/api/v1/healthz`). Graceful shutdown on `SIGTERM` (10 s drain) — required for container restarts.

- [ ] **Step 5: tests, commit**

Run: `go test ./... -v` → PASS; `go build ./cmd/krot` succeeds.
```bash
git add -A && git commit -m "CLI, serve, export/import, migrate-db"
```

---

### Task 14: Deploy and E2E on the live network

**Files:**
- Create: `Dockerfile`, `scripts/e2e.sh`, `README.md`

- [ ] **Step 1: Dockerfile**

```dockerfile
FROM golang:1.24 AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -ldflags "-s -w" -o /krot ./cmd/krot
FROM gcr.io/distroless/static-debian12
COPY --from=build /krot /krot
EXPOSE 8010
VOLUME /var/lib/krot
ENTRYPOINT ["/krot","serve","--listen",":8010","--db","/var/lib/krot/krot.db","--keys","/var/lib/krot/keys","--geo","/var/lib/krot/GeoLite2-City.mmdb"]
```

One port, plain HTTP, no TLS inside (NPM terminates TLS — spec §2). Build and run on Enigma:

```bash
docker build -t krot . && docker run -d --name krot -p 8010:8010 -v /opt/krot/data:/var/lib/krot krot
curl -s localhost:8010/api/v1/healthz
```

Expected: `{"status":"ok",…,"driver":"sqlite","config_version":1}`.

- [ ] **Step 2: NPM host** (via the NPM API at `https://nginx.zaininlab.ru/api`, credentials in `/root/.secrets/npm.json`): create proxy host `krot.zaininlab.ru` → `http://192.168.1.35:8010`, Let's Encrypt certificate, HTTP/2 on. The A-record `krot.zaininlab.ru` is created by the user (precedent: `devman.zaininlab.ru`). Verify: `curl -s https://krot.zaininlab.ru/api/v1/healthz` → 200 with `X-Request-Id` header present.

- [ ] **Step 3: E2E script** (`scripts/e2e.sh`, real server + real GitHub)

```bash
#!/usr/bin/env bash
set -euo pipefail
K=http://localhost:8010
# 1. keys and first config
krot keygen --dir /var/lib/krot/keys
krot publish --config scripts/config.example.json --author zaininlabad
# 2. enroll
curl -s $K/api/v1/enroll -H 'Content-Type: application/json' \
  -d '{"agent_uuid":"e2e-1","hostname":"MEOW-PC","fingerprint":{"smbios_uuid":"4E6F","macs":["0A:E0:AF:44:11:22"],"disk_serials":["W5D8"]}}' >/tmp/e.json
CRED=$(python3 -c 'import json;print(json.load(open("/tmp/e.json"))["credential"])')
CODE=$(python3 -c 'import json;print(json.load(open("/tmp/e.json"))["code"])')
# 3. report before approval must be device_pending
curl -s -o /tmp/x -w '%{http_code}\n' $K/api/v1/report -H "Authorization: Bearer $CRED" \
  -H 'Content-Type: application/json' --data-binary @scripts/snapshot.sample.json
# expected: 403 and "device_pending"
# 4. login, approve, set fields
curl -s -c /tmp/cj -X POST $K/api/v1/admin/login -d '{"login":"boss","password":"<KROT_PASSWORD>"}'
CSRF=$(python3 -c 'import json;print(json.load(open("/tmp/csrf.json"))["csrf"])')
curl -s -b /tmp/cj -H "X-CSRF: $CSRF" -X POST $K/api/v1/admin/devices/1/approve \
  -d '{"owner":1,"location":1}'
# 5. report accepted
curl -s -o /tmp/x -w '%{http_code}\n' $K/api/v1/report -H "Authorization: Bearer $CRED" \
  -H 'Content-Type: application/json' --data-binary @scripts/snapshot.sample.json
# expected 200 "accepted":"new"
# 6. same bytes again → duplicate; field edit → config published with bumped version; CSV export
curl -s -b /tmp/cj -H "X-CSRF: $CSRF" -X PUT $K/api/v1/admin/devices/1/fields \
  -d '{"values":[{"field_def_id":1,"value":"ИН-0042"}]}'
curl -s -b /tmp/cj $K/api/v1/export.csv | head -2
```

Expected output at the end: `403`, `200`, `200`, `duplicate`, CSV line containing `MEOW-PC`. `scripts/snapshot.sample.json` is the body of spec §4 (a real snapshot body, not a fixture with placeholders); `scripts/config.example.json` is the defaults from Task 8 with one endpoint.

- [ ] **Step 4: README.md**

Build, run, CLI commands, key rules (root offline, private keys never reach agents), the ten codes, the deploy commands, the panel login. Written in Russian.

- [ ] **Step 5: run E2E, commit**

```bash
bash scripts/e2e.sh
go test ./... && git add -A && git commit -m "Docker, NPM-хост, E2E, README"
```

---

## Self-review checklist for the executor

1. Spec §9 endpoint list — every endpoint has a task: enroll/report/healthz (6), admin devices/fields/people/locations/users/config/migration/summary/events/export.csv/installer (10, 11, 8); `/admin/installer` and `/admin/migration` are **Phase 2** (agent release artifacts and the migration screen) and are not in this plan.
2. Ten error codes: Task 5, tested by `TestErrorShapeAndRequestID`.
3. Spec §18 invariants: empty field ≠ 0 (Task 4), "not collected" ≠ "empty" (Task 2 module `errors`), credential reissue (Task 6), code immutable after approve (Task 10 — `approve` does not regenerate `code`), single config source (Task 8), agent does not write account fields (Task 10 — `PUT /fields` is panel-only, no agent route writes `field_value`).
4. Names used by later tasks match earlier tasks: `Store`, `Device`, `Credential`, `Snapshot`, `FleetConfig`, `APIError`, `NewServer`, `RateLimiter`, `ValidateFieldValue`, `Diff`, `Fingerprint.Hash`.
5. `go test ./...` after every task; no task commits with a failing test.

---

## What this plan does not cover

The spec covers three subsystems; each gets its own plan so each produces testable software on its own:

- **Phase 2 — Windows agent** (`docs/plans/2026-12-02-krot-agent.md`, written after Phase 1 lands): `krot.exe` roles, WMI collection on a locked thread, EDID, RustDesk ID, SQLite queue, config read + signature check + anti-rollback, self-update, tray, `krot-setup.exe` (service + autostart task + enroll + prints `code`), `--collect-json`, cross-compile `GOOS=windows CGO_ENABLED=0`, live collection on MeowPC (192.168.1.108) via WinRM, `/admin/installer` and `/admin/installer/code`, release assets.
- **Phase 3 — Panel UI** (`docs/plans/2026-12-02-krot-panel.md`): React+Vite, the eight screens of spec §5, Terminal Phosphor palette of spec §6, screenshots via chrome-headless-shell for the states of spec §5.
- **Phase 4 — Migration** (spec §11): the migration screen, the flow, the two-server test. Deferred by agreement: it is the exit route, not the main path.

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// newTestServer — сервер с временной SQLite; publish и подписи нет, гео нет.
func newTestServer(t *testing.T) (*Server, store.Store) {
	st, err := store.Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(st, NewRateLimiter(DefaultLimits), nil, "krot-office", []byte("test-secret"))
	return srv, st
}

func addUser(t *testing.T, st store.Store, login, password, role string) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.NewUser(login, string(hash), role); err != nil {
		t.Fatal(err)
	}
}

// loginAs возвращает session и csrf-значения из ответа.
func loginAs(t *testing.T, srv *Server, login, password string) (session, csrf string) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/login", strings.NewReader(`{"login":"`+login+`","password":"`+password+`"}`))
	srv.Routes().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("login %s: code %d body %s", login, w.Code, w.Body.String())
	}
	for _, c := range w.Result().Cookies() {
		switch c.Name {
		case "krot_session":
			session = c.Value
		case "krot_csrf":
			csrf = c.Value
		}
	}
	if session == "" || csrf == "" {
		t.Fatalf("cookies missing: session=%q csrf=%q", session, csrf)
	}
	return session, csrf
}

// doAs — запрос с сессией и CSRF, любой метод.
func doAs(t *testing.T, srv *Server, method, path, body, session, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "krot_session", Value: session})
	r.Header.Set("X-CSRF-Token", csrf)
	srv.Routes().ServeHTTP(w, r)
	return w
}

// postAs — запрос с сессией и CSRF.
func postAs(t *testing.T, srv *Server, path, body, session, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "krot_session", Value: session})
	r.Header.Set("X-CSRF-Token", csrf)
	srv.Routes().ServeHTTP(w, r)
	return w
}

func getAs(t *testing.T, srv *Server, path, session string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", path, nil)
	r.AddCookie(&http.Cookie{Name: "krot_session", Value: session})
	srv.Routes().ServeHTTP(w, r)
	return w
}

func TestLoginSessionAndRole(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	addUser(t, st, "viewer", "secret-word-2", "viewer")

	// без сессии чтение запрещено
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/devices", nil)
	srv.Routes().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("unauthenticated read: %d %s", w.Code, w.Body.String())
	}

	session, csrf := loginAs(t, srv, "boss", "secret-word-1")
	_ = csrf
	w = getAs(t, srv, "/api/v1/devices", session)
	if w.Code != 200 {
		t.Fatalf("operator read: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"fields"`) {
		t.Fatalf("list body: %s", w.Body.String())
	}

	// viewer читает, но не изменяет
	vsession, vcsrf := loginAs(t, srv, "viewer", "secret-word-2")
	w = getAs(t, srv, "/api/v1/devices", vsession)
	if w.Code != 200 {
		t.Fatalf("viewer read: %d", w.Code)
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/approve", `{}`, vsession, vcsrf)
	if w.Code != 403 {
		t.Fatalf("viewer mutation: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "operator") {
		t.Fatalf("role message missing: %s", w.Body.String())
	}
	// code стабилизирован: роль — отдельный code, не device_pending
	if !strings.Contains(w.Body.String(), `"code":"role_required"`) {
		t.Fatalf("role code: %s", w.Body.String())
	}

	// чужой csrf не принимается
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/approve", `{}`, session, "not-a-token")
	if w.Code != 401 {
		t.Fatalf("csrf forged: %d %s", w.Code, w.Body.String())
	}

	// просроченная сессия
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/approve", `{}`, "garbage", "")
	if w.Code != 401 {
		t.Fatalf("bad session: %d", w.Code)
	}

	// пароль не проходит
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/api/v1/login", strings.NewReader(`{"login":"boss","password":"nope"}`))
	srv.Routes().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("bad password: %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "boss") {
		t.Fatalf("login failure leaks the name: %s", w.Body.String())
	}
}

func TestPanelFieldRules(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")

	// поле+справочник
	w := postAs(t, srv, "/api/v1/fields", `{"name":"местоположение","type":"location","required":true,"position":1,"visible":true}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("field def: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/fields", `{"name":"плохое","type":"widget"}`, session, csrf)
	if w.Code != 422 {
		t.Fatalf("bad field type accepted: %d", w.Code)
	}
	w = postAs(t, srv, "/api/v1/locations", `{"city":"Москва","room":"Офис 1","kind":"office"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("location: %d %s", w.Code, w.Body.String())
	}

	_, err := st.NewDevice(store.Device{AgentUUID: "u1", Source: "agent", Code: "KR-ABCD"})
	if err != nil {
		t.Fatal(err)
	}
	// значение поля: тип проверяется, справочник — существованием
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/fields", `{"field_id":1,"value":"9"}`, session, csrf)
	if w.Code != 422 {
		t.Fatalf("reference to a missing location accepted: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/fields", `{"field_id":1,"value":"1"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("valid reference: %d %s", w.Code, w.Body.String())
	}

	// удаление справочника, на который есть ссылка
	w = httptest.NewRecorder()
	r := httptest.NewRequest("DELETE", "/api/v1/locations/1", nil)
	r.AddCookie(&http.Cookie{Name: "krot_session", Value: session})
	r.Header.Set("X-CSRF-Token", csrf)
	srv.Routes().ServeHTTP(w, r)
	if w.Code != 400 && w.Code != 422 {
		t.Fatalf("referenced location deleted with code %d: %s", w.Code, w.Body.String())
	}

	// журнал: поле изменено
	w = getAs(t, srv, "/api/v1/events?device_id=1&type=field_updated", session)
	if !strings.Contains(w.Body.String(), "field_updated") {
		t.Fatalf("event journal: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `\"new\":\"1\"`) {
		t.Fatalf("event payload missing old/new: %s", w.Body.String())
	}
}

func TestApproveBlockRevoke(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")

	w := postAs(t, srv, "/api/v1/devices/KR-ABCD/approve", `{}`, session, csrf)
	if w.Code != 404 {
		t.Fatalf("approve unknown code: %d %s", w.Code, w.Body.String())
	}
	dev, _ := st.NewDevice(store.Device{AgentUUID: "u1", Source: "agent", Code: "KR-ABCD"})
	if _, err := st.NewUser("x", "h", "viewer"); err != nil {
		t.Fatal(err)
	}
	_ = dev

	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/approve", `{}`, session, csrf)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"active"`) {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/block", `{}`, session, csrf)
	if w.Code != 422 {
		t.Fatalf("block without reason accepted: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/block", `{"reason":"уволен"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("block: %d %s", w.Code, w.Body.String())
	}
	got, _ := st.DeviceByCode("KR-ABCD")
	if got.State != "blocked" || got.BlockReason != "уволен" {
		t.Fatalf("state %+v", got)
	}
	// reason читается на карточке
	w = getAs(t, srv, "/api/v1/devices/KR-ABCD", session)
	if !strings.Contains(w.Body.String(), "уволен") {
		t.Fatalf("detail does not show the reason: %s", w.Body.String())
	}
	// отзыв credential без активного ключа — 404, с ключом — 200
	if err := st.AddCredential(store.Credential{KeyID: "abcd1234", SecretHash: store.HashSecret("s"),
		DeviceID: got.ID, IssuedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/revoke", `{}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("revoke: %d %s", w.Code, w.Body.String())
	}
	cred, err := st.CredentialByDevice(got.ID)
	if err == nil {
		t.Fatalf("active credential survived revoke: %+v", cred)
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/unblock", `{}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("unblock: %d %s", w.Code, w.Body.String())
	}
}

func TestLinkKeepsBothRecords(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")
	manual, _ := st.NewDevice(store.Device{Source: "manual", Code: "KR-ABCD", Hostname: "MAC-1"})
	agent, _ := st.NewDevice(store.Device{AgentUUID: "u1", Source: "agent", Code: "KR-DEFG", Hostname: "MEOW-PC"})

	w := postAs(t, srv, "/api/v1/devices/KR-ABCD/link", `{"target_code":"KR-DEFG"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("link: %d %s", w.Code, w.Body.String())
	}
	got, _ := st.DeviceByCode("KR-ABCD")
	if got.LinkedID != agent.ID {
		t.Fatalf("link %+v", got)
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/unlink", `{}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("unlink: %d", w.Code)
	}
	// обе записи остались (spec §1)
	if _, err := st.DeviceByCode("KR-ABCD"); err != nil {
		t.Fatal("manual record vanished")
	}
	if _, err := st.DeviceByCode("KR-DEFG"); err != nil {
		t.Fatal("agent record vanished")
	}
	got, _ = st.DeviceByCode("KR-ABCD")
	if got.LinkedID != 0 {
		t.Fatalf("link survived unlink: %+v", got)
	}
	// самосвязь
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/link", `{"target_code":"KR-ABCD"}`, session, csrf)
	if w.Code != 422 {
		t.Fatalf("self link accepted: %d", w.Code)
	}
	_ = manual
}

func TestUserManagement(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")

	w := postAs(t, srv, "/api/v1/users", `{"login":"view","password":"short","role":"viewer"}`, session, csrf)
	if w.Code != 422 {
		t.Fatalf("short password accepted: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/users", `{"login":"view","password":"secret-word-9","role":"viewer"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("user add: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "$2a$") {
		t.Fatalf("password hash leaked into the response: %s", w.Body.String())
	}
	w = getAs(t, srv, "/api/v1/users", session)
	if strings.Contains(w.Body.String(), "$2a$") {
		t.Fatalf("password hash leaked in the list: %s", w.Body.String())
	}
	// viewer не создаёт людей
	vsession, vcsrf := loginAs(t, srv, "view", "secret-word-9")
	w = postAs(t, srv, "/api/v1/people", `{"name":"Иван"}`, vsession, vcsrf)
	if w.Code != 403 {
		t.Fatalf("viewer created a person: %d", w.Code)
	}
	w = postAs(t, srv, "/api/v1/people", `{"name":"Иван"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("person add: %d %s", w.Code, w.Body.String())
	}
	w = doAs(t, srv, "PUT", "/api/v1/users/2", `{"role":"operator"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("role change: %d %s", w.Code, w.Body.String())
	}
	w = doAs(t, srv, "PUT", "/api/v1/users/2", `{"role":"admin"}`, session, csrf)
	if w.Code != 422 {
		t.Fatalf("unknown role accepted: %d", w.Code)
	}
	// новый пароль работает
	w = doAs(t, srv, "PUT", "/api/v1/users/2", `{"password":"secret-word-10"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("password change: %d", w.Code)
	}
	if _, csrf2 := func() (string, string) {
		s, c := loginAs(t, srv, "view", "secret-word-10")
		return s, c
	}(); csrf2 == "" {
		t.Fatal("new password does not log in")
	}
}

func TestSummaryAndCSV(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")
	_ = csrf
	if _, err := st.NewDevice(store.Device{AgentUUID: "u1", Source: "agent", Code: "KR-ABCD"}); err != nil {
		t.Fatal(err)
	}
	w := getAs(t, srv, "/api/v1/summary", session)
	if w.Code != 200 {
		t.Fatalf("summary: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "offline") {
		t.Fatalf("summary has no offline list: %s", w.Body.String())
	}
	w = getAs(t, srv, "/api/v1/export.csv", session)
	if w.Code != 200 {
		t.Fatalf("csv: %d", w.Code)
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, "\xEF\xBB\xBF") {
		t.Fatal("BOM missing")
	}
	if !strings.Contains(body, `"KR-ABCD"`) {
		t.Fatalf("csv has no device: %q", body[:min(len(body), 80)])
	}
	if !strings.Contains(strings.Split(body, "\n")[0], "rustdesk_id") {
		t.Fatalf("csv header: %s", strings.Split(body, "\n")[0])
	}
}

func TestConfigPublishMonotonic(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")
	published := map[string]string{}
	srv.SetPublisher(fakePublisher{published: published})
	srv.SetConfigSigner(func(body []byte) (string, error) { return "sig-for-" + string(body[:16]), nil })

	good := `{"fleet_id":"krot-office","config_version":1,"interval_sec":7200,"offline_after_sec":10800,` +
		`"modules":["base","cpu"],"endpoints":["https://krot.zaininlab.ru"],"panel":"https://krot.zaininlab.ru",` +
		`"channel":"stable"}`
	w := postAs(t, srv, "/api/v1/config", good, session, csrf)
	if w.Code != 200 {
		t.Fatalf("publish v1: %d %s", w.Code, w.Body.String())
	}
	if published["config.json"] == "" || published["config.sig"] == "" {
		t.Fatalf("files written: %v", published)
	}
	// версия ниже опубликованной
	w = postAs(t, srv, "/api/v1/config", strings.Replace(good, `"config_version":1`, `"config_version":1`, 1), session, csrf)
	if w.Code != 422 {
		t.Fatalf("same version published: %d %s", w.Code, w.Body.String())
	}
	// endpoint указывает на GitHub
	bad := strings.Replace(good, "https://krot.zaininlab.ru", "https://github.com/x/y", 2)
	w = postAs(t, srv, "/api/v1/config", bad, session, csrf)
	if w.Code != 422 {
		t.Fatalf("github endpoint accepted: %d %s", w.Code, w.Body.String())
	}
	// http endpoint
	w = postAs(t, srv, "/api/v1/config", strings.Replace(good, "https://", "http://", 2), session, csrf)
	if w.Code != 422 {
		t.Fatalf("http endpoint accepted: %d %s", w.Code, w.Body.String())
	}
	// viewer не публикует
	addUser(t, st, "view", "secret-word-10", "viewer")
	vsession, vcsrf := loginAs(t, srv, "view", "secret-word-10")
	w = postAs(t, srv, "/api/v1/config", strings.Replace(good, `"config_version":1`, `"config_version":2`, 1), vsession, vcsrf)
	if w.Code != 403 {
		t.Fatalf("viewer published config: %d %s", w.Code, w.Body.String())
	}
	// проверка версии: reading current state
	w = getAs(t, srv, "/api/v1/config", session)
	if !strings.Contains(w.Body.String(), `"config_version":1`) {
		t.Fatalf("config state: %s", w.Body.String())
	}
}

// Конфигурация задаётся на сервере: публикация без GitHub-издателя сохраняет
// конфиг в базу (план переезда 2026-12-16: конфиг живёт на сервере, агент
// получает его при каждом репорте; git-публикация — переходный шаг).
func TestPublishConfigWithoutPublisher(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")

	good := `{"fleet_id":"krot-office","config_version":1,"interval_sec":7200,"offline_after_sec":10800,` +
		`"modules":["base","cpu"],"endpoints":["https://krot.zaininlab.ru"],"panel":"https://krot.zaininlab.ru",` +
		`"channel":"stable"}`
	w := postAs(t, srv, "/api/v1/config", good, session, csrf)
	if w.Code != 200 {
		t.Fatalf("publish v1 without publisher: %d %s", w.Code, w.Body.String())
	}
	w = getAs(t, srv, "/api/v1/config", session)
	if !strings.Contains(w.Body.String(), `"config_version":1`) {
		t.Fatalf("config not saved: %s", w.Body.String())
	}
	// версия по-прежнему строго растёт
	w = postAs(t, srv, "/api/v1/config", good, session, csrf)
	if w.Code != 422 {
		t.Fatalf("same version published: %d %s", w.Code, w.Body.String())
	}
}

type fakePublisher struct{ published map[string]string }

func (f fakePublisher) Publish(path string, body []byte, message, author string) error {
	if path == "config.json" {
		f.published[path] = string(body)
		return nil
	}
	f.published[path] = string(body)
	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = model.Modules

// Таблица панели: список устройств отдаёт подсказки (CPU, RAM, свободное место,
// пользователь, RustDesk, город, владелец) одним запросом — панель не должна
// обращаться к API по числу устройств.
func TestDeviceListHints(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")

	d, err := st.NewDevice(store.Device{AgentUUID: "u1", Source: "agent", Code: "KR-HINT", State: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetHardwareModule(d.ID, "cpu", []byte(`{"name":"Xeon E5-2666 v3","cores":10,"logical":10,"speed_mhz":2900}`)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetHardwareModule(d.ID, "memory", []byte(`{"total_mb":16384,"used_mb":7168,"slots":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetHardwareModule(d.ID, "disks", []byte(`[{"name":"NVMe","serial":"W5D8","size_mb":242688,"free_mb":22528,"type":"ssd","system":true}]`)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetHardwareModule(d.ID, "rustdesk", []byte(`{"id":"1111111111","version":"1.2.6"}`)); err != nil {
		t.Fatal(err)
	}
	def, _ := st.AddFieldDef(store.FieldDef{Name: "владелец", Type: "person"})
	p, _ := st.NewPerson(store.Person{Name: "Матвей"})
	if err := st.SetFieldValue(store.FieldValue{DeviceID: d.ID, FieldDefID: def.ID,
		Value: strconv.FormatInt(p.ID, 10), UpdatedBy: "boss", UpdatedAt: "2026-12-02T10:00:00Z"}); err != nil {
		t.Fatal(err)
	}

	w := getAs(t, srv, "/api/v1/devices", session)
	if w.Code != 200 {
		t.Fatalf("code %d body %s", w.Code, w.Body.String())
	}
	var out struct {
		Devices []store.Device              `json:"devices"`
		Hints   map[string]store.DeviceHint `json:"hints"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	h, ok := out.Hints[strconv.FormatInt(d.ID, 10)]
	if !ok {
		t.Fatalf("hints не отдаёт устройство %d: %s", d.ID, w.Body.String())
	}
	if h.CPU != "Xeon E5-2666 v3" || h.FreeMB != 22528 || h.MemoryMB != 16384 {
		t.Fatalf("подсказка железа %+v", h)
	}
	if h.RustdeskID != "1111111111" {
		t.Fatalf("rustdesk %+v", h)
	}
	if h.Owner != "Матвей" {
		t.Fatalf("владелец из справочника: %+v", h)
	}
	_ = csrf
}

// За TLS-прокси cookie Secure; локальный http без TLS — cookie без Secure,
// иначе панель не получает сессию (spec §10).
func TestSecureCookieFlag(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	srv.SetSecureCookie(false)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/login", strings.NewReader(`{"login":"boss","password":"secret-word-1"}`))
	srv.Routes().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("code %d", w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Secure {
			t.Fatalf("cookie %s остаётся Secure при insecure-cookie", c.Name)
		}
	}
	srv.SetSecureCookie(true)
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/api/v1/login", strings.NewReader(`{"login":"boss","password":"secret-word-1"}`))
	srv.Routes().ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if !c.Secure {
			t.Fatalf("cookie %s потерял Secure по умолчанию", c.Name)
		}
	}
}

// X-Forwarded-Proto задаёт Secure: прокси сообщает, как пришёл запрос (spec §10).
// NPM ставит этот заголовок, и cookie становится Secure только когда клиент
// пришёл по TLS. Иначе панель за прокси по http не получает сессию: login
// проходит, а каждый следующий запрос — 401.
func TestCookieSecureFromForwardedProto(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	for _, tc := range []struct {
		proto  string
		secure bool
	}{
		{"http", false},
		{"https", true},
	} {
		w := loginWithProto(t, srv, "boss", "secret-word-1", tc.proto)
		if w.Code != 200 {
			t.Fatalf("login %s: code %d", tc.proto, w.Code)
		}
		for _, c := range w.Result().Cookies() {
			if c.Secure != tc.secure {
				t.Fatalf("proto %s: cookie %s Secure=%v, нужно %v", tc.proto, c.Name, c.Secure, tc.secure)
			}
		}
	}
	// флаг insecure-cookie сильнее заголовка: локальный прогон всегда без Secure
	srv.SetSecureCookie(false)
	w := loginWithProto(t, srv, "boss", "secret-word-1", "https")
	for _, c := range w.Result().Cookies() {
		if c.Secure {
			t.Fatalf("insecure-cookie: cookie %s остался Secure за https", c.Name)
		}
	}
}

func loginWithProto(t *testing.T, srv *Server, login, password, proto string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/login", strings.NewReader(`{"login":"`+login+`","password":"`+password+`"}`))
	if proto != "" {
		r.Header.Set("X-Forwarded-Proto", proto)
	}
	srv.Routes().ServeHTTP(w, r)
	return w
}

// Select-значение вне списка — field_validation (422), а не invalid_json:
// агент и панель разбирают code, список опций приходит в сообщении.
func TestSelectValueValidationCode(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-3", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-3")
	_, err := st.NewDevice(store.Device{AgentUUID: "u1", Source: "agent", Code: "KR-ABCD"})
	if err != nil {
		t.Fatal(err)
	}
	w := postAs(t, srv, "/api/v1/fields",
		`{"name":"состояние","type":"select","options":"в работе\nв складе","position":1,"visible":true}`,
		session, csrf)
	if w.Code != 200 {
		t.Fatalf("select field def: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/fields", `{"field_id":1,"value":"в ремонте"}`, session, csrf)
	if w.Code != 422 {
		t.Fatalf("code вне списка: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"code":"field_validation"`) {
		t.Fatalf("code: %s", body)
	}
	if !strings.Contains(body, "в работе") {
		t.Fatalf("список опций не в сообщении: %s", body)
	}
	w = postAs(t, srv, "/api/v1/devices/KR-ABCD/fields", `{"field_id":1,"value":"в работе"}`, session, csrf)
	if w.Code != 200 {
		t.Fatalf("значение из списка: %d %s", w.Code, w.Body.String())
	}
}

func TestGroupsAPI(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-4", "operator")
	addUser(t, st, "look", "secret-word-4", "viewer")
	opSess, opCsrf := loginAs(t, srv, "boss", "secret-word-4")
	viewSess, _ := loginAs(t, srv, "look", "secret-word-4")
	_, err := st.NewDevice(store.Device{AgentUUID: "u1", Source: "agent", Code: "KR-GRPA"})
	if err != nil {
		t.Fatal(err)
	}

	// viewer читает список, но не создаёт
	w := getAs(t, srv, "/api/v1/groups", viewSess)
	if w.Code != 200 {
		t.Fatalf("viewer GET groups: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/groups", `{"name":"нет"}`, viewSess, "")
	if w.Code != 403 || !strings.Contains(w.Body.String(), `"code":"role_required"`) {
		t.Fatalf("viewer POST groups: %d %s", w.Code, w.Body.String())
	}

	// оператор создаёт; позиция следующая
	w = postAs(t, srv, "/api/v1/groups", `{"name":"Офис МСК","description":"столица"}`, opSess, opCsrf)
	if w.Code != 200 {
		t.Fatalf("create group: %d %s", w.Code, w.Body.String())
	}
	var g store.DeviceGroup
	json.Unmarshal(w.Body.Bytes(), &g)
	if g.ID == 0 || g.Position == 0 {
		t.Fatalf("группа без id/позиции: %+v", g)
	}
	w = postAs(t, srv, "/api/v1/groups", `{"name":"Офис МСК"}`, opSess, opCsrf)
	if w.Code != 422 || !strings.Contains(w.Body.String(), `"code":"field_validation"`) {
		t.Fatalf("дубликат имени: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/groups", `{"name":"  "}`, opSess, opCsrf)
	if w.Code != 400 { // пустое имя — как у людей: invalid_json с причиной
		t.Fatalf("пустое имя: %d %s", w.Code, w.Body.String())
	}

	// PUT меняет имя и описание
	w = doAs(t, srv, "PUT", "/api/v1/groups/"+strconv.FormatInt(g.ID, 10),
		`{"name":"Офис Москва","description":"главный"}`, opSess, opCsrf)
	if w.Code != 200 {
		t.Fatalf("update group: %d %s", w.Code, w.Body.String())
	}
	w = getAs(t, srv, "/api/v1/groups", opSess)
	if !strings.Contains(w.Body.String(), "Офис Москва") || !strings.Contains(w.Body.String(), "главный") {
		t.Fatalf("обновление не видно: %s", w.Body.String())
	}

	// назначение машине; список отдаёт group_id
	w = postAs(t, srv, "/api/v1/devices/KR-GRPA/group", `{"group_id":`+strconv.FormatInt(g.ID, 10)+`}`, opSess, opCsrf)
	if w.Code != 200 {
		t.Fatalf("assign group: %d %s", w.Code, w.Body.String())
	}
	w = getAs(t, srv, "/api/v1/devices", opSess)
	if !strings.Contains(w.Body.String(), `"group_id":`+strconv.FormatInt(g.ID, 10)) {
		t.Fatalf("в списке нет group_id: %s", w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/devices/KR-NOSUCH/group", `{"group_id":1}`, opSess, opCsrf)
	if w.Code != 404 {
		t.Fatalf("чужой код: %d %s", w.Code, w.Body.String())
	}
	w = postAs(t, srv, "/api/v1/devices/KR-GRPA/group", `{"group_id":999}`, opSess, opCsrf)
	if w.Code != 404 {
		t.Fatalf("чужая группа: %d %s", w.Code, w.Body.String())
	}

	// снятие группы и удаление расцепляет машину
	w = postAs(t, srv, "/api/v1/devices/KR-GRPA/group", `{"group_id":0}`, opSess, opCsrf)
	if w.Code != 200 {
		t.Fatalf("unassign: %d %s", w.Code, w.Body.String())
	}
	postAs(t, srv, "/api/v1/devices/KR-GRPA/group", `{"group_id":`+strconv.FormatInt(g.ID, 10)+`}`, opSess, opCsrf)
	w = doAs(t, srv, "DELETE", "/api/v1/groups/"+strconv.FormatInt(g.ID, 10), "", opSess, opCsrf)
	if w.Code != 200 {
		t.Fatalf("delete group: %d %s", w.Code, w.Body.String())
	}
	d, err := st.DeviceByCode("KR-GRPA")
	if err != nil || d.GroupID != 0 {
		t.Fatalf("после удаления группы машина не расцеплена: %+v %v", d, err)
	}
}

func TestLoginWrongPasswordCode(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-5", "operator")
	w := doAs(t, srv, "POST", "/api/v1/login", `{"login":"boss","password":"неверный"}`, "", "")
	if w.Code != 401 || !strings.Contains(w.Body.String(), `"code":"invalid_credentials"`) {
		t.Fatalf("неверный пароль: %d %s", w.Code, w.Body.String())
	}
	w = doAs(t, srv, "POST", "/api/v1/login", `{"login":"неттакого","password":"любой"}`, "", "")
	if w.Code != 401 || !strings.Contains(w.Body.String(), `"code":"invalid_credentials"`) {
		t.Fatalf("неизвестное имя: %d %s", w.Code, w.Body.String())
	}
}

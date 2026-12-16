package api

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
)

// fakeGeo — город по IP из таблицы; офлайн-читалка GeoLite2 в v1 даёт то же
// поведение (spec §12).
type fakeGeo struct{ m map[string]string }

func (g fakeGeo) City(ip string) (string, bool) { c, ok := g.m[ip]; return c, ok }

func newAgentServer(t *testing.T, geo GeoService) (*Server, store.Store) {
	st, err := store.Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(st, NewRateLimiter(DefaultLimits), geo, "krot-office", []byte("test-secret"))
	return srv, st
}

const sampleEnroll = `{"agent_uuid":"11111111-1111-1111-1111-111111111111",` +
	`"fingerprint":{"smbios_uuid":"4E6F9C2A-1111","macs":["0A:E0:AF:44:11:22"],"disk_serials":["W5D8"]},` +
	`"hostname":"MEOW-PC","source":"agent","requested_code":""}`

const reportBody = `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z",` +
	`"modules":["base","cpu"],"errors":[],` +
	`"base":{"hostname":"MEOW-PC","os_name":"Windows 11 Pro","os_build":"10.0.22631","arch":"amd64",` +
	`"uptime_sec":4122,"logged_user":"Meow","console_user":"Meow"},` +
	`"cpu":{"name":"Xeon E5-2666 v3","cores":10,"logical":10,"speed_mhz":2900}}`

// postAgent — запрос от агента с credential; IP задаётся через X-Forwarded-For
// (последний элемент — добавленный прокси).
// wrap — тело репорта обёрнуто в {"report": …}: contract репорта (spec §6).
func wrap(snapshot string) string {
	return `{"agent_uuid":"11111111-1111-1111-1111-111111111111","report":` + snapshot + `}`
}

func postAgent(t *testing.T, srv *Server, path, body, credential, ip string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.RemoteAddr = ip + ":12345"
	r.Header.Set("X-Forwarded-For", ip)
	if credential != "" {
		r.Header.Set("Authorization", "Bearer "+credential)
	}
	srv.Routes().ServeHTTP(w, r)
	return w
}

func TestEnrollThenReport(t *testing.T) {
	srv, st := newAgentServer(t, nil)

	w := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("enroll: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"credential":"krt1_`) {
		t.Fatalf("no credential: %s", body)
	}
	cred := strings.Trim(strings.Split(strings.Split(body, `"credential":"`)[1], `"`)[0], `"`)
	code := strings.Split(strings.Split(body, `"device_code":"`)[1], `"`)[0]
	if !strings.HasPrefix(code, "KR-") {
		t.Fatalf("code %q", code)
	}
	dev, err := st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if dev.State != "pending" {
		t.Fatalf("state %q", dev.State)
	}

	// репорт до одобрения: устройство известно, одобрения нет (spec §9)
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "203.0.113.9")
	if w.Code != 403 || !strings.Contains(w.Body.String(), "device_pending") {
		t.Fatalf("pending report: %d %s", w.Code, w.Body.String())
	}

	// одобрение из панели: credential не выдаётся повторно (spec §9)
	w = postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "203.0.113.9")
	if !strings.Contains(w.Body.String(), `"credential":""`) {
		t.Fatalf("repeat enroll issued a credential: %s", w.Body.String())
	}
	if err := st.Approve(dev.ID, "2026-12-02T10:00:00Z"); err != nil {
		t.Fatal(err)
	}

	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("report: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"status":"ok"`) {
		t.Fatalf("report body: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"state":"active"`) {
		t.Fatalf("report does not carry approval state: %s", w.Body.String())
	}
	hw, err := st.LatestHardware(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hw["cpu"]) == 0 || len(hw["base"]) == 0 {
		t.Fatalf("hardware not stored: %v", hw)
	}
	got, _ := st.DeviceByCode(code)
	if got.LastReportAt != "2026-12-02T10:03:11Z" {
		t.Fatalf("last_report_at %q", got.LastReportAt)
	}
	if got.PublicIP != "203.0.113.9" {
		t.Fatalf("public ip %q", got.PublicIP)
	}

	// тот же снимок — повтор, запись не создаётся (spec §7)
	n0, _ := st.CountSnapshots(dev.ID)
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "203.0.113.9")
	if !strings.Contains(w.Body.String(), `"status":"duplicate"`) {
		t.Fatalf("duplicate: %s", w.Body.String())
	}
	n1, _ := st.CountSnapshots(dev.ID)
	if n1 != n0 {
		t.Fatalf("duplicate stored: %d -> %d", n0, n1)
	}

	// очередь: порядок по collected_at, «текущее железо» — самый новый снимок
	queue := `{"agent_uuid":"11111111-1111-1111-1111-111111111111","reports":[` + strings.Replace(reportBody, `"uptime_sec":4122`, `"uptime_sec":100`, 1) + `,` + strings.Replace(reportBody,
		`"2026-12-02T10:03:11Z"`, `"2026-12-02T08:00:00Z"`, 1) + `]}`
	w = postAgent(t, srv, "/api/v1/report", queue, cred, "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("queue: %d %s", w.Code, w.Body.String())
	}
	if strings.Count(w.Body.String(), `"status":"ok"`) != 2 {
		t.Fatalf("queue accepted: %s", w.Body.String())
	}
	got, _ = st.DeviceByCode(code)
	if got.LastReportAt != "2026-12-02T10:03:11Z" {
		t.Fatalf("queue moved the report time backwards: %q", got.LastReportAt)
	}
}

func TestCredentialErrors(t *testing.T) {
	srv, st := newAgentServer(t, nil)
	w := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "203.0.113.9")
	body := w.Body.String()
	cred := strings.Split(strings.Split(body, `"credential":"`)[1], `"`)[0]
	code := strings.Split(strings.Split(body, `"device_code":"`)[1], `"`)[0]
	dev, _ := st.DeviceByCode(code)
	if err := st.Approve(dev.ID, "2026-12-02T10:00:00Z"); err != nil {
		t.Fatal(err)
	}

	// заголовка нет
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), "", "203.0.113.9")
	if w.Code != 404 {
		t.Fatalf("no bearer: %d %s", w.Code, w.Body.String())
	}
	// чужой credential: ключ другого устройства. Сам ключ проходит проверку
	// подписи, но репорт с ним относится к чужой установке (spec §9).
	other := `{"agent_uuid":"22222222-2222-2222-2222-222222222222",` +
		`"fingerprint":{"smbios_uuid":"AAAA1111","macs":["AA:BB:CC:DD:EE:FF"],"disk_serials":["X1"]},` +
		`"hostname":"OTHER-PC","source":"agent","requested_code":""}`
	w = postAgent(t, srv, "/api/v1/enroll", other, "", "203.0.113.9")
	otherCred := strings.Split(strings.Split(w.Body.String(), `"credential":"`)[1], `"`)[0]
	otherCode := strings.Split(strings.Split(w.Body.String(), `"device_code":"`)[1], `"`)[0]
	otherDev, _ := st.DeviceByCode(otherCode)
	if err := st.Approve(otherDev.ID, "2026-12-02T10:00:01Z"); err != nil {
		t.Fatal(err)
	}
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), otherCred, "203.0.113.9")
	if w.Code != 403 || !strings.Contains(w.Body.String(), "credential_mismatch") {
		t.Fatalf("foreign credential: %d %s", w.Code, w.Body.String())
	}
	// format wrong
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), "krt1_zzzz_"+strings.Repeat("a", 48), "203.0.113.9")
	if w.Code != 404 {
		t.Fatalf("bad format: %d %s", w.Code, w.Body.String())
	}
	// отзыв: следующий репорт — credential_expired
	if err := st.RevokeCredential(cred[5:13], "2026-12-03T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "203.0.113.9")
	if w.Code != 401 || !strings.Contains(w.Body.String(), "credential_expired") {
		t.Fatalf("revoked: %d %s", w.Code, w.Body.String())
	}
	// блок: причина видна в ответе (spec §9)
	if err := st.RevokeCredential(cred[5:13], ""); err != nil {
		t.Fatal(err)
	}
	if err := st.Block(dev.ID, "уволен"); err != nil {
		t.Fatal(err)
	}
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "203.0.113.9")
	if w.Code != 403 || !strings.Contains(w.Body.String(), "уволен") {
		t.Fatalf("block reason missing: %d %s", w.Code, w.Body.String())
	}
}

func TestReportBodyLimit(t *testing.T) {
	srv, st := newAgentServer(t, nil)
	w := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "203.0.113.9")
	body := w.Body.String()
	cred := strings.Split(strings.Split(body, `"credential":"`)[1], `"`)[0]
	code := strings.Split(strings.Split(body, `"device_code":"`)[1], `"`)[0]
	dev, _ := st.DeviceByCode(code)
	if err := st.Approve(dev.ID, "2026-12-02T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	big := `{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z","modules":["base"],"errors":[],"base":` +
		`{"hostname":"MEOW-PC","os_name":"W","os_build":"1","arch":"amd64","uptime_sec":1,` +
		`"logged_user":"M","console_user":"M"},"note":"` + strings.Repeat("a", model.MaxBody) + `"}`
	w = postAgent(t, srv, "/api/v1/report", wrap(big), cred, "203.0.113.9")
	if w.Code != 413 {
		t.Fatalf("oversize body: %d %s", w.Code, w.Body.String()[:min(w.Body.Len(), 60)])
	}
	// тело, где модуль обещан и отсутствует — invalid_json, не 413
	w = postAgent(t, srv, "/api/v1/report",
		`{"agent_version":"1.0.0","collected_at":"2026-12-02T10:03:11Z","modules":["base","cpu"],"errors":[]}`,
		cred, "203.0.113.9")
	if w.Code != 400 {
		t.Fatalf("promised module missing: %d %s", w.Code, w.Body.String())
	}
}

func TestHealthzAndGeoEvent(t *testing.T) {
	geo := fakeGeo{m: map[string]string{"203.0.113.9": "Москва", "198.51.100.7": "Санкт-Петербург"}}
	srv, st := newAgentServer(t, geo)
	w := httptestHealthz(t, srv)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ok") {
		t.Fatalf("healthz: %d %s", w.Code, w.Body.String())
	}
	w = postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "203.0.113.9")
	body := w.Body.String()
	cred := strings.Split(strings.Split(body, `"credential":"`)[1], `"`)[0]
	code := strings.Split(strings.Split(body, `"device_code":"`)[1], `"`)[0]
	dev, _ := st.DeviceByCode(code)
	if err := st.Approve(dev.ID, "2026-12-02T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	// базовая линия: Москва
	for i := 0; i < 3; i++ {
		postAgent(t, srv, "/api/v1/report", wrap(strings.Replace(reportBody, "10:03:11",
			"11:0"+itoa(i)+":00", 1)), cred, "203.0.113.9")
	}
	w = postAgent(t, srv, "/api/v1/report", wrap(strings.Replace(reportBody, "10:03:11", "12:00:00", 1)), cred, "198.51.100.7")
	if w.Code != 200 {
		t.Fatalf("report from other city: %d %s", w.Code, w.Body.String())
	}
	events, err := st.ListEvents(store.EventFilter{Type: "machine_left_office", DeviceID: dev.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 {
		t.Fatal("machine_left_office not recorded")
	}
	if !strings.Contains(events[0].Payload, "Санкт-Петербург") {
		t.Fatalf("event payload: %s", events[0].Payload)
	}
	// повтор в том же городе события не создаёт
	postAgent(t, srv, "/api/v1/report", wrap(strings.Replace(reportBody, "10:03:11", "13:00:00", 1)), cred, "198.51.100.7")
	cities, _ := st.LastGeoCities(dev.ID, 5)
	if len(cities) != 2 {
		t.Fatalf("baseline cities %v", cities)
	}
}

func httptestHealthz(t *testing.T, srv *Server) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/healthz", nil)
	srv.Routes().ServeHTTP(w, r)
	return w
}

// TestReportUpdatesHostname: имя машины на сайте live-свойство репорта —
// переименовали хост, следующий репорт обновляет hostname в строке устройства.
// Конфиг приходит агенту с ответом на репорт (план переезда 2026-12-16):
// при каждой отправке агент получает актуальную конфигурацию — интервал,
// адреса, модули — без отдельного запроса.
func TestReportCarriesConfig(t *testing.T) {
	srv, st := newAgentServer(t, nil)
	w := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("enroll: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	cred := strings.Trim(strings.Split(strings.Split(body, `"credential":"`)[1], `"`)[0], `"`)
	code := strings.Split(strings.Split(body, `"device_code":"`)[1], `"`)[0]
	dev, err := st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Approve(dev.ID, "2026-12-02T10:00:00Z"); err != nil {
		t.Fatal(err)
	}

	// без опубликованного конфига ответ его не содержит
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("report: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), `"config"`) {
		t.Fatalf("config in response without published config: %s", w.Body.String())
	}

	cfg := `{"fleet_id":"krot-office","config_version":3,"interval_sec":300,"offline_after_sec":600,` +
		`"modules":["base"],"endpoints":["https://krot.zaininlab.ru"],"panel":"https://krot.zaininlab.ru",` +
		`"channel":"stable"}`
	if err := st.SaveConfigState(3, []byte(cfg), "boss"); err != nil {
		t.Fatal(err)
	}
	w = postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("report: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"config"`) || !strings.Contains(w.Body.String(), `"interval_sec":300`) {
		t.Fatalf("response carries no config: %s", w.Body.String())
	}
}

func TestReportUpdatesHostname(t *testing.T) {
	srv, st := newAgentServer(t, nil)

	w := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("enroll: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	cred := strings.Trim(strings.Split(strings.Split(body, `"credential":"`)[1], `"`)[0], `"`)
	code := strings.Split(strings.Split(body, `"device_code":"`)[1], `"`)[0]
	dev, err := st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Approve(dev.ID, "2026-12-02T10:00:00Z"); err != nil {
		t.Fatal(err)
	}

	renamed := strings.Replace(reportBody, `"hostname":"MEOW-PC"`, `"hostname":"RENAMED-PC"`, 1)
	w = postAgent(t, srv, "/api/v1/report", wrap(renamed), cred, "203.0.113.9")
	if w.Code != 200 {
		t.Fatalf("report: %d %s", w.Code, w.Body.String())
	}

	dev, err = st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Hostname != "RENAMED-PC" {
		t.Fatalf("hostname не обновился: %q", dev.Hostname)
	}
}

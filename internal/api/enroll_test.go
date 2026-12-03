package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// enrollAnswer: код машины и credential из ответа enroll — по ним строится
// повторная установка.
func enrollAnswer(t *testing.T, w *httptest.ResponseRecorder) (code, credential string) {
	t.Helper()
	var d struct {
		DeviceCode string `json:"device_code"`
		Credential string `json:"credential"`
		State      string `json:"state"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	return d.DeviceCode, d.Credential
}

// wrapAs: тело репорта от другого agent_uuid
func wrapAs(uuid, snapshot string) string {
	return `{"agent_uuid":"` + uuid + `","report":` + snapshot + `}`
}

// keyIDOf: публичная часть credential (krt1_<key id>_<secret>).
func keyIDOf(credential string) string {
	parts := strings.Split(credential, "_")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// withUUID: тело enroll с другим agent_uuid — переустановка агента даёт новый
// uuid той же машине.
func withUUID(t *testing.T, body, uuid string) string {
	t.Helper()
	const prefix = `"agent_uuid":"`
	i := strings.Index(body, prefix)
	if i < 0 {
		t.Fatal("нет agent_uuid")
	}
	j := strings.Index(body[i+len(prefix):], `"`)
	return body[:i+len(prefix)] + uuid + body[i+len(prefix)+j:]
}

// переустановка агента на известной машине: известная машина credential не
// выдаёт (spec §9: украденный ключ не обменивается на новый)
func TestReEnrollKnownDeviceGivesNoCredential(t *testing.T) {
	srv, st := newAgentServer(t, nil)
	first := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "1.2.3.4")
	if first.Code != 200 {
		t.Fatal(first.Code, first.Body.String())
	}
	code, cred := enrollAnswer(t, first)
	if cred == "" {
		t.Fatal("первый enroll не выдал credential")
	}
	second := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "1.2.3.4")
	if second.Code != 200 {
		t.Fatal(second.Code, second.Body.String())
	}
	code2, cred2 := enrollAnswer(t, second)
	if code2 != code {
		t.Fatalf("код машины изменился: %s → %s", code, code2)
	}
	if cred2 != "" {
		t.Fatalf("известная машина выдала credential: %s", cred2)
	}
	if _, err := st.DeviceByCode(code); err != nil {
		t.Fatal(err)
	}
	// машина одна: переустановка не создаёт вторую
	n, err := st.CountDevices()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("устройств %d", n)
	}
}

// переустановка после отзыва credential: новый ключ выдаётся, код тот же.
// Отзыв делает оператор в панели — это решение человека, а не обмен ключа.
func TestReEnrollAfterRevokeIssuesNewCredential(t *testing.T) {
	srv, st := newAgentServer(t, nil)
	first := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "1.2.3.4")
	code, cred := enrollAnswer(t, first)
	keyID := keyIDOf(cred)
	dev, err := st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeCredential(keyID, "2026-12-03T09:00:00Z"); err != nil {
		t.Fatal(err)
	}
	body := withUUID(t, sampleEnroll, "22222222-2222-2222-2222-222222222222")
	second := postAgent(t, srv, "/api/v1/enroll", body, "", "1.2.3.4")
	if second.Code != 200 {
		t.Fatal(second.Code, second.Body.String())
	}
	code2, cred2 := enrollAnswer(t, second)
	if code2 != code {
		t.Fatalf("код машины изменился: %s → %s", code, code2)
	}
	if cred2 == "" {
		t.Fatal("после отзыва credential не выдан")
	}
	if keyIDOf(cred2) == keyID {
		t.Fatal("тот же credential выдан повторно")
	}
	dev, err = st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if dev.AgentUUID != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("agent_uuid не обновлён: %s", dev.AgentUUID)
	}
	// новый credential работает: репорт проходит
	// одобрение: репорт принимает только одобренная машина (spec §9)
	if err := st.Approve(dev.ID, "2026-12-03T09:30:00Z"); err != nil {
		t.Fatal(err)
	}
	// репорт идёт новым uuid: переустановка агента выдаёт uuid заново
	newBody := wrapAs("22222222-2222-2222-2222-222222222222", reportBody)
	if resp := postAgent(t, srv, "/api/v1/report", newBody, cred2, "1.2.3.4"); resp.Code != 200 {
		t.Fatalf("репорт новым credential: %d %s", resp.Code, resp.Body.String())
	}
	// старый credential мёртв
	if resp := postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "1.2.3.4"); resp.Code != 401 {
		t.Fatalf("отозванный credential принят: %d", resp.Code)
	}
	// устройств по-прежнему одна
	if n, err := st.CountDevices(); err != nil || n != 1 {
		t.Fatalf("устройств %d", n)
	}
}

// блокировка: переустановка агента не размораживает машину (spec §9)
func TestReEnrollBlockedStaysBlocked(t *testing.T) {
	srv, st := newAgentServer(t, nil)
	first := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "1.2.3.4")
	code, _ := enrollAnswer(t, first)
	dev, err := st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Block(dev.ID, "уволен"); err != nil {
		t.Fatal(err)
	}
	second := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "1.2.3.4")
	if second.Code != 403 {
		t.Fatalf("код %d, нужен 403", second.Code)
	}
	if !strings.Contains(second.Body.String(), "device_blocked") {
		t.Fatal(second.Body.String())
	}
}

// переустановка известной машины с активным credential: установка та же,
// credential остаётся действующим (spec §7)
func TestReEnrollSameUUIDKeepsCredentialActive(t *testing.T) {
	srv, st := newAgentServer(t, nil)
	first := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "1.2.3.4")
	code, cred := enrollAnswer(t, first)
	dev, err := st.DeviceByCode(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Approve(dev.ID, "2026-12-03T09:30:00Z"); err != nil {
		t.Fatal(err)
	}
	second := postAgent(t, srv, "/api/v1/enroll", sampleEnroll, "", "1.2.3.4")
	if _, cred2 := enrollAnswer(t, second); cred2 != "" {
		t.Fatal("второй enroll выдал credential")
	}
	if resp := postAgent(t, srv, "/api/v1/report", wrap(reportBody), cred, "1.2.3.4"); resp.Code != 200 {
		t.Fatalf("репорт: %d %s", resp.Code, resp.Body.String())
	}
	// установка та же: второй enroll не плодит устройств
	if n, err := st.CountDevices(); err != nil || n != 1 {
		t.Fatalf("устройств %d", n)
	}
}

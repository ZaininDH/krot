package agent

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ZaininDH/krot/internal/model"
)

// fakeTransport: ответы по порядку, вызовы записываются — сеть не трогается
type fakeTransport struct {
	replies []*Response
	calls   []Call
}

type Call struct {
	Path string
	Body []byte
	Cred string
}

func (f *fakeTransport) Post(path string, body []byte, cred string) (*Response, error) {
	f.calls = append(f.calls, Call{Path: path, Body: body, Cred: cred})
	if len(f.replies) == 0 {
		return nil, errors.New("network down")
	}
	r := f.replies[0]
	f.replies = f.replies[1:]
	return r, nil
}

func reply(status int, body string) *Response {
	r := &Response{Status: status}
	var d map[string]any
	if json.Unmarshal([]byte(body), &d) == nil {
		if e, ok := d["error"].(map[string]any); ok {
			r.Code, _ = e["code"].(string)
			r.Message, _ = e["message"].(string)
		} else {
			r.Data = d
		}
	}
	return r
}

func testFingerprint() model.Fingerprint {
	return model.Fingerprint{
		SMBIOSUUID:  "7A21C9F0-1111-2222-3333-444455556666",
		MACs:        []string{"0A-E0-AF-A4-09-83"},
		DiskSerials: []string{"W5D8A1B2C3"},
	}
}

// enroll даёт credential и код машины; состояние сохраняется
func TestEnrollGivesCredentialAndCode(t *testing.T) {
	tr := &fakeTransport{replies: []*Response{reply(200,
		`{"device_code":"KR-ABCD","credential":"krt1_0000dead_aaaa","state":"pending"}`)}}
	st := &State{}
	if err := Enroll(tr, st, testFingerprint(), "MEOW-PC"); err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if st.Code != "KR-ABCD" {
		t.Fatalf("code: %q", st.Code)
	}
	if st.Credential != "krt1_0000dead_aaaa" {
		t.Fatalf("credential: %q", st.Credential)
	}
	if st.State != "pending" {
		t.Fatalf("state: %q", st.State)
	}
	if !isUUID(st.UUID) {
		t.Fatalf("uuid: %q", st.UUID)
	}
	// тело enroll — все обязательные поля (spec §7)
	var body map[string]any
	if err := json.Unmarshal(tr.calls[0].Body, &body); err != nil {
		t.Fatal(err)
	}
	if body["agent_uuid"] != st.UUID || body["hostname"] != "MEOW-PC" || body["source"] != "agent" {
		t.Fatalf("тело: %v", body)
	}
	if body["requested_code"] != "" {
		t.Fatalf("requested_code: %v", body["requested_code"])
	}
	if _, ok := body["fingerprint"]; !ok {
		t.Fatal("fingerprint не отправлен")
	}
}

// повтор enroll известной машины: credential приходит пустым — сохранённый не
// меняется (spec §9: украденный ключ не обменивается на новый)
func TestRepeatEnrollKeepsSavedCredential(t *testing.T) {
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_0000dead_aaaa", Code: "KR-ABCD"}
	tr := &fakeTransport{replies: []*Response{reply(200,
		`{"device_code":"KR-ABCD","credential":"","state":"approved"}`)}}
	if err := Enroll(tr, st, testFingerprint(), "MEOW-PC"); err != nil {
		t.Fatal(err)
	}
	if st.Credential != "krt1_0000dead_aaaa" {
		t.Fatalf("credential перезаписан пустым: %q", st.Credential)
	}
	if st.UUID != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("uuid потерян: %q", st.UUID)
	}
	if st.State != "approved" {
		t.Fatalf("state: %q", st.State)
	}
}

// машина в листе ожидания — это не ошибка: агент работает дальше
func TestEnrollPendingIsNotAnError(t *testing.T) {
	tr := &fakeTransport{replies: []*Response{reply(200,
		`{"device_code":"KR-ABCD","credential":"krt1_0000dead_aaaa","state":"pending"}`)}}
	st := &State{}
	if err := Enroll(tr, st, testFingerprint(), "MEOW-PC"); err != nil {
		t.Fatalf("pending посчитан ошибкой: %v", err)
	}
}

// enroll не прошёл — uuid сохраняется: следующая попытка тот же агент,
// а не новая машина (spec §7)
func TestEnrollFailureKeepsUUID(t *testing.T) {
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_0000dead_aaaa"}
	tr := &fakeTransport{replies: []*Response{reply(403,
		`{"error":{"code":"device_blocked","message":"машина заблокирована"}}`)}}
	err := Enroll(tr, st, testFingerprint(), "MEOW-PC")
	if err == nil {
		t.Fatal("device_blocked не сообщён")
	}
	if !strings.Contains(err.Error(), "device_blocked") {
		t.Fatalf("ошибка: %v", err)
	}
	if st.UUID != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("uuid потерян: %q", st.UUID)
	}
	if st.Credential != "krt1_0000dead_aaaa" {
		t.Fatalf("credential потерян: %q", st.Credential)
	}
}

// fingerprint не опознаёт машину — enroll не делается, на сервер тело не уходит
func TestEnrollNeedsValidFingerprint(t *testing.T) {
	tr := &fakeTransport{replies: []*Response{reply(200, `{}`)}}
	st := &State{}
	err := Enroll(tr, st, model.Fingerprint{}, "MEOW-PC")
	if err == nil {
		t.Fatal("пустой fingerprint принят")
	}
	if len(tr.calls) != 0 {
		t.Fatalf("запрос ушёл с пустым fingerprint: %d", len(tr.calls))
	}
}

// agent.json переживает перезапуск: запись атомарная, чтение без потерь
func TestStateRoundTrip(t *testing.T) {
	path := t.TempDir() + "/agent.json"
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_0000dead_aaaa",
		Code: "KR-ABCD", State: "approved"}
	if err := SaveState(path, st); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.UUID != st.UUID || got.Credential != st.Credential || got.Code != st.Code {
		t.Fatalf("потеряно: %+v", got)
	}
	// нет файла — новой пустой; вызывающий создаёт uuid
	if s2, err := LoadState(path + ".none"); err == nil {
		t.Fatalf("пустой файл принят: %+v", s2)
	}
}

// uuid v4: формат и версия (агент выдаёт uuid сам, сервер его не выдаёт)
func TestNewUUID(t *testing.T) {
	for i := 0; i < 5; i++ {
		u := NewUUID()
		if !isUUID(u) {
			t.Fatalf("uuid: %q", u)
		}
		if u[14] != '4' {
			t.Fatalf("версия uuid: %q", u)
		}
	}
	if NewUUID() == NewUUID() {
		t.Fatal("uuid повторяется")
	}
}

func isUUID(s string) bool {
	return len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-'
}

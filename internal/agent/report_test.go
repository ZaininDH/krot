package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ZaininDH/krot/internal/model"
)

func item(t *testing.T, at string) QueueItem {
	t.Helper()
	s, err := BuildSnapshot(fixture(t, fixMeow), "1.0.0", at)
	if err != nil {
		t.Fatal(err)
	}
	return QueueItem{CollectedAt: s.CollectedAt, SHA256: s.SHA256, Body: s.Body}
}

// очередь переживает перезапуск: запись → чтение → те же снимки
func TestQueueRoundTrip(t *testing.T) {
	path := t.TempDir() + "/queue.json"
	q := []QueueItem{item(t, "2026-12-03T10:00:00Z"), item(t, "2026-12-03T08:00:00Z")}
	if err := SaveQueue(path, q); err != nil {
		t.Fatal(err)
	}
	got, err := LoadQueue(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("_items %d", len(got))
	}
	if got[0].CollectedAt != "2026-12-03T08:00:00Z" {
		t.Fatalf("порядок: %s, %s", got[0].CollectedAt, got[1].CollectedAt)
	}
	// порядок по collected_at: очередь из offline-окна приходит вперемешку,
	// сервер считает «текущее железо» по самому новому (spec §6)
	for i := 1; i < len(got); i++ {
		if got[i-1].CollectedAt > got[i].CollectedAt {
			t.Fatalf("порядок нарушен: %v", got)
		}
	}
	if _, err := LoadQueue(path + ".none"); err == nil {
		t.Fatal("пустой файл принят")
	}
}

// лимит очереди: 500 событий; лишние — самые старые (spec §7)
func TestQueueLimitFiveHundred(t *testing.T) {
	var q []QueueItem
	for i := 0; i < 502; i++ {
		at := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Hour)
		q = append(q, QueueItem{CollectedAt: at.Format(time.RFC3339), SHA256: fmt.Sprintf("%064x", i),
			Body: []byte(`{}`)})
	}
	q = TrimQueue(q)
	if len(q) != 500 {
		t.Fatalf("размер %d", len(q))
	}
	// остались новые: первый — 2-й по времени, последний — 502-й
	if q[0].SHA256 != fmt.Sprintf("%064x", 2) {
		t.Fatalf("первый: %s", q[0].SHA256)
	}
	if q[len(q)-1].SHA256 != fmt.Sprintf("%064x", 501) {
		t.Fatalf("последний: %s", q[len(q)-1].SHA256)
	}
}

// срок хранения: 168 ч; снятое позже срока не отправляется (spec §7)
func TestQueueExpiry(t *testing.T) {
	base := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	old := base.Add(-169 * time.Hour).Format(time.RFC3339)
	recent := base.Add(-167 * time.Hour).Format(time.RFC3339)
	q := []QueueItem{{CollectedAt: old, SHA256: "a", Body: []byte(`{}`)},
		{CollectedAt: recent, SHA256: "b", Body: []byte(`{}`)}}
	kept := ExpireQueue(q, base)
	if len(kept) != 1 || kept[0].SHA256 != "b" {
		t.Fatalf("после expiry: %v", kept)
	}
}

// батч ≤ 1 MiB: в один POST входит столько снимков, сколько проходит по
// размеру; порядок по времени сохраняется (spec §7)
func TestBatchUnderOneMebibyte(t *testing.T) {
	var q []QueueItem
	for i := 0; i < 10; i++ {
		q = append(q, item(t, time.Date(2026, 12, 3, i, 0, 0, 0, time.UTC).Format(time.RFC3339)))
	}
	one := len(q[0].Body)
	if one == 0 {
		t.Fatal("пустое тело снимка")
	}
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_dead_beef"}
	// лимит, в который влезает ровно 3 снимка: размер тела посчитан, не угадан
	exact, err := ReportBody(st, q[:3])
	if err != nil {
		t.Fatal(err)
	}
	limit := len(exact)
	batch := PickBatch(st, q, limit)
	if len(batch) != 3 {
		t.Fatalf("батч %d снимков при лимите %d (один = %d)", len(batch), limit, one)
	}
	if batch[0].CollectedAt != "2026-12-03T00:00:00Z" {
		t.Fatalf("батч начинается с %s", batch[0].CollectedAt)
	}
	// тело батча: agent_uuid + reports[], и оно не больше лимита
	body, err := ReportBody(st, batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > limit {
		t.Fatalf("тело %d > лимита %d", len(body), limit)
	}
	var req struct {
		AgentUUID string            `json:"agent_uuid"`
		Reports   []json.RawMessage `json:"reports"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	if req.AgentUUID != st.UUID || len(req.Reports) != 3 {
		t.Fatalf("тело: %d снимков, uuid %q", len(req.Reports), req.AgentUUID)
	}
}

// один снимок, превышающий лимит — не входит ни в один батч: его нельзя
// отправить, и очередь его не теряет (сервер ответил бы 413)
func TestOversizedItemNotBatched(t *testing.T) {
	big := QueueItem{CollectedAt: "2026-12-03T00:00:00Z", SHA256: strings.Repeat("a", 64),
		Body: []byte(`{"big":` + strings.Repeat("1", model.MaxBody) + `}`)}
	q := []QueueItem{big, item(t, "2026-12-03T01:00:00Z")}
	batch := PickBatch(&State{UUID: "11111111-1111-1111-1111-111111111111"}, q, model.MaxBody)
	if len(batch) != 1 {
		t.Fatalf("батч %d", len(batch))
	}
	if batch[0].SHA256 == big.SHA256 {
		t.Fatal("снимок больше 1 MiB попал в батч")
	}
}

// принятое и «duplicate» снимаются из очереди; остальные остаются (spec §7)
func TestAcceptedRemovesFromQueue(t *testing.T) {
	q := []QueueItem{item(t, "2026-12-03T00:00:00Z"), item(t, "2026-12-03T01:00:00Z"),
		item(t, "2026-12-03T02:00:00Z")}
	res := reply(200, fmt.Sprintf(`{"accepted":[{"accepted":{"status":"ok","sha256":"%s"}},`+
		`{"accepted":{"status":"duplicate","sha256":"%s"}}]}`, q[0].SHA256, q[1].SHA256))
	left, stop, reason := ApplyResponse(q, res)
	if stop || reason != "" {
		t.Fatalf("stop=%v reason=%q", stop, reason)
	}
	if len(left) != 1 || left[0].SHA256 != q[2].SHA256 {
		t.Fatalf("осталось: %d", len(left))
	}
}

// credential отозван: очередь снимается, отправка останавливается (spec §9)
func TestCredentialExpiredStopsSending(t *testing.T) {
	q := []QueueItem{item(t, "2026-12-03T00:00:00Z"), item(t, "2026-12-03T01:00:00Z")}
	res := &Response{Status: 401, Code: "credential_expired", Message: "credential отозван"}
	left, stop, reason := ApplyResponse(q, res)
	if !stop {
		t.Fatal("отправка не остановлена")
	}
	if len(left) != 0 {
		t.Fatalf("очередь не снята: %d", len(left))
	}
	if !strings.Contains(reason, "credential") {
		t.Fatalf("причина: %q", reason)
	}
}

// машина заблокирована: эти снимки не примут никогда, их снимаем и
// записываем причину; credential жив, отправка продолжается (spec §9)
func TestDeviceBlockedRemovesAndRecords(t *testing.T) {
	q := []QueueItem{item(t, "2026-12-03T00:00:00Z")}
	res := &Response{Status: 403, Code: "device_blocked", Message: "одобрения нет"}
	left, stop, reason := ApplyResponse(q, res)
	if stop {
		t.Fatal("blocked остановил отправку: агент продолжит после снятия блокировки")
	}
	if len(left) != 0 {
		t.Fatalf("осталось %d", len(left))
	}
	if !strings.Contains(reason, "device_blocked") {
		t.Fatalf("причина: %q", reason)
	}
}

// device_pending: очередь сохраняется, поведение не меняется (spec §7)
func TestPendingKeepsQueue(t *testing.T) {
	q := []QueueItem{item(t, "2026-12-03T00:00:00Z")}
	res := &Response{Status: 403, Code: "device_pending", Message: "одобрения нет"}
	left, stop, reason := ApplyResponse(q, res)
	if stop {
		t.Fatal("pending остановил агента")
	}
	if len(left) != 1 {
		t.Fatalf("очередь потеряна: %d", len(left))
	}
	if reason == "" {
		t.Fatal("pending не записан в причину")
	}
}

// rate_limited: повтор через Retry-After, очередь не трогается (spec §9)
func TestRateLimitedKeepsQueue(t *testing.T) {
	q := []QueueItem{item(t, "2026-12-03T00:00:00Z")}
	res := &Response{Status: 429, Code: "rate_limited", RetryAfter: 30}
	left, stop, reason := ApplyResponse(q, res)
	if stop {
		t.Fatal("rate_limited остановил агента")
	}
	if len(left) != 1 {
		t.Fatalf("очередь потеряна: %d", len(left))
	}
	if res.RetryAfter != 30 {
		t.Fatalf("Retry-After: %d", res.RetryAfter)
	}
	if reason == "" {
		t.Fatal("reason пустой")
	}
}

// unknown_device: credential не найден — uuid сохраняется, агент enrolled-ится
// заново, очередь остаётся (spec §9)
func TestUnknownDeviceKeepsQueueAndUUID(t *testing.T) {
	q := []QueueItem{item(t, "2026-12-03T00:00:00Z")}
	res := &Response{Status: 404, Code: "unknown_device", Message: "credential нет в базе"}
	left, stop, reason := ApplyResponse(q, res)
	if stop {
		t.Fatal("unknown_device остановил агента навсегда")
	}
	if len(left) != 1 {
		t.Fatalf("очередь потеряна: %d", len(left))
	}
	if reason == "" {
		t.Fatal("причина не записана")
	}
}

// репорт собирается и кладётся в очередь: collected_at, sha256 и тело
// считаются по каноническим байтам (spec §4)
func TestReportCollectsIntoQueue(t *testing.T) {
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_dead_beef"}
	q, err := CollectReport(fixture(t, fixMeow), "1.0.0", "2026-12-03T09:00:00Z", []QueueItem{}, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 1 {
		t.Fatalf("очередь %d", len(q))
	}
	if q[0].CollectedAt != "2026-12-03T09:00:00Z" {
		t.Fatalf("collected_at: %s", q[0].CollectedAt)
	}
	s, err := model.DecodeSnapshot(q[0].Body)
	if err != nil {
		t.Fatalf("снимок из очереди не разбирается: %v", err)
	}
	if s.SHA256 != q[0].SHA256 {
		t.Fatalf("sha256: %s vs %s", q[0].SHA256, s.SHA256)
	}
	if s.Base.Hostname != "DESKTOP-DF6TRRN" {
		t.Fatalf("hostname: %s", s.Base.Hostname)
	}
}

// отправка: POST /api/v1/report с Bearer; очередь сокращается на принятые
func TestSendReportsPostsAndPrunes(t *testing.T) {
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_dead_beef"}
	q := []QueueItem{item(t, "2026-12-03T00:00:00Z"), item(t, "2026-12-03T01:00:00Z")}
	tr := &fakeTransport{replies: []*Response{reply(200, fmt.Sprintf(
		`{"accepted":[{"accepted":{"status":"ok","sha256":"%s"}}]}`, q[0].SHA256))}}
	left, res, err := SendReports(tr, st, q)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 {
		t.Fatalf("status %d", res.Status)
	}
	if len(left) != 1 || left[0].SHA256 != q[1].SHA256 {
		t.Fatalf("осталось %d", len(left))
	}
	call := tr.calls[0]
	if call.Path != "/api/v1/report" {
		t.Fatalf("path %s", call.Path)
	}
	if call.Cred != st.Credential {
		t.Fatalf("credential: %q", call.Cred)
	}
}

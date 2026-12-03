package agent

import (
	"os"
	"strings"
	"testing"
	"time"
)

// установка: бинарник копируется, agent.json не трогается (spec §18)
func TestInstallLeavesAgentJSON(t *testing.T) {
	dir := t.TempDir()
	bin := dir + "/src.exe"
	if err := os.WriteFile(bin, []byte("старый бинарник"), 0755); err != nil {
		t.Fatal(err)
	}
	dst := dir + "/dst.exe"
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_dead_beef", Code: "KR-ABCD"}
	if err := SaveState(dir+"/agent.json", st); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(dir + "/agent.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := InstallExe(bin, dst); err != nil {
		t.Fatalf("InstallExe: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "старый бинарник" {
		t.Fatalf("бинарник не скопирован: %q", got)
	}
	after, err := os.ReadFile(dir + "/agent.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("agent.json переписан установкой")
	}
	// временного файла после атомарной записи оставаться не должно
	if _, err := os.Stat(dst + ".tmp"); err == nil {
		t.Fatal("остался .tmp")
	}
}

// повторная установка поверх существующего бинарника: содержимое заменяется
// целиком, состояние не трогается
func TestInstallReplacesExistingExe(t *testing.T) {
	dir := t.TempDir()
	bin := dir + "/src.exe"
	dst := dir + "/dst.exe"
	if err := os.WriteFile(dst, []byte("установленная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("новая версия"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := InstallExe(bin, dst); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "новая версия" {
		t.Fatalf("бинарник не заменён: %q", raw)
	}
}

// снятие службы: файлы состояния и очереди остаются (spec §18: агент можно
// снять и поставить заново, машина та же)
func TestUninstallLeavesData(t *testing.T) {
	dir := t.TempDir()
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_dead_beef", Code: "KR-ABCD"}
	if err := SaveState(dir+"/agent.json", st); err != nil {
		t.Fatal(err)
	}
	if err := SaveQueue(dir+"/queue.json", []QueueItem{{CollectedAt: "2026-12-03T10:00:00Z", SHA256: "a", Body: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	if err := UninstallData(dir); err != nil {
		t.Fatalf("UninstallData: %v", err)
	}
	if _, err := LoadState(dir + "/agent.json"); err != nil {
		t.Fatalf("agent.json потерян при снятии службы: %v", err)
	}
	q, err := LoadQueue(dir + "/queue.json")
	if err != nil {
		t.Fatalf("queue.json потерян: %v", err)
	}
	if len(q) != 1 {
		t.Fatalf("очередь потеряна: %d", len(q))
	}
}

// лоток читает состояние службы: статус пишется после каждого прогона
// fixedClock: часы, которые всегда дают одно время
func fixedClock(at string) func() time.Time {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		panic(err)
	}
	return func() time.Time { return t }
}

func TestStatusRoundTrip(t *testing.T) {
	path := t.TempDir() + "/status.json"
	st := &Status{Code: "KR-ABCD", State: "approved", Result: "ok",
		LastReport: "2026-12-03T12:00:00Z", Version: "1.0.0", Queue: 0}
	if err := SaveStatus(path, st); err != nil {
		t.Fatal(err)
	}
	got, err := LoadStatus(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Code != "KR-ABCD" || got.Result != "ok" {
		t.Fatalf("статус: %+v", got)
	}
	// нет файла — пустой статус: лоток показывает «агент ещё не отправлял»
	if s2, err := LoadStatus(path + ".none"); err != nil {
		t.Fatalf("отсутствие статуса — ошибка: %v", err)
	} else if s2.Result != "" {
		t.Fatalf("пустой статус: %+v", s2)
	}
}

// прогон записывает статус: код, результат, время и длину очереди
func TestRunWritesStatus(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStatus(d.StatusPath)
	if err != nil {
		t.Fatalf("status.json не записан: %v", err)
	}
	if st.Code != "KR-ABCD" {
		t.Fatalf("код: %q", st.Code)
	}
	if st.Result != "ok" {
		t.Fatalf("результат: %q", st.Result)
	}
	if st.LastReport != "2026-12-03T12:00:00Z" {
		t.Fatalf("время репорта: %q", st.LastReport)
	}
	if st.Queue != 0 {
		t.Fatalf("очередь: %d", st.Queue)
	}
	if st.Version != "1.0.0" {
		t.Fatalf("версия: %q", st.Version)
	}
}

// pending виден человеку: очередь остаётся, результат записан как pending
func TestStatusShowsPending(t *testing.T) {
	tr := &fakeTransport{replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
		reply(403, `{"error":{"code":"device_pending","message":"одобрения нет"}}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	st, err := LoadStatus(d.StatusPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Result != "pending" {
		t.Fatalf("результат: %q", st.Result)
	}
	if st.Queue != 1 {
		t.Fatalf("очередь: %d", st.Queue)
	}
	if !strings.Contains(st.Reason, "одобрения нет") {
		t.Fatalf("причина: %q", st.Reason)
	}
}

// отзыв credential виден в статусе: человеку нужно знать, что машина
// перестала отправлять
func TestStatusShowsRevoked(t *testing.T) {
	tr := &fakeTransport{replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
		reply(401, `{"error":{"code":"credential_expired","message":"credential отозван"}}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	st, _ := LoadStatus(d.StatusPath)
	if st.Result != "revoked" {
		t.Fatalf("результат: %q", st.Result)
	}
}

// сети нет: агент не падает, статус сообщает причину
func TestStatusShowsNetworkFailure(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
	}}
	d := testDeps(t, tr)
	// часы переставляются явно перед каждым прогоном: прогон считает время
	// несколько раз, и «идущие вперёд» часы дали бы разные collected_at
	d.Now = fixedClock("2026-12-03T13:00:00Z")
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	tr.AcceptAll = false // сеть исчезла: ответов больше нет
	st, _ := LoadStatus(d.StatusPath)
	if st.Result != "ok" {
		t.Fatal(st.Result)
	}
	if st.LastReport != "2026-12-03T13:00:00Z" {
		t.Fatalf("первый репорт: %q", st.LastReport)
	}
	d.Now = fixedClock("2026-12-03T14:00:00Z")
	if err := RunOnce(d); err == nil {
		t.Fatal("прогон без ответа принят")
	}
	st, _ = LoadStatus(d.StatusPath)
	if st.Result != ResultError {
		t.Fatalf("после сетевой ошибки результат %q", st.Result)
	}
	if st.LastReport != "2026-12-03T13:00:00Z" {
		t.Fatalf("время принятого репорта сдвинулось при неудаче: %q", st.LastReport)
	}
}

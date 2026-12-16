package agent

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZaininDH/krot/internal/api"
)

// Deps с подставным collector'ом и часами: цикл проверяется без Windows.
func testDeps(t *testing.T, tr *fakeTransport) *Deps {
	t.Helper()
	dir := t.TempDir()
	statePath := dir + "/agent.json"
	queuePath := dir + "/queue.json"
	st := &State{}
	return &Deps{
		State: st, StatePath: statePath, QueuePath: queuePath, StatusPath: dir + "/status.json",
		ExePath:   dir + "/krot-agent.exe",
		Transport: tr, Hostname: "DESKTOP-DF6TRRN",
		Collect:      func() ([]byte, error) { return fixture(t, fixMeow), nil },
		Now:          func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) },
		AgentVersion: "1.0.0",
		Config:       &api.ConfigDoc{IntervalSec: 7200, ConfigVersion: 1},
	}
}

// первый прогон: agent.json ещё нет → enroll, uuid и credential появляются,
// файл записывается
func TestRunOnceEnrollsAndSaves(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"pending"}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	st, err := LoadState(d.StatePath)
	if err != nil {
		t.Fatalf("agent.json не записан: %v", err)
	}
	if st.Credential != "krt1_0000dead" || st.Code != "KR-ABCD" {
		t.Fatalf("состояние: %+v", st)
	}
	if tr.calls[0].Path != "/api/v1/enroll" {
		t.Fatalf("первым ушёл %s", tr.calls[0].Path)
	}
	if tr.calls[1].Path != "/api/v1/report" {
		t.Fatalf("вторым ушёл %s", tr.calls[1].Path)
	}
	if tr.calls[1].Cred != "krt1_0000dead" {
		t.Fatalf("репорт без credential: %q", tr.calls[1].Cred)
	}
}

// цикл не меняет agent.json после enroll: идентичность машины остаётся
// (spec §18). Файл должен остаться байт в байт.
func TestRunLoopDoesNotRewriteAgentJSON(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(d.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(d.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("agent.json переписан циклом:\n%q\n%q", before, after)
	}
	// enroll был один: второй прогон не стучится на enroll
	enrolls := 0
	for _, c := range tr.calls {
		if c.Path == "/api/v1/enroll" {
			enrolls++
		}
	}
	if enrolls != 1 {
		t.Fatalf("enroll вызван %d раз, нужен один", enrolls)
	}
	if tr.calls[1].Path != "/api/v1/report" {
		t.Fatalf("вторым ушёл %s", tr.calls[1].Path)
	}
}

// очередь между запусками службы: непринятый снимок остаётся на диске и
// уходит при следующем прогоне (spec §6)
func TestQueueSurvivesBetweenRuns(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
		reply(403, `{"error":{"code":"device_pending","message":"одобрения нет"}}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	q, err := LoadQueue(d.QueuePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 1 {
		t.Fatalf("после pending очередь %d", len(q))
	}
	// второй прогон: тот же снимок + новый, принятым становится батч
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	body := tr.calls[2].Body
	var req struct {
		Reports []json.RawMessage `json:"reports"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Reports) != 2 {
		t.Fatalf("батч %d снимков, ожидалось 2 (старый из очереди + новый)", len(req.Reports))
	}
	q, err = LoadQueue(d.QueuePath)
	if err != nil {
		t.Fatal(err)
	}
	// оба приняты: старый из offline-окна и новый; очередь пуста
	if len(q) != 0 {
		t.Fatalf("принятые не сняты: %d", len(q))
	}
}

// отзыв credential: очередь снимается, больше ничего не отправляется
func TestRunStopsAfterCredentialRevoked(t *testing.T) {
	tr := &fakeTransport{replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
		reply(401, `{"error":{"code":"credential_expired","message":"credential отозван"}}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	if !d.Stopped {
		t.Fatal("после отзыва цикл не остановлен")
	}
	q, err := LoadQueue(d.QueuePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 0 {
		t.Fatalf("очередь не снята: %d", len(q))
	}
	// следующий прогон не отправляет ничего: запросов больше нет
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 2 {
		t.Fatalf("отправка после отзыва: %d вызовов", len(tr.calls))
	}
}

// report-now: один снимок, без enroll, если credential уже есть
func TestReportNowWithoutEnroll(t *testing.T) {
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_0000dead", Code: "KR-ABCD"}
	tr := &fakeTransport{AcceptAll: true}
	d := testDeps(t, tr)
	d.State = st
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 1 {
		t.Fatalf("вызовов %d, нужен один report", len(tr.calls))
	}
	if tr.calls[0].Path != "/api/v1/report" {
		t.Fatalf("путь %s", tr.calls[0].Path)
	}
}

// collector не отработал — агент не падает и не отправляет пустой снимок
func TestRunOnceCollectorFailure(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	d.Collect = func() ([]byte, error) { return nil, fmt.Errorf("powershell не отработал") }
	if err := RunOnce(d); err == nil {
		t.Fatal("пустой прогон принят")
	}
	if len(tr.calls) != 2 {
		t.Fatalf("репорт ушёл при битом collector'е: %d", len(tr.calls))
	}
}

// цикл: первый репорт сразу, затем по interval; stop-канал останавливает
func TestRunLoopReportsAtStartAndStops(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
	}}
	d := testDeps(t, tr)
	// fake clock: тик приходит сразу; stop закрыт заранее — цикл должен
	// сделать репорт при старте и выйти, не дождавшись интервала
	d.Tick = func(dur time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
	stop := make(chan struct{})
	close(stop)
	RunLoop(d, stop)
	if len(tr.calls) < 2 {
		t.Fatalf("репортов послано: %d, нужен репорт при старте", len(tr.calls))
	}
}

// обновление установлено: цикл заканчивается, и служба поднимется новым
// бинарником (spec §18: цикл не продолжает работу со старым)
func TestRunLoopStopsAfterUpdate(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
	}}
	d := testDeps(t, tr)
	if err := os.WriteFile(d.ExePath, []byte("старая версия"), 0755); err != nil {
		t.Fatal(err)
	}
	d.Fetch = f
	d.RunUpdate = true
	// stop закрыт заранее: цикл должен выйти по обновлению, не дожидаясь
	// репорта
	RunLoop(d, closed())
	if !d.Restart {
		t.Fatal("перезапуск не запрошен")
	}
	raw, err := os.ReadFile(d.ExePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != newExe {
		t.Fatalf("бинарник не обновлён: %q", raw)
	}
	if len(tr.calls) != 0 {
		t.Fatalf("репорт ушёл после установки обновления: %d", len(tr.calls))
	}
}

func closed() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// интервал из конфигурации: без конфигурации агент использует дефолт (spec §4)
func TestIntervalFromConfig(t *testing.T) {
	if got := Interval(&api.ConfigDoc{IntervalSec: 7200}); got != 7200*time.Second {
		t.Fatalf("interval %v", got)
	}
	if got := Interval(&api.ConfigDoc{IntervalSec: 0}); got != DefaultInterval {
		t.Fatalf("пустая конфигурация: %v", got)
	}
	if got := Interval(nil); got != DefaultInterval {
		t.Fatalf("без конфигурации: %v", got)
	}
}

// состояние одобрения приходит в ответе на репорт: лоток показывает active,
// enroll отвечал pending. agent.json при этом не трогается (spec §18)
func TestRunOnceStateFromReport(t *testing.T) {
	tr := &fakeTransport{replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"pending"}`),
		reply(200, `{"accepted":[{"accepted":{"sha256":"deadbeef","status":"ok"}}],"state":"active"}`),
	}}
	d := testDeps(t, tr)
	if err := RunOnce(d); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	st, err := LoadStatus(d.StatusPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "active" {
		t.Fatalf("лоток показывает %q, нужно active", st.State)
	}
	sv, err := LoadState(d.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if sv.State != "pending" {
		t.Fatalf("agent.json изменён циклом: %+v", sv)
	}
}

// неудавшееся обновление не должно оставлять флаг выхода лотка: unbind
// ставит флаг до замены бинарника, и если замена не случилась, флаг обязан
// быть снят — иначе каждый новый лоток на нём выходит (инцидент KR-NFXV
// 2026-12-16: лоток умирал при каждом автоподъёме, пока служба не
// перезапускали)
func TestUpdateFailureClearsTrayExitFlag(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	tr := &fakeTransport{AcceptAll: true}
	d := testDeps(t, tr)
	d.State = &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_0000dead", Code: "KR-ABCD"}
	d.RunUpdate = true
	d.Fetch = f
	// ExePath в несуществующем каталоге: writeExe падает уже после просьбы
	// лотка выйти
	d.ExePath = filepath.Join(t.TempDir(), "no-such-dir", "krot-agent.exe")
	d.UpdateDir = filepath.Dir(d.StatePath)
	d.UnbindExe = func(path string) { _ = RequestTrayExit(d.UpdateDir) }
	if err := RunOnce(d); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if _, err := os.Stat(TrayExitPath(d.UpdateDir)); !os.IsNotExist(err) {
		t.Fatal("обновление не удалось, а флаг выхода лотка остался: лоток не переживёт автоподъём")
	}
}

// источники канала: сервер из конфигурации первым, GitHub запасным;
// KROT_SOURCES переопределяет всё (план релизов 2026-12-16)
func TestAgentSourcesServerFirst(t *testing.T) {
	if os.Getenv("KROT_SOURCES") != "" {
		t.Skip("KROT_SOURCES задан в окружении")
	}
	d := testDeps(t, nil)
	d.Config = &api.ConfigDoc{Endpoints: []string{"https://krot.test/", "https://old.test"}}
	got := agentSources(d)
	want := []string{"https://krot.test", "https://old.test",
		"https://raw.githubusercontent.com/ZaininDH/krot/main"}
	if len(got) != len(want) {
		t.Fatalf("источники %v, нужно %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("источник %d: %q, нужно %q", i, got[i], want[i])
		}
	}
	// без конфигурации — только GitHub
	d.Config = nil
	got = agentSources(d)
	if len(got) != 1 || got[0] != want[2] {
		t.Fatalf("без конфигурации: %v", got)
	}
	// KROT_SOURCES переопределяет
	t.Setenv("KROT_SOURCES", "https://mirror.test")
	if got := agentSources(d); len(got) != 1 || got[0] != "https://mirror.test" {
		t.Fatalf("KROT_SOURCES: %v", got)
	}
}

// конфигурация из ответа на репорт применяется без перезапуска: интервал и
// версия становятся новыми со следующего прогона, конфигурация пишется на диск
// (план переезда 2026-12-16)
func TestRunOnceAppliesConfigFromResponse(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
		reply(200, `{"accepted":[{"accepted":{"sha256":"deadbeef","status":"ok"}}],"state":"active",`+
			`"config":{"fleet_id":"krot-office","config_version":2,"interval_sec":300,"offline_after_sec":600,`+
			`"modules":["base"],"endpoints":["https://krot.test"],"panel":"https://krot.test","channel":"stable"}}`),
	}}
	d := testDeps(t, tr)
	d.ConfigPath = filepath.Join(filepath.Dir(d.StatePath), "config.json")
	if err := RunOnce(d); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if d.Config == nil || d.Config.ConfigVersion != 2 || d.Config.IntervalSec != 300 {
		t.Fatalf("config not applied: %+v", d.Config)
	}
	saved, err := LoadConfig(d.ConfigPath)
	if err != nil {
		t.Fatalf("config not written: %v", err)
	}
	if saved.IntervalSec != 300 || saved.ConfigVersion != 2 {
		t.Fatalf("config on disk: %+v", saved)
	}
}

// конфигурация ниже локальной отвергается: откат конфигурации запрещён,
// прежняя остаётся в силе (то же правило, что для конфигурации из репозитория)
func TestRunOnceIgnoresLowerConfigVersion(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
		reply(200, `{"accepted":[],"state":"active",`+
			`"config":{"fleet_id":"krot-office","config_version":1,"interval_sec":300,"offline_after_sec":600,`+
			`"modules":["base"],"endpoints":["https://krot.test"],"panel":"https://krot.test","channel":"stable"}}`),
	}}
	d := testDeps(t, tr)
	d.Config = &api.ConfigDoc{ConfigVersion: 2, IntervalSec: 7200}
	d.ConfigPath = filepath.Join(filepath.Dir(d.StatePath), "config.json")
	if err := RunOnce(d); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if d.Config.ConfigVersion != 2 || d.Config.IntervalSec != 7200 {
		t.Fatalf("config rolled back: %+v", d.Config)
	}
	if _, err := LoadConfig(d.ConfigPath); err == nil {
		t.Fatal("rejected config written to disk")
	}
}

// невалидная конфигурация (http-адрес) отвергается: прежняя конфигурация
// остаётся в силе, причина уходит в журнал
func TestRunOnceIgnoresInvalidConfigFromResponse(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
		reply(200, `{"accepted":[],"state":"active",`+
			`"config":{"fleet_id":"krot-office","config_version":5,"interval_sec":300,"offline_after_sec":600,`+
			`"modules":["base"],"endpoints":["http://krot.test"],"panel":"https://krot.test","channel":"stable"}}`),
	}}
	d := testDeps(t, tr)
	d.ConfigPath = filepath.Join(filepath.Dir(d.StatePath), "config.json")
	if err := RunOnce(d); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if d.Config.ConfigVersion != 1 || d.Config.IntervalSec != 7200 {
		t.Fatalf("invalid config applied: %+v", d.Config)
	}
}

// запрос лотка «обновить агент» поднимает прогон раньше интервала: интервал
// репорта 2 ч, и флаг не должен ждать его конца
func TestRunLoopActsOnTrayRequest(t *testing.T) {
	tr := &fakeTransport{AcceptAll: true, replies: []*Response{
		reply(200, `{"device_code":"KR-ABCD","credential":"krt1_0000dead","state":"approved"}`),
	}}
	d := testDeps(t, tr)
	d.UpdateDir = filepath.Dir(d.StatePath)
	if err := RequestUpdate(d.UpdateDir); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	ticks := 0
	d.Tick = func(dur time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		ticks++
		if ticks == 2 {
			close(stop) // после того, как флаг съеден, цикл должен выйти
		}
		return ch
	}
	d.Poll = func() time.Duration { return time.Second }
	RunLoop(d, stop)
	if len(tr.calls) < 2 {
		t.Fatalf("репортов: %d, нужен прогон по запросу лотка", len(tr.calls))
	}
	if TakeUpdate(d.UpdateDir) {
		t.Fatal("флаг запроса не снят циклом")
	}
}

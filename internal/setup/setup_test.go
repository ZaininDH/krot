package setup

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func shaHex(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

const exeBytes = "fake-agent-binary-for-setup-tests"

type fakeHTTP struct {
	files map[string][]byte
}

func (f *fakeHTTP) Get(url string) ([]byte, error) {
	if b, ok := f.files[url]; ok {
		return b, nil
	}
	return nil, fmt.Errorf("404: %s", url)
}

func (f *fakeHTTP) FetchAsset(url string) ([]byte, error) { return f.Get(url) }

type fakeMachine struct {
	admin        bool
	installed    bool
	svcInstalled bool
	svcRunning   bool
	exePath      string
	calls        []string
	status       *AgentStatus
	startErr     error
	installErr   error
}

func (m *fakeMachine) IsAdmin() bool          { return m.admin }
func (m *fakeMachine) AgentInstalled() bool   { return m.installed }
func (m *fakeMachine) ServiceInstalled() bool { return m.svcInstalled }
func (m *fakeMachine) ServiceRunning() bool   { return m.svcRunning }

func (m *fakeMachine) StartAgent() error {
	m.calls = append(m.calls, "start")
	m.svcRunning = true
	return m.startErr
}

func (m *fakeMachine) StopAgent() error {
	m.calls = append(m.calls, "stop")
	m.svcRunning = false
	return nil
}

func (m *fakeMachine) RunAgentInstall() error {
	m.calls = append(m.calls, "install")
	m.installed = true
	m.svcInstalled = true
	m.svcRunning = true
	return m.installErr
}

func (m *fakeMachine) RunAgentUninstall() error {
	m.calls = append(m.calls, "uninstall")
	return nil
}

func (m *fakeMachine) ReadStatus() (*AgentStatus, error) { return m.status, nil }
func (m *fakeMachine) AgentExePath() string              { return m.exePath }

func (m *fakeMachine) HardenExeDir() error {
	m.calls = append(m.calls, "harden")
	return nil
}

func channelFor(url, version string) []byte {
	return []byte(`{"channel":"stable","version":"` + version + `","assets":[` +
		`{"name":"krot-agent.exe","url":"` + url + `","sha256":"` + shaHex([]byte(exeBytes)) + `","os":"windows","arch":"amd64"}]}`)
}

func testTool(t *testing.T, m Machine) *Tool {
	t.Helper()
	f := &fakeHTTP{files: map[string][]byte{
		"https://krot.test/releases/stable.json": channelFor("https://dl.test/krot-agent.exe", "9.9.9"),
		"https://dl.test/krot-agent.exe":         []byte(exeBytes),
		"https://krot.test/api/v1/healthz":       []byte(`{"status":"ok","fleet":"krot-office"}`),
	}}
	return &Tool{Base: "https://krot.test", HTTP: f, M: m, GOOS: "windows", GOARCH: "amd64"}
}

func TestInstallDownloadsWritesAndRuns(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMachine{admin: true, exePath: filepath.Join(dir, "krot-agent.exe")}
	tool := testTool(t, m)
	if err := tool.Install(); err != nil {
		t.Fatalf("Install: %v", err)
	}
	raw, err := os.ReadFile(m.exePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != exeBytes {
		t.Fatalf("бинарник на диске: %q", raw)
	}
	if len(m.calls) != 2 || m.calls[0] != "harden" || m.calls[1] != "install" {
		t.Fatalf("вызовы: %v", m.calls)
	}
}

func TestInstallRequiresAdmin(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMachine{exePath: filepath.Join(dir, "krot-agent.exe")}
	tool := testTool(t, m)
	if err := tool.Install(); err != ErrNoAdmin {
		t.Fatalf("без прав: %v", err)
	}
	if len(m.calls) != 0 {
		t.Fatalf("без прав что-то вызвано: %v", m.calls)
	}
}

func TestDownloadLatestChecksSHA(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMachine{admin: true, exePath: filepath.Join(dir, "krot-agent.exe")}
	tool := testTool(t, m)
	// подделанный sha256 в канале
	tool.HTTP.(*fakeHTTP).files["https://krot.test/releases/stable.json"] =
		[]byte(`{"channel":"stable","version":"9.9.9","assets":[{"name":"krot-agent.exe","url":"https://dl.test/krot-agent.exe","sha256":"0000000000000000000000000000000000000000000000000000000000000000","os":"windows","arch":"amd64"}]}`)
	_, _, err := tool.DownloadLatest()
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("подделанный sha256 принят: %v", err)
	}
}

func TestLatestSelectsPlatformAsset(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMachine{admin: true, exePath: filepath.Join(dir, "x.exe")}
	tool := testTool(t, m)
	tool.HTTP.(*fakeHTTP).files["https://krot.test/releases/stable.json"] = []byte(
		`{"channel":"stable","version":"9.9.9","assets":[` +
			`{"name":"a","url":"https://dl.test/linux","sha256":"x","os":"linux","arch":"amd64"},` +
			`{"name":"w","url":"https://dl.test/win","sha256":"y","os":"windows","arch":"amd64"}]}`)
	_, asset, err := tool.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if asset.URL != "https://dl.test/win" {
		t.Fatalf("выбран ассет: %s", asset.URL)
	}
}

func TestUpdateStopsServiceBeforeReplace(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "krot-agent.exe")
	if err := os.WriteFile(exe, []byte("старая-версия"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &fakeMachine{admin: true, installed: true, svcInstalled: true, svcRunning: true, exePath: exe}
	tool := testTool(t, m)
	if err := tool.Update(); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(m.calls) != 3 || m.calls[0] != "stop" || m.calls[1] != "harden" || m.calls[2] != "start" {
		t.Fatalf("порядок вызовов: %v", m.calls)
	}
	raw, _ := os.ReadFile(exe)
	if string(raw) != exeBytes {
		t.Fatalf("бинарник не заменён: %q", raw)
	}
	old, err := os.ReadFile(exe + ".old")
	if err != nil || string(old) != "старая-версия" {
		t.Fatalf("старая версия не сохранена в .old: %v %q", err, old)
	}
}

func TestUpdateFallsBackToInstall(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMachine{admin: true, exePath: filepath.Join(dir, "krot-agent.exe")} // ничего не установлено
	tool := testTool(t, m)
	if err := tool.Update(); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(m.calls) != 2 || m.calls[0] != "harden" || m.calls[1] != "install" {
		t.Fatalf("без установки должен быть install: %v", m.calls)
	}
}

func TestUpdateWriteFailureRestartsService(t *testing.T) {
	dir := t.TempDir()
	// ExePath в несуществующем каталоге: замена не выйдет
	m := &fakeMachine{admin: true, installed: true, svcInstalled: true, svcRunning: true,
		exePath: filepath.Join(dir, "no-such-dir", "krot-agent.exe")}
	tool := testTool(t, m)
	if err := tool.Update(); err == nil {
		t.Fatal("отказ записи принят")
	}
	if len(m.calls) != 2 || m.calls[0] != "stop" || m.calls[1] != "start" {
		t.Fatalf("служба должна быть возвращена в работу: %v", m.calls)
	}
}

func TestRestartAndUninstall(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMachine{admin: true, svcInstalled: true, svcRunning: true, exePath: filepath.Join(dir, "x.exe")}
	tool := testTool(t, m)
	if err := tool.Restart(); err != nil {
		t.Fatal(err)
	}
	if len(m.calls) != 2 || m.calls[0] != "stop" || m.calls[1] != "start" {
		t.Fatalf("перезапуск: %v", m.calls)
	}
	if err := tool.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if len(m.calls) != 3 || m.calls[2] != "uninstall" {
		t.Fatalf("удаление: %v", m.calls)
	}
	m.svcInstalled = false
	if err := tool.Restart(); err == nil {
		t.Fatal("перезапуск без службы принят")
	}
}

func TestSnapshot(t *testing.T) {
	dir := t.TempDir()
	m := &fakeMachine{installed: true, svcInstalled: true, svcRunning: true,
		exePath: filepath.Join(dir, "x.exe"),
		status:  &AgentStatus{Code: "KR-ABCD", State: "active", Version: "9.9.8", LastReport: "2026-12-16T11:00:00Z"}}
	tool := testTool(t, m)
	s := tool.Snapshot()
	if !s.ServerOK || s.ServerFleet != "krot-office" {
		t.Fatalf("сервер: %+v", s)
	}
	if s.LatestVersion != "9.9.9" {
		t.Fatalf("последняя версия: %q", s.LatestVersion)
	}
	if !s.Installed || !s.ServiceInstalled || !s.ServiceRunning {
		t.Fatalf("машина: %+v", s)
	}
	if s.Status == nil || s.Status.Code != "KR-ABCD" || s.Status.State != "active" {
		t.Fatalf("статус: %+v", s.Status)
	}
}

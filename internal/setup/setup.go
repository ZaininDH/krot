// Package setup — логика инсталлятора агента (план 2026-12-16): проверка
// сервера, получение свежего агента из канала, установка/обновление/перезапуск/
// удаление. Платформенные вызовы — через интерфейс Machine: логика тестируется
// на Linux с подставками, реализация для Windows — в machine_windows.go.
//
// Доверие каналу: TLS до сервера + sha256 ассета (модель как у конфигурации с
// сервера). Подпись цепочки релизов — задача агента, инсталлятор её не дублирует.
package setup

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// AgentStatus — C:\ProgramData\krot\status.json: агент пишет его каждый прогон.
type AgentStatus struct {
	Code       string `json:"code"`
	State      string `json:"state"`
	Version    string `json:"version"`
	LastReport string `json:"last_report"`
	Result     string `json:"result"`
	Reason     string `json:"reason"`
	Queue      int    `json:"queue"`
}

// Channel — канал обновлений агента; формат совпадает с internal/agent.Release.
type Channel struct {
	Channel string  `json:"channel"`
	Version string  `json:"version"`
	Assets  []Asset `json:"assets"`
}

// Asset — один файл канала.
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	OS     string `json:"os"`
	Arch   string `json:"arch"`
}

// HTTPClient — чтение с сервера. FetchAsset: тело бинарника (~12 MiB),
// у Get лимит мал,asset качается отдельно.
type HTTPClient interface {
	Get(url string) ([]byte, error)
	FetchAsset(url string) ([]byte, error)
}

// Machine — платформенные вызовы: служба, процессы, файлы.
type Machine interface {
	IsAdmin() bool
	AgentInstalled() bool
	ServiceInstalled() bool
	ServiceRunning() bool
	StartAgent() error
	StopAgent() error
	RunAgentInstall() error
	RunAgentUninstall() error
	ReadStatus() (*AgentStatus, error)
	AgentExePath() string
	// HardenExeDir — явный DACL каталога агента: без него Windows
	// отказывается стартовать службу (бинарник в каталоге с записью у
	// пользователей) — инцидент KR-NFXV 2026-12-23.
	HardenExeDir() error
}

// Tool — оркестрация инсталлятора.
type Tool struct {
	Base   string // адрес сервера, например https://krot.zaininlab.ru
	HTTP   HTTPClient
	M      Machine
	GOOS   string // ассет своей платформы; пусто — runtime
	GOARCH string
	Log    func(string)
}

func (t *Tool) goos() string {
	if t.GOOS != "" {
		return t.GOOS
	}
	return runtime.GOOS
}

func (t *Tool) goarch() string {
	if t.GOARCH != "" {
		return t.GOARCH
	}
	return runtime.GOARCH
}

func (t *Tool) log(msg string) {
	if t.Log != nil {
		t.Log(msg)
	}
}

// ErrNoAdmin — установка и обновление пишут в Program Files и службы.
var ErrNoAdmin = fmt.Errorf("нужны права администратора: перезапустите инсталлятор от администратора")

// Latest — последний агент из серверного канала для своей платформы.
func (t *Tool) Latest() (*Channel, *Asset, error) {
	url := strings.TrimSuffix(t.Base, "/") + "/releases/stable.json"
	body, err := t.HTTP.Get(url)
	if err != nil {
		return nil, nil, fmt.Errorf("канал: %v", err)
	}
	var ch Channel
	if err := json.Unmarshal(body, &ch); err != nil {
		return nil, nil, fmt.Errorf("канал: %v", err)
	}
	if ch.Version == "" {
		return nil, nil, fmt.Errorf("канал: версия пустая")
	}
	for i := range ch.Assets {
		a := &ch.Assets[i]
		if a.OS != t.goos() || a.Arch != t.goarch() {
			continue
		}
		if !strings.HasPrefix(a.URL, "https://") && !strings.HasPrefix(a.URL, "http://") {
			return nil, nil, fmt.Errorf("ассет %s: неверный URL", a.Name)
		}
		if a.SHA256 == "" {
			return nil, nil, fmt.Errorf("ассет %s: sha256 не задан", a.Name)
		}
		return &ch, a, nil
	}
	return nil, nil, fmt.Errorf("в канале нет ассета %s/%s", t.goos(), t.goarch())
}

// DownloadLatest — канал и бинарник; sha256 сверяется до записи на диск.
func (t *Tool) DownloadLatest() (string, []byte, error) {
	ch, asset, err := t.Latest()
	if err != nil {
		return "", nil, err
	}
	raw, err := t.HTTP.FetchAsset(asset.URL)
	if err != nil {
		return "", nil, fmt.Errorf("ассет %s: %v", asset.Name, err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	if !strings.EqualFold(sum, asset.SHA256) {
		return "", nil, fmt.Errorf("ассет %s: sha256 %s, канал обещал %s", asset.Name, sum, asset.SHA256)
	}
	if len(raw) == 0 {
		return "", nil, fmt.Errorf("ассет %s пустой", asset.Name)
	}
	return ch.Version, raw, nil
}

// Snapshot — все данные для окна инсталлятора одним вызовом.
type Snapshot struct {
	ServerOK         bool
	ServerFleet      string
	LatestVersion    string
	Installed        bool
	ServiceInstalled bool
	ServiceRunning   bool
	Status           *AgentStatus
}

func (t *Tool) Snapshot() Snapshot {
	s := Snapshot{}
	s.Installed = t.M.AgentInstalled()
	s.ServiceInstalled = t.M.ServiceInstalled()
	s.ServiceRunning = t.M.ServiceRunning()
	if st, err := t.M.ReadStatus(); err == nil {
		s.Status = st
	}
	if body, err := t.HTTP.Get(strings.TrimSuffix(t.Base, "/") + "/api/v1/healthz"); err == nil {
		var h struct {
			Status string `json:"status"`
			Fleet  string `json:"fleet"`
		}
		if json.Unmarshal(body, &h) == nil && h.Status == "ok" {
			s.ServerOK = true
			s.ServerFleet = h.Fleet
		}
	}
	if ch, _, err := t.Latest(); err == nil {
		s.LatestVersion = ch.Version
	}
	return s
}

// Install — полная установка: свежий бинарник, служба, автозапуск лотка,
// регистрация на сервере (всё делает krot-agent.exe install).
func (t *Tool) Install() error {
	if !t.M.IsAdmin() {
		return ErrNoAdmin
	}
	version, raw, err := t.DownloadLatest()
	if err != nil {
		return err
	}
	t.log("скачан агент " + version + ", записываю бинарник")
	if err := writeExe(t.M.AgentExePath(), raw); err != nil {
		return err
	}
	if err := t.M.HardenExeDir(); err != nil {
		t.log("DAC каталога агента: " + err.Error())
	}
	t.log("бинарник записан, запускаю установщик агента")
	if err := t.M.RunAgentInstall(); err != nil {
		return err
	}
	t.log("установка агента завершена")
	return nil
}

// Update — обновление существующей установки: остановить службу, заменить
// бинарник, запустить. Службы или бинарника нет — полная установка.
// Внешний обновлятор не зависит от живости агента: именно для «сломалось».
func (t *Tool) Update() error {
	if !t.M.IsAdmin() {
		return ErrNoAdmin
	}
	if !t.M.AgentInstalled() || !t.M.ServiceInstalled() {
		return t.Install()
	}
	version, raw, err := t.DownloadLatest()
	if err != nil {
		return err
	}
	t.log("останавливаю службу")
	if err := t.M.StopAgent(); err != nil {
		t.log("остановка службы: " + err.Error())
	}
	if err := writeExe(t.M.AgentExePath(), raw); err != nil {
		_ = t.M.StartAgent() // бинарник не заменён: вернуть службу в работу
		return err
	}
	if err := t.M.HardenExeDir(); err != nil {
		t.log("DAC каталога агента: " + err.Error())
	}
	t.log("агент " + version + " установлен, запускаю службу")
	if err := t.M.StartAgent(); err != nil {
		return err
	}
	t.log("служба запущена")
	return nil
}

// Restart — перезапуск службы.
func (t *Tool) Restart() error {
	if !t.M.ServiceInstalled() {
		return fmt.Errorf("служба не установлена")
	}
	if t.M.ServiceRunning() {
		if err := t.M.StopAgent(); err != nil {
			return err
		}
	}
	return t.M.StartAgent()
}

// Uninstall — снять службу и автозапуск; данные (agent.json, очередь) остаются.
func (t *Tool) Uninstall() error {
	if !t.M.IsAdmin() {
		return ErrNoAdmin
	}
	return t.M.RunAgentUninstall()
}

// writeExe — замена занятого бинарника: новый пишется в .new, старый уходит
// в .old, новый занимает место (схема агентского самообновления).
func writeExe(path string, raw []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, raw, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		if _, err := os.Stat(path + ".old"); err == nil {
			if err := os.Remove(path + ".old"); err != nil {
				os.Remove(tmp)
				return err
			}
		}
		if err := os.Rename(path, path+".old"); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

package agent

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/ZaininDH/krot/internal/api"
	"github.com/ZaininDH/krot/internal/keys"
)

// releaseKeyring: root авторизует release — цепочка, которой агент проверяет
// канал релизов (spec §4).
func releaseKeyring(t *testing.T) (release *keys.KeyPair, rootJSON []byte) {
	t.Helper()
	root, err := keys.Gen("root")
	if err != nil {
		t.Fatal(err)
	}
	release, err = keys.Gen("release")
	if err != nil {
		t.Fatal(err)
	}
	ring := keys.NewKeyring()
	ring.Keys[keys.RoleRoot] = root.Public
	if err := ring.Authorize("release", release.Public, 1,
		keys.Sign(root.Priv, keys.CanonicalAuth("release", release.Public, 1)), root.Priv); err != nil {
		t.Fatal(err)
	}
	return release, ring.Marshal()
}

// releaseBody: канонические байты канала. Подпись ставится на них.
func releaseBody(t *testing.T, channel, version, exeURL, sha string) []byte {
	t.Helper()
	raw, err := json.Marshal(Release{Channel: channel, Version: version, Assets: []Asset{
		{Name: "krot-agent.exe", URL: exeURL, SHA256: sha, OS: goosTest, Arch: goarchTest},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// files: раскладка репозитория для fakeFetcher; exe — тело с известным sha256
func releaseFiles(t *testing.T, rel *keys.KeyPair, rootJSON, body []byte, exe []byte) *fakeFetcher {
	t.Helper()
	return &fakeFetcher{files: map[string][]byte{
		sourceBase + "/root.json":              rootJSON,
		sourceBase + "/releases/stable.json":   body,
		sourceBase + "/releases/stable.sig":    []byte(keys.Sign(rel.Priv, body)),
		sourceBase + "/releases/beta.json":     body,
		sourceBase + "/releases/beta.sig":      []byte(keys.Sign(rel.Priv, body)),
		"https://download.test/krot-agent.exe": exe,
	}}
}

const newExe = "новый бинарник агента"

// платформа тестового канала: агент на Windows машине читает windows/amd64,
// тесты идут под Linux, поэтому платформа задаётся константами
const (
	goosTest   = "linux"
	goarchTest = "amd64"
)

func installedExe(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// новый релиз: цепочка проходит, sha256 совпал → бинарник заменяется
func TestUpdateInstallsNewerVersion(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("старая версия"), 0755); err != nil {
		t.Fatal(err)
	}
	st := &State{UUID: "11111111-1111-1111-1111-111111111111", Credential: "krt1_dead_beef", Code: "KR-ABCD"}
	if err := SaveState(dir+"/agent.json", st); err != nil {
		t.Fatal(err)
	}
	if err := SaveQueue(dir+"/queue.json", []QueueItem{{CollectedAt: "2026-12-03T10:00:00Z", SHA256: "a", Body: []byte(`{}`)}}); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.0.0", dir+"/krot-agent.exe", nil)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !installed {
		t.Fatal("обновление не установлено")
	}
	if installedExe(t, dir+"/krot-agent.exe") != newExe {
		t.Fatalf("бинарник не заменён: %q", installedExe(t, dir+"/krot-agent.exe"))
	}
	// идентичность и очередь не трогаются (spec §18)
	got, err := LoadState(dir + "/agent.json")
	if err != nil || got.Code != "KR-ABCD" {
		t.Fatalf("agent.json потерян: %v", err)
	}
	q, err := LoadQueue(dir + "/queue.json")
	if err != nil || len(q) != 1 {
		t.Fatalf("очередь потеряна: %v", err)
	}
}

// версия ниже локальной — установки нет: откат агента не происходит сам
func TestUpdateRefusesLowerVersion(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.0.9", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.2.0", dir+"/krot-agent.exe", nil)
	if installed {
		t.Fatal("понижение версии установлено")
	}
	if err == nil {
		t.Fatal("понижение версии не сообщено")
	}
	if installedExe(t, dir+"/krot-agent.exe") != "локальная версия" {
		t.Fatal("бинарник изменён при отказе")
	}
}

// та же версия — обновления нет
func TestUpdateRefusesSameVersion(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.2.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.2.0", dir+"/krot-agent.exe", nil)
	if installed {
		t.Fatal("та же версия установлена")
	}
	if err != nil {
		t.Fatal(err)
	}
}

// подпись чужого ключа: цепочка не проходит, установка не делается
func TestUpdateRefusesForeignSignature(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	other, err := keys.Gen("release")
	if err != nil {
		t.Fatal(err)
	}
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	f.files[sourceBase+"/releases/stable.sig"] = []byte(keys.Sign(other.Priv, body))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.0.0", dir+"/krot-agent.exe", nil)
	if installed {
		t.Fatal("подпись чужого ключа установлена")
	}
	if err == nil {
		t.Fatal("чужая подпись не сообщена")
	}
	if installedExe(t, dir+"/krot-agent.exe") != "локальная версия" {
		t.Fatal("бинарник изменён при чужой подписи")
	}
}

// sha256 не совпал: файл не устанавливается (spec §18: тело, которое не
// проходит контрольную сумму, не становится бинарником)
func TestUpdateRefusesSHA256Mismatch(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte("другое тело"))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.0.0", dir+"/krot-agent.exe", nil)
	if installed {
		t.Fatal("sha256 не проверен")
	}
	if err == nil {
		t.Fatal("несовпадение sha256 не сообщено")
	}
	if installedExe(t, dir+"/krot-agent.exe") != "локальная версия" {
		t.Fatal("бинарник заменён при несовпадении sha256")
	}
}

// канал beta: MeowPC читает beta.json, остальные — stable (spec §4)
func TestUpdateChannelSelectsFile(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	beta := releaseBody(t, "beta", "2.0.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	f.files[sourceBase+"/releases/beta.json"] = beta
	f.files[sourceBase+"/releases/beta.sig"] = []byte(keys.Sign(rel.Priv, beta))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	rel2, err := CheckRelease(f, []string{sourceBase}, "beta", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if rel2.Version != "2.0.0" {
		t.Fatalf("beta-канал дал версию %s", rel2.Version)
	}
	rel3, err := CheckRelease(f, []string{sourceBase}, "stable", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if rel3.Version != "1.1.0" {
		t.Fatalf("stable-канал дал версию %s", rel3.Version)
	}
}

// ассет по http: скачивание по незащищённому каналу не делается
func TestUpdateRefusesHTTPAsset(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.1.0", "http://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.0.0", dir+"/krot-agent.exe", nil)
	if installed {
		t.Fatal("ассет по http установлен")
	}
	if err == nil {
		t.Fatal("http-ассет не сообщён")
	}
}

// ассета для платформы нет: установка не делается
func TestUpdateRefusesMissingPlatformAsset(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body, err := json.Marshal(Release{Channel: "stable", Version: "1.1.0", Assets: []Asset{
		{Name: "krot-agent.exe", URL: "https://download.test/krot-agent.exe",
			SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))), OS: "plan9", Arch: "arm64"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.0.0", dir+"/krot-agent.exe", nil)
	if installed {
		t.Fatal("ассет чужой платформы установлен")
	}
	if err == nil {
		t.Fatal("отсутствие ассета не сообщено")
	}
}

// репозиторий недоступен: обновление не делается, агент работает по-прежнему
func TestUpdateWithUnreachableRepo(t *testing.T) {
	f := &fakeFetcher{err: fmt.Errorf("network down")}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/krot-agent.exe", []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(f, []string{sourceBase}, "stable", "1.0.0", dir+"/krot-agent.exe", nil)
	if installed {
		t.Fatal("обновление без сети")
	}
	if err == nil {
		t.Fatal("сеть не сообщена")
	}
	if installedExe(t, dir+"/krot-agent.exe") != "локальная версия" {
		t.Fatal("бинарник тронут без сети")
	}
}

// канал задаётся конфигурацией: агент не выбирает канал сам
func TestChannelFromConfig(t *testing.T) {
	if got := Channel(nil); got != "stable" {
		t.Fatalf("без конфигурации: %s", got)
	}
	cfg := &api.ConfigDoc{Channel: "beta"}
	if got := Channel(cfg); got != "beta" {
		t.Fatalf("канал: %s", got)
	}
}

// UpdateOnce в цикле: installed → просим перезапуск службы
func TestUpdateSetsRestart(t *testing.T) {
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
	if err := RunOnce(d); err != nil {
		t.Fatal(err)
	}
	if !d.Restart {
		t.Fatal("после установки обновления перезапуск не запрошен")
	}
	if installedExe(t, d.ExePath) != newExe {
		t.Fatal("бинарник не обновлён в цикле")
	}
}

// getOnly: транспорт без FetchAsset — тело ассета читается Get и обрезается
// лимитом, sha256 не проходит, установка не делается
type getOnly struct{ f *fakeFetcher }

func (g getOnly) Get(url string) ([]byte, error) { return g.f.Get(url) }

// bigAsset: тело ассета больше лимита Get (1 MiB); FetchAsset отдаёт целиком
type bigAsset struct {
	f    *fakeFetcher
	body []byte
}

func (b bigAsset) Get(url string) ([]byte, error) { return b.f.Get(url) }

func (b bigAsset) FetchAsset(url string) ([]byte, error) { return b.body, nil }

func TestUpdateReadsLargeAssetWhole(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	big := append([]byte("MZ"), make([]byte, 1<<20+1024)...)
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256(big)))
	f := releaseFiles(t, rel, rootJSON, body, big)
	dir := t.TempDir()
	exe := dir + "/krot-agent.exe"
	if err := os.WriteFile(exe, []byte("локальная версия"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := Update(getOnly{f}, []string{sourceBase}, "stable", "1.0.0", exe, nil)
	if installed {
		t.Fatal("обрезанное тело установлено")
	}
	if err == nil {
		t.Fatal("обрезанное тело принято без ошибки")
	}
	if installedExe(t, exe) != "локальная версия" {
		t.Fatal("бинарник тронут при обрезанном теле")
	}
	installed, err = Update(bigAsset{f, big}, []string{sourceBase}, "stable", "1.0.0", exe, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !installed {
		t.Fatal("полное тело не установилось")
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(big) {
		t.Fatalf("установлено %d байт, нужно %d", len(got), len(big))
	}
}

// бинарник освобождается до замены: лоток прежней версии держит образ, и
// rename занятого файла даёт отказ. Хук обязан видеть старый файл.
func TestUpdateUnbindsBeforeWrite(t *testing.T) {
	rel, rootJSON := releaseKeyring(t)
	body := releaseBody(t, "stable", "1.1.0", "https://download.test/krot-agent.exe",
		fmt.Sprintf("%x", sha256.Sum256([]byte(newExe))))
	f := releaseFiles(t, rel, rootJSON, body, []byte(newExe))
	dir := t.TempDir()
	exe := dir + "/krot-agent.exe"
	if err := os.WriteFile(exe, []byte("старая версия"), 0755); err != nil {
		t.Fatal(err)
	}
	calls := 0
	installed, err := Update(f, []string{sourceBase}, "stable", "1.0.0", exe,
		func(path string) {
			calls++
			if path != exe {
				t.Errorf("хук получил %q, нужен %q", path, exe)
			}
			if got, _ := os.ReadFile(path); string(got) != "старая версия" {
				t.Errorf("unbind вызван после замены бинарника: %q", got)
			}
		})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !installed {
		t.Fatal("обновление не установлено")
	}
	if calls != 1 {
		t.Fatalf("unbind вызван %d раз", calls)
	}
	if installedExe(t, exe) != newExe {
		t.Fatalf("бинарник не заменён: %q", installedExe(t, exe))
	}
}

// прошлая версия снимается перед rename: os.Rename не перетирает .old, и
// второй самообновление встает
func TestWriteExeReplacesOldVersion(t *testing.T) {
	dir := t.TempDir()
	exe := dir + "/krot-agent.exe"
	if err := os.WriteFile(exe, []byte("старая"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := writeExe(exe, []byte("новая")); err != nil {
		t.Fatalf("writeExe: %v", err)
	}
	if installedExe(t, exe) != "новая" {
		t.Fatal("бинарник не заменён")
	}
	if installedExe(t, exe+".old") != "старая" {
		t.Fatal("прошлая версия не сохранена")
	}
	if err := writeExe(exe, []byte("следующая")); err != nil {
		t.Fatalf("второй writeExe: %v", err)
	}
	if installedExe(t, exe+".old") != "новая" {
		t.Fatalf("прошлая версия не перетёрта: %q", installedExe(t, exe+".old"))
	}
}

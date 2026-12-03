package agent

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Живая проверка канала: анонимное чтение репозитория, настоящая цепочка,
// скачивание ассета и sha256. Тест трогает сеть и включается флагом:
// KROT_LIVE_TEST=1 go test -run Live ./internal/agent
func TestLiveChannelInstallsRealAsset(t *testing.T) {
	if os.Getenv("KROT_LIVE_TEST") == "" {
		t.Skip("живой тест выключен")
	}
	dir := t.TempDir()
	exe := dir + "/krot-agent.exe"
	if err := os.WriteFile(exe, []byte("старый бинарник"), 0755); err != nil {
		t.Fatal(err)
	}
	installed, err := UpdateFor(HTTPFetcher{}, DefaultSources("ZaininDH/krot"), "stable", "1.0.3", exe, nil, "windows", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if !installed {
		t.Fatal("канал 1.0.4 не установился в 1.0.3")
	}
	raw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 1000000 || !bytes.HasPrefix(raw, []byte("MZ")) {
		t.Fatalf("установлено не окно: %d байт", len(raw))
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	want := liveSHA(t)
	if sum != want {
		t.Fatalf("sha256 файла %s, канал обещал %s", sum, want)
	}
}

// liveSHA: контрольная сумма ассета из published-ассета .sha256 того же релиза
func liveSHA(t *testing.T) string {
	t.Helper()
	raw, err := HTTPFetcher{}.Get("https://github.com/ZaininDH/krot/releases/download/v1.0.4/krot-agent.exe.sha256")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(raw))[0]
}

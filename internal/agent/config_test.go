package agent

import (
	"errors"
	"os"
	"testing"

	"github.com/ZaininDH/krot/internal/api"
	"github.com/ZaininDH/krot/internal/keys"
)

// fakeFetcher: тела по URL, сеть не трогается.
type fakeFetcher struct {
	files map[string][]byte
	err   error
}

func (f *fakeFetcher) Get(url string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	b, ok := f.files[url]
	if !ok {
		return nil, errors.New("404 " + url)
	}
	// боевой HTTPFetcher читает JSON с ограничением 1 MiB: mock делает то же,
	// иначе обрезка тела не проверяется
	if len(b) > 1<<20 {
		b = b[:1<<20]
	}
	return b, nil
}

const sourceBase = "https://raw.githubusercontent.com/ZaininDH/krot/main"

// testKeyring: root авторизует config — цепочка проходит (spec §4).
func testKeyring(t *testing.T) (config *keys.KeyPair, rootJSON []byte) {
	t.Helper()
	root, err := keys.Gen("root")
	if err != nil {
		t.Fatal(err)
	}
	config, err = keys.Gen("config")
	if err != nil {
		t.Fatal(err)
	}
	ring := keys.NewKeyring()
	ring.Keys[keys.RoleRoot] = root.Public
	if err := ring.Authorize("config", config.Public, 1, keys.Sign(root.Priv, keys.CanonicalAuth("config", config.Public, 1)), root.Priv); err != nil {
		t.Fatal(err)
	}
	return config, ring.Marshal()
}

func configBody(version int) []byte {
	doc := api.ConfigDoc{
		FleetID:       "krot-office",
		ConfigVersion: version,
		IntervalSec:   7200,
		OfflineAfter:  10800,
		Modules:       []string{"base", "cpu"},
		Endpoints:     []string{"https://krot.zaininlab.ru"},
		Panel:         "https://krot.zaininlab.ru",
		Channel:       "stable",
	}
	b, err := marshalConfig(&doc)
	if err != nil {
		panic(err)
	}
	return b
}

// нормальная цепочка: версия выше локальной → конфигурация принята
func TestAcceptConfigFromRepo(t *testing.T) {
	config, rootJSON := testKeyring(t)
	body := configBody(2)
	sig := keys.Sign(config.Priv, body)
	f := &fakeFetcher{files: map[string][]byte{
		sourceBase + "/root.json":   rootJSON,
		sourceBase + "/config.json": body,
		sourceBase + "/config.sig":  []byte(sig),
	}}
	cur := &api.ConfigDoc{ConfigVersion: 1}
	got, err := AcceptConfig(f, []string{sourceBase}, cur)
	if err != nil {
		t.Fatalf("AcceptConfig: %v", err)
	}
	if got.ConfigVersion != 2 {
		t.Fatalf("version %d", got.ConfigVersion)
	}
}

// подпись не прошла → прежняя конфигурация остаётся (spec §8)
func TestConfigRejectedWhenSignatureFails(t *testing.T) {
	_, rootJSON := testKeyring(t)
	body := configBody(2)
	// подпись чужим ключом: цепочка не проходит
	other, err := keys.Gen("config")
	if err != nil {
		t.Fatal(err)
	}
	sig := keys.Sign(other.Priv, body)
	f := &fakeFetcher{files: map[string][]byte{
		sourceBase + "/root.json":   rootJSON,
		sourceBase + "/config.json": body,
		sourceBase + "/config.sig":  []byte(sig),
	}}
	cur := &api.ConfigDoc{ConfigVersion: 1, FleetID: "krot-office"}
	_, err = AcceptConfig(f, []string{sourceBase}, cur)
	if err == nil {
		t.Fatal("подпись чужого ключа принята")
	}
}

// версия ниже локальной → откат (spec §8)
func TestConfigVersionCannotFall(t *testing.T) {
	config, rootJSON := testKeyring(t)
	body := configBody(1)
	sig := keys.Sign(config.Priv, body)
	f := &fakeFetcher{files: map[string][]byte{
		sourceBase + "/root.json":   rootJSON,
		sourceBase + "/config.json": body,
		sourceBase + "/config.sig":  []byte(sig),
	}}
	cur := &api.ConfigDoc{ConfigVersion: 2}
	_, err := AcceptConfig(f, []string{sourceBase}, cur)
	if err == nil {
		t.Fatal("версия 1 принята поверх 2")
	}
}

// endpoint без https → тело не принимается
func TestConfigRejectsHTTPEndpoint(t *testing.T) {
	config, rootJSON := testKeyring(t)
	body := []byte(`{"fleet_id":"krot-office","config_version":2,"interval_sec":7200,` +
		`"offline_after_sec":10800,"modules":["base"],"endpoints":["http://krot.example"],"panel":"https://krot.zaininlab.ru","channel":"stable"}`)
	sig := keys.Sign(config.Priv, body)
	f := &fakeFetcher{files: map[string][]byte{
		sourceBase + "/root.json":   rootJSON,
		sourceBase + "/config.json": body,
		sourceBase + "/config.sig":  []byte(sig),
	}}
	_, err := AcceptConfig(f, []string{sourceBase}, &api.ConfigDoc{ConfigVersion: 1})
	if err == nil {
		t.Fatal("http-endpoint принят")
	}
}

// все зеркала недоступны → прежняя конфигурация, сеть не виновата (spec §8)
func TestConfigKeepsPreviousWhenSourcesFail(t *testing.T) {
	f := &fakeFetcher{err: errors.New("network down")}
	cur := &api.ConfigDoc{ConfigVersion: 3, FleetID: "krot-office"}
	got, err := AcceptConfig(f, []string{sourceBase, "https://mirror.example/krot"}, cur)
	if err == nil {
		t.Fatal("пустой fetch принят")
	}
	if got != cur {
		t.Fatal("прежняя конфигурация потеряна")
	}
}

// зеркало работает, GitHub нет: sources[] перебираются по порядку (spec §4)
func TestConfigUsesMirror(t *testing.T) {
	config, rootJSON := testKeyring(t)
	body := configBody(2)
	sig := keys.Sign(config.Priv, body)
	mirror := "https://mirror.example/krot"
	f := &fakeFetcher{files: map[string][]byte{
		mirror + "/root.json":   rootJSON,
		mirror + "/config.json": body,
		mirror + "/config.sig":  []byte(sig),
	}}
	_, err := AcceptConfig(f, []string{sourceBase, mirror}, &api.ConfigDoc{ConfigVersion: 1})
	if err != nil {
		t.Fatalf("зеркало не использовано: %v", err)
	}
}

// источник не https → не используется
func TestSourceMustBeHTTPS(t *testing.T) {
	_, err := AcceptConfig(&fakeFetcher{}, []string{"http://mirror.example/krot"}, &api.ConfigDoc{ConfigVersion: 1})
	if err == nil {
		t.Fatal("http-источник принят")
	}
}

// принятая конфигурация переживает перезапуск агента (spec §5)
func TestConfigRoundTrip(t *testing.T) {
	path := t.TempDir() + "/config.json"
	doc := &api.ConfigDoc{FleetID: "krot-office", ConfigVersion: 3, IntervalSec: 7200,
		OfflineAfter: 10800, Modules: []string{"base"}, Endpoints: []string{"https://krot.zaininlab.ru"},
		Panel: "https://krot.zaininlab.ru", Channel: "stable"}
	if err := SaveConfig(path, doc); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.ConfigVersion != 3 {
		t.Fatalf("version %d", got.ConfigVersion)
	}
	// испорченное тело не принимается: агент остаётся при прежней конфигурации
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("битое тело принято")
	}
}

package agent

// Самообновление агента (spec §4, §18). Канал — файл репозитория
// releases/<channel>.json c подписью release-ключа. Проверка одна: цепочка
// ключей, затем версия строго выше локальной, затем sha256 скачанного тела.
// Любой отказ оставляет бинарник прежним. agent.json и очередь не трогаются.

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/ZaininDH/krot/internal/api"
	"github.com/ZaininDH/krot/internal/keys"
)

// Asset — один файл канала. URL обязателен https: тело, пришедшее по
// незащищённому каналу, не становится бинарником.
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	OS     string `json:"os"`
	Arch   string `json:"arch"`
}

// Release — канал релизов.
type Release struct {
	Channel string  `json:"channel"`
	Version string  `json:"version"`
	Assets  []Asset `json:"assets"`
}

// Channel: канал из конфигурации; без конфигурации — stable. Агент канал не
// выбирает (spec §4).
func Channel(cfg *api.ConfigDoc) string {
	if cfg == nil || cfg.Channel == "" {
		return "stable"
	}
	return cfg.Channel
}

// CheckRelease: источники перебираются по порядку; первый, где цепочка
// проходит и версия выше локальной, даёт релиз.
func CheckRelease(fetch Fetcher, sources []string, channel, current string) (*Release, error) {
	var fails []string
	for _, src := range sources {
		if !strings.HasPrefix(src, "https://") {
			fails = append(fails, "источник "+src+": нужен https")
			continue
		}
		root, body, sig, err := fetchSigned(fetch, src, "releases/"+channel)
		if err != nil {
			fails = append(fails, src+": "+err.Error())
			continue
		}
		ring, err := keys.Load(root)
		if err != nil {
			fails = append(fails, src+": root.json — "+err.Error())
			continue
		}
		if !ring.VerifyChain("release", body, string(sig)) {
			fails = append(fails, src+": подпись релиза не проходит по цепочке")
			continue
		}
		var rel Release
		if err := json.Unmarshal(body, &rel); err != nil {
			fails = append(fails, src+": канал — "+err.Error())
			continue
		}
		if rel.Channel != channel {
			fails = append(fails, fmt.Sprintf("%s: канал %q запрашивался %q", src, rel.Channel, channel))
			continue
		}
		if rel.Version == "" {
			fails = append(fails, src+": версия канала пустая")
			continue
		}
		if len(rel.Assets) == 0 {
			fails = append(fails, src+": канал без ассетов")
			continue
		}
		switch keys.CompareVersions(current, rel.Version) {
		case 0:
			// та же версия: обновления нет, и это не ошибка
			return nil, nil
		case 1:
			// локальная версия выше: канал откатить нельзя, отказ сообщается
			fails = append(fails, fmt.Sprintf("%s: версия канала %s ниже локальной %s", src, rel.Version, current))
			continue
		}
		return &rel, nil
	}
	return nil, errors.New(strings.Join(fails, "; "))
}

// fetchSigned: root.json + <name>.json + <name>.sig из источника.
func fetchSigned(fetch Fetcher, src, name string) (root, body, sig []byte, err error) {
	root, err = fetch.Get(joinURL(src, "root.json"))
	if err != nil {
		return
	}
	body, err = fetch.Get(joinURL(src, name+".json"))
	if err != nil {
		return
	}
	raw, err := fetch.Get(joinURL(src, name+".sig"))
	if err != nil {
		return
	}
	sig = []byte(strings.TrimSpace(string(raw)))
	if len(sig) == 0 {
		return nil, nil, nil, errors.New(name + ".sig пустой")
	}
	return
}

// platformAsset: ассет своей платформы; чужой платформы нет — установка не
// делается. Платформа задаётся аргументом: на Linux проверяется канал, который
// агент отдаёт Windows-машине.
func platformAsset(rel *Release, goos, goarch string) (*Asset, error) {
	for _, a := range rel.Assets {
		if a.OS == goos && a.Arch == goarch {
			if !strings.HasPrefix(a.URL, "https://") {
				return nil, fmt.Errorf("ассет %s: URL нужен https", a.Name)
			}
			if a.SHA256 == "" {
				return nil, fmt.Errorf("ассет %s: sha256 не задан", a.Name)
			}
			return &a, nil
		}
	}
	return nil, fmt.Errorf("ассета для %s/%s в канале нет", runtime.GOOS, runtime.GOARCH)
}

// Update: проверить канал, скачать ассет, сверить sha256, положить бинарник.
// Возвращает installed; при отказе бинарник остаётся прежним (запись идёт
// только после совпадения контрольной суммы).
func Update(fetch Fetcher, sources []string, channel, current, exePath string, unbind func(string)) (bool, error) {
	return UpdateFor(fetch, sources, channel, current, exePath, unbind, runtime.GOOS, runtime.GOARCH)
}

// UpdateFor: то же для заданной платформы. Живая проверка канала (GitHub)
// идёт под Linux и ставит windows-ассет: UpdateFor это и позволяет.
func UpdateFor(fetch Fetcher, sources []string, channel, current, exePath string, unbind func(string), goos, goarch string) (bool, error) {
	rel, err := CheckRelease(fetch, sources, channel, current)
	if err != nil {
		return false, err
	}
	if rel == nil {
		return false, nil
	}
	asset, err := platformAsset(rel, goos, goarch)
	if err != nil {
		return false, err
	}
	// тело ассета читается целиком: Get ограничивает мелкие JSON-тела
	raw, err := fetchAsset(fetch, asset.URL)
	if err != nil {
		return false, fmt.Errorf("ассет %s: %v", asset.Name, err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	if sum != strings.ToLower(asset.SHA256) {
		return false, fmt.Errorf("ассет %s: sha256 %s, канал обещал %s", asset.Name, sum, asset.SHA256)
	}
	if len(raw) == 0 {
		return false, fmt.Errorf("ассет %s пустой", asset.Name)
	}
	// бинарник освобождается перед заменой: лоток прежней версии держит
	// образ, и rename даёт Access denied
	if unbind != nil {
		unbind(exePath)
	}
	if err := writeExe(exePath, raw); err != nil {
		return false, err
	}
	return true, nil
}

// assetFetcher: транспорт, умеющий скачать тело релиза целиком.
type assetFetcher interface {
	FetchAsset(url string) ([]byte, error)
}

func fetchAsset(fetch Fetcher, url string) ([]byte, error) {
	if af, ok := fetch.(assetFetcher); ok {
		return af.FetchAsset(url)
	}
	return fetch.Get(url)
}

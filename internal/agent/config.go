package agent

// Конфигурация флота приходит из публичного репозитория (spec §4, §8):
// root.json + config.json + config.sig. Секретов в теле нет; единственный
// смысл — подпись. Тело принимается только если цепочка keyring проходит,
// поля валидны и config_version не ниже локальной. Не прошло — прежняя
// конфигурация остаётся, агент продолжает работать по ней.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ZaininDH/krot/internal/api"
	"github.com/ZaininDH/krot/internal/keys"
)

// Fetcher — чтение файлов репозитория. Агент читает анонимно, без
// GitHub-креденталов на машине (spec §4).
type Fetcher interface {
	Get(url string) ([]byte, error)
}

// HTTPFetcher — обычный GET с таймаутом. JSON конфигурации и канала — тела
// небольшие, они читаются с ограничением 1 MiB. Тело релиза (бинарник агента
// ~12 МБ) читается FetchAsset: тем же лимитом оно было бы обрезано, и
// sha256 никогда бы не совпал.
type HTTPFetcher struct {
	Client     *http.Client
	Limit      int64
	AssetLimit int64
}

func (f HTTPFetcher) Get(url string) ([]byte, error) { return f.fetch(url, f.limit()) }

// FetchAsset: тело ассета релиза целиком.
func (f HTTPFetcher) FetchAsset(url string) ([]byte, error) { return f.fetch(url, f.assetLimit()) }

func (f HTTPFetcher) limit() int64 {
	if f.Limit > 0 {
		return f.Limit
	}
	return 1 << 20
}

func (f HTTPFetcher) assetLimit() int64 {
	if f.AssetLimit > 0 {
		return f.AssetLimit
	}
	return 64 << 20
}

func (f HTTPFetcher) fetch(url string, limit int64) ([]byte, error) {
	if f.Client == nil {
		f.Client = &http.Client{Timeout: 15 * time.Second}
	}
	res, err := f.Client.Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("код " + res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, limit))
	if err != nil {
		return nil, err
	}
	return body, nil
}

func joinURL(base, name string) string { return strings.TrimSuffix(base, "/") + "/" + name }

// DefaultSources — GitHub-базы репозитория: их знает агент, их задаёт
// конфигурация (sources[]). ZaininDH/krot — публичный, чтение без авторизации.
func DefaultSources(repo string) []string {
	return []string{"https://raw.githubusercontent.com/" + repo + "/main"}
}

// AcceptConfig: источники перебираются по порядку, первый прошедший wins.
// Возвращает новую конфигурацию или прежнюю с ошибкой (прежняя остаётся
// на диске: агент не меняет поведение из-за плохого тела).
func AcceptConfig(fetch Fetcher, sources []string, current *api.ConfigDoc) (*api.ConfigDoc, error) {
	if current == nil {
		current = &api.ConfigDoc{ConfigVersion: 0}
	}
	var fails []string
	for _, src := range sources {
		if !strings.HasPrefix(src, "https://") {
			fails = append(fails, "источник "+src+": нужен https")
			continue
		}
		root, body, sig, err := fetchTriple(fetch, src)
		if err != nil {
			fails = append(fails, src+": "+err.Error())
			continue
		}
		ring, err := keys.Load(root)
		if err != nil {
			fails = append(fails, src+": root.json — "+err.Error())
			continue
		}
		if !ring.VerifyChain("config", body, string(sig)) {
			fails = append(fails, src+": подпись config не проходит по цепочке")
			continue
		}
		var doc api.ConfigDoc
		if err := json.Unmarshal(body, &doc); err != nil {
			fails = append(fails, src+": config.json — "+err.Error())
			continue
		}
		if problems := doc.Validate(); len(problems) > 0 {
			fails = append(fails, src+": "+strings.Join(problems, "; "))
			continue
		}
		if doc.ConfigVersion < current.ConfigVersion {
			fails = append(fails, fmt.Sprintf("%s: config_version %d ниже локальной %d", src, doc.ConfigVersion, current.ConfigVersion))
			continue
		}
		return &doc, nil
	}
	return current, errors.New(strings.Join(fails, "; "))
}

func fetchTriple(fetch Fetcher, src string) (root, body, sig []byte, err error) {
	root, err = fetch.Get(joinURL(src, "root.json"))
	if err != nil {
		return
	}
	body, err = fetch.Get(joinURL(src, "config.json"))
	if err != nil {
		return
	}
	raw, err := fetch.Get(joinURL(src, "config.sig"))
	if err != nil {
		return
	}
	sig = []byte(strings.TrimSpace(string(raw)))
	if len(sig) == 0 {
		return nil, nil, nil, errors.New("config.sig пустой")
	}
	return
}

// AcceptServerConfig: конфигурация из ответа на репорт (план переезда
// 2026-12-16). Сервер — источник истины: TLS и credential гарантия доставки,
// подпись не проверяется. Правила те же, что для конфигурации из репозитория:
// валидность полей и монотонность версии. Ошибка — прежняя конфигурация
// остаётся в силе.
func AcceptServerConfig(raw any, current *api.ConfigDoc) (*api.ConfigDoc, error) {
	if raw == nil {
		return nil, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var doc api.ConfigDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("конфигурация в ответе: %v", err)
	}
	if problems := doc.Validate(); len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	if current != nil && doc.ConfigVersion < current.ConfigVersion {
		return nil, fmt.Errorf("config_version %d ниже локальной %d", doc.ConfigVersion, current.ConfigVersion)
	}
	return &doc, nil
}

// applyResponseConfig: принимает конфигурацию из ответа на репорт и пишет её
// на диск. Отвергнутая — только запись в журнал, прежняя остаётся в силе.
// Адрес сервера переключается на первый (приоритетный) адрес нового списка.
func (d *Deps) applyResponseConfig(raw any) {
	doc, err := AcceptServerConfig(raw, d.Config)
	if err != nil {
		if raw != nil {
			d.log("конфигурация: " + err.Error())
		}
		return
	}
	if doc == nil {
		return
	}
	d.Config = doc
	if d.ConfigPath != "" {
		if err := SaveConfig(d.ConfigPath, doc); err != nil {
			d.log("конфигурация: " + err.Error())
		}
	}
	if t, ok := d.Transport.(*HTTPTransport); ok && len(doc.Endpoints) > 0 {
		base := strings.TrimSuffix(doc.Endpoints[0], "/")
		if base != "" && base != t.Base {
			t.Base = base
			d.log("адрес сервера: " + base)
		}
	}
}

// marshalConfig — канонические байты тела; подпись ставится на них.
func marshalConfig(doc *api.ConfigDoc) ([]byte, error) { return json.Marshal(doc) }

// LoadConfig / SaveConfig: последняя принятая конфигурация лежит на диске
// (spec §5). Запись атомарная: temp + rename, тело не рвётся посреди записи.
func LoadConfig(path string) (*api.ConfigDoc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc api.ConfigDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if problems := doc.Validate(); len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return &doc, nil
}

func SaveConfig(path string, doc *api.ConfigDoc) error {
	b, err := marshalConfig(doc)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

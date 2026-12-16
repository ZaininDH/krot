package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
)

// ConfigDoc — конфигурация флота (spec §4). Живёт на сервере и приходит
// агенту с ответом на репорт (план переезда 2026-12-16); публикация в
// публичный репозиторий — переходный шаг, секрета в теле нет.
type ConfigDoc struct {
	FleetID       string   `json:"fleet_id"`
	ConfigVersion int      `json:"config_version"`
	IntervalSec   int      `json:"interval_sec"`
	OfflineAfter  int      `json:"offline_after_sec"`
	Modules       []string `json:"modules"`
	Endpoints     []string `json:"endpoints"`
	Panel         string   `json:"panel"`
	Channel       string   `json:"channel"`
}

// Publisher — публикация подписанного тела в публичный репозиторий
// (spec §4). Реализация пишет файл и его подпись одним автором.
type Publisher interface {
	Publish(path string, body []byte, message string, author string) error
}

// Validate: набор полей, которые агент примет. Проверка одна для панели,
// CLI и агента (spec §18: единственный источник чтения и правила).
func (c *ConfigDoc) Validate() []string {
	var problems []string
	if c.FleetID == "" {
		problems = append(problems, "fleet_id пустой")
	}
	if c.ConfigVersion <= 0 {
		problems = append(problems, "config_version — положительное число")
	}
	if c.IntervalSec < 300 {
		problems = append(problems, "interval_sec не меньше 300")
	}
	if c.OfflineAfter < c.IntervalSec {
		problems = append(problems, "offline_after_sec не меньше interval_sec")
	}
	if len(c.Modules) == 0 {
		problems = append(problems, "modules пустой")
	}
	for _, m := range c.Modules {
		if !isModule(m) {
			problems = append(problems, "модуль "+m+" не входит в набор")
		}
	}
	if len(c.Endpoints) == 0 {
		problems = append(problems, "endpoints пустой")
	}
	for _, e := range c.Endpoints {
		if !strings.HasPrefix(e, "https://") {
			problems = append(problems, "endpoint "+e+": нужен https")
		}
		if strings.Contains(e, "github.com") {
			problems = append(problems, "endpoint "+e+": конфигурация не указывает на GitHub")
		}
	}
	if c.Channel != "stable" && c.Channel != "beta" {
		problems = append(problems, "channel: stable/beta")
	}
	return problems
}

func isModule(m string) bool {
	for _, x := range model.Modules {
		if x == m {
			return true
		}
	}
	return false
}

// configState отдаёт текущую опубликованную конфигурацию: панель показывает
// то, что агент читает (spec §4).
func (s *Server) configState(w http.ResponseWriter, r *http.Request) {
	version, body, by, err := s.st.ConfigState()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	out := map[string]any{"config_version": version, "published_by": by}
	if body != nil {
		var doc ConfigDoc
		if json.Unmarshal(body, &doc) == nil {
			out["config"] = doc
		}
		out["body"] = string(body)
	}
	WriteJSON(w, r, out)
}

// publishConfig: панельное изменение конфигурации → проверка → подпись →
// публикация с автором панели. config_version растёт; ниже опубликованного
// не публикуется (spec §4).
func (s *Server) publishConfig(w http.ResponseWriter, r *http.Request) {
	var doc ConfigDoc
	if !s.body(w, r, &doc) {
		return
	}
	user := UserFrom(r)
	if problems := doc.Validate(); len(problems) > 0 {
		WriteError(w, r, ErrFieldValidation.WithMessage(strings.Join(problems, "; ")))
		return
	}
	current, _, _, err := s.st.ConfigState()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	if doc.ConfigVersion <= current {
		WriteError(w, r, ErrFieldValidation.WithMessage("config_version "+itoa(doc.ConfigVersion)+
			" не выше опубликованного "+itoa(current)))
		return
	}
	body, err := json.Marshal(doc)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	// Конфигурация живёт на сервере: она сохраняется в базу и приходит агенту
	// с ответом на репорт (план переезда 2026-12-16). Публикация в git —
	// переходный шаг для агентов, читающих репозиторий: если издатель
	// настроен, тело и подпись уходят и туда.
	var sig string
	if s.publisher != nil {
		sig, err = s.signConfig(body)
		if err != nil {
			WriteError(w, r, toAPI(err))
			return
		}
		// тело и подпись: два файла, один автор (spec §4)
		if err := s.publisher.Publish("config.json", body,
			"config v"+itoa(doc.ConfigVersion)+" by "+user.Login, user.Login); err != nil {
			WriteError(w, r, ErrReleaseUnavailable.WithMessage("публикация config.json: "+err.Error()))
			return
		}
		if err := s.publisher.Publish("config.sig", []byte(sig),
			"config signature v"+itoa(doc.ConfigVersion), user.Login); err != nil {
			WriteError(w, r, ErrReleaseUnavailable.WithMessage("публикация config.sig: "+err.Error()))
			return
		}
	}
	if err := s.st.SaveConfigState(doc.ConfigVersion, body, user.Login); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "config_published", Actor: user.Login,
		Payload: simpleJSON(map[string]any{"version": doc.ConfigVersion, "endpoints": doc.Endpoints})})
	resp := map[string]any{"config_version": doc.ConfigVersion}
	if sig != "" {
		resp["signature"] = sig
	}
	WriteJSON(w, r, resp)
}

// signConfig — подпись ключом роли config; проверка проходит цепочкой root
// (spec §8).
func (s *Server) signConfig(body []byte) (string, error) {
	if s.configSigner == nil {
		return "", ErrReleaseUnavailable.WithMessage("ключа config нет: krot keygen")
	}
	return s.configSigner(body)
}

// SetPublisher и SetConfigSigner подключают публикацию; вызывается из
// cmd/krot при запуске сервера.
func (s *Server) SetPublisher(p Publisher)                               { s.publisher = p }
func (s *Server) SetConfigSigner(sign func(body []byte) (string, error)) { s.configSigner = sign }

// registerStatic: панель отдаётся тем же бинарником. Сборка лежит в web/dist;
// отсутствие сборки — нормальный режим API (агенту панель не нужна).
func (s *Server) registerStatic(mux *http.ServeMux) {
	if s.panelDir == "" {
		return
	}
	mux.Handle("GET /", http.FileServer(http.Dir(s.panelDir)))
}

// SetPanelDir включает отдачу панели.
func (s *Server) SetPanelDir(dir string) { s.panelDir = dir }

// SetSecureCookie: за TLS-прокси cookie Secure; локальный http без TLS — false,
// иначе панель не получает сессию (spec §10).
func (s *Server) SetSecureCookie(v bool) { s.secureCookie = v }

// cookieSecure: прокси (NPM) сообщает транспортом X-Forwarded-Proto, как пришёл
// запрос. Cookie Secure ставится только когда клиент пришёл по TLS: за http
// Secure cookie не возвращается обратно, и панель остаётся без сессии.
// --insecure-cookie задаёт false и за TLS (локальный прогон).
func (s *Server) cookieSecure(r *http.Request) bool {
	if !s.secureCookie {
		return false
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		return p == "https"
	}
	return true
}

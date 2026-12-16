package api

import (
	"net/http"
	"time"

	"github.com/ZaininDH/krot/internal/store"
)

// GeoService — определение города по публичному IP. Реализация читает
// GeoLite2 офлайн (spec §12); ключ MaxMind — внешний вопрос.
type GeoService interface {
	City(ip string) (string, bool)
}

// Server — все HTTP-эндпоинты krot: агентские, панельные, админские.
// Один порт отдаёт и API, и панель (spec §2).
type Server struct {
	st           store.Store
	limiter      *RateLimiter
	geo          GeoService
	fleetID      string
	sessions     *SessionStore
	secureCookie bool
	publisher    Publisher
	configSigner func(body []byte) (string, error)
	panelDir     string
	// Релизы агента на сервере (план 2026-12-16): подписант канала,
	// каталог бинарников и файл публичного keyring.
	releaseSigner func(body []byte) (string, error)
	releaseDir    string
	rootFile      string
	// Каталог инсталлятора (план инсталлятора 2026-12-16): последний
	// загруженный krot-setup.exe и его метаданные.
	setupDir string
}

// NewServer собирает сервер. geo может быть nil: тогда гео не определяется,
// события machine_left_office не пишутся. secureCookie=true ставится за
// HTTPS (NPM); в development-режиме false.
func NewServer(st store.Store, limiter *RateLimiter, geo GeoService, fleetID string, secret []byte) *Server {
	return &Server{
		st: st, limiter: limiter, geo: geo, fleetID: fleetID,
		sessions: NewSessionStore(secret), secureCookie: true,
	}
}

// Routes собирает обработчики. Агентские эндпоинты идут под проверкой
// credential, панельные — под сессией.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/healthz", s.healthz)
	mux.Handle("POST /api/v1/enroll", RateLimit(s.limiter, "enroll", http.HandlerFunc(s.enroll)))
	mux.Handle("POST /api/v1/report", RateLimit(s.limiter, "report", RequireBearer(s.st, http.HandlerFunc(s.report))))
	// раздача релизов анонимна: агент читает канал и бинарник без credential
	mux.Handle("GET /root.json", RateLimit(s.limiter, "release", http.HandlerFunc(s.serveRootJSON)))
	mux.Handle("GET /releases/", RateLimit(s.limiter, "release", http.HandlerFunc(s.serveReleaseFiles)))
	// инсталлятор агента скачивают машины по ссылке из панели
	mux.Handle("GET /install.exe", RateLimit(s.limiter, "setup", http.HandlerFunc(s.serveInstallExe)))
	s.registerPanel(mux)
	s.registerAdmin(mux)
	// панель статически: единственная сборка, отдаётся тем же бинарником
	s.registerStatic(mux)
	return WithRequestID(BodyLimit(mux))
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, r, map[string]string{"status": "ok", "fleet": s.fleetID})
}

// nowUTC — время сервера; агентное время принимается только как collected_at.
func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

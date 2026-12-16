package api

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZaininDH/krot/internal/keys"
	"github.com/ZaininDH/krot/internal/store"
)

// Релизы агента на сервере (план 2026-12-16): панель загружает бинарник,
// сервер хранит его в каталоге релизов, подписывает канал release-ключом
// и раздаёт анонимно по https. Формат канала тот же, что читает агент
// (internal/agent.Release) — агент парсит те же байты.

// ReleaseAsset — один файл канала.
type ReleaseAsset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	OS     string `json:"os"`
	Arch   string `json:"arch"`
}

// ReleaseDoc — канал обновлений.
type ReleaseDoc struct {
	Channel string         `json:"channel"`
	Version string         `json:"version"`
	Assets  []ReleaseAsset `json:"assets"`
}

// releaseMaxBody — предел тела загрузки релиза (общий лимит 1 MiB не годится:
// бинарник агента ~11-16 MiB).
const releaseMaxBody = 64 << 20

// safeReleaseName — имя файла и версия идут в путь на диске: только
// безопасные символы, «.» и «..» отвергаются отдельно.
var safeReleaseName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func safeReleaseComponent(s string) bool {
	return s != "" && s != "." && s != ".." && safeReleaseName.MatchString(s)
}

func validReleaseChannel(c string) bool { return c == "stable" || c == "beta" }

// SetReleaseSigner, SetReleaseDir, SetRootFile — подключение подписи,
// каталога бинарников и публичного keyring; вызываются из cmd/krot.
func (s *Server) SetReleaseSigner(sign func(body []byte) (string, error)) { s.releaseSigner = sign }
func (s *Server) SetReleaseDir(dir string)                                { s.releaseDir = dir }
func (s *Server) SetRootFile(path string)                                 { s.rootFile = path }

// serveRootJSON — публичный keyring: агент проверяет им цепочку. В файле
// только публичные ключи, отдача анонимна.
func (s *Server) serveRootJSON(w http.ResponseWriter, r *http.Request) {
	if s.rootFile == "" {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage("root.json не подключён"))
		return
	}
	body, err := os.ReadFile(s.rootFile)
	if err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage("root.json: "+err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

// serveReleaseFiles — раздача канала и бинарников:
// /releases/<channel>.json, /releases/<channel>.sig и
// /releases/download/<channel>/<version>/<name>.
func (s *Server) serveReleaseFiles(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/releases/")
	if rest, ok := strings.CutPrefix(p, "download/"); ok {
		s.downloadRelease(w, r, rest)
		return
	}
	channel, kind, ok := strings.Cut(p, ".")
	if !ok || !validReleaseChannel(channel) || (kind != "json" && kind != "sig") {
		WriteError(w, r, ErrUnknownDevice.WithMessage("путь /releases/ неизвестен"))
		return
	}
	row, err := s.st.LatestRelease(channel)
	if err != nil {
		WriteError(w, r, ErrUnknownDevice.WithMessage("канал "+channel+" пуст"))
		return
	}
	if kind == "json" {
		w.Header().Set("Content-Type", "application/json")
		w.Write(row.Body)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Write(row.Sig)
}

// downloadRelease — бинарник релиза. Путь проверяется по частям:
// канал, версия и имя — без обходов каталога.
func (s *Server) downloadRelease(w http.ResponseWriter, r *http.Request, rest string) {
	parts := strings.Split(rest, "/")
	if len(parts) != 3 {
		WriteError(w, r, ErrUnknownDevice.WithMessage("путь: download/<channel>/<version>/<name>"))
		return
	}
	channel, version, name := parts[0], parts[1], parts[2]
	if !validReleaseChannel(channel) || !safeReleaseComponent(version) || !safeReleaseComponent(name) {
		WriteError(w, r, ErrUnknownDevice.WithMessage("неверный путь"))
		return
	}
	if _, err := s.st.ReleaseBy(channel, version); err != nil {
		WriteError(w, r, ErrUnknownDevice.WithMessage("релиз "+channel+"/"+version+" не найден"))
		return
	}
	f, err := os.Open(filepath.Join(s.releaseDir, version, name))
	if err != nil {
		WriteError(w, r, ErrUnknownDevice.WithMessage("файл не найден"))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	io.Copy(w, f)
}

// publishRelease — загрузка релиза оператором: multipart (version, channel,
// file). Сначала файл, потом строка базы: строка без файла — битая раздача,
// файл без строки — безобидный сирота.
func (s *Server) publishRelease(w http.ResponseWriter, r *http.Request) {
	user := UserFrom(r)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage("multipart: "+err.Error()))
		return
	}
	channel := strings.TrimSpace(r.FormValue("channel"))
	if channel == "" {
		channel = "stable"
	}
	if !validReleaseChannel(channel) {
		WriteError(w, r, ErrFieldValidation.WithMessage("channel: stable/beta"))
		return
	}
	version := strings.TrimSpace(r.FormValue("version"))
	if !safeReleaseComponent(version) {
		WriteError(w, r, ErrFieldValidation.WithMessage("version задана неверно"))
		return
	}
	if row, err := s.st.LatestRelease(channel); err == nil {
		if keys.CompareVersions(row.Version, version) >= 0 {
			WriteError(w, r, ErrFieldValidation.WithMessage(
				"версия "+version+" не выше "+row.Version+" канала "+channel))
			return
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		WriteError(w, r, toAPI(err))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("файл обязателен"))
		return
	}
	defer file.Close()
	// имя с путём («../evil.exe») отвергается, а не переименовывается в
	// base: оператор должен видеть, что загрузку не приняли
	rawName := strings.TrimSpace(header.Filename)
	name := filepath.Base(rawName)
	if rawName != name || !safeReleaseComponent(name) {
		WriteError(w, r, ErrFieldValidation.WithMessage("имя файла задано неверно"))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(file, releaseMaxBody))
	if err != nil {
		WriteError(w, r, ErrBodyTooLarge.WithMessage(err.Error()))
		return
	}
	if len(raw) == 0 {
		WriteError(w, r, ErrFieldValidation.WithMessage("файл пустой"))
		return
	}
	if s.releaseSigner == nil || s.releaseDir == "" {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage("ключ release или каталог релизов не настроены"))
		return
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	dir := filepath.Join(s.releaseDir, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage(err.Error()))
		return
	}
	final := filepath.Join(dir, name)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage(err.Error()))
		return
	}
	if err := os.Rename(tmp, final); err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage(err.Error()))
		return
	}
	doc := ReleaseDoc{Channel: channel, Version: version, Assets: []ReleaseAsset{{
		Name:   name,
		URL:    s.releaseBaseURL(r) + "/releases/download/" + channel + "/" + version + "/" + name,
		SHA256: sum, OS: "windows", Arch: "amd64",
	}}}
	body, err := json.Marshal(doc)
	if err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	sig, err := s.releaseSigner(body)
	if err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage("подпись: "+err.Error()))
		return
	}
	if err := s.st.SaveRelease(channel, version, body, []byte(sig), user.Login); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "release_published", Actor: user.Login,
		Payload: simpleJSON(map[string]any{"version": version, "channel": channel, "sha256": sum})})
	WriteJSON(w, r, map[string]any{
		"channel": channel, "version": version, "sha256": sum, "url": doc.Assets[0].URL})
}

// releaseList — история релизов для панели, свежие первыми.
func (s *Server) releaseList(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListReleases()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	out := []map[string]any{}
	for _, row := range rows {
		var doc ReleaseDoc
		_ = json.Unmarshal(row.Body, &doc)
		out = append(out, map[string]any{
			"channel":      row.Channel,
			"version":      row.Version,
			"published_by": row.PublishedBy,
			"published_at": row.PublishedAt,
			"assets":       doc.Assets,
		})
	}
	WriteJSON(w, r, map[string]any{"releases": out})
}

// releaseBaseURL — база URL ассета: endpoints[0] конфигурации (конфиг —
// источник истины об адресе сервера, план переезда); без конфига — из
// запроса (X-Forwarded-Proto за прокси + Host).
func (s *Server) releaseBaseURL(r *http.Request) string {
	if _, body, _, err := s.st.ConfigState(); err == nil && len(body) > 0 {
		var doc ConfigDoc
		if json.Unmarshal(body, &doc) == nil && len(doc.Endpoints) > 0 {
			return strings.TrimSuffix(doc.Endpoints[0], "/")
		}
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

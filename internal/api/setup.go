package api

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZaininDH/krot/internal/store"
)

// Раздача инсталлятора агента (план инсталлятора 2026-12-16): сервер хранит
// последний загруженный krot-setup.exe и его метаданные (setup.json рядом).
// GET /install.exe анонимен — машины скачивают его по ссылке из панели;
// инсталлятор всегда свежий, версий на диске не хранится много.

const setupMaxBody = 64 << 20

// safeSetupName — имя файла инсталлятора: только .exe без пути. Проверка
// вторая линия защиты: multipart-парсер Go сам срезает каталоги из имён.
var safeSetupName = regexp.MustCompile(`^[A-Za-z0-9._-]+\.exe$`)

func (s *Server) SetSetupDir(dir string) { s.setupDir = dir }

// serveInstallExe — скачивание последнего загруженного инсталлятора.
func (s *Server) serveInstallExe(w http.ResponseWriter, r *http.Request) {
	if s.setupDir == "" {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage("каталог setup не подключён"))
		return
	}
	f, err := os.Open(filepath.Join(s.setupDir, "krot-setup.exe"))
	if err != nil {
		WriteError(w, r, ErrUnknownDevice.WithMessage("инсталлятор ещё не загружен"))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\"krot-setup.exe\"")
	io.Copy(w, f)
}

// setupMeta — метаданные текущего инсталлятора.
type setupMeta struct {
	Version    string `json:"version,omitempty"`
	UploadedBy string `json:"uploaded_by,omitempty"`
	UploadedAt string `json:"uploaded_at,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	Size       int64  `json:"size,omitempty"`
}

func readSetupMeta(dir string) setupMeta {
	var m setupMeta
	if dir == "" {
		return m
	}
	b, err := os.ReadFile(filepath.Join(dir, "setup.json"))
	if err != nil {
		return m
	}
	_ = json.Unmarshal(b, &m)
	return m
}

// setupInfo — панельная информация: загружен ли инсталлятор, версия, автор,
// время, контрольная сумма.
func (s *Server) setupInfo(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"uploaded": false}
	if s.setupDir != "" {
		if _, err := os.Stat(filepath.Join(s.setupDir, "krot-setup.exe")); err == nil {
			out["uploaded"] = true
			m := readSetupMeta(s.setupDir)
			out["version"] = m.Version
			out["uploaded_by"] = m.UploadedBy
			out["uploaded_at"] = m.UploadedAt
			out["sha256"] = m.SHA256
			out["size"] = m.Size
		}
	}
	WriteJSON(w, r, out)
}

// uploadSetup — загрузка нового инсталлятора оператором: файл заменяет
// прежний (запись атомарная: tmp + rename), метаданные — рядом.
func (s *Server) uploadSetup(w http.ResponseWriter, r *http.Request) {
	user := UserFrom(r)
	if s.setupDir == "" {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage("каталог setup не подключён"))
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage("multipart: "+err.Error()))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("файл обязателен"))
		return
	}
	defer file.Close()
	name := strings.TrimSpace(header.Filename)
	if name != filepath.Base(name) || !safeSetupName.MatchString(name) {
		WriteError(w, r, ErrFieldValidation.WithMessage("имя файла: нужен .exe без пути"))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(file, setupMaxBody))
	if err != nil {
		WriteError(w, r, ErrBodyTooLarge.WithMessage(err.Error()))
		return
	}
	if len(raw) == 0 {
		WriteError(w, r, ErrFieldValidation.WithMessage("файл пустой"))
		return
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	if err := os.MkdirAll(s.setupDir, 0o755); err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage(err.Error()))
		return
	}
	final := filepath.Join(s.setupDir, "krot-setup.exe")
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage(err.Error()))
		return
	}
	if err := os.Rename(tmp, final); err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage(err.Error()))
		return
	}
	m := setupMeta{
		Version:    strings.TrimSpace(r.FormValue("version")),
		UploadedBy: user.Login,
		UploadedAt: nowUTC(),
		SHA256:     sum,
		Size:       int64(len(raw)),
	}
	b, err := json.Marshal(m)
	if err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	if err := os.WriteFile(filepath.Join(s.setupDir, "setup.json"), b, 0o644); err != nil {
		WriteError(w, r, ErrReleaseUnavailable.WithMessage("setup.json: "+err.Error()))
		return
	}
	s.event(w, r, store.Event{Type: "setup_uploaded", Actor: user.Login,
		Payload: simpleJSON(map[string]any{"version": m.Version, "sha256": sum, "size": m.Size})})
	WriteJSON(w, r, map[string]any{
		"uploaded": true, "version": m.Version, "sha256": sum,
		"size": m.Size, "uploaded_at": m.UploadedAt})
}

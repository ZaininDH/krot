package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// postFileAs — multipart-загрузка файла с сессией и CSRF.
func postFileAs(t *testing.T, srv *Server, path, fileName string, fields map[string]string, content []byte, session, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(content)
	mw.Close()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", path, &buf)
	r.AddCookie(&http.Cookie{Name: "krot_session", Value: session})
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	srv.Routes().ServeHTTP(w, r)
	return w
}

// Инсталлятор раздаётся сервером: загрузка оператором, скачивание анонимно,
// метаданные в ответе панели (план инсталлятора 2026-12-16).
func TestSetupUploadAndServe(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")
	dir := t.TempDir()
	srv.SetSetupDir(dir)

	// до загрузки: скачивание — 404, информация — uploaded: false
	if w := anonGet(t, srv, "/install.exe"); w.Code != 404 {
		t.Fatalf("скачивание до загрузки: %d", w.Code)
	}
	w := getAs(t, srv, "/api/v1/setup", session)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"uploaded":false`) {
		t.Fatalf("информация до загрузки: %d %s", w.Code, w.Body.String())
	}

	inst := []byte("fake-installer-bytes-v1")
	w = postFileAs(t, srv, "/api/v1/setup", "krot-setup.exe",
		map[string]string{"version": "1.0.0"}, inst, session, csrf)
	if w.Code != 200 {
		t.Fatalf("загрузка: %d %s", w.Code, w.Body.String())
	}
	raw, err := os.ReadFile(filepath.Join(dir, "krot-setup.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, inst) {
		t.Fatalf("файл на диске не совпадает")
	}

	// скачивание — байт в байт, анонимно
	w = anonGet(t, srv, "/install.exe")
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), inst) {
		t.Fatalf("скачивание: %d %d байт", w.Code, w.Body.Len())
	}
	if ct := w.Header().Get("Content-Disposition"); !strings.Contains(ct, "krot-setup.exe") {
		t.Fatalf("Content-Disposition: %q", ct)
	}

	// информация показывает метаданные
	w = getAs(t, srv, "/api/v1/setup", session)
	body := w.Body.String()
	if !strings.Contains(body, `"uploaded":true`) || !strings.Contains(body, "1.0.0") || !strings.Contains(body, "boss") {
		t.Fatalf("информация: %s", body)
	}

	// viewer не загружает
	addUser(t, st, "view", "secret-word-10", "viewer")
	vsession, vcsrf := loginAs(t, srv, "view", "secret-word-10")
	if w := postFileAs(t, srv, "/api/v1/setup", "krot-setup.exe", nil, []byte("y"), vsession, vcsrf); w.Code != 403 {
		t.Fatalf("viewer загрузил инсталлятор: %d", w.Code)
	}

	// повторная загрузка заменяет файл
	inst2 := []byte("fake-installer-bytes-v2")
	if w := postFileAs(t, srv, "/api/v1/setup", "krot-setup.exe", map[string]string{"version": "2.0.0"}, inst2, session, csrf); w.Code != 200 {
		t.Fatalf("повторная загрузка: %d", w.Code)
	}
	w = anonGet(t, srv, "/install.exe")
	if !bytes.Equal(w.Body.Bytes(), inst2) {
		t.Fatal("повторная загрузка не заменила файл")
	}
}

// Пустой файл не принимается; не-.exe имя — 422. Имя с путём Go-парсер
// срезает сам (проверено в релизах) — оно приходит как base и принимается.
func TestSetupUploadGuards(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")
	dir := t.TempDir()
	srv.SetSetupDir(dir)
	if w := postFileAs(t, srv, "/api/v1/setup", "krot-setup.exe", nil, nil, session, csrf); w.Code != 422 {
		t.Fatalf("пустой файл: %d", w.Code)
	}
	if w := postFileAs(t, srv, "/api/v1/setup", "installer.txt", nil, []byte("x"), session, csrf); w.Code != 422 {
		t.Fatalf("не .exe: %d", w.Code)
	}
	if w := postFileAs(t, srv, "/api/v1/setup", "../evil.exe", nil, []byte("x"), session, csrf); w.Code != 200 {
		t.Fatalf("имя с путём (после срезания парсером): %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "krot-setup.exe")); err != nil {
		t.Fatalf("файл не записан: %v", err)
	}
	// без каталога — 503
	srv2, st2 := newTestServer(t)
	addUser(t, st2, "boss", "secret-word-1", "operator")
	s2, c2 := loginAs(t, srv2, "boss", "secret-word-1")
	if w := postFileAs(t, srv2, "/api/v1/setup", "krot-setup.exe", nil, []byte("x"), s2, c2); w.Code != 503 {
		t.Fatalf("без каталога: %d", w.Code)
	}
}

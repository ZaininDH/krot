package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZaininDH/krot/internal/keys"
)

// releaseKeyringFor — настоящий keyring для проверки цепочки: root
// авторизует release (по образцу agent update_test).
func releaseKeyringFor(t *testing.T) (release *keys.KeyPair, rootJSON []byte) {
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

// uploadReleaseAs — multipart-загрузка релиза с сессией и CSRF.
func uploadReleaseAs(t *testing.T, srv *Server, version, channel, fileName string, content []byte, session, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if version != "" {
		mw.WriteField("version", version)
	}
	if channel != "" {
		mw.WriteField("channel", channel)
	}
	fw, err := mw.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(content)
	mw.Close()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/releases", &buf)
	r.AddCookie(&http.Cookie{Name: "krot_session", Value: session})
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	srv.Routes().ServeHTTP(w, r)
	return w
}

func anonGet(t *testing.T, srv *Server, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", path, nil)
	srv.Routes().ServeHTTP(w, r)
	return w
}

// Полный цикл: публикация → канал и подпись отдаются анонимно → цепочка
// проходит → бинарник скачивается → монотонность → список панели
// (план релизов 2026-12-16).
func TestReleasePublishAndServe(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf := loginAs(t, srv, "boss", "secret-word-1")

	rel, rootJSON := releaseKeyringFor(t)
	rootPath := filepath.Join(t.TempDir(), "root.json")
	if err := os.WriteFile(rootPath, rootJSON, 0600); err != nil {
		t.Fatal(err)
	}
	srv.SetRootFile(rootPath)
	srv.SetReleaseDir(t.TempDir())
	srv.SetReleaseSigner(func(body []byte) (string, error) { return keys.Sign(rel.Priv, body), nil })

	exe := []byte("fake-agent-binary-v1")
	w := uploadReleaseAs(t, srv, "1.0.0", "stable", "krot-agent.exe", exe, session, csrf)
	if w.Code != 200 {
		t.Fatalf("publish: %d %s", w.Code, w.Body.String())
	}
	var pub struct {
		Channel string `json:"channel"`
		Version string `json:"version"`
		SHA256  string `json:"sha256"`
		URL     string `json:"url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pub); err != nil {
		t.Fatal(err)
	}
	if pub.Version != "1.0.0" || pub.Channel != "stable" || pub.SHA256 == "" {
		t.Fatalf("ответ публикации: %+v", pub)
	}

	// канал отдаётся анонимно, цепочка root → release проходит
	cw := anonGet(t, srv, "/releases/stable.json")
	if cw.Code != 200 {
		t.Fatalf("канал: %d %s", cw.Code, cw.Body.String())
	}
	sw := anonGet(t, srv, "/releases/stable.sig")
	if sw.Code != 200 {
		t.Fatalf("подпись: %d", sw.Code)
	}
	ring, err := keys.Load(anonGet(t, srv, "/root.json").Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !ring.VerifyChain("release", cw.Body.Bytes(), strings.TrimSpace(sw.Body.String())) {
		t.Fatal("цепочка не проходит")
	}
	var doc ReleaseDoc
	if err := json.Unmarshal(cw.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Version != "1.0.0" || len(doc.Assets) != 1 || doc.Assets[0].SHA256 != pub.SHA256 {
		t.Fatalf("канал: %+v", doc)
	}
	if !strings.Contains(doc.Assets[0].URL, "/releases/download/stable/1.0.0/krot-agent.exe") {
		t.Fatalf("URL ассета: %s", doc.Assets[0].URL)
	}

	// бинарник скачивается байт в байт
	dw := anonGet(t, srv, "/releases/download/stable/1.0.0/krot-agent.exe")
	if dw.Code != 200 || !bytes.Equal(dw.Body.Bytes(), exe) {
		t.Fatalf("скачивание: %d", dw.Code)
	}
	// неизвестная версия и чужой канал — 404
	if w := anonGet(t, srv, "/releases/download/stable/9.9.9/krot-agent.exe"); w.Code != 404 {
		t.Fatalf("неизвестная версия: %d", w.Code)
	}
	if w := anonGet(t, srv, "/releases/download/beta/1.0.0/krot-agent.exe"); w.Code != 404 {
		t.Fatalf("скачивание до публикации beta: %d", w.Code)
	}
	// обход пути отвергается
	if w := anonGet(t, srv, "/releases/download/stable/1.0.0/.."); w.Code >= 200 && w.Code < 300 {
		t.Fatal("обход пути принят")
	}

	// версия канала только растёт
	if w := uploadReleaseAs(t, srv, "0.9.0", "stable", "krot-agent.exe", exe, session, csrf); w.Code != 422 {
		t.Fatalf("откат принят: %d %s", w.Code, w.Body.String())
	}
	if w := uploadReleaseAs(t, srv, "1.0.0", "stable", "krot-agent.exe", exe, session, csrf); w.Code != 422 {
		t.Fatalf("та же версия: %d", w.Code)
	}
	// beta — отдельный канал: та же версия проходит
	if w := uploadReleaseAs(t, srv, "1.0.0", "beta", "krot-agent.exe", exe, session, csrf); w.Code != 200 {
		t.Fatalf("beta: %d %s", w.Code, w.Body.String())
	}

	// список для панели: свежие первыми
	lw := getAs(t, srv, "/api/v1/releases", session)
	if lw.Code != 200 {
		t.Fatalf("список: %d", lw.Code)
	}
	var list struct {
		Releases []map[string]any `json:"releases"`
	}
	if err := json.Unmarshal(lw.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Releases) != 2 {
		t.Fatalf("список: %s", lw.Body.String())
	}
	if list.Releases[0]["channel"] != "beta" || list.Releases[1]["channel"] != "stable" {
		t.Fatalf("порядок списка: %v", list.Releases)
	}
}

// Загрузка — только оператор (403 viewer'у), без ключа и каталога сервер
// не публикует (503).
func TestReleaseUploadGuards(t *testing.T) {
	srv, st := newTestServer(t)
	addUser(t, st, "view", "secret-word-10", "viewer")
	session, csrf := loginAs(t, srv, "view", "secret-word-10")
	rel, _ := releaseKeyringFor(t)
	w := uploadReleaseAs(t, srv, "1.0.0", "stable", "krot-agent.exe", []byte("x"), session, csrf)
	if w.Code != 403 {
		t.Fatalf("viewer загрузил релиз: %d", w.Code)
	}
	addUser(t, st, "boss", "secret-word-1", "operator")
	session, csrf = loginAs(t, srv, "boss", "secret-word-1")
	// без подписанта и каталога — 503, файл не появляется
	w = uploadReleaseAs(t, srv, "1.0.0", "stable", "krot-agent.exe", []byte("x"), session, csrf)
	if w.Code != 503 {
		t.Fatalf("без ключа: %d %s", w.Code, w.Body.String())
	}
	_ = rel
	// пустой файл — 422
	srv.SetReleaseDir(t.TempDir())
	srv.SetReleaseSigner(func(body []byte) (string, error) { return keys.Sign(rel.Priv, body), nil })
	if w := uploadReleaseAs(t, srv, "1.0.0", "stable", "krot-agent.exe", nil, session, csrf); w.Code != 422 {
		t.Fatalf("пустой файл: %d", w.Code)
	}
	// имя с путём: multipart-парсер Go сам срезает каталог (проверено и на
	// ридере), файл публикуется под безопасным именем; проверка в
	// обработчике — вторая линия защиты
	if w := uploadReleaseAs(t, srv, "1.0.0", "stable", "../evil.exe", []byte("x"), session, csrf); w.Code != 200 {
		t.Fatalf("имя с путём: %d %s", w.Code, w.Body.String())
	}
	cw := anonGet(t, srv, "/releases/stable.json")
	var doc ReleaseDoc
	if err := json.Unmarshal(cw.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Assets) != 1 || doc.Assets[0].Name != "evil.exe" {
		t.Fatalf("имя ассета: %+v", doc.Assets)
	}
}

// Каналы до первой публикации — 404; неизвестный канал — тоже.
func TestReleaseChannelAbsent(t *testing.T) {
	srv, _ := newTestServer(t)
	if w := anonGet(t, srv, "/releases/stable.json"); w.Code != 404 {
		t.Fatalf("пустой канал: %d", w.Code)
	}
	if w := anonGet(t, srv, "/releases/gamma.json"); w.Code != 404 {
		t.Fatalf("неизвестный канал: %d", w.Code)
	}
	if w := anonGet(t, srv, "/root.json"); w.Code != 503 {
		t.Fatalf("root.json без файла: %d", w.Code)
	}
}

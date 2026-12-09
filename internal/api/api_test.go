package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ZaininDH/krot/internal/model"
)

func TestErrorShapeAndRequestID(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/healthz", nil)
	r = r.WithContext(context.WithValue(r.Context(), ctxRequestID, "krt-deadbeef"))
	WriteError(w, r, ErrUnknownDevice)
	if w.Code != 404 {
		t.Fatalf("code %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{`"code":"unknown_device"`, `"request_id":"krt-deadbeef"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body %s missing %s", body, want)
		}
	}
	if w.Header().Get("X-Request-Id") != "krt-deadbeef" {
		t.Fatalf("header %q", w.Header().Get("X-Request-Id"))
	}
	if w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("content type %q", w.Header().Get("Content-Type"))
	}
}

func TestCodesListStable(t *testing.T) {
	if len(Codes) != 12 {
		t.Fatalf("codes: %d", len(Codes))
	}
	seen := map[string]bool{}
	for _, c := range Codes {
		if seen[c.Code] {
			t.Fatalf("code %s repeated", c.Code)
		}
		seen[c.Code] = true
	}
	// коды, которые агент разбирает, должны быть ASCII и стабильны
	for _, c := range Codes {
		if strings.ContainsAny(c.Code, " ") {
			t.Fatalf("code %q has a space", c.Code)
		}
	}
	if ErrDeviceBlocked.WithMessage("уволен").Code != "device_blocked" {
		t.Fatal("WithMessage changed the code")
	}
	if ErrDeviceBlocked.HTTP != 403 || ErrBodyTooLarge.HTTP != 413 || ErrReleaseUnavailable.HTTP != 503 {
		t.Fatal("HTTP codes wrong")
	}
}

func TestRateLimit(t *testing.T) {
	lim := NewRateLimiter(map[string]int{"enroll": 20})
	for i := 0; i < 20; i++ {
		if !lim.Allow("enroll", "1.2.3.4") {
			t.Fatalf("allowed at %d of 20", i)
		}
	}
	if lim.Allow("enroll", "1.2.3.4") {
		t.Fatal("21st request allowed")
	}
	if lim.RetryAfter("enroll", "1.2.3.4") <= 0 {
		t.Fatal("no Retry-After")
	}
	if !lim.Allow("enroll", "5.6.7.8") {
		t.Fatal("other ip blocked by one client")
	}
	if !lim.Allow("report", "1.2.3.4") {
		t.Fatal("unlimited endpoint blocked")
	}
	// окно: через 61 секунду первый запрос выходит из окна
	lim.now = func() time.Time { return time.Now().Add(61 * time.Second) }
	if !lim.Allow("enroll", "1.2.3.4") {
		t.Fatal("window did not slide")
	}
}

func TestClientIPFromForwardedFor(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/v1/enroll", nil)
	r.RemoteAddr = "192.168.1.36:54321"
	r.Header.Set("X-Forwarded-For", "203.0.113.9, 192.168.1.36")
	if ClientIP(r) != "192.168.1.36" {
		t.Fatalf("last XFF entry expected, got %q", ClientIP(r))
	}
	r2 := httptest.NewRequest("POST", "/api/v1/enroll", nil)
	r2.RemoteAddr = "192.168.1.50:1234"
	if ClientIP(r2) != "192.168.1.50" {
		t.Fatalf("remote addr expected, got %q", ClientIP(r2))
	}
	// подделанный заголовок не даёт чужой IP: только последний элемент
	r3 := httptest.NewRequest("POST", "/api/v1/enroll", nil)
	r3.RemoteAddr = "192.168.1.50:1234"
	r3.Header.Set("X-Forwarded-For", "8.8.8.8")
	if ClientIP(r3) != "8.8.8.8" {
		t.Fatalf("NPM-appended entry must win: %q", ClientIP(r3))
	}
}

func TestBodyLimitMiddleware(t *testing.T) {
	big := strings.Repeat("a", model.MaxBody+10)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/report", strings.NewReader(big))
	seen := false
	BodyLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := readBody(r)
		seen = true
		if err == nil {
			t.Fatal("oversize body read without error")
		}
	})).ServeHTTP(w, r)
	if !seen {
		t.Fatal("handler not called")
	}
}

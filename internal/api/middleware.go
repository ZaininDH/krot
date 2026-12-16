package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"regexp"
	"strings"

	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
)

type ctxKey string

const ctxDevice = ctxKey("device")
const ctxRequestID = ctxKey("request_id")

// NewRequestID — krt-<8 hex>; агент пишет его в лог, по нему находили ответ
// (spec §9).
func NewRequestID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "krt-00000000"
	}
	return "krt-" + hex.EncodeToString(b[:])
}

// WithRequestID принимает X-Request-Id от агента, если он пригоден, иначе
// генерирует. Заголовок ставится на ответ.
func WithRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" || len(id) > 64 || strings.ContainsAny(id, "\r\n") {
			id = NewRequestID()
		}
		r = r.WithContext(context.WithValue(r.Context(), ctxRequestID, id))
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r)
	})
}

func RequestID(r *http.Request) string {
	if v, ok := r.Context().Value(ctxRequestID).(string); ok {
		return v
	}
	return ""
}

// ClientIP: последний элемент X-Forwarded-For — тот, который добавил NPM
// (единственный внешний источник этого заголовка в этой системе). Без
// заголовка — RemoteAddr.
func ClientIP(r *http.Request) string {
	xff := r.Header.Get("X-Forwarded-For")
	if xff != "" {
		parts := strings.Split(xff, ",")
		last := strings.TrimSpace(parts[len(parts)-1])
		if host, _, err := net.SplitHostPort(last); err == nil {
			last = host
		}
		if ip := net.ParseIP(last); ip != nil {
			return last
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		if ip := net.ParseIP(host); ip != nil {
			return host
		}
	}
	return r.RemoteAddr
}

// BodyLimit: чтение тела ограничено MaxBody, превышение — 413. Исключение —
// загрузка релиза: бинарник агента больше 1 MiB (план релизов 2026-12-16).
func BodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(model.MaxBody)
		if r.Method == "POST" && (r.URL.Path == "/api/v1/releases" || r.URL.Path == "/api/v1/setup") {
			limit = releaseMaxBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

// credentialFormat — Bearer krt1_<key_id 8 hex>_<secret 48 hex> (spec §9).
var credentialFormat = regexp.MustCompile(`^krt1_([0-9a-f]{8})_([0-9a-f]{48})$`)

// RequireBearer проверяет credential устройства и состояние машины.
func RequireBearer(st store.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			WriteError(w, r, ErrUnknownDevice.WithMessage("заголовка Authorization нет"))
			return
		}
		m := credentialFormat.FindStringSubmatch(strings.TrimPrefix(auth, "Bearer "))
		if m == nil {
			WriteError(w, r, ErrUnknownDevice.WithMessage("формат credential неверный"))
			return
		}
		cred, err := st.CredentialByKeyID(m[1])
		if err == store.ErrNotFound {
			WriteError(w, r, ErrUnknownDevice)
			return
		}
		if err != nil {
			WriteError(w, r, ErrUnknownDevice.WithMessage(err.Error()))
			return
		}
		if subtle.ConstantTimeCompare([]byte(store.HashSecret(m[2])), []byte(cred.SecretHash)) != 1 {
			WriteError(w, r, ErrCredentialMismatch)
			return
		}
		if cred.RevokedAt != "" {
			WriteError(w, r, ErrCredentialExpired)
			return
		}
		dev, err := st.DeviceByID(cred.DeviceID)
		if err != nil {
			WriteError(w, r, ErrUnknownDevice)
			return
		}
		switch dev.State {
		case "pending":
			WriteError(w, r, ErrDevicePending)
			return
		case "blocked":
			WriteError(w, r, ErrDeviceBlocked.WithMessage(dev.BlockReason))
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), ctxDevice, dev))
		next.ServeHTTP(w, r)
	})
}

// DeviceFrom — устройство, проверявшее credential.
func DeviceFrom(r *http.Request) store.Device {
	if d, ok := r.Context().Value(ctxDevice).(store.Device); ok {
		return d
	}
	return store.Device{}
}

// RateLimit применяет лимит по имени эндпоинта и IP клиента.
func RateLimit(l *RateLimiter, name string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := ClientIP(r)
		if !l.Allow(name, ip) {
			w.Header().Set("Retry-After", itoa(l.RetryAfter(name, ip)))
			WriteError(w, r, ErrRateLimited.WithMessage("лимит "+name+": "+itoa(l.Limit(name))+" в минуту"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func itoa(n int) string {
	if n <= 0 {
		return "1"
	}
	b := []byte{}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/ZaininDH/krot/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// ctxUser — пользователь панели, проверенный по сессии.
const ctxUser = ctxKey("user")

// SessionTTL — сессия живёт 12 ч; панель закрывается на ночь (spec §10).
const SessionTTL = 12 * time.Hour

// SessionStore — подписанные cookie. Секрет сервера: подпись сессии, не пароль
// (spec §10). Значение cookie: <id>.<exp>.<hmac>; secrecy не требуется,
// целостность — обязательна.
type SessionStore struct {
	secret []byte
}

func NewSessionStore(secret []byte) *SessionStore { return &SessionStore{secret: secret} }

func (ss *SessionStore) Sign(userID int64, exp time.Time) string {
	base := base64.RawURLEncoding.EncodeToString([]byte(itoa(int(userID)) + "." + exp.UTC().Format(time.RFC3339)))
	mac := hmac.New(sha256.New, ss.secret)
	mac.Write([]byte(base))
	return base + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (ss *SessionStore) Verify(value string) (int64, bool) {
	base, mac, ok := strings.Cut(value, ".")
	if !ok {
		return 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(base)
	if err != nil {
		return 0, false
	}
	h := hmac.New(sha256.New, ss.secret)
	h.Write([]byte(base))
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(h.Sum(nil))), []byte(mac)) != 1 {
		return 0, false
	}
	idStr, expStr, ok := strings.Cut(string(raw), ".")
	if !ok {
		return 0, false
	}
	exp, err := time.Parse(time.RFC3339, expStr)
	if err != nil || time.Now().UTC().After(exp) {
		return 0, false
	}
	var id int64
	for _, c := range idStr {
		if c < '0' || c > '9' {
			return 0, false
		}
		id = id*10 + int64(c-'0')
	}
	return id, true
}

// NewSecret — секрет подписи сессий; сервер хранит его в data, он не
// публикуется (spec §10).
func NewSecret() []byte {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return []byte("krot-development-secret")
	}
	return b[:]
}

// RequireSession проверяет cookie и роль. Viewer не получает изменяющих
// запросов (spec §10).
func (s *Server) RequireSession(needOperator bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("krot_session")
		if err != nil {
			WriteError(w, r, ErrCredentialExpired.WithMessage("сессии нет"))
			return
		}
		userID, ok := s.sessions.Verify(cookie.Value)
		if !ok {
			WriteError(w, r, ErrCredentialExpired.WithMessage("сессия просрочена"))
			return
		}
		user, err := s.st.UserByID(userID)
		if err != nil {
			WriteError(w, r, ErrCredentialExpired.WithMessage("пользователя нет"))
			return
		}
		if needOperator && user.Role != "operator" {
			WriteError(w, r, ErrDevicePending.WithMessage("нужна роль operator"))
			return
		}
		// CSRF: панель шлёт токен из cookie в заголовке (spec §10)
		if needOperator {
			if r.Method != "GET" {
				token := r.Header.Get("X-CSRF-Token")
				if token != s.csrfValue(cookie.Value) {
					WriteError(w, r, ErrCredentialExpired.WithMessage("CSRF-токен не совпал"))
					return
				}
			}
		}
		r = r.WithContext(context.WithValue(r.Context(), ctxUser, user))
		next.ServeHTTP(w, r)
	})
}

// csrfValue —Derived из cookie: панель читает значение cookie (не httpOnly)
// и шлёт его в заголовок; сервер сравнивает.
func (s *Server) csrfValue(cookie string) string {
	mac := hmac.New(sha256.New, s.sessions.secret)
	mac.Write([]byte(cookie))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func UserFrom(r *http.Request) store.PanelUser {
	if u, ok := r.Context().Value(ctxUser).(store.PanelUser); ok {
		return u
	}
	return store.PanelUser{}
}

// login: проверяет bcrypt, выдаёт cookie. Лимит 10 на IP (spec §9).
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	raw, ok := DecodeStrict(w, r, &loginReq{})
	if !ok {
		return
	}
	var b loginReq
	if err := json.Unmarshal(raw, &b); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	user, err := s.st.UserByLogin(b.Login)
	if err == store.ErrNotFound {
		// время не выдаёт информацию:bcrypt проверяется и для неизвестного имени
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(b.Password))
		WriteError(w, r, ErrCredentialExpired.WithMessage("неизвестное имя или пароль"))
		return
	}
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(b.Password)); err != nil {
		WriteError(w, r, ErrCredentialExpired.WithMessage("неизвестное имя или пароль"))
		return
	}
	exp := time.Now().UTC().Add(SessionTTL)
	value := s.sessions.Sign(user.ID, exp)
	secure := s.cookieSecure(r)
	http.SetCookie(w, &http.Cookie{
		Name: "krot_session", Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: secure, Expires: exp,
	})
	http.SetCookie(w, &http.Cookie{
		Name: "krot_csrf", Value: s.csrfValue(value), Path: "/", HttpOnly: false,
		SameSite: http.SameSiteStrictMode, Secure: secure,
	})
	if err := s.st.AppendEvent(store.Event{Type: "user_login", Actor: user.Login, At: nowUTC()}); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"role": user.Role, "login": user.Login})
}

type loginReq struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("krot_session")
	if err == nil {
		if id, ok := s.sessions.Verify(cookie.Value); ok {
			if u, err := s.st.UserByID(id); err == nil {
				s.st.AppendEvent(store.Event{Type: "user_logout", Actor: u.Login, At: nowUTC()})
			}
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "krot_session", Value: "", Path: "/", MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: "krot_csrf", Value: "", Path: "/", MaxAge: -1})
	WriteJSON(w, r, map[string]string{"status": "ok"})
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r)
	WriteJSON(w, r, map[string]any{"login": u.Login, "role": u.Role})
}

// dummyHash — bcrypt-значение фиксированной строки: при неизвестном имени
// сравнение всё равно выполняется, время ответа не выдаёт наличие имени.
const dummyHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"

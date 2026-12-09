package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
)

// APIError — один из одиннадцати кодов spec §9. code стабилизирован (ASCII),
// message — по-русски: агент разбирает code, человек читает message.
type APIError struct {
	Code    string
	HTTP    int
	Message string
}

var (
	ErrInvalidJSON        = APIError{"invalid_json", 400, "тело не прошло разбор"}
	ErrUnknownDevice      = APIError{"unknown_device", 404, "credential нет в базе"}
	ErrDevicePending      = APIError{"device_pending", 403, "одобрения нет"}
	ErrDeviceBlocked      = APIError{"device_blocked", 403, "машина заблокирована"}
	ErrCredentialExpired  = APIError{"credential_expired", 401, "credential отозван"}
	ErrCredentialMismatch = APIError{"credential_mismatch", 403, "credential другого устройства"}
	ErrFieldValidation    = APIError{"field_validation", 422, "значение не проходит тип поля"}
	ErrRateLimited        = APIError{"rate_limited", 429, "превышен лимит"}
	ErrBodyTooLarge       = APIError{"body_too_large", 413, "тело больше 1 MiB"}
	ErrReleaseUnavailable = APIError{"release_unavailable", 503, "канал не читается"}
	// роль панели: агент code не разбирает, code добавлен для панели
	ErrRoleRequired = APIError{"role_required", 403, "нужна роль operator"}
	// неверный вход в панель: агент этот code не видит, для агента
	// «остановись» по-прежнему credential_expired
	ErrInvalidCredentials = APIError{"invalid_credentials", 401, "неизвестное имя или пароль"}
)

// Codes — все двенадцать; тест сверяет, что список не растёт.
var Codes = []APIError{ErrInvalidJSON, ErrUnknownDevice, ErrDevicePending, ErrDeviceBlocked,
	ErrCredentialExpired, ErrCredentialMismatch, ErrFieldValidation, ErrRateLimited,
	ErrBodyTooLarge, ErrReleaseUnavailable, ErrRoleRequired, ErrInvalidCredentials}

// Error: APIError — это и код ответа, и error: обработчик返回 error,
// запись ответа приводит к нему.
func (e APIError) Error() string { return e.Code }

// toAPI приводит произвольную ошибку к коду. Ошибки валидации и справочников
// идут своими кодами (spec §9): значение не проходит тип поля — 422, строки
// нет — 404. Прочие внутренние ошибки остаются invalid_json с текстом причины.
func toAPI(err error) APIError {
	if e, ok := err.(APIError); ok {
		return e
	}
	switch {
	case errors.Is(err, model.ErrFieldValidation),
		errors.Is(err, store.ErrDuplicate),
		errors.Is(err, store.ErrNotDeletable):
		return ErrFieldValidation.WithMessage(err.Error())
	case errors.Is(err, store.ErrNotFound):
		return ErrUnknownDevice.WithMessage(err.Error())
	}
	return ErrInvalidJSON.WithMessage(err.Error())
}

// WithMessage возвращает копию с человеческим сообщением (причина блока,
// имя поля, строка справочника).
func (e APIError) WithMessage(msg string) APIError {
	e.Message = msg
	return e
}

// WriteError пишет {"error":{"code":…,"message":…,"request_id":…}} и
// заголовок X-Request-Id (spec §9).
func WriteError(w http.ResponseWriter, r *http.Request, e APIError) {
	body, _ := json.Marshal(map[string]map[string]string{
		"error": {"code": e.Code, "message": e.Message, "request_id": RequestID(r)},
	})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Request-Id", RequestID(r))
	w.WriteHeader(e.HTTP)
	w.Write(body)
}

// WriteJSON — успешный ответ; код 200, тот же X-Request-Id.
func WriteJSON(w http.ResponseWriter, r *http.Request, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage("сервер не смог собрать ответ: "+err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Request-Id", RequestID(r))
	w.WriteHeader(200)
	w.Write(body)
}

// DecodeStrict разбирает тело: неизвестное поле — ошибка, тело больше
// MaxBody — 413. Возвращает исходные байты: sha256 снимка считается по ним.
func DecodeStrict(w http.ResponseWriter, r *http.Request, target any) ([]byte, bool) {
	raw, err := readBody(r)
	if err != nil {
		WriteError(w, r, ErrBodyTooLarge)
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return nil, false
	}
	return raw, true
}

func readBody(r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, int64(model.MaxBody)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > model.MaxBody {
		return nil, errTooLarge
	}
	return raw, nil
}

// errTooLarge — тело превысило лимит; API отображает в 413.
var errTooLarge = errorString("body too large")

type errorString string

func (e errorString) Error() string { return string(e) }

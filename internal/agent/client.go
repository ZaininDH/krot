package agent

// Транспорт агента: POST на сервер. Агент отвечает Bearer-credential'ом
// (spec §9), читает ответ сервера (error.code + Retry-After) и передаёт
// решение вызывающему: queue снимает только принятое, rate_limited — повтор
// через Retry-After, credential_expired — остановка.

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ZaininDH/krot/internal/model"
)

// Response — разбор ответа сервера. Code непустой, если пришёл error;
// Data — успешное тело.
type Response struct {
	Status     int
	Code       string
	Message    string
	RetryAfter int
	Data       map[string]any
}

// Transport — один POST. Тесты подставляют fake, боевой код — HTTP.
type Transport interface {
	Post(path string, body []byte, cred string) (*Response, error)
}

// ParseResponse — разбор тела ответа. Отдельная функция: ею же проверяются
// ответы в тестах, формат тела задан сервером (api.WriteError/WriteJSON).
func ParseResponse(status int, body []byte, retryAfter string) *Response {
	res := &Response{Status: status}
	if n, err := strconv.Atoi(retryAfter); err == nil {
		res.RetryAfter = n
	}
	var d map[string]any
	if json.Unmarshal(body, &d) != nil {
		return res
	}
	if e, ok := d["error"].(map[string]any); ok {
		res.Code, _ = e["code"].(string)
		res.Message, _ = e["message"].(string)
		return res
	}
	res.Data = d
	return res
}

// HTTPTransport — обычный POST с таймаутом. Ответ читается до 1 MiB: сервер
// отвечает больше только на export, агенту такого ответа нет.
type HTTPTransport struct {
	Base   string
	Client *http.Client
}

func (t *HTTPTransport) Post(path string, body []byte, cred string) (*Response, error) {
	if t.Client == nil {
		t.Client = &http.Client{Timeout: 30 * time.Second}
	}
	url := strings.TrimSuffix(t.Base, "/") + path
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-Id", RequestID())
	if cred != "" {
		req.Header.Set("Authorization", "Bearer "+cred)
	}
	res, err := t.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, model.MaxBody))
	if err != nil {
		return nil, err
	}
	return ParseResponse(res.StatusCode, raw, res.Header.Get("Retry-After")), nil
}

// RequestID — агентный X-Request-Id: по нему найти запись в логах сервера.
func RequestID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "krt-000000"
	}
	return fmt.Sprintf("krt-%x", b[:])
}

// StrFrom — поле ответа как строка; отсутствие даёт пустую.
func StrFrom(data map[string]any, key string) string {
	if data == nil {
		return ""
	}
	if v, ok := data[key].(string); ok {
		return v
	}
	return ""
}

package agent

// Очередь снимков и отправка (spec §6, §7). Снимок собирается, кладётся в
// queue.json, отправляется батчем. Очередь сокращается только тем, что
// сервер принял или никогда не примет; rate_limited и pending очередь не
// трогают. Порядок — по collected_at: «текущее железо» = самый новый снимок.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/ZaininDH/krot/internal/model"
)

// QueueItem — один непринятый снимок. Body — канонические байты тела: по ним
// считается sha256, и сервер разбирает именно их.
type QueueItem struct {
	CollectedAt string          `json:"collected_at"`
	SHA256      string          `json:"sha256"`
	Body        json.RawMessage `json:"body"`
}

// QueueLimit — максимум непринятых событий; QueueTTL — срок хранения (spec §7).
const (
	QueueLimit = 500
	QueueTTL   = 168 * time.Hour
)

func LoadQueue(path string) ([]QueueItem, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var q []QueueItem
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, fmt.Errorf("queue.json не разбирается: %v", err)
	}
	return TrimQueue(q), nil
}

func SaveQueue(path string, q []QueueItem) error {
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// TrimQueue: порядок по collected_at и максимум QueueLimit. При переполнении
// теряются самые старые — новые важнее: они описывают текущее железо.
func TrimQueue(q []QueueItem) []QueueItem {
	sort.Slice(q, func(i, j int) bool { return q[i].CollectedAt < q[j].CollectedAt })
	if len(q) > QueueLimit {
		q = q[len(q)-QueueLimit:]
	}
	return q
}

// ExpireQueue: снимки старше QueueTTL не отправляются — сервер посчитает
// их просроченными, и смысл в них потерян (spec §7).
func ExpireQueue(q []QueueItem, now time.Time) []QueueItem {
	cutoff := now.Add(-QueueTTL)
	var keep []QueueItem
	for _, it := range q {
		at, err := time.Parse(time.RFC3339, it.CollectedAt)
		if err != nil {
			continue
		}
		if at.Before(cutoff) {
			continue
		}
		keep = append(keep, it)
	}
	return keep
}

// ReportBody: тело POST /api/v1/report. Один снимок — reports[] из одного
// элемента: форма одна, сервер принимает оба поля (spec §6).
func ReportBody(st *State, items []QueueItem) ([]byte, error) {
	req := struct {
		AgentUUID string            `json:"agent_uuid"`
		Reports   []json.RawMessage `json:"reports"`
	}{AgentUUID: st.UUID, Reports: []json.RawMessage{}}
	for _, it := range items {
		req.Reports = append(req.Reports, it.Body)
	}
	return json.Marshal(req)
}

// PickBatch: снимки по времени, суммарное тело ≤ limit. Снимок, который сам
// больше limit, в батч не берётся: сервер ответил бы 413. Он пропускается,
// следующие входят в батч — очередь не теряет их из-за одного гиганта.
func PickBatch(st *State, q []QueueItem, limit int) []QueueItem {
	var batch []QueueItem
	for _, it := range q {
		next := append(append([]QueueItem(nil), batch...), it)
		body, err := ReportBody(st, next)
		if err != nil {
			continue
		}
		if len(body) > limit {
			continue
		}
		batch = next
	}
	return batch
}

// ApplyResponse: что снять из очереди и что сказать пользователю.
// ok/duplicate — принято, снимаем; device_blocked — эти снимки не примут
// никогда, снимаем и записываем причину; credential_expired — отправка
// останавливается; pending/rate_limited/unknown_device — очередь ждёт.
func ApplyResponse(sent []QueueItem, res *Response) (left []QueueItem, stop bool, reason string) {
	switch res.Code {
	case "credential_expired":
		return nil, true, fmt.Sprintf("credential отозван (%s): отправка остановлена", res.Message)
	case "device_blocked":
		return nil, false, fmt.Sprintf("device_blocked: %s", res.Message)
	case "device_pending":
		return sent, false, fmt.Sprintf("device_pending: %s", res.Message)
	case "rate_limited":
		return sent, false, fmt.Sprintf("rate_limited: повтор через %d с", res.RetryAfter)
	case "unknown_device":
		return sent, false, fmt.Sprintf("unknown_device: %s", res.Message)
	case "":
		acc := acceptedSet(res.Data)
		var keep []QueueItem
		for _, it := range sent {
			if acc[it.SHA256] {
				continue
			}
			keep = append(keep, it)
		}
		return keep, false, ""
	}
	return sent, false, fmt.Sprintf("%s: %s", res.Code, res.Message)
}

// acceptedSet — sha256 принятых и дубликатов: оба означают «событие обработано»,
// повторная отправка не нужна.
func acceptedSet(data map[string]any) map[string]bool {
	set := map[string]bool{}
	list, ok := data["accepted"].([]any)
	if !ok {
		return set
	}
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		inner, ok := m["accepted"].(map[string]any)
		if !ok {
			continue
		}
		sha, _ := inner["sha256"].(string)
		status, _ := inner["status"].(string)
		if sha != "" && (status == "ok" || status == "duplicate") {
			set[sha] = true
		}
	}
	return set
}

// CollectReport: дамп collector'а → снимок → очередь. collected_at — время
// сбора, не время отправки: очередь из offline-окна отправляется по своим
// временам (spec §6).
func CollectReport(raw []byte, version, collectedAt string, q []QueueItem, st *State) ([]QueueItem, error) {
	s, err := BuildSnapshot(raw, version, collectedAt)
	if err != nil {
		return q, err
	}
	q = append(q, QueueItem{CollectedAt: s.CollectedAt, SHA256: s.SHA256, Body: s.Body})
	return TrimQueue(q), nil
}

// SendReports: один POST батчем; очередь возвращается сокращённой.
// Пустая очередь — запрос не уходит.
func SendReports(tr Transport, st *State, q []QueueItem) ([]QueueItem, *Response, error) {
	batch := PickBatch(st, q, model.MaxBody)
	if len(batch) == 0 {
		return q, nil, nil
	}
	body, err := ReportBody(st, batch)
	if err != nil {
		return q, nil, err
	}
	res, err := tr.Post("/api/v1/report", body, st.Credential)
	if err != nil {
		return q, nil, err
	}
	left, _, _ := ApplyResponse(batch, res)
	// снимаем принятые из полной очереди: в ней могут быть снимки,
	// которые в этот батч не вошли
	kept := ApplyResponseKeep(q, batch, left)
	return kept, res, nil
}

// ApplyResponseKeep: accepted-множество из батча применяется ко всей очереди.
func ApplyResponseKeep(q, batch, left []QueueItem) []QueueItem {
	dropped := map[string]bool{}
	for _, it := range batch {
		dropped[it.SHA256] = true
	}
	for _, it := range left {
		delete(dropped, it.SHA256)
	}
	var keep []QueueItem
	for _, it := range q {
		if dropped[it.SHA256] {
			continue
		}
		keep = append(keep, it)
	}
	return TrimQueue(keep)
}

package agent

// Enroll: машина представляется серверу (spec §7). uuid агент выдаёт сам,
// credential приходит один раз. Повторный enroll известной машины даёт пустой
// credential — сохранённый не меняется (spec §9). Ошибка enroll ничего не
// меняет: uuid сохраняется, следующая попытка — та же установка.

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ZaininDH/krot/internal/model"
)

type enrollReq struct {
	AgentUUID     string            `json:"agent_uuid"`
	Fingerprint   model.Fingerprint `json:"fingerprint"`
	Hostname      string            `json:"hostname"`
	Source        string            `json:"source"`
	RequestedCode string            `json:"requested_code"`
}

// Enroll заполняет состояние (uuid, код, credential, state) и возвращает
// ошибку, если сервер не принял. Вызывающий решает, писать ли на диск:
// в agent.json попадают и принятые значения, и uuid, созданный здесь.
func Enroll(tr Transport, st *State, fp model.Fingerprint, hostname string) error {
	if err := fp.Validate(); err != nil {
		return fmt.Errorf("fingerprint cannot identify the machine: %v", err)
	}
	if st.UUID == "" {
		st.UUID = NewUUID()
	}
	if hostname == "" {
		return fmt.Errorf("hostname пустой: enroll не делается")
	}
	body, err := json.Marshal(enrollReq{
		AgentUUID:     st.UUID,
		Fingerprint:   fp,
		Hostname:      hostname,
		Source:        "agent",
		RequestedCode: "",
	})
	if err != nil {
		return err
	}
	// enroll не требует credential: машина ещё не известна серверу
	res, err := tr.Post("/api/v1/enroll", body, "")
	if err != nil {
		return err
	}
	if res.Status >= 400 {
		return fmt.Errorf("enroll: %s (%s)", res.Code, res.Message)
	}
	if code := StrFrom(res.Data, "device_code"); code != "" {
		st.Code = code
	}
	if cred := StrFrom(res.Data, "credential"); cred != "" {
		st.Credential = cred
	}
	if state := StrFrom(res.Data, "state"); state != "" {
		st.State = state
	}
	st.EnrolledAt = time.Now().UTC().Format(time.RFC3339)
	return nil
}

package agent

// agent.json — идентичность машины на диске (spec §5, §18): uuid, credential,
// код. Его не трогают установка, обновление и миграция; перезаписывается только
// при enroll. Запись атомарная: temp + rename, чтобы перезагрузка не оставила
// полфайла.

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
)

type State struct {
	UUID       string `json:"uuid"`
	Credential string `json:"credential"`
	Code       string `json:"code"`
	State      string `json:"state"`
	EnrolledAt string `json:"enrolled_at"`
}

// NewUUID — uuid v4: агент выдаёт сам, сервер его не выдаёт (spec §7).
func NewUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40 // версия 4
	b[8] = (b[8] & 0x3f) | 0x80 // вариант RFC 4122
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// LoadState: файла нет — ошибка, вызывающий создаёт состояние. Битый файл
// тоже ошибка: агент не начинает новую «машину» из повреждённой записи.
func LoadState(path string) (*State, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("agent.json не разбирается: %v", err)
	}
	return &st, nil
}

func SaveState(path string, st *State) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

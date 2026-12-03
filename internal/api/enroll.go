package api

import (
	"encoding/json"
	"net/http"

	"github.com/ZaininDH/krot/internal/codes"
	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
)

// enrollBody — тело POST /api/v1/enroll (spec §7). Поля обязательны: агент
// не может enrollить «половину» машины.
type enrollBody struct {
	AgentUUID     string            `json:"agent_uuid"`
	Fingerprint   model.Fingerprint `json:"fingerprint"`
	Hostname      string            `json:"hostname"`
	Source        string            `json:"source"`
	RequestedCode string            `json:"requested_code"`
}

// enroll выдаёт credential один раз. Повторный enroll известной машины
// (по отпечатку железа) credential не выдаёт (spec §9): украденный ключ
// нельзя обменять на новый.
func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	raw, ok := DecodeStrict(w, r, &enrollBody{})
	if !ok {
		return
	}
	var b enrollBody
	if err := json.Unmarshal(raw, &b); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	if b.AgentUUID == "" || b.Hostname == "" {
		WriteError(w, r, ErrInvalidJSON.WithMessage("agent_uuid и hostname обязательны"))
		return
	}
	if b.Source != "agent" && b.Source != "manual" {
		WriteError(w, r, ErrInvalidJSON.WithMessage("source: agent или manual"))
		return
	}
	if err := b.Fingerprint.Validate(); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage("отпечаток железа не опознаёт машину"))
		return
	}
	canonical := b.Fingerprint.Canonical()
	hash := b.Fingerprint.Hash()

	// известная машина: обновляем отпечаток; credential активный не выдаём
	// заново, после отзыва оператор выдаёт новый (переустановка агента)
	if dev, found, err := s.st.DeviceByFingerprintHash(hash); err == nil && found {
		if dev.State == "blocked" {
			WriteError(w, r, ErrDeviceBlocked.WithMessage(dev.BlockReason))
			return
		}
		if err := s.st.AddFingerprint(dev.ID, canonical, hash); err != nil {
			WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
			return
		}
		s.knownDevice(w, r, dev, b)
		return
	}

	// тот же agent_uuid — это та же установка, а не новая машина
	if dev, err := s.st.DeviceByAgentUUID(b.AgentUUID); err == nil {
		if dev.State == "blocked" {
			WriteError(w, r, ErrDeviceBlocked.WithMessage(dev.BlockReason))
			return
		}
		s.knownDevice(w, r, dev, b)
		return
	}

	code := b.RequestedCode
	if code == "" {
		taken, err := s.st.AllCodes()
		if err != nil {
			WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
			return
		}
		// коды, читающиеся как опечатка занятых, резервируются и не выдаются
		code = codes.Generate(codes.NewReserve(taken))
	}
	if !codes.Valid(code) {
		WriteError(w, r, ErrInvalidJSON.WithMessage("requested_code не проходит формат KR-XXXX"))
		return
	}

	keyID, secret := codes.KeyID(), codes.KeySecret()
	at := nowUTC()
	dev, err := s.st.NewDevice(store.Device{
		AgentUUID: b.AgentUUID, Source: b.Source, State: "pending",
		Code: code, Hostname: b.Hostname, CreatedAt: at,
	})
	if err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	if err := s.st.AddFingerprint(dev.ID, canonical, hash); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	if err := s.st.AddCredential(store.Credential{
		KeyID: keyID, SecretHash: store.HashSecret(secret), DeviceID: dev.ID, IssuedAt: at,
	}); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	if err := s.st.AppendEvent(store.Event{Type: "enroll", DeviceID: dev.ID, Actor: "agent",
		Payload: simpleJSON(map[string]any{"hostname": b.Hostname, "code": code}), At: at}); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	WriteJSON(w, r, map[string]any{
		"device_code": code,
		"credential":  codes.Format(keyID, secret),
		"state":       dev.State,
	})
}

// knownDevice: машина известна. Активный credential не выдаётся повторно —
// украденный ключ нельзя обменять на новый (spec §9). Когда оператор отозвал
// credential, переустановка агента получает новый: отзыв — решение человека в
// панели, и старый ключ после него мёртв. Новый agent_uuid записывается:
// переустановка агента выдаёт uuid заново.
func (s *Server) knownDevice(w http.ResponseWriter, r *http.Request, dev store.Device, b enrollBody) {
	_, err := s.st.CredentialByDevice(dev.ID)
	if err == nil {
		WriteJSON(w, r, map[string]any{"device_code": dev.Code, "credential": "", "state": dev.State})
		return
	}
	if err != store.ErrNotFound {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	keyID, secret := codes.KeyID(), codes.KeySecret()
	at := nowUTC()
	if err := s.st.AddCredential(store.Credential{
		KeyID: keyID, SecretHash: store.HashSecret(secret), DeviceID: dev.ID, IssuedAt: at,
	}); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	if b.AgentUUID != dev.AgentUUID {
		if err := s.st.SetAgentUUID(dev.ID, b.AgentUUID); err != nil {
			WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
			return
		}
	}
	if err := s.st.AppendEvent(store.Event{Type: "credential_reissued", DeviceID: dev.ID, Actor: "agent",
		Payload: simpleJSON(map[string]any{"key_id": keyID}), At: at}); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	WriteJSON(w, r, map[string]any{
		"device_code": dev.Code,
		"credential":  codes.Format(keyID, secret),
		"state":       dev.State,
	})
}

func simpleJSON(m any) string {
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

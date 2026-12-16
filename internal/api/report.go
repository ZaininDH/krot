package api

import (
	"encoding/json"
	"net/http"
	"sort"

	"github.com/ZaininDH/krot/internal/model"
	"github.com/ZaininDH/krot/internal/store"
)

// sortSnapshots — порядок по collected_at: очередь из offline-окна
// arrives in any order, «текущее железо» = самый новый снимок.
func sortSnapshots(sp []*model.Snapshot) {
	sort.Slice(sp, func(i, j int) bool { return sp[i].CollectedAt < sp[j].CollectedAt })
}

// reportReq — тело POST /api/v1/report: один снимок или очередь (spec §6).
// Оба поля обязательны: отсутствие обоих — 400.
type reportReq struct {
	AgentUUID string            `json:"agent_uuid"`
	Report    json.RawMessage   `json:"report"`
	Reports   []json.RawMessage `json:"reports"`
}

// report принимает снимки от одобренного устройства. Доставка подтверждается
// поштучно: принятое событие не перевешивается, повтор даёт
// {"accepted":"duplicate"} (spec §7).
func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	raw, ok := DecodeStrict(w, r, &reportReq{})
	if !ok {
		return
	}
	var b reportReq
	if err := json.Unmarshal(raw, &b); err != nil {
		WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
		return
	}
	items := b.Reports
	if len(b.Report) > 0 && string(b.Report) != "null" {
		items = append(items, b.Report)
	}
	if len(items) == 0 {
		WriteError(w, r, ErrInvalidJSON.WithMessage("report или reports обязательны"))
		return
	}
	dev := DeviceFrom(r)
	ip := ClientIP(r)
	// credential привязан к агенту: репорт от чужой установки (клонированная
	// машина с украденным agent.json) не пишется в устройство жертвы (spec §9)
	if b.AgentUUID == "" {
		WriteError(w, r, ErrInvalidJSON.WithMessage("agent_uuid обязателен"))
		return
	}
	if b.AgentUUID != dev.AgentUUID {
		WriteError(w, r, ErrCredentialMismatch.WithMessage("credential устройства "+dev.Code))
		return
	}

	// порядок по collected_at: очередь из offline-окна приходит вперемешку,
	// «текущее железо» считается по самомужнему снимку
	snapshots := make([]*model.Snapshot, 0, len(items))
	for _, item := range items {
		sp, err := model.DecodeSnapshot(item)
		if err != nil {
			if err == model.ErrTooLarge {
				WriteError(w, r, ErrBodyTooLarge)
				return
			}
			WriteError(w, r, ErrInvalidJSON.WithMessage(err.Error()))
			return
		}
		snapshots = append(snapshots, sp)
	}
	sortSnapshots(snapshots)

	accepted := []map[string]map[string]string{}
	for _, sp := range snapshots {
		res, err := s.accept(dev, sp, ip)
		if err != nil {
			WriteError(w, r, toAPI(err))
			return
		}
		accepted = append(accepted, res)
	}
	// state отдаётся вместе с принятым: лоток показывает «ожидает одобрения»,
	// пока оператор не одобрил. agent.json при этом не трогается (spec §18).
	// Конфигурация приходит агенту с каждым репортом (план переезда
	// 2026-12-16): интервал, модули и канал применяются без перезапуска.
	resp := map[string]any{"accepted": accepted, "state": dev.State}
	if _, body, _, err := s.st.ConfigState(); err == nil && len(body) > 0 {
		var doc ConfigDoc
		if json.Unmarshal(body, &doc) == nil {
			resp["config"] = doc
		}
	}
	WriteJSON(w, r, resp)
}

// accept принимает один снимок: дедуп, железо, время репорта, гео, событие.
func (s *Server) accept(dev store.Device, sp *model.Snapshot, ip string) (map[string]map[string]string, error) {
	// предыдущий снимок нужен для diff — читаем до записи нового
	prev, _ := s.st.ListSnapshots(dev.ID, 1)
	new, err := s.st.AddSnapshot(store.Snapshot{
		DeviceID: dev.ID, CollectedAt: sp.CollectedAt, SHA256: sp.SHA256,
		Payload: sp.Payload, AcceptedAt: nowUTC(),
	})
	if err != nil {
		return nil, toAPI(err)
	}
	if !new {
		return map[string]map[string]string{"accepted": {"status": "duplicate", "sha256": sp.SHA256}}, nil
	}
	for _, mod := range model.Modules {
		if body, ok := sp.ModuleBody(mod); ok {
			if err := s.st.SetHardwareModule(dev.ID, mod, body); err != nil {
				return nil, toAPI(err)
			}
		}
	}
	if err := s.st.UpdateReport(dev.ID, sp.CollectedAt, ip, sp.Base.Hostname); err != nil {
		return nil, toAPI(err)
	}
	// гео: город наблюдения; событие о выходе за базовую линию
	if s.geo != nil {
		if city, ok := s.geo.City(ip); ok && city != "" {
			// базовая линия читается до записи наблюдения: этот репорт не
			// должен входить в «где машину видели раньше»
			baseline, _ := s.st.LastGeoCities(dev.ID, 5)
			if err := s.st.SetDeviceGeo(dev.ID, ip, city); err != nil {
				return nil, toAPI(err)
			}
			if len(baseline) > 0 && !contains(baseline, city) {
				if err := s.st.AppendEvent(store.Event{Type: "machine_left_office", DeviceID: dev.ID,
					Actor: "system", Payload: simpleJSON(map[string]any{"city": city, "baseline": baseline}),
					At: sp.CollectedAt}); err != nil {
					return nil, toAPI(err)
				}
			}
		}
	}
	// hardware_changed: только если состав железа изменился
	if len(prev) > 0 {
		prevRaw, err := model.Gunzip(prev[0].Payload)
		if err == nil {
			changes := model.Diff(prevRaw, sp.Body)
			if len(changes) > 0 {
				if err := s.st.AppendEvent(store.Event{Type: "hardware_changed", DeviceID: dev.ID,
					Actor: "agent", Payload: simpleJSON(map[string]any{"changes": changes}), At: sp.CollectedAt}); err != nil {
					return nil, toAPI(err)
				}
			}
		}
	}
	return map[string]map[string]string{"accepted": {"status": "ok", "sha256": sp.SHA256}}, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

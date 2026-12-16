package api

import (
	"net/http"
	"strconv"

	"github.com/ZaininDH/krot/internal/store"
)

// Группы устройств: ручной справочник с названием и описанием. Удаление
// расцепляет машины (group_id = 0); назначение — отдельный маршрут на устройстве.

func (s *Server) groups(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListGroups()
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, map[string]any{"groups": list})
}

func (s *Server) addGroup(w http.ResponseWriter, r *http.Request) {
	var g store.DeviceGroup
	if !s.body(w, r, &g) {
		return
	}
	g.ID = 0
	created, err := s.st.AddGroup(g)
	if err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "group_added", Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"name": created.Name})})
	WriteJSON(w, r, created)
}

func (s *Server) updateGroup(w http.ResponseWriter, r *http.Request) {
	var g store.DeviceGroup
	if !s.body(w, r, &g) {
		return
	}
	g.ID, _ = strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.st.UpdateGroup(g); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	WriteJSON(w, r, g)
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		WriteError(w, r, ErrFieldValidation.WithMessage("id — число"))
		return
	}
	if err := s.st.DeleteGroup(id); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	s.event(w, r, store.Event{Type: "group_removed", Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]int64{"group_id": id})})
	WriteJSON(w, r, map[string]bool{"ok": true})
}

// setDeviceGroup: тело {"group_id": N}, 0 снимает группу.
func (s *Server) setDeviceGroup(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.deviceByCode(w, r)
	if !ok {
		return
	}
	var body struct {
		GroupID int64 `json:"group_id"`
	}
	if !s.body(w, r, &body) {
		return
	}
	if err := s.st.SetDeviceGroup(dev.ID, body.GroupID); err != nil {
		WriteError(w, r, toAPI(err))
		return
	}
	name := "без группы"
	if body.GroupID != 0 {
		for _, g := range mustGroups(s) {
			if g.ID == body.GroupID {
				name = g.Name
			}
		}
	}
	s.event(w, r, store.Event{Type: "device_group_set", DeviceID: dev.ID, Actor: UserFrom(r).Login,
		Payload: simpleJSON(map[string]string{"code": dev.Code, "group": name})})
	WriteJSON(w, r, map[string]any{"code": dev.Code, "group_id": body.GroupID})
}

func mustGroups(s *Server) []store.DeviceGroup {
	list, err := s.st.ListGroups()
	if err != nil {
		return nil
	}
	return list
}

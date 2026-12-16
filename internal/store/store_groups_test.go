package store

import (
	"errors"
	"testing"
)

func TestGroupCRUD(t *testing.T) {
	s := openTemp(t)
	g1, err := s.AddGroup(DeviceGroup{Name: "Офис МСК", Description: "столица"})
	if err != nil {
		t.Fatal(err)
	}
	if g1.ID == 0 || g1.Position == 0 {
		t.Fatalf("новая группа без id и позиции: %+v", g1)
	}
	g2, err := s.AddGroup(DeviceGroup{Name: "Дом"})
	if err != nil {
		t.Fatal(err)
	}
	if g2.Position <= g1.Position {
		t.Fatalf("позиции не растут: %+v после %+v", g2, g1)
	}
	if _, err := s.AddGroup(DeviceGroup{Name: ""}); err == nil {
		t.Fatal("пустое имя должно отклоняться")
	}
	if _, err := s.AddGroup(DeviceGroup{Name: "Офис МСК"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("дубликат имени: %v", err)
	}

	g1.Description = "главный офис"
	g1.Name = "Офис Москва"
	if err := s.UpdateGroup(g1); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListGroups()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("ожидалось 2 группы, получено %d", len(list))
	}
	if list[0].Name != "Офис Москва" || list[0].Description != "главный офис" {
		t.Fatalf("обновление не применилось: %+v", list[0])
	}
	if list[1].Name != "Дом" {
		t.Fatalf("порядок по position сломался: %+v", list)
	}

	// перестановка: меняем позиции у двух групп
	list[0].Position, list[1].Position = list[1].Position, list[0].Position
	if err := s.UpdateGroup(list[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateGroup(list[1]); err != nil {
		t.Fatal(err)
	}
	list, _ = s.ListGroups()
	if list[0].Name != "Дом" || list[1].Name != "Офис Москва" {
		t.Fatalf("перестановка не сработала: %+v", list)
	}

	if err := s.DeleteGroup(list[0].ID); err != nil {
		t.Fatal(err)
	}
	list, _ = s.ListGroups()
	if len(list) != 1 {
		t.Fatalf("удаление не сработало: %d групп", len(list))
	}
}

func TestSetDeviceGroup(t *testing.T) {
	s := openTemp(t)
	g, err := s.AddGroup(DeviceGroup{Name: "удалёнка"})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-GR01"})
	if d.GroupID != 0 {
		t.Fatalf("у новой машины group_id должен быть 0, получено %d", d.GroupID)
	}
	if err := s.SetDeviceGroup(d.ID, g.ID); err != nil {
		t.Fatal(err)
	}
	d, err = s.DeviceByID(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.GroupID != g.ID {
		t.Fatalf("группа не назначилась: %+v", d)
	}
	list, _, err := s.ListDevices(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].GroupID != g.ID {
		t.Fatalf("ListDevices не отдал group_id: %+v", list)
	}
	if err := s.SetDeviceGroup(d.ID, 0); err != nil {
		t.Fatal(err)
	}
	d, _ = s.DeviceByID(d.ID)
	if d.GroupID != 0 {
		t.Fatalf("группа не снялась: %+v", d)
	}
}

func TestDeleteGroupUnlinks(t *testing.T) {
	s := openTemp(t)
	g, _ := s.AddGroup(DeviceGroup{Name: "Офис ВЛГ"})
	d1, _ := s.NewDevice(Device{AgentUUID: "u1", Source: "agent", Code: "KR-GR02"})
	d2, _ := s.NewDevice(Device{AgentUUID: "u2", Source: "agent", Code: "KR-GR03"})
	for _, d := range []Device{d1, d2} {
		if err := s.SetDeviceGroup(d.ID, g.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteGroup(g.ID); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"KR-GR02", "KR-GR03"} {
		d, err := s.DeviceByCode(code)
		if err != nil {
			t.Fatalf("машина %s пропала после удаления группы: %v", code, err)
		}
		if d.GroupID != 0 {
			t.Fatalf("у %s group_id не обнулился: %+v", code, d)
		}
	}
}

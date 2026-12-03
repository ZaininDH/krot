package agent

import "testing"

func TestTrayEventMask(t *testing.T) {
	// 0x10202: значок id 1, событие WM_LBUTTONUP
	if ev := TrayEvent(0x10202); ev != 0x0202 {
		t.Fatalf("событие: %#x, нужно 0x202", ev)
	}
	if id := TrayIconID(0x10202); id != 1 {
		t.Fatalf("id значка: %d, нужно 1", id)
	}
	// событие без старшего слова читается как есть
	if TrayEvent(0x204) != 0x204 || TrayIconID(0x204) != 0 {
		t.Fatalf("старшее слово съело событие: %#x", TrayEvent(0x204))
	}
	// 0x10407 — наводка (WM_MOUSEHOVER): не клик, меню не открывать
	if TrayEvent(0x10407) == 0x204 {
		t.Fatalf("наводка не должна читаться как правый клик")
	}
}

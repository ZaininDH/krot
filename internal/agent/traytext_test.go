package agent

import "testing"

func TestTrayTooltip(t *testing.T) {
	st := &Status{Code: "KR-DPNW", Version: "1.0.30", State: "active",
		Result: ResultOK, LastReport: "2026-12-03T08:44:51Z"}
	got := TrayTooltip(st)
	if got == "" {
		t.Fatal("пустая подсказка")
	}
	if len(got) > 127 {
		t.Fatalf("подсказка не влезает в буфер значка: %d символов", len(got))
	}
	for _, want := range []string{"KR-DPNW", "агент 1.0.30", "активна"} {
		if !contains(got, want) {
			t.Fatalf("в подсказке нет %q: %q", want, got)
		}
	}
	if contains(got, "репорт") {
		t.Fatalf("рапорт показан в подсказке: %q", got)
	}
	if TrayTooltip(&Status{}) != "krot: регистрация на сервере…" {
		t.Fatal("машина без кода показана кодом")
	}
	if !contains(TrayTooltip(&Status{Code: "KR-1", Version: "1.0.0", Result: ResultError, Reason: "collector: нет сети"}), "collector") {
		t.Fatal("причина отказа потеряна")
	}
}

// сводка кладется построчно: пункт меню не переносится, и Windows рисует одну
// строку на пункт
func TestTrayMenuLines(t *testing.T) {
	lines := TrayMenuLines(&Status{Code: "KR-DPNW", Version: "1.0.30", State: "active", Result: ResultOK})
	if len(lines) != 3 {
		t.Fatalf("строк: %d (%q), нужно 3", len(lines), lines)
	}
	if lines[0] != "машина KR-DPNW" {
		t.Fatalf("первая строка: %q", lines[0])
	}
	if lines[1] != "агент 1.0.30" {
		t.Fatalf("вторая строка: %q", lines[1])
	}
	if lines[2] != "активна" {
		t.Fatalf("третья строка: %q", lines[2])
	}
	for _, l := range lines {
		if contains(l, "репорт") {
			t.Fatalf("рапорт показан в меню: %q", l)
		}
	}
	// состояние pending названо, версия есть всегда
	got := TrayMenuLines(&Status{Code: "KR-2", Version: "1.0.30", State: "pending"})
	if !contains(got[2], "ожидает одобрения") {
		t.Fatalf("pending не назван: %q", got)
	}
	if len(TrayMenuLines(&Status{})) != 1 {
		t.Fatal("машина без кода показана кодом")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

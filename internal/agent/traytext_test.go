package agent

import "testing"

func TestTrayTooltip(t *testing.T) {
	st := &Status{Code: "KR-DPNW", Version: "1.0.27", State: "active",
		Result: ResultOK, LastReport: "2026-12-03T08:01:49Z"}
	got := TrayTooltip(st)
	if got == "" {
		t.Fatal("пустая подсказка")
	}
	if len(got) > 127 {
		t.Fatalf("подсказка не влезает в буфер значка: %d символов", len(got))
	}
	for _, want := range []string{"KR-DPNW", "1.0.27", "репорт принят"} {
		if !contains(got, want) {
			t.Fatalf("в подсказке нет %q: %q", want, got)
		}
	}
	if TrayTooltip(&Status{}) != "krot: регистрация на сервере…" {
		t.Fatal("машина без кода показана кодом")
	}
	if !contains(TrayTooltip(&Status{Code: "KR-1", Version: "1.0.0", Result: ResultError, Reason: "collector: нет сети"}), "collector") {
		t.Fatal("причина отказа потеряна")
	}
}

func TestTrayMenuLine(t *testing.T) {
	st := &Status{Code: "KR-DPNW", Version: "1.0.27", State: "active", Result: ResultOK}
	line := TrayMenuLine(st)
	for _, want := range []string{"KR-DPNW", "агент 1.0.27", "активна"} {
		if !contains(line, want) {
			t.Fatalf("в строке меню нет %q: %q", want, line)
		}
	}
	if !contains(TrayMenuLine(&Status{Code: "KR-2", Version: "1.0.27", State: "pending"}), "ожидает одобрения") {
		t.Fatal("состояние pending не названо")
	}
	if TrayMenuLine(&Status{}) != "регистрация на сервере…" {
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

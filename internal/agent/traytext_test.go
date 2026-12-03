package agent

import (
	"testing"
	"time"
)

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

// Всплывающее окно лоток рисует сам (нативное меню Windows перекрасить нельзя).
// Текст собирается здесь: он читается и тестируется на любой платформе.
func TestTrayPopupHead(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	st := &Status{Code: "KR-DPNW", Version: "1.0.36", State: "active",
		Result: ResultOK, LastReport: "2026-12-03T11:48:00Z"}
	if TrayPopupCode(st) != "KR-DPNW" {
		t.Fatalf("код машины: %q", TrayPopupCode(st))
	}
	meta := TrayPopupMeta(st, now)
	if len(meta) != 3 {
		t.Fatalf("строк сводки: %d (%q)", len(meta), meta)
	}
	if meta[0] != "агент 1.0.36" || meta[1] != "активна" {
		t.Fatalf("сводка: %q", meta)
	}
	if meta[2] != "репорт 12 мин назад" {
		t.Fatalf("последний репорт: %q", meta[2])
	}
	// машина без кода: одна строка, кода нет
	if got := TrayPopupMeta(&Status{}, now); len(got) != 1 || !contains(got[0], "регистрация") {
		t.Fatalf("машина без кода: %q", got)
	}
	if TrayPopupCode(&Status{}) != "" {
		t.Fatal("код показан у машины без кода")
	}
}

func TestReportAgo(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		last string
		want string
	}{
		{"", "репорт не приходил"},
		{"2026-12-03T11:59:40Z", "репорт только что"},
		{"2026-12-03T11:48:00Z", "репорт 12 мин назад"},
		{"2026-12-03T09:00:00Z", "репорт 3 ч назад"},
		{"2026-11-30T12:00:00Z", "репорт 3 д назад"},
		{"2026-12-03T12:05:00Z", "репорт только что"}, // репорт из будущего: не отрицательный интервал
		{"не время", "репорт не приходил"},
	}
	for _, c := range cases {
		st := &Status{Code: "KR-X", LastReport: c.last}
		if got := ReportAgo(st, now); got != c.want {
			t.Fatalf("last %q: %q, нужно %q", c.last, got, c.want)
		}
	}
}

func TestTrayActions(t *testing.T) {
	want := []TrayAction{
		{Key: "update", Label: "Обновить агент"},
		{Key: "send", Label: "Отправить сейчас"},
		{Key: "panel", Label: "Открыть панель"},
		{Key: "exit", Label: "Выход"},
	}
	got := TrayActions(&Status{Code: "KR-DPNW", State: "active"})
	if len(got) != len(want) {
		t.Fatalf("действий: %d (%q)", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("действие %d: %+v, нужно %+v", i, got[i], want[i])
		}
	}
	// порядок действий не зависит от состояния машины
	for _, st := range []*Status{{State: "pending"}, {State: "blocked"}, {Result: ResultError}} {
		if len(TrayActions(st)) != 4 {
			t.Fatalf("действия пропали при состоянии %+v", st)
		}
	}
}

func TestSplitTrayLineAccent(t *testing.T) {
	cases := []struct {
		text, label, value string
	}{
		{"машина KR-DPNW", "машина", "KR-DPNW"},
		{"агент 1.0.53", "агент", "1.0.53"},
		{"регистрация на сервере…", "регистрация", "на сервере…"},
		{"выход из строя", "выход", "из строя"},
		{"KR-DPNW", "", "KR-DPNW"},
		{"", "", ""},
	}
	for _, c := range cases {
		label, value := SplitTrayLine(c.text)
		if label != c.label || value != c.value {
			t.Errorf("строка %q: подпись %q значение %q, надо %q %q", c.text, label, value, c.label, c.value)
		}
	}
}

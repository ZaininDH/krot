package model

import (
	"strings"
	"testing"
)

func TestValidateFieldValue(t *testing.T) {
	opts := strings.Split("в работе\nв складе\nв ремонте\nсписано", "\n")
	cases := []struct {
		ftype, value string
		ok           bool
	}{
		{"text", "ok", true},
		{"text", "", true}, // пустое значение — валидное пустое (spec §18)
		{"text", strings.Repeat("a", 600), false},
		{"text", "Инвентарный № 42 — офис 1", true},
		{"number", "42", true},
		{"number", "42.5", true},
		{"number", "-3", true},
		{"number", "", true},
		{"number", "abc", false},
		{"number", "NaN", false},
		{"number", "Inf", false},
		{"bool", "true", true},
		{"bool", "false", true},
		{"bool", "", true},
		{"bool", "да", false},
		{"bool", "TRUE", false},
		{"date", "2026-12-02", true},
		{"date", "2026-02-29", false},
		{"date", "2026-12-2", false},
		{"date", "", true},
		{"select", "в складе", true},
		{"select", "цвет", false},
		{"select", "", true},
		{"person", "12", true},
		{"person", "0", false},
		{"person", "abc", false},
		{"location", "7", true},
		{"location", "", true},
		{"location", "-1", false},
	}
	for _, c := range cases {
		err := ValidateFieldValue(c.ftype, c.value, opts)
		if c.ok != (err == nil) {
			t.Fatalf("%s %q: err=%v", c.ftype, c.value, err)
		}
	}
	if err := ValidateFieldValue("widget", "x", opts); err == nil {
		t.Fatal("unknown field type accepted")
	}
}

func TestNormalizeNumber(t *testing.T) {
	// 42 и 42.0 — одно значение; сравнение в diff и поиск не должны
	// различать их.
	if NormalizeNumber("42") != NormalizeNumber("42.0") {
		t.Fatalf("42 vs 42.0: %q %q", NormalizeNumber("42"), NormalizeNumber("42.0"))
	}
	if NormalizeNumber("abc") != "" {
		t.Fatal("bad number normalized")
	}
}

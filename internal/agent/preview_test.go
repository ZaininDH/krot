package agent

import "testing"

// Снимок рисует лоток в сеансе пользователя; режим и путь приходят текстом
// флага. Текст пишется службой, которая не знает, какой агент читает флаг,
// поэтому разбор не должен падать на старом формате (текст без режима).
func TestParsePreviewFlagModes(t *testing.T) {
	cases := []struct {
		text string
		mode string
		out  string
	}{
		{"menu C:\\ProgramData\\krot\\popup.png", "menu", `C:\ProgramData\krot\popup.png`},
		{"popup C:\\dir\\p.png", "popup", `C:\dir\p.png`},
		{"menu", "menu", ""},
		{"C:\\dir\\p.png", "popup", `C:\dir\p.png`},
		{"", "popup", ""},
		{"меню C:\\p.png", "popup", `меню C:\p.png`},
		{"menu C:\\Program Files\\krot\\p.png", "menu", `C:\Program Files\krot\p.png`},
	}
	for _, c := range cases {
		mode, out := ParsePreviewFlag(c.text)
		if mode != c.mode || out != c.out {
			t.Errorf("флаг %q: режим %q путь %q, надо %q %q", c.text, mode, out, c.mode, c.out)
		}
	}
}

func TestPreviewFlagTextRoundTrip(t *testing.T) {
	mode, out := ParsePreviewFlag(PreviewFlagText("menu", `C:\ProgramData\krot\popup.png`))
	if mode != "menu" || out != `C:\ProgramData\krot\popup.png` {
		t.Errorf("круг: режим %q путь %q", mode, out)
	}
}

package agent

// Текст лотка (spec §5): подсказка и строки меню собираются из status.json,
// который пишет служба. Функции перенесены сюда, потому что лоток — Windows-only
// код без тестов, а текст читается на любой платформе.

import (
	"fmt"
	"strings"
	"time"

	"github.com/ZaininDH/krot/internal/codes"
)

// TrayAction — строка действия во всплывающем окне лотка. Key стабилен: по нему
// лоток узнаёт выбранное действие, текст меняется без правки кода лотка.
type TrayAction struct {
	Key   string
	Label string
}

// TrayActions: действия лоток показывает в этом порядке; «Выход» последним,
// он реже нужна и зрительно тише.
func TrayActions(st *Status) []TrayAction {
	return []TrayAction{
		{Key: "update", Label: "Обновить агент"},
		{Key: "send", Label: "Отправить сейчас"},
		{Key: "panel", Label: "Открыть панель"},
		{Key: "exit", Label: "Выход"},
	}
}

// IsMachineCode: код машины словами: KR- и четыре символа алфавита кодов.
// Лоток красит код акцентом, и ему нужно отличить код от любой другой строки
func IsMachineCode(text string) bool {
	if len(text) != 7 || !strings.HasPrefix(text, "KR-") {
		return false
	}
	for _, r := range text[3:] {
		if !strings.ContainsRune(codes.Alphabet, r) {
			return false
		}
	}
	return true
}

// SplitTrayLine: строка сводки на подпись и значение. Код машины пишется
// акцентом, подпись — обычным цветом: в лотке оператор читает код, и он должен
// выделяться один. Строка без пробела («регистрация на сервере…») — значение
// целиком, подписи нет
func SplitTrayLine(text string) (label, value string) {
	i := strings.Index(text, " ")
	if i < 0 {
		return "", text
	}
	return text[:i], text[i+1:]
}

// TrayPopupCode: код машины — единственное, что оператор читает в лотке.
func TrayPopupCode(st *Status) string { return st.Code }

// resultWord: отказ сервера словами. Пусто — результат нормальный.
func resultWord(st *Status) string {
	switch st.Result {
	case ResultBlocked:
		return "машина заблокирована"
	case ResultRevoked:
		return "credential отозван"
	case ResultLimited:
		return "лимит запросов"
	case ResultUnknown:
		return "сервер не знает машину"
	case ResultError:
		return st.Reason
	}
	return ""
}

// TrayPopupMeta: сводка под кодом машины: версия, состояние, отказ сервера
// (если есть), время последнего репорта. Отказ отдельной строкой: причину видно
// на рабочем столе, без открытия панели.
func TrayPopupMeta(st *Status, now time.Time) []string {
	if st.Code == "" {
		return []string{"регистрация на сервере…"}
	}
	lines := []string{}
	if st.Version != "" {
		lines = append(lines, "агент "+st.Version)
	}
	if w := stateWord(st.State); w != "" {
		lines = append(lines, w)
	}
	if r := resultWord(st); r != "" {
		lines = append(lines, r)
	}
	lines = append(lines, ReportAgo(st, now))
	return lines
}

// ReportAgo: последний репорт словами. Точное время оператору не нужно —
// ему важно, живая ли машина.
func ReportAgo(st *Status, now time.Time) string {
	if st.LastReport == "" {
		return "репорт не приходил"
	}
	t, err := time.Parse(time.RFC3339, st.LastReport)
	if err != nil {
		return "репорт не приходил"
	}
	d := now.Sub(t)
	if d < 90*time.Second {
		return "репорт только что"
	}
	if d < time.Hour {
		return fmt.Sprintf("репорт %d мин назад", int(d.Minutes()))
	}
	if d < 48*time.Hour {
		return fmt.Sprintf("репорт %d ч назад", int(d.Hours()))
	}
	return fmt.Sprintf("репорт %d д назад", int(d.Hours()/24))
}

// stateWord: состояние одобрения по-русски, для лотка.
func stateWord(state string) string {
	switch state {
	case "pending":
		return "ожидает одобрения"
	case "active":
		return "активна"
	case "blocked":
		return "заблокирована"
	case "revoked":
		return "credential отозван"
	}
	return ""
}

// TrayTooltip: подсказка при наведении. Текст ограничен Windows (127 символов):
// код, версия агента, состояние. Время последнего репорта не показываем —
// оператору оно в лотке не нужно.
func TrayTooltip(st *Status) string {
	if st.Code == "" {
		return "krot: регистрация на сервере…"
	}
	head := "krot " + st.Code + " · агент " + st.Version
	if r := resultWord(st); r != "" {
		return head + " · " + r
	}
	if w := stateWord(st.State); w != "" {
		return head + " · " + w
	}
	return head
}

// TrayMenuLines: сводка машины в меню лотка — код, версия агента, состояние.
// Каждую строку кладём отдельным отключённым пунктом: пункт меню не переносится,
// и перенос строки внутри пункта Windows не рисует. Рапорт не показываем.
func TrayMenuLines(st *Status) []string {
	if st.Code == "" {
		return []string{"регистрация на сервере…"}
	}
	lines := []string{"машина " + st.Code}
	if st.Version != "" {
		lines = append(lines, "агент " + st.Version)
	}
	if w := stateWord(st.State); w != "" {
		lines = append(lines, w)
	}
	return lines
}

package agent

// Текст лотка (spec §5): подсказка и строки меню собираются из status.json,
// который пишет служба. Функции перенесены сюда, потому что лоток — Windows-only
// код без тестов, а текст читается на любой платформе.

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
	switch st.Result {
	case ResultBlocked:
		return head + " · машина заблокирована"
	case ResultRevoked:
		return head + " · credential отозван"
	case ResultLimited:
		return head + " · лимит запросов"
	case ResultUnknown:
		return head + " · сервер не знает машину"
	case ResultError:
		if st.Reason != "" {
			return head + " · " + st.Reason
		}
		return head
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

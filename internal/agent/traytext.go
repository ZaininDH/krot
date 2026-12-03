package agent

// Текст лотка (spec §5): подсказка и строка меню собираются из status.json,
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

// TrayTooltip: подсказка при наведении. Текст ограничен Windows (127 символов),
// поэтому код, версия и чем кончился последний репорт.
func TrayTooltip(st *Status) string {
	if st.Code == "" {
		return "krot: регистрация на сервере…"
	}
	head := "krot " + st.Code + " · агент " + st.Version
	switch st.Result {
	case ResultOK:
		return head + " · репорт принят " + st.LastReport
	case ResultPending:
		return head + " · ожидает одобрения"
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
	return head
}

// TrayMenuLine: верхняя строка меню — машиночитаемая сводка: код, версия,
// состояние. Строка отключена (её нельзя выбрать), выбор делается ниже.
func TrayMenuLine(st *Status) string {
	if st.Code == "" {
		return "регистрация на сервере…"
	}
	line := st.Code + " · агент " + st.Version
	if w := stateWord(st.State); w != "" {
		line += " · " + w
	}
	switch st.Result {
	case ResultError:
		if st.Reason != "" {
			line += " · " + st.Reason
		}
	case ResultOK:
		if st.LastReport != "" {
			line += " · репорт " + st.LastReport
		}
	}
	return line
}

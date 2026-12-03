package agent

// TrayEvent: событие мыши в сообщении лотка. Windows кладёт код события в
// младшее слово lParam, а в старшее — идентификатор значка (Shell_NotifyIcon
// возвращает его из NIM_ADD). Сравнивать lParam с WM_* целиком нельзя:
// 0x10202 не совпадёт с 0x202, и клик по значку до обработчика не дойдёт —
// значок живёт, наводка показывается, меню не открывается.
func TrayEvent(lParam uint32) uint16 {
	return uint16(lParam & 0xFFFF)
}

// TrayIconID: идентификатор значка из старшего слова lParam.
func TrayIconID(lParam uint32) uint16 {
	return uint16(lParam >> 16)
}

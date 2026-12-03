//go:build windows

package main

import (
	"time"

	"github.com/ZaininDH/krot/internal/agent"
	"golang.org/x/sys/windows"
)

// platformUnbindExe: снятие лотка перед заменой бинарника. Сначала просьба
// выйти: лоток опрашивает флаг каждые 5 с и выходит сам, со снятием значка.
// Ждём 12 с; если лоток не вышел — TerminateProcess: обновление не должно
// вставать из-за лотка, но такой выход оставляет в лотке призрак, поэтому
// принудительное снятие остаётся запасным путём
func platformUnbindExe(path string) {
	dir := agent.DefaultDir()
	_ = agent.RequestTrayExit(dir)
	for i := 0; i < 24; i++ {
		if len(staleTrayPIDs(path)) == 0 {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	killStaleTray(path)
}

// windowsGetCurrentSessionId: номер сеанса, в котором живёт лоток. Служба
// сидит в сеансе 0 и лоток не показывает; пользовательский сеанс даёт
// ненулевой номер, и он пишется в лог — по нему видно, что лоток поднят
// в сеансе человека.
func windowsGetCurrentSessionId() uint32 { return windows.WTSGetActiveConsoleSessionId() }

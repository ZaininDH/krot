//go:build windows

package main

import (
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// killStaleTray: снятие лотка, который сидит на прежнем бинарнике. Процесс
// держит образ exe открытым: переименование занятого файла и снятие
// krot-agent.exe.old дают Access denied, и самообновление зависает.
// Смотрим по сеансу: служба живёт в сеансе 0 и себя не трогает; лоток —
// процесс интерактивного сеанса, который запущен из того же бинарника
// (или из .old после прежнего обновления).
// staleTrayPIDs: процессы интерактивного сеанса, запущенные из данного
// бинарника (или из .old после прежнего обновления). Служба живёт в сеансе 0
// и себя не трогает.
func staleTrayPIDs(exePath string) []uint32 {
	want := strings.ToLower(exePath)
	me := uint32(os.Getpid())
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var pids []uint32
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == me {
			continue
		}
		var sess uint32
		if windows.ProcessIdToSessionId(e.ProcessID, &sess) != nil || sess == 0 {
			continue
		}
		h, err := windows.OpenProcess(0x1000, false, e.ProcessID) // QUERY_LIMITED
		if err != nil {
			continue
		}
		var name [1024]uint16
		size := uint32(len(name))
		p := ""
		if windows.QueryFullProcessImageName(h, 0, &name[0], &size) == nil {
			p = strings.ToLower(windows.UTF16ToString(name[:size]))
		}
		windows.CloseHandle(h)
		if p == want || p == want+".old" {
			pids = append(pids, e.ProcessID)
		}
	}
	return pids
}

func killStaleTray(exePath string) {
	pids := staleTrayPIDs(exePath)
	killed := false
	for _, pid := range pids {
		th, err := windows.OpenProcess(0x0001, false, pid) // TERMINATE
		if err != nil {
			continue
		}
		if windows.TerminateProcess(th, 0) == nil {
			killed = true
		}
		windows.CloseHandle(th)
	}
	if killed {
		// образ снимается с файла при выходе процесса; rename сразу после
		// TerminateProcess может дать Access denied
		time.Sleep(1500 * time.Millisecond)
	}
}

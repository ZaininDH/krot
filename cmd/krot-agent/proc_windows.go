//go:build windows

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/ZaininDH/krot/internal/agent"
	"golang.org/x/sys/windows"
)

// procImageName: полный путь бинарника процесса. Запрос ограниченным правами
// (QUERY_LIMITED) — процесс чужого сеанса открывается и так.
func procImageName(pid uint32) string {
	h, err := windows.OpenProcess(0x1000, false, pid) // QUERY_LIMITED
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var name [1024]uint16
	size := uint32(len(name))
	if windows.QueryFullProcessImageName(h, 0, &name[0], &size) != nil {
		return ""
	}
	return strings.ToLower(windows.UTF16ToString(name[:size]))
}

// krotPath: процесс — лоток нашего софта: запущен из каталогов агента
// (Program Files\krot, ProgramData\krot, ProgramData\krot-install) или есть
// сам агент. Ограничение нужно для принудительного снятия: служба под
// SYSTEM не должна убивать процесс, путь которого пользователь подсунул в
// файл pid — проверка идёт по образу процесса, а не по содержимому файла.
// «Содержит krot» было слишком широко: у инсталлятора krot-setup.exe в
// Downloads «krot» в пути, и снятие лотка убивало окно инсталлятора посреди
// установки (инцидент 2026-12-23: setup закрывается после «запускаю
// установщик агента», журнал обрывается там же)
func krotPath(p string) bool {
	return strings.Contains(p, `\program files\krot`) ||
		strings.Contains(p, `\programdata\krot`) ||
		strings.HasSuffix(p, `krot-agent.exe`) ||
		strings.HasSuffix(p, `krot-agent.exe.old`)
}

// staleTrayPIDs: процессы интерактивного сеанса, которые держат значок. Лоток
// запускается из любого пути, и по одному «установленному» файлу его не найти:
// на живой машине лоток сидел в сеансе пользователя из
// C:\ProgramData\krot\new.exe и C:\ProgramData\krot-install\t13.exe,
// снятие по Program Files отвечало «снято лотков: 0», и новый лоток не
// поднимался (мьютекс сеанса занят). Критерий — путь нашего софта; поверх него
// pid, который лоток записал сам (tray.pid)
func staleTrayPIDs(exePath string) []uint32 {
	want := strings.ToLower(exePath)
	me := uint32(os.Getpid())
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	// pid родителя: процесс, запустивший агента, — инсталлятор, а не лоток
	// (Installation запускает агента напрямую; снятие не должно трогать окно)
	var parent uint32
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == me {
			parent = e.Usage
			break
		}
	}
	var pids []uint32
	seen := map[uint32]bool{}
	add := func(pid uint32) {
		if pid == 0 || pid == me || pid == parent || seen[pid] {
			return
		}
		seen[pid] = true
		pids = append(pids, pid)
	}
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == me {
			continue
		}
		var sess uint32
		if windows.ProcessIdToSessionId(e.ProcessID, &sess) != nil || sess == 0 {
			continue
		}
		p := procImageName(e.ProcessID)
		if p == want || p == want+".old" || krotPath(p) {
			add(e.ProcessID)
		}
	}
	// pid, который лоток записал: тот же критерий по образу процесса
	if code, ok := agent.LoadTrayPID(agent.DefaultDir()); ok {
		pid := uint32(code)
		var sess uint32
		if windows.ProcessIdToSessionId(pid, &sess) == nil && sess != 0 && pid != me {
			p := procImageName(pid)
			if p == want || p == want+".old" || krotPath(p) {
				add(pid)
			}
		}
	}
	return pids
}

// probeKrotProcs: все процессы, в чьём пути есть krot, с сеансом и путём.
// Списки процессов (Get-Process, CIM, tasklist) лоток не показывают: на живой
// машине в них только служба, а журнал лотка пишется. Имена процессов
// Get-Process берёт без расширения, и лоток, поднятый из временного файла
// обновления (new156.exe) или из krot-agent.exe.old, в них не попадает.
// Список пишется функцией-колбэком: stdout GUI-бинарника никуда не приходит.
func probeKrotProcs(exePath string, log func(string)) {
	want := strings.ToLower(exePath)
	log("ищем: " + want)
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		log("снимок процессов: " + err.Error())
		return
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	found := 0
	// счёт всех процессов: проба, где лоток не находится, обязана показать,
	// что снимок вообще перечисляет процессы интерактивного сеанса. На живой
	// машине проба видела только сеанс 0, а лоток в сеансе RDP работал
	total, interactive := 0, 0
	var names []string
	for err := windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		total++
		var sess uint32
		windows.ProcessIdToSessionId(e.ProcessID, &sess)
		if sess != 0 {
			interactive++
			if len(names) < 40 {
				names = append(names, fmt.Sprintf("pid %d сеанс %d %s", e.ProcessID, sess,
					strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))))
			}
		}
		p := procImageName(e.ProcessID)
		if p == "" {
			// путь недоступен: имя процесса из снимка
			p = strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
		}
		if !strings.Contains(p, "krot") {
			continue
		}
		kind := "прочий"
		switch p {
		case want:
			kind = "установленный"
		case want + ".old":
			kind = "старый"
		}
		found++
		log("pid " + strconv.Itoa(int(e.ProcessID)) + " сеанс " + strconv.Itoa(int(sess)) +
			" [" + kind + "] " + p)
	}
	if found == 0 {
		log("процессов krot не найдено")
	}
}

// killStaleTray: снятие лотка, который сидит на прежнем бинарнике. Процесс
// держит образ exe открытым: переименование занятого файла и снятие
// krot-agent.exe.old дают Access denied, и самообновление зависает.
func killStaleTray(exePath string) { killStaleTrayPIDs(exePath) }

// killStaleTrayPIDs: то же, и возвращает снятые pid — самообновление пишет их
// в журнал, а stdout GUI-бинарника никуда не приходит
// trayAlive: лоток жив. Критерий тот же, что у снятия: процесс из krot-пути в
// интерактивном сеансе. Снимок убивает лоток (проверено: журнал обрывается при
// рисовании, процесс исчезает), и служба обязана поднять его снова
func trayAlive(exePath string) bool {
	return len(staleTrayPIDs(exePath)) > 0
}

func killStaleTrayPIDs(exePath string) []uint32 {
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
	return pids
}

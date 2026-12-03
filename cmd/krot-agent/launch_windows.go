//go:build windows

package main

// Запуск лотка в сеансе вошедшего пользователя. Служба сидит в сеансе служб и
// значок показать не может; HKLM Run поднимает лоток при следующем входе, и эта
// команда поднимает его сразу, если пользователь уже сидит (установка агента на
// живой машине). Требует elevation.
//
// Порядок, который принимает администраторский токен: SeAssignPrimaryToken в
// токене администратора отсутствует (проверено whoami /priv на живой машине —
// есть SeIncreaseQuota и SeDebug, AssignPrimaryToken нет), поэтому токен
// пользователя сначала дублируется в собственный первичный токен — он
// «assignable», и CreateProcessAsUser требует только SeIncreaseQuota.

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"github.com/ZaininDH/krot/internal/agent"
	"golang.org/x/sys/windows"
)

func launchTray(exe, dir string) error { return launchTrayIn(exe, dir, 0) }

// launchTrayIn: запуск лотка. force > 0 задаёт сеанс явно. Снимок лотка
// работает только в сеансе с подключённым экраном: при активном RDP консольный
// сеанс отключён, и меню в нём рисуется «в никуда» (проверено: кадр, снятый в
// отключённом console, — тёмная полоса без строк)
func launchTrayIn(exe, dir string, force uint32) error {
	// сеанс console не всегда тот, где вошёл пользователь: при подключении по
	// RDP консольный сеанс отключается, и WTSQueryUserToken на него отвечает
	// «token that does not exist» (проверено: лоток не поднимался при
	// активном RDP-сеансе). Перебираются все сеансы, берётся первый с токеном
	session := windows.WTSGetActiveConsoleSessionId()
	if force != 0 {
		session = force
	}
	var user windows.Token
	var tokenErr error
	if err := windows.WTSQueryUserToken(session, &user); err != nil {
		tokenErr = err
		if force != 0 {
			return fmt.Errorf("сеанс %d: %w", session, err)
		}
		for s := uint32(1); s <= 64; s++ {
			if s == session {
				continue
			}
			if err := windows.WTSQueryUserToken(s, &user); err == nil {
				session = s
				tokenErr = nil
				break
			}
		}
	}
	if tokenErr != nil {
		return fmt.Errorf("ни в одном сеансе нет токена пользователя (console %d): %w", session, tokenErr)
	}
	defer user.Close()
	_ = session
	if err := enablePrivilege("SeIncreaseQuotaPrivilege"); err != nil {
		return err
	}
	var primary windows.Token
	if err := windows.DuplicateTokenEx(user,
		windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY,
		nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); err != nil {
		return err
	}
	defer primary.Close()

	// лоток пишет в свой лог: окно лотка консоли не имеет, и вывод
	// идёт только в этот файл. FILE_APPEND_DATA, а не GENERIC_WRITE: при
	// GENERIC_WRITE позиция handle начинается с 0, и первый журнал лотка
	// затирал содержимое файла (проверено: строки лотка писались, хвост
	// журнала не менялся). Append пишет в конец
	log, err := windows.CreateFile(
		windows.StringToUTF16Ptr(agent.TrayLogPath(dir)),
		windows.FILE_APPEND_DATA,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		&windows.SecurityAttributes{InheritHandle: 1},
		windows.OPEN_ALWAYS, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(log)
	// рабочий стол задаётся явно: без lpDesktop процесс наследует оконную
	// станцию родителя (Service-0 сеанса служб), и лоток в ней не появляется
	si := windows.StartupInfo{
		Cb:        uint32(unsafe.Sizeof(windows.StartupInfo{})),
		Desktop:   windows.StringToUTF16Ptr(`winsta0\default`),
		Flags:     windows.STARTF_USESTDHANDLES,
		StdOutput: log,
		StdErr:    log,
	}
	var pi windows.ProcessInformation
	cmd := windows.StringToUTF16Ptr(`"` + exe + `" tray`)
	// окружение пользователя: окружение службы (SYSTEM) лотку не подходит
	var env *uint16
	creation := uint32(0)
	if err := windows.CreateEnvironmentBlock(&env, primary, false); err == nil {
		defer windows.DestroyEnvironmentBlock(env)
		creation = windows.CREATE_UNICODE_ENVIRONMENT
	}
	if err := windows.CreateProcessAsUser(primary, nil, cmd, nil, nil, true, creation, env, nil, &si, &pi); err != nil {
		return err
	}
	fmt.Println("лоток запущен в сеансе " + fmt.Sprint(session) + ", pid " + fmt.Sprint(pi.ProcessId))
	windows.CloseHandle(pi.Process)
	windows.CloseHandle(pi.Thread)
	return nil
}

// launchPreview: окно лотка рисуется в сеансе вошедшего пользователя и
// сохраняется в файл. Снимок берётся с рабочего стола пользователя: в сеансе
// служб окна нет, и BitBlt оттуда ничего не даёт.
func launchPreview(exe, dir, out string) error {
	session := windows.WTSGetActiveConsoleSessionId()
	var user windows.Token
	if err := windows.WTSQueryUserToken(session, &user); err != nil {
		return fmt.Errorf("сеанс %d: %w", session, err)
	}
	defer user.Close()
	if err := enablePrivilege("SeIncreaseQuotaPrivilege"); err != nil {
		return err
	}
	var primary windows.Token
	if err := windows.DuplicateTokenEx(user,
		windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY,
		nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); err != nil {
		return err
	}
	defer primary.Close()
	si := windows.StartupInfo{
		Cb:      uint32(unsafe.Sizeof(windows.StartupInfo{})),
		Desktop: windows.StringToUTF16Ptr(`winsta0\default`),
	}
	cmd := windows.StringToUTF16Ptr(`"` + exe + `" tray-preview "` + out + `"`)
	var env *uint16
	creation := uint32(0)
	if err := windows.CreateEnvironmentBlock(&env, primary, false); err == nil {
		defer windows.DestroyEnvironmentBlock(env)
		creation = windows.CREATE_UNICODE_ENVIRONMENT
	}
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(primary, nil, cmd, nil, nil, false, creation, env, nil, &si, &pi); err != nil {
		return err
	}
	agent.AppendReportLog(dir, "launch: child pid "+fmt.Sprint(pi.ProcessId)+" сеанс "+fmt.Sprint(session))
	windows.CloseHandle(pi.Process)
	windows.CloseHandle(pi.Thread)
	return nil
}

// enablePrivilege: привилегия включается по одной — Tokenprivileges имеет массив
// из одного элемента, и AdjustTokenPrivileges на два требует ручной разметки
func enablePrivilege(name string) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr(name), &luid); err != nil {
		return err
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	if err := windows.AdjustTokenPrivileges(tok, false, &tp, uint32(unsafe.Sizeof(tp)), nil, nil); err != nil {
		return err
	}
	return nil
}

func platformLaunchTrayIn(dir string, sess uint32) int {
	// флаг выхода снимается перед подъёмом лотка: старый флаг из прежней пробы
	// заставлял новый лоток выйти сразу после старта (проверено: «лоток: служба
	// просит выйти» в журнале). Флаг создаёт служба, и она же его снимает
	if err := agent.ClearTrayExit(dir); err != nil {
		fmt.Fprintln(os.Stderr, "лоток: флаг выхода "+err.Error())
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := launchTrayIn(exe, dir, sess); err != nil {
		fmt.Fprintln(os.Stderr, "лоток: "+err.Error())
		return 1
	}
	return 0
}

func platformLaunchTray(dir string) int {
	// старый флаг выхода снимается до подъёма лотка (см. tray-launch-sess)
	if err := agent.ClearTrayExit(dir); err != nil {
		fmt.Fprintln(os.Stderr, "лоток: флаг выхода "+err.Error())
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := launchTray(exe, dir); err != nil {
		fmt.Fprintln(os.Stderr, "лоток: "+err.Error())
		return 1
	}
	return 0
}

func platformLaunchPreview(dir, out string) int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// родитель работает от SYSTEM: его stdout в редирект задачи приходит только
	// после завершения, и провал CreateProcessAsUser виден только в журнале
	// службы. Логируем каждый шаг: сеанс, токен, запуск
	agent.AppendReportLog(dir, "launch: сеанс "+fmt.Sprint(windows.WTSGetActiveConsoleSessionId()))
	if err := launchPreview(exe, dir, out); err != nil {
		agent.AppendReportLog(dir, "launch: "+err.Error())
		fmt.Fprintln(os.Stderr, "снимок: "+err.Error())
		return 1
	}
	agent.AppendReportLog(dir, "launch: child запущен, снимок "+out)
	fmt.Println("окно нарисовано, снимок " + out)
	return 0
}

func platformPreview(dir, out string) int {
	// окно и цикл сообщений на одном потоке ОС: без привязки WM_PAINT уходит
	// в поток, который окно не создавал, и окно не отрисуется
	runtime.LockOSThread()
	err := trayPopupPreview(dir, out)
	if err != nil {
		agent.AppendPreviewLog(dir, "preview: "+err.Error())
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	n := 0
	if st, statErr := os.Stat(out); statErr == nil {
		n = int(st.Size())
	}
	agent.AppendPreviewLog(dir, "preview: снимок "+out+", "+fmt.Sprint(n)+" байт")
	fmt.Println("снимок: " + out + ", " + fmt.Sprint(n) + " байт")
	return 0
}

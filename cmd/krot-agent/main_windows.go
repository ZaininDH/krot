//go:build windows

package main

// Служба Windows и установка. Служба регистрируется через диспетчер служб;
// бинарник лежит в Program Files, данные — в ProgramData. agent.json и
// очередь при установке и снятии службы не трогаются (spec §18).

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ZaininDH/krot/internal/agent"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "krot-agent"

// procIsUserAnAdmin: проверка прав. Установка создаёт службу и пишет в
// Program Files — без административного токента это «Access is denied», и без
// консоли сообщение никуда не попадает.
var procIsUserAnAdmin = windows.NewLazySystemDLL("shell32.dll").NewProc("IsUserAnAdmin")

var procAttachConsole = windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")

// attachConsole: агент собирается без консоли (-H=windowsgui), и консоль
// родителя не наследуется. Вывод install, report-now и status уходил в никуда:
// человек видел мелькнувшее окно и не получал ни строки. Консоль родителя
// подключается явно; в GUI-процессе стандартные дескрипторы были пустыми,
// поэтому stdout и stderr переоткрываются после подключения.
func attachConsole() {
	const attachParentProcess = 0xFFFFFFFF
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r == 0 {
		return
	}
	os.Stdout = os.NewFile(1, "stdout")
	os.Stderr = os.NewFile(2, "stderr")
}

// platformRun: службу запускает диспетчер служб, и цикл живёт под его
// управлением (stop-запрос останавливает отправку). Из интерактивного сеанса
// svc.Run не работает — там цикл идёт напрямую (ручной прогон, report-now).
func platformRun(d *agent.Deps) int {
	if isServiceRun() {
		// лоток прежней версии держит образ файла: он снимается первым, и
		// только после этого прошлая версия уходит с диска
		if exe, err := os.Executable(); err == nil {
			killStaleTray(exe)
			_ = agent.CleanOldExe(exe)
		}
		// флаг прежнего обновления снимается до подъёма лотка, иначе новый
		// лоток увидит просьбу выйти и закроется сразу
		_ = agent.ClearTrayExit(agent.DefaultDir())
		if err := svc.Run(serviceName, &loop{d}); err != nil {
			d.Log("служба: " + err.Error())
			return 1
		}
		return 0
	}
	stop := make(chan struct{})
	agent.RunLoop(d, stop)
	return 0
}

// isServiceRun: сеанс служб не имеет имени сеанса; интерактивный даёт
// Console или RDP-<n>.
func isServiceRun() bool { return os.Getenv("SESSIONNAME") == "" }

type loop struct{ d *agent.Deps }

// Execute: репорт при старте, затем интервал. Служба принимает stop и
// shutdown: shutdown важен при выключении машины — очередь уже на диске.
func (l *loop) Execute(args []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		agent.RunLoop(l.d, stop)
		close(done)
	}()
	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	// человек уже сидит: лоток поднимается сразу. Служба работает от
	// LocalSystem, и SeTcb у неё есть — WTSQueryUserToken проходит
	exe, err := os.Executable()
	if err == nil {
		if err := launchTray(exe, agent.DefaultDir()); err != nil {
			l.d.Log("лоток: " + err.Error())
		}
	}
	// лоток живёт, пока он есть: снимок и падения его снимают, и служба
	// поднимает его снова. Одинаковая проверка раз в 2 мин
	go func() {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Minute):
			}
			if trayAlive(exe) {
				continue
			}
			if err := launchTray(exe, agent.DefaultDir()); err != nil {
				l.d.Log("лоток: автоподъём: " + err.Error())
			} else {
				l.d.Log("лоток: поднят автопроверкой")
			}
		}
	}()

	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				close(stop)
				l.d.Log("служба остановлена")
				s <- svc.Status{State: svc.Stopped}
				return false, 0
			}
		case <-done:
			if l.d.Restart {
				// новый бинарник лежит на диске. Служба уходит без доклада
				// SERVICE_STOPPED: диспетчер считает это отказом и по
				// восстановлению (ServiceRestart, 5 с) поднимает её новым
				// бинарником. Доклад SERVICE_STOPPED снимает «отказ», и
				// служба остаётся стоящей — живая проверка это показала
				l.d.Log("перезапуск после обновления: выход без доклада")
				os.Exit(1)
			}
			s <- svc.Status{State: svc.Stopped}
			return false, 0
		}
	}
}

func platformInstall(dir string) int {
	agent.AppendInstallLog(dir, "установка начинается")
	if r, _, _ := procIsUserAnAdmin.Call(); r == 0 {
		agent.AppendInstallLog(dir, "нужен запуск от администратора: служба и Program Files без прав не создаются")
		fmt.Fprintln(os.Stderr, "нужен запуск от администратора")
		return 1
	}
	exe, err := os.Executable()
	if err != nil {
		agent.AppendInstallLog(dir, "бинарник не найден: "+err.Error())
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	exeDir := agent.DefaultExeDir()
	dst := agent.ExePath(exeDir)
	if err := agent.EnsureDir(exeDir); err != nil {
		agent.AppendInstallLog(dir, "каталог "+exeDir+": "+err.Error())
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// служба останавливается на время замены бинарника: Windows не даёт
	// переименовать занятый файл. Лоток человека тоже держит образ — он
	// поднимется заново при старте службы
	_ = stopService()
	// лоток снимается cooperation: просьба выйти, ожидание, и только потом
	// TerminateProcess. Принудительный выход оставляет в лотке призрак —
	// запись видна, клики не доходят
	platformUnbindExe(dst)
	if exe != dst {
		if err := agent.InstallExe(exe, dst); err != nil {
			agent.AppendInstallLog(dir, "бинарник в "+dst+": "+err.Error())
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	// Проверка пути службы: Windows отказывает в старте службы, бинарник
	// которой лежит в каталоге, где обычные пользователи имеют право записи.
	// На части машин Program Files наследует запись пользователям, и служба
	// регистрируется, но не стартует («Access is denied»). Явный DACL
	// (SYSTEM/администраторы — полный, пользователи — чтение) проходит проверку.
	if msg := hardenExeDir(exeDir); msg != "" {
		agent.AppendInstallLog(dir, msg)
	}
	if err := registerService(dst); err != nil {
		agent.AppendInstallLog(dir, "служба: "+err.Error())
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := setImagePath(dst); err != nil {
		agent.AppendInstallLog(dir, "image path: "+err.Error())
	}
	if err := autostartTray(dst); err != nil {
		agent.AppendInstallLog(dir, "автозапуск лотка: "+err.Error())
		fmt.Fprintln(os.Stderr, "автозапуск лотка: "+err.Error())
	}
	if err := startService(); err != nil {
		agent.AppendInstallLog(dir, "старт службы: "+err.Error())
		agent.AppendInstallLog(dir, svcDiag(exeDir))
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintln(os.Stderr, "служба зарегистрирована и поднимется при перезагрузке; проверить: sc query krot-agent")
		return 1
	}
	agent.AppendInstallLog(dir, "служба установлена: "+dst)
	fmt.Println("служба установлена: " + dst)
	fmt.Println("данные: " + dir)
	return 0
}

// platformUninstall: служба снимается, данные остаются. Машина остаётся
// опознанной: тот же agent.json, та же очередь непринятых снимков.
func platformUninstall(dir string) int {
	_ = stopService()
	if err := deleteService(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := removeAutostart(); err != nil {
		fmt.Fprintln(os.Stderr, "автозапуск лотка: "+err.Error())
	}
	if err := agent.UninstallData(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("служба снята; agent.json и очередь остались в " + dir)
	return 0
}

// setImagePath детерминированно записывает значение ImagePath: формат «<путь>»
// run — тот, что разбирает SCM (проверено на KR-NFXV 2026-12-23: значение с
// литеральными обратными слэшами перед кавычками SCM не парсит и отказывает
// в старте службы кодом 5, чистый формат в кавычках — служба стартует). Значение
// пишется прямо в ключ службы, минуя диспетчер служб, так формат гарантирован.
// Служба на установке остановлена, SCM читает ключ при старте.
func setImagePath(exePath string) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Services\`+serviceName, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("ImagePath", `"`+exePath+`" run`)
}

func registerService(exePath string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if s, err := m.OpenService(serviceName); err == nil {
		defer s.Close()
		cfg, err := s.Config()
		if err != nil {
			return err
		}
		cfg.BinaryPathName = `"` + exePath + `" run`
		cfg.StartType = mgr.StartAutomatic
		return s.UpdateConfig(cfg)
	}
	s, err := m.CreateService(serviceName, `"`+exePath+`" run`, mgr.Config{
		StartType:   mgr.StartAutomatic,
		DisplayName: "Krot Agent",
	})
	if err != nil {
		return err
	}
	defer s.Close()
	// восстановление: служба перезапускается при выходе с отказом. Именно
	// так агент поднимается новым бинарником после самообновления
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
	}, 0); err != nil {
		return err
	}
	return nil
}

// runCmd: служба Windows (windowsgui) не имеет консоли — вывод утилит
// читается только через pipe, окно создания подавляется.
func runCmd(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return name + ": " + err.Error() + " " + text
	}
	return text
}

// hardenExeDir: явный DACL каталога агента — система и администраторы полный
// доступ, пользователи чтение и выполнение. Наследуемый DACL Program Files на
// части машин даёт обычным пользователям запись, и диспетчер служб отказывает
// службе с таким путём бинарника в старте (Access is denied). Явный DACL без
// записи для пользователей проходит проверку пути. Пустая строка — успех.
func hardenExeDir(dir string) string {
	var entries []windows.EXPLICIT_ACCESS
	for _, e := range []struct {
		sidType windows.WELL_KNOWN_SID_TYPE
		access  windows.ACCESS_MASK
	}{
		{windows.WinLocalSystemSid, windows.GENERIC_ALL},
		{windows.WinBuiltinAdministratorsSid, windows.GENERIC_ALL},
		{windows.WinBuiltinUsersSid, windows.GENERIC_READ | windows.GENERIC_EXECUTE},
	} {
		sid, err := windows.CreateWellKnownSid(e.sidType)
		if err != nil {
			return "даcl " + dir + ": " + err.Error()
		}
		entries = append(entries, windows.EXPLICIT_ACCESS{
			AccessPermissions: e.access,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		})
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return "даcl " + dir + ": " + err.Error()
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil); err != nil {
		return "даcl " + dir + ": " + err.Error()
	}
	return ""
}

// svcDiag: почему служба не стартовала. Код Win32 в тексте ошибки +
// дескриптор безопасности службы. Всё ASCII: это единственное, что можно
// прочитать на чужой машине удалённо.
func svcDiag(exeDir string) string {
	return "диагностика службы: " + runCmd("sc.exe", "sdshow", serviceName)
}

func startService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State == svc.Running {
		return nil
	}
	err = s.Start()
	if en, ok := err.(windows.Errno); ok {
		return fmt.Errorf("%w (код %d)", err, uint32(en))
	}
	return err
}

func stopService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	_, err = s.Control(svc.Stop)
	return err
}

func deleteService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return nil // службы нет: снимать нечего
	}
	defer s.Close()
	return s.Delete()
}

// autostartTray: лоток запускается при входе пользователя. Служба сидит в
// сеансе служб и лоток показать не может; значок живёт в сеансе пользователя.
func autostartTray(exePath string) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("krot-agent", `"`+exePath+`" tray`)
}

func removeAutostart() error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	if err := k.DeleteValue("krot-agent"); err != nil {
		return nil
	}
	return nil
}

// platformTrayProbe: процессы лотка в интерактивном сеансе, в журнал. Списки
// процессов (Get-Process, CIM, tasklist) лоток не показывают — на живой машине
// в них только служба; лоток, поднятый из файла обновления (new156.exe),
// называется не krot-agent. stdout GUI-бинарника никуда не приходит, поэтому
// список пишется в probe.log
func platformTrayProbe(dir string) {
	dst := agent.ExePath(agent.DefaultExeDir())
	line := func(l string) {
		agent.AppendProbeLog(dir, l)
		fmt.Println(l)
	}
	line("проба начинается")
	probeKrotProcs(dst, line)
}

// platformTrayKill: снять лоток, запущенный из установленного бинарника.
// Лоток, который не выходит по флагу (прежняя версия агента), держит образ
// файла и не пускает новый лоток: мьютекс сеанса занят
func platformTrayKill(dir string) {
	dst := agent.ExePath(agent.DefaultExeDir())
	pids := killStaleTrayPIDs(dst)
	msg := "снято лотков: " + strconv.Itoa(len(pids))
	agent.AppendProbeLog(dir, msg)
	fmt.Println(msg)
	for _, pid := range pids {
		line := "pid " + strconv.Itoa(int(pid))
		agent.AppendProbeLog(dir, line)
		fmt.Println(line)
	}
}

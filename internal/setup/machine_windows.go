//go:build windows

package setup

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// svcDiag — дескриптор безопасности службы (sc.exe sdshow): кто что может
// со службой. Пишется в ошибку старта: единственное, что можно прочитать
// на чужой машине удалённо.
func svcDiag() string {
	sd, err1 := exec.Command("sc.exe", "sdshow", serviceName).CombinedOutput()
	qc, err2 := exec.Command("sc.exe", "qc", serviceName).CombinedOutput()
	if err1 != nil && err2 != nil {
		return ""
	}
	flat := func(b []byte) string {
		lines := strings.Split(strings.TrimSpace(string(b)), "\r\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		return strings.Join(lines, " | ")
	}
	parts := []string{}
	if err1 == nil {
		parts = append(parts, "SD: "+flat(sd))
	}
	if err2 == nil {
		parts = append(parts, "конфиг: "+flat(qc))
	}
	return strings.Join(parts, "; ")
}

// HardenExeDir — явный DACL каталога агента (тот же, что у установщика
// агента): система и администраторы — полный доступ, пользователи —
// чтение и исполнение. Windows отказывает в старте службы, бинарник
// которой лежит в каталоге с записью у пользователей.
func (machine) HardenExeDir() error {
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
			return err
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
		return err
	}
	if err := windows.SetNamedSecurityInfo(installDir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil); err != nil {
		return err
	}
	// harden не рекурсивен: DACL каталога не переписывает права существующих
	// файлов — бинарник получает тот же явный DACL сам (иначе Windows
	// запретит старт службы с файлом, записываемым пользователями)
	return windows.SetNamedSecurityInfo(AgentExePath(), windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil)
}

const (
	serviceName = "krot-agent"
	installDir  = `C:\Program Files\krot`
	dataDir     = `C:\ProgramData\krot`
)

// AgentExePath — установленный бинарник агента.
func AgentExePath() string { return filepath.Join(installDir, "krot-agent.exe") }

// StatusPath — статус агента: он пишется каждым прогоном.
func StatusPath() string { return filepath.Join(dataDir, "status.json") }

// InstallLogPath — журнал установки: бинарник собран без консоли, вывод
// ручных команд никуда не приходит, человек читает журнал.
func InstallLogPath() string { return filepath.Join(dataDir, "install.log") }

type machine struct{}

// NewMachine — платформенные вызовы инсталлятора Windows.
func NewMachine() Machine { return machine{} }

var (
	shell32           = windows.NewLazySystemDLL("shell32.dll")
	procIsUserAnAdmin = shell32.NewProc("IsUserAnAdmin")
)

func (machine) IsAdmin() bool {
	r, _, _ := procIsUserAnAdmin.Call()
	return r != 0
}

func (machine) AgentInstalled() bool {
	_, err := os.Stat(AgentExePath())
	return err == nil
}

func (machine) AgentExePath() string { return AgentExePath() }

// openService — ручка службы krot-agent.
func openService(access uint32) (windows.Handle, error) {
	name, err := syscall.UTF16PtrFromString(serviceName)
	if err != nil {
		return 0, err
	}
	mgr, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, fmt.Errorf("диспетчер служб: %v", err)
	}
	defer windows.CloseServiceHandle(mgr)
	h, err := windows.OpenService(mgr, name, access)
	if err != nil {
		return 0, fmt.Errorf("служба %s: %v", serviceName, err)
	}
	return h, nil
}

func (machine) ServiceInstalled() bool {
	h, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false
	}
	windows.CloseServiceHandle(h)
	return true
}

// serviceState — текущее состояние службы. QueryServiceStatus (SERVICE_STATUS),
// а не QueryServiceStatusEx с SERVICE_STATUS_PROCESS: в Win32 API порядок полей
// SERVICE_STATUS_PROCESS не совпадает с SERVICE_STATUS (dwCurrentState идёт первым),
// и чтение CurrentState из него брало не состояние, а Win32ExitCode (для запущенной
// службы 0) — панель показывала «остановлена» для живой службы (инцидент KR-NFXV
// 2026-12-23: sc.exe query — RUNNING, setup — остановлена). У SERVICE_STATUS
// (dwServiceType, dwCurrentState, ...) порядок полей однозначен.
func serviceState(h windows.Handle) (uint32, error) {
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &st); err != nil {
		return 0, err
	}
	return st.CurrentState, nil
}

func (machine) ServiceRunning() bool {
	h, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(h)
	state, err := serviceState(h)
	return err == nil && state == windows.SERVICE_RUNNING
}

func (machine) StartAgent() error {
	h, err := openService(windows.SERVICE_START)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(h)
	if err := windows.StartService(h, 0, nil); err != nil {
		if errno, ok := err.(windows.Errno); ok {
			return fmt.Errorf("запуск службы: %w (код %d); %s", err, uint32(errno), svcDiag())
		}
		return fmt.Errorf("запуск службы: %w; %s", err, svcDiag())
	}
	return nil
}

func (machine) StopAgent() error {
	h, err := openService(windows.SERVICE_STOP | windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(h)
	var status windows.SERVICE_STATUS
	if err := windows.ControlService(h, windows.SERVICE_CONTROL_STOP, &status); err != nil {
		return fmt.Errorf("остановка службы: %v", err)
	}
	for i := 0; i < 60; i++ {
		state, err := serviceState(h)
		if err != nil || state != windows.SERVICE_RUNNING {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("служба не остановилась за 30 секунд")
}

// runAgent — krot-agent.exe <команда>: установка и снятие службы. Бинарник
// собран без консоли, поэтому вывод CombinedOutput почти пуст: подробности —
// в журнале установки агента, его хвост добавляется к ошибке.
func (machine) runAgent(cmd string) error {
	out, err := exec.Command(AgentExePath(), cmd).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := fmt.Sprintf("krot-agent %s: %v", cmd, err)
	if s := strings.TrimSpace(string(out)); s != "" {
		msg += " (" + s + ")"
	}
	if tail := logTail(InstallLogPath(), 10); tail != "" {
		msg += "; install.log: " + tail
	}
	return fmt.Errorf("%s", msg)
}

// logTail — последние строки журнала инсталлятора агента.
func logTail(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(b) > 4096 {
		b = b[len(b)-4096:]
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

func (machine) RunAgentInstall() error   { return machine{}.runAgent("install") }
func (machine) RunAgentUninstall() error { return machine{}.runAgent("uninstall") }

func (machine) ReadStatus() (*AgentStatus, error) {
	b, err := os.ReadFile(StatusPath())
	if err != nil {
		return nil, err
	}
	var st AgentStatus
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

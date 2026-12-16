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
	"unsafe"

	"golang.org/x/sys/windows"
)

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

// serviceState — текущее состояние службы (SC_STATUS_PROCESS_INFO = 0).
func serviceState(h windows.Handle) (uint32, error) {
	var st windows.SERVICE_STATUS_PROCESS
	err := windows.QueryServiceStatusEx(h, 0,
		(*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), nil)
	if err != nil {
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
		return fmt.Errorf("запуск службы: %v", err)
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
// в журнале установки агента.
func (machine) runAgent(cmd string) error {
	out, err := exec.Command(AgentExePath(), cmd).CombinedOutput()
	if err != nil {
		return fmt.Errorf("krot-agent %s: %v (%s)", cmd, err, strings.TrimSpace(string(out)))
	}
	return nil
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

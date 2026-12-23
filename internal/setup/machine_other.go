//go:build !windows

package setup

import "fmt"

// machine — заглушка вне Windows: инсталлятор собирается только для Windows
// (GOOS=windows). Заглушка нужна, чтобы пакет собирался и тестировался на
// Linux: логика проверяется подставным Machine в setup_test.go.
type machine struct{}

// NewMachine — заглука платформенных вызовов.
func NewMachine() Machine { return machine{} }

var errNotWindows = fmt.Errorf("инсталлятор работает только на Windows")

func (machine) IsAdmin() bool                     { return false }
func (machine) AgentInstalled() bool              { return false }
func (machine) ServiceInstalled() bool            { return false }
func (machine) ServiceRunning() bool              { return false }
func (machine) StartAgent() error                 { return errNotWindows }
func (machine) StopAgent() error                  { return errNotWindows }
func (machine) RunAgentInstall() error            { return errNotWindows }
func (machine) RunAgentUninstall() error          { return errNotWindows }
func (machine) ReadStatus() (*AgentStatus, error) { return nil, errNotWindows }
func (machine) HardenExeDir() error               { return errNotWindows }
func (machine) AgentExePath() string              { return "" }

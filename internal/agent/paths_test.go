package agent

import (
	"os"
	"strings"
	"testing"
)

// прошлая версия после самообновления снимается при старте службы; отсутствие
// .old не ошибка
func TestCleanOldExe(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/krot-agent.exe"
	if err := CleanOldExe(path); err != nil {
		t.Fatalf("нет прошлой версии: %v", err)
	}
	old := path + ".old"
	if err := os.WriteFile(old, []byte("старый"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := CleanOldExe(path); err != nil {
		t.Fatalf("CleanOldExe: %v", err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("прошлая версия осталась")
	}
}

// Флаг кооперативного выхода лотка: служба ставит, лоток читает; снятый флаг
// не остаётся на диске, и следующий лоток его не видит.
func TestTrayExitFlag(t *testing.T) {
	dir := t.TempDir()
	if TrayExitRequested(dir) {
		t.Fatal("флаг есть до запроса")
	}
	if err := RequestTrayExit(dir); err != nil {
		t.Fatal(err)
	}
	if !TrayExitRequested(dir) {
		t.Fatal("флаг не поставлен")
	}
	if err := os.Remove(TrayExitPath(dir)); err != nil {
		t.Fatal(err)
	}
	if TrayExitRequested(dir) {
		t.Fatal("флаг остался после снятия")
	}
}

func TestAppendInstallLog(t *testing.T) {
	dir := t.TempDir()
	AppendInstallLog(dir, "установка начинается")
	AppendInstallLog(dir, "служба: Access is denied")
	body, err := os.ReadFile(InstallLogPath(dir))
	if err != nil {
		t.Fatalf("журнал не пишется: %v", err)
	}
	s := string(body)
	if !strings.Contains(s, "установка начинается") || !strings.Contains(s, "Access is denied") {
		t.Fatalf("шаги журнала потеряны: %q", s)
	}
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) != 2 {
		t.Fatalf("строк: %d, нужно 2", len(lines))
	}
	if !strings.HasPrefix(lines[0], "20") {
		t.Fatalf("нет метки времени: %q", lines[0])
	}
}

// флаг запроса однократный: прогон съедает его, повторный TakeUpdate — ложь
func TestUpdateFlagIsOneShot(t *testing.T) {
	dir := t.TempDir()
	if TakeUpdate(dir) {
		t.Fatal("флага нет, запрос снят")
	}
	if err := RequestUpdate(dir); err != nil {
		t.Fatal(err)
	}
	if !TakeUpdate(dir) {
		t.Fatal("запрос не снят")
	}
	if TakeUpdate(dir) {
		t.Fatal("флаг пережил снятие")
	}
	if _, err := os.Stat(UpdatePath(dir)); !os.IsNotExist(err) {
		t.Fatal("флаг остался на диске")
	}
}

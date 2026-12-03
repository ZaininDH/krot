package agent

import (
	"os"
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

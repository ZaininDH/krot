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

// Guard: снятие лотка проверяет путь процесса. Файл tray.pid лежит в
// ProgramData, куда обычный пользователь пишет; служба снимает процесс под
// SYSTEM. Без проверки образа процесса пользователь мог бы записать чужой pid
// и получить TerminateProcess от SYSTEM. Критерий — путь нашего софта.
package agent

import (
	"os"
	"strings"
	"testing"
)

func TestTrayKillChecksImagePath(t *testing.T) {
	path := strings.Join([]string{"..", "..", "cmd", "krot-agent", "proc_windows.go"}, string(os.PathSeparator))
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func staleTrayPIDs")
	if i < 0 {
		t.Fatal("staleTrayPIDs не найден")
	}
	j := strings.Index(src[i:], "\n}")
	if j < 0 {
		t.Fatal("staleTrayPIDs не читается")
	}
	block := src[i : i+j]
	if !strings.Contains(block, "LoadTrayPID") {
		t.Error("снятие не читает pid, который записал лоток: лоток из временного пути не находится")
	}
	// ветка pid обязана проверять образ процесса
	k := strings.Index(block, "LoadTrayPID")
	after := block[k:]
	if !strings.Contains(after, "procImageName") || !strings.Contains(after, "krotPath") {
		t.Error("pid из файла снимается без проверки образа процесса: TerminateProcess от SYSTEM по чужому pid")
	}
}

func TestTrayPIDRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := SaveTrayPID(dir, 4588); err != nil {
		t.Fatal(err)
	}
	pid, ok := LoadTrayPID(dir)
	if !ok || pid != 4588 {
		t.Fatalf("прочитано: %d ok=%v", pid, ok)
	}
	// выход чужого лотка не трогает запись нового
	if err := ClearTrayPID(dir, 9999); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadTrayPID(dir); !ok {
		t.Error("запись снята чужим выходом")
	}
	if err := ClearTrayPID(dir, 4588); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadTrayPID(dir); ok {
		t.Error("свой выход не снял запись")
	}
}

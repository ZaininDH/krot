package agent

// Расположение файлов агента и запись статуса для лотка (spec §5). Состояние,
// очередь и статус лежат в одном каталоге, который переживает удаление службы;
// сам бинарник — отдельно, в Program Files.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultDir: каталог данных. KROT_AGENT_DIR задаёт его явно (тесты, тестовая
// машина); боевой Windows-путь — ProgramData, где служба пишет без прав
// пользователя.
func DefaultDir() string {
	if v := os.Getenv("KROT_AGENT_DIR"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(`C:\ProgramData`, "krot")
	}
	return filepath.Join(os.TempDir(), "krot")
}

// DefaultExeDir: куда установка кладёт бинарник. Отдельный путь: ProgramData
// не место для исполняемого файла.
func DefaultExeDir() string {
	if v := os.Getenv("KROT_AGENT_EXE_DIR"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(`C:\Program Files`, "krot")
	}
	return filepath.Join(os.TempDir(), "krot")
}

func StatePath(dir string) string   { return filepath.Join(dir, "agent.json") }
func QueuePath(dir string) string   { return filepath.Join(dir, "queue.json") }
func StatusPath(dir string) string  { return filepath.Join(dir, "status.json") }
func ConfigPath(dir string) string  { return filepath.Join(dir, "config.json") }
func LogPath(dir string) string     { return filepath.Join(dir, "agent.log") }
func TrayLogPath(dir string) string { return filepath.Join(dir, "tray.log") }

// TrayExitPath: флаг кооперативного выхода лотка. Служба ставит его перед
// заменой бинарника, лоток читает по своему интервалу и выходит сам — со
// снятием значка. TerminateProcess не даёт снять значок, и в лотке остаётся
// призрак: процесс мёртв, запись видна, клики по ней не доходят.
func TrayExitPath(dir string) string { return filepath.Join(dir, "tray-exit.flag") }
func ExePath(dir string) string      { return filepath.Join(dir, "krot-agent.exe") }

// InstallLogPath: журнал установки. Бинарник собран без консоли (рядом с
// значком не должно висеть чёрное окно), и `install` не печатает ни в консоль,
// ни в stderr: отказ вида «Access is denied» оператор не увидит, пока журнал не
// пишется на диск. Скрипт установки печатает хвост этого журнала.
func InstallLogPath(dir string) string { return filepath.Join(dir, "install.log") }

// ReportLogPath: журнал ручного репорта. Бинарник собран без консоли, и
// «report-now» в интерактивной консоли печатает в никуда: человек видит
// мелькнувшее окно и не знает, отправлен репорт или нет. Результат пишется на
// диск, и его можно прочитать удалённо.
func ReportLogPath(dir string) string { return filepath.Join(dir, "report.log") }

// PreviewPath: снимок всплывающего окна лотка. Рабочий стол лотка удалённо не
// виден; окно рисуется, снимок ложится в файл и читается как картинка.
func PreviewPath(dir string) string { return filepath.Join(dir, "popup.png") }

// PreviewLogPath: журнал рисования снимка. Окно рисуется в сеансе вошедшего
// пользователя, и журнал службы (report.log) этому процессу не дописать —
// ACE пользователей там ReadAndExecute. Файл создаётся снимком, и он читается.
func PreviewLogPath(dir string) string { return filepath.Join(dir, "preview.log") }

// ProbeLogPath: журнал поиска процесса лотка. Команды агента собраны без
// консоли, и их stdout никуда не приходит (проверено: redirect `>` в cmd даёт
// пустой файл) — диагностика пишется на диск.
func ProbeLogPath(dir string) string { return filepath.Join(dir, "probe.log") }

// PreviewFlagPath: просьба нарисовать снимок. Снимок рисует лоток: он сидит в
// интерактивном сеансе пользователя, и только там создаются окна. Служба
// (LocalSystem) окно создать не может, поэтому она пишет флаг, а лоток по
// таймеру его читает и рисует окно в свой сеанс.
func PreviewFlagPath(dir string) string { return filepath.Join(dir, "preview.flag") }

// PreviewFlagText: содержимое флага — режим и путь. Режим menu: снять меню
// (меню рисует система, и окно меню принадлежит её циклу). Режим popup: снять
// окно, которое рисуем мы.
func PreviewFlagText(mode, out string) string { return mode + " " + out }

// PreviewFlagRun: флаг со значением запроса. Один и тот же запрос, записанный
// дважды, лоток исполняет один раз: он сравнивает содержимое флага со своей
// отметкой. Совпавшее содержимое пропускалось (проверено: второй запрос
// «popup …» лоток пропустил). Запрос несёт номер: новый запрос — новый номер
func PreviewFlagRun(mode, out, nonce string) string {
	return "nonce " + nonce + " " + mode + " " + out
}

// PreviewDonePath: отметка исполненного снимка. Флаг в ProgramData создаёт
// служба, и лоток под обычным пользователем не может его ни удалить, ни
// перезаписать (проверено: флаг оставался, и каждый таймер открывал меню).
// Отметку создаёт сам лоток: по ней видно, что этот снимок уже снят
func PreviewDonePath(dir string) string { return filepath.Join(dir, "preview.done") }

// ParsePreviewFlag: режим и путь из флага. Режим без пути — путь по умолчанию
// (PreviewPath). Неизвестный режим читается как popup: новый режим не должен
// менять поведение старого агента.
func ParsePreviewFlag(text string) (mode, out string) {
	if len(text) > 6 && text[:6] == "nonce " {
		f := strings.Fields(text)
		if len(f) >= 3 {
			mode = f[2]
			if len(f) > 3 {
				out = strings.Join(f[3:], " ")
			}
			return mode, out
		}
	}
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "popup", ""
	}
	if fields[0] == "menu" || fields[0] == "popup" {
		if len(fields) > 1 {
			out = strings.Join(fields[1:], " ")
		}
		return fields[0], out
	}
	// текст без режима: это путь старого агента, режим по умолчанию
	return "popup", strings.Join(fields, " ")
}

// ParsePreviewNonce: номер запроса из флага. Флага без номера нет: старый
// агент читает такие флаги как режим и путь
func ParsePreviewNonce(text string) string {
	f := strings.Fields(text)
	if len(f) >= 2 && f[0] == "nonce" {
		return f[1]
	}
	return ""
}

// AppendReportLog: результат ручного репорта в журнал.
func AppendReportLog(dir, msg string) { appendLog(ReportLogPath(dir), msg) }

// AppendProbeLog: шаг поиска лотка в журнал.
func AppendProbeLog(dir, msg string) { appendLog(ProbeLogPath(dir), msg) }

// AppendPreviewLog: шаг рисования снимка в журнал снимка.
func AppendPreviewLog(dir, msg string) { appendLog(PreviewLogPath(dir), msg) }

// AppendInstallLog: шаг установки в журнал. Каталог создаётся заранее: первая
// запись может быть и про отказ.
func AppendInstallLog(dir, msg string) { appendLog(InstallLogPath(dir), msg) }

func appendLog(path, msg string) {
	if EnsureDir(filepath.Dir(path)) != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), msg)
}

// RequestTrayExit: служба просит лоток выйти. Флаг остаётся на диске: лоток
// поднимается новым бинарником, и флаг ставится заново при каждом обновлении.
func RequestTrayExit(dir string) error { return atomicWrite(TrayExitPath(dir), []byte("exit\n")) }

// ClearTrayExit: флаг снимается при старте службы, до подъёма лотка. Иначе
// новый лоток увидит флаг прежнего обновления и выйдет сразу.
func ClearTrayExit(dir string) error {
	if err := os.Remove(TrayExitPath(dir)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// TrayExitRequested: флаг есть — лоток выходит. Файла нет — не просили.
func TrayExitRequested(dir string) bool {
	_, err := os.Stat(TrayExitPath(dir))
	return err == nil
}

// TrayPIDPath: pid процесса лотка. Лоток пишет свой pid при старте. Служба
// снимает лоток по этому pid: лоток может быть запущен из любого пути
// (файл обновления, временный каталог, krot-install), и по одному
// «установленному» пути его не найти — на живой машине лоток сидел в сеансе
// пользователя из C:\ProgramData\krot\new.exe и
// C:\ProgramData\krot-install\t13.exe, и снятие по Program Files
// отвечало «снято лотков: 0»
func TrayPIDPath(dir string) string { return filepath.Join(dir, "tray.pid") }

// SaveTrayPID: лоток записывает свой pid.
func SaveTrayPID(dir string, pid int) error {
	return atomicWrite(TrayPIDPath(dir), []byte(fmt.Sprint(pid)+"\n"))
}

// LoadTrayPID: pid лотка с диска. Файла нет — false.
func LoadTrayPID(dir string) (int, bool) {
	raw, err := os.ReadFile(TrayPIDPath(dir))
	if err != nil {
		return 0, false
	}
	var pid int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &pid); err != nil {
		return 0, false
	}
	return pid, pid > 0
}

// ClearTrayPID: лоток снимает свой pid при выходе. Чужой pid не трогается:
// новый лоток пишет свой, и снятие старого не должно стирать запись нового
func ClearTrayPID(dir string, pid int) error {
	got, ok := LoadTrayPID(dir)
	if !ok || got != pid {
		return nil
	}
	if err := os.Remove(TrayPIDPath(dir)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// UpdatePath: флаг «проверь канал сейчас». Лоток не может установить бинарник:
// запись в Program Files требует административного токента, а лоток живёт под
// обычным пользователем. Лоток ставит флаг, службу поднимает флаг на проверку.
func UpdatePath(dir string) string { return filepath.Join(dir, "update.flag") }

// RequestUpdate: лоток просит службу проверить канал.
func RequestUpdate(dir string) error { return atomicWrite(UpdatePath(dir), []byte("update\n")) }

// TakeUpdate: флаг снимается, ответ — был ли запрос. Флаг однократный: одна
// проверка канала на один запрос, повторный запрос — повторная проверка.
func TakeUpdate(dir string) bool {
	if _, err := os.Stat(UpdatePath(dir)); err != nil {
		return false
	}
	_ = os.Remove(UpdatePath(dir))
	return true
}

// CleanOldExe: снятие прошлой версии после самообновления. Служба работает из
// krot-agent.exe, и .old ничем не занят; leftover от прежнего обновления
// (WriteExe ператирает .old только при следующем обновлении) занимает место.
func CleanOldExe(path string) error {
	if _, err := os.Stat(path + ".old"); err != nil {
		return nil // прошлой версии нет
	}
	return os.Remove(path + ".old")
}

// EnsureDir: каталог создаётся при установке и при первом прогоне; служба не
// падает из-за отсутствия папки.
func EnsureDir(dir string) error {
	return os.MkdirAll(dir, 0755)
}

// Status — то, что показывает лоток: код машины, состояние одобрения,
// результат последнего репорта и длина очереди.
type Status struct {
	Code       string `json:"code"`
	State      string `json:"state"`
	Result     string `json:"result"`
	Reason     string `json:"reason"`
	LastReport string `json:"last_report"`
	Version    string `json:"version"`
	Queue      int    `json:"queue"`
}

// Results — ограниченный набор: панель и лоток показывают одно и то же слово.
const (
	ResultOK      = "ok"
	ResultPending = "pending"
	ResultBlocked = "blocked"
	ResultRevoked = "revoked"
	ResultLimited = "limited"
	ResultUnknown = "unknown"
	ResultError   = "error"
)

func SaveStatus(path string, st *Status) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return atomicWrite(path, raw)
}

// LoadStatus: файла нет — пустой статус, не ошибка. Лоток показывает
// «агент ещё не отправлял».
func LoadStatus(path string) (*Status, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Status{}, nil
		}
		return nil, err
	}
	var st Status
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// InstallExe: бинарник кладётся атомарно (temp + rename), чтобы обрыв
// посреди записи не оставил نصف бинарник. Состояние агента установка не
// трогает: это тот же путь, что и до обновления (spec §18).
func InstallExe(src, dst string) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeExe(dst, raw)
}

// UninstallData: снятие службы не трогает данные. Машина остаётся
// опознанной, очередь непринятых снимков — на месте.
func UninstallData(dir string) error {
	if dir == "" {
		return errNoDir
	}
	return nil
}

var errNoDir = errors.New("каталог агента не задан")

// atomicWrite: temp в том же каталоге + rename. Один шаг, который
// переживает обрыв питания.
func atomicWrite(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, raw, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

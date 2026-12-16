//go:build windows

package main

// krot-setup — инсталлятор агента krot (план 2026-12-16, v2): нативное окно
// WebView2 с интерфейсом в стиле панели (ui.html, встроен через go:embed).
// Логика — internal/setup: установка/обновление с сервера, перезапуск и
// удаление службы, статус машины.
//
// Сборка: GOOS=windows CGO_ENABLED=0 — go-webview2 чистый Go, WebView2Loader
// вшит в библиотеку. Нужен WebView2 runtime (на Win10/11 ставится с Edge);
// нет его — понятное сообщение, а не тихий выход.

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ZaininDH/krot/internal/agent"
	"github.com/ZaininDH/krot/internal/setup"
	webview "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Version задаётся при сборке: -ldflags "-X main.Version=2.0.0"
var Version = "dev"

const defaultServer = "https://krot.zaininlab.ru"

//go:embed ui.html
var uiHTML string

var (
	shell32 = windows.NewLazySystemDLL("shell32.dll")
	user32  = windows.NewLazySystemDLL("user32.dll")

	procShellExecuteW = shell32.NewProc("ShellExecuteW")
	procMessageBoxW   = user32.NewProc("MessageBoxW")
)

const (
	idYes = 6
	// MB_YESNO | MB_ICONWARNING
	msgBoxStyle = 0x0004 | 0x0030
)

// appState — общее состояние интерфейса (опрос) и горутин операций.
type appState struct {
	mu         sync.Mutex
	busyOp     bool
	takingSnap bool
	snap       *setup.Snapshot
	opResult   string
	lastLines  []string
}

var (
	state     appState
	serverURL string
)

// logPath — журнал инсталлятора в %TEMP%: у GUI-процесса без консоли
// stderr никуда не приходит, и «окно не появилось» без журнала не отличить
// от «процесс молча упал».
var logPath = filepath.Join(os.TempDir(), "krot-setup.log")

func setupLog(format string, args ...any) {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// fatalMsg — ошибка показывается окном: тихий выход GUI-процесса человек
// не видит, а увидеть должен.
func fatalMsg(text string) {
	procMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("krot-setup"))),
		uintptr(0x10)) // MB_ICONERROR
}

func main() {
	// оконный цикл живёт на одной нити: Go не должен переносить её между нитями ОС
	runtime.LockOSThread()
	// паника GUI-процесса без консоли молчит: стек — в журнал, человек — в окно
	defer func() {
		if r := recover(); r != nil {
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			setupLog("паника: %v\n%s", r, buf[:n])
			fatalMsg("krot-setup: внутренняя ошибка — " + fmt.Sprint(r))
		}
	}()
	setupLog("старт: pid=%d версия=%s admin=%v аргументы=%v", os.Getpid(), Version, setup.NewMachine().IsAdmin(), os.Args[1:])
	// без прав администратора перезапускаем себя с UAC-запросом; отказ или
	// повторный запуск без прав — работаем как есть: статус видно, операции
	// ответят «нужны права администратора»
	if !setup.NewMachine().IsAdmin() && !hasFlag("--elevated") {
		if elevate(initialServer()) {
			setupLog("перезапуск с повышением прав")
			os.Exit(0)
		}
		setupLog("повышение не выполнено: продолжаем без прав администратора")
	}
	run()
}

// argValue — значение аргумента вида --name value.
func argValue(name string) string {
	argv := os.Args[1:]
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == name {
			return argv[i+1]
		}
	}
	return ""
}

func hasFlag(name string) bool {
	for _, a := range os.Args[1:] {
		if a == name {
			return true
		}
	}
	return false
}

// initialServer — адрес сервера: аргумент командной строки → реестр → дефолт.
func initialServer() string {
	if v := argValue("--server"); v != "" {
		return v
	}
	if v, err := readServerReg(); err == nil && v != "" {
		return v
	}
	return defaultServer
}

// elevate: перезапуск себя от администратора (ShellExecuteW runas).
// Возвращает true, если перезапуск запущен — текущий процесс выходит.
func elevate(server string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	params := "--elevated --server " + server
	r, _, _ := procShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("runas"))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(exe))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(params))),
		0, 1)
	return r > 32
}

func run() {
	// WebView2 runtime: без него окна не будет — скажем человеку, а не помрём молча
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		setupLog("WebView2 runtime не найден: err=%v версия=%q", err, v)
		missingWebView2()
		return
	}
	serverURL = initialServer()
	setupLog("адрес сервера: %s", serverURL)
	w := webview.NewWithOptions(webview.WebViewOptions{
		// данные WebView2 — в своём каталоге: elevated и обычный пуск не должны
		// делить профиль браузера
		DataPath: filepath.Join(os.TempDir(), "krot-setup-webview2"),
		WindowOptions: webview.WindowOptions{
			Title:  "krot — установка агента",
			Width:  780,
			Height: 660,
			Center: true,
		},
	})
	if w == nil {
		setupLog("окно webview не создано")
		fatalMsg("krot-setup: не удалось создать окно (WebView2)")
		return
	}
	defer w.Destroy()
	bindAll(w)
	w.SetHtml(uiHTML)
	setupLog("интерфейс готов, цикл событий")
	startSnapshotLoop()
	w.Run()
	setupLog("цикл событий завершён, выход")
}

// startSnapshotLoop — снимок состояния каждые 3 с: getStatus отдаёт данные из
// памяти, интерфейс не ждёт сеть.
func startSnapshotLoop() {
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for range t.C {
			state.mu.Lock()
			if state.busyOp || state.takingSnap {
				state.mu.Unlock()
				continue
			}
			state.takingSnap = true
			state.mu.Unlock()
			func() {
				defer func() {
					state.mu.Lock()
					state.takingSnap = false
					state.mu.Unlock()
				}()
				snap := makeTool().Snapshot()
				state.mu.Lock()
				state.snap = &snap
				state.mu.Unlock()
			}()
		}
	}()
}

// bindAll — мост Go↔JS: интерфейс зовёт window.<имя>(…), обёрнутое в промис.
func bindAll(w webview.WebView) {
	_ = w.Bind("getStatus", func() (map[string]any, error) { return statusJSON(), nil })
	_ = w.Bind("getServer", func() (string, error) { return serverURL, nil })
	_ = w.Bind("setServer", func(url string) (string, error) {
		url = strings.TrimSuffix(strings.TrimSpace(url), "/")
		if url == "" {
			return "", errors.New("пустой адрес")
		}
		serverURL = url
		saveServerReg(url)
		setupLog("адрес сервера: %s", url)
		return "ok", nil
	})
	_ = w.Bind("install", func() (string, error) {
		return startOp("установка/обновление", func() error { return makeTool().Update() }), nil
	})
	_ = w.Bind("restart", func() (string, error) {
		return startOp("перезапуск службы", func() error { return makeTool().Restart() }), nil
	})
	_ = w.Bind("uninstall", func() (string, error) {
		return startOp("удаление агента", func() error { return makeTool().Uninstall() }), nil
	})
	_ = w.Bind("closeApp", func() { w.Dispatch(func() { w.Terminate() }) })
}

// startOp — долгая операция в горутине; обработчик отвечает сразу, интерфейс
// подбирает состояние опросом getStatus.
func startOp(name string, fn func() error) string {
	state.mu.Lock()
	if state.busyOp {
		state.mu.Unlock()
		return "busy"
	}
	state.busyOp = true
	state.opResult = name + "…"
	state.mu.Unlock()
	setupLog("операция: %s", name)
	go func() {
		// паника операции не должна ронять инсталлятор
		defer func() {
			if r := recover(); r != nil {
				buf := make([]byte, 4096)
				n := runtime.Stack(buf, false)
				setupLog("операция %s паника: %v\n%s", name, r, buf[:n])
				state.mu.Lock()
				state.busyOp = false
				state.opResult = name + ": внутренняя ошибка — " + fmt.Sprint(r)
				state.mu.Unlock()
			}
		}()
		err := fn()
		setupLog("операция %s завершена: err=%v", name, err)
		state.mu.Lock()
		state.busyOp = false
		if err != nil {
			state.opResult = name + ": " + err.Error()
			appendLog(name + ": ошибка — " + err.Error())
		} else {
			state.opResult = name + ": готово"
			appendLog(name + ": готово")
		}
		state.mu.Unlock()
	}()
	return "started"
}

// statusJSON — всё, что показывает окно, одним снимком.
func statusJSON() map[string]any {
	m := setup.NewMachine()
	state.mu.Lock()
	snap := state.snap
	out := map[string]any{
		"server":   serverURL,
		"version":  Version,
		"admin":    m.IsAdmin(),
		"busyOp":   state.busyOp,
		"opResult": state.opResult,
		"log":      tailLines(state.lastLines, 6),
	}
	state.mu.Unlock()
	if snap != nil {
		out["serverOK"] = snap.ServerOK
		out["fleet"] = snap.ServerFleet
		out["latestVersion"] = snap.LatestVersion
		out["installed"] = snap.Installed
		out["serviceInstalled"] = snap.ServiceInstalled
		out["serviceRunning"] = snap.ServiceRunning
		if snap.Status != nil {
			out["code"] = snap.Status.Code
			out["state"] = snap.Status.State
			out["agentVersion"] = snap.Status.Version
			out["lastReport"] = snap.Status.LastReport
			out["queue"] = snap.Status.Queue
			out["reason"] = snap.Status.Reason
		}
	}
	return out
}

func tailLines(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	return lines[len(lines)-n:]
}

func appendLog(msg string) {
	state.mu.Lock()
	state.lastLines = append(state.lastLines, time.Now().Format("15:04:05")+" "+msg)
	if len(state.lastLines) > 50 {
		state.lastLines = state.lastLines[len(state.lastLines)-50:]
	}
	state.mu.Unlock()
}

// makeTool — инструмент с текущим адресом сервера; журнал операций — в состояние.
func makeTool() *setup.Tool {
	server := strings.TrimSuffix(strings.TrimSpace(serverURL), "/")
	if server == "" {
		server = defaultServer
	}
	return &setup.Tool{
		Base: server,
		HTTP: &agent.HTTPFetcher{},
		M:    setup.NewMachine(),
		Log:  appendLog,
	}
}

// missingWebView2 — рантайма нет: объясняем и предлагаем открыть страницу
// загрузки Microsoft.
func missingWebView2() {
	r, _, _ := procMessageBoxW.Call(0,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(
			"Для инсталлятора нужен рантайм Microsoft Edge WebView2.\nНа большинстве машин Windows 10/11 он ставится вместе с Edge.\n\nОткрыть страницу загрузки? (около 2 МБ, установка около минуты)"))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("krot-setup"))),
		uintptr(msgBoxStyle))
	if r == uintptr(idYes) {
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler",
			"https://go.microsoft.com/fwlink/pwdLink=MicrosoftEdgeWebView2RuntimeInstallerX64").Start()
	}
}

// реестр: адрес сервера запоминается для следующего запуска
const regPath = `Software\krot\setup`

func readServerReg() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, regPath, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue("server")
	return v, err
}

func saveServerReg(server string) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, regPath, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.SetStringValue("server", server)
}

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
	"syscall"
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
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procShellExecuteW    = shell32.NewProc("ShellExecuteW")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procGetWindowLongW   = user32.NewProc("GetWindowLongW")
	procSetWindowLongW   = user32.NewProc("SetWindowLongW")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	procSendMessageW     = user32.NewProc("SendMessageW")
	procLoadImageW       = user32.NewProc("LoadImageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procShowWindow       = user32.NewProc("ShowWindow")
	procReleaseCapture   = user32.NewProc("ReleaseCapture")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	procCreateMutexW     = kernel32.NewProc("CreateMutexW")
)

// singleInstance — мьютекс Local\krot-setup: инсталлятор один на сеанс.
func singleInstance() bool {
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Local\\krot-setup"))))
	if h == 0 {
		return true
	}
	if errno, ok := err.(syscall.Errno); ok && errno == 183 { // ERROR_ALREADY_EXISTS
		return false
	}
	return true
}

const (
	idYes = 6
	// MB_YESNO | MB_ICONWARNING
	msgBoxStyle = 0x0004 | 0x0030

	// стили и сообщения для безрамочного окна
	gwlStyle        = ^uintptr(15) // -16: GWL_STYLE
	wsCaption       = 0x00C00000
	wsThickFrame    = 0x00040000
	wsMinimizeBox   = 0x00020000
	wsMaximizeBox   = 0x00010000
	swpNomove       = 0x0002
	swpNosize       = 0x0001
	swpNozorder     = 0x0004
	swpFrameChanged = 0x0020
	wmNclButtonDown = 0x00A1
	wmSeticon       = 0x0080
	htCaption       = 2
	swMinimize      = 2
	imageIcon       = 1
	lrDefaultSize   = 0x40
	lrShared        = 0x8000
	smCxIcon        = 0x0B
	smCyIcon        = 0x0C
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
	// appHwnd — окно webview (безрамочное, с HTML-заголовком)
	appHwnd uintptr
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
	// один инсталлятор на машину: два окна — два опроса канала и путаница
	if !singleInstance() {
		procMessageBoxW.Call(0,
			uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Инсталлятор уже запущен — посмотрите на его окно."))),
			uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("krot-setup"))),
			uintptr(0x10))
		return
	}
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
	setupFrameless(w)
	bindAll(w)
	w.SetHtml(uiHTML)
	setupLog("интерфейс готов, цикл событий")
	startSnapshotLoop()
	w.Run()
	setupLog("цикл событий завершён, выход")
}

// startSnapshotLoop — снимок состояния: первый сразу при старте (иначе
// интерфейс 15 секунд показывает пустое состояние — инцидент 2026-12-23:
// «при запуске не видит ни сервер, ни агента»), дальше каждые 15 с: getStatus
// отдаёт данные из памяти, интерфейс не ждёт сеть. Частый опрос channels
// упирался в rate-limit сервера (429, инцидент 2026-12-16).
func startSnapshotLoop() {
	go func() {
		takeSnap()
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for range t.C {
			takeSnap()
		}
	}()
}

// takeSnap — один снимок. Паника здесь роняет процесс молча (горутина вне
// recover в main, окно закрывается без записи в журнал), поэтому recover:
// снимок пропускается, паника — в журнал.
func takeSnap() {
	defer func() {
		if r := recover(); r != nil {
			setupLogPanic("snapshot", r)
		}
	}()
	state.mu.Lock()
	if state.busyOp || state.takingSnap {
		state.mu.Unlock()
		return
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

// bindAll — мост Go↔JS: интерфейс зовёт window.<имя>(…), обёрнутое в промис.
// Все обработчики — под защитой recover: паника в обработчике роняет процесс
// молча (поток WebView2 не проходит через recover в main), а интерфейс видит
// только «окно закрылось». Stack — в журнал, интерфейсу — ошибка.
func bindAll(w webview.WebView) {
	_ = w.Bind("getStatus", guardMap(func() (map[string]any, error) { return statusJSON(), nil }, "getStatus"))
	_ = w.Bind("getServer", guard0(func() (string, error) { return serverURL, nil }, "getServer"))
	_ = w.Bind("setServer", guard(func(url string) (string, error) {
		url = strings.TrimSuffix(strings.TrimSpace(url), "/")
		if url == "" {
			return "", errors.New("пустой адрес")
		}
		serverURL = url
		saveServerReg(url)
		setupLog("адрес сервера: %s", url)
		return "ok", nil
	}, "setServer"))
	_ = w.Bind("install", guard0(func() (string, error) {
		setupLog("кнопка: установить/обновить")
		return startOp("установка/обновление", func() error { return makeTool().Update() }), nil
	}, "install"))
	_ = w.Bind("restart", guard0(func() (string, error) {
		setupLog("кнопка: перезапуск службы")
		return startOp("перезапуск службы", func() error { return makeTool().Restart() }), nil
	}, "restart"))
	_ = w.Bind("uninstall", guard0(func() (string, error) {
		setupLog("кнопка: удалить агента")
		return startOp("удаление агента", func() error { return makeTool().Uninstall() }), nil
	}, "uninstall"))
	_ = w.Bind("closeApp", guardVoid(func() { w.Dispatch(func() { w.Terminate() }) }, "closeApp"))
	// перетаскивание безрамочного окна: система начинается drag с точки,
	// где JS позвал нас (mousedown на HTML-заголовке); WM_NCLBUTTONDOWN
	// обрабатывает wndproc библиотеки (SetFocus + DefWindowProc)
	_ = w.Bind("dragWindow", guardVoid(func() {
		procReleaseCapture.Call()
		procSendMessageW.Call(appHwnd, wmNclButtonDown, htCaption, 0)
	}, "dragWindow"))
	_ = w.Bind("minimizeApp", guardVoid(func() { w.Dispatch(func() { procShowWindow.Call(appHwnd, swMinimize) }) }, "minimizeApp"))
}

// guard — обёртка recover для обработчика с аргументом url и возвратами (значение, error).
func guard(f func(url string) (string, error), name string) func(url string) (string, error) {
	return func(url string) (res string, err error) {
		defer func() {
			if r := recover(); r != nil {
				setupLogPanic(name, r)
				err = fmt.Errorf("внутренняя ошибка: %v", r)
			}
		}()
		return f(url)
	}
}

// guard0 — обёртка recover для обработчика без аргументов и возвратами (значение, error).
func guard0(f func() (string, error), name string) func() (string, error) {
	return func() (res string, err error) {
		defer func() {
			if r := recover(); r != nil {
				setupLogPanic(name, r)
				err = fmt.Errorf("внутренняя ошибка: %v", r)
			}
		}()
		return f()
	}
}

// guardVoid — обёртка recover для обработчика без возврата.
func guardVoid(f func(), name string) func() {
	return func() {
		defer func() {
			if r := recover(); r != nil {
				setupLogPanic(name, r)
			}
		}()
		f()
	}
}

// setupLogPanic — стек паники обработчика в журнал.
func setupLogPanic(name string, r any) {
	buf := make([]byte, 4096)
	n := runtime.Stack(buf, false)
	setupLog("binding %s: паника %v\n%s", name, r, buf[:n])
}

// guardMap — обёртка recover для обработчика, отдающего снимок состояния.
func guardMap(f func() (map[string]any, error), name string) func() (map[string]any, error) {
	return func() (m map[string]any, err error) {
		defer func() {
			if r := recover(); r != nil {
				setupLogPanic(name, r)
				err = fmt.Errorf("внутренняя ошибка: %v", r)
			}
		}()
		return f()
	}
}

// setupFrameless: убираем стандартный заголовок стилями (без WS_CAPTION и
// WS_THICKFRAME нелицевая область исчезает — подкласс не нужен) и вшиваем
// свою иконку. Заголовок — HTML (ui.html); перетаскивание — dragWindow →
// WM_NCLBUTTONDOWN/HTCAPTION, которое обрабатывает wndproc библиотеки.
//
// Подкласс окна раньше был — и это ломало кнопки: если SetWindowLongPtrW
// возвращает 0 (у окна только class-proc), перехватчик гасит все сообщения,
// до которых добирался бы wndproc библиотеки. Инцидент 2026-12-16.
func setupFrameless(w webview.WebView) {
	appHwnd = uintptr(w.Window())
	if appHwnd == 0 {
		setupLog("Window() вернул 0: рамочный режим")
		return
	}
	style, _, _ := procGetWindowLongW.Call(appHwnd, gwlStyle)
	style &^= uintptr(wsCaption | wsThickFrame | wsMinimizeBox | wsMaximizeBox)
	procSetWindowLongW.Call(appHwnd, gwlStyle, style)
	procSetWindowPos.Call(appHwnd, 0, 0, 0, 0, 0,
		uintptr(swpNomove|swpNosize|swpNozorder|swpFrameChanged))
	// иконка: taskbar и Alt-Tab (файл .exe получает её из ресурсов сборки)
	hInst, _, _ := procGetModuleHandle.Call(0)
	cx, _, _ := procGetSystemMetrics.Call(smCxIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCyIcon)
	icon, _, _ := procLoadImageW.Call(hInst, imageIcon, imageIcon, cx, cy, lrDefaultSize|lrShared)
	if icon != 0 {
		procSendMessageW.Call(appHwnd, wmSeticon, 1, icon) // ICON_BIG
		procSendMessageW.Call(appHwnd, wmSeticon, 0, icon) // ICON_SMALL
	}
	setupLog("безрамочное окно стилями: style=0x%x иконка=%d", style, icon)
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
		} else {
			state.opResult = name + ": готово"
		}
		state.mu.Unlock()
		// appendLog сам берёт state.mu: вызов под захваченным мьютексом —
		// самодедлок на нерентрабетном sync.Mutex. Горутина операции примерзала
		// насмерть с захваченным мьютексом, и UI-поток вставал на следующем
		// getStatus или клике кнопки («кнопки не работают, всё зависает»,
		// инцидент 2026-12-23). Журнал — после освобождения.
		if err != nil {
			appendLog(name + ": ошибка — " + err.Error())
		} else {
			appendLog(name + ": готово")
		}
	}()
	return "started"
}

// statusJSON — всё, что показывает окно, одним снимком.
// statusJSON — всё, что показывает окно. Локальные проверки (агент, служба,
// статус — SCM и файлы, без сети) делаются свежими на каждый опрос: снимок
// состояния берётся раз в 15 с и во время операции пропускается (busyOp),
// поэтому состояние службы из него устаревало — панель показывала «остановлена»
// для живой службы (инцидент 2026-12-23). Из снимка — только сетевые поля.
func statusJSON() map[string]any {
	m := setup.NewMachine()
	out := map[string]any{
		"server":           serverURL,
		"version":          Version,
		"admin":            m.IsAdmin(),
		"installed":        m.AgentInstalled(),
		"serviceInstalled": m.ServiceInstalled(),
		"serviceRunning":   m.ServiceRunning(),
	}
	if st, err := m.ReadStatus(); err == nil {
		out["code"] = st.Code
		out["state"] = st.State
		out["agentVersion"] = st.Version
		out["lastReport"] = st.LastReport
		out["queue"] = st.Queue
		out["reason"] = st.Reason
	}
	state.mu.Lock()
	out["busyOp"] = state.busyOp
	out["opResult"] = state.opResult
	out["log"] = tailLines(state.lastLines, 6)
	snap := state.snap
	state.mu.Unlock()
	if snap != nil {
		out["serverOK"] = snap.ServerOK
		out["fleet"] = snap.ServerFleet
		out["latestVersion"] = snap.LatestVersion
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
	// шаги операций — и в файл: если процесс умрёт посреди операции,
	// журнал покажет последний шаг до смерти (инциденты 2026-12-16)
	setupLog("шаг: %s", msg)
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

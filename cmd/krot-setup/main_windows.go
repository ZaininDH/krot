//go:build windows

package main

// krot-setup — инсталлятор агента krot с окном и статусом (план
// 2026-12-16): установка свежего агента с сервера, обновление существующей
// установки, перезапуск и снятие службы, состояние машины в реальном времени.
//
// Реализация — прямые вызовы user32/shell32/gdi32 по образцу лотка агента:
// CGO_ENABLED=0, без манифеста Common Controls, окно фиксированного размера.
// Долгие операции (скачивание, служба) идут в горутине; интерфейс не
// блокируется, результат приходит сообщением в оконную процедуру.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ZaininDH/krot/internal/agent"
	"github.com/ZaininDH/krot/internal/setup"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// logPath — журнал инсталлятора в %TEMP%: stderr GUI-процесса, собранного
// без консоли, никуда не приходит, и «окно не появилось» без журнала
// не отличить от «процесс молча упал».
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

// Version задаётся при сборке: -ldflags "-X main.Version=1.0.0"
var Version = "dev"

const defaultServer = "https://krot.zaininlab.ru"

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
	procCreateSolidBrush      = gdi32.NewProc("CreateSolidBrush")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procSetBkMode             = gdi32.NewProc("SetBkMode")
	procSetTextColor          = gdi32.NewProc("SetTextColor")
	procSetBkColor            = gdi32.NewProc("SetBkColor")
	procFillRect              = user32.NewProc("FillRect")
	procFrameRect             = user32.NewProc("FrameRect")
	procDrawTextW             = user32.NewProc("DrawTextW")
	procInvalidateRect        = user32.NewProc("InvalidateRect")
	procIsWindowEnabled       = user32.NewProc("IsWindowEnabled")

	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procSetWindowTextW      = user32.NewProc("SetWindowTextW")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procGetWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	procEnableWindow        = user32.NewProc("EnableWindow")
	procSendMessageW        = user32.NewProc("SendMessageW")
	procSetTimer            = user32.NewProc("SetTimer")
	procKillTimer           = user32.NewProc("KillTimer")
	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procAdjustWindowRectEx  = user32.NewProc("AdjustWindowRectEx")
	procCreateFontW         = gdi32.NewProc("CreateFontW")
	procShellExecuteW       = shell32.NewProc("ShellExecuteW")
)

// коды сообщений и флаги (winuser.h / windef.h)
const (
	wmCreate  = 0x0001
	wmDestroy = 0x0002
	wmClose   = 0x0010
	wmCommand = 0x0111
	wmTimer   = 0x0113
	wmSetFont = 0x0030
	wmAppDone = 0x8001 // воркер закончил: обновить интерфейс
	wmAppSnap = 0x8002 // снимок состояния готов

	wsChild    = 0x40000000
	wsVisible  = 0x10000000
	wsBorder   = 0x00800000
	wsVscroll  = 0x00200000
	wsCaption  = 0x00C00000
	wsSysmenu  = 0x00080000
	wsMinimize = 0x00020000
	wsTabstop  = 0x00010000

	esAutohscroll = 0x0080
	esMultiline   = 0x0004
	esReadonly    = 0x0800
	esAutovscroll = 0x0040

	mbYesno      = 0x0004
	mbIconQ      = 0x0020
	idYes        = 6
	swShowNormal = 1

	timerID = 1
)

// идентификаторы элементов управления
const (
	idServerEdit = 100
	idBtnInstall = 101
	idBtnRestart = 102
	idBtnRemove  = 103
	idBtnClose   = 104
)

// рисование и цвета сообщений (winuser.h)
const (
	bsOwnerdraw       = 0x0000000B
	wmDrawItem        = 0x0231
	wmCtcolorstatic   = 0x0138
	wmCtcoloredit     = 0x0133
	odsSelected       = 0x00000001
	dtFlags           = 0x01 | 0x04 | 0x20 | 0x800 // DT_CENTER|DT_VCENTER|DT_SINGLELINE|DT_NOPREFIX
	bkModeTransparent = 1
	darkModeAttr      = 20 // DWMWA_USE_IMMERSIVE_DARK_MODE; 19 — на старых сборках
)

// палитра панели krot (web/src/index.css :root) — окно инсталлятора в том же
// стиле: тёмная база, стальной акцент, приглушённые подписи
var (
	cBg            uintptr // background #16171a
	cCard          uintptr // card #1c1d20
	cSecondary     uintptr // secondary #222427
	cSecondaryDown uintptr // нажатие вторичной кнопки #2a2c30
	cPrimary       uintptr // primary #6f8fc4
	cPrimaryDown   uintptr // нажатие акцентной кнопки
	cText          uintptr // foreground #d6d8dc
	cMuted         uintptr // muted-foreground #8d9096
	cBorder        uintptr // border #2c2e32
	cOnPrimary     uintptr // primary-foreground #10131a
)

var (
	brBg, brCard, brSecondary, brSecondaryDown     uintptr
	brPrimary, brPrimaryDown, brBorder, brDisabled uintptr
	fntUI, fntUIBold, fntMono                      uintptr
	// btnInstallLabel — надпись главной кнопки: «Установить» или «Обновить»
	btnInstallLabel = "&Установить агент"
)

// rgb — COLORREF: 0x00BBGGRR (младший байт — красный).
func rgb(r, g, b int) uintptr {
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

// initPalette — палитра и кисти/шрифты: до регистрации класса окна
// ( brushes класса — тёмный фон).
func initPalette() {
	cBg = rgb(0x16, 0x17, 0x1a)
	cCard = rgb(0x1c, 0x1d, 0x20)
	cSecondary = rgb(0x22, 0x24, 0x27)
	cSecondaryDown = rgb(0x2a, 0x2c, 0x30)
	cPrimary = rgb(0x6f, 0x8f, 0xc4)
	cPrimaryDown = rgb(0x5d, 0x79, 0xa9)
	cText = rgb(0xd6, 0xd8, 0xdc)
	cMuted = rgb(0x8d, 0x90, 0x96)
	cBorder = rgb(0x2c, 0x2e, 0x32)
	cOnPrimary = rgb(0x10, 0x13, 0x1a)
	brBg = mkBrush(cBg)
	brCard = mkBrush(cCard)
	brSecondary = mkBrush(cSecondary)
	brSecondaryDown = mkBrush(cSecondaryDown)
	brPrimary = mkBrush(cPrimary)
	brPrimaryDown = mkBrush(cPrimaryDown)
	brBorder = mkBrush(cBorder)
	brDisabled = mkBrush(cCard)
	fntUI = mkFont("Segoe UI", -12, 400)
	fntUIBold = mkFont("Segoe UI", -15, 700)
	fntMono = mkFont("Consolas", -13, 400)
}

func mkBrush(color uintptr) uintptr {
	h, _, _ := procCreateSolidBrush.Call(uintptr(color))
	return h
}

// mkFont: Segoe UI и Consolas — ближайшие к шрифтам панели (Inter,
// JetBrains Mono) в наборе Windows.
func mkFont(face string, height, weight int32) uintptr {
	f, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0,
		1, // DEFAULT_CHARSET
		2, // OUT_TT_PRECIS
		0, // CLIP_DEFAULT_PRECIS
		5, // ANTIALIASED_QUALITY
		0,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(face))))
	return f
}

// состояние приложения: общий раздел UI-потока и воркеров
type appState struct {
	mu        sync.Mutex
	busyOp    bool            // идёт установка/обновление/перезапуск/удаление
	busySnap  bool            // идёт снимок состояния
	snap      *setup.Snapshot // последний снимок
	opResult  string          // результат последней операции
	lastLines []string        // журнал операций (хвост)
}

var (
	state                                                       appState
	hwndMain                                                    uintptr
	hwndServerEdit, hwndStatusEdit, hwndProgress                uintptr
	hwndBtnInstall, hwndBtnRestart, hwndBtnRemove, hwndBtnClose uintptr
	hFont                                                       uintptr
)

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
		0, uintptr(swShowNormal))
	return r > 32
}

func run() {
	server := initialServer()

	initPalette()
	hInst, _, _ := procGetModuleHandleW.Call(0)
	appHInst = hInst
	cls := windows.StringToUTF16Ptr("krot-setup-window")
	wc := wndClassEx{
		size:      uint32(unsafe.Sizeof(wndClassEx{})),
		wndProc:   syscall.NewCallback(wndProc),
		hInstance: hInst,
		class:     cls,
		hBack:     brBg, // тёмный фон класса: клиент за элементами
	}
	if r, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		setupLog("класс окна не зарегистрирован")
		fatalMsg("krot-setup: класс окна не зарегистрирован")
		os.Exit(1)
	}

	// размер окна: клиентская область 624×480, рамка Windows прибавит свою.
	// WS_VISIBLE обязателен: без него окно создаётся скрытым — процесс жив,
	// цикла сообщений не видно, окна нет (инцидент 2026-12-16)
	const cw, ch = 624, 480
	style := uint32(wsCaption | wsSysmenu | wsMinimize | wsVisible)
	var rc rect = rect{right: cw, bottom: ch}
	procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), uintptr(style), 0, 0)

	hFont = fntUI

	title := "krot — установка агента"
	if Version != "dev" {
		title += " (" + Version + ")"
	}
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(title))),
		uintptr(style), 0, 0,
		uintptr(int32(rc.right)-int32(rc.left)), uintptr(int32(rc.bottom)-int32(rc.top)),
		0, 0, hInst, 0)
	if hwnd == 0 {
		setupLog("окно не создано")
		fatalMsg("krot-setup: окно не создано")
		os.Exit(1)
	}
	hwndMain = hwnd
	// тёмная строка заголовка (Win10 20H1+; на старых сборках — атрибут 19)
	useDark := int32(1)
	if r, _, _ := procDwmSetWindowAttribute.Call(hwnd, uintptr(darkModeAttr),
		uintptr(unsafe.Pointer(&useDark)), 4); r != 0 {
		procDwmSetWindowAttribute.Call(hwnd, uintptr(darkModeAttr-1),
			uintptr(unsafe.Pointer(&useDark)), 4)
	}
	setupLog("окно создано: hwnd=%d, элементы управления", hwnd)
	createControls(hwnd, server)
	setupLog("элементы созданы, цикл сообщений")

	procSetTimer.Call(hwnd, uintptr(timerID), 2000, 0)
	refreshSnapshot()

	for {
		var m msg
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if ret == 0 || ret == ^uintptr(0) {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	setupLog("цикл сообщений завершён, выход")
}

// wndProc: разбор сообщений окна. Кнопки запускают операции в горутинах,
// результат приходит сообщением wmAppDone/wmAppSnap.
func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmCommand:
		id := wParam & 0xFFFF
		switch id {
		case idBtnInstall:
			// инструмент собирается в потоке интерфейса: адрес сервера
			// читается из поля ввода, это не работа воркера
			tool := makeTool()
			runOperation("установка/обновление", func() error { return tool.Update() })
		case idBtnRestart:
			tool := makeTool()
			runOperation("перезапуск службы", func() error { return tool.Restart() })
		case idBtnRemove:
			r, _, _ := procMessageBoxW.Call(hwnd,
				uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(
					"Удалить агента? Служба и автозапуск будут сняты, данные (agent.json, очередь снимков) останутся."))),
				uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("krot"))),
				uintptr(mbYesno|mbIconQ))
			if r == uintptr(idYes) {
				tool := makeTool()
				runOperation("удаление агента", func() error { return tool.Uninstall() })
			}
		case idBtnClose:
			procDestroyWindow.Call(hwnd)
		}
		return 0
	case wmTimer:
		if wParam&0xFFFF == timerID {
			refreshSnapshot()
		}
		return 0
	case wmAppDone:
		state.mu.Lock()
		res := state.opResult
		state.mu.Unlock()
		setButtonsEnabled(true)
		if res != "" {
			setEdit(hwndProgress, res)
		}
		updateUI()
		refreshSnapshot()
		return 0
	case wmAppSnap:
		updateUI()
		return 0
	case wmDrawItem:
		drawButton(lParam)
		return 0
	case wmCtcolorstatic:
		// подписи и поле статуса: тёмный фон. Статус — цвет карточки,
		// подписи — цвет окна, текст приглушённый
		if lParam == hwndStatusEdit {
			procSetBkColor.Call(wParam, uintptr(cCard))
			procSetTextColor.Call(wParam, uintptr(cText))
			return brCard
		}
		procSetBkColor.Call(wParam, uintptr(cBg))
		procSetTextColor.Call(wParam, uintptr(cMuted))
		return brBg
	case wmCtcoloredit:
		procSetBkColor.Call(wParam, uintptr(cCard))
		procSetTextColor.Call(wParam, uintptr(cText))
		return brCard
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, uintptr(timerID))
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

// createControls: элементы управления и раскладка (клиент 624×480).
func createControls(hwnd uintptr, server string) {
	static := uint32(wsChild | wsVisible)
	edit := uint32(wsChild | wsVisible | wsBorder | esAutohscroll)
	statusStyle := uint32(wsChild | wsVisible | wsBorder | wsVscroll | esMultiline | esReadonly | esAutovscroll)
	btn := uint32(wsChild | wsVisible | wsTabstop | bsOwnerdraw)

	hwndServerEdit = mkControl(hwnd, "EDIT", "", edit, 76, 12, 532, 24, idServerEdit)
	mkControl(hwnd, "STATIC", "Сервер:", static, 12, 16, 60, 20, 0)
	hwndStatusEdit = mkControl(hwnd, "EDIT", "", statusStyle, 12, 46, 596, 336, 0)
	hwndProgress = mkControl(hwnd, "STATIC", "Готов.", static, 12, 390, 596, 20, 0)
	hwndBtnInstall = mkControl(hwnd, "BUTTON", "&Установить агент", btn, 12, 418, 180, 32, idBtnInstall)
	hwndBtnRestart = mkControl(hwnd, "BUTTON", "&Перезапустить службу", btn, 200, 418, 180, 32, idBtnRestart)
	hwndBtnRemove = mkControl(hwnd, "BUTTON", "&Удалить агента", btn, 388, 418, 140, 32, idBtnRemove)
	hwndBtnClose = mkControl(hwnd, "BUTTON", "За&крыть", btn, 536, 418, 72, 32, idBtnClose)
	for _, h := range []uintptr{hwndServerEdit, hwndStatusEdit, hwndProgress,
		hwndBtnInstall, hwndBtnRestart, hwndBtnRemove, hwndBtnClose} {
		if h != 0 {
			procSendMessageW.Call(h, uintptr(wmSetFont), hFont, 1)
		}
	}
	// статус — моноширинный: коды машин и версии в нём, как в панели
	if hwndStatusEdit != 0 {
		procSendMessageW.Call(hwndStatusEdit, uintptr(wmSetFont), fntMono, 1)
	}
	setEdit(hwndServerEdit, server)
}

// appHInst — экземпляр модуля: элементы управления создаются с ним.
var appHInst uintptr

func mkControl(parent uintptr, class, text string, style uint32, x, y, w, h, id uintptr) uintptr {
	hw, _, _ := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(class))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))),
		uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, appHInst, 0)
	return hw
}

// makeTool: инструмент с адресом из поля ввода; журнал операций — в состояние.
func makeTool() *setup.Tool {
	server := strings.TrimSuffix(strings.TrimSpace(readServerEdit()), "/")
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

// runOperation: долгая операция в горутине; интерфейс не блокируется.
func runOperation(name string, fn func() error) {
	saveServerReg(readServerEdit())
	state.mu.Lock()
	if state.busyOp {
		state.mu.Unlock()
		return
	}
	state.busyOp = true
	state.opResult = name + "…"
	state.mu.Unlock()
	setButtonsEnabled(false)
	setEdit(hwndProgress, state.opResult)
	setupLog("операция: %s", name)
	go func() {
		// паника воркера не должна ронять окно инсталлятора
		defer func() {
			if r := recover(); r != nil {
				state.mu.Lock()
				state.busyOp = false
				state.opResult = name + ": внутренняя ошибка — " + fmt.Sprint(r)
				state.mu.Unlock()
				procPostMessageW.Call(hwndMain, wmAppDone, 0, 0)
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
		procPostMessageW.Call(hwndMain, wmAppDone, 0, 0)
	}()
}

// refreshSnapshot: снимок состояния в горутине (HTTP не должен ждать UI).
func refreshSnapshot() {
	state.mu.Lock()
	if state.busyOp || state.busySnap {
		state.mu.Unlock()
		return
	}
	state.busySnap = true
	state.mu.Unlock()
	tool := makeTool() // поток интерфейса: адрес сервера из поля ввода
	go func() {
		defer func() {
			if r := recover(); r != nil {
				state.mu.Lock()
				state.busySnap = false
				state.mu.Unlock()
				procPostMessageW.Call(hwndMain, wmAppSnap, 0, 0)
			}
		}()
		snap := tool.Snapshot()
		state.mu.Lock()
		state.busySnap = false
		state.snap = &snap
		state.mu.Unlock()
		procPostMessageW.Call(hwndMain, wmAppSnap, 0, 0)
	}()
}

func setButtonsEnabled(on bool) {
	for _, h := range []uintptr{hwndBtnInstall, hwndBtnRestart, hwndBtnRemove} {
		if h != 0 {
			procEnableWindow.Call(h, uintptr(boolTrue(on)))
			procInvalidateRect.Call(h, 0, 1)
		}
	}
}

func boolTrue(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// updateUI: текст статуса из последнего снимка; подпись кнопки установки.
func updateUI() {
	if hwndStatusEdit == 0 {
		return
	}
	state.mu.Lock()
	snap := state.snap
	state.mu.Unlock()
	setEdit(hwndStatusEdit, statusText(snap))
	if hwndBtnInstall != 0 && snap != nil {
		label := "&Установить агент"
		if snap.Installed || snap.ServiceInstalled {
			label = "&Обновить агент"
		}
		btnInstallLabel = label
		procInvalidateRect.Call(hwndBtnInstall, 0, 1)
	}
}

// statusText: сводка для окна.
func statusText(s *setup.Snapshot) string {
	if s == nil {
		return "Состояние ещё не получено…"
	}
	var b strings.Builder
	if s.ServerOK {
		b.WriteString("Сервер:   связь есть")
		if s.ServerFleet != "" {
			b.WriteString(" · парк " + s.ServerFleet)
		}
		b.WriteString("\n")
	} else {
		b.WriteString("Сервер:   нет связи или сервер не отвечает\n")
	}
	if s.Installed {
		b.WriteString("Агент:    установлен")
		if s.Status != nil && s.Status.Version != "" {
			b.WriteString(" · " + s.Status.Version)
		}
		b.WriteString("\n")
	} else {
		b.WriteString("Агент:    не установлен\n")
	}
	switch {
	case !s.ServiceInstalled:
		b.WriteString("Служба:   не установлена\n")
	case s.ServiceRunning:
		b.WriteString("Служба:   работает\n")
	default:
		b.WriteString("Служба:   остановлена\n")
	}
	if s.Status != nil && s.Status.Code != "" {
		line := "Машина:   " + s.Status.Code
		if s.Status.State != "" {
			line += " · " + s.Status.State
		}
		if s.Status.LastReport != "" {
			line += " · репорт " + strings.TrimSuffix(s.Status.LastReport, "Z") + " UTC"
		}
		if s.Status.Queue > 0 {
			line += fmt.Sprintf(" · очередь %d", s.Status.Queue)
		}
		if s.Status.Reason != "" {
			line += " · " + s.Status.Reason
		}
		b.WriteString(line + "\n")
	}
	if s.LatestVersion != "" {
		b.WriteString("Канал:    последняя версия " + s.LatestVersion + "\n")
	}
	state.mu.Lock()
	n := len(state.lastLines)
	if n > 3 {
		n = 3
	}
	lines := state.lastLines
	state.mu.Unlock()
	if n > 0 {
		b.WriteString("\nПоследнее:\n")
		for _, l := range lines[len(lines)-n:] {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

func appendLog(msg string) {
	state.mu.Lock()
	state.lastLines = append(state.lastLines, time.Now().UTC().Format("15:04:05")+" "+msg)
	if len(state.lastLines) > 50 {
		state.lastLines = state.lastLines[len(state.lastLines)-50:]
	}
	state.mu.Unlock()
}

// setEdit/getEdit: текст элемента управления.
func setEdit(h uintptr, s string) {
	if h != 0 {
		procSetWindowTextW.Call(h, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(s))))
	}
}

func readServerEdit() string {
	if hwndServerEdit == 0 {
		return ""
	}
	n, _, _ := procGetWindowTextLength.Call(hwndServerEdit)
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(hwndServerEdit, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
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

// drawItemStruct — DRAWITEMSTRUCT из winuser.h: owner-draw кнопка приходит
// рисующему окну.
type drawItemStruct struct {
	hwndItem   uintptr
	itemID     uint32
	itemStatus uint32
	hdc        uintptr
	rcItem     rect
	itemData   uintptr
}

// drawButton: owner-draw кнопка в стиле панели — тёмная, со стальной
// рамкой; главная — акцентным фоном; нажатие чуть темнее; заблокированная
// приглушена.
func drawButton(lParam uintptr) {
	// Преобразование uintptr → unsafe.Pointer здесь безопасно и является
	// стандартным для Win32 на Go: буфер DRAWITEMSTRUCT принадлежит системе
	// во время доставки WM_DRAWITEM и жив до возврата из wndProc. Проверка
	// vet unsafeptr не может этого знать — предупреждение ложное.
	dis := (*drawItemStruct)(unsafe.Pointer(lParam))
	if dis.hdc == 0 {
		return
	}
	enabled, _, _ := procIsWindowEnabled.Call(dis.hwndItem)
	pressed := dis.itemStatus&odsSelected != 0
	primary := dis.itemID == idBtnInstall
	bg := brSecondary
	fg := cText
	switch {
	case enabled == 0:
		bg, fg = brDisabled, cMuted
	case primary:
		bg, fg = brPrimary, cOnPrimary
		if pressed {
			bg = brPrimaryDown
		}
	default:
		if pressed {
			bg = brSecondaryDown
		}
	}
	rc := dis.rcItem
	procFillRect.Call(dis.hdc, uintptr(unsafe.Pointer(&rc)), bg)
	if !primary && enabled != 0 {
		procFrameRect.Call(dis.hdc, uintptr(unsafe.Pointer(&rc)), brBorder)
	}
	procSelectObject.Call(dis.hdc, fntUI)
	procSetBkMode.Call(dis.hdc, uintptr(bkModeTransparent))
	procSetTextColor.Call(dis.hdc, uintptr(fg))
	text := strings.ReplaceAll(buttonText(dis.itemID), "&", "")
	procDrawTextW.Call(dis.hdc, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))), ^uintptr(0),
		uintptr(unsafe.Pointer(&rc)), uintptr(dtFlags))
}

func buttonText(id uint32) string {
	switch id {
	case idBtnInstall:
		return btnInstallLabel
	case idBtnRestart:
		return "&Перезапустить службу"
	case idBtnRemove:
		return "&Удалить агента"
	case idBtnClose:
		return "За&крыть"
	}
	return ""
}

type rect struct {
	left, top, right, bottom int32
}

type wndClassEx struct {
	size      uint32
	style     uint32
	wndProc   uintptr
	cbCls     int32
	cbWnd     int32
	hInstance uintptr
	hIcon     uintptr
	hCursor   uintptr
	hBack     uintptr
	menu      *uint16
	class     *uint16
	hIconSm   uintptr
}

// msg: MSG из windef.h. Разметка Go совпадает с разметкой Windows на amd64
type msg struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	x, y     int32
	reserved int32
}

//go:build windows

package main

// Значок в лотке: код машины, результат последнего репорта, «отправить
// сейчас» и «открыть панель». Лоток — часть пользовательского сеанса: служба
// сидит в сеансе служб и значок показать не может.
//
// Реализация — прямые вызовы user32/shell32/gdi32: окно только для сообщений,
// значок через Shell_NotifyIcon. Никаких зависимостей с манифестом Common
// Controls: приложение собирается CGO_ENABLED=0 без .manifest, и лоток не
// падает в сеансе служб.

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ZaininDH/krot/internal/agent"
	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap        = gdi32.NewProc("CreateBitmap")
	procCreateIconIndirect  = user32.NewProc("CreateIconIndirect")
	procDestroyIcon         = user32.NewProc("DestroyIcon")
	procCreateMutexW        = kernel32.NewProc("CreateMutexW")
	procGetProcAddress      = kernel32.NewProc("GetProcAddress")
	procSetTimer            = user32.NewProc("SetTimer")
	procKillTimer           = user32.NewProc("KillTimer")
)

// коды сообщений и флаги Shell_NotifyIcon (shellapi.h)
const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmTimer         = 0x0113
	wmUserTray      = 0x0400
	wmLButtonUp     = 0x0202
	wmRButtonDown   = 0x0204
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x0104
	ninSelect       = 0x0400
	ninKeySelect    = 0x0401
	wmLButtonDblClk = 0x0203

	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVer     = 4
	nifMessage    = 0x1
	nifIcon       = 0x2
	nifTip        = 0x4
	nifShowTip    = 0x40
	version4      = 4
	tpmRetup      = 0x100
	tpmRightBtn   = 0x2
	hwndMessage   = uintptr(0xFFFFFFFFFFFFFFFA)
	iconSize      = 16
	menuSend      = 1
	menuPanel     = 2
	menuExit      = 3
	menuUpdate    = 4
	menuInfo      = 5 // строка-сводка: её нельзя выбрать
	mfGrayed      = 0x1
	mfDisabled    = 0x2
	mfSeparator   = 0x800
	mfOwnerDraw   = 0x1000
	odsSelected   = 0x0001
	odsChecked    = 0x0008
	odsDisabled   = 0x0004
	wmInitMenu    = 0x0029
	wmInitMenuPop = 0x00F1
	wmCommand     = 0x0111
	wmMeasureItem = 0x002C
	wmDrawItem    = 0x002B
	// ordinal-экспорты uxtheme.dll: публичных имён нет,Explorer и Electron их
	// используют; 135 = SetPreferredAppMode, 136 = FlushMenuThemes
	ordSetPreferredAppMode = 135
	ordFlushMenuThemes     = 136
	appModeForceDark       = 2
	menuGutter             = 22 // левое поле строки: место под галочку, рисуем свою полосу
	menuPad                = 4
	menuRowH               = 30
	// кадр снимка меню: рамка темы и разделители. Величины приблизительные —
	// кадр берётся с запасом, лишнее по краи не исказит рисунок
	menuBorder     = 6
	menuSepH       = 9
	menuCaptureX   = 60 // меню ставится сюда, чтобы кадр целиком влез в экран
	menuCaptureY   = 60
	menuCaptureMs  = 400
	captureTimerID = 8
	previewTimerID = 7
	previewPollMs  = 10000
)

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guid             [16]byte
}

// лоток один на процесс: окно, значок и данные значка общие
var (
	trayWnd   uintptr
	menuWnd   uintptr
	trayNID   notifyIconData
	trayIconH uintptr
	trayMu    sync.Mutex
	trayDeps  *agent.Deps
	trayDir   string
)

// singleInstance: лоток один на сеанс. Служба поднимает лоток при старте, и
// HKLM Run поднимает его при входе; второй прогон того же сеанса выходит
// сразу, иначе в лотке два значка. Мьютекс Local\ — на сеанс, прав на
// Global\ у обычного пользователя нет.
func singleInstance() bool {
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Local\\krot-agent-tray"))))
	if h == 0 {
		return true
	}
	if errno, ok := err.(syscall.Errno); ok && errno == 183 {
		return false
	}
	return true
}

func trayMain(dir string) int {
	// окно сообщений живёт на одном потоке: лоток требует потока с очередью
	// сообщений, и Go не должен переносить этот поток между нитями ОС
	runtime.LockOSThread()
	d, err := depsLite(dir)
	if err != nil {
		// журнал лотка — stdout, который передаёт служба; этот путь без
		// deps, и лоток не может дописать файл службы
		fmt.Println("лоток:", err)
		return 1
	}
	trayDeps = d
	trayDir = dir
	if !singleInstance() {
		d.Log("лоток: значок уже показан в этом сеансе")
		return 0
	}

	hIcon := trayIconHandle()
	if hIcon == 0 {
		d.Log("лоток: значок не создан")
		return 1
	}
	// паника лотка записывается в журнал лотка: stderr GUI-процесса никуда не
	// идёт, и лоток, упавший при рисовании снимка, не оставил ни причины, ни
	// кадра (проверено: журнал обрывается на «рисую», процесс исчезает,
	// popup.png 0 байт)
	defer func() {
		if r := recover(); r != nil {
			d.Log("лоток: паника " + fmt.Sprint(r) + " | стек " +
				strings.ReplaceAll(string(debug.Stack()), "\n", " "))
		}
	}()
	trayIconH = hIcon

	if err := forceDarkMenus(); err != nil {
		d.Log("лоток: тёмное меню недоступно: " + err.Error())
	}
	ensureMenuFont()
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cls := windows.StringToUTF16Ptr("krot-agent-tray")
	wc := wndClassEx{
		size:      uint32(unsafe.Sizeof(wndClassEx{})),
		wndProc:   syscall.NewCallback(trayWndProc),
		hInstance: hInst,
		class:     cls,
	}
	if r, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		d.Log("лоток: класс окна не зарегистрирован")
		return 1
	}
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 0,
		hwndMessage, 0, 0, 0)
	// диагностика создания окна остаётся в win-test: она падает при
	// отсутствии кода ошибки, и лоток из-за неё не поднимается
	if hwnd == 0 {
		d.Log("лоток: окно не создано")
		return 1
	}
	trayWnd = hwnd
	// окно-владелец меню. Сообщения owner-draw (WM_MEASUREITEM/WM_DRAWITEM)
	// доставляются владельцу меню, и на message-only окне лотка они не
	// приходят: в журнале окна есть WM_INITMENU и WM_INITMENUPOPUP, а
	// MEASUREITEM/DRAWITEM нет, и меню рисовалось полосами без текста. Окно
	// невидимое (WS_POPUP без WS_VISIBLE, размер 0)
	// владелец меню создаётся видимым и нулевого размера вне экрана: меню,
	// которому владельец — message-only окно, кладётся сразу (проверено на
	// живом клике дважды: меню вспыхивает и закрывается, TrackPopupMenu
	// возвращает 0)
	mw, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), 0,
		wsPopup|wsVisible, ^uintptr(0)>>1, 0, 0, 0, 0, 0, hInst, 0)
	if mw != 0 {
		menuWnd = mw
		agent.AppendPreviewLog(dir, fmt.Sprintf("владелец меню: hwnd=%#x", mw))
	}
	// снимок окна лотка рисует этот процесс: только он сидит в интерактивном
	// сеансе. Служба просит снимок флагом, лоток проверяет флаг по таймеру
	tid, _, _ := procSetTimer.Call(hwnd, uintptr(previewTimerID), uintptr(previewPollMs), 0)
	agent.AppendPreviewLog(dir, fmt.Sprintf("таймер снимка: id=%d hwnd=%#x tid=%#x poll=%d",
		previewTimerID, hwnd, tid, previewPollMs))

	trayNID = notifyIconData{}
	trayNID.cbSize = uint32(unsafe.Sizeof(trayNID))
	trayNID.hWnd = hwnd
	trayNID.uID = 1
	trayNID.uFlags = nifMessage | nifIcon | nifTip
	trayNID.uCallbackMessage = wmUserTray
	trayNID.hIcon = hIcon
	setTip(&trayNID, agent.TrayTooltip(loadStatus(dir)))
	ok, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&trayNID)))
	d.Log("лоток: NIM_ADD = " + fmt.Sprint(ok))
	if ok == 0 {
		d.Log("лоток: значок не добавлен")
		return 1
	}
	d.Log("лоток: значок добавлен, сеанс " + fmt.Sprint(windowsGetCurrentSessionId()))
	// pid пишется сразу после значка: служба снимает лоток по нему. Путь
	// запуска лотка службе неизвестен (файл обновления, временный каталог),
	// и по одному «установленному» пути лоток не находится
	if err := agent.SaveTrayPID(dir, os.Getpid()); err != nil {
		d.Log("лоток: pid не записан: " + err.Error())
	}
	// версия 4: текст показывается по наведению, а не по клику
	trayNID.uFlags = 0
	trayNID.uVersion = version4
	procShellNotifyIconW.Call(nimSetVer, uintptr(unsafe.Pointer(&trayNID)))

	// статус читается с диска: служба пишет status.json, лоток показывает его.
	// Shell_NotifyIcon из отдельной нити оконный цикл не трогает
	go func() {
		for {
			time.Sleep(5 * time.Second)
			// служба просит выйти перед заменой бинарника: лоток выходит сам,
			// со снятием значка ( цикл добирается до NIM_DELETE). TerminateProcess
			// значок не снимает, и в лотке остаётся призрак
			if agent.TrayExitRequested(dir) {
				// закрытие окна постится в окно лотка: PostQuitMessage из этой
				// нити кладет WM_QUIT в очередь нити-гортины, а цикл сообщений
				// сидит на главной нити — лоток стоял с флагом вывода сколько
				// угодно (проверено: «служба просит выйти» в журнале, значок на
				// месте, новый лоток не поднимается: «значок уже показан»)
				trayDeps.Log("лоток: служба просит выйти")
				procPostMessageW.Call(trayWnd, wmClose, 0, 0)
				return
			}
			trayMu.Lock()
			nid := trayNID
			trayMu.Unlock()
			nid.uFlags = nifTip | nifShowTip
			setTip(&nid, agent.TrayTooltip(loadStatus(dir)))
			procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
		}
	}()

	for {
		var m msg
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if ret == 0 || ret == ^uintptr(0) {
			// цикл сообщений кончился: по ret видно, чем (0 = WM_QUIT,
			// -1 = отказ GetMessage). Лоток выходил сразу после снимка, и
			// причина в журнале не стояла
			d.Log("лоток: цикл сообщений ret=" + fmt.Sprint(ret) + " msg=" + fmt.Sprintf("%#x", m.message))
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	trayMu.Lock()
	nid := trayNID
	trayMu.Unlock()
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	procDestroyIcon.Call(trayIconH)
	agent.ClearTrayPID(dir, os.Getpid())
	return 0
}

// trayWndProc: разбор сообщений. События мыши приходят в wmUserTray,
// параметр — код события
// msgLogN: журнал сообщений окна лотка. Флаг снимка и размеры owner-draw строк
// приходят через сообщения, и по журналу лотка их не видно: журнал пишется
// через handle запускающего. preview.log создаёт сам лоток, и по нему видно,
// какие сообщения доходят (проверено: MEASUREITEM/DRAWITEM/WM_TIMER не
// доходят, и preview.log пустой)
var msgLogN int

// menuMsgN: журнал сообщений меню. Меню вспыхивает и закрывается, и по журналу
// видно, доходит ли до владельца WM_INITMENU/WM_INITMENUPOPUP/WM_COMMAND
var menuMsgN int

func trayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if msgLogN < 20 && trayDir != "" {
		msgLogN++
		agent.AppendPreviewLog(trayDir, fmt.Sprintf("msg pid=%d %#x w=%#x hwnd=%#x", os.Getpid(), msg, wParam, hwnd))
	}
	switch msg {
	case wmInitMenu:
		if menuMsgN < 14 && trayDir != "" {
			menuMsgN++
			agent.AppendPreviewLog(trayDir, fmt.Sprintf("имену hwnd=%#x w=%#x", hwnd, wParam))
		}
		return 0
	case wmInitMenuPop:
		if menuMsgN < 14 && trayDir != "" {
			menuMsgN++
			agent.AppendPreviewLog(trayDir, fmt.Sprintf("попуп hwnd=%#x w=%#x", hwnd, wParam))
		}
		return 0
	case wmCommand:
		if menuMsgN < 14 && trayDir != "" {
			menuMsgN++
			agent.AppendPreviewLog(trayDir, fmt.Sprintf("команда hwnd=%#x w=%#x", hwnd, wParam))
		}
	case wmMeasureItem:
		// строка меню рисуется нами: система спрашивает размер
		mi := (*measureStruct)(lParamPointer(lParam))
		mi.itemWidth = uint32(menuTextWidth(menuTexts[uintptr(mi.itemID)]))
		mi.itemHeight = menuRowH
		if drawLogN < 12 && trayDir != "" {
			drawLogN++
			agent.AppendPreviewLog(trayDir, fmt.Sprintf("measure id=%#x w=%d h=%d", mi.itemID,
				mi.itemWidth, mi.itemHeight))
		}
		return 0
	case wmDrawItem:
		di := (*drawStruct)(lParamPointer(lParam))
		if drawLogN < 12 && trayDir != "" {
			drawLogN++
			agent.AppendPreviewLog(trayDir, fmt.Sprintf("draw id=%#x st=%#x x=%d y=%d w=%d h=%d",
				di.itemID, di.itemState, di.rcItem.left, di.rcItem.top,
				di.rcItem.right-di.rcItem.left, di.rcItem.bottom-di.rcItem.top))
		}
		paintMenuItem(di.hDC, di.rcItem, menuTexts[uintptr(di.itemID)],
			di.itemState&odsSelected != 0, di.itemState&odsDisabled != 0)
		if menuCapture != "" && !menuCaptureDone && uintptr(di.itemID) == menuLastID {
			// последняя строка нарисована: меню целиком на экране, снимать
			// можно. Таймер — основной путь, это запасной: если цикл меню
			// таймер не даёт, кадр берётся сразу после последней строки
			captureMenu()
		}
		return 0
	case wmUserTray:
		if trayDeps != nil {
			trayDeps.Log("лоток: событие мыши " + fmt.Sprintf("%#x (значок %d)", uint32(lParam), agent.TrayIconID(uint32(lParam))))
		}
		// событие в младшем слове: сравнивать lParam целиком нельзя (см. TrayEvent)
		switch ev := uint32(agent.TrayEvent(uint32(lParam))); ev {
		case ninSelect, ninKeySelect:
			// Windows 8+ с версией значка 5 шлёт NIN_SELECT; по нему лоток
			// открывает меню так же, как по клику
			if popupBusy {
				break
			}
			key := nativeKey(showMenu(hwnd))
			trayAction(key)
		case wmRButtonUp, wmRButtonDown, wmLButtonUp:
			if popupBusy {
				// окно уже открыто: повторный клик второго окна не делает
				break
			}
			key, ok := trayPopup(hwnd)
			if !ok {
				// окно не создалось: нативноe меню остаётся запасным путём
				key = nativeKey(showMenu(hwnd))
			}
			trayAction(key)
		case wmLButtonDblClk:
			trayAction("send")
		}
		return 0
	case wmContextMenu:
		// Windows 11 (build 26100) на правый клик по значку шлёт владельцу
		// WM_CONTEXTMENU, а не WM_RBUTTONUP: событий правого клика в журнале
		// не было ни при каком клике, меню не открывалось
		if popupBusy {
			return 0
		}
		key := nativeKey(showMenu(hwnd))
		trayAction(key)
		return 0
	case wmTimer:
		switch wParam {
		case uintptr(previewTimerID):
			checkPreviewFlag()
		case uintptr(captureTimerID):
			captureMenu()
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

// checkPreviewFlag: лоток рисует окно и снимок. Снимок нужен, чтобы рисунок
// проверять без человека за экраном: окно лотка создаётся только в сеансе
// вошедшего пользователя, и служба (LocalSystem) создать окно не может.
// Флаг содержит путь PNG; после рисования флаг снимается.
// previewBeats: счётчик таймера снимка. Журнал лотка пишется через handle
// запускающего, и по нему нельзя убедиться, что цикл сообщений лотка работает:
// при отсутствии флага таймер отмечает жизнь в preview.log (файл создаёт сам
// лоток), и по нему видно, доходит ли таймер
var previewBeats int

func checkPreviewFlag() {
	flag := agent.PreviewFlagPath(trayDir)
	data, err := os.ReadFile(flag)
	if err != nil {
		previewBeats++
		if previewBeats%3 == 1 {
			agent.AppendPreviewLog(trayDir, "лоток жив, таймер снимка")
		}
		return
	}
	// тот же номер запроса, что уже исполнен: лоток не повторяет снимок.
	// Флаг лоток не перезаписывает и не удаляет (файл службы), поэтому
	// отметка — отдельный файл, который создаёт лоток
	done, err := os.ReadFile(agent.PreviewDonePath(trayDir))
	if err == nil && strings.TrimSpace(string(done)) == agent.ParsePreviewNonce(string(data)) {
		return
	}
	previewBeats = 0
	mode, out := agent.ParsePreviewFlag(string(data))
	if out == "" {
		out = agent.PreviewPath(trayDir)
	}
	if trayDeps != nil {
		trayDeps.Log("лоток: снимок " + mode + " запрошен в " + out)
	}
	// журнал снимка пишется в отдельный файл: лог лотка идёт через handle,
	// который передал запускающий, и лоток, поднятый автозапуском (HKLM Run),
	// писать в него не может — stdout GUI-процесса без консоли уходит в никуда
	agent.AppendPreviewLog(trayDir, "снимок "+mode+" запрошен в "+out)
	if mode == "menu" {
		// меню рисует система; окно с WS_VISIBLE наш процесс создать не может,
		// поэтому меню — основной путь снимка
		err = trayPreviewMenu(out)
	} else {
		err = trayPopupPreview(trayDir, out)
	}
	if trayDeps != nil {
		if err != nil {
			trayDeps.Log("лоток: снимок не удался: " + err.Error())
		} else {
			trayDeps.Log("лоток: снимок записан в " + out)
		}
	}
	if err != nil {
		agent.AppendPreviewLog(trayDir, "снимок не удался: "+err.Error())
	} else {
		agent.AppendPreviewLog(trayDir, "снимок записан в "+out)
	}
	// отметка пишется после снимка: лоток создаёт свои файлы в ProgramData,
	// и по ней следующий таймер этот флаг уже не исполняет
	if werr := os.WriteFile(agent.PreviewDonePath(trayDir),
		[]byte(agent.ParsePreviewNonce(string(data))), 0644); werr != nil {
		agent.AppendPreviewLog(trayDir, "отметка не записана: "+werr.Error())
	}
}

// showMenu: меню лотка. Верхняя строка — сводка (код, версия, состояние), она
// отключена: выбрать её нельзя, и она видна без наведения. Ниже — действия.
// Возвращает выбранную строку: tpmRetup заставляет TrackPopupMenu ответить
// номером строки.
// menuOwner: окно, которому система присылает сообщения меню
func menuOwner() uintptr {
	if menuWnd != 0 {
		return menuWnd
	}
	return trayWnd
}

func showMenu(hwnd uintptr) uintptr {
	pt := point{}
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// владельцем передаётся окно-владелец, а не message-only окно лотка
	return showMenuAt(menuOwner(), pt.x, pt.y)
}

// showMenuAt: меню ставится в явные координаты. Путь через позицию курсора
// двигал мышь человека (SetCursorPos), и на живой машине это заметно: меню
// снимается в углу экрана, курсор не трогается
func showMenuAt(hwnd uintptr, x, y int32) uintptr {
	if trayDeps != nil {
		trayDeps.Log("лоток: меню открывается, владелец " + fmt.Sprintf("%#x", hwnd))
	}
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return 0
	}
	// сводка построчно: пункт меню не переносится, каждая строка — отдельный
	// отключённый пункт (выбрать её нельзя)
	// все строки рисуем сами: системное меню берёт фон из темы, и цвета
	// панели туда не попадают. Текст храним по id строки: для owner-draw
	// система текст не знает
	menuTexts = map[uintptr]string{}
	seps := 0
	for i, line := range agent.TrayMenuLines(loadStatus(trayDir)) {
		id := uintptr(menuInfo) + uintptr(i)
		menuTexts[id] = line
		addOwnerItem(hMenu, id, mfGrayed)
		menuLastID = id
	}
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	seps++
	for _, a := range agent.TrayActions(loadStatus(trayDir)) {
		if a.Key == "exit" {
			// «Выход» отделён: он не действие над сводкой, а выход из лотка
			procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
			seps++
		}
		id := actionID(a.Key)
		menuTexts[id] = a.Label
		addOwnerItem(hMenu, id, 0)
		menuLastID = id
	}
	if menuCapture != "" {
		// снимок запрошен: кадр считается по строкам, и таймер ставится здесь.
		// таймер срабатывает внутри цикла меню, когда все строки нарисованы
		armMenuCapture(menuCapture)
		menuSepCount = seps
		procSetTimer.Call(hwnd, uintptr(captureTimerID), uintptr(menuCaptureMs), 0)
	}
	// лоток из окна только для сообщений: без foreground меню появляется и
	// закрывается само, кликабельности нет
	procSetForegroundWindow.Call(hwnd)
	// WM_NULL владельцу: без него меню закрывается сразу после показа. Right-
	// click, который открыл меню, уходит в TrackPopupMenu как «клик вне
	// меню», и меню кладется, не успев отрисоваться (проверено на живом
	// клике: «меню открывается» → «выбрано 0», всплытие на миллисекунду)
	procPostMessageW.Call(hwnd, 0, 0, 0)
	item, _, _ := procTrackPopupMenu.Call(hMenu, tpmRightBtn|tpmRetup, uintptr(x), uintptr(y), 0, hwnd, 0)
	procKillTimer.Call(hwnd, uintptr(captureTimerID))
	procDestroyMenu.Call(hMenu)
	if trayDeps != nil {
		trayDeps.Log("лоток: выбрано " + fmt.Sprint(item))
	}
	return item
}

// trayAction: действие по ключу. Ключи стабильны (internal/agent.TrayActions),
// один и тот же код для всплывающего окна и для нативного меню.
func trayAction(key string) {
	switch key {
	case "send":
		full, err := deps(trayDir)
		if err != nil {
			trayDeps.Log("лоток: репорт не собран: " + err.Error())
			return
		}
		if err := agent.RunOnce(full); err != nil {
			trayDeps.Log("лоток: репорт не отправлен: " + err.Error())
		} else {
			trayDeps.Log("лоток: репорт отправлен")
		}
	case "panel":
		openPanel(agent.DefaultDir())
	case "update":
		// лоток не ставит бинарник: запись в Program Files требует
		// административного токента. Лоток просит службу проверить канал
		if err := agent.RequestUpdate(trayDir); err != nil {
			trayDeps.Log("лоток: запрос не записан: " + err.Error())
		} else {
			trayDeps.Log("лоток: проверка канала запрошена")
		}
	case "exit":
		procPostQuitMessage.Call(0)
	}
}

// nativeKey: номер строки нативного меню → ключ действия
func nativeKey(item uintptr) string {
	switch item {
	case menuSend:
		return "send"
	case menuPanel:
		return "panel"
	case menuUpdate:
		return "update"
	case menuExit:
		return "exit"
	}
	return ""
}

func addMenu(hMenu, id uintptr, text string) {
	addMenuItem(hMenu, id, 0, text)
}

// actionID: id строки действия по ключу. Ключи стабильны (internal/agent),
// id — то, что возвращает TrackPopupMenu
func actionID(key string) uintptr {
	switch key {
	case "update":
		return menuUpdate
	case "send":
		return menuSend
	case "panel":
		return menuPanel
	case "exit":
		return menuExit
	}
	return 0
}

// addOwnerItem: строка, которую рисуем мы. Текст система не читает, поэтому
// он лежит в menuTexts по id
func addOwnerItem(hMenu, id, extra uintptr) {
	procAppendMenuW.Call(hMenu, mfOwnerDraw|extra, id, 0)
}

// addMenuItem: строка меню с флагами. Сводка вверху отключена (MF_GRAYED,
// MF_DISABLED) — её нельзя выбрать, и выбор никогда не вернёт её id.
func addMenuItem(hMenu, id, flags uintptr, text string) {
	procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))))
}

func loadStatus(dir string) *agent.Status {
	st, err := agent.LoadStatus(agent.StatusPath(dir))
	if err != nil {
		return &agent.Status{}
	}
	return st
}

// setTip: текст подсказки в буфер значка. Буфер fixed, длина ограничена
// Windows — длинный текст обрезается, а не выходит за границы
func setTip(nid *notifyIconData, text string) {
	for i := 0; i < len(nid.szTip); i++ {
		nid.szTip[i] = 0
	}
	r := []rune(text)
	for i := 0; i < len(r) && i < len(nid.szTip)-1; i++ {
		nid.szTip[i] = uint16(r[i])
	}
}

// trayIconHandle: значок из рисуемой картинки (internal/agent). Цветной слой —
// 32-битный DIB с альфа-каналом, маска — 1-битный bitmap: единица там, где
// пиксель прозрачный. Непрозрачная подложка даёт чёрный квадрат в лотке.
func trayIconHandle() uintptr {
	img := agent.Glyph()
	w, h := uint32(iconSize), uint32(iconSize)
	pix := agent.IconPix(img)
	// biHeight отрицательный: строки сверху вниз, порядок совпадает с pix
	bi := bitmapInfo{header: bitmapInfoHeader{
		size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), width: w,
		height: uint32(-h), planes: 1, bits: 32,
	}}
	// аргументы CreateDIBSection: hdc, BITMAPINFO*, iUsage (DIB_RGB_COLORS=0),
	// указатель на пиксели, секция, offset
	dib, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&pix)), 0, 0)
	if dib == 0 {
		return 0
	}
	maskBits := agent.IconMask(img)
	mask, _, _ := procCreateBitmap.Call(uintptr(w), uintptr(h), 1, 1,
		uintptr(unsafe.Pointer(&maskBits[0])))
	if mask == 0 {
		return 0
	}
	ii := iconInfo{fIcon: 1, xWidth: w, yHeight: h, hBMMask: mask, hBMColor: dib}
	icon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return icon
}

// openPanel: панель открывается браузером пользователя; адрес берётся из
// конфигурации, которая лежит рядом с agent.json.
func openPanel(dir string) {
	cfg, err := agent.LoadConfig(agent.ConfigPath(dir))
	if err != nil || cfg == nil || cfg.Panel == "" {
		return
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", cfg.Panel).Start()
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

type point struct{ x, y int32 }

type bitmapInfoHeader struct {
	size     uint32
	width    uint32
	height   uint32
	planes   uint16
	bits     uint16
	compress uint32
	imgSize  uint32
	xppm     uint32
	yppm     uint32
	cUsed    uint32
	cImp     uint32
}

type bitmapInfo struct{ header bitmapInfoHeader }

// iconInfo: ICONINFO из winuser.h
type iconInfo struct {
	fIcon    uint32
	xWidth   uint32
	yHeight  uint32
	hBMMask  uintptr
	hBMColor uintptr
	hPud     uintptr
}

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
)

// коды сообщений и флаги Shell_NotifyIcon (shellapi.h)
const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmUserTray      = 0x0400
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonDown   = 0x0204
	wmRButtonUp     = 0x0205

	nimAdd      = 0
	nimModify   = 1
	nimDelete   = 2
	nimSetVer   = 4
	nifMessage  = 0x1
	nifIcon     = 0x2
	nifTip      = 0x4
	nifShowTip  = 0x40
	version4    = 4
	tpmRetup    = 0x100
	tpmRight    = 0x8
	hwndMessage = uintptr(0xFFFFFFFFFFFFFFFA)
	iconSize    = 16
	menuSend    = 1
	menuPanel   = 2
	menuExit    = 3
	menuUpdate  = 4
	menuInfo    = 5 // строка-сводка: её нельзя выбрать
	mfGrayed    = 0x1
	mfDisabled  = 0x2
	mfSeparator = 0x800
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

func trayMain(dir string) (code int) {
	// паника лотка пишется в журнал: stderr GUI-процесса, собранного без
	// консоли, никуда не приходит (проверено: лоток падал при рисовании, журнал
	// обрывался на «рисую», кадр 0 байт, причины не было)
	defer func() {
		if r := recover(); r != nil {
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			if trayDeps != nil {
				trayDeps.Log("лоток: паника " + fmt.Sprint(r) + " стек " + string(buf[:n]))
			}
			code = 1
		}
	}()
	// pid записывается сразу: снятие лотка идёт по нему, и лоток, поднятый из
	// временного пути (файл обновления), по установленному пути не находится
	agent.SaveTrayPID(dir, os.Getpid())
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
	trayIconH = hIcon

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
	if hwnd == 0 {
		d.Log("лоток: окно не создано")
		return 1
	}
	trayWnd = hwnd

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
				trayDeps.Log("лоток: служба просит выйти")
				// PostQuitMessage из гортины кладёт WM_QUIT в очередь своей
				// нити: оконный цикл на главной нити его не видит, значок
				// оставался в лотке. Выход постится окну лотка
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
func trayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmUserTray:
		if trayDeps != nil {
			trayDeps.Log("лоток: событие мыши " + fmt.Sprintf("%#x (значок %d)", uint32(lParam), agent.TrayIconID(uint32(lParam))))
		}
		// событие в младшем слове: сравнивать lParam целиком нельзя (см. TrayEvent)
		switch ev := uint32(agent.TrayEvent(uint32(lParam))); ev {
		case wmRButtonUp, wmRButtonDown, wmLButtonUp:
			switch showMenu(hwnd) {
			case menuSend:
				full, err := deps(trayDir)
				if err != nil {
					trayDeps.Log("лоток: репорт не собран: " + err.Error())
					break
				}
				if err := agent.RunOnce(full); err != nil {
					trayDeps.Log("лоток: репорт не отправлен: " + err.Error())
				} else {
					trayDeps.Log("лоток: репорт отправлен")
				}
			case menuPanel:
				openPanel(agent.DefaultDir())
			case menuUpdate:
				// лоток не ставит бинарник: запись в Program Files требует
				// административного токента. Лоток просит службу проверить канал
				if err := agent.RequestUpdate(trayDir); err != nil {
					trayDeps.Log("лоток: запрос не записан: " + err.Error())
				} else {
					trayDeps.Log("лоток: проверка канала запрошена")
				}
			case menuExit:
				procPostQuitMessage.Call(0)
			}
		case wmLButtonDblClk:
			full, err := deps(trayDir)
			if err != nil {
				trayDeps.Log("лоток: репорт не собран: " + err.Error())
				break
			}
			if err := agent.RunOnce(full); err != nil {
				trayDeps.Log("лоток: репорт не отправлен: " + err.Error())
			} else {
				trayDeps.Log("лоток: репорт отправлен")
			}
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

// showMenu: меню лотка. Верхняя строка — сводка (код, версия, состояние), она
// отключена: выбрать её нельзя, и она видна без наведения. Ниже — действия.
// Возвращает выбранную строку: tpmRetup заставляет TrackPopupMenu ответить
// номером строки.
func showMenu(hwnd uintptr) uintptr {
	if trayDeps != nil {
		trayDeps.Log("лоток: меню открывается")
	}
	pt := point{}
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return 0
	}
	// сводка построчно: пункт меню не переносится, каждая строка — отдельный
	// отключённый пункт (выбрать её нельзя)
	for _, line := range agent.TrayMenuLines(loadStatus(trayDir)) {
		addMenuItem(hMenu, menuInfo, mfGrayed|mfDisabled, line)
	}
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	addMenu(hMenu, menuUpdate, "&Обновить агент")
	addMenu(hMenu, menuSend, "&Отправить сейчас")
	addMenu(hMenu, menuPanel, "&Открыть панель")
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	addMenu(hMenu, menuExit, "&Выход")
	// лоток из окна только для сообщений: без foreground меню появляется и
	// закрывается само, кликабельности нет
	procSetForegroundWindow.Call(hwnd)
	// WM_NULL владельцу: без него меню закрывается сразу после показа.
	// Right-click, который открыл меню, уходит в TrackPopupMenu как «клик вне
	// меню», и меню кладётся, не успев отрисоваться (проверено на живом клике:
	// «меню открывается» → «выбрано 0», всплытие на миллисекунду)
	procPostMessageW.Call(hwnd, 0, 0, 0)
	item, _, _ := procTrackPopupMenu.Call(hMenu, tpmRight|tpmRetup, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	procDestroyMenu.Call(hMenu)
	if trayDeps != nil {
		trayDeps.Log("лоток: выбрано " + fmt.Sprint(item))
	}
	return item
}

func addMenu(hMenu, id uintptr, text string) {
	addMenuItem(hMenu, id, 0, text)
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

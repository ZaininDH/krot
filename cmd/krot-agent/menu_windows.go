//go:build windows

package main

// Меню лотка рисуется нами. Нативное меню берёт фон из темы системы, и на
// светлой теме оно белое: палитра панели туда не попадает. Два шага:
//
//  1. uxtheme.dll ordinal 135 SetPreferredAppMode(ForceDark) — меню Windows 10
//     1903+ и Windows 11 начинают использовать тёмную тему, рамка и поля
//     становятся тёмными. Экспорт не документирован, но стабилен и используется
//     Explorer, Electron и браузерами.
//  2. MF_OWNERDRAW + WM_MEASUREITEM/WM_DRAWITEM — содержимое строки рисуем мы:
//     та же база, тот же акцент и моноширинный шрифт, что у панели.
//
// Окно с WS_VISIBLE в процессе лотка не создаётся (проверено на живой машине:
// CreateWindowExW возвращает NULL без кода ошибки), поэтому меню — единственный
// путь, который работает.

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/ZaininDH/krot/internal/agent"
	"golang.org/x/sys/windows"
)

// lParamPointer: адрес структуры сообщения приходит как uintptr. Превращение
// uintptr в pointer официально безопасно только когда uintptr — адрес живого
// объекта; адрес из Windows-сообщения такой, и директива uintptrescapes
// говорит компилятору не считать его мусором. Проверка vet unsafeptr этого
// не знает, поэтому в проекте vet запускают так:
//
//	GOOS=windows CGO_ENABLED=0 go vet -unsafeptr=false ./cmd/krot-agent
//
//go:uintptrescapes
func lParamPointer(lParam uintptr) unsafe.Pointer { return unsafe.Pointer(lParam) }

var (
	uxtheme = windows.NewLazySystemDLL("uxtheme.dll")

	// журнал measure/draw: журнал лотка идёт через handle запускающего, и по
	// нему размеры меню не прочитать. Файл preview.log создаёт сам лоток.
	// Ширина строки задаётся ответом на WM_MEASUREITEM; на живой машине меню
	// рисовалось узкой полосой без текста, и по journal видно, приходят ли
	// размеры
	drawLogN int

	menuTexts  = map[uintptr]string{}
	menuFont   uintptr
	menuAscent = 13
	menuCharW  = 8

	// снимок меню: путь, куда положить PNG, и размеры кадра по строкам меню
	menuCapture     string
	menuCaptureDone bool
	menuRows        int
	menuSepCount    int
	menuWidest      int
	menuLastID      uintptr // последняя строка: по ней меню нарисовано целиком
)

// armMenuCapture: меню снят будет. Координаты — куда меню ставится; кадр
// снимается по ним. Таймер ставится на первом рисовании строки: к этому моменту
// система уже знает размеры строк, и кадр посчитан
func armMenuCapture(out string) {
	menuCapture = out
	menuCaptureDone = false
	menuRows = 0
	menuSepCount = 0
	menuWidest = 0
	for _, text := range menuTexts {
		menuRows++
		if w := menuTextWidth(text); w > menuWidest {
			menuWidest = w
		}
	}
}

// captureMenu: снимок области экрана, где меню. Меню рисует система в своём
// цикле, и окна меню у нашего процесса нет — берём пиксели экрана. Кадр
// берётся с запасом по краям, чтобы рамка темы целиком попала в снимок
func captureMenu() error {
	if menuCapture == "" || menuCaptureDone {
		return nil
	}
	w := menuWidest + 2*menuBorder + menuPad*2
	h := menuRows*menuRowH + menuSepCount*menuSepH + 2*menuBorder
	sw, _, _ := procGetSystemMetrics.Call(0)
	sh, _, _ := procGetSystemMetrics.Call(1)
	if x := menuCaptureX; x+w > int(sw) {
		w = int(sw) - x
	}
	if y := menuCaptureY; y+h > int(sh) {
		h = int(sh) - y
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return fmt.Errorf("dc экрана нет")
	}
	defer procReleaseDC.Call(0, hdc)
	err := captureRect(hdc, menuCaptureX, menuCaptureY, w, h, menuCapture)
	menuCaptureDone = err == nil
	if menuCaptureDone {
		// снимок есть: меню закрываем, иначе цикл меню стоит до клика человека
		procEndMenu.Call()
	}
	return err
}

// trayPreviewMenu: меню открывается и снимается. Меню открывается по позиции
// курсора, поэтому курсор ставится в левый верхний угол: кадр снимается целиком
// на экране. Снимок нужен, чтобы рисунок проверять без человека за экраном.
// После рисования меню закрывает EndMenu: TrackPopupMenu возвращает управление
func trayPreviewMenu(out string) error {
	if trayWnd == 0 {
		return fmt.Errorf("окна лотка нет")
	}
	armMenuCapture(out)
	agent.AppendPreviewLog(trayDir, "меню ставится в "+fmt.Sprint(menuCaptureX)+","+fmt.Sprint(menuCaptureY))
	procSetCursorPos.Call(menuCaptureX, menuCaptureY)
	if trayDeps != nil {
		trayDeps.Log("лоток: меню для снимка в " + out)
	}
	showMenu(trayWnd)
	if !menuCaptureDone {
		agent.AppendPreviewLog(trayDir, "меню нарисовано, кадр не записан")
		return fmt.Errorf("меню не снято: кадр не записан")
	}
	menuCapture = ""
	return nil
}

// measureStruct: MEASUREITEMSTRUCT. Для меню CtlID = id строки
type measureStruct struct {
	ctlID, itemID, itemData, itemWidth, itemHeight uint32
}

// drawStruct: DRAWITEMSTRUCT. hDC и rcItem задаёт система
type drawStruct struct {
	ctlID, itemID, itemAction, itemState uint32
	hwndItem, hDC                        uintptr
	rcItem                               rectLL
}

// forceDarkMenus: меню переводится в тёмную тему. Без этого вызова меню
// следует теме системы, и на светлой теме оно светлое. FlushMenuThemes
// сбрасывает кэш темы меню: система запомнила светлую тему процесса
func forceDarkMenus() error {
	if err := uxtheme.Load(); err != nil {
		return err
	}
	addr, _, err := procGetProcAddress.Call(uxtheme.Handle(), uintptr(ordSetPreferredAppMode))
	if addr == 0 {
		return err
	}
	syscall.Syscall(addr, 1, uintptr(appModeForceDark), 0, 0)
	if addr, _, _ := procGetProcAddress.Call(uxtheme.Handle(), uintptr(ordFlushMenuThemes)); addr != 0 {
		syscall.Syscall(addr, 0, 0, 0, 0)
	}
	return nil
}

// ensureMenuFont: моноширинный шрифт для строк меню. Cascadia Mono есть в
// Windows 11; GDI подберёт ближайший моноширинный, если имени нет (Windows 10).
// Заодно меряются ascent и ширина символа: по ним считается размер строки.
func ensureMenuFont() {
	if menuFont != 0 {
		return
	}
	lf := logFont{height: -13, weight: 400, charSet: 1, outPrecision: 4, quality: 5, pitchAndFamily: 2}
	copy(lf.faceName[:], windows.StringToUTF16("Cascadia Mono"))
	h, _, _ := procCreateFontW.Call(uintptr(lf.height), 0, 0, 0, uintptr(lf.weight), 0, 0, 0,
		uintptr(lf.charSet), uintptr(lf.outPrecision), 0, uintptr(lf.quality),
		uintptr(lf.pitchAndFamily), uintptr(unsafe.Pointer(&lf.faceName[0])))
	menuFont = h
	if h == 0 {
		return
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return
	}
	old, _, _ := procSelectObject.Call(hdc, h)
	var tm textMetric
	procGetTextMetricsW.Call(hdc, uintptr(unsafe.Pointer(&tm)))
	if tm.ascent > 0 {
		menuAscent = int(tm.ascent)
	}
	if tm.avgCharWidth > 0 {
		menuCharW = int(tm.avgCharWidth)
	}
	procSelectObject.Call(hdc, old)
	procReleaseDC.Call(0, hdc)
}

// menuTextWidth: ширина строки: поле под акцентную полосу, текст, отступы
func menuTextWidth(text string) int {
	return menuGutter + menuPad + len([]rune(text))*menuCharW + menuPad
}

// paintMenuItem: строка меню. База та же, что у панели; акцент один — код
// машины в сводке и подсветка выбранной строки; теней нет
func paintMenuItem(hdc uintptr, r rectLL, text string, selected, disabled bool) {
	// DC строки даёт система, и шрифт в нём — системный, не наш: DC строки
	// переводится на моноширинный перед рисованием (меню без шрифта рисовало
	// полосы без текста)
	var oldFont uintptr
	if menuFont != 0 {
		oldFont, _, _ = procSelectObject.Call(hdc, menuFont)
	}
	x1, y1, x2, y2 := int(r.left), int(r.top), int(r.right), int(r.bottom)
	if selected {
		fillRect(hdc, x1, y1, x2, y2, colSurf)
		fillRect(hdc, x1, y1, x1+3, y2, colAccent)
	} else {
		fillRect(hdc, x1, y1, x2, y2, colBase)
	}
	if text == "" {
		return
	}
	label, value := agent.SplitTrayLine(text)
	y := y1 + (y2-y1-menuAscent)/2
	x := x1 + menuGutter
	// подпись строки сводки всегда тусклый: значение читается, подпись — фон
	if label != "" {
		drawText(hdc, x, y, label, colInk3)
		x += len([]rune(label))*menuCharW + menuPad
	}
	c := colInk
	switch {
	case agent.IsMachineCode(value):
		// код машины — единственное, что оператор читает в лотке: он акцентом
		c = colAccent
	case selected:
		c = colAccent
	case disabled:
		c = colInk3
	}
	drawText(hdc, x, y, value, c)
	if oldFont != 0 {
		procSelectObject.Call(hdc, oldFont)
	}
}

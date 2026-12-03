//go:build windows

package main

// Всплывающее окно лотка. Нативное меню Windows (TrackPopupMenu) перекрасить
// нельзя: фон и рамка берутся из темы системы, и на светлой теме меню белое.
// Окно рисуется агентом — та же палитра и моноширинный шрифт, что у панели.
//
// Токены (px при 96 dpi, масштабируются на dpi/96): base #0b0d0b,
// surface #1a1c16, ink #e8e6e1, ink-3 #7a7870, line #2a2c2a, accent #ffb000.
// Один радиус — углы скругляет DWM; теней нет; акцент один: код машины и
// подсвеченная строка.
//
// Доступность: строки выбираются с клавиатуры (Стрелки, Tab, Enter, Escape),
// клавиатурный и курсорный акцент — одна подсветка; окно закрывается по Escape,
// клику вне окна и потере фокуса.

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"syscall"
	"time"
	"unsafe"

	"github.com/ZaininDH/krot/internal/agent"
	"golang.org/x/sys/windows"
)

var (
	procCreateFontW           = gdi32.NewProc("CreateFontW")
	procGetTextMetricsW       = gdi32.NewProc("GetTextMetricsW")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procSetTextColor          = gdi32.NewProc("SetTextColor")
	procSetBkColor            = gdi32.NewProc("SetBkColor")
	procTextOutW              = gdi32.NewProc("TextOutW")
	procCreateSolidBrush      = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject          = gdi32.NewProc("DeleteObject")
	procCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	procBitBlt                = gdi32.NewProc("BitBlt")
	procDeleteDC              = gdi32.NewProc("DeleteDC")
	procGetDC                 = user32.NewProc("GetDC")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procShowWindow            = user32.NewProc("ShowWindow")
	procPrintWindow           = user32.NewProc("PrintWindow")
	procUpdateWindow          = user32.NewProc("UpdateWindow")
	procSetCursorPos          = user32.NewProc("SetCursorPos")
	procEndMenu               = user32.NewProc("EndMenu")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procReleaseDC             = user32.NewProc("ReleaseDC")
	procBeginPaint            = user32.NewProc("BeginPaint")
	procEndPaint              = user32.NewProc("EndPaint")
	procFillRect              = user32.NewProc("FillRect")
	procInvalidateRect        = user32.NewProc("InvalidateRect")
	procSetCapture            = user32.NewProc("SetCapture")
	procReleaseCapture        = user32.NewProc("ReleaseCapture")
	procGetDpiForWindow       = user32.NewProc("GetDpiForWindow")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procSetFocus              = user32.NewProc("SetFocus")
	procPeekMessageW          = user32.NewProc("PeekMessageW")
	procDwmSetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

// цвета COLORREF (0x00BBGGRR)
const (
	colBase   = 0x0B0D0B
	colSurf   = 0x161C1A
	colInk    = 0xE1E6E8
	colInk3   = 0x70787A
	colLine   = 0x2A2C2A
	colAccent = 0x00B0FF
)

// размеры при 96 dpi
const (
	padX     = 14
	padY     = 12
	codeH    = 26
	metaH    = 20
	rowH     = 30
	sepH     = 14
	minW     = 190
	codeFont = 15
	rowFont  = 13
)

const (
	wmPaint       = 0x000F
	wmKeyDown     = 0x0100
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmKillFocus   = 0x0007
	wmCaptureChg  = 0x0215
	// WS_POPUP = 0x80000000 (winuser.h). 0x14000000, которое стояло раньше, —
	// WS_VISIBLE|WS_CLIPSIBLINGS|WS_CLIPCHILDREN, и CreateWindowExW на нём
	// возвращает NULL без кода ошибки (проверено: «окно не создано», last=nil)
	wsPopup     = 0x80000000
	wsVisible   = 0x10000000
	wsClip      = 0x04000000 | 0x02000000
	wsExToolWin = 0x00000080
	swpShow     = 0x40
	vkEscape    = 0x1B
	vkReturn    = 0x0D
	vkSpace     = 0x20
	vkUp        = 0x26
	vkDown      = 0x28
	vkTab       = 0x09
	srccopy     = 0x00CC0020
	dwmCorner   = 33
	dwmRound    = 2
	pmRemove    = 1
)

type rectLL struct{ left, top, right, bottom int32 }

// textMetric: TEXTMETRICW — 22 поля uint16
type textMetric struct {
	height, ascent, descent, leading, gridX, gridY, slope, weight, overhang, digitized, charWidth, avgCharWidth    uint16
	abrevFace, firstChar, lastChar, defaultChar, breakChar, width0, width1, pitchAndFamily, charSlope, italicShear uint16
}

// paintStruct: PAINTSTRUCT
type paintStruct struct {
	hdc        uintptr
	fErase     uint32
	rcPaint    [4]int32
	fRestore   uint32
	fIncUpdate uint32
	reserved   [32]byte
}

// logFont: LOGFONTW
type logFont struct {
	height, width, escapement, orientation, weight                                              int32
	italic, underline, strikeOut, charSet, outPrecision, clipPrecision, quality, pitchAndFamily uint8
	faceName                                                                                    [32]uint16
}

// popupRow: строка окна. act — строку можно выбрать; yTop/yBottom задаются при
// раскладке, по ним клик превращается в строку.
type popupRow struct {
	key, text string
	act       bool
	yTop      int
	yBottom   int
}

var (
	popupHwnd   uintptr
	popupCode   string
	popupMeta   []string
	popupRows   []popupRow
	popupW      int
	popupH      int
	popupDpi    = 96
	popupHover  = -1
	popupChosen string
	popupBusy   bool
	popupClass  string // класс зарегистрирован один раз
	popupFonts  [2]uintptr
	popupAscent [2]int // ascent шрифта: code, rows
	popupCharW  [2]int // ширина символа моноширинного шрифта
	popupAtom   uintptr
	popupLog    func(string) // журнал шагов: окно рисуется на рабочем столе, удалёно его не видно
)

// trayPopup: окно около курсора, возвращает выбранное действие и удалось ли
// создать окно. Окно модально для потока лотка: цикл сообщений крутится здесь.
// Пусто — действия нет; ok == false — окно не создано, caller зовёт нативное
// меню.
func trayPopup(trayHwnd uintptr) (string, bool) {
	st := loadStatus(trayDir)
	pt := point{}
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if d, _, _ := procGetDpiForWindow.Call(trayHwnd); d != 0 {
		popupDpi = int(d)
	}
	makeFonts()
	buildPopup(st)
	x := pt.x - int32(popupW)
	if x < 0 {
		x = pt.x
	}
	if err := createPopup(int(x), int(pt.y)); err != nil {
		if trayDeps != nil {
			trayDeps.Log("лоток: " + err.Error())
		}
		destroyFonts()
		return "", false
	}
	popupBusy = true
	popupLoop()
	popupBusy = false
	destroyFonts()
	return popupChosen, true
}

// trayPopupPreview: окно в фиксированной точке и снимок в PNG. Рабочий стол
// лотка удалённо не виден, файл читается — так рисунок проверяется без человека
// за экраном.
func trayPopupPreview(dir, out string) error {
	st := loadStatus(dir)
	popupLog = func(s string) { agent.AppendPreviewLog(dir, "popup: "+s) }
	defer func() { popupLog = nil }()
	popupDpi = 96
	popupPreview = true
	defer func() { popupPreview = false }()
	makeFonts()
	buildPopup(st)
	if err := createPopup(60, 60); err != nil {
		return err
	}
	step("окно создано")
	// рисуем в dc окна напрямую: снимок не зависит от того, придёт окну
	// WM_PAINT. Окну, которое человек не видит, рисования по WM_PAINT не
	// приходило (проверено: ни одного WM_PAINT в журнале), и PrintWindow
	// снимал окно без содержимого — чистый кадр
	if hdc, _, _ := procGetDC.Call(popupHwnd); hdc != 0 {
		paintPopup(hdc)
		procReleaseDC.Call(popupHwnd, hdc)
		if popupLog != nil {
			popupLog("нарисовано в dc окна")
		}
	}
	// снимок пишется сразу после рисования: окно живёт ровно до первого
	// сообщения, которое его закрывает, и к концу 8-секундного цикла popupHwnd
	// был 0 — PrintWindow рисовал в dc экрана (проверено: «capture начинается,
	// окно 0x0»)
	err := capturePopup(out)
	procUpdateWindow.Call(popupHwnd)
	step("после update")
	// окно рисуется по WM_PAINT: цикл крутится, пока не отрисуется
	// окно держится 8 с: человек за экраном успевает его рассмотреть и
	// прочитать строки; цикл нужен, по нему проходит WM_PAINT
	step("цикл снимка")
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		var m msg
		if r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, pmRemove); r != 0 {
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	procDestroyWindow.Call(popupHwnd)
	popupHwnd = 0
	destroyFonts()
	return err
}

// buildPopup: содержимое и раскладка. Строки берутся из internal/agent, там же
// тестируются.
func buildPopup(st *agent.Status) {
	popupCode = agent.TrayPopupCode(st)
	popupMeta = agent.TrayPopupMeta(st, time.Now())
	popupChosen = ""
	popupHover = -1
	s := popupDpi / 96
	rows := agent.TrayActions(st)
	popupRows = popupRows[:0]
	for _, a := range rows {
		popupRows = append(popupRows, popupRow{key: a.Key, text: a.Label, act: true})
	}
	// ширина: самый длинный текст; моноширинный шрифт — ширина = символов на
	// ширину символа
	w := minW * s
	if n := len([]rune(popupCode))*popupCharW[0] + 2*padX*s; n > w {
		w = n
	}
	for _, m := range popupMeta {
		if n := len([]rune(m))*popupCharW[1] + 2*padX*s; n > w {
			w = n
		}
	}
	for _, r := range popupRows {
		// строка действия: акцентная полоса слева + текст
		if n := len([]rune(r.text))*popupCharW[1] + (padX+4)*s; n > w {
			w = n
		}
	}
	popupW = w
	y := padY * s
	if popupCode != "" {
		y += codeH * s
	}
	y += len(popupMeta) * metaH * s
	y += sepH * s
	for i := range popupRows {
		popupRows[i].yTop = y
		popupRows[i].yBottom = y + rowH*s
		y += rowH * s
	}
	popupH = y + padY*s
	for i, r := range popupRows {
		if r.act {
			popupHover = i
			break
		}
	}
}

// createPopup: класс, окно, скругление углов и захват мыши. Ошибка возвращается
// строкой: окно рисуется на рабочем столе, удалёно увидеть его нельзя, и код
// Win32 — единственный способ понять, что не создалось.
// popupPreview: окно снимка. Окно, которое человек не видит, не имеет права
// перехватывать ввод: SetCapture на окно снимка отдавал наши обработчики мыши
// на клики пользователя, и любое нажатие закрывало окно (проверено: «закрытие
// окна» в журнале, popupHwnd = 0, а GetDC(0) — dc экрана: рисование и снимок
// уходили в чужие пиксели)
var popupPreview bool

func createPopup(x, y int) error {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	if err := ensurePopupClass(hInst); err != nil {
		return err
	}
	hwnd, r2, err := procCreateWindowExW.Call(wsExToolWin,
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(popupClass))),
		uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("krot"))),
		wsPopup|wsClip, uintptr(x), uintptr(y), uintptr(popupW), uintptr(popupH),
		0, 0, hInst, 0)
	if hwnd == 0 {
		if popupLog != nil {
			popupLog(fmt.Sprintf("окно: hwnd=%#x r2=%#x err=%v last=%d w=%d h=%d", hwnd, r2,
				err, lastErrCode(), popupW, popupH))
		}
		return fmt.Errorf("окно не создано")
	}
	if popupLog != nil {
		popupLog(fmt.Sprintf("окно: hwnd=%#x w=%d h=%d", hwnd, popupW, popupH))
	}
	popupHwnd = hwnd
	// углы скругляет DWM (Windows 11); на Windows 10 атрибут не поддерживается
	var pref uint32 = dwmRound
	procDwmSetWindowAttribute.Call(hwnd, dwmCorner, uintptr(unsafe.Pointer(&pref)), 4)
	swp, r2, _ := procSetWindowPos.Call(hwnd, ^uintptr(0), uintptr(x), uintptr(y), uintptr(popupW),
		uintptr(popupH), swpShow)
	// ShowWindow: SetWindowPos с SWP_SHOWWINDOW оставлял окно невидимым
	// (проверено: swp=1, visible=0)
	sw, _, _ := procShowWindow.Call(hwnd, 5) // SW_SHOW
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if popupLog != nil {
		popupLog(fmt.Sprintf("показ: swp=%#x show=%#x visible=%#x", swp, sw, vis))
	}
	if !popupPreview {
		procSetForegroundWindow.Call(hwnd)
		procSetFocus.Call(hwnd)
		procSetCapture.Call(hwnd)
	}
	// весь прямоугол помечается нуждающимся в рисовании: окно показано под
	// чужими окнами, область обновления от показа пустая, и WM_PAINT не
	// приходит (проверено: paint ни разу не вызывался, кадр чёрный)
	procInvalidateRect.Call(hwnd, 0, 1)
	return nil
}

// popupLoop: цикл сообщений окна. Лоток в это время игнорирует события мыши
// (popupBusy), иначе повторный клик открывает второе окно.
func popupLoop() {
	for popupHwnd != 0 {
		var m msg
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if ret == 0 || ret == ^uintptr(0) {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// popupCloseMsg: последнее сообщение, по которому окно закрывается
var popupCloseMsg uintptr

// step: точка снимка в журнал. Лоток после снимка исчезал, и по журналу видно,
// на каком шаге он заканчивается (кадр при этом выходил пустым)
func step(s string) {
	if popupLog != nil {
		popupLog(s)
	}
}

// popupMsgN: журнал сообщений окна снимка. Рисование приходит по WM_PAINT, и
// по журналу видно, доходит он до окна или нет
var popupMsgN int

func popupWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	// журнал только окна снимка: диагностические окна съедают лимит, и
	// сообщений снимка в журнале не оставалось
	if popupMsgN < 30 && popupLog != nil && popupHwnd != 0 && hwnd == popupHwnd {
		popupMsgN++
		popupLog(fmt.Sprintf("msg %#x w=%#x hwnd=%#x", msg, wParam, hwnd))
	}
	switch msg {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintPopup(hdc)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmMouseMove:
		y := int(int16(lParam >> 16))
		i := rowAt(y)
		if i != popupHover {
			popupHover = i
			procInvalidateRect.Call(hwnd, 0, 1)
		}
		return 0
	case wmLButtonDown:
		popupCloseMsg = msg
		if popupPreview {
			return 0
		}
		x, y := int(int16(lParam&0xFFFF)), int(int16(lParam>>16))
		if x < 0 || y < 0 || x >= popupW || y >= popupH {
			closePopup(hwnd, "")
			return 0
		}
		return 0
	case wmLButtonUp, wmRButtonUp:
		popupCloseMsg = msg
		if popupPreview {
			return 0
		}
		x, y := int(int16(lParam&0xFFFF)), int(int16(lParam>>16))
		if x < 0 || y < 0 || x >= popupW || y >= popupH {
			closePopup(hwnd, "")
			return 0
		}
		if i := rowAt(y); i >= 0 && popupRows[i].act {
			closePopup(hwnd, popupRows[i].key)
		} else {
			closePopup(hwnd, "")
		}
		return 0
	case wmKeyDown:
		popupCloseMsg = msg
		if popupPreview {
			return 0
		}
		switch wParam {
		case vkDown, vkTab:
			popupHover = moveHover(1)
			procInvalidateRect.Call(hwnd, 0, 1)
		case vkUp:
			popupHover = moveHover(-1)
			procInvalidateRect.Call(hwnd, 0, 1)
		case vkReturn, vkSpace:
			if popupHover >= 0 && popupHover < len(popupRows) && popupRows[popupHover].act {
				closePopup(hwnd, popupRows[popupHover].key)
			}
		case vkEscape:
			closePopup(hwnd, "")
		}
		return 0
	case wmKillFocus, wmCaptureChg:
		closePopup(hwnd, "")
		return 0
	case wmDestroy:
		popupHwnd = 0
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

// rowAt: строка под координатой; -1 — место нестроковое
func rowAt(y int) int {
	for i, r := range popupRows {
		if y >= r.yTop && y < r.yBottom {
			return i
		}
	}
	return -1
}

// moveHover: следующий выбираемый ряд по стрелке. Клавиатура не проходит по
// строкам сводки: они не действия.
func moveHover(step int) int {
	idx := []int{}
	for i, r := range popupRows {
		if r.act {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return -1
	}
	pos := 0
	for j, i := range idx {
		if i == popupHover {
			pos = j
			break
		}
	}
	return idx[(pos+step+len(idx))%len(idx)]
}

// closePopup: снятие захвата и закрытие. key — выбранное действие, пусто —
// закрыто без выбора.
func closePopup(hwnd uintptr, key string) {
	// окно снимка закрывалось раньше, чем успевал сниматься: по журналу видно,
	// какое сообщение его сняло
	if popupLog != nil {
		popupLog("закрытие окна по сообщению " + fmt.Sprintf("%#x", popupCloseMsg))
	}
	popupChosen = key
	procReleaseCapture.Call()
	procDestroyWindow.Call(hwnd)
}

// paintPopup: содержимое окна. Текст, полосы и линия — единственные элементы.
// paintN: журнал первого рисования. Окно рисуется на рабочем столе человека,
// и «пустой кадр» без журнала не объясняет, рисовался контент или нет
var paintN int

func paintPopup(hdc uintptr) {
	s := popupDpi / 96
	if s < 1 {
		s = 1
	}
	if paintN < 6 && popupLog != nil {
		paintN++
		popupLog(fmt.Sprintf("рисую w=%d h=%d строк=%d шрифт=%#x/%#x", popupW, popupH,
			len(popupRows), popupFonts[0], popupFonts[1]))
	}
	// шрифт в dc окна — системный: он выбирается перед рисованием (кадр без
	// шрифта выходил чёрным, текста не было)
	var oldFont uintptr
	if popupFonts[1] != 0 {
		oldFont, _, _ = procSelectObject.Call(hdc, popupFonts[1])
		step("шрифт выбран")
	}
	fillRect(hdc, 0, 0, popupW, popupH, colBase)
	step("фон залит")
	line := 1
	fillRect(hdc, 0, 0, popupW, line, colLine)
	fillRect(hdc, 0, popupH-line, popupW, popupH, colLine)
	fillRect(hdc, 0, 0, line, popupH, colLine)
	fillRect(hdc, popupW-line, 0, popupW, popupH, colLine)

	y := padY * s
	if popupCode != "" {
		var prev uintptr
		if popupFonts[0] != 0 {
			prev, _, _ = procSelectObject.Call(hdc, popupFonts[0])
		}
		drawText(hdc, padX*s, y+(codeH*s-popupAscent[0])/2, popupCode, colAccent)
		if prev != 0 {
			procSelectObject.Call(hdc, prev)
		}
		y += codeH * s
	}
	for _, m := range popupMeta {
		drawText(hdc, padX*s, y+(metaH*s-popupAscent[1])/2, m, colInk3)
		y += metaH * s
	}
	step("строки нарисованы")
	sep := y + sepH*s/2
	fillRect(hdc, padX*s, sep, popupW-padX*s, sep+line, colLine)
	y += sepH * s

	for i, r := range popupRows {
		textY := r.yTop + (rowH*s-popupAscent[1])/2
		if r.act && i == popupHover {
			fillRect(hdc, line, r.yTop, popupW-line, r.yBottom, colSurf)
			fillRect(hdc, 0, r.yTop, 3*s, r.yBottom, colAccent)
			drawText(hdc, padX*s, textY, r.text, colAccent)
			continue
		}
		c := colInk
		if r.key == "exit" {
			c = colInk3
		}
		drawText(hdc, padX*s, textY, r.text, c)
	}
	if oldFont != 0 {
		procSelectObject.Call(hdc, oldFont)
	}
}

func fillRect(hdc uintptr, x1, y1, x2, y2, color int) {
	r := rectLL{left: int32(x1), top: int32(y1), right: int32(x2), bottom: int32(y2)}
	brush, _, _ := procCreateSolidBrush.Call(uintptr(color))
	if brush == 0 {
		return
	}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), brush)
	procDeleteObject.Call(brush)
}

func drawText(hdc uintptr, x, y int, text string, color int) {
	procSetTextColor.Call(hdc, uintptr(color))
	procSetBkColor.Call(hdc, uintptr(colBase))
	u := windows.StringToUTF16(text)
	if len(u) == 0 {
		return
	}
	procTextOutW.Call(hdc, uintptr(x), uintptr(y), uintptr(len(u)), uintptr(unsafe.Pointer(&u[0])))
}

// makeFonts: моноширинный шрифт. Cascadia Mono есть в Windows 11; GDI подбирает
// ближайший моноширинный, если имени нет (Windows 10). Заодно мерятся ascent и
// ширина символа: по ним раскладываются строки.
func makeFonts() {
	s := popupDpi / 96
	if s < 1 {
		s = 1
	}
	for i, px := range [2]int{codeFont, rowFont} {
		lf := logFont{height: int32(-px * s), weight: 400, charSet: 1,
			outPrecision: 4, clipPrecision: 0, quality: 5, pitchAndFamily: 2}
		if i == 0 {
			lf.weight = 700
		}
		copy(lf.faceName[:], windows.StringToUTF16("Cascadia Mono"))
		h, _, _ := procCreateFontW.Call(uintptr(lf.height), 0, 0, 0, uintptr(lf.weight),
			0, 0, 0, uintptr(lf.charSet), uintptr(lf.outPrecision), uintptr(lf.clipPrecision),
			uintptr(lf.quality), uintptr(lf.pitchAndFamily), uintptr(unsafe.Pointer(&lf.faceName[0])))
		popupFonts[i] = h
		if h == 0 {
			continue
		}
		hdc, _, _ := procGetDC.Call(0)
		if hdc == 0 {
			continue
		}
		old, _, _ := procSelectObject.Call(hdc, h)
		var tm textMetric
		procGetTextMetricsW.Call(hdc, uintptr(unsafe.Pointer(&tm)))
		popupAscent[i] = int(tm.ascent)
		popupCharW[i] = int(tm.avgCharWidth)
		procSelectObject.Call(hdc, old)
		procReleaseDC.Call(0, hdc)
	}
	if popupAscent[0] == 0 {
		popupAscent[0] = codeFont * s
	}
	if popupAscent[1] == 0 {
		popupAscent[1] = rowFont * s
	}
	if popupCharW[0] == 0 {
		popupCharW[0] = codeFont * s * 6 / 10
	}
	if popupCharW[1] == 0 {
		popupCharW[1] = rowFont * s * 6 / 10
	}
}

func destroyFonts() {
	for _, f := range popupFonts {
		if f != 0 {
			procDeleteObject.Call(f)
		}
	}
	popupFonts = [2]uintptr{}
}

// capturePopup: снимок окна в PNG — рисунок проверяется по файлу.
// captureWindow: снимок окна через PrintWindow. Кадр области экрана под окном
// давал чужие пиксели: окно создано и показано, но поверх него стоит окно
// человека, и снимок вышел браузером (проверено). PrintWindow рисует окно в dc
// независимо от того, чем оно закрыто. PW_CLIENTONLY = 1, PW_RENDERFULLCONTENT = 2
func captureWindow(hwnd uintptr, w, h int, path string) error {
	if hwnd == 0 {
		// dc экрана: окно снимка уже закрыто, и снимок пошел бы поверх
		// рабочего стола человека
		return fmt.Errorf("окна нет")
	}
	hdc, _, _ := procGetDC.Call(hwnd)
	if hdc == 0 {
		return fmt.Errorf("dc окна нет")
	}
	defer procReleaseDC.Call(hwnd, hdc)
	bi := bitmapInfo{header: bitmapInfoHeader{
		size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), width: uint32(w),
		height: uint32(-h), planes: 1, bits: 32,
	}}
	var bits unsafe.Pointer
	dib, _, _ := procCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return fmt.Errorf("dib не создан")
	}
	defer procDeleteObject.Call(dib)
	if bits == nil {
		return fmt.Errorf("биты dib не заданы")
	}
	mem, _, _ := procCreateCompatibleDC.Call(hdc)
	if mem == 0 {
		return fmt.Errorf("dc памяти нет")
	}
	defer procDeleteDC.Call(mem)
	old, _, _ := procSelectObject.Call(mem, dib)
	procPrintWindow.Call(hwnd, mem, 1|2)
	procSelectObject.Call(mem, old)
	pix := unsafe.Slice((*byte)(bits), w*h*4)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			i := (row*w + col) * 4
			img.Set(col, row, color.RGBA{R: pix[i+2], G: pix[i+1], B: pix[i], A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func capturePopup(path string) error {
	step("capture начинается, окно " + fmt.Sprintf("%#x", popupHwnd))
	err := captureWindow(popupHwnd, popupW, popupH, path)
	if err != nil {
		step("capture отказ: " + err.Error())
		return err
	}
	step("capture записан")
	return nil
}

// captureRect: снимок прямоугольника dc в PNG. Источник — любой dc: окно, которое
// рисуем мы, или экран целиком (меню рисует система, и его окна у нашего
// процесса нет). Диб-секция создаётся с отрицательной высотой: строки идут
// сверху вниз, порядок байт — BGRX
func captureRect(hdc uintptr, x, y, w, h int, path string) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("размер снимка %d на %d", w, h)
	}
	bi := bitmapInfo{header: bitmapInfoHeader{
		size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), width: uint32(w),
		height: uint32(-h), planes: 1, bits: 32,
	}}
	// bits задаёт Windows по адресу VOID**; переменная unsafe.Pointer, чтобы
	// чтения не требовали превращения uintptr в указатель
	var bits unsafe.Pointer
	dib, _, _ := procCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 {
		return fmt.Errorf("dib не создан")
	}
	defer procDeleteObject.Call(dib)
	if bits == nil {
		return fmt.Errorf("биты dib не заданы")
	}
	mem, _, _ := procCreateCompatibleDC.Call(hdc)
	if mem == 0 {
		return fmt.Errorf("dc памяти нет")
	}
	defer procDeleteDC.Call(mem)
	old, _, _ := procSelectObject.Call(mem, dib)
	procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), hdc, uintptr(x), uintptr(y), srccopy)
	procSelectObject.Call(mem, old)
	pix := unsafe.Slice((*byte)(bits), w*h*4)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			i := (row*w + col) * 4
			img.Set(col, row, color.RGBA{R: pix[i+2], G: pix[i+1], B: pix[i], A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// popupSelfTest: создание окна по шагам, результат в журнал. Окно лотка рисуется
// на рабочем столе человека, и «окно не создано» без кода ошибки ничего не
// объясняет: тест регистрирует класс и по очереди пробует стили, записывая, что
// вернул CreateWindowExW.
func popupSelfTest(dir string) {
	logf := func(s string) { agent.AppendReportLog(dir, "wintest: "+s) }
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cls := windows.StringToUTF16Ptr("krot-agent-popup")
	name := windows.StringToUTF16Ptr("krot test")
	wc := wndClassEx{size: uint32(unsafe.Sizeof(wndClassEx{})),
		wndProc: syscall.NewCallback(popupWndProc), hInstance: hInst, class: cls}
	r, _, e1 := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	logf("atom=" + fmt.Sprint(r) + " err=" + fmt.Sprint(e1))
	// WS_VISIBLE и WS_CHILD — контрольные стили: по ним видно, что отказ
	//_specificен для всплывающего окна
	for _, style := range []uintptr{wsPopup, 0x10000000, 0x40000000} {
		hwnd, r2, e := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)),
			uintptr(unsafe.Pointer(name)), style, 100, 100, 200, 200, 0, 0, hInst, 0)
		logf(fmt.Sprintf("style=%#x hwnd=%#x r2=%#x err=%v last=%v", style, hwnd, r2, e, windows.GetLastError()))
		if hwnd != 0 {
			procDestroyWindow.Call(hwnd)
		}
	}
}

// lastErrCode: GetLastError как число. X/sys возвращает error, и когда кода
// ошибки нет возвращается nil — приведение к Errno паникует (проверено на
// живой машине: лоток падал в popupDiagnose с «interface conversion: error is
// nil, not syscall.Errno» и значок не поднимался)
func lastErrCode() uint32 {
	if e, ok := windows.GetLastError().(syscall.Errno); ok {
		return uint32(e)
	}
	return 0
}

// popupDiagnose: окна создаются по шагам, результат в журнал снимка.
// CreateWindowExW возвращает NULL без кода ошибки — причину видит только
// перебор: класс с курсором и без, стиль с WS_VISIBLE и без. Журнал снимка
// пишет пользовательский процесс: журнал службы ему не дописать.
func popupDiagnose(logf func(string)) {
	if logf == nil {
		return
	}
	hInst, _, _ := procGetModuleHandleW.Call(0)
	cur, _, _ := procLoadCursorW.Call(0, uintptr(0x7F)) /*IDC_ARROW*/
	brush, _, _ := procGetSysColorBrush.Call(2)         /*COLOR_WINDOW*/
	classes := []struct {
		name  string
		cur   uintptr
		brush uintptr
	}{
		{"krot-diag-plain", 0, 0},
		{"krot-diag-arrow", cur, brush},
	}
	styles := []struct {
		name  string
		style uintptr
	}{
		{"popup", wsPopup},
		{"popup+clip", wsPopup | wsClip},
		{"popup+clip+visible", wsPopup | wsClip | wsVisible},
		{"visible", wsVisible},
		{"plain", 0},
	}
	for _, c := range classes {
		cls := windows.StringToUTF16Ptr(c.name)
		r, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wndClassEx{
			size:      uint32(unsafe.Sizeof(wndClassEx{})),
			wndProc:   syscall.NewCallback(popupWndProc),
			hInstance: hInst, hCursor: c.cur, hBack: c.brush, class: cls,
		})))
		logf("class " + c.name + " atom=" + fmt.Sprint(r) + " err=" + fmt.Sprint(e))
		for i, st := range styles {
			hwnd, r2, e := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)),
				uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("krot diag"))),
				st.style, 100, 100, 200, 200, 0, 0, hInst, 0)
			logf(fmt.Sprintf("%s/%d %s: hwnd=%#x r2=%#x err=%v last=%d", c.name, i, st.name, hwnd, r2, e,
				lastErrCode()))
			if hwnd != 0 {
				procDestroyWindow.Call(hwnd)
			}
		}
	}
}

// ensurePopupClass: класс регистрируется один раз. Повторная регистрация имени
// возвращает 0 и код 1411 (CLASS_ALREADY_EXISTS) — diagnostika регистрирует
// класс раньше окна, и второй вызов не должен считать это отказом.
func ensurePopupClass(hInst uintptr) error {
	if popupClass != "" {
		return nil
	}
	cls := windows.StringToUTF16Ptr("krot-agent-popup")
	r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wndClassEx{
		size:      uint32(unsafe.Sizeof(wndClassEx{})),
		wndProc:   syscall.NewCallback(popupWndProc),
		hInstance: hInst,
		class:     cls,
	})))
	if r == 0 {
		if le, ok := windows.GetLastError().(windows.Errno); !ok || le != 1411 {
			return fmt.Errorf("класс окна: %v / %v", err, windows.GetLastError())
		}
	}
	popupAtom = r
	popupClass = "krot-agent-popup"
	if popupLog != nil {
		popupLog("класс, atom=" + fmt.Sprint(r) + " hInst=" + fmt.Sprint(hInst))
	}
	return nil
}

var (
	procLoadCursorW      = user32.NewProc("LoadCursorW")
	procGetSysColorBrush = user32.NewProc("GetSysColorBrush")
)

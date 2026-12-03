//go:build windows

package main

// Значок в лотке: код машины, результат последнего репорта, «отправить
// сейчас» и «открыть панель». Лоток — часть пользовательского сеанса: служба
// сидит в сеансе служб и значок показать не может.

import (
	"fmt"
	"image"
	"image/color"
	"os/exec"
	"time"

	"github.com/ZaininDH/krot/internal/agent"
	"github.com/lxn/walk"
)

func trayMain(dir string) int {
	mw, err := walk.NewMainWindow()
	if err != nil {
		fmt.Println("лоток:", err)
		return 1
	}
	ni, err := walk.NewNotifyIcon(mw)
	if err != nil {
		fmt.Println("лоток:", err)
		return 1
	}
	defer ni.Dispose()

	ic, err := walk.NewIconFromImage(trayIcon())
	if err != nil {
		fmt.Println("значок:", err)
		return 1
	}
	if err := ni.SetIcon(ic); err != nil {
		fmt.Println("значок:", err)
		return 1
	}

	refresh := func() {
		st, _ := agent.LoadStatus(agent.StatusPath(dir))
		_ = ni.SetToolTip(tooltip(st))
	}
	refresh()

	send := walk.NewAction()
	_ = send.SetText("&Отправить сейчас")
	send.Triggered().Attach(func() {
		go func() {
			if d, err := deps(dir); err == nil {
				_ = agent.RunOnce(d)
			}
			refresh()
		}()
	})
	if err := ni.ContextMenu().Actions().Add(send); err != nil {
		fmt.Println("меню:", err)
		return 1
	}
	panel := walk.NewAction()
	_ = panel.SetText("&Открыть панель")
	panel.Triggered().Attach(func() { openPanel(dir) })
	if err := ni.ContextMenu().Actions().Add(panel); err != nil {
		fmt.Println("меню:", err)
		return 1
	}
	exit := walk.NewAction()
	_ = exit.SetText("&Выход")
	exit.Triggered().Attach(func() { walk.App().Exit(0) })
	if err := ni.ContextMenu().Actions().Add(exit); err != nil {
		fmt.Println("меню:", err)
		return 1
	}
	if err := ni.SetVisible(true); err != nil {
		fmt.Println("лоток:", err)
		return 1
	}

	// статус читается с диска: служба пишет status.json, лоток показывает
	// его. Обновление каждые 5 с — Shell_NotifyIcon не трогает цикл окна.
	go func() {
		for {
			time.Sleep(5 * time.Second)
			refresh()
		}
	}()

	mw.Run()
	return 0
}

// tooltip: код машины и чем кончился последний репорт. Подсказка ограничена
// Windows, поэтому текст короткий.
func tooltip(st *agent.Status) string {
	if st.Code == "" {
		return "krot: регистрация на сервере…"
	}
	switch st.Result {
	case agent.ResultOK:
		return fmt.Sprintf("krot %s — репорт принят %s", st.Code, st.LastReport)
	case agent.ResultPending:
		return fmt.Sprintf("krot %s — ожидает одобрения", st.Code)
	case agent.ResultBlocked:
		return fmt.Sprintf("krot %s — машина заблокирована", st.Code)
	case agent.ResultRevoked:
		return fmt.Sprintf("krot %s — credential отозван", st.Code)
	case agent.ResultLimited:
		return fmt.Sprintf("krot %s — лимит запросов", st.Code)
	case agent.ResultUnknown:
		return fmt.Sprintf("krot %s — сервер не знает машину", st.Code)
	case agent.ResultError:
		return fmt.Sprintf("krot %s — %s", st.Code, st.Reason)
	}
	return "krot " + st.Code
}

// trayIcon: значок рисуется в коде, отдельного .ico в бинарнике нет.
// Тёмное основание и янтарное кольцо — тот же сигнал, что в панели.
func trayIcon() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	base := color.RGBA{11, 13, 11, 255}
	amber := color.RGBA{255, 176, 0, 255}
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, base)
		}
	}
	for y := 2; y < 14; y++ {
		for x := 2; x < 14; x++ {
			dx, dy := float64(x-7), float64(y-7)
			r := dx*dx + dy*dy
			if r >= 20 && r <= 32 {
				img.Set(x, y, amber)
			}
		}
	}
	return img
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

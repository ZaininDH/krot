package main

// krot-agent — агент учёта машин (spec §5). Служба Windows: репорт при старте
// и каждые interval_sec; лоток показывает код машины. Установка кладёт
// бинарник в Program Files, данные (agent.json, queue.json, status.json) — в
// ProgramData: они переживают установку, обновление и снятие службы (spec §18).
// Конфигурация и релизы читаются из публичного репозитория анонимно:
// GitHub-креденталов на машине агента нет (spec §4).

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/ZaininDH/krot/internal/agent"
)

// Version задаётся при сборке: -ldflags "-X main.Version=1.2.3"
var Version = "1.0.0"

const usage = `krot-agent <команда>

  run          служба: репорт при старте, далее каждые interval_sec
  report-now   один репорт сейчас
  tray         значок в лотке: код машины и «отправить сейчас»
  tray-launch  поднять лоток в сеансе вошедшего пользователя
  tray-preview <файл.png>  нарисовать окно лотка и сохранить снимок
  install      установить службу
  uninstall    снять службу; agent.json и очередь остаются
  status       состояние последнего репорта
  version      версия агента`

func main() {
	if printsToConsole(os.Args[1:]) {
		attachConsole()
	}
	os.Exit(run(os.Args[1:]))
}

// printsToConsole: команды, которые печатают результат человеку. Служба, лоток
// и запуск лотка ничего не печатают — консоль им не нужна.
func printsToConsole(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "run", "tray", "tray-launch", "tray-probe", "tray-kill", "tray-preview",
		"tray-request-preview", "win-test":
		return false
	}
	return true
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	dir := agent.DefaultDir()
	switch args[0] {
	case "version":
		fmt.Println(Version)
		return 0
	case "status":
		st, err := agent.LoadStatus(agent.StatusPath(dir))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("код: %s\nсостояние: %s\nрезультат: %s\nпоследний репорт: %s\nочередь: %d\n%s\n",
			st.Code, st.State, st.Result, st.LastReport, st.Queue, st.Reason)
		return 0
	case "run":
		d, err := deps(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return platformRun(d)
	case "report-now":
		d, err := deps(dir)
		if err != nil {
			agent.AppendReportLog(dir, "репорт не собран: "+err.Error())
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := agent.RunOnce(d); err != nil {
			agent.AppendReportLog(dir, "репорт не отправлен: "+err.Error())
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		st, _ := agent.LoadStatus(agent.StatusPath(dir))
		msg := fmt.Sprintf("код %s: %s %s", st.Code, st.Result, st.Reason)
		agent.AppendReportLog(dir, msg)
		fmt.Println(msg)
		return 0
	case "tray":
		return trayMain(dir)
	case "tray-launch":
		return platformLaunchTray(dir)
	case "tray-launch-sess":
		// лоток в указанный сеанс: снимок меню ловится только в сеансе с
		// подключённым экраном, и при активном RDP это rdp-сеанс, не console
		if len(args) < 2 {
			fmt.Println("нужен номер сеанса")
			return 1
		}
		id, err := strconv.Atoi(args[1])
		if err != nil {
			fmt.Println("номер сеанса: " + err.Error())
			return 1
		}
		return platformLaunchTrayIn(dir, uint32(id))
	case "tray-probe":
		platformTrayProbe(dir)
		fmt.Println("журнал: " + agent.ProbeLogPath(dir))
		return 0
	case "tray-kill":
		platformTrayKill(dir)
		fmt.Println("журнал: " + agent.ProbeLogPath(dir))
		return 0
	case "win-test":
		platformWinTest(dir)
		return 0
	case "tray-request-preview":
		// режим снимка: menu (меню рисует система) или popup (окно рисуем мы)
		mode, rest := "menu", args[1:]
		if len(rest) > 0 && (rest[0] == "menu" || rest[0] == "popup") {
			mode, rest = rest[0], rest[1:]
		}
		out := agent.PreviewPath(dir)
		if len(rest) > 0 {
			out = rest[0]
		}
		// номер запроса: лоток исполняет один номер один раз, и повторный
		// запрос того же текста тоже исполняется
		nonce := fmt.Sprint(time.Now().UnixNano())
		if err := os.WriteFile(agent.PreviewFlagPath(dir),
			[]byte(agent.PreviewFlagRun(mode, out, nonce)), 0644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("флаг снимка: " + agent.PreviewFlagPath(dir))
		return 0
	case "tray-preview":
		out := agent.PreviewPath(dir)
		if len(args) > 1 {
			out = args[1]
		}
		return platformPreview(dir, out)
	case "tray-launch-preview":
		out := agent.PreviewPath(dir)
		if len(args) > 1 {
			out = args[1]
		}
		return platformLaunchPreview(dir, out)
	case "install":
		return platformInstall(dir)
	case "uninstall":
		return platformUninstall(dir)
	}
	fmt.Fprintln(os.Stderr, "неизвестная команда "+args[0]+"\n\n"+usage)
	return 2
}

// deps: всё, что нужно циклу. Конфигурация берётся из репозитория; если
// репозиторий недоступен, агент работает по сохранённой копии — offline-окно
// не требует сети, очередь копится на диске.
func deps(dir string) (*agent.Deps, error) {
	if err := agent.EnsureDir(dir); err != nil {
		return nil, err
	}
	st, err := agent.LoadState(agent.StatePath(dir))
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		st = &agent.State{}
	}
	cfg, _ := agent.LoadConfig(agent.ConfigPath(dir))
	repo := envOr("KROT_REPO", "ZaininDH/krot")
	if doc, err := agent.AcceptConfig(agent.HTTPFetcher{}, agent.DefaultSources(repo), cfg); err == nil {
		cfg = doc
		_ = agent.SaveConfig(agent.ConfigPath(dir), doc)
	}
	base := envOr("KROT_BASE", "")
	if cfg != nil && len(cfg.Endpoints) > 0 {
		base = cfg.Endpoints[0]
	}
	if base == "" {
		return nil, fmt.Errorf("сервер не задан: конфигурация без endpoints")
	}
	return &agent.Deps{
		State:        st,
		StatePath:    agent.StatePath(dir),
		QueuePath:    agent.QueuePath(dir),
		StatusPath:   agent.StatusPath(dir),
		Transport:    &agent.HTTPTransport{Base: base},
		Hostname:     osHostname(),
		Collect:      agent.CollectRaw,
		Now:          time.Now,
		AgentVersion: Version,
		Config:       cfg,
		Fetch:        agent.HTTPFetcher{},
		ExePath:      agent.ExePath(agent.DefaultExeDir()),
		RunUpdate:    true,
		UpdateDir:    dir,
		UnbindExe:    platformUnbindExe,
		Log:          fileLogger(agent.LogPath(dir)),
	}, nil
}

// depsLite: лотку нужен только статус и адрес панели. Сеть при старте лотка
// не трогается: лоток поднимается мгновенно, «отправить сейчас» делает полный
// deps в момент нажатия.
func depsLite(dir string) (*agent.Deps, error) {
	if err := agent.EnsureDir(dir); err != nil {
		return nil, err
	}
	cfg, _ := agent.LoadConfig(agent.ConfigPath(dir))
	base := envOr("KROT_BASE", "")
	if cfg != nil && len(cfg.Endpoints) > 0 {
		base = cfg.Endpoints[0]
	}
	if base == "" {
		return nil, fmt.Errorf("сервер не задан: конфигурация без endpoints")
	}
	return &agent.Deps{
		State:      &agent.State{},
		StatusPath: agent.StatusPath(dir),
		Transport:  &agent.HTTPTransport{Base: base},
		Hostname:   osHostname(),
		Now:        time.Now,
		Config:     cfg,
		// лоток пишет в stdout. Журнал ему передаёт служба: launchTray открывает
		// tray.log и отдаёт handle как наследованный stdout. Сам лоток под
		// пользователем файл службы дописать не может — файл создаёт служба, и
		// ACE Пользователей на него ReadAndExecute. Лоток из HKLM Run пишет в
		// никуда: бинарник собран без консоли
		Log: func(msg string) { fmt.Println(msg) },
	}, nil
}

// fileLogger: журнал службы в ProgramData. Служба Windows не имеет консоли,
// и причину молчания машины можно узнать только из файла.
func fileLogger(path string) func(string) {
	return func(msg string) {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), msg)
	}
}

// osHostname: имя машины для enroll (spec §7).
func osHostname() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return h
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

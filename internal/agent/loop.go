package agent

// Цикл агента (spec §5, §6): репорт при старте, далее каждые interval_sec.
// Снимок собирается из дампа collector'а, кладётся в очередь, отправляется
// батчем. agent.json пишется только при enroll — цикл не имеет права
// трогать идентичность (spec §18).

import (
	"errors"
	"os"
	"strings"
	"time"

	"github.com/ZaininDH/krot/internal/api"
)

// agentSources: откуда агент читает канал релизов. Первыми — сервера из
// конфигурации (релизы на сервере krot, план 2026-12-16), затем GitHub
// запасным: канал там замрёт на последней опубликованной версии, и это
// безопасно — версия ниже локальной отвергается. KROT_SOURCES переопределяет
// список целиком (зеркала и тесты).
func agentSources(d *Deps) []string {
	if v := os.Getenv("KROT_SOURCES"); v != "" {
		var out []string
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	var out []string
	if d.Config != nil {
		for _, e := range d.Config.Endpoints {
			if e = strings.TrimSuffix(strings.TrimSpace(e), "/"); e != "" {
				out = append(out, e)
			}
		}
	}
	return append(out, DefaultSources(envRepo())...)
}

func envRepo() string {
	if v := os.Getenv("KROT_REPO"); v != "" {
		return v
	}
	return "ZaininDH/krot"
}

// DefaultInterval — интервал по умолчанию; конфигурация его перекрывает
// (spec §4: интервал задаёт сервер).
const DefaultInterval = 7200 * time.Second

// Deps — всё, что нужно циклу: состояние, очередь, транспорт, collector и
// часы. Collector и часы подставляемые: цикл проверяется на Linux.
type Deps struct {
	State      *State
	StatePath  string
	QueuePath  string
	StatusPath string
	// ConfigPath: конфигурация, принятая с сервера (план переезда
	// 2026-12-16). Пустой путь — конфигурация не сохраняется на диск.
	ConfigPath   string
	Transport    Transport
	Hostname     string
	Collect      func() ([]byte, error)
	Now          func() time.Time
	AgentVersion string
	Config       *api.ConfigDoc
	Tick         func(time.Duration) <-chan time.Time
	Stopped      bool
	Restart      bool
	// Update: самообновление. Fetch и ExePath задаются боевым кодом; тесты
	// подставляют fake-репозиторий. RunUpdate включает проверку канала.
	Fetch     Fetcher
	ExePath   string
	RunUpdate bool
	// UpdateDir: каталог данных, где лоток оставляет флаг «проверь канал».
	// Пустой — флаг не смотрим.
	UpdateDir string
	// Poll: как часто цикл смотрит флаг лотка. Тесты подставляют короткий тик.
	Poll func() time.Duration
	Log  func(string)
	// UnbindExe: снять процессы, которые держат бинарник (лоток прежней
	// версии). Windows не даёт переименовать занятый файл; на других
	// платформах хук пустой.
	UnbindExe func(path string)
}

// Interval: интервал из конфигурации; пустая конфигурация — дефолт.
func Interval(cfg *api.ConfigDoc) time.Duration {
	if cfg == nil || cfg.IntervalSec <= 0 {
		return DefaultInterval
	}
	return time.Duration(cfg.IntervalSec) * time.Second
}

func (d *Deps) log(msg string) {
	if d.Log != nil {
		d.Log(msg)
	}
}

// RunOnce: один прогон. Возвращает ошибку, если что-то не удалось; цикл
// продолжает работу после ошибки. Статус пишется при каждом исходе: лоток
// должен показывать, почему машина молчит.
func RunOnce(d *Deps) error {
	if d.Stopped {
		return nil
	}
	// обновление раньше сбора: новый бинарник будет запущен перезапуском
	// службы, и следующий прогон идёт уже новой версией
	if d.RunUpdate && d.Fetch != nil && d.ExePath != "" {
		installed, err := Update(d.Fetch, agentSources(d), Channel(d.Config), d.AgentVersion, d.ExePath, d.UnbindExe)
		if err != nil {
			d.log("обновление: " + err.Error())
			// Неудавшееся обновление могло уже попросить лоток выйти: флаг
			// ставится до замены бинарника. Если замены не случилось, флаг
			// обязан быть снят — иначе каждый новый лоток выходит по нему до
			// перезапуска службы (инцидент KR-NFXV, 2026-12-16)
			if d.UpdateDir != "" {
				_ = ClearTrayExit(d.UpdateDir)
			}
		}
		if installed {
			d.Restart = true
			d.log("обновление установлено: перезапуск службы")
			return nil
		}
	}
	raw, err := d.Collect()
	if err != nil {
		d.writeStatus(ResultError, "collector: "+err.Error())
		return err
	}

	if d.State.Credential == "" {
		fp, err := FingerprintFromDump(raw)
		if err != nil {
			d.writeStatus(ResultError, err.Error())
			return err
		}
		if d.Hostname == "" {
			d.writeStatus(ResultError, errNoHostname.Error())
			return errNoHostname
		}
		if err := Enroll(d.Transport, d.State, fp, d.Hostname); err != nil {
			d.writeStatus(ResultError, "enroll: "+err.Error())
			return err
		}
		if err := SaveState(d.StatePath, d.State); err != nil {
			return err
		}
	}
	if d.State.Credential == "" {
		// credential не получен: сервер говорит «уже выдан», а на диске его
		// нет — отправлять нечем, enroll повторится в следующем прогоне
		d.log("credential не получен: репорт не отправляется")
		return nil
	}

	q, err := LoadQueue(d.QueuePath)
	if err != nil {
		if !os.IsNotExist(err) {
			d.writeStatus(ResultError, err.Error())
			return err
		}
		q = nil
	}
	q = ExpireQueue(q, d.Now())
	q, err = CollectReport(raw, d.AgentVersion, d.Now().UTC().Format(time.RFC3339), q, d.State)
	if err != nil {
		d.writeStatus(ResultError, err.Error())
		return err
	}
	if err := SaveQueue(d.QueuePath, q); err != nil {
		return err
	}

	left, res, err := SendReports(d.Transport, d.State, q)
	if err != nil {
		d.writeStatus(ResultError, "отправка: "+err.Error())
		return err
	}
	if res == nil {
		return nil
	}
	if s, ok := res.Data["state"].(string); ok && s != "" {
		// состояние одобрения приходит в ответе на репорт: лоток показывает
		// pending/active/blocked. На диске состояние одобрения не пишется
		d.State.State = s
	}
	if res.Code == "" {
		// конфигурация приходит с каждым репортом (план переезда 2026-12-16):
		// интервал, модули и канал действуют со следующего прогона, адрес
		// сервера переключается на приоритетный из нового списка
		d.applyResponseConfig(res.Data["config"])
	}
	if IsStop(res) {
		d.Stopped = true
		d.log("отправка остановлена: " + res.Message)
	}
	if err := SaveQueue(d.QueuePath, left); err != nil {
		return err
	}
	d.writeStatus(Outcome(res), Reson(res), left)
	return nil
}

// Outcome: результат прогона одним словом; лоток и панель показывают его.
func Outcome(res *Response) string {
	switch res.Code {
	case "":
		return ResultOK
	case "device_pending":
		return ResultPending
	case "device_blocked":
		return ResultBlocked
	case "credential_expired":
		return ResultRevoked
	case "rate_limited":
		return ResultLimited
	case "unknown_device":
		return ResultUnknown
	}
	return ResultError
}

func Reson(res *Response) string {
	if res.Code == "" {
		return ""
	}
	if res.Message != "" {
		return res.Code + ": " + res.Message
	}
	return res.Code
}

// writeStatus: статус пишется при каждом исходе. LastReport сдвигается только
// при принятом репорте: время последнего репорта — время, когда сервер
// подтвердил приём, а не время последней попытки.
func (d *Deps) writeStatus(result, reason string, queue ...[]QueueItem) {
	if d.StatusPath == "" {
		return
	}
	st, err := LoadStatus(d.StatusPath)
	if err != nil {
		return
	}
	n := -1
	if len(queue) > 0 {
		n = len(queue[0])
	}
	st.Code = d.State.Code
	st.State = d.State.State
	st.Version = d.AgentVersion
	st.Reason = reason
	if n >= 0 {
		st.Queue = n
	}
	if result == ResultOK {
		st.LastReport = d.Now().UTC().Format(time.RFC3339)
	}
	st.Result = result
	_ = SaveStatus(d.StatusPath, st)
}

// IsStop: отзыв credential — единственный код, после которого агент
// прекращает отправку (spec §9).
func IsStop(res *Response) bool { return res != nil && res.Code == "credential_expired" }

// DefaultPoll: как часто служба смотрит флаг лотка. Интервал репорта большой
// (2 ч), и запрос «обновить агент» из лотка не должен ждать его конца.
const DefaultPoll = 15 * time.Second

// RunLoop: репорт при старте, затем интервал. stop-канал проверяется раньше
// тика, чтобы остановка не ждала окончания интервала. Флаг лотка (UpdateDir)
// поднимает прогон раньше интервала.
func RunLoop(d *Deps, stop <-chan struct{}) {
	tick := d.Tick
	if tick == nil {
		tick = time.After
	}
	poll := d.Poll
	if poll == nil {
		poll = func() time.Duration { return DefaultPoll }
	}
	for {
		if err := RunOnce(d); err != nil {
			d.log("прогон: " + err.Error())
		}
		if d.Restart {
			// новый бинарник лежит на диске: служба должна запуститься им.
			// Цикл заканчивается, восстановление службы (ServiceRestart)
			// поднимает её через несколько секунд
			return
		}
		select {
		case <-stop:
			return
		default:
		}
		// ожидание: интервал репорта, остановка, или запрос лотка
		next := Interval(d.Config)
		start := d.Now()
		for {
			select {
			case <-stop:
				return
			case <-tick(poll()):
			}
			if d.UpdateDir != "" && TakeUpdate(d.UpdateDir) {
				d.log("лоток просил проверить канал")
				break
			}
			if d.Now().Sub(start) >= next {
				break
			}
		}
	}
}

var errNoHostname = errors.New("hostname пустой: enroll не делается")

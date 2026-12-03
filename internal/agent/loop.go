package agent

// Цикл агента (spec §5, §6): репорт при старте, далее каждые interval_sec.
// Снимок собирается из дампа collector'а, кладётся в очередь, отправляется
// батчем. agent.json пишется только при enroll — цикл не имеет права
// трогать идентичность (spec §18).

import (
	"errors"
	"os"
	"time"

	"github.com/ZaininDH/krot/internal/api"
)

// DefaultInterval — интервал по умолчанию; конфигурация его перекрывает
// (spec §4: интервал задаёт сервер).
const DefaultInterval = 7200 * time.Second

// Deps — всё, что нужно циклу: состояние, очередь, транспорт, collector и
// часы. Collector и часы подставляемые: цикл проверяется на Linux.
type Deps struct {
	State        *State
	StatePath    string
	QueuePath    string
	Transport    Transport
	Hostname     string
	Collect      func() ([]byte, error)
	Now          func() time.Time
	AgentVersion string
	Config       *api.ConfigDoc
	Tick         func(time.Duration) <-chan time.Time
	Stopped      bool
	Log          func(string)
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
// продолжает работу после ошибки.
func RunOnce(d *Deps) error {
	if d.Stopped {
		return nil
	}
	raw, err := d.Collect()
	if err != nil {
		return err
	}

	if d.State.Credential == "" {
		fp, err := FingerprintFromDump(raw)
		if err != nil {
			return err
		}
		if d.Hostname == "" {
			return errNoHostname
		}
		if err := Enroll(d.Transport, d.State, fp, d.Hostname); err != nil {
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
			return err
		}
		q = nil
	}
	q = ExpireQueue(q, d.Now())
	q, err = CollectReport(raw, d.AgentVersion, d.Now().UTC().Format(time.RFC3339), q, d.State)
	if err != nil {
		return err
	}
	if err := SaveQueue(d.QueuePath, q); err != nil {
		return err
	}

	left, res, err := SendReports(d.Transport, d.State, q)
	if err != nil {
		return err
	}
	if res == nil {
		return nil
	}
	if IsStop(res) {
		d.Stopped = true
		d.log("отправка остановлена: " + res.Message)
	}
	if err := SaveQueue(d.QueuePath, left); err != nil {
		return err
	}
	return nil
}

// IsStop: отзыв credential — единственный код, после которого агент
// прекращает отправку (spec §9).
func IsStop(res *Response) bool { return res != nil && res.Code == "credential_expired" }

// RunLoop: репорт при старте, затем интервал. stop-канал проверяется раньше
// тика, чтобы остановка не ждала окончания интервала.
func RunLoop(d *Deps, stop <-chan struct{}) {
	tick := d.Tick
	if tick == nil {
		tick = time.After
	}
	for {
		if err := RunOnce(d); err != nil {
			d.log("прогон: " + err.Error())
		}
		select {
		case <-stop:
			return
		default:
		}
		select {
		case <-tick(Interval(d.Config)):
		case <-stop:
			return
		}
	}
}

var errNoHostname = errors.New("hostname пустой: enroll не делается")

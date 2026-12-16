package api

import (
	"sync"
	"time"
)

// RateLimiter — скользящее окно в одну минуту по паре (эндпоинт, IP).
// Лимиты spec §9: enroll 20, report 120, login 10.
type RateLimiter struct {
	mu     sync.Mutex
	limits map[string]int
	hits   map[string][]time.Time
	now    func() time.Time
}

// DefaultLimits — лимиты по имени эндпоинта.
var DefaultLimits = map[string]int{"enroll": 20, "report": 120, "login": 10, "release": 120, "setup": 30}

func NewRateLimiter(limits map[string]int) *RateLimiter {
	l := &RateLimiter{limits: limits, hits: map[string][]time.Time{}, now: time.Now}
	return l
}

func (l *RateLimiter) Limit(name string) int { return l.limits[name] }

// Allow регистрирует запрос и говорит, можно ли его выполнить.
func (l *RateLimiter) Allow(name, ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	limit, ok := l.limits[name]
	if !ok {
		return true
	}
	window := time.Minute
	cur := l.now().UTC()
	var kept []time.Time
	for _, t := range l.hits[name+"|"+ip] {
		if cur.Sub(t) < window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.hits[name+"|"+ip] = kept
		return false
	}
	kept = append(kept, cur)
	l.hits[name+"|"+ip] = kept
	return true
}

// RetryAfter — сколько секунд ждать до следующей попытки: возраст самого
// старого запроса в окне.
func (l *RateLimiter) RetryAfter(name, ip string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur := l.now().UTC()
	window := time.Minute
	var oldest time.Time
	for _, t := range l.hits[name+"|"+ip] {
		if cur.Sub(t) < window && (oldest.IsZero() || t.Before(oldest)) {
			oldest = t
		}
	}
	if oldest.IsZero() {
		return 1
	}
	after := int((window - cur.Sub(oldest)) / time.Second)
	if after < 1 {
		return 1
	}
	return after
}

// Cleanup выкидывает окна, в которых ничего не осталось (фоновый вызов).
func (l *RateLimiter) Cleanup() {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur := l.now().UTC()
	for k, ts := range l.hits {
		var kept []time.Time
		for _, t := range ts {
			if cur.Sub(t) < time.Minute {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(l.hits, k)
		} else {
			l.hits[k] = kept
		}
	}
}

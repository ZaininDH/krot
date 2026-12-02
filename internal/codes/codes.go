package codes

import (
	"crypto/rand"
	"fmt"
	"strings"
)

// Alphabet — base32 без гласных и без I, L, O, 0, 1: код печатается на
// наклейке и читается по телефону.
const Alphabet = "ABCDFEGHJKMNPQRTVWXY"

// Code — 4 символа из алфавита; 16^4 вариантов.
func Code() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "KR-" + Alphabet[:1] + Alphabet[2:3] + Alphabet[3:4] + Alphabet[4:5]
	}
	out := make([]byte, 4)
	for i, c := range b {
		out[i] = Alphabet[int(c)%len(Alphabet)]
	}
	return "KR-" + string(out)
}

// CodeNear — все коды, отличающиеся на один символ (4 позиции × 16 символов).
// Нужен, чтобы новый код не читался как опечатка существующего.
func CodeNear(code string) []string {
	base := strings.TrimPrefix(code, "KR-")
	var out []string
	for i := 0; i < len(base); i++ {
		for _, c := range Alphabet {
			if string(c) == string(base[i]) {
				continue
			}
			mutated := base[:i] + string(c) + base[i+1:]
			out = append(out, "KR-"+mutated)
		}
	}
	return out
}

// Valid — проверка формата, которую панель применяет к запросу агента
// (requested_code) и к коду из панели.
func Valid(code string) bool {
	if !strings.HasPrefix(code, "KR-") || len(code) != 7 {
		return false
	}
	for _, c := range strings.TrimPrefix(code, "KR-") {
		if !strings.Contains(Alphabet, string(c)) {
			return false
		}
	}
	return true
}

// Reserve — список занятых кодов. Проверка занятости и близости — одна
// функция; она вызывается после генерации.
type Reserve struct{ taken map[string]bool }

func NewReserve(taken []string) *Reserve {
	r := &Reserve{taken: map[string]bool{}}
	for _, c := range taken {
		r.taken[c] = true
	}
	return r
}

func (r *Reserve) Has(code string) bool { return r.taken[code] }

// Near — код отличается от занятого ровно на один символ.
func (r *Reserve) Near(code string) (string, bool) {
	for _, near := range CodeNear(code) {
		if r.taken[near] {
			return near, true
		}
	}
	return "", false
}

func (r *Reserve) Add(code string) { r.taken[code] = true }

// Generate — первый свободный код, не читающийся как опечатка занятых.
func Generate(r *Reserve) string {
	for {
		c := Code()
		if !r.Has(c) {
			if near, ok := r.Near(c); ok {
				r.Add(near)
				continue
			}
			r.Add(c)
			return c
		}
	}
}

func (r *Reserve) Count() int { return len(r.taken) }

// KeySecret — 48 hex-знаков: секрет credential.
func KeySecret() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strings.Repeat("0", 48)
	}
	return fmt.Sprintf("%x", b[:])
}

// KeyID — 8 hex-знаков: публичная часть credential.
func KeyID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000"
	}
	return fmt.Sprintf("%x", b[:])
}

// Format — Bearer-значение, которое отдаётся один раз при enroll (spec §9).
func Format(keyID, secret string) string { return "krt1_" + keyID + "_" + secret }

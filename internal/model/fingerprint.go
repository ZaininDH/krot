package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Fingerprint — личность машины: SMBIOS UUID, MAC интерфейсов, серийники
// дисков. По нему связывается ручная и агентная запись и переустановка машины
// не создаёт «новую» машину (spec §7).
type Fingerprint struct {
	SMBIOSUUID  string   `json:"smbios_uuid"`
	MACs        []string `json:"macs"`
	DiskSerials []string `json:"disk_serials"`
}

// ErrEmptyFingerprint — UUID пуст и MAC нет: такую запись опознать нельзя,
// она не сохраняется.
var ErrEmptyFingerprint = errors.New("fingerprint cannot identify a machine")

// Normalize: нормализованный fingerprint — регистр, разделители, сортировка и
// дедупликация. Canonical и хеш считаются по нему; агент и сервер используют
// одну функцию (spec §7).
func (f Fingerprint) Normalize() Fingerprint {
	norm := func(s string) string {
		s = strings.ToUpper(s)
		s = strings.ReplaceAll(s, ":", "")
		s = strings.ReplaceAll(s, "-", "")
		return strings.TrimSpace(s)
	}
	var macs, serials []string
	seenMAC, seenSerial := map[string]bool{}, map[string]bool{}
	for _, m := range f.MACs {
		if n := norm(m); n != "" && !seenMAC[n] {
			seenMAC[n] = true
			macs = append(macs, n)
		}
	}
	for _, s := range f.DiskSerials {
		if n := norm(s); n != "" && !seenSerial[n] {
			seenSerial[n] = true
			serials = append(serials, n)
		}
	}
	sort.Strings(macs)
	sort.Strings(serials)
	return Fingerprint{SMBIOSUUID: norm(f.SMBIOSUUID), MACs: macs, DiskSerials: serials}
}

// Canonical нормализует: UUID и MAC в верхний регистр, двоичные
// разделители убираются, пустые значения отбрасываются, MAC и серийники
// сортируются. Порядок полей фиксирован: uuid|macs|serials.
func (f Fingerprint) Canonical() string {
	n := f.Normalize()
	return n.SMBIOSUUID + "|" + strings.Join(n.MACs, ",") + "|" + strings.Join(n.DiskSerials, ",")
}

// Hash — sha256 канонического вида; по нему панель находит машину до одобрения.
func (f Fingerprint) Hash() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(f.Canonical()))) }

// Validate: UUID пуст и MAC нет — опознать машину нельзя, серийников
// для этого недостаточно (они повторяются на партиях одинакового железа).
func (f Fingerprint) Validate() error {
	c := f.Canonical()
	parts := strings.Split(c, "|")
	if len(parts) != 3 {
		return ErrEmptyFingerprint
	}
	if parts[0] == "" && parts[1] == "" {
		return ErrEmptyFingerprint
	}
	return nil
}

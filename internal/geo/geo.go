package geo

import (
	"encoding/binary"
	"errors"
	"net"
	"time"
)

// Reader — читалка GeoLite2 (MaxMind DB, формат 2.0). Офлайн: файл лежит на
// сервере, интернет для репортов не нужен (spec §12).
type Reader struct {
	data       []byte
	nodeCount  int
	recordSize int
	treeSize   int
	dataStart  int
	dataEnd    int      // конец data-секции: метаданные за ним
	langs      []string // языки базы: город отдаём на первом из них
}

// ErrNotMMDB — файл не MaxMind DB.
var ErrNotMMDB = errors.New("файл не MaxMind DB")

// ограничения из spec (Reader Resource Limits): глубина и число значений
const maxDepth = 128
const maxValues = 65536

var marker = []byte("\xab\xcd\xefMaxMind.com")

// Open разбирает файл.
func Open(b []byte) (*Reader, error) {
	idx := -1
	for i := 0; i+len(marker) <= len(b); i++ {
		if bytesEqual(b[i:i+len(marker)], marker) {
			idx = i
		}
	}
	if idx < 0 {
		return nil, ErrNotMMDB
	}
	r := &Reader{data: b, dataEnd: idx}
	// метаданные идут сразу после маркера; их читаем с лимитом до конца файла
	meta, _, err := r.decodeAt(idx+len(marker), len(b), 0, 1)
	if err != nil {
		return nil, err
	}
	m, ok := meta.(map[string]any)
	if !ok {
		return nil, ErrNotMMDB
	}
	nodeCount, ok1 := m["node_count"].(uint32)
	recordSize, ok2 := m["record_size"].(uint16)
	ipVersion, ok3 := m["ip_version"].(uint16)
	languages, ok4 := m["languages"].([]any)
	if !ok1 || !ok2 || !ok3 || !ok4 || len(languages) == 0 {
		return nil, ErrNotMMDB
	}
	for _, l := range languages {
		if s, ok := l.(string); ok {
			r.langs = append(r.langs, s)
		}
	}
	if ipVersion != 4 {
		return nil, ErrNotMMDB // репорты приходят с IPv4; v6-база требует отдельной ветки
	}
	if recordSize%4 != 0 || recordSize < 24 || recordSize > 32 {
		return nil, ErrNotMMDB
	}
	r.nodeCount = int(nodeCount)
	r.recordSize = int(recordSize)
	r.treeSize = (r.recordSize * 2 / 8) * r.nodeCount
	r.dataStart = r.treeSize + 16
	if r.dataStart > r.dataEnd {
		return nil, ErrNotMMDB
	}
	return r, nil
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// City — город по IPv4. false, когда адреса в базе нет.
func (r *Reader) City(ip string) (string, bool) {
	x := net.ParseIP(ip)
	if x == nil {
		return "", false
	}
	v4 := x.To4()
	if v4 == nil {
		return "", false
	}
	node := 0
	for bit := 0; bit < 32; bit++ {
		if node >= r.nodeCount {
			break
		}
		if v4[bit/8]&(1<<(7-bit%8)) == 0 {
			node = r.left(node)
		} else {
			node = r.right(node)
		}
	}
	if node == r.nodeCount {
		return "", false // узел ведёт в «не найдено»
	}
	if node < r.nodeCount {
		return "", false // дерево оборвалось: адреса в базе нет
	}
	offset := r.dataStart + (node - r.nodeCount)
	if offset >= r.dataEnd {
		return "", false
	}
	v, _, err := r.decodeAt(offset, r.dataEnd, 0, 1)
	if err != nil {
		return "", false
	}
	return r.cityOf(v)
}

// cityOf: город, страну отдаём на первом языке базы; отсутствие города
// не считается городом (spec: данные о городе необязательны).
func (r *Reader) cityOf(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}
	sub, ok := m["city"].(map[string]any)
	if !ok {
		return "", false
	}
	names, ok := sub["names"].(map[string]any)
	if !ok {
		return "", false
	}
	for _, lang := range r.langs {
		if s, ok := names[lang].(string); ok && s != "" {
			return s, true
		}
	}
	for _, lang := range []string{"en", "de", "es", "fr", "ja", "pt-BR", "zh-CN"} {
		if s, ok := names[lang].(string); ok && s != "" {
			return s, true
		}
	}
	return "", false
}

func (r *Reader) left(node int) int { return r.record(node, 0) }

func (r *Reader) right(node int) int { return r.record(node, 1) }

// record — значение записи узла; big-endian, упаковка по spec 2.0.
func (r *Reader) record(node, index int) int {
	size := r.recordSize * 2 / 8
	base := node * size
	if base+size > r.dataStart {
		return r.nodeCount
	}
	switch r.recordSize {
	case 24:
		if index == 0 {
			return int(r.data[base])<<16 | int(r.data[base+1])<<8 | int(r.data[base+2])
		}
		return int(r.data[base+3])<<16 | int(r.data[base+4])<<8 | int(r.data[base+5])
	case 28:
		high := int(r.data[base+3])
		if index == 0 {
			return (high&0xf)<<24 | int(r.data[base])<<16 | int(r.data[base+1])<<8 | int(r.data[base+2])
		}
		return (high>>4)<<24 | int(r.data[base+4])<<16 | int(r.data[base+5])<<8 | int(r.data[base+6])
	case 32:
		if index == 0 {
			return int(binary.BigEndian.Uint32(r.data[base : base+4]))
		}
		return int(binary.BigEndian.Uint32(r.data[base+4 : base+8]))
	}
	return r.nodeCount
}

// decodeAt читает одно значение; limit — граница читаемой области (dataEnd для
// data-секции, конец файла для метаданных). Возвращает число прочитанных байтов.
func (r *Reader) decodeAt(offset, limit, depth, values int) (any, int, error) {
	if depth > maxDepth || values > maxValues {
		return nil, 0, ErrNotMMDB
	}
	if offset >= limit {
		return nil, 0, ErrNotMMDB
	}
	typ := int(r.data[offset] >> 5)
	sizeBytes := int(r.data[offset] & 0x1f)
	pos := offset + 1
	if typ == 0 {
		if pos >= limit {
			return nil, 0, ErrNotMMDB
		}
		typ = int(r.data[pos]) + 7
		pos++
	}
	n := sizeBytes
	if sizeBytes >= 29 {
		extra := sizeBytes - 28
		if pos+extra > limit {
			return nil, 0, ErrNotMMDB
		}
		acc := 0
		for i := 0; i < extra; i++ {
			acc = acc*256 + int(r.data[pos+i])
		}
		pos += extra
		n = acc + baseSize(sizeBytes)
	}
	if typ == 1 {
		// pointer: 001SSVVV; SS — число байтов указателя
		ss := sizeBytes >> 3
		vv := sizeBytes & 7
		width := 1 << ss
		if pos+width > limit {
			return nil, 0, ErrNotMMDB
		}
		ptr := vv << (8 * width)
		for i := 0; i < width; i++ {
			ptr = ptr<<8 | int(r.data[pos+i])
		}
		pos += width
		target := r.dataStart + ptr
		// SS=1 и SS=2 смещены на 2048 и 526336 (spec, «Pointer Offsets»)
		if ss == 1 {
			target += 2048
		}
		if ss == 2 {
			target += 526336
		}
		if target >= r.dataEnd {
			return nil, 0, ErrNotMMDB
		}
		return r.decodeAt(target, r.dataEnd, depth+1, values+1)
	}
	// map и array: payload — число пар/элементов, тело кодируется сразу после
	// control, а не в пределах payload, поэтому bound-проверка здесь своя
	if typ == 7 {
		out := map[string]any{}
		cur := pos
		for i := 0; i < n; i++ {
			key, next, err := r.decodeAt(cur, limit, depth+1, values+1+i*2)
			if err != nil {
				return nil, 0, err
			}
			k, ok := key.(string)
			if !ok {
				return nil, 0, ErrNotMMDB
			}
			val, next, err := r.decodeAt(next, limit, depth+1, values+2+i*2)
			if err != nil {
				return nil, 0, err
			}
			out[k] = val
			cur = next
		}
		return out, cur, nil
	}
	if typ == 11 {
		out := []any{}
		cur := pos
		for i := 0; i < n; i++ {
			val, next, err := r.decodeAt(cur, limit, depth+1, values+1+i)
			if err != nil {
				return nil, 0, err
			}
			out = append(out, val)
			cur = next
		}
		return out, cur, nil
	}
	if pos+n > limit {
		return nil, 0, ErrNotMMDB
	}
	payload := r.data[pos : pos+n]
	pos += n
	switch typ {
	case 2:
		return string(payload), pos, nil
	case 3:
		return bitsToFloat64(payload), pos, nil
	case 4:
		return append([]byte(nil), payload...), pos, nil
	case 5:
		var v uint16
		for _, b := range payload {
			v = v*256 + uint16(b)
		}
		return v, pos, nil
	case 6:
		var v uint32
		for _, b := range payload {
			v = v*256 + uint32(b)
		}
		return v, pos, nil
	case 8:
		var v int32
		for _, b := range payload {
			v = v*256 + int32(b)
		}
		return v, pos, nil
	case 9:
		var v uint64
		for _, b := range payload {
			v = v*256 + uint64(b)
		}
		return v, pos, nil
	case 14:
		return n == 1, pos, nil
	case 15:
		if len(payload) == 4 {
			return float64(bitsToFloat32(payload)), pos, nil
		}
		return nil, 0, ErrNotMMDB
	}
	return nil, 0, ErrNotMMDB
}

func baseSize(v int) int {
	switch v {
	case 29:
		return 29
	case 30:
		return 285
	case 31:
		return 65821
	}
	return 0
}

func bitsToFloat64(b []byte) float64 {
	if len(b) != 8 {
		return 0
	}
	return float64(binary.BigEndian.Uint64(b))
}

func bitsToFloat32(b []byte) float32 {
	return float32(binary.BigEndian.Uint32(b))
}

// Cache — минимальный интерфейс хранилища кеша (store.Store его реализует).
type Cache interface {
	GeoCache(ip string, ttlSec int) (string, bool, error)
	SaveGeoCache(ip, country, region, city, isp string, at string) error
}

// Service — гео с кешем: читалка вызывается только когда кеш пуст (spec §12).
type Service struct {
	reader *Reader
	st     Cache
	ttl    time.Duration
}

// NewService: ttl — время жизни записи кеша (по контракту 24 ч).
func NewService(reader *Reader, st Cache, ttl time.Duration) *Service {
	return &Service{reader: reader, st: st, ttl: ttl}
}

// City возвращает город по IP; false, когда адреса нет ни в кеше, ни в базе.
func (s *Service) City(ip string) (string, bool) {
	if s.st != nil {
		if city, ok, err := s.st.GeoCache(ip, int(s.ttl.Seconds())); err == nil && ok && city != "" {
			return city, true
		}
	}
	if s.reader == nil {
		return "", false
	}
	city, ok := s.reader.City(ip)
	if !ok || city == "" {
		return "", false
	}
	if s.st != nil {
		_ = s.st.SaveGeoCache(ip, "", "", city, "", time.Now().UTC().Format(time.RFC3339))
	}
	return city, true
}

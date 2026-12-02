package geo

import (
	"bytes"
)

// Генератор минимальной базы по spec 2.0: 2 узла, две сети, два города.
// Fixture() — готовая база: адрес с первым битом 1 -> Москва, 00-префикс ->
// Санкт-Петербург. Нужна для тестов гео и E2E: реальный файл GeoLite2 требует
// лицензионного ключа MaxMind, которого у проекта пока нет.
// Кодирование значения: control = тип<<5 | размер, payload; расширенный тип —
// control = 000SSSSS + второй байт (тип-7).

// encTyped — control по spec: тип<<5 | размер; размер >= 29 требует
// расширенного размера (000SSSSS + дополнительные байты)
func encTyped(typ int, body []byte) []byte {
	n := len(body)
	if n < 29 {
		return append([]byte{byte(typ<<5 | n)}, body...)
	}
	extra := 1
	size := n - 29
	code := 29
	for size >= 256 {
		extra++
		size >>= 8
		code++
	}
	out := []byte{byte(typ<<5 | code)}
	for i := extra; i > 0; i-- {
		out = append(out, byte(size>>(8*(i-1))))
	}
	return append(out, body...)
}

func encString(s string) []byte { return encTyped(2, []byte(s)) }

func encMap(pairs int, body ...[]byte) []byte {
	out := []byte{7<<5 | byte(pairs)}
	for _, p := range body {
		out = append(out, p...)
	}
	return out
}

func encArray(n int, body ...[]byte) []byte {
	out := []byte{0<<5 | byte(n), 11 - 7}
	for _, p := range body {
		out = append(out, p...)
	}
	return out
}

// encPointer — указатель SS=0 (11 бит): control 00100VVV + 1 байт.
func encPointer(offset int) []byte {
	return []byte{1<<5 | byte(offset>>8), byte(offset & 0xff)}
}

func encUint32(v uint32) []byte {
	return []byte{6<<5 | 4, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

func encUint16(v uint16) []byte { return []byte{5<<5 | 2, byte(v >> 8), byte(v)} }

func encUint64(v uint64) []byte {
	return []byte{0<<5 | 8, 9 - 7, byte(v >> 56), byte(v >> 48), byte(v >> 40), byte(v >> 32),
		byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

func meta(nodeCount uint32, recordSize, ipVersion uint16) []byte {
	return encMap(9,
		encString("node_count"), encUint32(nodeCount),
		encString("record_size"), encUint16(recordSize),
		encString("ip_version"), encUint16(ipVersion),
		encString("languages"), encArray(1, encString("ru")),
		encString("database_type"), encString("GeoLite2-City"),
		encString("binary_format_major_version"), encUint16(2),
		encString("binary_format_minor_version"), encUint16(0),
		encString("build_epoch"), encUint64(1700000000),
		encString("description"), encMap(1, encString("ru"), encString("тест")),
	)
}

// mmdbFixture: tree(2 узла) + 16 нулей + data + маркер + метаданные.
// data: [ложь], names(Москва), names(СПб), city1->names1, city2->names2.
func Fixture() []byte {
	names1 := encMap(1, encString("names"), encMap(1, encString("ru"), encString("Москва")))
	names2 := encMap(1, encString("names"), encMap(1, encString("ru"), encString("Санкт-Петербург")))
	// city1/city2 ссылаются на names1/names2: указатель — смещение от начала
	// data-секции (первые 2 байта — служебное значение)
	city1 := encMap(1, encString("city"), encPointer(2))
	city2 := encMap(1, encString("city"), encPointer(2+len(names1)))
	data := bytes.Join([][]byte{{0xE1, 0x00}, names1, names2, city1, city2}, nil)
	offMoscow := 2 + len(names1) + len(names2)
	offSpb := offMoscow + len(city1)

	nodeCount := 2
	// record_size 32: узел = 8 байт; node0: left=node1, right=Москва;
	// node1: left=СПб, right=nodeCount («не найдено»)
	rec := func(v int) []byte {
		return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
	}
	nodes := [][]byte{
		append([]byte{0, 0, 0, 1}, rec(nodeCount+offMoscow)...),
		append(rec(nodeCount+offSpb), 0, 0, 0, byte(nodeCount)),
	}
	tree := bytes.Join(nodes, nil)
	return bytes.Join([][]byte{tree, make([]byte, 16), data, []byte("\xab\xcd\xefMaxMind.com"),
		meta(2, 32, 4)}, nil)
}

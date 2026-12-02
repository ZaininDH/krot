package geo

import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZaininDH/krot/internal/store"
)

func TestReaderFindsCity(t *testing.T) {
	r, err := Open(Fixture())
	if err != nil {
		t.Fatal(err)
	}
	// первый бит 1 -> Москва
	city, ok := r.City("203.0.113.9")
	if !ok || city != "Москва" {
		t.Fatalf("city %q ok=%v", city, ok)
	}
	city, ok = r.City("198.51.100.7")
	if !ok || city != "Москва" {
		t.Fatalf("first-bit-1 addresses share the record: %q", city)
	}
	// биты 0,0 -> Санкт-Петербург
	city, ok = r.City("3.3.3.3")
	if !ok || city != "Санкт-Петербург" {
		t.Fatalf("city %q ok=%v", city, ok)
	}
	// биты 0,1 -> узел ведёт в «не найдено»
	if _, ok := r.City("64.0.0.0"); ok {
		t.Fatal("address outside the database returned a city")
	}
	if _, ok := r.City("not-an-ip"); ok {
		t.Fatal("garbage accepted")
	}
}

func TestOpenRejectsJunk(t *testing.T) {
	if _, err := Open([]byte("not a database")); err != ErrNotMMDB {
		t.Fatalf("junk: %v", err)
	}
	// маркер есть, метаданные неполные
	bad := append(append([]byte{0, 0, 0, 0}, []byte("\xab\xcd\xefMaxMind.com")...),
		encString("node_count")...)
	bad = append(bad, encUint32(1)...)
	if _, err := Open(bad); err == nil {
		t.Fatal("metadata missing required keys accepted")
	}
	// база только для IPv6: репорт приходит с IPv4, такая база не принимается
	file := bytes.Join([][]byte{Fixture()[:44], []byte("\xab\xcd\xefMaxMind.com"), meta(2, 32, 6)}, nil)
	if _, err := Open(file); err == nil {
		t.Fatal("IPv6-only database accepted")
	}
	// record_size не кратный 4
	file = bytes.Join([][]byte{Fixture()[:44], []byte("\xab\xcd\xefMaxMind.com"), meta(2, 26, 4)}, nil)
	if _, err := Open(file); err == nil {
		t.Fatal("record_size 26 accepted")
	}
}

func TestCacheAvoidsReader(t *testing.T) {
	st := &fakeCache{city: map[string]string{"203.0.113.9": "Москва"}}
	svc := NewService(nil, st, time.Hour)
	city, ok := svc.City("203.0.113.9")
	if !ok || city != "Москва" {
		t.Fatalf("cached city %q", city)
	}
	if _, ok := svc.City("8.8.8.8"); ok {
		t.Fatal("uncached ip with no reader reported a city")
	}
	r, _ := Open(Fixture())
	svc2 := NewService(r, st, time.Hour)
	city, ok = svc2.City("3.3.3.3")
	if !ok || city != "Санкт-Петербург" {
		t.Fatalf("reader city %q", city)
	}
	if st.city["3.3.3.3"] != "Санкт-Петербург" {
		t.Fatal("result not cached")
	}
}

// store.Store удовлетворяет geo.Cache: гео подключается к базе без прослойки
func TestStoreIsCache(t *testing.T) {
	st, err := store.Open("sqlite", filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	var c Cache = st
	r, _ := Open(Fixture())
	svc := NewService(r, c, 24*time.Hour)
	city, ok := svc.City("3.3.3.3")
	if !ok || city != "Санкт-Петербург" {
		t.Fatalf("city %q", city)
	}
	cached, ok, err := st.GeoCache("3.3.3.3", 86400)
	if err != nil || !ok || cached != "Санкт-Петербург" {
		t.Fatalf("cache write through store: %q ok=%v err=%v", cached, ok, err)
	}
}

type fakeCache struct{ city map[string]string }

func (c *fakeCache) GeoCache(ip string, ttlSec int) (string, bool, error) {
	v, ok := c.city[ip]
	return v, ok, nil
}

func (c *fakeCache) SaveGeoCache(ip, country, region, city, isp string, at string) error {
	if c.city == nil {
		c.city = map[string]string{}
	}
	c.city[ip] = city
	return nil
}

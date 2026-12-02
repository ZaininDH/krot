package main

// genmmdb — минимальная база GeoLite2 для E2E и ручных проверок гео.
// Настоящий GeoLite2 требует лицензионного ключа MaxMind, которого у проекта
// нет; файл пишется генератором, формат — spec MaxMind DB 2.0.
// Запуск: go run ./scripts/genmmdb > GeoLite2-City.mmdb

import (
	"os"

	"github.com/ZaininDH/krot/internal/geo"
)

func main() {
	if _, err := os.Stdout.Write(geo.Fixture()); err != nil {
		os.Exit(1)
	}
}

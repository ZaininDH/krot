//go:build !windows

package main

import "fmt"

// Инсталлятор собирается и работает только на Windows (GOOS=windows,
// windowsgui). Файл-заглушка нужен, чтобы пакет собирался на Linux: логика
// живёт в internal/setup и тестируется там.
func main() {
	fmt.Println("krot-setup: инсталлятор агента работает на Windows; соберите GOOS=windows CGO_ENABLED=0 go build ./cmd/krot-setup")
}

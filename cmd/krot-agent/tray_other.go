//go:build !windows

package main

// Лоток есть только на Windows: значок в области уведомлений — часть
// пользовательского сеанса Windows.

import (
	"fmt"
	"os"
)

func trayMain(dir string) int {
	fmt.Fprintln(os.Stderr, "лоток есть только на Windows")
	return 1
}

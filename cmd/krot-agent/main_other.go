//go:build !windows

package main

// Агент собирается только для Windows: сбор железа существует на Windows.
// Файл нужен, чтобы пакет собирался и проверялся на Linux.

import (
	"fmt"
	"os"

	"github.com/ZaininDH/krot/internal/agent"
)

func platformRun(d *agent.Deps) int {
	fmt.Fprintln(os.Stderr, "агент работает на Windows")
	return 1
}

// attachConsole: на Unix консоль есть всегда, хук пустой
func attachConsole() {}

// platformUnbindExe: на Unix бинарник не занят процессом, и хук пустой
func platformUnbindExe(path string) {}

func platformInstall(dir string) int {
	fmt.Fprintln(os.Stderr, "агент работает на Windows")
	return 1
}

func platformUninstall(dir string) int {
	fmt.Fprintln(os.Stderr, "агент работает на Windows")
	return 1
}

func platformLaunchTrayIn(dir string, sess uint32) int { return platformLaunchTray(dir) }

func platformLaunchTray(dir string) int {
	fmt.Fprintln(os.Stderr, "агент работает на Windows")
	return 1
}

// platformPreview: окно лотка рисует только Windows; на Linux хук пустой
func platformPreview(dir, out string) int {
	fmt.Fprintln(os.Stderr, "окно лотка есть только на Windows")
	return 1
}

func platformLaunchPreview(dir, out string) int {
	fmt.Fprintln(os.Stderr, "окно лотка есть только на Windows")
	return 1
}

// platformWinTest: диагностика окна лотка есть только на Windows
func platformWinTest(dir string) {}

// platformTrayProbe: лоток есть только на Windows
func platformTrayProbe(dir string) {}

// platformTrayKill: лоток есть только на Windows
func platformTrayKill(dir string) {}

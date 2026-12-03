//go:build !windows

package agent

// Агент собирается только для Windows: сбор железа существует на Windows.
// Файл нужен, чтобы пакет собирался и тестировался на Linux (тесты читают
// фиксированные дампы).

import (
	"errors"

	"github.com/ZaininDH/krot/internal/model"
)

func CollectRaw() ([]byte, error) {
	return nil, errors.New("агент работает на Windows; CollectRaw недоступен")
}

func CollectFingerprint() (model.Fingerprint, error) {
	return model.Fingerprint{}, errors.New("агент работает на Windows")
}

func hostName() string { return "" }

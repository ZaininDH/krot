package model

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// FieldTypes — набор типов поля. Новый тип добавляется в список и в
// ValidateFieldValue; панель показывает только эти имена.
var FieldTypes = []string{"text", "number", "select", "bool", "date", "person", "location"}

// ErrFieldValidation — значение не проходит тип поля (spec §9).
var ErrFieldValidation = errors.New("field_validation")

// ValidateFieldValue: пустая строка принимается всегда (пустое поле ≠ 0).
// Ссылочные типы (person, location) принимают пустое и требуют положительный
// id; существование строки проверяет store, не здесь.
func ValidateFieldValue(ftype, value string, options []string) error {
	if value == "" {
		return nil
	}
	switch ftype {
	case "text":
		if len([]rune(value)) > 500 {
			return fmt.Errorf("%w: text длиннее 500 знаков", ErrFieldValidation)
		}
		return nil
	case "number":
		f, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return fmt.Errorf("%w: number %q", ErrFieldValidation, value)
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("%w: number %q", ErrFieldValidation, value)
		}
		return nil
	case "bool":
		if value == "true" || value == "false" {
			return nil
		}
		return fmt.Errorf("%w: bool принимает true/false", ErrFieldValidation)
	case "date":
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return fmt.Errorf("%w: date ждёт ГГГГ-ММ-ДД, пришло %q", ErrFieldValidation, value)
		}
		return nil
	case "select":
		for _, o := range options {
			if o == value {
				return nil
			}
		}
		return fmt.Errorf("%w: значение не входит в список (%s)", ErrFieldValidation, strings.Join(options, ", "))
	case "person", "location":
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n <= 0 {
			return fmt.Errorf("%w: %s ждёт id справочника, пришло %q", ErrFieldValidation, ftype, value)
		}
		return nil
	default:
		return fmt.Errorf("%w: неизвестный тип поля %q", ErrFieldValidation, ftype)
	}
}

// NormalizeNumber приводит число к канону для сравнения и diff: 42 и 42.0
// дают одно значение.
func NormalizeNumber(s string) string {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// IsReferenceType — поле ссылается на справочник: значение проверяется
// существованием строки (store), а не только форматом.
func IsReferenceType(ftype string) bool { return ftype == "person" || ftype == "location" }

//go:build !windows

package agent

// На других платформах файл перезаписывается переименованием напрямую.

import "os"

func writeExe(path string, raw []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, raw, 0755); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

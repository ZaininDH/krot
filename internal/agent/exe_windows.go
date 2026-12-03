//go:build windows

package agent

// Замена бинарника работающей службы: Windows не позволяет перезаписать
// занятый файл, но разрешает его переименовать. Схема: новый файл пишется
// рядом, старый уходит в .old, новый занимает место. agent.json и очередь
// при этом не трогаются.

import "os"

func writeExe(path string, raw []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, raw, 0755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		// .old — прошлая версия. Rename не перетирает существующий файл,
		// поэтому прошлый оставляется заранее: иначе второй самообновление
		// встает («target exists») и машина навсегда зависает на .old
		if _, err := os.Stat(path + ".old"); err == nil {
			_ = os.Remove(path + ".old")
		}
		if err := os.Rename(path, path+".old"); err != nil {
			return err
		}
	}
	return os.Rename(tmp, path)
}

package agent

// Замена бинарника: Windows не даёт перезаписать занятый файл, но разрешает
// его переименовать. Схема одна для всех платформ: новый файл пишется рядом,
// старый уходит в .old, новый занимает место. Прошлая версия снимается
// заранее: os.Rename не перетирает существующий target, и второй
// самообновление встает на «target exists». agent.json и очередь не трогаются.

import "os"

func writeExe(path string, raw []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, raw, 0755); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		if _, err := os.Stat(path + ".old"); err == nil {
			if err := os.Remove(path + ".old"); err != nil {
				return err
			}
		}
		if err := os.Rename(path, path+".old"); err != nil {
			return err
		}
	}
	return os.Rename(tmp, path)
}

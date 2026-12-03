package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZaininDH/krot/internal/keys"
	"github.com/ZaininDH/krot/internal/store"
)

// export — выгрузка устройств, credential, истории (spec §11): переезд на
// новый сервер не требует переустановки агентов.
func exportCmd(args []string) {
	if len(args) < 1 {
		usage()
		os.Exit(2)
	}
	out := os.Stdout
	if args[0] != "-" {
		f, err := os.OpenFile(args[0], os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			fatal(err)
		}
		defer f.Close()
		out = f
	}
	if err := openStore().ExportJSON(out); err != nil {
		fatal(err)
	}
}

// import — загрузка выгрузки; порядок вставок соблюдает связи.
func importCmd(args []string) {
	if len(args) < 1 {
		usage()
		os.Exit(2)
	}
	f, err := os.Open(args[0])
	if err != nil {
		fatal(err)
	}
	defer f.Close()
	if err := openStore().ImportJSON(f); err != nil {
		fatal(err)
	}
	fmt.Fprintf(os.Stderr, "загружено: %s\n", args[0])
}

// migrate-db <из> <в>: SQLite -> PostgreSQL. Сервер и агенты при переезде
// не меняются: endpoint и credential остаются (spec §2).
func migrateCmd(args []string) {
	if len(args) < 2 {
		usage()
		os.Exit(2)
	}
	src, err := openStoreAt(args[0])
	if err != nil {
		fatal(err)
	}
	dst, err := openStoreAt(args[1])
	if err != nil {
		fatal(err)
	}
	f, err := os.CreateTemp("", "krot-migrate-*.json")
	if err != nil {
		fatal(err)
	}
	defer os.Remove(f.Name())
	if err := src.ExportJSON(f); err != nil {
		f.Close()
		fatal(err)
	}
	f.Close()
	opened, err := os.Open(f.Name())
	if err != nil {
		fatal(err)
	}
	defer opened.Close()
	if err := dst.ImportJSON(opened); err != nil {
		fatal(err)
	}
	fmt.Fprintf(os.Stderr, "перенесено из %s в %s\n", args[0], args[1])
}

// dialectOf: диалект по префиксу dsn. Путь без префикса — SQLite.
func dialectOf(dsn string) string {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		return "postgres"
	}
	return "sqlite"
}

func openStoreAt(dsn string) (store.Store, error) {
	return store.Open(dialectOf(dsn), dsn)
}

// keyringPath — корень доверия в data; root.json публикуется в репозиторий.
func keyringPath() string { return filepath.Join(dataDir(), "keyring.json") }

// loadKeyring — чтение keyring.json; при первом запуске кольцо создаётся из
// root.pub: без root-ключа доверие не определено.
func loadKeyring() *keys.Keyring {
	path := keyringPath()
	b, err := os.ReadFile(path)
	if err == nil {
		k, err := keys.Load(b)
		if err != nil {
			fatal(err)
		}
		return k
	}
	// публичного root.json достаточно: ключи ролей и подписи root в нём
	if b, err := os.ReadFile(filepath.Join(dataDir(), "root.json")); err == nil {
		k, err := keys.Load(b)
		if err == nil {
			return k
		}
	}
	pub, err := os.ReadFile(filepath.Join(dataDir(), "root.pub"))
	if err != nil {
		fatal(fmt.Errorf("нужен root-ключ: krot keygen root"))
	}
	k := keys.NewKeyring()
	pubk, err := keys.DecodePublic(strings.TrimSpace(string(pub)))
	if err != nil {
		fatal(err)
	}
	k.Keys[keys.RoleRoot] = pubk
	return k
}

func saveKeyring(k *keys.Keyring) {
	body := k.Marshal()
	if err := os.WriteFile(keyringPath(), body, 0600); err != nil {
		fatal(err)
	}
	// root.json — то же кольцо, публичное: агент читает из репозитория
	if err := os.WriteFile(filepath.Join(dataDir(), "root.json"), body, 0644); err != nil {
		fatal(err)
	}
}

// authorizeCmd — root подписывает ключ роли; версия авторизации растёт
// монотонно (spec §8): повтор той же версии не принимается.
func authorizeCmd(args []string) {
	if len(args) < 1 {
		usage()
		os.Exit(2)
	}
	role := args[0]
	if role == keys.RoleRoot {
		fatal(fmt.Errorf("root авторизует другие роли, самого себя он задаёт ключом"))
	}
	priv, err := keys.LoadPrivate(filepath.Join(dataDir(), "root.key"))
	if err != nil {
		fatal(err)
	}
	pub, err := keys.DecodePublic(strings.TrimSpace(readData(role + ".pub")))
	if err != nil {
		fatal(err)
	}
	k := loadKeyring()
	version := k.AuthVer[role] + 1
	if err := k.Authorize(role, pub, version, keys.Sign(priv, keys.CanonicalAuth(role, pub, version)), priv); err != nil {
		fatal(err)
	}
	saveKeyring(k)
	fmt.Fprintf(os.Stderr, "роль %s авторизована, версия %d\n", role, version)
}

func readData(name string) string {
	b, err := os.ReadFile(filepath.Join(dataDir(), name))
	if err != nil {
		fatal(err)
	}
	return string(b)
}

// checkCmd — проверка цепочки по кольцу: подпись тела ключом роли, роль
// авторизована root. Единственный источник чтения — keyring (spec §18).
func checkCmd(args []string) {
	if len(args) < 3 {
		usage()
		os.Exit(2)
	}
	role, file, sig := args[0], args[1], strings.TrimSpace(args[2])
	// подпись задаётся строкой, файлом (@файл) или stdin (@-)
	if strings.HasPrefix(sig, "@") {
		path := strings.TrimPrefix(sig, "@")
		var b []byte
		var err error
		if path == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(path)
		}
		if err != nil {
			fatal(err)
		}
		sig = strings.TrimSpace(string(b))
	}
	body, err := os.ReadFile(file)
	if err != nil {
		fatal(err)
	}
	if !loadKeyring().VerifyChain(role, body, sig) {
		fmt.Println("цепка не проходит")
		os.Exit(1)
	}
	fmt.Println("цепка проходит")
}

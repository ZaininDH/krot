package main

import (
	"fmt"
	"os"
	"strings"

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

func openStoreAt(dsn string) (store.Store, error) {
	dialect := "sqlite"
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		dialect = "postgres"
	}
	return store.Open(dialect, dsn)
}

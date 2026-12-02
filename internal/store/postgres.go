package store

import (
	"database/sql"
	"fmt"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// openPostgres — вторая реализация того же кода: все методы Store написаны
// один раз поверх *sql.DB (sqlStore), диалект решает rebind и текст схемы.
// Подключение существует с v1, база поднимается по требованию (spec §2).
func openPostgres(dsn string) (Store, error) {
	if dsn == "" {
		return nil, fmt.Errorf("postgres dsn is empty")
	}
	d, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	if err := migrate(d, "postgres"); err != nil {
		d.Close()
		return nil, err
	}
	return &sqlStore{db: d, dialect: "postgres"}, nil
}

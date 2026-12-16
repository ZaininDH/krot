package store

import (
	"database/sql"
)

// ReleaseRow — один опубликованный релиз: канонические байты канала и его
// подпись. История нужна панели, последний на канал — раздаче (план
// релизов 2026-12-16).
type ReleaseRow struct {
	Channel     string
	Version     string
	Body        []byte
	Sig         []byte
	PublishedBy string
	PublishedAt string
}

const releaseCols = "channel, version, body, sig, published_by, published_at"

// scanRelease разбирает строку релиза; отсутствие строки — ErrNotFound.
func scanRelease(scan func(dest ...any) error) (ReleaseRow, error) {
	var row ReleaseRow
	var body, sig string
	err := scan(&row.Channel, &row.Version, &body, &sig, &row.PublishedBy, &row.PublishedAt)
	if err == sql.ErrNoRows {
		return row, ErrNotFound
	}
	if err != nil {
		return row, err
	}
	row.Body, row.Sig = []byte(body), []byte(sig)
	return row, nil
}

// SaveRelease добавляет релиз в канал. Монотонность версий проверяет слой
// API (keys.CompareVersions); хранилище защищает от дубликата
// (канал, версия) через UNIQUE.
func (s *sqlStore) SaveRelease(channel, version string, body, sig []byte, publishedBy string) error {
	_, err := s.exec("INSERT INTO releases ("+releaseCols+") VALUES (?,?,?,?,?,?)",
		channel, version, string(body), string(sig), publishedBy, nowUTC())
	return err
}

// LatestRelease — последний опубликованный релиз канала.
func (s *sqlStore) LatestRelease(channel string) (ReleaseRow, error) {
	return scanRelease(s.queryRow("SELECT "+releaseCols+" FROM releases WHERE channel = ? ORDER BY id DESC LIMIT 1", channel).Scan)
}

// ReleaseBy — релиз конкретной версии в канале (проверка при скачивании).
func (s *sqlStore) ReleaseBy(channel, version string) (ReleaseRow, error) {
	return scanRelease(s.queryRow("SELECT "+releaseCols+" FROM releases WHERE channel = ? AND version = ?", channel, version).Scan)
}

// ListReleases — история публикаций, свежие первыми.
func (s *sqlStore) ListReleases() ([]ReleaseRow, error) {
	rows, err := s.query("SELECT " + releaseCols + " FROM releases ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReleaseRow
	for rows.Next() {
		row, err := scanRelease(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

package store

import (
	"errors"
	"path/filepath"
	"testing"
)

// Релизы: история каналов для панели и последний канал для раздачи
// (план релизов 2026-12-16).
func TestReleaseSaveLatestList(t *testing.T) {
	st, err := Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	body1 := []byte(`{"channel":"stable","version":"1.0.0"}`)
	body2 := []byte(`{"channel":"stable","version":"1.1.0"}`)
	if err := st.SaveRelease("stable", "1.0.0", body1, []byte("sig1"), "boss"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRelease("stable", "1.1.0", body2, []byte("sig2"), "boss"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRelease("beta", "2.0.0", []byte(`{"channel":"beta","version":"2.0.0"}`), []byte("sig3"), "boss"); err != nil {
		t.Fatal(err)
	}
	row, err := st.LatestRelease("stable")
	if err != nil {
		t.Fatal(err)
	}
	if row.Version != "1.1.0" || string(row.Body) != string(body2) || string(row.Sig) != "sig2" ||
		row.PublishedBy != "boss" || row.PublishedAt == "" {
		t.Fatalf("latest: %+v", row)
	}
	by, err := st.ReleaseBy("stable", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if string(by.Body) != string(body1) {
		t.Fatalf("by channel+version: %+v", by)
	}
	if _, err := st.ReleaseBy("beta", "1.0.0"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("чужая канал+версия принята: %v", err)
	}
	if _, err := st.LatestRelease("gamma"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("неизвестный канал: %v", err)
	}
	list, err := st.ListReleases()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("список: %d", len(list))
	}
	// свежие публикации первыми
	if list[0].Version != "2.0.0" || list[1].Version != "1.1.0" || list[2].Version != "1.0.0" {
		t.Fatalf("порядок списка: %s %s %s", list[0].Version, list[1].Version, list[2].Version)
	}
}

// Дубликат (канал, версия) не принимается; тот же номер в другом канале — можно.
func TestReleaseDuplicate(t *testing.T) {
	st, err := Open("sqlite", filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"channel":"stable","version":"1.0.0"}`)
	if err := st.SaveRelease("stable", "1.0.0", body, []byte("sig"), "boss"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRelease("stable", "1.0.0", body, []byte("sig2"), "boss"); err == nil {
		t.Fatal("дубликат (канал, версия) принят")
	}
	if err := st.SaveRelease("beta", "1.0.0", body, []byte("sig"), "boss"); err != nil {
		t.Fatalf("beta с той же версией: %v", err)
	}
}

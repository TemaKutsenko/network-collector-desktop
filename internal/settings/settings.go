package settings

import (
	"database/sql"
	"strconv"
)

const (
	keyLogsRoot    = "logs_root"
	keyBackupsRoot = "backups_root"
	keyAutoLogs    = "auto_create_logs"
	keyAutoBackups = "auto_create_backups"
)

// Storage — настройки хранилищ.
type Storage struct {
	LogsRoot    string
	BackupsRoot string
	AutoLogs    bool
	AutoBackups bool
}

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// SeedStorage записывает значения по умолчанию, если настроек ещё нет.
func (s *Store) SeedStorage(def Storage) error {
	defaults := [][2]string{
		{keyLogsRoot, def.LogsRoot},
		{keyBackupsRoot, def.BackupsRoot},
		{keyAutoLogs, strconv.FormatBool(def.AutoLogs)},
		{keyAutoBackups, strconv.FormatBool(def.AutoBackups)},
	}
	for _, kv := range defaults {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) get(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v, err
}

func (s *Store) LoadStorage() (Storage, error) {
	var st Storage
	var err error
	if st.LogsRoot, err = s.get(keyLogsRoot); err != nil {
		return st, err
	}
	if st.BackupsRoot, err = s.get(keyBackupsRoot); err != nil {
		return st, err
	}
	a, err := s.get(keyAutoLogs)
	if err != nil {
		return st, err
	}
	b, err := s.get(keyAutoBackups)
	if err != nil {
		return st, err
	}
	st.AutoLogs, _ = strconv.ParseBool(a)
	st.AutoBackups, _ = strconv.ParseBool(b)
	return st, nil
}

func (s *Store) SaveStorage(st Storage) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	pairs := [][2]string{
		{keyLogsRoot, st.LogsRoot},
		{keyBackupsRoot, st.BackupsRoot},
		{keyAutoLogs, strconv.FormatBool(st.AutoLogs)},
		{keyAutoBackups, strconv.FormatBool(st.AutoBackups)},
	}
	for _, kv := range pairs {
		if _, err := tx.Exec(
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, kv[0], kv[1]); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

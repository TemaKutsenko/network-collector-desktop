package linker

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"

	"network-collector/internal/devices"
	"network-collector/internal/events"
	"network-collector/internal/storage"
)

// Linker привязывает ранее принятые данные «неизвестного» IP к зарегистрированному устройству:
// обновляет device_id в БД и переносит файлы из unknown/<IP> в каталог устройства.
type Linker struct {
	db      *sql.DB
	storage *storage.Manager
	events  *events.Recorder
}

func New(db *sql.DB, sm *storage.Manager, ev *events.Recorder) *Linker {
	return &Linker{db: db, storage: sm, events: ev}
}

type Result struct {
	Syslog  int64
	Backups int64
}

type backupRow struct {
	id  int64
	rel string
}

func (l *Linker) LinkUnknown(d *devices.Device) (Result, error) {
	var res Result

	rows, err := l.db.Query(`SELECT id, relative_path FROM backups WHERE device_id IS NULL AND source_ip = ?`, d.IPAddress)
	if err != nil {
		return res, err
	}
	var items []backupRow
	for rows.Next() {
		var it backupRow
		if err := rows.Scan(&it.id, &it.rel); err != nil {
			rows.Close()
			return res, err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}

	for _, it := range items {
		newRel := it.rel
		if it.rel != "" {
			moved, err := l.moveBackup(d, it.rel)
			if err != nil {
				l.events.Warn("linker", "не удалось перенести %s: %v", it.rel, err)
			} else {
				newRel = moved
			}
		}
		if _, err := l.db.Exec(`UPDATE backups SET device_id = ?, relative_path = ? WHERE id = ?`,
			d.ID, newRel, it.id); err != nil {
			return res, err
		}
		res.Backups++
	}

	r, err := l.db.Exec(`UPDATE syslog_messages SET device_id = ? WHERE device_id IS NULL AND source_ip = ?`,
		d.ID, d.IPAddress)
	if err != nil {
		return res, err
	}
	res.Syslog, _ = r.RowsAffected()
	l.moveLogs(d)

	if res.Syslog > 0 || res.Backups > 0 {
		l.events.Info("linker", "устройство %s (%s): привязано сообщений %d, файлов %d",
			d.Name, d.IPAddress, res.Syslog, res.Backups)
	}
	return res, nil
}

func (l *Linker) moveBackup(d *devices.Device, rel string) (string, error) {
	root := l.storage.BackupsRoot()
	src, err := storage.Resolve(root, rel)
	if err != nil {
		return rel, err
	}
	if _, err := os.Stat(src); err != nil {
		return rel, nil // файла уже нет — просто привязываем запись
	}
	dstDir := l.storage.BackupDirFor(d)
	if err := l.storage.EnsureBackupDir(dstDir); err != nil {
		return rel, err
	}
	dst := storage.UniqueFilePath(dstDir, filepath.Base(src))
	if err := os.Rename(src, dst); err != nil {
		return rel, err
	}
	_ = os.Remove(filepath.Dir(src)) // удалится, только если каталог пуст
	newRel, err := filepath.Rel(root, dst)
	if err != nil {
		return rel, err
	}
	return filepath.ToSlash(newRel), nil
}

func (l *Linker) moveLogs(d *devices.Device) {
	srcDir := l.storage.UnknownLogDir(d.IPAddress)
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	dstDir := l.storage.LogDirFor(d)
	if err := l.storage.EnsureLogDir(dstDir); err != nil {
		l.events.Warn("linker", "каталог логов устройства: %v", err)
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".log") {
			continue
		}
		src := filepath.Join(srcDir, e.Name())
		dst := filepath.Join(dstDir, e.Name())
		if _, err := os.Stat(dst); err == nil {
			if err := appendFile(dst, src); err != nil {
				l.events.Warn("linker", "слияние лога %s: %v", e.Name(), err)
				continue
			}
			os.Remove(src)
		} else if err := os.Rename(src, dst); err != nil {
			l.events.Warn("linker", "перенос лога %s: %v", e.Name(), err)
		}
	}
	_ = os.Remove(srcDir)
}

func appendFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

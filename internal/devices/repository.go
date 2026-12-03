package devices

import (
	"database/sql"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const selectCols = `d.id, d.name, d.ip_address,
	COALESCE(d.manufacturer, ''), COALESCE(d.model, ''), COALESCE(d.description, ''),
	COALESCE(d.city, ''), COALESCE(d.organization, ''), COALESCE(d.building, ''),
	COALESCE(d.floor, ''), COALESCE(d.room, ''),
	d.syslog_enabled, d.backup_enabled, COALESCE(d.backup_protocol, ''),
	d.created_at, d.updated_at,
	COALESCE((SELECT MAX(received_at) FROM syslog_messages WHERE device_id = d.id), ''),
	COALESCE((SELECT MAX(received_at) FROM backups WHERE device_id = d.id), '')`

type scanner interface {
	Scan(dest ...any) error
}

func scan(s scanner) (Device, error) {
	var d Device
	err := s.Scan(&d.ID, &d.Name, &d.IPAddress, &d.Manufacturer, &d.Model, &d.Description,
		&d.City, &d.Organization, &d.Building, &d.Floor, &d.Room,
		&d.SyslogEnabled, &d.BackupEnabled, &d.BackupProtocol,
		&d.CreatedAt, &d.UpdatedAt, &d.LastSyslogAt, &d.LastBackupAt)
	return d, err
}

func (r *Repository) Create(d *Device) error {
	res, err := r.db.Exec(`INSERT INTO devices
		(name, ip_address, manufacturer, model, description, city, organization, building, floor, room,
		 syslog_enabled, backup_enabled, backup_protocol)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.Name, d.IPAddress, d.Manufacturer, d.Model, d.Description,
		d.City, d.Organization, d.Building, d.Floor, d.Room,
		d.SyslogEnabled, d.BackupEnabled, d.BackupProtocol)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	d.ID = id
	return nil
}

func (r *Repository) Update(d *Device) error {
	res, err := r.db.Exec(`UPDATE devices SET
		name = ?, ip_address = ?, manufacturer = ?, model = ?, description = ?,
		city = ?, organization = ?, building = ?, floor = ?, room = ?,
		syslog_enabled = ?, backup_enabled = ?, backup_protocol = ?,
		updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		d.Name, d.IPAddress, d.Manufacturer, d.Model, d.Description,
		d.City, d.Organization, d.Building, d.Floor, d.Room,
		d.SyslogEnabled, d.BackupEnabled, d.BackupProtocol, d.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete удаляет устройство. Его сообщения и бэкапы не теряются:
// они становятся «неизвестными» (device_id = NULL).
func (r *Repository) Delete(id int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE syslog_messages SET device_id = NULL WHERE device_id = ?`, id); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`UPDATE backups SET device_id = NULL WHERE device_id = ?`, id); err != nil {
		tx.Rollback()
		return err
	}
	res, err := tx.Exec(`DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		tx.Rollback()
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		tx.Rollback()
		return ErrNotFound
	}
	return tx.Commit()
}

func (r *Repository) Get(id int64) (*Device, error) {
	d, err := scan(r.db.QueryRow(`SELECT `+selectCols+` FROM devices d WHERE d.id = ?`, id))
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// FindByIP возвращает sql.ErrNoRows, если устройства с таким IP нет.
func (r *Repository) FindByIP(ip string) (*Device, error) {
	d, err := scan(r.db.QueryRow(`SELECT `+selectCols+` FROM devices d WHERE d.ip_address = ?`, ip))
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *Repository) List() ([]Device, error) {
	rows, err := r.db.Query(`SELECT ` + selectCols + ` FROM devices d ORDER BY d.name COLLATE NOCASE, d.ip_address`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *Repository) Stats() (total, syslogOn, backupOn int, err error) {
	err = r.db.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(syslog_enabled), 0), COALESCE(SUM(backup_enabled), 0) FROM devices`).
		Scan(&total, &syslogOn, &backupOn)
	return
}

func (r *Repository) AddEvent(deviceID int64, eventType, description string) error {
	_, err := r.db.Exec(`INSERT INTO device_events (device_id, event_type, description) VALUES (?, ?, ?)`,
		deviceID, eventType, description)
	return err
}

package backup

import (
	"database/sql"
	"strings"

	"network-collector/internal/dbutil"
)

type Backup struct {
	ID               int64  `json:"id"`
	DeviceID         *int64 `json:"device_id"`
	DeviceName       string `json:"device_name"`
	SourceIP         string `json:"source_ip"`
	ReceivedAt       string `json:"received_at"`
	Protocol         string `json:"protocol"`
	OriginalFilename string `json:"original_filename"`
	RelativePath     string `json:"relative_path"`
	FileSize         int64  `json:"file_size"`
	Checksum         string `json:"checksum"`
	Status           string `json:"status"`
	ErrorMessage     string `json:"error_message"`
}

type Filter struct {
	From, To, IP, Protocol, Status, Query string
	DeviceID                              int64
	Unknown                               bool
	Limit, Offset                         int
}

func (f Filter) where() (string, []any) {
	var conds []string
	var args []any
	if f.From != "" {
		conds = append(conds, "b.received_at >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		conds = append(conds, "b.received_at <= ?")
		args = append(args, f.To)
	}
	if f.Unknown {
		conds = append(conds, "b.device_id IS NULL")
	} else if f.DeviceID > 0 {
		conds = append(conds, "b.device_id = ?")
		args = append(args, f.DeviceID)
	}
	if f.IP != "" {
		conds = append(conds, `b.source_ip LIKE ? ESCAPE '\'`)
		args = append(args, dbutil.LikeEscape(f.IP)+"%")
	}
	if f.Protocol != "" {
		conds = append(conds, "b.protocol = ?")
		args = append(args, f.Protocol)
	}
	if f.Status != "" {
		conds = append(conds, "b.status = ?")
		args = append(args, f.Status)
	}
	if f.Query != "" {
		conds = append(conds, `b.original_filename LIKE ? ESCAPE '\'`)
		args = append(args, "%"+dbutil.LikeEscape(f.Query)+"%")
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(b *Backup) error {
	res, err := r.db.Exec(`INSERT INTO backups
		(device_id, source_ip, protocol, original_filename, relative_path, file_size, checksum, status, error_message)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.DeviceID, b.SourceIP, b.Protocol, b.OriginalFilename, b.RelativePath,
		b.FileSize, b.Checksum, b.Status, b.ErrorMessage)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	b.ID = id
	return nil
}

const selectCols = `b.id, b.device_id, COALESCE(d.name, ''), b.source_ip, b.received_at, b.protocol,
	b.original_filename, b.relative_path, b.file_size, COALESCE(b.checksum, ''), b.status,
	COALESCE(b.error_message, '')`

type scanner interface {
	Scan(dest ...any) error
}

func scan(s scanner) (Backup, error) {
	var b Backup
	var devID sql.NullInt64
	err := s.Scan(&b.ID, &devID, &b.DeviceName, &b.SourceIP, &b.ReceivedAt, &b.Protocol,
		&b.OriginalFilename, &b.RelativePath, &b.FileSize, &b.Checksum, &b.Status, &b.ErrorMessage)
	if devID.Valid {
		v := devID.Int64
		b.DeviceID = &v
	}
	return b, err
}

func (r *Repository) Get(id int64) (*Backup, error) {
	b, err := scan(r.db.QueryRow(`SELECT `+selectCols+
		` FROM backups b LEFT JOIN devices d ON d.id = b.device_id WHERE b.id = ?`, id))
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (r *Repository) List(f Filter) ([]Backup, bool, error) {
	where, args := f.where()
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT ` + selectCols + ` FROM backups b LEFT JOIN devices d ON d.id = b.device_id` +
		where + ` ORDER BY b.id DESC LIMIT ? OFFSET ?`
	args = append(args, limit+1, f.Offset)

	rows, err := r.db.Query(q, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	out := []Backup{}
	for rows.Next() {
		b, err := scan(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, nil
}

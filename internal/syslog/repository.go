package syslog

import (
	"database/sql"
	"strings"

	"network-collector/internal/dbutil"
)

type Message struct {
	ID         int64  `json:"id"`
	DeviceID   *int64 `json:"device_id"`
	DeviceName string `json:"device_name"`
	SourceIP   string `json:"source_ip"`
	ReceivedAt string `json:"received_at"`
	Facility   *int   `json:"facility"`
	Severity   string `json:"severity"`
	Message    string `json:"message"`
	RawMessage string `json:"raw_message"`
}

type Filter struct {
	From, To, IP, Severity, Query string
	DeviceID                      int64
	Unknown                       bool
	Limit, Offset                 int
}

func (f Filter) where() (string, []any) {
	var conds []string
	var args []any
	if f.From != "" {
		conds = append(conds, "m.received_at >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		conds = append(conds, "m.received_at <= ?")
		args = append(args, f.To)
	}
	if f.Unknown {
		conds = append(conds, "m.device_id IS NULL")
	} else if f.DeviceID > 0 {
		conds = append(conds, "m.device_id = ?")
		args = append(args, f.DeviceID)
	}
	if f.IP != "" {
		conds = append(conds, `m.source_ip LIKE ? ESCAPE '\'`)
		args = append(args, dbutil.LikeEscape(f.IP)+"%")
	}
	if f.Severity != "" {
		var ph []string
		for _, v := range strings.Split(f.Severity, ",") {
			if v = strings.TrimSpace(v); v != "" {
				ph = append(ph, "?")
				args = append(args, v)
			}
		}
		if len(ph) > 0 {
			conds = append(conds, "m.severity IN ("+strings.Join(ph, ",")+")")
		}
	}
	if f.Query != "" {
		conds = append(conds, `m.message LIKE ? ESCAPE '\'`)
		args = append(args, "%"+dbutil.LikeEscape(f.Query)+"%")
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

type MessageRepository struct {
	db *sql.DB
}

func NewMessageRepository(db *sql.DB) *MessageRepository {
	return &MessageRepository{db: db}
}

func (r *MessageRepository) Create(m *Message) error {
	res, err := r.db.Exec(`INSERT INTO syslog_messages (device_id, source_ip, facility, severity, message, raw_message)
		VALUES (?, ?, ?, ?, ?, ?)`,
		m.DeviceID, m.SourceIP, m.Facility, m.Severity, m.Message, m.RawMessage)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	m.ID = id
	return nil
}

// List возвращает страницу сообщений (новые первыми) и признак «есть ещё».
func (r *MessageRepository) List(f Filter) ([]Message, bool, error) {
	where, args := f.where()
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT m.id, m.device_id, COALESCE(d.name, ''), m.source_ip, m.received_at, m.facility,
		COALESCE(m.severity, ''), m.message, m.raw_message
		FROM syslog_messages m LEFT JOIN devices d ON d.id = m.device_id` +
		where + ` ORDER BY m.id DESC LIMIT ? OFFSET ?`
	args = append(args, limit+1, f.Offset)

	rows, err := r.db.Query(q, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	out := []Message{}
	for rows.Next() {
		var m Message
		var devID, fac sql.NullInt64
		if err := rows.Scan(&m.ID, &devID, &m.DeviceName, &m.SourceIP, &m.ReceivedAt, &fac,
			&m.Severity, &m.Message, &m.RawMessage); err != nil {
			return nil, false, err
		}
		if devID.Valid {
			v := devID.Int64
			m.DeviceID = &v
		}
		if fac.Valid {
			v := int(fac.Int64)
			m.Facility = &v
		}
		out = append(out, m)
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

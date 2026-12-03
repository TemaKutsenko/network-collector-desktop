package web

import (
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"network-collector/internal/storage"
)

const tsLayout = "2006-01-02 15:04:05"

type deviceRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	IP   string `json:"ip"`
	Last string `json:"last"`
}

type noisyDevice struct {
	Name     string `json:"name"`
	IP       string `json:"ip"`
	Critical int64  `json:"critical"`
	Error    int64  `json:"error"`
	Total    int64  `json:"total"`
}

type chartPoint struct {
	T string `json:"t"`
	N int64  `json:"n"`
}

type diskInfo struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
	OK    bool   `json:"ok"`
}

func eachRow(db *sql.DB, query string, args []any, fn func(*sql.Rows) error) error {
	rows, err := db.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// handleState — «отпечаток» данных: страница опрашивает его и обновляется, когда он изменился.
func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	db := s.d.DB
	var sl, bk, dc int64
	var dts string
	if err := db.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM syslog_messages`).Scan(&sl); err != nil {
		s.fail(w, err)
		return
	}
	if err := db.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM backups`).Scan(&bk); err != nil {
		s.fail(w, err)
		return
	}
	if err := db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(updated_at), '') FROM devices`).Scan(&dc, &dts); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"syslog": sl, "backups": bk, "devices": dc, "devices_ts": dts,
	})
}

// handleStats — сводка для главной страницы за выбранный период.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	hours := atoi(r.URL.Query().Get("hours"))
	if hours <= 0 || hours > 24*90 {
		hours = 24
	}
	backupDays := atoi(r.URL.Query().Get("backup_days"))
	if backupDays <= 0 || backupDays > 365 {
		backupDays = 7
	}
	now := time.Now().UTC()
	since := now.Add(-time.Duration(hours) * time.Hour)
	sinceStr := since.Format(tsLayout)
	staleStr := now.Add(-time.Duration(backupDays) * 24 * time.Hour).Format(tsLayout)
	db := s.d.DB

	total, sysOn, bakOn, err := s.d.Devices.Stats()
	if err != nil {
		s.fail(w, err)
		return
	}

	// Syslog по уровням
	sev := map[string]int64{}
	var sysTotal int64
	err = eachRow(db, `SELECT COALESCE(severity, ''), COUNT(*) FROM syslog_messages
		WHERE received_at >= ? GROUP BY severity`, []any{sinceStr}, func(r *sql.Rows) error {
		var k string
		var n int64
		if err := r.Scan(&k, &n); err != nil {
			return err
		}
		sev[k] += n
		sysTotal += n
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	critical := sev["emerg"] + sev["alert"] + sev["crit"]

	// График активности: по часам (до 48 ч) или по дням
	step, layout, cut, stepName := time.Hour, "2006-01-02 15", 13, "hour"
	if hours > 48 {
		step, layout, cut, stepName = 24*time.Hour, "2006-01-02", 10, "day"
	}
	counts := map[string]int64{}
	err = eachRow(db, fmt.Sprintf(`SELECT substr(received_at, 1, %d) AS b, COUNT(*) FROM syslog_messages
		WHERE received_at >= ? GROUP BY b`, cut), []any{sinceStr}, func(r *sql.Rows) error {
		var b string
		var n int64
		if err := r.Scan(&b, &n); err != nil {
			return err
		}
		counts[b] = n
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	chart := []chartPoint{}
	for t := since.Truncate(step); !t.After(now); t = t.Add(step) {
		key := t.Format(layout)
		chart = append(chart, chartPoint{T: key, N: counts[key]})
	}

	// Backup за период
	var bTotal, bOK, bErr, bBytes int64
	err = db.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN status = 'OK' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 'ERROR' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(file_size), 0)
		FROM backups WHERE received_at >= ?`, sinceStr).Scan(&bTotal, &bOK, &bErr, &bBytes)
	if err != nil {
		s.fail(w, err)
		return
	}

	scanRef := func(dst *[]deviceRef) func(*sql.Rows) error {
		return func(r *sql.Rows) error {
			var d deviceRef
			if err := r.Scan(&d.ID, &d.Name, &d.IP, &d.Last); err != nil {
				return err
			}
			*dst = append(*dst, d)
			return nil
		}
	}

	// Устройства с включённым Syslog, от которых ничего не приходило за период
	silent := []deviceRef{}
	err = eachRow(db, `SELECT d.id, d.name, d.ip_address,
		COALESCE((SELECT MAX(received_at) FROM syslog_messages WHERE device_id = d.id), '')
		FROM devices d
		WHERE d.syslog_enabled = 1 AND
		COALESCE((SELECT MAX(received_at) FROM syslog_messages WHERE device_id = d.id), '') < ?
		ORDER BY d.name COLLATE NOCASE`, []any{sinceStr}, scanRef(&silent))
	if err != nil {
		s.fail(w, err)
		return
	}

	// Устройства с включённым Backup без свежей копии
	stale := []deviceRef{}
	err = eachRow(db, `SELECT d.id, d.name, d.ip_address,
		COALESCE((SELECT MAX(received_at) FROM backups WHERE device_id = d.id AND status = 'OK'), '')
		FROM devices d
		WHERE d.backup_enabled = 1 AND
		COALESCE((SELECT MAX(received_at) FROM backups WHERE device_id = d.id AND status = 'OK'), '') < ?
		ORDER BY d.name COLLATE NOCASE`, []any{staleStr}, scanRef(&stale))
	if err != nil {
		s.fail(w, err)
		return
	}

	// Источники с наибольшим числом критических сообщений и ошибок
	noisy := []noisyDevice{}
	err = eachRow(db, `SELECT MAX(COALESCE(d.name, '')), m.source_ip,
		SUM(CASE WHEN m.severity IN ('emerg', 'alert', 'crit') THEN 1 ELSE 0 END),
		SUM(CASE WHEN m.severity = 'err' THEN 1 ELSE 0 END),
		COUNT(*)
		FROM syslog_messages m LEFT JOIN devices d ON d.id = m.device_id
		WHERE m.received_at >= ?
		GROUP BY m.source_ip
		HAVING SUM(CASE WHEN m.severity IN ('emerg', 'alert', 'crit', 'err') THEN 1 ELSE 0 END) > 0
		ORDER BY 3 DESC, 4 DESC
		LIMIT 10`, []any{sinceStr}, func(r *sql.Rows) error {
		var n noisyDevice
		if err := r.Scan(&n.Name, &n.IP, &n.Critical, &n.Error, &n.Total); err != nil {
			return err
		}
		noisy = append(noisy, n)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}

	unknown, err := s.unknownDevices()
	if err != nil {
		s.fail(w, err)
		return
	}

	disks := []diskInfo{}
	for _, d := range []struct{ name, path string }{
		{"Logs", s.d.Storage.LogsRoot()},
		{"Backups", s.d.Storage.BackupsRoot()},
	} {
		free, tot, ok := storage.DiskUsage(d.path)
		disks = append(disks, diskInfo{Name: d.name, Path: d.path, Free: free, Total: tot, OK: ok})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"hours":       hours,
		"backup_days": backupDays,
		"devices":     map[string]int{"total": total, "syslog": sysOn, "backup": bakOn},
		"syslog": map[string]int64{
			"total": sysTotal, "critical": critical, "error": sev["err"], "warning": sev["warning"],
		},
		"chart":         chart,
		"chart_step":    stepName,
		"backups":       map[string]int64{"total": bTotal, "ok": bOK, "error": bErr, "bytes": bBytes},
		"silent":        silent,
		"stale_backups": stale,
		"noisy":         noisy,
		"unknown":       unknown,
		"disks":         disks,
	})
}

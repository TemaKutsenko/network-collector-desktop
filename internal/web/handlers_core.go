package web

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"network-collector/internal/backup"
	"network-collector/internal/events"
	"network-collector/internal/settings"
	"network-collector/internal/storage"
	"network-collector/internal/syslog"
)

type unknownDevice struct {
	IP          string `json:"ip"`
	SyslogCount int64  `json:"syslog_count"`
	BackupCount int64  `json:"backup_count"`
}

func (s *Server) unknownDevices() ([]unknownDevice, error) {
	rows, err := s.d.DB.Query(`
		SELECT ip, SUM(sl), SUM(bk) FROM (
			SELECT source_ip AS ip, COUNT(*) AS sl, 0 AS bk FROM syslog_messages WHERE device_id IS NULL GROUP BY source_ip
			UNION ALL
			SELECT source_ip AS ip, 0 AS sl, COUNT(*) AS bk FROM backups WHERE device_id IS NULL GROUP BY source_ip
		) GROUP BY ip ORDER BY ip`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []unknownDevice{}
	for rows.Next() {
		var u unknownDevice
		if err := rows.Scan(&u.IP, &u.SyslogCount, &u.BackupCount); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	total, sysOn, bakOn, err := s.d.Devices.Stats()
	if err != nil {
		s.fail(w, err)
		return
	}
	var lastSyslog *syslog.Message
	if msgs, _, err := s.d.SyslogRepo.List(syslog.Filter{Limit: 1}); err == nil && len(msgs) > 0 {
		lastSyslog = &msgs[0]
	}
	var lastBackup *backup.Backup
	if baks, _, err := s.d.BackupRepo.List(backup.Filter{Limit: 1}); err == nil && len(baks) > 0 {
		lastBackup = &baks[0]
	}
	unknown, err := s.unknownDevices()
	if err != nil {
		s.fail(w, err)
		return
	}
	evs, err := s.d.Events.Recent(15)
	if err != nil {
		evs = []events.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"devices_total":  total,
		"devices_syslog": sysOn,
		"devices_backup": bakOn,
		"last_syslog":    lastSyslog,
		"last_backup":    lastBackup,
		"unknown":        unknown,
		"events":         evs,
	})
}

// ---------- журналы ----------

func (s *Server) handleSyslog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := syslog.Filter{
		From:     utcParam(q.Get("from")),
		To:       utcParam(q.Get("to")),
		IP:       strings.TrimSpace(q.Get("ip")),
		Severity: q.Get("severity"),
		Query:    strings.TrimSpace(q.Get("q")),
		Limit:    atoi(q.Get("limit")),
		Offset:   atoi(q.Get("offset")),
	}
	switch dev := q.Get("device"); {
	case dev == "unknown":
		f.Unknown = true
	case dev != "":
		f.DeviceID = int64(atoi(dev))
	}
	items, more, err := s.d.SyslogRepo.List(f)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "has_more": more})
}

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := backup.Filter{
		From:     utcParam(q.Get("from")),
		To:       utcParam(q.Get("to")),
		IP:       strings.TrimSpace(q.Get("ip")),
		Protocol: q.Get("protocol"),
		Status:   q.Get("status"),
		Query:    strings.TrimSpace(q.Get("q")),
		Limit:    atoi(q.Get("limit")),
		Offset:   atoi(q.Get("offset")),
	}
	switch dev := q.Get("device"); {
	case dev == "unknown":
		f.Unknown = true
	case dev != "":
		f.DeviceID = int64(atoi(dev))
	}
	items, more, err := s.d.BackupRepo.List(f)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "has_more": more})
}

func attachment(w http.ResponseWriter, name string) {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		w.Header().Set("Content-Disposition", v)
	}
}

func (s *Server) handleBackupDownload(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный id")
		return
	}
	b, err := s.d.BackupRepo.Get(id)
	if err != nil || b.RelativePath == "" {
		writeError(w, http.StatusNotFound, "Файл не найден")
		return
	}
	full, err := storage.Resolve(s.d.Storage.BackupsRoot(), b.RelativePath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := os.Stat(full); err != nil {
		writeError(w, http.StatusNotFound, "Файл отсутствует на диске")
		return
	}
	attachment(w, filepath.Base(full))
	http.ServeFile(w, r, full)
}

// ---------- хранилище ----------

func (s *Server) rootFor(name string) (string, error) {
	switch name {
	case "logs":
		return s.d.Storage.LogsRoot(), nil
	case "backups":
		return s.d.Storage.BackupsRoot(), nil
	}
	return "", errors.New("root должен быть logs или backups")
}

type fsEntry struct {
	Name    string `json:"name"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

func (s *Server) handleTree(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	root, err := s.rootFor(q.Get("root"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rel := strings.Trim(filepath.ToSlash(q.Get("path")), "/")
	full, err := storage.Resolve(root, rel)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	entries := []fsEntry{}
	exists := true
	list, err := os.ReadDir(full)
	if errors.Is(err, os.ErrNotExist) {
		exists = false
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, e := range list {
		info, err := e.Info()
		if err != nil {
			continue
		}
		entries = append(entries, fsEntry{
			Name: e.Name(), IsDir: e.IsDir(), Size: info.Size(),
			ModTime: info.ModTime().UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"root": q.Get("root"), "base": root, "path": rel, "exists": exists, "entries": entries,
	})
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	root, err := s.rootFor(q.Get("root"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	full, err := storage.Resolve(root, q.Get("path"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		writeError(w, http.StatusNotFound, "Файл не найден")
		return
	}
	if q.Get("view") == "1" {
		f, err := os.Open(full)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		defer f.Close()
		data, _ := io.ReadAll(io.LimitReader(f, 512<<10))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(data)
		return
	}
	attachment(w, filepath.Base(full))
	http.ServeFile(w, r, full)
}

// ---------- настройки ----------

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	a, b := s.d.Storage.AutoCreate()
	c := s.d.Config
	writeJSON(w, http.StatusOK, map[string]any{
		"logs_root":           s.d.Storage.LogsRoot(),
		"backups_root":        s.d.Storage.BackupsRoot(),
		"auto_create_logs":    a,
		"auto_create_backups": b,
		"servers": map[string]any{
			"db_path": c.DBPath, "web_bind": c.WebBind, "bind_address": c.BindAddress,
			"syslog_port": c.SyslogPort, "tftp_port": c.TFTPPort, "ftp_port": c.FTPPort,
			"ssh_port": c.SSHPort, "ftp_pasv_min": c.FTPPasvMin, "ftp_pasv_max": c.FTPPasvMax,
		},
	})
}

type settingsBody struct {
	LogsRoot          string `json:"logs_root"`
	BackupsRoot       string `json:"backups_root"`
	AutoCreateLogs    bool   `json:"auto_create_logs"`
	AutoCreateBackups bool   `json:"auto_create_backups"`
}

func (s *Server) handleSettingsPut(w http.ResponseWriter, r *http.Request) {
	var in settingsBody
	if !decodeBody(w, r, &in) {
		return
	}
	in.LogsRoot = strings.TrimSpace(in.LogsRoot)
	in.BackupsRoot = strings.TrimSpace(in.BackupsRoot)
	if !filepath.IsAbs(in.LogsRoot) || !filepath.IsAbs(in.BackupsRoot) {
		writeError(w, http.StatusBadRequest, "Корневые каталоги должны быть абсолютными путями, например D:\\Logs")
		return
	}
	if filepath.Clean(in.LogsRoot) == filepath.Clean(in.BackupsRoot) {
		writeError(w, http.StatusBadRequest, "Каталоги Logs и Backups должны различаться")
		return
	}
	st := settings.Storage{
		LogsRoot: in.LogsRoot, BackupsRoot: in.BackupsRoot,
		AutoLogs: in.AutoCreateLogs, AutoBackups: in.AutoCreateBackups,
	}
	if err := s.d.Settings.SaveStorage(st); err != nil {
		s.fail(w, err)
		return
	}
	s.d.Storage.Apply(st.LogsRoot, st.BackupsRoot, st.AutoLogs, st.AutoBackups)
	s.d.Events.Info("settings", "хранилища: Logs=%s, Backups=%s", st.LogsRoot, st.BackupsRoot)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

package web

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"network-collector/internal/backup"
	"network-collector/internal/config"
	"network-collector/internal/devices"
	"network-collector/internal/events"
	"network-collector/internal/linker"
	"network-collector/internal/settings"
	"network-collector/internal/storage"
	"network-collector/internal/syslog"
)

//go:embed static/index.html
var indexHTML []byte

type Deps struct {
	Config     config.Config
	Devices    *devices.Manager
	Storage    *storage.Manager
	Settings   *settings.Store
	Events     *events.Recorder
	SyslogRepo *syslog.MessageRepository
	BackupRepo *backup.Repository
	Linker     *linker.Linker
	DB         *sql.DB
}

type Server struct {
	d   Deps
	mux *http.ServeMux
}

func New(d Deps) *Server {
	s := &Server{d: d, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("GET /{$}", s.handleIndex)

	m.HandleFunc("GET /api/dashboard", s.handleDashboard)
	m.HandleFunc("GET /api/stats", s.handleStats)
	m.HandleFunc("GET /api/state", s.handleState)

	m.HandleFunc("GET /api/devices", s.handleDevicesList)
	m.HandleFunc("POST /api/devices", s.handleDeviceCreate)
	m.HandleFunc("PUT /api/devices/{id}", s.handleDeviceUpdate)
	m.HandleFunc("DELETE /api/devices/{id}", s.handleDeviceDelete)
	m.HandleFunc("GET /api/devices/unknown", s.handleUnknown)
	m.HandleFunc("GET /api/devices/export", s.handleExport)
	m.HandleFunc("POST /api/devices/import", s.handleImport)

	m.HandleFunc("GET /api/syslog", s.handleSyslog)
	m.HandleFunc("GET /api/backups", s.handleBackups)
	m.HandleFunc("GET /api/backups/{id}/download", s.handleBackupDownload)

	m.HandleFunc("GET /api/storage/tree", s.handleTree)
	m.HandleFunc("GET /api/storage/file", s.handleFile)

	m.HandleFunc("GET /api/settings", s.handleSettingsGet)
	m.HandleFunc("PUT /api/settings", s.handleSettingsPut)
}

// guard: изменяющие запросы принимаются только от нашего интерфейса (защита от CSRF).
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead &&
			r.Header.Get("X-Requested-With") != "collector" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) Run(ctx context.Context, addr string) error {
	srv := &http.Server{Addr: addr, Handler: guard(s.mux), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	s.d.Events.Info("web", "интерфейс: http://%s", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	var ve *devices.ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, ve.Msg)
	case errors.Is(err, devices.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		s.d.Events.Error("web", "%v", err)
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "Некорректный JSON: "+err.Error())
		return false
	}
	return true
}

func pathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// utcParam переводит RFC3339 из браузера в формат хранения SQLite (UTC).
func utcParam(s string) string {
	if s == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}

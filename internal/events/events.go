package events

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"
)

type Event struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"created_at"`
	Level     string `json:"level"`
	Component string `json:"component"`
	Message   string `json:"message"`
}

// Recorder пишет журнал событий самого приложения (system_events) и в лог-файл.
// Одинаковые сообщения подряд в течение 30 секунд не дублируются.
type Recorder struct {
	db   *sql.DB
	mu   sync.Mutex
	last map[string]time.Time
}

func New(db *sql.DB) *Recorder {
	return &Recorder{db: db, last: make(map[string]time.Time)}
}

func (r *Recorder) Log(level, component, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	key := level + "|" + component + "|" + msg
	now := time.Now()

	r.mu.Lock()
	if t, ok := r.last[key]; ok && now.Sub(t) < 30*time.Second {
		r.mu.Unlock()
		return
	}
	if len(r.last) > 1000 {
		r.last = make(map[string]time.Time)
	}
	r.last[key] = now
	r.mu.Unlock()

	log.Printf("[%s] %s: %s", level, component, msg)
	if r.db == nil {
		return
	}
	if _, err := r.db.Exec(
		`INSERT INTO system_events (level, component, message) VALUES (?, ?, ?)`,
		level, component, msg,
	); err != nil {
		log.Printf("не удалось записать событие в БД: %v", err)
	}
}

func (r *Recorder) Info(component, format string, args ...any) {
	r.Log("INFO", component, format, args...)
}

func (r *Recorder) Warn(component, format string, args ...any) {
	r.Log("WARNING", component, format, args...)
}

func (r *Recorder) Error(component, format string, args ...any) {
	r.Log("ERROR", component, format, args...)
}

func (r *Recorder) Recent(limit int) ([]Event, error) {
	rows, err := r.db.Query(
		`SELECT id, created_at, level, component, message FROM system_events ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.CreatedAt, &e.Level, &e.Component, &e.Message); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

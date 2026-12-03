package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"network-collector/internal/devices"
)

// Manager строит пути хранения динамически из корня и данных устройства.
// Корни и флаги автосоздания можно менять на лету (Apply).
type Manager struct {
	mu          sync.RWMutex
	logsRoot    string
	backupsRoot string
	autoLogs    bool
	autoBackups bool
}

func NewManager(logsRoot, backupsRoot string, autoLogs, autoBackups bool) *Manager {
	return &Manager{logsRoot: logsRoot, backupsRoot: backupsRoot, autoLogs: autoLogs, autoBackups: autoBackups}
}

func (m *Manager) Apply(logsRoot, backupsRoot string, autoLogs, autoBackups bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logsRoot, m.backupsRoot, m.autoLogs, m.autoBackups = logsRoot, backupsRoot, autoLogs, autoBackups
}

func (m *Manager) LogsRoot() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.logsRoot
}

func (m *Manager) BackupsRoot() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.backupsRoot
}

func (m *Manager) AutoCreate() (logs, backups bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.autoLogs, m.autoBackups
}

// SanitizeName делает строку безопасной для использования как имя каталога/файла в Windows.
func SanitizeName(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(b.String(), " .")
	if out == "" {
		return "_"
	}
	return out
}

// buildPath: Город\Организация\Корпус\Этаж\Помещение\Устройство (пустые уровни пропускаются).
func buildPath(root string, d *devices.Device) string {
	parts := []string{root}
	for _, p := range []string{d.City, d.Organization, d.Building, d.Floor, d.Room} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, SanitizeName(p))
		}
	}
	name := d.Name
	if strings.TrimSpace(name) == "" {
		name = d.IPAddress
	}
	parts = append(parts, SanitizeName(name))
	return filepath.Join(parts...)
}

func (m *Manager) LogDirFor(d *devices.Device) string    { return buildPath(m.LogsRoot(), d) }
func (m *Manager) BackupDirFor(d *devices.Device) string { return buildPath(m.BackupsRoot(), d) }

func (m *Manager) UnknownLogDir(ip string) string {
	return filepath.Join(m.LogsRoot(), "unknown", SanitizeName(ip))
}

func (m *Manager) UnknownBackupDir(ip string) string {
	return filepath.Join(m.BackupsRoot(), "unknown", SanitizeName(ip))
}

func ensure(path string, auto bool) error {
	if st, err := os.Stat(path); err == nil {
		if st.IsDir() {
			return nil
		}
		return fmt.Errorf("%s не является каталогом", path)
	}
	if !auto {
		return fmt.Errorf("каталог %s не существует, а автосоздание отключено в настройках", path)
	}
	return os.MkdirAll(path, 0o755)
}

func (m *Manager) EnsureLogDir(path string) error {
	a, _ := m.AutoCreate()
	return ensure(path, a)
}

func (m *Manager) EnsureBackupDir(path string) error {
	_, a := m.AutoCreate()
	return ensure(path, a)
}

// Resolve безопасно превращает относительный путь внутри корня в абсолютный.
func Resolve(root, rel string) (string, error) {
	if root == "" {
		return "", errors.New("корневой каталог не задан")
	}
	rel = filepath.FromSlash(strings.TrimLeft(rel, "/\\"))
	full := filepath.Join(root, rel)
	r, err := filepath.Rel(root, full)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", errors.New("путь выходит за пределы хранилища")
	}
	return full, nil
}

func candidateName(name string, i int, stamp string) string {
	if i < 0 {
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if i == 0 {
		return base + "_" + stamp + ext
	}
	return fmt.Sprintf("%s_%s_%d%s", base, stamp, i, ext)
}

// CreateUnique создаёт новый файл; если имя занято — добавляет к нему метку времени.
// История бэкапов не затирается.
func CreateUnique(dir, name string) (*os.File, string, error) {
	stamp := time.Now().Format("20060102-150405")
	for i := -1; i < 1000; i++ {
		p := filepath.Join(dir, candidateName(name, i, stamp))
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return f, p, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("не удалось подобрать свободное имя файла")
}

// UniqueFilePath возвращает свободный путь (без создания файла).
func UniqueFilePath(dir, name string) string {
	stamp := time.Now().Format("20060102-150405")
	for i := -1; ; i++ {
		p := filepath.Join(dir, candidateName(name, i, stamp))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
}

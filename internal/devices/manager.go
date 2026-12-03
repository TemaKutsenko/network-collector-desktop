package devices

import (
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strings"
)

var ErrNotFound = errors.New("устройство не найдено")

// ValidationError — ошибка в данных, введённых пользователем.
type ValidationError struct {
	Msg string
}

func (e *ValidationError) Error() string { return e.Msg }

// NormalizeIP приводит IP к каноническому виду (IPv4-in-IPv6 → IPv4).
func NormalizeIP(s string) string {
	s = strings.TrimSpace(s)
	ip := net.ParseIP(s)
	if ip == nil {
		return s
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

var allowedProtocols = map[string]bool{"": true, "FTP": true, "TFTP": true, "SFTP": true, "SCP": true}

func normalize(d *Device) error {
	d.Name = strings.TrimSpace(d.Name)
	d.Manufacturer = strings.TrimSpace(d.Manufacturer)
	d.Model = strings.TrimSpace(d.Model)
	d.Description = strings.TrimSpace(d.Description)
	d.City = strings.TrimSpace(d.City)
	d.Organization = strings.TrimSpace(d.Organization)
	d.Building = strings.TrimSpace(d.Building)
	d.Floor = strings.TrimSpace(d.Floor)
	d.Room = strings.TrimSpace(d.Room)
	d.BackupProtocol = strings.ToUpper(strings.TrimSpace(d.BackupProtocol))

	if d.Name == "" {
		return &ValidationError{"Укажите название устройства"}
	}
	if net.ParseIP(strings.TrimSpace(d.IPAddress)) == nil {
		return &ValidationError{"Некорректный IP-адрес"}
	}
	d.IPAddress = NormalizeIP(d.IPAddress)
	if !allowedProtocols[d.BackupProtocol] {
		return &ValidationError{"Неизвестный протокол backup (допустимы FTP, TFTP, SFTP, SCP)"}
	}
	if !d.BackupEnabled {
		d.BackupProtocol = ""
	}
	return nil
}

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// Manager — бизнес-логика поверх Repository.
type Manager struct {
	repo *Repository
}

func NewManager(repo *Repository) *Manager {
	return &Manager{repo: repo}
}

// ResolveByIP возвращает устройство по IP источника. known=false — это не ошибка:
// данные от неизвестных устройств принимаются и не теряются.
func (m *Manager) ResolveByIP(ip string) (*Device, bool, error) {
	d, err := m.repo.FindByIP(NormalizeIP(ip))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return d, true, nil
}

func (m *Manager) Create(d *Device) error {
	if err := normalize(d); err != nil {
		return err
	}
	if err := m.repo.Create(d); err != nil {
		if isUnique(err) {
			return &ValidationError{fmt.Sprintf("Устройство с IP %s уже существует", d.IPAddress)}
		}
		return err
	}
	_ = m.repo.AddEvent(d.ID, "created", "Устройство добавлено")
	return nil
}

func (m *Manager) Update(d *Device) error {
	if err := normalize(d); err != nil {
		return err
	}
	if err := m.repo.Update(d); err != nil {
		if isUnique(err) {
			return &ValidationError{fmt.Sprintf("Устройство с IP %s уже существует", d.IPAddress)}
		}
		return err
	}
	_ = m.repo.AddEvent(d.ID, "updated", "Карточка устройства изменена")
	return nil
}

func (m *Manager) Delete(id int64) error {
	return m.repo.Delete(id)
}

func (m *Manager) Get(id int64) (*Device, error) {
	d, err := m.repo.Get(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return d, err
}

func (m *Manager) List() ([]Device, error) {
	return m.repo.List()
}

func (m *Manager) Stats() (total, syslogOn, backupOn int, err error) {
	return m.repo.Stats()
}

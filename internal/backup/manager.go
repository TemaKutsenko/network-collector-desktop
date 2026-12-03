package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"network-collector/internal/devices"
	"network-collector/internal/events"
	"network-collector/internal/storage"
)

// MaxFileSize — максимальный размер принимаемого файла.
const MaxFileSize = 64 << 20

var ErrBackupDisabled = errors.New("приём backup отключён для этого устройства")

// Manager — единая точка приёма резервных копий. Протоколы (TFTP/FTP/SFTP/SCP)
// только передают сюда готовый файл и не решают, куда его сохранять.
type Manager struct {
	devices *devices.Manager
	storage *storage.Manager
	repo    *Repository
	events  *events.Recorder
}

func NewManager(dm *devices.Manager, sm *storage.Manager, repo *Repository, ev *events.Recorder) *Manager {
	return &Manager{devices: dm, storage: sm, repo: repo, events: ev}
}

// CleanFilename оставляет только безопасное имя файла без каталогов.
func CleanFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	return storage.SanitizeName(name)
}

// Allowed проверяет до приёма данных, можно ли принимать backup от этого IP.
func (m *Manager) Allowed(ip string) error {
	dev, known, err := m.devices.ResolveByIP(ip)
	if err != nil {
		return err
	}
	if known && !dev.BackupEnabled {
		return ErrBackupDisabled
	}
	return nil
}

func (m *Manager) Receive(ip, protocol, filename string, data []byte) (*Backup, error) {
	ip = devices.NormalizeIP(ip)
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("файл больше %d МБ", MaxFileSize>>20)
	}
	dev, known, err := m.devices.ResolveByIP(ip)
	if err != nil {
		return nil, err
	}
	if known && !dev.BackupEnabled {
		return nil, ErrBackupDisabled
	}

	sum := sha256.Sum256(data)
	b := &Backup{
		SourceIP:         ip,
		Protocol:         protocol,
		OriginalFilename: filename,
		FileSize:         int64(len(data)),
		Checksum:         hex.EncodeToString(sum[:]),
	}
	var dir string
	if known {
		id := dev.ID
		b.DeviceID = &id
		dir = m.storage.BackupDirFor(dev)
	} else {
		dir = m.storage.UnknownBackupDir(ip)
	}

	rel, err := m.store(dir, CleanFilename(filename), data)
	if err != nil {
		b.Status = "ERROR"
		b.ErrorMessage = err.Error()
		if cerr := m.repo.Create(b); cerr != nil {
			m.events.Error("backup", "запись ошибки в БД: %v", cerr)
		}
		m.events.Error("backup", "не удалось сохранить %s от %s (%s): %v", filename, ip, protocol, err)
		return nil, err
	}

	b.RelativePath = rel
	b.Status = "OK"
	if err := m.repo.Create(b); err != nil {
		m.events.Error("backup", "файл %s сохранён, но запись в БД не удалась: %v", rel, err)
		return nil, err
	}
	m.events.Info("backup", "получен %s от %s по %s (%d байт)", filename, ip, protocol, len(data))
	return b, nil
}

func (m *Manager) store(dir, name string, data []byte) (string, error) {
	if err := m.storage.EnsureBackupDir(dir); err != nil {
		return "", err
	}
	f, full, err := storage.CreateUnique(dir, name)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(m.storage.BackupsRoot(), full)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

package app

import (
	"context"
	"fmt"
	"log"
	"sync"

	"network-collector/internal/config"
	"network-collector/internal/database"
	"network-collector/internal/devices"
	"network-collector/internal/events"
	"network-collector/internal/settings"
	"network-collector/internal/storage"
)

// App — главный объект приложения. Методы экспортируются в frontend через Wails.
type App struct {
	ctx context.Context

	cfg        config.Config
	db         *database.Database
	deviceMgr  *devices.Manager
	storageMgr *storage.Manager
	eventLog   *events.Recorder
	settings   *settings.Store

	mu               sync.Mutex
	collectorRunning bool
	cancelCollector  context.CancelFunc
}

// NewApp создаёт экземпляр приложения.
func NewApp() *App {
	return &App{}
}

// Startup вызывается при запуске Wails.
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx

	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Printf("config load error: %v — using defaults", err)
		cfg = config.Default()
	}
	a.cfg = cfg

	db, err := database.Open(cfg.DBPath)
	if err != nil {
		log.Printf("database open error: %v", err)
		return
	}
	a.db = db

	if err := database.RunMigrations(db.DB); err != nil {
		log.Printf("migrate error: %v", err)
	}

	a.eventLog = events.New(db.DB)
	a.settings = settings.New(db.DB)
	a.deviceMgr = devices.NewManager(devices.NewRepository(db.DB))

	// Storage
	ss, err := a.settings.LoadStorage()
	if err != nil {
		ss = settings.Storage{
			LogsRoot:    cfg.LogsRoot,
			BackupsRoot: cfg.BackupsRoot,
			AutoLogs:    true,
			AutoBackups: true,
		}
		_ = a.settings.SeedStorage(ss)
	}
	a.storageMgr = storage.NewManager(ss.LogsRoot, ss.BackupsRoot, ss.AutoLogs, ss.AutoBackups)

	a.eventLog.Info("app", "Desktop application started")
	log.Println("Application started successfully")
}

// Shutdown вызывается при закрытии окна.
func (a *App) Shutdown(ctx context.Context) {
	a.StopCollector()
	if a.db != nil {
		_ = a.db.Close()
	}
	log.Println("Application shutdown")
}

// ===================== Методы, доступные из frontend =====================

// GetAppInfo возвращает базовую информацию.
func (a *App) GetAppInfo() map[string]string {
	return map[string]string{
		"name":    "Network Collector",
		"version": "2.0.0",
		"mode":    "desktop",
	}
}

// ListDevices возвращает все устройства.
func (a *App) ListDevices() ([]devices.Device, error) {
	if a.deviceMgr == nil {
		return nil, fmt.Errorf("приложение ещё не готово")
	}
	return a.deviceMgr.List()
}

// GetDevice возвращает устройство по ID.
func (a *App) GetDevice(id int64) (*devices.Device, error) {
	if a.deviceMgr == nil {
		return nil, fmt.Errorf("приложение ещё не готово")
	}
	return a.deviceMgr.Get(id)
}

// CreateDevice создаёт устройство.
func (a *App) CreateDevice(d devices.Device) (*devices.Device, error) {
	if a.deviceMgr == nil {
		return nil, fmt.Errorf("приложение ещё не готово")
	}
	if err := a.deviceMgr.Create(&d); err != nil {
		return nil, err
	}
	a.logAction("create_device", d.ID, d.Name)
	return &d, nil
}

// UpdateDevice обновляет устройство.
func (a *App) UpdateDevice(d devices.Device) error {
	if a.deviceMgr == nil {
		return fmt.Errorf("приложение ещё не готово")
	}
	if err := a.deviceMgr.Update(&d); err != nil {
		return err
	}
	a.logAction("update_device", d.ID, d.Name)
	return nil
}

// DeleteDevice удаляет устройство.
func (a *App) DeleteDevice(id int64) error {
	if a.deviceMgr == nil {
		return fmt.Errorf("приложение ещё не готово")
	}
	if err := a.deviceMgr.Delete(id); err != nil {
		return err
	}
	a.logAction("delete_device", id, "")
	return nil
}

// GetDeviceStats возвращает краткую статистику.
func (a *App) GetDeviceStats() (map[string]int, error) {
	if a.deviceMgr == nil {
		return nil, fmt.Errorf("приложение ещё не готово")
	}
	total, syslogOn, backupOn, err := a.deviceMgr.Stats()
	if err != nil {
		return nil, err
	}
	return map[string]int{
		"total":     total,
		"syslog_on": syslogOn,
		"backup_on": backupOn,
	}, nil
}

// GetCollectorStatus возвращает состояние коллектора.
func (a *App) GetCollectorStatus() map[string]interface{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	return map[string]interface{}{
		"running": a.collectorRunning,
	}
}

// StartCollector запускает фоновые сервисы (заглушка на Этапе 1).
func (a *App) StartCollector() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.collectorRunning {
		return nil
	}
	a.collectorRunning = true
	a.eventLog.Info("collector", "Collector started (stub)")
	log.Println("Collector started (stub)")
	return nil
}

// StopCollector останавливает фоновые сервисы.
func (a *App) StopCollector() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancelCollector != nil {
		a.cancelCollector()
		a.cancelCollector = nil
	}
	if a.collectorRunning {
		a.collectorRunning = false
		if a.eventLog != nil {
			a.eventLog.Info("collector", "Collector stopped")
		}
		log.Println("Collector stopped")
	}
}

func (a *App) logAction(action string, entityID int64, details string) {
	if a.eventLog != nil {
		a.eventLog.Info("audit", "%s id=%d %s", action, entityID, details)
	}
}

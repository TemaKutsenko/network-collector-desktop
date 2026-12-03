package app

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"network-collector/internal/backup"
	"network-collector/internal/config"
	"network-collector/internal/database"
	"network-collector/internal/devices"
	"network-collector/internal/events"
	"network-collector/internal/linker"
	"network-collector/internal/protocols/ftpsrv"
	"network-collector/internal/protocols/sshsrv"
	"network-collector/internal/protocols/tftpsrv"
	"network-collector/internal/settings"
	"network-collector/internal/storage"
	"network-collector/internal/syslog"
	"network-collector/internal/web"
)

// App — контейнер компонентов приложения (внедрение зависимостей).
type App struct {
	cfg config.Config
	db  *database.Database
}

func New(cfg config.Config, db *database.Database) *App {
	return &App{cfg: cfg, db: db}
}

// Run собирает все компоненты, запускает серверы и ждёт отмены ctx.
func (a *App) Run(ctx context.Context) error {
	cfg := a.cfg
	db := a.db.DB

	ev := events.New(db)

	store := settings.New(db)
	if err := store.SeedStorage(settings.Storage{
		LogsRoot: cfg.LogsRoot, BackupsRoot: cfg.BackupsRoot, AutoLogs: true, AutoBackups: true,
	}); err != nil {
		return err
	}
	ss, err := store.LoadStorage()
	if err != nil {
		return err
	}
	storageMgr := storage.NewManager(ss.LogsRoot, ss.BackupsRoot, ss.AutoLogs, ss.AutoBackups)

	deviceMgr := devices.NewManager(devices.NewRepository(db))
	syslogRepo := syslog.NewMessageRepository(db)
	backupRepo := backup.NewRepository(db)
	backupMgr := backup.NewManager(deviceMgr, storageMgr, backupRepo, ev)
	lk := linker.New(db, storageMgr, ev)

	hostKey := filepath.Join(filepath.Dir(cfg.DBPath), "ssh_host_key")

	syslogSrv := syslog.NewServer(cfg.BindAddress, cfg.SyslogPort, deviceMgr, storageMgr, syslogRepo, ev)
	tftpSrv := tftpsrv.NewServer(cfg.BindAddress, cfg.TFTPPort, backupMgr, ev)
	ftpSrv := ftpsrv.NewServer(cfg.BindAddress, cfg.FTPPort, cfg.BackupUsername, cfg.BackupPassword,
		cfg.FTPPasvMin, cfg.FTPPasvMax, backupMgr, ev)
	sshSrv := sshsrv.NewServer(cfg.BindAddress, cfg.SSHPort, cfg.BackupUsername, cfg.BackupPassword,
		hostKey, backupMgr, ev)
	webSrv := web.New(web.Deps{
		Config: cfg, Devices: deviceMgr, Storage: storageMgr, Settings: store, Events: ev,
		SyslogRepo: syslogRepo, BackupRepo: backupRepo, Linker: lk, DB: db,
	})

	if cfg.BackupUsername != "" && cfg.BackupPassword == "ChangeMe-123" {
		ev.Warn("app", "в config.yaml не изменён пароль по умолчанию для FTP/SFTP/SCP")
	}
	if cfg.BackupUsername == "" {
		ev.Warn("app", "backup_username пуст: FTP/SFTP/SCP принимают подключения без проверки логина")
	}
	if !isLoopback(cfg.WebBind) {
		ev.Warn("web", "веб-интерфейс (без авторизации) доступен не только локально: %s", cfg.WebBind)
	}

	var wg sync.WaitGroup
	start := func(name string, enabled bool, run func(context.Context) error) {
		if !enabled {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := run(ctx); err != nil {
				ev.Error(name, "сервер не работает: %v", err)
			}
		}()
	}

	start("syslog", cfg.SyslogPort > 0, syslogSrv.Run)
	start("tftp", cfg.TFTPPort > 0, tftpSrv.Run)
	start("ftp", cfg.FTPPort > 0, ftpSrv.Run)
	start("ssh", cfg.SSHPort > 0, sshSrv.Run)
	start("web", cfg.WebBind != "", func(c context.Context) error { return webSrv.Run(c, cfg.WebBind) })

	ev.Info("app", "Network Collector запущен")
	<-ctx.Done()
	wg.Wait()
	ev.Info("app", "Network Collector остановлен")
	return nil
}

func isLoopback(bind string) bool {
	return strings.HasPrefix(bind, "127.") || strings.HasPrefix(bind, "localhost") || strings.HasPrefix(bind, "[::1]")
}

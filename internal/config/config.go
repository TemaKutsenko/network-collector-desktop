package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	DBPath         string `yaml:"db_path"`
	WebBind        string `yaml:"web_bind"`
	BindAddress    string `yaml:"bind_address"`
	LogsRoot       string `yaml:"logs_root"`
	BackupsRoot    string `yaml:"backups_root"`
	SyslogPort     int    `yaml:"syslog_port"`
	TFTPPort       int    `yaml:"tftp_port"`
	FTPPort        int    `yaml:"ftp_port"`
	SSHPort        int    `yaml:"ssh_port"`
	FTPPasvMin     int    `yaml:"ftp_pasv_min"`
	FTPPasvMax     int    `yaml:"ftp_pasv_max"`
	BackupUsername string `yaml:"backup_username"`
	BackupPassword string `yaml:"backup_password"`
}

func Default() Config {
	return Config{
		DBPath:      "data/network-collector.db",
		WebBind:     "127.0.0.1:8080",
		BindAddress: "0.0.0.0",
		LogsRoot:    `D:\Logs`,
		BackupsRoot: `D:\Backups`,
		SyslogPort:  514,
		TFTPPort:    69,
		FTPPort:     21,
		SSHPort:     22,
		FTPPasvMin:  50000,
		FTPPasvMax:  50100,
	}
}

func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

package devices

// Device — основная сущность системы.
type Device struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	IPAddress      string `json:"ip_address"`
	Manufacturer   string `json:"manufacturer"`
	Model          string `json:"model"`
	Description    string `json:"description"`
	City           string `json:"city"`
	Organization   string `json:"organization"`
	Building       string `json:"building"`
	Floor          string `json:"floor"`
	Room           string `json:"room"`
	SyslogEnabled  bool   `json:"syslog_enabled"`
	BackupEnabled  bool   `json:"backup_enabled"`
	BackupProtocol string `json:"backup_protocol"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	LastSyslogAt   string `json:"last_syslog_at"`
	LastBackupAt   string `json:"last_backup_at"`
}

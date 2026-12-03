ALTER TABLE devices ADD COLUMN backup_protocol TEXT NOT NULL DEFAULT '';

CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE system_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    level TEXT NOT NULL,
    component TEXT NOT NULL,
    message TEXT NOT NULL
);

CREATE TABLE device_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id INTEGER NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    event_type TEXT NOT NULL,
    description TEXT NOT NULL,
    FOREIGN KEY (device_id) REFERENCES devices(id) ON DELETE CASCADE
);

CREATE INDEX idx_syslog_received ON syslog_messages(received_at);
CREATE INDEX idx_syslog_ip ON syslog_messages(source_ip);
CREATE INDEX idx_syslog_device_time ON syslog_messages(device_id, received_at);
CREATE INDEX idx_backups_received ON backups(received_at);
CREATE INDEX idx_backups_ip ON backups(source_ip);
CREATE INDEX idx_backups_device_time ON backups(device_id, received_at);
CREATE INDEX idx_events_created ON system_events(created_at);

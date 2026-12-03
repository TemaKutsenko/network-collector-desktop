CREATE TABLE syslog_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id INTEGER,
    source_ip TEXT NOT NULL,
    received_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    facility INTEGER,
    severity TEXT,
    message TEXT NOT NULL,
    raw_message TEXT NOT NULL,
    FOREIGN KEY (device_id) REFERENCES devices(id)
);

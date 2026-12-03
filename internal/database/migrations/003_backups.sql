CREATE TABLE backups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id INTEGER,
    source_ip TEXT NOT NULL,
    received_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    protocol TEXT NOT NULL,
    original_filename TEXT NOT NULL,
    relative_path TEXT NOT NULL,
    file_size INTEGER NOT NULL,
    checksum TEXT,
    status TEXT NOT NULL,
    error_message TEXT,
    FOREIGN KEY (device_id) REFERENCES devices(id)
);

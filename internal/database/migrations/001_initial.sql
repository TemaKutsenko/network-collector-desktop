CREATE TABLE devices (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    ip_address TEXT NOT NULL UNIQUE,
    manufacturer TEXT,
    model TEXT,
    description TEXT,
    city TEXT,
    organization TEXT,
    building TEXT,
    floor TEXT,
    room TEXT,
    syslog_enabled INTEGER NOT NULL DEFAULT 0,
    backup_enabled INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

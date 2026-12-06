CREATE SCHEMA IF NOT EXISTS compliance;

CREATE TABLE IF NOT EXISTS compliance.participants (
    participant_id TEXT PRIMARY KEY,
    device_id      TEXT,
    site           TEXT NOT NULL,
    enrolled_on    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS compliance.daily_records (
    participant_id TEXT NOT NULL REFERENCES compliance.participants (participant_id) ON DELETE CASCADE,
    record_date    TEXT NOT NULL,
    wear_hours     DOUBLE PRECISION NOT NULL CHECK (wear_hours >= 0 AND wear_hours <= 24),
    sync_count     INTEGER NOT NULL CHECK (sync_count >= 0),
    PRIMARY KEY (participant_id, record_date)
);

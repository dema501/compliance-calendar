CREATE SCHEMA IF NOT EXISTS compliance;

CREATE TABLE IF NOT EXISTS compliance.studies (
    study_id TEXT PRIMARY KEY,
    name     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS compliance.sites (
    study_id TEXT NOT NULL REFERENCES compliance.studies (study_id) ON DELETE CASCADE,
    site_id  TEXT NOT NULL,
    PRIMARY KEY (study_id, site_id)
);

CREATE TABLE IF NOT EXISTS compliance.devices (
    device_id TEXT PRIMARY KEY,
    model     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS compliance.participants (
    participant_id TEXT PRIMARY KEY,
    study_id       TEXT NOT NULL,
    site_id        TEXT NOT NULL,
    enrolled_on    TEXT NOT NULL,
    FOREIGN KEY (study_id, site_id) REFERENCES compliance.sites (study_id, site_id) ON DELETE RESTRICT
);

-- Tracks active and historical smartwatch assignments (supports mid-study watch swaps).
CREATE TABLE IF NOT EXISTS compliance.device_assignments (
    participant_id TEXT NOT NULL REFERENCES compliance.participants (participant_id) ON DELETE CASCADE,
    device_id      TEXT NOT NULL REFERENCES compliance.devices (device_id) ON DELETE RESTRICT,
    assigned_on    TEXT NOT NULL,
    returned_on    TEXT,
    PRIMARY KEY (participant_id, device_id, assigned_on)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_device_assignments_active_participant
    ON compliance.device_assignments (participant_id)
    WHERE returned_on IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_device_assignments_active_device
    ON compliance.device_assignments (device_id)
    WHERE returned_on IS NULL;

CREATE TABLE IF NOT EXISTS compliance.daily_records (
    participant_id TEXT NOT NULL REFERENCES compliance.participants (participant_id) ON DELETE CASCADE,
    record_date    TEXT NOT NULL,
    wear_hours     DOUBLE PRECISION NOT NULL CHECK (wear_hours >= 0 AND wear_hours <= 24),
    sync_count     INTEGER NOT NULL CHECK (sync_count >= 0),
    PRIMARY KEY (participant_id, record_date)
);

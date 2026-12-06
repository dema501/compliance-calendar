CREATE SCHEMA IF NOT EXISTS compliance;

-- Pure PostgreSQL 17 RFC 9562 UUIDv7 generator (time-ordered 48-bit ms timestamp + version 7 + random).
-- Splices the 6-byte epoch-ms timestamp into gen_random_uuid() and flips version 4 (0100) -> 7 (0111).
CREATE OR REPLACE FUNCTION compliance.uuid_generate_v7()
RETURNS UUID
LANGUAGE SQL
VOLATILE
AS $$
    SELECT encode(
        set_bit(
            set_bit(
                overlay(
                    uuid_send(gen_random_uuid())
                    PLACING substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                    FROM 1 FOR 6
                ),
                52, 1
            ),
            53, 1
        ),
        'hex'
    )::uuid;
$$;

CREATE TABLE IF NOT EXISTS compliance.studies (
    id   UUID PRIMARY KEY DEFAULT compliance.uuid_generate_v7(),
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS compliance.sites (
    id       UUID PRIMARY KEY DEFAULT compliance.uuid_generate_v7(),
    study_id UUID NOT NULL REFERENCES compliance.studies (id) ON DELETE CASCADE,
    name     TEXT NOT NULL,
    UNIQUE (study_id, name)
);

CREATE TABLE IF NOT EXISTS compliance.devices (
    id        UUID PRIMARY KEY DEFAULT compliance.uuid_generate_v7(),
    serial_id TEXT NOT NULL UNIQUE,
    model     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS compliance.participants (
    id          UUID PRIMARY KEY DEFAULT compliance.uuid_generate_v7(),
    study_id    UUID NOT NULL REFERENCES compliance.studies (id) ON DELETE RESTRICT,
    site_id     UUID NOT NULL REFERENCES compliance.sites (id) ON DELETE RESTRICT,
    code        TEXT NOT NULL,
    enrolled_on TEXT NOT NULL,
    UNIQUE (study_id, code)
);

-- Tracks active and historical smartwatch assignments (supports mid-study watch swaps).
CREATE TABLE IF NOT EXISTS compliance.device_assignments (
    id             UUID PRIMARY KEY DEFAULT compliance.uuid_generate_v7(),
    participant_id UUID NOT NULL REFERENCES compliance.participants (id) ON DELETE CASCADE,
    device_id      UUID NOT NULL REFERENCES compliance.devices (id) ON DELETE RESTRICT,
    assigned_on    TEXT NOT NULL,
    returned_on    TEXT,
    UNIQUE (participant_id, device_id, assigned_on)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_device_assignments_active_participant
    ON compliance.device_assignments (participant_id)
    WHERE returned_on IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_device_assignments_active_device
    ON compliance.device_assignments (device_id)
    WHERE returned_on IS NULL;

CREATE TABLE IF NOT EXISTS compliance.daily_records (
    id             UUID PRIMARY KEY DEFAULT compliance.uuid_generate_v7(),
    participant_id UUID NOT NULL REFERENCES compliance.participants (id) ON DELETE CASCADE,
    record_date    TEXT NOT NULL,
    wear_hours     DOUBLE PRECISION NOT NULL CHECK (wear_hours >= 0 AND wear_hours <= 24),
    sync_count     INTEGER NOT NULL CHECK (sync_count >= 0),
    UNIQUE (participant_id, record_date)
);

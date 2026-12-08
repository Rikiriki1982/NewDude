-- Schema iniziale del motore di monitoraggio.

CREATE TABLE IF NOT EXISTS devices (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    address     TEXT NOT NULL,              -- IP o hostname
    kind        TEXT NOT NULL DEFAULT 'mikrotik', -- mikrotik | generic
    mac         TEXT,
    model       TEXT,
    os_version  TEXT,
    -- Credenziali per l'API RouterOS e SNMP. In produzione vanno cifrate
    -- con la chiave fornita via variabile d'ambiente (vedi README).
    api_user    TEXT,
    api_pass    TEXT,
    api_scheme  TEXT NOT NULL DEFAULT 'https', -- https | http (http solo per test)
    api_port    INT,
    snmp_community TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS devices_address_idx ON devices(address);

CREATE TABLE IF NOT EXISTS probes (
    id           BIGSERIAL PRIMARY KEY,
    device_id    BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL,   -- ping | tcp | routeros | snmp
    port         INT,             -- per tcp
    interval_s   INT NOT NULL DEFAULT 60,
    timeout_ms   INT NOT NULL DEFAULT 5000,
    enabled      BOOLEAN NOT NULL DEFAULT true,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS probes_device_idx ON probes(device_id);

-- Stato corrente di ogni sonda (una riga per sonda).
CREATE TABLE IF NOT EXISTS probe_state (
    probe_id    BIGINT PRIMARY KEY REFERENCES probes(id) ON DELETE CASCADE,
    status      TEXT NOT NULL,     -- up | down | unknown
    message     TEXT,
    checked_at  TIMESTAMPTZ NOT NULL,
    changed_at  TIMESTAMPTZ NOT NULL
);

-- Storico dei cambi di stato (base per allarmi e notifiche).
CREATE TABLE IF NOT EXISTS events (
    id          BIGSERIAL PRIMARY KEY,
    probe_id    BIGINT NOT NULL REFERENCES probes(id) ON DELETE CASCADE,
    old_status  TEXT NOT NULL,
    new_status  TEXT NOT NULL,
    message     TEXT,
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS events_at_idx ON events(at DESC);

-- Serie temporali. Con TimescaleDB diventa una hypertable compressa.
CREATE TABLE IF NOT EXISTS metrics (
    time      TIMESTAMPTZ NOT NULL,
    probe_id  BIGINT NOT NULL,
    name      TEXT NOT NULL,
    value     DOUBLE PRECISION NOT NULL
);
CREATE INDEX IF NOT EXISTS metrics_probe_time_idx ON metrics(probe_id, name, time DESC);

-- Dispositivi visti dalla scoperta automatica, non ancora aggiunti.
CREATE TABLE IF NOT EXISTS discovered (
    mac         TEXT PRIMARY KEY,
    address     TEXT,
    identity    TEXT,
    platform    TEXT,
    version     TEXT,
    board       TEXT,
    interface   TEXT,
    source      TEXT NOT NULL,     -- mndp | neighbor | scan
    last_seen   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Se TimescaleDB è disponibile, trasforma metrics in hypertable con
-- compressione dopo 7 giorni e conservazione di 1 anno.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'timescaledb') THEN
        CREATE EXTENSION IF NOT EXISTS timescaledb;
        PERFORM create_hypertable('metrics', 'time', if_not_exists => true);
        ALTER TABLE metrics SET (timescaledb.compress, timescaledb.compress_segmentby = 'probe_id, name');
        PERFORM add_compression_policy('metrics', INTERVAL '7 days', if_not_exists => true);
        PERFORM add_retention_policy('metrics', INTERVAL '365 days', if_not_exists => true);
    END IF;
END
$$;

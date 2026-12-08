-- Utenti, sessioni e mappe per l'interfaccia web.

CREATE TABLE IF NOT EXISTS users (
    id            BIGSERIAL PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'viewer', -- admin | viewer
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sessions (
    token       TEXT PRIMARY KEY,
    user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at  TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS maps (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS map_nodes (
    id          BIGSERIAL PRIMARY KEY,
    map_id      BIGINT NOT NULL REFERENCES maps(id) ON DELETE CASCADE,
    device_id   BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    x           DOUBLE PRECISION NOT NULL DEFAULT 0,
    y           DOUBLE PRECISION NOT NULL DEFAULT 0,
    UNIQUE (map_id, device_id)
);

CREATE TABLE IF NOT EXISTS map_links (
    id          BIGSERIAL PRIMARY KEY,
    map_id      BIGINT NOT NULL REFERENCES maps(id) ON DELETE CASCADE,
    node_a      BIGINT NOT NULL REFERENCES map_nodes(id) ON DELETE CASCADE,
    node_b      BIGINT NOT NULL REFERENCES map_nodes(id) ON DELETE CASCADE,
    -- Sonda e interfaccia da cui leggere il traffico del collegamento (facoltative).
    probe_id    BIGINT REFERENCES probes(id) ON DELETE SET NULL,
    iface       TEXT
);

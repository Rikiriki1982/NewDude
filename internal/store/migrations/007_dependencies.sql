-- Dipendenze tra dispositivi (il "padre" di ciascuno, a partire dal gateway)
-- e vicini visti dagli apparati (MNDP/LLDP/CDP), per confrontare mappa e rete.

ALTER TABLE devices ADD COLUMN IF NOT EXISTS parent_id BIGINT REFERENCES devices(id) ON DELETE SET NULL;
-- true = padre scelto a mano, il calcolo automatico non lo cambia.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS parent_manual BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS devices_parent_idx ON devices(parent_id);

CREATE TABLE IF NOT EXISTS neighbors (
    device_id  BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    iface      TEXT NOT NULL DEFAULT '',
    mac        TEXT NOT NULL DEFAULT '',
    address    TEXT,
    identity   TEXT,
    platform   TEXT,
    board      TEXT,
    seen_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, iface, mac)
);

-- Un dispositivo non risponde: ping o UISP giù.
CREATE OR REPLACE FUNCTION device_unreachable_raw(d BIGINT) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM probes p JOIN probe_state s ON s.probe_id = p.id
                   WHERE p.device_id = d AND p.enabled AND p.kind IN ('ping', 'uisp') AND s.status = 'down')
$$;

-- Almeno uno dei dispositivi da cui d dipende (padre, nonno, ...) non risponde.
CREATE OR REPLACE FUNCTION device_ancestor_down(d BIGINT) RETURNS boolean LANGUAGE sql STABLE AS $$
    WITH RECURSIVE up(id, depth) AS (
        SELECT parent_id, 1 FROM devices WHERE id = d AND parent_id IS NOT NULL
        UNION ALL
        SELECT dv.parent_id, up.depth + 1 FROM up JOIN devices dv ON dv.id = up.id
        WHERE dv.parent_id IS NOT NULL AND up.depth < 64)
    SELECT EXISTS (SELECT 1 FROM up WHERE device_unreachable_raw(up.id))
$$;

-- Quanti dispositivi a valle di d non rispondono.
CREATE OR REPLACE FUNCTION device_down_below(d BIGINT) RETURNS int LANGUAGE sql STABLE AS $$
    WITH RECURSIVE down(id, depth) AS (
        SELECT id, 1 FROM devices WHERE parent_id = d
        UNION ALL
        SELECT dv.id, down.depth + 1 FROM down JOIN devices dv ON dv.parent_id = down.id
        WHERE down.depth < 64)
    SELECT count(DISTINCT id)::int FROM down WHERE device_unreachable_raw(down.id)
$$;

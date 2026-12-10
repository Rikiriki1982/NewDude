-- Archivio dei dispositivi non più usati: restano nel database (con il loro
-- storico) ma non vengono più controllati e spariscono da mappe e allarmi.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS archived_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS devices_archived_idx ON devices(archived_at) WHERE archived_at IS NOT NULL;

-- Mappe e dispositivi di un'integrazione (es. UISP) eliminati a mano: la
-- sincronizzazione successiva non li ricrea. kind = 'map' | 'device'.
CREATE TABLE IF NOT EXISTS dismissed (
    integration_id BIGINT NOT NULL REFERENCES integrations(id) ON DELETE CASCADE,
    kind           TEXT NOT NULL,
    key            TEXT NOT NULL,
    name           TEXT NOT NULL DEFAULT '',
    at             TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (integration_id, kind, key)
);

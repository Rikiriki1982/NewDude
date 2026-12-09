-- Integrazioni con controller di altre marche (per ora Ubiquiti UISP).

CREATE TABLE IF NOT EXISTS integrations (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL,              -- uisp
    name        TEXT NOT NULL,
    config      JSONB NOT NULL DEFAULT '{}', -- url, token (cifrato), insecure_tls
    enabled     BOOLEAN NOT NULL DEFAULT true,
    last_sync   TIMESTAMPTZ,
    last_error  TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Dispositivi importati da un'integrazione: id nel sistema di origine.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS integration_id BIGINT REFERENCES integrations(id) ON DELETE CASCADE;
ALTER TABLE devices ADD COLUMN IF NOT EXISTS external_id TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS devices_external_idx ON devices(integration_id, external_id) WHERE integration_id IS NOT NULL;

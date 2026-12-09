-- Mappe generate automaticamente da un'integrazione (una per sito UISP)
-- e collegamenti creati in automatico (AP -> client), ricalcolati a ogni sincronizzazione.
ALTER TABLE maps ADD COLUMN IF NOT EXISTS integration_id BIGINT REFERENCES integrations(id) ON DELETE CASCADE;
ALTER TABLE maps ADD COLUMN IF NOT EXISTS external_key TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS maps_external_idx ON maps(integration_id, external_key) WHERE integration_id IS NOT NULL;
ALTER TABLE map_links ADD COLUMN IF NOT EXISTS auto BOOLEAN NOT NULL DEFAULT false;

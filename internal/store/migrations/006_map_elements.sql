-- Nodi delle mappe che non sono dispositivi: rimando a un'altra mappa
-- (sottomappa), nuvola di rete (es. un operatore) ed etichetta di testo.
ALTER TABLE map_nodes ALTER COLUMN device_id DROP NOT NULL;
ALTER TABLE map_nodes ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'device';
ALTER TABLE map_nodes ADD COLUMN IF NOT EXISTS label TEXT;
ALTER TABLE map_nodes ADD COLUMN IF NOT EXISTS target_map_id BIGINT REFERENCES maps(id) ON DELETE CASCADE;
ALTER TABLE map_nodes DROP CONSTRAINT IF EXISTS map_nodes_kind_check;
ALTER TABLE map_nodes ADD CONSTRAINT map_nodes_kind_check CHECK (
    (kind = 'device' AND device_id IS NOT NULL) OR
    (kind = 'submap' AND device_id IS NULL AND target_map_id IS NOT NULL) OR
    (kind IN ('cloud', 'label') AND device_id IS NULL)
);

-- Tipo del collegamento (es. "gigabit ethernet", "wireless"), mostrato sulla mappa.
ALTER TABLE map_links ADD COLUMN IF NOT EXISTS kind TEXT;

-- Origine degli oggetti importati da un altro programma (es. The Dude):
-- permette di ripetere l'importazione senza creare doppioni.
ALTER TABLE maps ADD COLUMN IF NOT EXISTS source TEXT;
ALTER TABLE maps ADD COLUMN IF NOT EXISTS source_key TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS maps_source_idx ON maps(source, source_key) WHERE source IS NOT NULL;
ALTER TABLE map_nodes ADD COLUMN IF NOT EXISTS source_key TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS map_nodes_source_idx ON map_nodes(map_id, source_key) WHERE source_key IS NOT NULL;
ALTER TABLE map_links ADD COLUMN IF NOT EXISTS source_key TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS map_links_source_idx ON map_links(map_id, source_key) WHERE source_key IS NOT NULL;

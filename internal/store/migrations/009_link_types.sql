-- Tipi di collegamento (tratte) per le mappe: nome, colore e tratto
-- (continuo, tratteggiato, puntinato), mostrati anche nella legenda.
CREATE TABLE IF NOT EXISTS link_types (
    id       BIGSERIAL PRIMARY KEY,
    key      TEXT UNIQUE,                 -- tipi predefiniti: fiber, ptp, ethernet, wireless, vpn
    name     TEXT NOT NULL UNIQUE,
    color    TEXT NOT NULL,               -- #rrggbb
    style    TEXT NOT NULL DEFAULT 'solid' CHECK (style IN ('solid', 'dashed', 'dotted')),
    width    INT NOT NULL DEFAULT 2 CHECK (width BETWEEN 1 AND 8),
    position INT NOT NULL DEFAULT 0
);
INSERT INTO link_types(key, name, color, style, width, position) VALUES
    ('fiber',    'Fibra',                '#f0883e', 'solid',  3, 1),
    ('ptp',      'Ponte radio PtP',      '#4fa3ff', 'dashed', 2, 2),
    ('ethernet', 'Ethernet / rame',      '#8b98a8', 'solid',  2, 3),
    ('wireless', 'Wireless AP-client',   '#3fb950', 'dotted', 2, 4),
    ('vpn',      'VPN / tunnel',         '#bc8cff', 'dashed', 2, 5)
ON CONFLICT DO NOTHING;

ALTER TABLE map_links ADD COLUMN IF NOT EXISTS type_id BIGINT REFERENCES link_types(id) ON DELETE SET NULL;
ALTER TABLE map_links ADD COLUMN IF NOT EXISTS label TEXT;

-- Collegamenti già presenti (es. importati dal Dude o automatici UISP): tipo
-- dedotto dal nome del tipo originale.
UPDATE map_links l SET type_id = t.id FROM link_types t
WHERE l.type_id IS NULL AND t.key = CASE
    WHEN l.auto THEN 'wireless'
    WHEN l.kind ILIKE '%fib%' OR l.kind ILIKE '%optic%' OR l.kind ILIKE '%sfp%' THEN 'fiber'
    WHEN l.kind ILIKE '%point%' OR l.kind ILIKE '%ptp%' OR l.kind ILIKE '%p2p%' OR l.kind ILIKE '%ponte%' THEN 'ptp'
    WHEN l.kind ILIKE '%wireless%' OR l.kind ILIKE '%wifi%' OR l.kind ILIKE '%wlan%' THEN 'wireless'
    WHEN l.kind ILIKE '%vpn%' OR l.kind ILIKE '%tunnel%' OR l.kind ILIKE '%eoip%' OR l.kind ILIKE '%l2tp%' THEN 'vpn'
    WHEN l.kind ILIKE '%ethernet%' OR l.kind ILIKE '%lan%' OR l.kind ILIKE '%rame%' THEN 'ethernet'
END;

-- Punto fisso: un punto sulla mappa (palo, armadio, giunzione) che non è un
-- dispositivo monitorato, con un nome facoltativo.
ALTER TABLE map_nodes DROP CONSTRAINT IF EXISTS map_nodes_kind_check;
ALTER TABLE map_nodes ADD CONSTRAINT map_nodes_kind_check CHECK (
    (kind = 'device' AND device_id IS NOT NULL) OR
    (kind = 'submap' AND device_id IS NULL AND target_map_id IS NOT NULL) OR
    (kind IN ('cloud', 'label', 'point') AND device_id IS NULL)
);

-- Notifiche: canali (email, Telegram), impostazioni e registro degli invii.

CREATE TABLE IF NOT EXISTS notify_channels (
    id        BIGSERIAL PRIMARY KEY,
    kind      TEXT NOT NULL,             -- email | telegram
    name      TEXT NOT NULL,
    config    JSONB NOT NULL DEFAULT '{}', -- i campi segreti sono cifrati (prefisso enc:)
    enabled   BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Un evento viene notificato una sola volta.
CREATE TABLE IF NOT EXISTS notifications (
    event_id  BIGINT PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
    sent_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    error     TEXT
);

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value JSONB NOT NULL
);
INSERT INTO settings(key, value) VALUES
    ('notify.delay_s', '60'),
    ('notify.recovery', 'true')
ON CONFLICT (key) DO NOTHING;

-- Silenziamento temporaneo delle notifiche di un dispositivo.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS muted_until TIMESTAMPTZ;

-- Riepilogo letto da UISP a ogni sincronizzazione (stato, tipo, sito, AP,
-- uptime, ...). Solo lettura: NewDude non scrive mai su UISP.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS uisp JSONB;

package uisp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// LoadConfig legge la configurazione di un'integrazione e decifra il token.
func LoadConfig(ctx context.Context, st *store.Store, id int64) (Config, error) {
	var raw []byte
	if err := st.Pool.QueryRow(ctx, `SELECT config FROM integrations WHERE id=$1`, id).Scan(&raw); err != nil {
		return Config{}, err
	}
	var m map[string]string
	json.Unmarshal(raw, &m)
	tok, err := st.Secrets.Open(m["token"])
	if err != nil {
		return Config{}, err
	}
	return Config{URL: m["url"], Token: tok, InsecureTLS: m["insecure_tls"] == "true"}, nil
}

// SyncResult riassume una sincronizzazione.
type SyncResult struct {
	Total   int `json:"total"`
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Maps    int `json:"maps"`  // mappe AP -> client generate o aggiornate
	Links   int `json:"links"` // collegamenti AP -> client
}

// Sync importa i dispositivi da UISP: crea quelli nuovi con una sonda "uisp"
// e aggiorna nome, indirizzo, modello e firmware di quelli già presenti.
// I dispositivi rimossi da UISP non vengono cancellati: la sonda li segnala.
func Sync(ctx context.Context, st *store.Store, id int64) (SyncResult, error) {
	var res SyncResult
	cfg, err := LoadConfig(ctx, st, id)
	if err == nil {
		var devs []Device
		devs, err = Devices(ctx, cfg)
		if err == nil {
			res, err = upsert(ctx, st, id, devs)
		}
	}
	var msg any
	if err != nil {
		msg = err.Error()
	}
	st.Pool.Exec(ctx, `UPDATE integrations SET last_sync=now(), last_error=$2 WHERE id=$1`, id, msg)
	return res, err
}

func upsert(ctx context.Context, st *store.Store, id int64, devs []Device) (SyncResult, error) {
	res := SyncResult{Total: len(devs)}
	tx, err := st.Pool.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx)
	// Dispositivi e mappe eliminati a mano in NewDude: non si ricreano.
	gone := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT kind || ':' || key FROM dismissed WHERE integration_id=$1`, id)
	if err != nil {
		return res, err
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return res, err
		}
		gone[k] = true
	}
	rows.Close()
	ids := map[string]int64{} // id UISP -> id NewDude
	for _, d := range devs {
		ext := d.Identification.ID
		if ext == "" || gone["device:"+ext] {
			continue
		}
		addr := d.Address()
		if addr == "" {
			addr = "-"
		}
		var devID int64
		var inserted bool
		err := tx.QueryRow(ctx, `
			INSERT INTO devices(name,address,kind,mac,model,os_version,integration_id,external_id)
			VALUES($1,$2,'uisp',NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),$6,$7)
			ON CONFLICT (integration_id, external_id) WHERE integration_id IS NOT NULL
			DO UPDATE SET name=EXCLUDED.name, address=EXCLUDED.address, mac=EXCLUDED.mac,
			              model=EXCLUDED.model, os_version=EXCLUDED.os_version
			RETURNING id, (xmax = 0)`,
			d.Name(), addr, strings.ToUpper(d.Identification.MAC), d.Model(), d.Identification.FirmwareVersion, id, ext).Scan(&devID, &inserted)
		if err != nil {
			return res, fmt.Errorf("dispositivo %s: %w", d.Name(), err)
		}
		ids[ext] = devID
		if inserted {
			res.Added++
			if _, err := tx.Exec(ctx, `INSERT INTO probes(device_id,kind,interval_s,timeout_ms) VALUES($1,'uisp',60,5000)`, devID); err != nil {
				return res, err
			}
		} else {
			res.Updated++
		}
	}
	if res.Maps, res.Links, err = buildMaps(ctx, tx, id, devs, ids, gone); err != nil {
		return res, fmt.Errorf("mappe UISP: %w", err)
	}
	return res, tx.Commit(ctx)
}

// RunSyncer sincronizza tutte le integrazioni attive a intervalli regolari.
func RunSyncer(ctx context.Context, st *store.Store, log *slog.Logger, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		rows, err := st.Pool.Query(ctx, `SELECT id FROM integrations WHERE enabled AND kind='uisp'`)
		if err == nil {
			var ids []int64
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			for _, id := range ids {
				if r, err := Sync(ctx, st, id); err != nil {
					log.Warn("sincronizzazione UISP", "integrazione", id, "err", err)
				} else if r.Added > 0 {
					log.Info("sincronizzazione UISP", "integrazione", id, "nuovi", r.Added, "totale", r.Total)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

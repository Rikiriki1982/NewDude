package uisp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"
	"github.com/jackc/pgx/v5"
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
	Maps    int `json:"maps"`    // mappe AP -> client generate o aggiornate
	Links   int `json:"links"`   // collegamenti AP -> client
	Linked  int `json:"linked"`  // dispositivi già presenti (es. dal Dude) collegati a UISP
	Pending int `json:"pending"` // in attesa di adozione in UISP
	Offline int `json:"offline"` // disconnessi secondo UISP
}

// syncDevice crea o aggiorna in NewDude un dispositivo UISP. Se non è ancora
// collegato ma esiste già un dispositivo con lo stesso MAC o IP (per esempio
// importato dal Dude) lo collega a UISP invece di crearne un doppione, senza
// cambiarne il nome. Scrive solo nel database di NewDude.
func syncDevice(ctx context.Context, tx pgx.Tx, integ int64, d Device, now time.Time, res *SyncResult) (int64, error) {
	ext := d.Identification.ID
	addr := d.Address()
	if addr == "" {
		addr = "-"
	}
	mac := strings.ToUpper(d.Identification.MAC)

	var devID int64
	var prevRaw []byte
	err := tx.QueryRow(ctx, `SELECT id, uisp FROM devices WHERE integration_id=$1 AND external_id=$2`, integ, ext).Scan(&devID, &prevRaw)
	switch {
	case err == nil:
		res.Updated++
	case errors.Is(err, pgx.ErrNoRows):
		// Già presente senza collegamento? Prima per MAC, poi per IP.
		err = tx.QueryRow(ctx, `SELECT id FROM devices
			WHERE integration_id IS NULL AND ((NULLIF($1,'') IS NOT NULL AND upper(mac)=$1) OR ($2 <> '-' AND address=$2))
			ORDER BY (NULLIF($1,'') IS NOT NULL AND upper(mac)=$1) DESC, archived_at IS NOT NULL, id LIMIT 1`, mac, addr).Scan(&devID)
		if err == nil {
			if _, err := tx.Exec(ctx, `UPDATE devices SET integration_id=$2, external_id=$3 WHERE id=$1`, devID, integ, ext); err != nil {
				return 0, err
			}
			res.Linked++
		} else if errors.Is(err, pgx.ErrNoRows) {
			if err := tx.QueryRow(ctx, `INSERT INTO devices(name,address,kind,integration_id,external_id)
				VALUES($1,$2,'uisp',$3,$4) RETURNING id`, d.Name(), addr, integ, ext).Scan(&devID); err != nil {
				return 0, err
			}
			res.Added++
		} else {
			return 0, err
		}
	default:
		return 0, err
	}

	var prev *Info
	if len(prevRaw) > 0 {
		prev = &Info{}
		if json.Unmarshal(prevRaw, prev) != nil {
			prev = nil
		}
	}
	info := d.Info(now)
	if prev != nil {
		info.PingSet = prev.PingSet
	}

	// Sonda UISP: una per dispositivo. In attesa di adozione UISP non sa se
	// il dispositivo è vivo, quindi la sonda si spegne e decide il ping; si
	// riaccende da sola quando il dispositivo viene adottato.
	if _, err := tx.Exec(ctx, `INSERT INTO probes(device_id,kind,interval_s,timeout_ms,enabled)
		SELECT $1,'uisp',60,5000,NOT $2 WHERE NOT EXISTS (SELECT 1 FROM probes WHERE device_id=$1 AND kind='uisp')`, devID, info.Pending); err != nil {
		return 0, err
	}
	if (prev == nil && info.Pending) || (prev != nil && prev.Pending != info.Pending) {
		if _, err := tx.Exec(ctx, `UPDATE probes SET enabled=NOT $2 WHERE device_id=$1 AND kind='uisp'`, devID, info.Pending); err != nil {
			return 0, err
		}
	}
	// Non più in attesa: il ping aggiunto dalla sincronizzazione si toglie,
	// lo stato torna a darlo UISP.
	if !info.Pending && info.PingSet {
		if _, err := tx.Exec(ctx, `DELETE FROM probes WHERE device_id=$1 AND kind='ping'`, devID); err != nil {
			return 0, err
		}
		info.PingSet = false
	}
	if info.Pending && !info.PingSet && addr != "-" {
		if _, err := tx.Exec(ctx, `INSERT INTO probes(device_id,kind,interval_s,timeout_ms)
			SELECT $1,'ping',60,2000 WHERE NOT EXISTS (SELECT 1 FROM probes WHERE device_id=$1 AND kind='ping')`, devID); err != nil {
			return 0, err
		}
		info.PingSet = true
	}

	raw, _ := json.Marshal(info)
	// Nome e indirizzo si aggiornano solo per i dispositivi nati da UISP:
	// quelli collegati (es. dal Dude) tengono il nome dato da te.
	_, err = tx.Exec(ctx, `UPDATE devices SET
		name       = CASE WHEN kind='uisp' THEN $2 ELSE name END,
		address    = CASE WHEN kind='uisp' THEN $3 ELSE address END,
		mac        = COALESCE(NULLIF($4,''), mac),
		model      = COALESCE(NULLIF($5,''), model),
		os_version = COALESCE(NULLIF($6,''), os_version),
		uisp       = $7
		WHERE id=$1`, devID, d.Name(), addr, mac, d.Model(), d.Identification.FirmwareVersion, raw)
	return devID, err
}

// Sync importa i dispositivi da UISP (solo letture GET verso UISP): crea quelli
// nuovi con una sonda "uisp", collega quelli già presenti con lo stesso MAC o IP
// e aggiorna modello, firmware e riepilogo UISP (stato, tipo, sito, AP, uptime).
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
	now := time.Now()
	for _, d := range devs {
		ext := d.Identification.ID
		if ext == "" || gone["device:"+ext] {
			continue
		}
		if d.Pending() {
			res.Pending++
		} else if d.Overview.Status == "disconnected" {
			res.Offline++
		}
		devID, err := syncDevice(ctx, tx, id, d, now, &res)
		if err != nil {
			return res, fmt.Errorf("dispositivo %s: %w", d.Name(), err)
		}
		ids[ext] = devID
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

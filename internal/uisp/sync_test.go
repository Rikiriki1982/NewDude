package uisp

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/Rikiriki1982/newdude/internal/store"
)

func TestPending(t *testing.T) {
	var d Device
	json.Unmarshal([]byte(`{"identification":{"id":"x","authorized":false},"overview":{"status":"unauthorized"}}`), &d)
	if !d.Pending() || d.StatusLabel() != "in attesa di adozione" {
		t.Fatalf("pending non riconosciuto: %+v", d)
	}
	// Adottato ma offline: UISP lo segna disconnected e authorized=false.
	d = Device{}
	json.Unmarshal([]byte(`{"identification":{"id":"y","authorized":false},"overview":{"status":"disconnected"}}`), &d)
	if d.Pending() || d.StatusLabel() != "disconnesso" {
		t.Fatalf("disconnesso scambiato per pending")
	}
}

// Dispositivi in attesa di adozione e collegamento a quelli già presenti.
func TestSyncPendingAndLinkDB(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL non impostata")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var integ, dudeID int64
	if err := st.Pool.QueryRow(ctx, `INSERT INTO integrations(kind,name) VALUES('uisp','test-pending') RETURNING id`).Scan(&integ); err != nil {
		t.Fatal(err)
	}
	defer st.Pool.Exec(ctx, `DELETE FROM integrations WHERE id=$1`, integ)
	// Già presente dal Dude, stesso IP del dispositivo UISP "ap9".
	if err := st.Pool.QueryRow(ctx, `INSERT INTO devices(name,address,kind) VALUES('BORNASCO AP1 (Dude)','198.51.100.9','generic') RETURNING id`).Scan(&dudeID); err != nil {
		t.Fatal(err)
	}
	defer st.Pool.Exec(ctx, `DELETE FROM devices WHERE id=$1`, dudeID)

	parse := func(js string) Device {
		var d Device
		if err := json.Unmarshal([]byte(js), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	devs := []Device{
		parse(`{"ipAddress":"198.51.100.9/24","identification":{"id":"ap9","name":"BORNASCO_AP1","mac":"68:d7:9a:a2:fb:1d","modelName":"LiteAP GPS","type":"airMax","site":{"id":"s","name":"MNET_BO_BTS1"}},"overview":{"status":"unauthorized"}}`),
		parse(`{"ipAddress":"198.51.100.10","identification":{"id":"st1","name":"Rossi","modelName":"LiteBeam 5AC","authorized":false},"overview":{"status":"unauthorized"}}`),
		parse(`{"ipAddress":"198.51.100.11","identification":{"id":"st2","name":"Bianchi"},"overview":{"status":"disconnected"}}`),
	}
	res, err := upsert(ctx, st, integ, devs)
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 || res.Linked != 1 || res.Pending != 2 || res.Offline != 1 {
		t.Fatalf("esito: %+v", res)
	}
	var name, mac string
	var site string
	st.Pool.QueryRow(ctx, `SELECT name, mac, uisp->>'site' FROM devices WHERE id=$1`, dudeID).Scan(&name, &mac, &site)
	if name != "BORNASCO AP1 (Dude)" || mac != "68:D7:9A:A2:FB:1D" || site != "MNET_BO_BTS1" {
		t.Fatalf("collegamento: nome=%q mac=%q sito=%q", name, mac, site)
	}
	probes := func(ext string) (uispOn bool, ping int) {
		st.Pool.QueryRow(ctx, `SELECT bool_or(p.enabled) FILTER (WHERE p.kind='uisp'), count(*) FILTER (WHERE p.kind='ping')
			FROM probes p JOIN devices d ON d.id=p.device_id WHERE d.integration_id=$1 AND d.external_id=$2`, integ, ext).Scan(&uispOn, &ping)
		return
	}
	if on, ping := probes("st1"); on || ping != 1 {
		t.Fatalf("in attesa: sonda uisp accesa=%v ping=%d", on, ping)
	}
	if on, ping := probes("st2"); !on || ping != 0 {
		t.Fatalf("disconnesso: sonda uisp accesa=%v ping=%d", on, ping)
	}
	// Adottato: la sonda UISP si riaccende e il ping aggiunto si toglie.
	devs[1] = parse(`{"ipAddress":"198.51.100.10","identification":{"id":"st1","name":"Rossi","authorized":true},"overview":{"status":"active"}}`)
	if res, err = upsert(ctx, st, integ, devs); err != nil || res.Added != 0 || res.Updated != 3 {
		t.Fatalf("seconda: %+v %v", res, err)
	}
	if on, ping := probes("st1"); !on || ping != 0 {
		t.Fatalf("adottato: sonda uisp accesa=%v ping=%d (il ping aggiunto va tolto)", on, ping)
	}
	// Prima segnato in attesa per errore, ora disconnesso: torna giù via UISP.
	devs[1] = parse(`{"ipAddress":"198.51.100.10","identification":{"id":"st1","name":"Rossi","authorized":false},"overview":{"status":"disconnected"}}`)
	if res, err = upsert(ctx, st, integ, devs); err != nil || res.Pending != 1 || res.Offline != 2 {
		t.Fatalf("terza: %+v %v", res, err)
	}
	if on, _ := probes("st1"); !on {
		t.Fatal("disconnesso: la sonda UISP deve restare accesa")
	}
}

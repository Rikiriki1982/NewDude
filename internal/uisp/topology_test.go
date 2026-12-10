package uisp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/Rikiriki1982/newdude/internal/store"
)

func dev(id, name, mode, site, ap string) Device {
	var d Device
	js := fmt.Sprintf(`{"ipAddress":"192.0.2.%d","identification":{"id":%q,"name":%q,"site":{"id":%q,"name":%q}},
		"overview":{"status":"active","wirelessMode":%q}}`, len(id), id, name, site, "Sito "+site, mode)
	if err := json.Unmarshal([]byte(js), &d); err != nil {
		panic(err)
	}
	if ap != "" {
		d.Attributes.APDevice = &struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}{ID: ap}
	}
	return d
}

func TestGroupTopology(t *testing.T) {
	devs := []Device{
		dev("ap1", "AP Nord", "ap-ptmp", "S1", ""),
		dev("ap2", "AP Sud", "ap-ptmp", "S1", ""),
		dev("ap3", "AP Est", "ap-ptmp", "S2", ""),
		// i client stanno in siti "cliente" diversi ma vanno sulla mappa del sito dell'AP
		dev("c1", "Rossi", "sta-ptmp", "C1", "ap1"),
		dev("c2", "Bianchi", "sta-ptmp", "C2", "ap1"),
		dev("c3", "Verdi", "sta-ptmp", "C3", "ap3"),
		dev("c4", "Orfano", "sta-ptmp", "C4", "ap-sconosciuto"),
		dev("sw", "Switch", "", "S1", ""),
	}
	ids := map[string]int64{}
	for i, d := range devs {
		ids[d.Identification.ID] = int64(i + 1)
	}
	sites := groupTopology(devs, ids)
	if len(sites) != 2 || sites[0].name != "Sito S1" || sites[1].name != "Sito S2" {
		t.Fatalf("siti: %+v", sites)
	}
	s1 := sites[0]
	if len(s1.aps) != 2 || s1.aps[0].ap.Name() != "AP Nord" || len(s1.aps[0].clients) != 2 || len(s1.aps[1].clients) != 0 {
		t.Errorf("sito 1: %+v", s1.aps)
	}
	if s1.aps[0].clients[0].Name() != "Bianchi" {
		t.Errorf("client non ordinati")
	}
	if len(sites[1].aps[0].clients) != 1 {
		t.Errorf("sito 2: %+v", sites[1].aps[0])
	}
}

// Richiede un database: TEST_DATABASE_URL=postgres://... go test ./internal/uisp/
func TestBuildMapsDB(t *testing.T) {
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
	var integ int64
	if err := st.Pool.QueryRow(ctx, `INSERT INTO integrations(kind,name) VALUES('uisp','test-topologia') RETURNING id`).Scan(&integ); err != nil {
		t.Fatal(err)
	}
	defer st.Pool.Exec(ctx, `DELETE FROM integrations WHERE id=$1`, integ)

	devs := []Device{
		dev("ap1", "AP Nord", "ap-ptmp", "S1", ""),
		dev("ap2", "AP Sud", "ap-ptmp", "S1", ""),
		dev("c1", "Rossi", "sta-ptmp", "C1", "ap1"),
		dev("c2", "Bianchi", "sta-ptmp", "C2", "ap1"),
	}
	res, err := upsert(ctx, st, integ, devs)
	if err != nil {
		t.Fatal(err)
	}
	if res.Maps != 1 || res.Links != 2 {
		t.Fatalf("prima sincronizzazione: %+v", res)
	}
	var mapID int64
	st.Pool.QueryRow(ctx, `SELECT id FROM maps WHERE integration_id=$1`, integ).Scan(&mapID)

	// L'utente sposta un client a mano.
	st.Pool.Exec(ctx, `UPDATE map_nodes SET x=12345 WHERE map_id=$1 AND device_id=(SELECT id FROM devices WHERE external_id='c1' AND integration_id=$2)`, mapID, integ)

	// c2 passa ad AP Sud: il collegamento deve cambiare, la posizione di c1 restare.
	devs[3] = dev("c2", "Bianchi", "sta-ptmp", "C2", "ap2")
	if res, err = upsert(ctx, st, integ, devs); err != nil || res.Links != 2 {
		t.Fatalf("seconda sincronizzazione: %+v %v", res, err)
	}
	var x float64
	st.Pool.QueryRow(ctx, `SELECT x FROM map_nodes n JOIN devices d ON d.id=n.device_id WHERE n.map_id=$1 AND d.external_id='c1'`, mapID).Scan(&x)
	if x != 12345 {
		t.Errorf("posizione modificata a mano persa: x=%v", x)
	}
	var apOfC2 string
	st.Pool.QueryRow(ctx, `SELECT da.external_id FROM map_links l
		JOIN map_nodes na ON na.id=l.node_a JOIN devices da ON da.id=na.device_id
		JOIN map_nodes nb ON nb.id=l.node_b JOIN devices db ON db.id=nb.device_id
		WHERE l.map_id=$1 AND db.external_id='c2'`, mapID).Scan(&apOfC2)
	if apOfC2 != "ap2" {
		t.Errorf("c2 collegato a %q, atteso ap2", apOfC2)
	}
	var nMaps, nNodes, nLinks int
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM maps WHERE integration_id=$1`, integ).Scan(&nMaps)
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM map_nodes WHERE map_id=$1`, mapID).Scan(&nNodes)
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM map_links WHERE map_id=$1`, mapID).Scan(&nLinks)
	if nMaps != 1 || nNodes != 4 || nLinks != 2 {
		t.Errorf("mappe=%d nodi=%d collegamenti=%d", nMaps, nNodes, nLinks)
	}
	var typed int
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM map_links l JOIN link_types t ON t.id=l.type_id WHERE l.map_id=$1 AND t.key='wireless'`, mapID).Scan(&typed)
	if typed != 2 {
		t.Errorf("collegamenti AP-client con tipo wireless: %d su 2", typed)
	}
}

// Mappe e dispositivi UISP eliminati a mano in NewDude non tornano alla
// sincronizzazione successiva.
func TestDismissedDB(t *testing.T) {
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
	var integ int64
	if err := st.Pool.QueryRow(ctx, `INSERT INTO integrations(kind,name) VALUES('uisp','test-eliminati') RETURNING id`).Scan(&integ); err != nil {
		t.Fatal(err)
	}
	defer st.Pool.Exec(ctx, `DELETE FROM integrations WHERE id=$1`, integ)
	devs := []Device{
		dev("ap1", "AP Nord", "ap-ptmp", "S1", ""),
		dev("c1", "Rossi", "sta-ptmp", "C1", "ap1"),
		dev("c2", "Bianchi", "sta-ptmp", "C2", "ap1"),
	}
	if _, err := upsert(ctx, st, integ, devs); err != nil {
		t.Fatal(err)
	}
	var key string
	st.Pool.QueryRow(ctx, `SELECT external_key FROM maps WHERE integration_id=$1`, integ).Scan(&key)
	// Come fanno le API: si ricorda e si elimina.
	st.Pool.Exec(ctx, `INSERT INTO dismissed(integration_id,kind,key) VALUES($1,'map',$2),($1,'device','c2')`, integ, key)
	st.Pool.Exec(ctx, `DELETE FROM maps WHERE integration_id=$1`, integ)
	st.Pool.Exec(ctx, `DELETE FROM devices WHERE integration_id=$1 AND external_id='c2'`, integ)

	res, err := upsert(ctx, st, integ, devs)
	if err != nil {
		t.Fatal(err)
	}
	var nMaps, nDev int
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM maps WHERE integration_id=$1`, integ).Scan(&nMaps)
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE integration_id=$1`, integ).Scan(&nDev)
	if nMaps != 0 || nDev != 2 || res.Added != 0 {
		t.Fatalf("ricreati: mappe=%d dispositivi=%d %+v", nMaps, nDev, res)
	}

	// Ripristinata la mappa, torna.
	st.Pool.Exec(ctx, `DELETE FROM dismissed WHERE integration_id=$1 AND kind='map'`, integ)
	if _, err := upsert(ctx, st, integ, devs); err != nil {
		t.Fatal(err)
	}
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM maps WHERE integration_id=$1`, integ).Scan(&nMaps)
	if nMaps != 1 {
		t.Fatalf("mappa ripristinata non ricreata: %d", nMaps)
	}
}

package api

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/Rikiriki1982/newdude/internal/dude"
	"github.com/Rikiriki1982/newdude/internal/store"
)

func testDude() *dude.Database {
	return &dude.Database{
		Devices: []dude.Device{
			{ID: 10, Name: "GW", Addresses: []string{"198.51.100.10"}, MikroTik: true},
			{ID: 11, Name: "AP", Addresses: []string{"198.51.100.11"}},
			{ID: 12, Name: "Già presente", Addresses: []string{"198.51.100.12"}},
			{ID: 13, Name: "Doppione", Addresses: []string{"198.51.100.10"}},
			{ID: 14, Name: "Senza IP"},
		},
		Maps: []dude.Map{{ID: 1, Name: "zz-test Backbone"}, {ID: 2, Name: "zz-test Sede"}},
		Elements: []dude.Element{
			{ID: 100, MapID: 2, Kind: dude.ElemDevice, Target: 10, X: 10, Y: 20},
			{ID: 101, MapID: 2, Kind: dude.ElemDevice, Target: 11, X: 200, Y: 20},
			{ID: 102, MapID: 2, Kind: dude.ElemDevice, Target: 12, X: 400, Y: 20},
			{ID: 103, MapID: 2, Kind: dude.ElemCloud, Text: "EOLO", X: 100, Y: 0},
			{ID: 104, MapID: 2, Kind: dude.ElemLabel, Text: "Armadio", X: 0, Y: 0},
			{ID: 105, MapID: 2, Kind: dude.ElemDevice, Target: 14, X: 0, Y: 300},
			{ID: 200, MapID: 1, Kind: dude.ElemSubmap, Target: 2, X: 5, Y: 5},
			{ID: 201, MapID: 1, Kind: dude.ElemCloud, Text: "MIX", X: 300, Y: 5},
		},
		Links: []dude.Link{
			{ID: 110, MapID: 2, A: 100, B: 101, Type: "gigabit ethernet"},
			{ID: 111, MapID: 2, A: 100, B: 103},
			{ID: 112, MapID: 2, A: 100, B: 105}, // il dispositivo senza IP non c'è
			{ID: 210, MapID: 1, A: 200, B: 201, Type: "point to point"},
		},
		Skipped: map[string]int{},
	}
}

// Richiede un database: TEST_DATABASE_URL=postgres://... go test ./internal/api/
func TestImportDudeDB(t *testing.T) {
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
	clean := func() {
		st.Pool.Exec(ctx, `DELETE FROM maps WHERE name LIKE 'zz-test %'`)
		st.Pool.Exec(ctx, `DELETE FROM devices WHERE address LIKE '198.51.100.%'`)
	}
	clean()
	defer clean()
	if _, err := st.Pool.Exec(ctx, `INSERT INTO devices(name,address,kind) VALUES('esistente UISP','198.51.100.12','uisp')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	p, err := planDude(ctx, st.Pool, testDude())
	if err != nil {
		t.Fatal(err)
	}
	c := p.Counts
	if c["dispositivi nuovo"] != 2 || c["dispositivi esistente"] != 1 || c["dispositivi ripetuto"] != 1 ||
		c["dispositivi senza indirizzo"] != 1 || c["mappe nuove"] != 2 {
		t.Fatalf("anteprima: %v", c)
	}

	in := dudeApplyIn{APIUser: "newdude", APIPass: "pw", SNMPCommunity: "public"}
	out, err := s.importDude(ctx, testDude(), in)
	if err != nil {
		t.Fatal(err)
	}
	if out["dispositivi creati"] != 2 || out["mappe create"] != 2 || out["nodi creati"] != 7 ||
		out["collegamenti creati"] != 3 || out["nodi senza dispositivo"] != 1 || out["collegamenti scartati"] != 1 {
		t.Fatalf("importazione: %v", out)
	}

	probes := func(addr string) string {
		var k string
		st.Pool.QueryRow(ctx, `SELECT string_agg(p.kind, ',' ORDER BY p.kind) FROM probes p JOIN devices d ON d.id=p.device_id
			WHERE d.address=$1`, addr).Scan(&k)
		return k
	}
	if k := probes("198.51.100.10"); k != "ping,routeros" {
		t.Errorf("sonde del MikroTik = %q", k)
	}
	if k := probes("198.51.100.11"); k != "ping,snmp" {
		t.Errorf("sonde dell'apparato generico = %q", k)
	}
	var n int
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE address LIKE '198.51.100.%'`).Scan(&n)
	if n != 3 {
		t.Fatalf("dispositivi in NewDude: %d", n)
	}

	// La sottomappa della Backbone rimanda alla mappa Sede e ne riporta lo stato.
	var sede, backbone int64
	st.Pool.QueryRow(ctx, `SELECT id FROM maps WHERE name='zz-test Sede'`).Scan(&sede)
	st.Pool.QueryRow(ctx, `SELECT id FROM maps WHERE name='zz-test Backbone'`).Scan(&backbone)
	var target int64
	st.Pool.QueryRow(ctx, `SELECT target_map_id FROM map_nodes WHERE map_id=$1 AND kind='submap'`, backbone).Scan(&target)
	if target != sede {
		t.Fatalf("sottomappa verso %d, attesa %d", target, sede)
	}

	// Ripetere l'importazione non crea doppioni e non sposta i nodi.
	st.Pool.Exec(ctx, `UPDATE map_nodes SET x=999 WHERE map_id=$1 AND kind='cloud'`, sede)
	out, err = s.importDude(ctx, testDude(), in)
	if err != nil {
		t.Fatal(err)
	}
	if out["dispositivi creati"] != 0 || out["mappe create"] != 0 || out["nodi creati"] != 0 || out["collegamenti creati"] != 0 ||
		out["mappe già presenti"] != 2 {
		t.Fatalf("seconda importazione: %v", out)
	}
	var x float64
	st.Pool.QueryRow(ctx, `SELECT x FROM map_nodes WHERE map_id=$1 AND kind='cloud'`, sede).Scan(&x)
	if x != 999 {
		t.Fatalf("la posizione spostata a mano è cambiata: %v", x)
	}
}

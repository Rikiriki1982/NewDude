package api

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"
	"testing"

	"github.com/Rikiriki1982/newdude/internal/store"
)

func dev(id int64) *topoNode {
	return &topoNode{ID: "d" + strconv.FormatInt(id, 10), Kind: "device", DeviceID: &id}
}

// Vigevano GW (1) -> ponte M (2) -> ponte S (3) -> GW Garlasco (4) -> AP (5).
// Esiste anche una scorciatoia attraverso il sito Garlasco (unione "hub"):
// il padre deve seguire il ponte vero.
func TestDeviceParents(t *testing.T) {
	site := &topoNode{ID: "m40", Kind: "site"}
	nodes := []*topoNode{dev(1), dev(2), dev(3), dev(4), dev(5), dev(6), site}
	ptp := "point to point"
	edges := []topoEdge{
		{A: "d1", B: "d2"},
		{A: "d2", B: "d3", Kind: &ptp},
		{A: "d3", B: "d4"},
		{A: "d4", B: "d5"},
		{A: "d1", B: "m40", Hub: true},
		{A: "d4", B: "m40", Hub: true},
		// 6 è raggiungibile solo dal sito: il padre è il dispositivo prima del sito.
		{A: "d6", B: "m40", Hub: true},
	}
	got := deviceParents("d1", nodes, edges)
	want := map[int64]int64{2: 1, 3: 2, 4: 3, 5: 4, 6: 1}
	for c, p := range want {
		if got[c] != p {
			t.Errorf("padre di %d = %d, atteso %d (tutti: %v)", c, got[c], p, got)
		}
	}
	if _, ok := got[1]; ok {
		t.Error("il gateway non deve avere un padre")
	}
}

// Prova di guasto: cade il ponte (M non risponde). Dietro: S, GW Garlasco e
// l'AP risultano "irraggiungibili", non "giù", e non danno allarmi propri.
func TestUnreachableDB(t *testing.T) {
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
	clean := func() { st.Pool.Exec(ctx, `DELETE FROM devices WHERE address LIKE '203.0.113.%'`) }
	clean()
	defer clean()
	_ = &Server{st: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	names := []string{"GW", "M", "S", "GW2", "AP"}
	ids := make([]int64, len(names))
	probes := make([]int64, len(names))
	for i, n := range names {
		var parent any
		if i > 0 {
			parent = ids[i-1]
		}
		if err := st.Pool.QueryRow(ctx, `INSERT INTO devices(name,address,kind,parent_id) VALUES($1,$2,'generic',$3) RETURNING id`,
			"zz "+n, "203.0.113."+strconv.Itoa(i+1), parent).Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
		if err := st.Pool.QueryRow(ctx, `INSERT INTO probes(device_id,kind) VALUES($1,'ping') RETURNING id`, ids[i]).Scan(&probes[i]); err != nil {
			t.Fatal(err)
		}
		status := "up"
		if i >= 1 { // M e tutto ciò che sta dietro non rispondono
			status = "down"
		}
		st.Pool.Exec(ctx, `INSERT INTO probe_state(probe_id,status,checked_at,changed_at) VALUES($1,$2,now(),now() - interval '5 minutes')`, probes[i], status)
		st.Pool.Exec(ctx, `INSERT INTO events(probe_id,old_status,new_status,at) VALUES($1,'up',$2,now() - interval '5 minutes')`, probes[i], status)
	}
	st.Pool.Exec(ctx, `UPDATE probe_state SET changed_at=e.at FROM events e WHERE e.probe_id=probe_state.probe_id AND probe_state.probe_id = ANY($1)`, probes)

	got := map[int64]string{}
	rows, err := st.Pool.Query(ctx, deviceStatusSQL)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		var s string
		rows.Scan(&id, &s)
		got[id] = s
	}
	rows.Close()
	want := []string{"up", "down", "unreachable", "unreachable", "unreachable"}
	for i, w := range want {
		if got[ids[i]] != w {
			t.Errorf("%s: stato %q, atteso %q", names[i], got[ids[i]], w)
		}
	}

	// Allarmi: solo M (il guasto vero), con 3 dispositivi a valle.
	var alarms []string
	var below int
	rows, err = st.Pool.Query(ctx, `SELECT d.name, device_down_below(d.id) FROM events e JOIN probes p ON p.id=e.probe_id
		JOIN devices d ON d.id=p.device_id
		WHERE e.new_status='down' AND d.id = ANY($1) AND NOT device_ancestor_down(d.id)`, ids)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		rows.Scan(&n, &below)
		alarms = append(alarms, n)
	}
	rows.Close()
	if len(alarms) != 1 || alarms[0] != "zz M" || below != 3 {
		t.Fatalf("allarmi %v (a valle %d), atteso solo zz M con 3 a valle", alarms, below)
	}

	// Il ponte torna su: S, GW2 e AP tornano "giù" (non c'è più un guasto a monte)
	// finché non rispondono anche loro.
	st.Pool.Exec(ctx, `UPDATE probe_state SET status='up' WHERE probe_id=$1`, probes[1])
	var s string
	st.Pool.QueryRow(ctx, `SELECT status FROM (`+deviceStatusSQL+`) x(id,status) WHERE id=$1`, ids[2]).Scan(&s)
	if s != "down" {
		t.Fatalf("S dopo il ritorno del ponte: %q", s)
	}
}

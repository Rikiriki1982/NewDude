package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// Archivio: un dispositivo archiviato non viene più controllato, sparisce
// dalle mappe (con i suoi collegamenti) e torna ripristinandolo.
func TestArchiveDB(t *testing.T) {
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
		st.Pool.Exec(ctx, `DELETE FROM maps WHERE name LIKE 'test-archivio%'`)
		st.Pool.Exec(ctx, `DELETE FROM devices WHERE address LIKE '203.0.113.%'`)
	}
	clean()
	defer clean()
	s := &Server{st: st, log: slog.New(slog.NewTextHandler(io.Discard, nil)), parentsKick: make(chan struct{}, 1)}

	var a, b, mapID, na, nb int64
	st.Pool.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('arch-a','203.0.113.1') RETURNING id`).Scan(&a)
	st.Pool.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('arch-b','203.0.113.2') RETURNING id`).Scan(&b)
	var pa int64
	st.Pool.QueryRow(ctx, `INSERT INTO probes(device_id,kind) VALUES($1,'ping') RETURNING id`, a).Scan(&pa)
	st.Pool.Exec(ctx, `INSERT INTO probe_state(probe_id,status,checked_at,changed_at) VALUES($1,'down',now(),now()-interval '3 hours')`, pa)
	st.Pool.QueryRow(ctx, `INSERT INTO maps(name) VALUES('test-archivio') RETURNING id`).Scan(&mapID)
	st.Pool.QueryRow(ctx, `INSERT INTO map_nodes(map_id,device_id) VALUES($1,$2) RETURNING id`, mapID, a).Scan(&na)
	st.Pool.QueryRow(ctx, `INSERT INTO map_nodes(map_id,device_id) VALUES($1,$2) RETURNING id`, mapID, b).Scan(&nb)
	st.Pool.Exec(ctx, `INSERT INTO map_links(map_id,node_a,node_b) VALUES($1,$2,$3)`, mapID, na, nb)

	call := func(h func(w *httptest.ResponseRecorder), want int) []byte {
		w := httptest.NewRecorder()
		h(w)
		if w.Code != want {
			t.Fatalf("stato %d: %s", w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	list := func(q string) []device {
		var out []device
		json.Unmarshal(call(func(w *httptest.ResponseRecorder) {
			s.listDevices(w, httptest.NewRequest("GET", "/api/devices"+q, nil))
		}, 200), &out)
		return out
	}
	getMap := func() (nodes, links int) {
		var m struct {
			Nodes []mapNode `json:"nodes"`
			Links []mapLink `json:"links"`
		}
		r := httptest.NewRequest("GET", "/api/maps/x", nil)
		r.SetPathValue("id", strconv.FormatInt(mapID, 10))
		json.Unmarshal(call(func(w *httptest.ResponseRecorder) { s.getMap(w, r) }, 200), &m)
		return len(m.Nodes), len(m.Links)
	}
	find := func(ds []device, id int64) *device {
		for i := range ds {
			if ds[i].ID == id {
				return &ds[i]
			}
		}
		return nil
	}

	// "Giù da": circa 3 ore.
	d := find(list(""), a)
	if d == nil || d.DownSince == nil || d.Status != "down" {
		t.Fatalf("giù da mancante: %+v", d)
	}
	if len(d.Maps) != 1 {
		t.Errorf("mappe del dispositivo: %+v", d.Maps)
	}
	bulk := func(action string, ids ...int64) {
		body, _ := json.Marshal(map[string]any{"ids": ids, "action": action})
		call(func(w *httptest.ResponseRecorder) {
			s.bulkDevices(w, httptest.NewRequest("POST", "/api/devices/bulk", strings.NewReader(string(body))))
		}, 200)
	}
	bulk("archive", a)
	if find(list(""), a) != nil || find(list("?archived=1"), a) == nil {
		t.Fatal("archiviato ancora tra quelli in uso")
	}
	if n, l := getMap(); n != 1 || l != 0 {
		t.Errorf("mappa con archiviato: nodi=%d collegamenti=%d", n, l)
	}
	probes, err := st.LoadProbes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range probes {
		if p.DeviceID == a {
			t.Error("le sonde di un archiviato vengono ancora controllate")
		}
	}
	bulk("restore", a)
	if n, l := getMap(); n != 2 || l != 1 {
		t.Errorf("dopo il ripristino: nodi=%d collegamenti=%d", n, l)
	}

	// Eliminazione mappe: i dispositivi restano.
	body, _ := json.Marshal(map[string]any{"ids": []int64{mapID}})
	call(func(w *httptest.ResponseRecorder) {
		s.deleteMaps(w, httptest.NewRequest("POST", "/api/maps/delete", strings.NewReader(string(body))))
	}, 200)
	var nm, nd int
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM maps WHERE id=$1`, mapID).Scan(&nm)
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE id IN ($1,$2)`, a, b).Scan(&nd)
	if nm != 0 || nd != 2 {
		t.Errorf("dopo eliminazione mappa: mappe=%d dispositivi=%d", nm, nd)
	}

	bulk("delete", a, b)
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE id IN ($1,$2)`, a, b).Scan(&nd)
	if nd != 0 {
		t.Errorf("dispositivi non eliminati: %d", nd)
	}
}

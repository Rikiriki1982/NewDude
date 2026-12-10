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

// Punti fissi e tipi di collegamento: un punto si aggiunge senza
// dispositivo, un collegamento prende tipo e nota e li cambia.
func TestLinkTypesDB(t *testing.T) {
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
	st.Pool.Exec(ctx, `DELETE FROM maps WHERE name='test-tratte'`)
	defer st.Pool.Exec(ctx, `DELETE FROM maps WHERE name='test-tratte'`)
	s := &Server{st: st, log: slog.New(slog.NewTextHandler(io.Discard, nil)), parentsKick: make(chan struct{}, 1)}

	var mapID int64
	st.Pool.QueryRow(ctx, `INSERT INTO maps(name) VALUES('test-tratte') RETURNING id`).Scan(&mapID)
	mid := strconv.FormatInt(mapID, 10)
	do := func(h func(*httptest.ResponseRecorder, *httptest.ResponseRecorder), want int) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h(w, w)
		if w.Code != want {
			t.Fatalf("stato %d (atteso %d): %s", w.Code, want, w.Body)
		}
		return w
	}
	addPoint := func(label string) int64 {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"kind":"point","label":"`+label+`","x":1,"y":2}`))
		r.SetPathValue("id", mid)
		w := do(func(w, _ *httptest.ResponseRecorder) { s.addNode(w, r) }, 201)
		var out map[string]int64
		json.Unmarshal(w.Body.Bytes(), &out)
		return out["id"]
	}
	a, b := addPoint("Palo 1"), addPoint("")

	var types []linkType
	w := do(func(w, _ *httptest.ResponseRecorder) { s.listLinkTypes(w, httptest.NewRequest("GET", "/", nil)) }, 200)
	json.Unmarshal(w.Body.Bytes(), &types)
	var fiber, ptp int64
	for _, x := range types {
		if x.Key != nil && *x.Key == "fiber" {
			fiber = x.ID
		}
		if x.Key != nil && *x.Key == "ptp" {
			ptp = x.ID
		}
	}
	if fiber == 0 || ptp == 0 {
		t.Fatalf("tipi predefiniti mancanti: %+v", types)
	}

	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"node_a":`+itoa(a)+`,"node_b":`+itoa(b)+`,"type_id":`+itoa(fiber)+`,"label":"  12 fibre "}`))
	r.SetPathValue("id", mid)
	w = do(func(w, _ *httptest.ResponseRecorder) { s.addLink(w, r) }, 201)
	var out map[string]int64
	json.Unmarshal(w.Body.Bytes(), &out)

	r = httptest.NewRequest("PUT", "/", strings.NewReader(`{"type_id":`+itoa(ptp)+`,"label":"5 GHz"}`))
	r.SetPathValue("id", mid)
	r.SetPathValue("link", itoa(out["id"]))
	do(func(w, _ *httptest.ResponseRecorder) { s.updateLink(w, r) }, 204)

	links, err := s.links(ctx, mapID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].TypeID == nil || *links[0].TypeID != ptp || links[0].Label == nil || *links[0].Label != "5 GHz" {
		t.Fatalf("collegamento: %+v", links)
	}

	// Colore non valido rifiutato.
	r = httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"x","color":"red","style":"solid"}`))
	do(func(w, _ *httptest.ResponseRecorder) { s.saveLinkType(w, r) }, 400)
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

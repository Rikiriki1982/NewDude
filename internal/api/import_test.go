package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Rikiriki1982/newdude/internal/store"
)

func TestParseImportHeaderSemicolon(t *testing.T) {
	// Excel italiano: punto e virgola, BOM, colonne in italiano, colonna extra "sede".
	csv := "\ufeffNome;Indirizzo IP;Sede;Utente\r\nRouter Milano;10.0.10.1;Milano;\r\nAP Roma;192.168.1.2;Roma;admin\r\n;;;\r\n"
	rows, err := parseImport(importIn{CSV: csv, APIUser: "newdude", APIPass: "segreta"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("righe = %d, attese 2", len(rows))
	}
	if rows[0].Name != "Router Milano" || rows[0].Address != "10.0.10.1" || rows[0].APIUser != "newdude" || !rows[0].HasPass {
		t.Errorf("riga 1 = %+v", rows[0])
	}
	if rows[1].APIUser != "admin" || rows[1].Line != 3 {
		t.Errorf("riga 2 = %+v", rows[1])
	}
	if rows[0].Kind != "mikrotik" || rows[0].in.APIScheme != "https" || !rows[0].in.DefaultProbes {
		t.Errorf("valori predefiniti sbagliati: %+v", rows[0].in)
	}
}

func TestParseImportNoHeader(t *testing.T) {
	rows, err := parseImport(importIn{CSV: "gw,192.168.169.1\n10.0.10.5\nsw,10.0.10.6,generico,,,public\nx,1.2.3.4,boh\n"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("righe = %d", len(rows))
	}
	if rows[0].Name != "gw" || rows[0].Address != "192.168.169.1" || rows[0].Result != "nuovo" {
		t.Errorf("riga 1 = %+v", rows[0])
	}
	if rows[1].Name != "10.0.10.5" || rows[1].Address != "10.0.10.5" {
		t.Errorf("riga con solo IP = %+v", rows[1])
	}
	// Senza intestazione contano solo nome e indirizzo; le altre colonne sono ignorate.
	if rows[2].Kind != "mikrotik" || rows[2].HasSNMP {
		t.Errorf("riga 3 = %+v", rows[2])
	}
	if rows[3].Result != "nuovo" {
		t.Errorf("riga 4 = %+v", rows[3])
	}
}

func TestParseImportErrors(t *testing.T) {
	if _, err := parseImport(importIn{CSV: "  \n"}); err == nil {
		t.Error("elenco vuoto accettato")
	}
	if _, err := parseImport(importIn{CSV: "nome,sede\nA,Roma\n"}); err == nil {
		t.Error("intestazione senza indirizzo accettata")
	}
	rows, err := parseImport(importIn{CSV: "nome,ip,tipo,porta\nA,1.1.1.1,stampante,\nB,2.2.2.2,,99999\nC,3.3.3.3/24,,\n"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Result != "errore" {
			t.Errorf("riga %d accettata: %+v", r.Line, r)
		}
	}
}

// Richiede un database: TEST_DATABASE_URL=postgres://... go test ./internal/api/
func TestImportDevicesDB(t *testing.T) {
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
	st.Pool.Exec(ctx, `DELETE FROM devices WHERE address LIKE '198.51.100.%'`)
	defer st.Pool.Exec(ctx, `DELETE FROM devices WHERE address LIKE '198.51.100.%'`)
	if _, err := st.Pool.Exec(ctx, `INSERT INTO devices(name,address,kind) VALUES('esistente','198.51.100.1','mikrotik')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	run := func(dry bool) map[string]any {
		body, _ := json.Marshal(importIn{
			CSV:     "nome;ip\nuno;198.51.100.1\ndue;198.51.100.2\ntre;198.51.100.3\ndue bis;198.51.100.2\n",
			APIUser: "newdude", APIPass: "pw", SNMPCommunity: "public", DryRun: dry,
		})
		w := httptest.NewRecorder()
		s.importDevices(w, httptest.NewRequest("POST", "/api/devices/import", strings.NewReader(string(body))))
		if w.Code != 200 {
			t.Fatalf("stato %d: %s", w.Code, w.Body)
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}

	out := run(true)
	c := out["counts"].(map[string]any)
	if c["nuovo"] != 2.0 || c["duplicato"] != 2.0 {
		t.Fatalf("anteprima: %v", c)
	}
	var n int
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE address LIKE '198.51.100.%'`).Scan(&n)
	if n != 1 {
		t.Fatalf("l'anteprima ha scritto nel database: %d dispositivi", n)
	}

	out = run(false)
	c = out["counts"].(map[string]any)
	if c["creato"] != 2.0 || c["duplicato"] != 2.0 {
		t.Fatalf("importazione: %v", c)
	}
	var kinds string
	st.Pool.QueryRow(ctx, `SELECT string_agg(p.kind, ',' ORDER BY p.kind) FROM probes p JOIN devices d ON d.id=p.device_id
		WHERE d.address='198.51.100.2'`).Scan(&kinds)
	if kinds != "ping,routeros,snmp" {
		t.Errorf("sonde create = %q", kinds)
	}
}

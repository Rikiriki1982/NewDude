package api

import (
	"encoding/csv"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// Importazione di dispositivi da un elenco CSV (anche esportato da Excel).
//
// Formato accettato:
//   - separatore virgola, punto e virgola o tabulazione (rilevato da solo);
//   - riga di intestazione facoltativa con nomi di colonna in italiano o inglese
//     (nome/name, indirizzo/ip/address, tipo/kind, utente/api_user,
//     password/api_pass, community/snmp_community, protocollo/api_scheme,
//     porta/api_port); le colonne sconosciute (es. "sede") sono ignorate;
//   - senza intestazione: prima colonna nome, seconda indirizzo; con una sola
//     colonna l'indirizzo fa anche da nome.

type importIn struct {
	CSV           string `json:"csv"`
	Kind          string `json:"kind"`           // tipo predefinito: mikrotik o generic
	APIUser       string `json:"api_user"`       // credenziali comuni, usate se la riga non le ha
	APIPass       string `json:"api_pass"`
	APIScheme     string `json:"api_scheme"`
	SNMPCommunity string `json:"snmp_community"`
	DryRun        bool   `json:"dry_run"`
}

type importRow struct {
	Line    int    `json:"line"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Kind    string `json:"kind"`
	APIUser string `json:"api_user"`
	HasPass bool   `json:"has_pass"`
	HasSNMP bool   `json:"has_snmp"`
	Result  string `json:"result"` // nuovo, creato, duplicato, errore
	Error   string `json:"error,omitempty"`
	ID      int64  `json:"id,omitempty"`

	in deviceIn
}

var importAliases = map[string]string{
	"nome": "name", "name": "name", "nome dispositivo": "name", "hostname": "name", "identity": "name",
	"indirizzo": "address", "ip": "address", "indirizzo ip": "address", "address": "address", "host": "address",
	"tipo": "kind", "kind": "kind", "type": "kind",
	"utente": "api_user", "utente api": "api_user", "user": "api_user", "username": "api_user", "api_user": "api_user",
	"password": "api_pass", "password api": "api_pass", "pass": "api_pass", "api_pass": "api_pass",
	"community": "snmp_community", "community snmp": "snmp_community", "snmp": "snmp_community", "snmp_community": "snmp_community",
	"protocollo": "api_scheme", "scheme": "api_scheme", "api_scheme": "api_scheme",
	"porta": "api_port", "porta api": "api_port", "port": "api_port", "api_port": "api_port",
}

func detectSep(text string) rune {
	first, _, _ := strings.Cut(text, "\n")
	best, n := ',', strings.Count(first, ",")
	for _, c := range []rune{';', '\t'} {
		if k := strings.Count(first, string(c)); k > n {
			best, n = c, k
		}
	}
	return best
}

func normKind(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "mikrotik", "routeros", "mt":
		return "mikrotik", true
	case "generic", "generico", "altro", "snmp":
		return "generic", true
	}
	return "", false
}

// parseImport legge il CSV e restituisce le righe pronte da inserire,
// già validate e con le credenziali comuni applicate.
func parseImport(in importIn) ([]importRow, error) {
	text := strings.TrimPrefix(strings.ReplaceAll(in.CSV, "\r\n", "\n"), "\ufeff")
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("l'elenco è vuoto")
	}
	rd := csv.NewReader(strings.NewReader(text))
	rd.Comma = detectSep(text)
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	recs, err := rd.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV non valido: %v", err)
	}
	defKind, ok := normKind(in.Kind)
	if !ok {
		return nil, fmt.Errorf("tipo predefinito non valido")
	}

	// Intestazione: la riconosciamo se almeno una colonna è un nome noto
	// e nessuna cella sembra un indirizzo IP.
	cols := map[string]int{"name": 0, "address": 1}
	start := 0
	if len(recs) > 0 {
		hdr := map[string]int{}
		isIP := false
		for i, c := range recs[0] {
			c = strings.ToLower(strings.TrimSpace(c))
			if net.ParseIP(c) != nil {
				isIP = true
			}
			if k, ok := importAliases[c]; ok {
				if _, dup := hdr[k]; !dup {
					hdr[k] = i
				}
			}
		}
		if len(hdr) > 0 && !isIP {
			if _, ok := hdr["address"]; !ok {
				return nil, fmt.Errorf("nell'intestazione manca la colonna dell'indirizzo (\"indirizzo\" o \"ip\")")
			}
			cols, start = hdr, 1
		}
	}

	get := func(rec []string, k string) string {
		i, ok := cols[k]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}

	var out []importRow
	for n, rec := range recs[start:] {
		line := n + start + 1
		empty := true
		for _, c := range rec {
			if strings.TrimSpace(c) != "" {
				empty = false
			}
		}
		if empty {
			continue
		}
		r := importRow{Line: line, Result: "nuovo"}
		r.Name, r.Address = get(rec, "name"), get(rec, "address")
		if len(rec) == 1 && start == 0 {
			r.Address = strings.TrimSpace(rec[0])
		}
		if r.Name == "" {
			r.Name = r.Address
		}
		kind := defKind
		if v := get(rec, "kind"); v != "" {
			if kind, ok = normKind(v); !ok {
				r.Result, r.Error = "errore", fmt.Sprintf("tipo %q non valido (usa mikrotik o generico)", v)
				kind = defKind
			}
		}
		r.Kind = kind
		user := firstNonEmpty(get(rec, "api_user"), in.APIUser)
		pass := firstNonEmpty(get(rec, "api_pass"), in.APIPass)
		comm := firstNonEmpty(get(rec, "snmp_community"), in.SNMPCommunity)
		scheme := strings.ToLower(firstNonEmpty(get(rec, "api_scheme"), in.APIScheme))
		di := deviceIn{Name: r.Name, Address: r.Address, Kind: kind, APIScheme: scheme, DefaultProbes: true}
		if kind == "mikrotik" && user != "" {
			di.APIUser, di.APIPass = &user, &pass
		}
		if comm != "" {
			di.SNMPCommunity = &comm
		}
		if v := get(rec, "api_port"); v != "" {
			p, err := strconv.Atoi(v)
			if err != nil || p < 1 || p > 65535 {
				r.Result, r.Error = "errore", fmt.Sprintf("porta %q non valida", v)
			} else {
				di.APIPort = &p
			}
		}
		if r.Error == "" {
			if msg := di.validate(); msg != "" {
				r.Result, r.Error = "errore", msg
			} else if strings.ContainsAny(di.Address, " /") {
				r.Result, r.Error = "errore", "indirizzo non valido"
			}
		}
		r.Name, r.Address = di.Name, di.Address
		r.APIUser = deref(di.APIUser)
		r.HasPass = di.APIPass != nil && *di.APIPass != ""
		r.HasSNMP = di.SNMPCommunity != nil
		r.in = di
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nessuna riga da importare")
	}
	if len(out) > 5000 {
		return nil, fmt.Errorf("troppe righe (massimo 5000 per volta)")
	}
	return out, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *Server) importDevices(w http.ResponseWriter, r *http.Request) {
	var in importIn
	if !decode(w, r, &in) {
		return
	}
	rows, err := parseImport(in)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}

	// Duplicati: indirizzi già presenti in NewDude o ripetuti nell'elenco.
	existing := map[string]bool{}
	dbRows, err := s.st.Pool.Query(r.Context(), `SELECT lower(address) FROM devices`)
	if err != nil {
		s.internal(w, err)
		return
	}
	for dbRows.Next() {
		var a string
		if err := dbRows.Scan(&a); err != nil {
			dbRows.Close()
			s.internal(w, err)
			return
		}
		existing[a] = true
	}
	dbRows.Close()
	seen := map[string]int{}
	for i := range rows {
		if rows[i].Result != "nuovo" {
			continue
		}
		a := strings.ToLower(rows[i].Address)
		if existing[a] {
			rows[i].Result, rows[i].Error = "duplicato", "già presente in NewDude"
		} else if l, ok := seen[a]; ok {
			rows[i].Result, rows[i].Error = "duplicato", fmt.Sprintf("ripetuto (riga %d)", l)
		} else {
			seen[a] = rows[i].Line
		}
	}

	if !in.DryRun {
		tx, err := s.st.Pool.Begin(r.Context())
		if err != nil {
			s.internal(w, err)
			return
		}
		defer tx.Rollback(r.Context())
		for i := range rows {
			if rows[i].Result != "nuovo" {
				continue
			}
			id, err := s.insertDevice(r.Context(), tx, rows[i].in)
			if err != nil {
				s.internal(w, err)
				return
			}
			rows[i].Result, rows[i].ID = "creato", id
		}
		if err := tx.Commit(r.Context()); err != nil {
			s.internal(w, err)
			return
		}
	}

	counts := map[string]int{}
	for _, r := range rows {
		counts[r.Result]++
	}
	reply(w, map[string]any{"rows": rows, "counts": counts, "dry_run": in.DryRun})
}

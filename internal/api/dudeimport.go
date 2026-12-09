package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Rikiriki1982/newdude/internal/dude"
)

// Importazione da MikroTik The Dude.
//
// 1. POST /api/import/dude con il file dude.db nel corpo: il server lo legge,
//    lo cancella subito e risponde con l'anteprima e un token.
// 2. POST /api/import/dude/{token} con le credenziali comuni: crea dispositivi,
//    mappe, nodi e collegamenti in una sola transazione.
//
// L'importazione si può ripetere: i dispositivi già presenti (stesso
// indirizzo, anche se importati da UISP) vengono riutilizzati, le mappe e i
// nodi già importati restano dove sono e si aggiunge solo ciò che manca.

const (
	dudeSource     = "dude"
	dudeMaxUpload  = 2 << 30 // 2 GiB
	dudePendingTTL = time.Hour
)

type pendingDude struct {
	db      *dude.Database
	created time.Time
}

var dudePending = struct {
	sync.Mutex
	m map[string]pendingDude
}{m: map[string]pendingDude{}}

func putPending(d *dude.Database) string {
	b := make([]byte, 16)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	dudePending.Lock()
	defer dudePending.Unlock()
	for k, p := range dudePending.m {
		if time.Since(p.created) > dudePendingTTL {
			delete(dudePending.m, k)
		}
	}
	dudePending.m[tok] = pendingDude{db: d, created: time.Now()}
	return tok
}

func takePending(tok string, remove bool) *dude.Database {
	dudePending.Lock()
	defer dudePending.Unlock()
	p, ok := dudePending.m[tok]
	if !ok || time.Since(p.created) > dudePendingTTL {
		delete(dudePending.m, tok)
		return nil
	}
	if remove {
		delete(dudePending.m, tok)
	}
	return p.db
}

// Anteprima e risultato.

type dudeDevRow struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Kind     string `json:"kind"`
	Result   string `json:"result"` // nuovo, esistente, ripetuto, senza indirizzo
	Existing string `json:"existing,omitempty"`
	Map      string `json:"map,omitempty"`
}

type dudeMapRow struct {
	Name     string `json:"name"`
	Imported bool   `json:"imported"` // già importata in precedenza
	Devices  int    `json:"devices"`
	Submaps  int    `json:"submaps"`
	Clouds   int    `json:"clouds"`
	Labels   int    `json:"labels"`
	Links    int    `json:"links"`
}

type dudePlan struct {
	Token   string         `json:"token,omitempty"`
	Devices []dudeDevRow   `json:"devices"`
	Maps    []dudeMapRow   `json:"maps"`
	Counts  map[string]int `json:"counts"`
	Skipped map[string]int `json:"skipped"`

	devIDs map[uint32]int64 // dispositivo del Dude -> dispositivo esistente in NewDude
	newIdx map[uint32]int   // dispositivo del Dude da creare -> indice in Devices
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// planDude confronta il database del Dude con quello di NewDude.
func planDude(ctx context.Context, q querier, d *dude.Database) (*dudePlan, error) {
	p := &dudePlan{Counts: map[string]int{}, Skipped: map[string]int{}, devIDs: map[uint32]int64{}, newIdx: map[uint32]int{}}
	for k, v := range d.Skipped {
		p.Skipped[k] = v
	}

	type existing struct {
		id   int64
		name string
	}
	byAddr := map[string]existing{}
	rows, err := q.Query(ctx, `SELECT id, name, lower(address) FROM devices`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e existing
		var a string
		if err := rows.Scan(&e.id, &e.name, &a); err != nil {
			rows.Close()
			return nil, err
		}
		if _, dup := byAddr[a]; !dup {
			byAddr[a] = e
		}
	}
	rows.Close()

	imported := map[string]bool{}
	rows, err = q.Query(ctx, `SELECT source_key FROM maps WHERE source=$1`, dudeSource)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return nil, err
		}
		imported[k] = true
	}
	rows.Close()

	mapName := map[uint32]string{}
	for _, m := range d.Maps {
		mapName[m.ID] = m.Name
	}
	devMap := map[uint32]string{}
	for _, e := range d.Elements {
		if e.Kind == dude.ElemDevice {
			devMap[e.Target] = mapName[e.MapID]
		}
	}

	firstInFile := map[string]uint32{}
	for _, dv := range d.Devices {
		r := dudeDevRow{Name: dv.Name, Kind: "generic", Map: devMap[dv.ID]}
		if dv.MikroTik {
			r.Kind = "mikrotik"
		}
		if r.Name == "" {
			r.Name = "dispositivo " + strconv.FormatUint(uint64(dv.ID), 10)
		}
		if len(dv.Addresses) == 0 {
			r.Result = "senza indirizzo"
		} else {
			r.Address = dv.Addresses[0]
			a := strings.ToLower(r.Address)
			if e, ok := byAddr[a]; ok {
				r.Result, r.Existing = "esistente", e.name
				p.devIDs[dv.ID] = e.id
			} else if first, ok := firstInFile[a]; ok {
				r.Result = "ripetuto"
				p.devIDs[dv.ID] = -int64(first) // risolto dopo la creazione del primo
			} else {
				r.Result = "nuovo"
				firstInFile[a] = dv.ID
				p.newIdx[dv.ID] = len(p.Devices)
			}
		}
		p.Counts["dispositivi "+r.Result]++
		p.Devices = append(p.Devices, r)
	}

	rowsByMap := map[uint32]*dudeMapRow{}
	for _, m := range d.Maps {
		r := &dudeMapRow{Name: m.Name, Imported: imported[strconv.FormatUint(uint64(m.ID), 10)]}
		rowsByMap[m.ID] = r
	}
	for _, e := range d.Elements {
		r := rowsByMap[e.MapID]
		switch e.Kind {
		case dude.ElemDevice:
			r.Devices++
		case dude.ElemSubmap:
			r.Submaps++
		case dude.ElemCloud:
			r.Clouds++
		case dude.ElemLabel:
			r.Labels++
		}
	}
	for _, l := range d.Links {
		rowsByMap[l.MapID].Links++
	}
	for _, m := range d.Maps {
		r := rowsByMap[m.ID]
		p.Maps = append(p.Maps, *r)
		if r.Imported {
			p.Counts["mappe già importate"]++
		} else {
			p.Counts["mappe nuove"]++
		}
	}
	sort.SliceStable(p.Maps, func(i, j int) bool { return strings.ToLower(p.Maps[i].Name) < strings.ToLower(p.Maps[j].Name) })
	p.Counts["collegamenti"] = len(d.Links)
	p.Counts["nodi"] = len(d.Elements)
	return p, nil
}

func (s *Server) uploadDude(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, dudeMaxUpload)
	f, err := os.CreateTemp("", "newdude-dude-*.db")
	if err != nil {
		s.internal(w, err)
		return
	}
	path := f.Name()
	defer os.Remove(path) // il file serve solo per la lettura
	_, err = io.Copy(f, r.Body)
	f.Close()
	if err != nil {
		fail(w, http.StatusBadRequest, "caricamento non riuscito: "+err.Error())
		return
	}
	d, err := dude.Open(r.Context(), path)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(d.Devices) == 0 && len(d.Maps) == 0 {
		fail(w, http.StatusBadRequest, "nel file non ci sono né dispositivi né mappe")
		return
	}
	p, err := planDude(r.Context(), s.st.Pool, d)
	if err != nil {
		s.internal(w, err)
		return
	}
	p.Token = putPending(d)
	reply(w, p)
}

func (s *Server) cancelDude(w http.ResponseWriter, r *http.Request) {
	takePending(r.PathValue("token"), true)
	w.WriteHeader(http.StatusNoContent)
}

type dudeApplyIn struct {
	APIUser       string `json:"api_user"`
	APIPass       string `json:"api_pass"`
	APIScheme     string `json:"api_scheme"`
	SNMPCommunity string `json:"snmp_community"`
}

func (s *Server) applyDude(w http.ResponseWriter, r *http.Request) {
	var in dudeApplyIn
	if !decode(w, r, &in) {
		return
	}
	d := takePending(r.PathValue("token"), false)
	if d == nil {
		fail(w, http.StatusNotFound, "anteprima scaduta: carica di nuovo il file")
		return
	}
	res, err := s.importDude(r.Context(), d, in)
	if err != nil {
		if strings.HasPrefix(err.Error(), "dati non validi") {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		s.internal(w, err)
		return
	}
	takePending(r.PathValue("token"), true)
	reply(w, map[string]any{"counts": res})
}

// importDude scrive in NewDude il contenuto del database del Dude.
func (s *Server) importDude(ctx context.Context, d *dude.Database, in dudeApplyIn) (map[string]int, error) {
	in.APIUser, in.SNMPCommunity = strings.TrimSpace(in.APIUser), strings.TrimSpace(in.SNMPCommunity)
	if in.APIScheme == "" {
		in.APIScheme = "https"
	}
	if in.APIScheme != "https" && in.APIScheme != "http" {
		return nil, fmt.Errorf("dati non validi: protocollo API non valido")
	}
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// Un'importazione per volta.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7428311)`); err != nil {
		return nil, err
	}
	p, err := planDude(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}

	// 1. Dispositivi.
	devIDs := p.devIDs
	for _, dv := range d.Devices {
		i, ok := p.newIdx[dv.ID]
		if !ok {
			continue
		}
		row := p.Devices[i]
		di := deviceIn{Name: row.Name, Address: row.Address, Kind: row.Kind, APIScheme: in.APIScheme, DefaultProbes: true}
		if row.Kind == "mikrotik" && in.APIUser != "" {
			u, pw := in.APIUser, in.APIPass
			di.APIUser, di.APIPass = &u, &pw
		}
		if row.Kind == "generic" && in.SNMPCommunity != "" {
			c := in.SNMPCommunity
			di.SNMPCommunity = &c
		}
		if msg := di.validate(); msg != "" {
			out["dispositivi scartati"]++
			continue
		}
		id, err := s.insertDevice(ctx, tx, di)
		if err != nil {
			return nil, err
		}
		devIDs[dv.ID] = id
		out["dispositivi creati"]++
	}
	for k, v := range devIDs {
		if v < 0 { // indirizzo ripetuto nel file: stesso dispositivo del primo
			if first, ok := devIDs[uint32(-v)]; ok && first > 0 {
				devIDs[k] = first
			} else {
				delete(devIDs, k)
			}
		}
	}
	out["dispositivi già presenti"] = p.Counts["dispositivi esistente"]

	// 2. Mappe (prima tutte, così le sottomappe trovano la destinazione).
	mapIDs := map[uint32]int64{}
	for _, m := range d.Maps {
		name := m.Name
		if name == "" {
			name = "Mappa " + strconv.FormatUint(uint64(m.ID), 10)
		}
		var id int64
		var created bool
		err := tx.QueryRow(ctx, `INSERT INTO maps(name,source,source_key) VALUES($1,$2,$3)
			ON CONFLICT (source, source_key) WHERE source IS NOT NULL DO UPDATE SET source=EXCLUDED.source
			RETURNING id, (xmax = 0)`, name, dudeSource, strconv.FormatUint(uint64(m.ID), 10)).Scan(&id, &created)
		if err != nil {
			return nil, err
		}
		mapIDs[m.ID] = id
		if created {
			out["mappe create"]++
		} else {
			out["mappe già presenti"]++
		}
	}

	// 3. Nodi: quelli già importati non si toccano (posizioni comprese).
	nodeIDs := map[uint32]int64{}
	byMap := map[uint32][]dude.Element{}
	for _, e := range d.Elements {
		byMap[e.MapID] = append(byMap[e.MapID], e)
	}
	for dm, els := range byMap {
		mapID := mapIDs[dm]
		bySource := map[string]int64{}
		byDevice := map[int64]int64{}
		rows, err := tx.Query(ctx, `SELECT id, source_key, device_id FROM map_nodes WHERE map_id=$1`, mapID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var sk *string
			var dev *int64
			if err := rows.Scan(&id, &sk, &dev); err != nil {
				rows.Close()
				return nil, err
			}
			if sk != nil {
				bySource[*sk] = id
			}
			if dev != nil {
				byDevice[*dev] = id
			}
		}
		rows.Close()
		for _, e := range els {
			key := strconv.FormatUint(uint64(e.ID), 10)
			if id, ok := bySource[key]; ok {
				nodeIDs[e.ID] = id
				continue
			}
			var id int64
			var err error
			switch e.Kind {
			case dude.ElemDevice:
				dev, ok := devIDs[e.Target]
				if !ok {
					out["nodi senza dispositivo"]++
					continue
				}
				if existing, ok := byDevice[dev]; ok { // stesso dispositivo già sulla mappa
					nodeIDs[e.ID] = existing
					continue
				}
				err = tx.QueryRow(ctx, `INSERT INTO map_nodes(map_id,kind,device_id,x,y,source_key) VALUES($1,'device',$2,$3,$4,$5) RETURNING id`,
					mapID, dev, e.X, e.Y, key).Scan(&id)
				byDevice[dev] = id
			case dude.ElemSubmap:
				target, ok := mapIDs[e.Target]
				if !ok || target == mapID {
					out["nodi senza mappa di destinazione"]++
					continue
				}
				err = tx.QueryRow(ctx, `INSERT INTO map_nodes(map_id,kind,target_map_id,x,y,source_key) VALUES($1,'submap',$2,$3,$4,$5) RETURNING id`,
					mapID, target, e.X, e.Y, key).Scan(&id)
			default:
				err = tx.QueryRow(ctx, `INSERT INTO map_nodes(map_id,kind,label,x,y,source_key) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`,
					mapID, string(e.Kind), e.Text, e.X, e.Y, key).Scan(&id)
			}
			if err != nil {
				return nil, err
			}
			nodeIDs[e.ID] = id
			out["nodi creati"]++
		}
	}

	// 4. Collegamenti.
	for _, l := range d.Links {
		a, okA := nodeIDs[l.A]
		b, okB := nodeIDs[l.B]
		if !okA || !okB || a == b {
			out["collegamenti scartati"]++
			continue
		}
		var kind *string
		if l.Type != "" {
			kind = &l.Type
		}
		tag, err := tx.Exec(ctx, `INSERT INTO map_links(map_id,node_a,node_b,kind,source_key) VALUES($1,$2,$3,$4,$5)
			ON CONFLICT (map_id, source_key) WHERE source_key IS NOT NULL DO NOTHING`,
			mapIDs[l.MapID], a, b, kind, strconv.FormatUint(uint64(l.ID), 10))
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 1 {
			out["collegamenti creati"]++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

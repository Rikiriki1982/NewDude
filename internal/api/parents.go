package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Dipendenze: ogni dispositivo ha un "padre", il dispositivo da cui dipende
// per essere raggiunto, calcolato sul grafo della rete a partire dal gateway
// principale (impostazione topology.root). Se il padre non risponde, i
// dispositivi a valle risultano "irraggiungibili" e non mandano allarmi
// propri: arriva un solo allarme, quello del guasto vero.
//
// È lo stesso principio dei "parents" di Nagios e delle dependencies di Zabbix,
// ma i padri si ricavano da soli dalle mappe (e dai ponti tra mappe).

const rootSetting = "topology.root"

// shortestTree calcola il percorso più breve da root verso ogni nodo. Le
// unioni "sito" (hub) costano di più dei collegamenti veri. Restituisce il
// nodo precedente di ciascuno.
func shortestTree(root string, edges []topoEdge) map[string]string {
	type arc struct {
		to string
		w  int
	}
	adj := map[string][]arc{}
	for _, e := range edges {
		w := 1
		if e.Hub {
			w = 3
		}
		adj[e.A] = append(adj[e.A], arc{e.B, w})
		adj[e.B] = append(adj[e.B], arc{e.A, w})
	}
	for k := range adj { // ordine stabile: a parità di costo vince il nome minore
		sort.Slice(adj[k], func(i, j int) bool { return adj[k][i].to < adj[k][j].to })
	}
	dist := map[string]int{root: 0}
	prev := map[string]string{}
	buckets := [][]string{{root}}
	done := map[string]bool{}
	for d := 0; d < len(buckets); d++ {
		for i := 0; i < len(buckets[d]); i++ {
			cur := buckets[d][i]
			if done[cur] || dist[cur] != d {
				continue
			}
			done[cur] = true
			for _, a := range adj[cur] {
				nd := d + a.w
				if old, ok := dist[a.to]; ok && old <= nd {
					continue
				}
				dist[a.to] = nd
				prev[a.to] = cur
				for len(buckets) <= nd {
					buckets = append(buckets, nil)
				}
				buckets[nd] = append(buckets[nd], a.to)
			}
		}
	}
	return prev
}

// deviceParents riduce l'albero ai soli dispositivi: il padre di un
// dispositivo è il primo dispositivo risalendo verso il gateway (saltando
// siti, nuvole e giunzioni).
func deviceParents(root string, nodes []*topoNode, edges []topoEdge) map[int64]int64 {
	prev := shortestTree(root, edges)
	byID := map[string]*topoNode{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	out := map[int64]int64{}
	for id, n := range byID {
		if n.Kind != "device" || id == root {
			continue
		}
		if _, ok := prev[id]; !ok {
			continue // non raggiungibile dal gateway sulle mappe
		}
		for p := prev[id]; p != ""; p = prev[p] {
			if pn := byID[p]; pn != nil && pn.Kind == "device" {
				out[*n.DeviceID] = *pn.DeviceID
				break
			}
		}
	}
	return out
}

func (s *Server) rootDevice(ctx context.Context) (int64, error) {
	var raw []byte
	err := s.st.Pool.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, rootSetting).Scan(&raw)
	if err != nil {
		return 0, nil // non impostato
	}
	var id int64
	json.Unmarshal(raw, &id)
	return id, nil
}

// RecomputeParents aggiorna il padre dei dispositivi (tranne quelli scelti a mano).
func (s *Server) RecomputeParents(ctx context.Context) (int, error) {
	root, err := s.rootDevice(ctx)
	if err != nil || root == 0 {
		return 0, err
	}
	nodes, edges, err := s.buildTopology(ctx)
	if err != nil {
		return 0, err
	}
	parents := deviceParents("d"+strconv.FormatInt(root, 10), nodes, edges)
	ids := make([]int64, 0, len(parents))
	pars := make([]int64, 0, len(parents))
	for c, p := range parents {
		ids = append(ids, c)
		pars = append(pars, p)
	}
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE devices SET parent_id=NULL WHERE NOT parent_manual AND parent_id IS NOT NULL
		AND NOT (id = ANY($1))`, ids); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `UPDATE devices d SET parent_id=x.p FROM unnest($1::bigint[], $2::bigint[]) AS x(c, p)
		WHERE d.id=x.c AND NOT d.parent_manual AND d.parent_id IS DISTINCT FROM x.p`, ids, pars)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), tx.Commit(ctx)
}

// runParents ricalcola i padri ogni pochi minuti (le mappe cambiano).
func (s *Server) runParents(ctx context.Context) {
	t := time.NewTicker(3 * time.Minute)
	defer t.Stop()
	for {
		if n, err := s.RecomputeParents(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("dipendenze", "err", err)
		} else if n > 0 {
			s.log.Info("dipendenze aggiornate", "dispositivi", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.parentsKick:
		}
	}
}

func (s *Server) kickParents() {
	select {
	case s.parentsKick <- struct{}{}:
	default:
	}
}

// GET /api/topology/root
func (s *Server) getRoot(w http.ResponseWriter, r *http.Request) {
	id, _ := s.rootDevice(r.Context())
	var name string
	if id != 0 {
		s.st.Pool.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1`, id).Scan(&name)
	}
	var n int
	s.st.Pool.QueryRow(r.Context(), `SELECT count(*) FROM devices WHERE parent_id IS NOT NULL`).Scan(&n)
	reply(w, map[string]any{"device_id": id, "name": name, "with_parent": n})
}

// PUT /api/topology/root {"device_id": 12}: gateway principale da cui partono le dipendenze.
func (s *Server) setRoot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceID int64 `json:"device_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.DeviceID != 0 {
		var ok bool
		s.st.Pool.QueryRow(r.Context(), `SELECT true FROM devices WHERE id=$1`, in.DeviceID).Scan(&ok)
		if !ok {
			fail(w, http.StatusBadRequest, "dispositivo non trovato")
			return
		}
	}
	v, _ := json.Marshal(in.DeviceID)
	if _, err := s.st.Pool.Exec(r.Context(), `INSERT INTO settings(key,value) VALUES($1,$2)
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, rootSetting, v); err != nil {
		s.internal(w, err)
		return
	}
	if in.DeviceID == 0 {
		s.st.Pool.Exec(r.Context(), `UPDATE devices SET parent_id=NULL WHERE NOT parent_manual`)
	}
	if _, err := s.RecomputeParents(r.Context()); err != nil {
		s.internal(w, err)
		return
	}
	s.getRoot(w, r)
}

// PUT /api/devices/{id}/parent {"parent_id": 5} oppure {"parent_id": null, "auto": true}
func (s *Server) setParent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		ParentID *int64 `json:"parent_id"`
		Auto     bool   `json:"auto"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ParentID != nil && *in.ParentID == id {
		fail(w, http.StatusBadRequest, "un dispositivo non può dipendere da se stesso")
		return
	}
	if in.ParentID != nil {
		// Niente giri: il nuovo padre non deve dipendere da questo dispositivo.
		var loop bool
		s.st.Pool.QueryRow(r.Context(), `WITH RECURSIVE up(id, depth) AS (
			SELECT $1::bigint, 0 UNION ALL
			SELECT d.parent_id, up.depth+1 FROM up JOIN devices d ON d.id=up.id WHERE d.parent_id IS NOT NULL AND up.depth < 64)
			SELECT EXISTS (SELECT 1 FROM up WHERE id=$2)`, *in.ParentID, id).Scan(&loop)
		if loop {
			fail(w, http.StatusBadRequest, "il dispositivo scelto dipende già da questo: si creerebbe un giro")
			return
		}
	}
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE devices SET parent_id=$2, parent_manual=$3 WHERE id=$1`,
		id, in.ParentID, !in.Auto); err != nil {
		s.internal(w, err)
		return
	}
	if in.Auto {
		s.kickParents()
	}
	w.WriteHeader(http.StatusNoContent)
}

// parentInfo: da chi dipende un dispositivo e quanti ne ha a valle.
type parentInfo struct {
	ParentID   *int64  `json:"parent_id"`
	ParentName *string `json:"parent_name"`
	Manual     bool    `json:"parent_manual"`
	Below      int     `json:"below"`      // dispositivi a valle (tutti i livelli)
	BelowDown  int     `json:"below_down"` // di questi, quanti non rispondono
	Path       []string `json:"path"`      // dal gateway a questo dispositivo
}

func (s *Server) parentOf(ctx context.Context, id int64) (parentInfo, error) {
	var p parentInfo
	err := s.st.Pool.QueryRow(ctx, `SELECT d.parent_id, pd.name, d.parent_manual,
		(WITH RECURSIVE dn(id, depth) AS (SELECT id, 1 FROM devices WHERE parent_id=d.id
		   UNION ALL SELECT x.id, dn.depth+1 FROM dn JOIN devices x ON x.parent_id=dn.id WHERE dn.depth < 64)
		 SELECT count(DISTINCT id)::int FROM dn),
		device_down_below(d.id)
		FROM devices d LEFT JOIN devices pd ON pd.id=d.parent_id WHERE d.id=$1`, id).
		Scan(&p.ParentID, &p.ParentName, &p.Manual, &p.Below, &p.BelowDown)
	if err != nil {
		return p, err
	}
	rows, err := s.st.Pool.Query(ctx, `WITH RECURSIVE up(id, depth) AS (
		SELECT $1::bigint, 0 UNION ALL
		SELECT d.parent_id, up.depth+1 FROM up JOIN devices d ON d.id=up.id WHERE d.parent_id IS NOT NULL AND up.depth < 64)
		SELECT d.name FROM up JOIN devices d ON d.id=up.id ORDER BY up.depth DESC`, id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		rows.Scan(&n)
		p.Path = append(p.Path, n)
	}
	if len(p.Path) <= 1 {
		p.Path = nil
	}
	return p, rows.Err()
}

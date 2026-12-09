package api

import (
	"context"
	"net/http"
	"strings"
)

// Un nodo della mappa può essere un dispositivo, un rimando a un'altra mappa
// (submap), una nuvola di rete (cloud) o un'etichetta di testo (label).
type mapNode struct {
	ID          int64   `json:"id"`
	Kind        string  `json:"kind"`
	DeviceID    *int64  `json:"device_id"`
	TargetMapID *int64  `json:"target_map_id"`
	Name        string  `json:"name"` // dispositivo, mappa di destinazione o testo
	Label       *string `json:"label"`
	Address     string  `json:"address"`
	DevKind     string  `json:"device_kind"` // mikrotik, uisp, generic
	Status      string  `json:"status"`
	// Per le sottomappe: dispositivi della mappa di destinazione per stato.
	Up    int     `json:"up"`
	Down  int     `json:"down"`
	Total int     `json:"total"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	// Anteprima dei dispositivi: modello, CPU, RAM, client e mappe in cui compaiono.
	Info    string             `json:"info,omitempty"`
	Metrics map[string]float64 `json:"metrics,omitempty"`
	Maps    []mapRef           `json:"maps,omitempty"`
	Health  *health            `json:"health,omitempty"` // sottomappe: riepilogo della sede
}

type mapLink struct {
	ID      int64    `json:"id"`
	NodeA   int64    `json:"node_a"`
	NodeB   int64    `json:"node_b"`
	Kind    *string  `json:"kind"` // tipo del collegamento, es. "gigabit ethernet"
	ProbeID *int64   `json:"probe_id"`
	Iface   *string  `json:"iface"`
	RxBps   *float64 `json:"rx_bps"` // traffico attuale, se l'interfaccia è nota
	TxBps   *float64 `json:"tx_bps"`
}

var nodeKinds = map[string]bool{"device": true, "submap": true, "cloud": true, "label": true}

func (s *Server) listMaps(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT m.id, m.name, count(n.id) FROM maps m LEFT JOIN map_nodes n ON n.map_id=m.id GROUP BY m.id ORDER BY m.id`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	type mp struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Nodes int    `json:"nodes"`
	}
	out := []mp{}
	for rows.Next() {
		var m mp
		if err := rows.Scan(&m.ID, &m.Name, &m.Nodes); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, m)
	}
	reply(w, out)
}

func (s *Server) createMap(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		fail(w, http.StatusBadRequest, "nome obbligatorio")
		return
	}
	var id int64
	if err := s.st.Pool.QueryRow(r.Context(), `INSERT INTO maps(name) VALUES($1) RETURNING id`, strings.TrimSpace(in.Name)).Scan(&id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": id})
}

func (s *Server) deleteMap(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM maps WHERE id=$1`, id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getMap(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var name string
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT name FROM maps WHERE id=$1`, id).Scan(&name); err != nil {
		s.internal(w, err)
		return
	}
	rows, err := s.st.Pool.Query(r.Context(), `WITH st(id,status) AS (`+deviceStatusSQL+`),
		sub AS (SELECT n2.map_id, count(*) FILTER (WHERE st.status='up') AS up,
		               count(*) FILTER (WHERE st.status='down') AS down, count(*) AS total
		        FROM map_nodes n2 JOIN st ON st.id=n2.device_id GROUP BY n2.map_id)
		SELECT n.id, n.kind, n.device_id, n.target_map_id, COALESCE(d.name, n.label, tm.name, ''), n.label,
		       COALESCE(d.address, ''), COALESCE(d.kind, ''),
		       CASE n.kind WHEN 'device' THEN COALESCE(st.status, 'unknown')
		                   WHEN 'submap' THEN CASE WHEN sub.down > 0 THEN 'down'
		                                           WHEN sub.total > 0 AND sub.up = sub.total THEN 'up'
		                                           ELSE 'unknown' END
		                   ELSE 'unknown' END,
		       COALESCE(sub.up, 0), COALESCE(sub.down, 0), COALESCE(sub.total, 0), n.x, n.y
		FROM map_nodes n
		LEFT JOIN devices d ON d.id=n.device_id LEFT JOIN st ON st.id=d.id
		LEFT JOIN maps tm ON tm.id=n.target_map_id LEFT JOIN sub ON sub.map_id=n.target_map_id
		WHERE n.map_id=$1 ORDER BY n.id`, id)
	if err != nil {
		s.internal(w, err)
		return
	}
	nodes := []mapNode{}
	for rows.Next() {
		var n mapNode
		if err := rows.Scan(&n.ID, &n.Kind, &n.DeviceID, &n.TargetMapID, &n.Name, &n.Label, &n.Address, &n.DevKind, &n.Status,
			&n.Up, &n.Down, &n.Total, &n.X, &n.Y); err != nil {
			rows.Close()
			s.internal(w, err)
			return
		}
		nodes = append(nodes, n)
	}
	rows.Close()
	links, err := s.links(r.Context(), id)
	if err != nil {
		s.internal(w, err)
		return
	}
	var devIDs []int64
	for _, n := range nodes {
		if n.DeviceID != nil {
			devIDs = append(devIDs, *n.DeviceID)
		}
	}
	metrics, err := s.deviceMetrics(r.Context(), devIDs)
	if err != nil {
		s.internal(w, err)
		return
	}
	info, err := s.deviceInfo(r.Context(), devIDs)
	if err != nil {
		s.internal(w, err)
		return
	}
	dmaps, err := s.deviceMaps(r.Context(), devIDs)
	if err != nil {
		s.internal(w, err)
		return
	}
	for i := range nodes {
		if d := nodes[i].DeviceID; d != nil {
			nodes[i].Metrics, nodes[i].Info, nodes[i].Maps = metrics[*d], info[*d], dmaps[*d]
		}
	}
	var targets []int64
	for _, n := range nodes {
		if n.TargetMapID != nil {
			targets = append(targets, *n.TargetMapID)
		}
	}
	hs, err := s.mapHealth(r.Context(), targets)
	if err != nil {
		s.internal(w, err)
		return
	}
	for i := range nodes {
		if t := nodes[i].TargetMapID; t != nil {
			nodes[i].Health = hs[*t]
		}
	}
	parents, trail, err := s.mapTrail(r.Context(), id)
	if err != nil {
		s.internal(w, err)
		return
	}
	if parents == nil {
		parents = []mapRef{}
	}
	if trail == nil {
		trail = []mapRef{}
	}
	reply(w, map[string]any{"id": id, "name": name, "nodes": nodes, "links": links, "parents": parents, "trail": trail})
}

func (s *Server) links(ctx context.Context, mapID int64) ([]mapLink, error) {
	rows, err := s.st.Pool.Query(ctx, `SELECT id,node_a,node_b,kind,probe_id,iface FROM map_links WHERE map_id=$1 ORDER BY id`, mapID)
	if err != nil {
		return nil, err
	}
	links := []mapLink{}
	for rows.Next() {
		var l mapLink
		if err := rows.Scan(&l.ID, &l.NodeA, &l.NodeB, &l.Kind, &l.ProbeID, &l.Iface); err != nil {
			rows.Close()
			return nil, err
		}
		links = append(links, l)
	}
	rows.Close()
	for i := range links {
		l := &links[i]
		if l.ProbeID == nil || l.Iface == nil {
			continue
		}
		l.RxBps = s.currentRate(ctx, *l.ProbeID, "if."+*l.Iface+".rx_bytes")
		l.TxBps = s.currentRate(ctx, *l.ProbeID, "if."+*l.Iface+".tx_bytes")
	}
	return links, nil
}

// currentRate calcola i bit al secondo dagli ultimi due valori di un contatore.
func (s *Server) currentRate(ctx context.Context, probeID int64, name string) *float64 {
	var v *float64
	s.st.Pool.QueryRow(ctx, `
		WITH last AS (SELECT time, value FROM metrics WHERE probe_id=$1 AND name=$2 AND time > now() - interval '15 minutes'
		              ORDER BY time DESC LIMIT 2)
		SELECT CASE WHEN count(*) = 2 AND max(value) >= min(value) AND max(time) > min(time)
		            THEN (max(value)-min(value))*8 / extract(epoch FROM max(time)-min(time)) END
		FROM last`, probeID, name).Scan(&v)
	return v
}

func (s *Server) addNode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Kind        string  `json:"kind"` // vuoto = device
		DeviceID    int64   `json:"device_id"`
		TargetMapID int64   `json:"target_map_id"`
		Label       string  `json:"label"`
		X           float64 `json:"x"`
		Y           float64 `json:"y"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Kind == "" {
		in.Kind = "device"
	}
	if !nodeKinds[in.Kind] {
		fail(w, http.StatusBadRequest, "tipo di nodo non valido")
		return
	}
	in.Label = strings.TrimSpace(in.Label)
	var nid int64
	var err error
	switch in.Kind {
	case "device":
		err = s.st.Pool.QueryRow(r.Context(), `INSERT INTO map_nodes(map_id,device_id,x,y) VALUES($1,$2,$3,$4)
			ON CONFLICT (map_id,device_id) DO UPDATE SET x=EXCLUDED.x, y=EXCLUDED.y RETURNING id`, id, in.DeviceID, in.X, in.Y).Scan(&nid)
	case "submap":
		if in.TargetMapID == id {
			fail(w, http.StatusBadRequest, "una mappa non può rimandare a se stessa")
			return
		}
		err = s.st.Pool.QueryRow(r.Context(), `INSERT INTO map_nodes(map_id,kind,target_map_id,label,x,y)
			SELECT $1,'submap',id,NULLIF($3,''),$4,$5 FROM maps WHERE id=$2 RETURNING id`, id, in.TargetMapID, in.Label, in.X, in.Y).Scan(&nid)
	default:
		if in.Kind == "cloud" && in.Label == "" {
			fail(w, http.StatusBadRequest, "dai un nome alla nuvola")
			return
		}
		err = s.st.Pool.QueryRow(r.Context(), `INSERT INTO map_nodes(map_id,kind,label,x,y) VALUES($1,$2,$3,$4,$5) RETURNING id`,
			id, in.Kind, in.Label, in.X, in.Y).Scan(&nid)
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": nid})
}

func (s *Server) moveNode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	nid, ok := pathID(w, r, "node")
	if !ok {
		return
	}
	var in struct {
		X, Y  float64
		Label *string `json:"label"` // nil = invariato (solo nuvole, etichette e sottomappe)
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE map_nodes SET x=$3,y=$4,
		label=CASE WHEN $5::text IS NOT NULL AND kind<>'device' THEN NULLIF(trim($5::text),'') ELSE label END
		WHERE id=$2 AND map_id=$1`, id, nid, in.X, in.Y, in.Label); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteNode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	nid, ok := pathID(w, r, "node")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM map_nodes WHERE id=$2 AND map_id=$1`, id, nid); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) addLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		NodeA   int64   `json:"node_a"`
		NodeB   int64   `json:"node_b"`
		ProbeID *int64  `json:"probe_id"`
		Iface   *string `json:"iface"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.NodeA == in.NodeB {
		fail(w, http.StatusBadRequest, "un collegamento unisce due nodi diversi")
		return
	}
	var lid int64
	err := s.st.Pool.QueryRow(r.Context(), `INSERT INTO map_links(map_id,node_a,node_b,probe_id,iface)
		SELECT $1,$2,$3,$4,$5 WHERE (SELECT count(*) FROM map_nodes WHERE map_id=$1 AND id IN ($2,$3)) = 2 RETURNING id`,
		id, in.NodeA, in.NodeB, in.ProbeID, in.Iface).Scan(&lid)
	if err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": lid})
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	lid, ok := pathID(w, r, "link")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM map_links WHERE id=$2 AND map_id=$1`, id, lid); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

package api

import (
	"context"
	"net/http"
	"strings"
)

type mapNode struct {
	ID       int64   `json:"id"`
	DeviceID int64   `json:"device_id"`
	Name     string  `json:"name"`
	Address  string  `json:"address"`
	Status   string  `json:"status"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
}

type mapLink struct {
	ID      int64    `json:"id"`
	NodeA   int64    `json:"node_a"`
	NodeB   int64    `json:"node_b"`
	ProbeID *int64   `json:"probe_id"`
	Iface   *string  `json:"iface"`
	RxBps   *float64 `json:"rx_bps"` // traffico attuale, se l'interfaccia è nota
	TxBps   *float64 `json:"tx_bps"`
}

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
	rows, err := s.st.Pool.Query(r.Context(), `WITH st(id,status) AS (`+deviceStatusSQL+`)
		SELECT n.id,d.id,d.name,d.address,COALESCE(st.status,'unknown'),n.x,n.y
		FROM map_nodes n JOIN devices d ON d.id=n.device_id LEFT JOIN st ON st.id=d.id WHERE n.map_id=$1 ORDER BY n.id`, id)
	if err != nil {
		s.internal(w, err)
		return
	}
	nodes := []mapNode{}
	for rows.Next() {
		var n mapNode
		if err := rows.Scan(&n.ID, &n.DeviceID, &n.Name, &n.Address, &n.Status, &n.X, &n.Y); err != nil {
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
	reply(w, map[string]any{"id": id, "name": name, "nodes": nodes, "links": links})
}

func (s *Server) links(ctx context.Context, mapID int64) ([]mapLink, error) {
	rows, err := s.st.Pool.Query(ctx, `SELECT id,node_a,node_b,probe_id,iface FROM map_links WHERE map_id=$1 ORDER BY id`, mapID)
	if err != nil {
		return nil, err
	}
	links := []mapLink{}
	for rows.Next() {
		var l mapLink
		if err := rows.Scan(&l.ID, &l.NodeA, &l.NodeB, &l.ProbeID, &l.Iface); err != nil {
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
		DeviceID int64   `json:"device_id"`
		X        float64 `json:"x"`
		Y        float64 `json:"y"`
	}
	if !decode(w, r, &in) {
		return
	}
	var nid int64
	err := s.st.Pool.QueryRow(r.Context(), `INSERT INTO map_nodes(map_id,device_id,x,y) VALUES($1,$2,$3,$4)
		ON CONFLICT (map_id,device_id) DO UPDATE SET x=EXCLUDED.x, y=EXCLUDED.y RETURNING id`, id, in.DeviceID, in.X, in.Y).Scan(&nid)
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
	var in struct{ X, Y float64 }
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE map_nodes SET x=$3,y=$4 WHERE id=$2 AND map_id=$1`, id, nid, in.X, in.Y); err != nil {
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

package api

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"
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
	// Da quando il dispositivo non risponde (solo se giù o irraggiungibile).
	DownSince *time.Time `json:"down_since,omitempty"`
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
	Kind    *string  `json:"kind"`    // tipo originale (es. dal Dude: "gigabit ethernet")
	TypeID  *int64   `json:"type_id"` // tipo di tratta (link_types): colore e tratto
	Label   *string  `json:"label"`   // nota mostrata sul collegamento
	ProbeID *int64   `json:"probe_id"`
	Iface   *string  `json:"iface"`
	RxBps   *float64 `json:"rx_bps"` // traffico attuale, se l'interfaccia è nota
	TxBps   *float64 `json:"tx_bps"`
}

var nodeKinds = map[string]bool{"device": true, "submap": true, "cloud": true, "label": true, "point": true}

// mapSummary è una riga dell'elenco delle mappe, con origine e stato dei
// dispositivi per poterle cercare e filtrare.
type mapSummary struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Nodes   int    `json:"nodes"`
	Devices int    `json:"devices"`
	Up      int    `json:"up"`
	Down    int    `json:"down"`
	Origin  string `json:"origin"` // manual | dude | uisp
}

func (s *Server) listMaps(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `WITH st(id,status) AS (`+deviceStatusSQL+`)
		SELECT m.id, m.name,
		       count(n.id) FILTER (WHERE n.device_id IS NULL OR st.id IS NOT NULL),
		       count(st.id),
		       count(st.id) FILTER (WHERE st.status='up'),
		       count(st.id) FILTER (WHERE st.status IN ('down','unreachable')),
		       CASE WHEN m.integration_id IS NOT NULL THEN 'uisp' WHEN m.source='dude' THEN 'dude' ELSE 'manual' END
		FROM maps m LEFT JOIN map_nodes n ON n.map_id=m.id LEFT JOIN st ON st.id=n.device_id
		GROUP BY m.id ORDER BY m.id`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []mapSummary{}
	for rows.Next() {
		var m mapSummary
		if err := rows.Scan(&m.ID, &m.Name, &m.Nodes, &m.Devices, &m.Up, &m.Down, &m.Origin); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, m)
	}
	reply(w, out)
}

// removeMaps elimina le mappe indicate. Solo dati di NewDude: i dispositivi
// restano, spariscono solo da queste mappe. Le mappe generate da
// un'integrazione (UISP) vengono ricordate, così la sincronizzazione non le
// ricrea; si possono ripristinare dall'elenco delle mappe.
func (s *Server) removeMaps(ctx context.Context, ids []int64) (int64, error) {
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO dismissed(integration_id,kind,key,name)
		SELECT integration_id,'map',external_key,name FROM maps
		WHERE id = ANY($1) AND integration_id IS NOT NULL AND external_key IS NOT NULL
		ON CONFLICT DO NOTHING`, ids); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM maps WHERE id = ANY($1)`, ids)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

func (s *Server) deleteMaps(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 {
		fail(w, http.StatusBadRequest, "nessuna mappa scelta")
		return
	}
	n, err := s.removeMaps(r.Context(), in.IDs)
	if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, map[string]int64{"deleted": n})
}

// listDismissedMaps elenca le mappe UISP eliminate a mano.
func (s *Server) listDismissedMaps(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT x.integration_id, i.name, x.key, x.name, x.at
		FROM dismissed x JOIN integrations i ON i.id=x.integration_id WHERE x.kind='map' ORDER BY x.name`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	type row struct {
		IntegrationID   int64     `json:"integration_id"`
		IntegrationName string    `json:"integration_name"`
		Key             string    `json:"key"`
		Name            string    `json:"name"`
		At              time.Time `json:"at"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.IntegrationID, &x.IntegrationName, &x.Key, &x.Name, &x.At); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, x)
	}
	reply(w, out)
}

// restoreDismissedMap fa tornare una mappa UISP alla prossima sincronizzazione.
func (s *Server) restoreDismissedMap(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IntegrationID int64  `json:"integration_id"`
		Key           string `json:"key"`
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM dismissed WHERE integration_id=$1 AND kind='map' AND key=$2`,
		in.IntegrationID, in.Key); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
	if _, err := s.removeMaps(r.Context(), []int64{id}); err != nil {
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
		       COALESCE(sub.up, 0), COALESCE(sub.down, 0), COALESCE(sub.total, 0), n.x, n.y,
		       CASE WHEN st.status IN ('down','unreachable') THEN (`+downSinceSQL+`) END
		FROM map_nodes n
		LEFT JOIN devices d ON d.id=n.device_id LEFT JOIN st ON st.id=d.id
		LEFT JOIN maps tm ON tm.id=n.target_map_id LEFT JOIN sub ON sub.map_id=n.target_map_id
		WHERE n.map_id=$1 AND (n.device_id IS NULL OR d.archived_at IS NULL) ORDER BY n.id`, id)
	if err != nil {
		s.internal(w, err)
		return
	}
	nodes := []mapNode{}
	for rows.Next() {
		var n mapNode
		if err := rows.Scan(&n.ID, &n.Kind, &n.DeviceID, &n.TargetMapID, &n.Name, &n.Label, &n.Address, &n.DevKind, &n.Status,
			&n.Up, &n.Down, &n.Total, &n.X, &n.Y, &n.DownSince); err != nil {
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
	// Via i collegamenti verso dispositivi archiviati (nascosti dalla mappa).
	shown := map[int64]bool{}
	for _, n := range nodes {
		shown[n.ID] = true
	}
	kept := links[:0]
	for _, l := range links {
		if shown[l.NodeA] && shown[l.NodeB] {
			kept = append(kept, l)
		}
	}
	links = kept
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
	rows, err := s.st.Pool.Query(ctx, `SELECT id,node_a,node_b,kind,type_id,label,probe_id,iface FROM map_links WHERE map_id=$1 ORDER BY id`, mapID)
	if err != nil {
		return nil, err
	}
	links := []mapLink{}
	for rows.Next() {
		var l mapLink
		if err := rows.Scan(&l.ID, &l.NodeA, &l.NodeB, &l.Kind, &l.TypeID, &l.Label, &l.ProbeID, &l.Iface); err != nil {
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
		TypeID  *int64  `json:"type_id"`
		Label   *string `json:"label"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.NodeA == in.NodeB {
		fail(w, http.StatusBadRequest, "un collegamento unisce due nodi diversi")
		return
	}
	var lid int64
	err := s.st.Pool.QueryRow(r.Context(), `INSERT INTO map_links(map_id,node_a,node_b,probe_id,iface,type_id,label)
		SELECT $1,$2,$3,$4,$5,$6,NULLIF(trim($7::text),'') WHERE (SELECT count(*) FROM map_nodes WHERE map_id=$1 AND id IN ($2,$3)) = 2 RETURNING id`,
		id, in.NodeA, in.NodeB, in.ProbeID, in.Iface, in.TypeID, in.Label).Scan(&lid)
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

// updateLink cambia tipo di tratta, nota e interfaccia del traffico di un collegamento.
func (s *Server) updateLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	lid, ok := pathID(w, r, "link")
	if !ok {
		return
	}
	var in struct {
		TypeID  *int64  `json:"type_id"`
		Label   *string `json:"label"`
		ProbeID *int64  `json:"probe_id"`
		Iface   *string `json:"iface"`
	}
	if !decode(w, r, &in) {
		return
	}
	tag, err := s.st.Pool.Exec(r.Context(), `UPDATE map_links SET type_id=$3, label=NULLIF(trim($4::text),''), probe_id=$5, iface=$6
		WHERE id=$2 AND map_id=$1`, id, lid, in.TypeID, in.Label, in.ProbeID, in.Iface)
	if err != nil {
		s.internal(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusNotFound, "collegamento non trovato")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Tipi di collegamento (tratte): fibra, ponte radio, ecc. con colore e tratto.
type linkType struct {
	ID    int64   `json:"id"`
	Key   *string `json:"key"`
	Name  string  `json:"name"`
	Color string  `json:"color"`
	Style string  `json:"style"` // solid | dashed | dotted
	Width int     `json:"width"`
	Links int     `json:"links"` // collegamenti che lo usano
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Server) listLinkTypes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT t.id,t.key,t.name,t.color,t.style,t.width,
		(SELECT count(*) FROM map_links l WHERE l.type_id=t.id) FROM link_types t ORDER BY t.position, t.id`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []linkType{}
	for rows.Next() {
		var t linkType
		if err := rows.Scan(&t.ID, &t.Key, &t.Name, &t.Color, &t.Style, &t.Width, &t.Links); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, t)
	}
	reply(w, out)
}

func (s *Server) saveLinkType(w http.ResponseWriter, r *http.Request) {
	var in linkType
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(w, http.StatusBadRequest, "nome obbligatorio")
		return
	}
	if !hexColor.MatchString(in.Color) {
		fail(w, http.StatusBadRequest, "colore non valido")
		return
	}
	if in.Style != "solid" && in.Style != "dashed" && in.Style != "dotted" {
		fail(w, http.StatusBadRequest, "tratto non valido")
		return
	}
	if in.Width < 1 || in.Width > 8 {
		in.Width = 2
	}
	if r.PathValue("id") == "" {
		var id int64
		err := s.st.Pool.QueryRow(r.Context(), `INSERT INTO link_types(name,color,style,width,position)
			VALUES($1,$2,$3,$4,(SELECT COALESCE(max(position),0)+1 FROM link_types)) RETURNING id`,
			in.Name, in.Color, in.Style, in.Width).Scan(&id)
		if err != nil {
			s.internal(w, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]int64{"id": id})
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE link_types SET name=$2,color=$3,style=$4,width=$5 WHERE id=$1`,
		id, in.Name, in.Color, in.Style, in.Width); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteLinkType elimina un tipo: i collegamenti restano, senza tipo.
func (s *Server) deleteLinkType(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM link_types WHERE id=$1`, id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

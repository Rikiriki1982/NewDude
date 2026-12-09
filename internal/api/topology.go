package api

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Anteprima dei dispositivi, livelli delle mappe e percorso nella rete.

// previewMetrics sono i valori mostrati nell'anteprima di un dispositivo.
var previewMetrics = []string{"cpu.load_pct", "mem.used_pct", "uptime_s", "temperature_c",
	"wireless.signal_dbm", "wireless.clients", "ppp.active", "dhcp.leases"}

type mapRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// deviceMetrics restituisce l'ultimo valore (degli ultimi 15 minuti) delle
// metriche di anteprima per ogni dispositivo.
func (s *Server) deviceMetrics(ctx context.Context, ids []int64) (map[int64]map[string]float64, error) {
	out := map[int64]map[string]float64{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.st.Pool.Query(ctx, `SELECT p.device_id, nm, v.value
		FROM probes p CROSS JOIN unnest($2::text[]) nm
		CROSS JOIN LATERAL (SELECT value FROM metrics
		                    WHERE probe_id=p.id AND name=nm AND time > now() - interval '15 minutes'
		                    ORDER BY time DESC LIMIT 1) v
		WHERE p.device_id = ANY($1) AND p.enabled`, ids, previewMetrics)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		var v float64
		if err := rows.Scan(&id, &name, &v); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]float64{}
		}
		out[id][name] = v
	}
	return out, rows.Err()
}

// deviceInfo è la descrizione letta dalle sonde (modello e versione).
func (s *Server) deviceInfo(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.st.Pool.Query(ctx, `SELECT DISTINCT ON (p.device_id) p.device_id, ps.message
		FROM probes p JOIN probe_state ps ON ps.probe_id=p.id
		WHERE p.device_id = ANY($1) AND p.kind IN ('routeros','uisp','snmp') AND ps.status='up' AND ps.message <> ''
		ORDER BY p.device_id, p.kind='routeros' DESC, p.kind='uisp' DESC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var m string
		if err := rows.Scan(&id, &m); err != nil {
			return nil, err
		}
		out[id] = m
	}
	return out, rows.Err()
}

// deviceMaps dice in quali mappe compare ogni dispositivo.
func (s *Server) deviceMaps(ctx context.Context, ids []int64) (map[int64][]mapRef, error) {
	out := map[int64][]mapRef{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.st.Pool.Query(ctx, `SELECT DISTINCT n.device_id, m.id, m.name FROM map_nodes n JOIN maps m ON m.id=n.map_id
		WHERE n.device_id = ANY($1) ORDER BY m.name`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var m mapRef
		if err := rows.Scan(&id, &m.ID, &m.Name); err != nil {
			return nil, err
		}
		out[id] = append(out[id], m)
	}
	return out, rows.Err()
}

// mapTrail restituisce le mappe "sopra" questa (quelle che hanno una
// sottomappa che rimanda qui) e il percorso dalla mappa più in alto.
func (s *Server) mapTrail(ctx context.Context, id int64) (parents, trail []mapRef, err error) {
	parentsOf := func(id int64) ([]mapRef, error) {
		rows, err := s.st.Pool.Query(ctx, `SELECT DISTINCT m.id, m.name FROM map_nodes n JOIN maps m ON m.id=n.map_id
			WHERE n.kind='submap' AND n.target_map_id=$1 AND n.map_id<>$1 ORDER BY m.name`, id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []mapRef
		for rows.Next() {
			var m mapRef
			if err := rows.Scan(&m.ID, &m.Name); err != nil {
				return nil, err
			}
			out = append(out, m)
		}
		return out, rows.Err()
	}
	parents, err = parentsOf(id)
	if err != nil {
		return nil, nil, err
	}
	// Risale scegliendo il genitore con meno genitori a sua volta (di solito
	// la mappa principale, es. BACKBONE), senza girare in tondo.
	seen := map[int64]bool{id: true}
	cur := parents
	for len(cur) > 0 && len(trail) < 8 {
		var best *mapRef
		var bestUp []mapRef
		for i := range cur {
			if seen[cur[i].ID] {
				continue
			}
			up, err := parentsOf(cur[i].ID)
			if err != nil {
				return nil, nil, err
			}
			if best == nil || len(up) < len(bestUp) {
				best, bestUp = &cur[i], up
			}
		}
		if best == nil {
			break
		}
		seen[best.ID] = true
		trail = append([]mapRef{*best}, trail...)
		cur = bestUp
	}
	return parents, trail, nil
}

type devicePreview struct {
	ID      int64              `json:"id"`
	Name    string             `json:"name"`
	Address string             `json:"address"`
	Kind    string             `json:"kind"`
	Status  string             `json:"status"`
	Info    string             `json:"info"`
	Metrics map[string]float64 `json:"metrics"`
	Maps    []mapRef           `json:"maps"`
}

// GET /api/devices/{id}/preview
func (s *Server) previewDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	p := devicePreview{ID: id}
	err := s.st.Pool.QueryRow(ctx, `WITH st(id,status) AS (`+deviceStatusSQL+`)
		SELECT d.name, d.address, d.kind, COALESCE(st.status,'unknown') FROM devices d LEFT JOIN st ON st.id=d.id WHERE d.id=$1`, id).
		Scan(&p.Name, &p.Address, &p.Kind, &p.Status)
	if err != nil {
		fail(w, http.StatusNotFound, "dispositivo non trovato")
		return
	}
	ids := []int64{id}
	m, err := s.deviceMetrics(ctx, ids)
	if err != nil {
		s.internal(w, err)
		return
	}
	info, err := s.deviceInfo(ctx, ids)
	if err != nil {
		s.internal(w, err)
		return
	}
	maps, err := s.deviceMaps(ctx, ids)
	if err != nil {
		s.internal(w, err)
		return
	}
	p.Metrics, p.Info, p.Maps = m[id], info[id], maps[id]
	if p.Metrics == nil {
		p.Metrics = map[string]float64{}
	}
	if p.Maps == nil {
		p.Maps = []mapRef{}
	}
	reply(w, p)
}

// Grafo dell'intera rete, unendo tutte le mappe.
//
// Ogni dispositivo è un solo nodo anche se compare in più mappe; ogni mappa
// richiamata come sottomappa è un nodo "sito". Un collegamento verso una
// sottomappa unisce il dispositivo al sito, e i dispositivi di una mappa che
// escono verso altre mappe sono uniti al sito della loro mappa: così si passa
// da un livello all'altro (Vigevano GW -> ponte -> sito Garlasco -> Garlasco).
// Le etichette usate come punti di giunzione vengono accorciate; le nuvole
// con lo stesso nome sono un solo nodo.

type topoNode struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // device, site, cloud, junction
	DeviceID *int64 `json:"device_id,omitempty"`
	MapID    *int64 `json:"map_id,omitempty"`
	Name     string `json:"name"`
	Address  string `json:"address,omitempty"`
	DevKind  string `json:"device_kind,omitempty"`
	Status   string `json:"status"`
	Clients  *int   `json:"clients,omitempty"`
}

type topoEdge struct {
	A    string  `json:"a"`
	B    string  `json:"b"`
	Kind *string `json:"kind"`
	// Hub: unione tra un sito e i dispositivi di confine della sua mappa.
	// Non è un collegamento fisico: il percorso lo usa solo se non c'è altro.
	Hub bool `json:"hub,omitempty"`
}

type edgeVal struct {
	kind *string
	hub  bool
}

type rawNode struct {
	id, mapID  int64
	kind       string
	device     *int64
	target     *int64
	label      string
	mapName    string
	targetName string
}

// GET /api/topology
func (s *Server) topology(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	nodes := map[string]*topoNode{}

	// Dispositivi con stato e client collegati.
	rows, err := s.st.Pool.Query(ctx, `WITH st(id,status) AS (`+deviceStatusSQL+`)
		SELECT d.id, d.name, d.address, d.kind, COALESCE(st.status,'unknown'),
		       (SELECT sum(v.value)::int FROM probes p CROSS JOIN unnest(ARRAY['wireless.clients','ppp.active']) nm
		        CROSS JOIN LATERAL (SELECT value FROM metrics WHERE probe_id=p.id AND name=nm
		                            AND time > now() - interval '15 minutes' ORDER BY time DESC LIMIT 1) v
		        WHERE p.device_id=d.id AND p.enabled AND p.kind IN ('routeros','uisp'))
		FROM devices d LEFT JOIN st ON st.id=d.id`)
	if err != nil {
		s.internal(w, err)
		return
	}
	devs := map[int64]*topoNode{}
	for rows.Next() {
		var id int64
		n := &topoNode{Kind: "device"}
		if err := rows.Scan(&id, &n.Name, &n.Address, &n.DevKind, &n.Status, &n.Clients); err != nil {
			rows.Close()
			s.internal(w, err)
			return
		}
		n.DeviceID = &id
		n.ID = "d" + strconv.FormatInt(id, 10)
		devs[id] = n
	}
	rows.Close()

	rows, err = s.st.Pool.Query(ctx, `SELECT n.id, n.map_id, n.kind, n.device_id, n.target_map_id, COALESCE(n.label,''), m.name, COALESCE(tm.name,'')
		FROM map_nodes n JOIN maps m ON m.id=n.map_id LEFT JOIN maps tm ON tm.id=n.target_map_id`)
	if err != nil {
		s.internal(w, err)
		return
	}
	raw := map[int64]*rawNode{}
	for rows.Next() {
		n := &rawNode{}
		if err := rows.Scan(&n.id, &n.mapID, &n.kind, &n.device, &n.target, &n.label, &n.mapName, &n.targetName); err != nil {
			rows.Close()
			s.internal(w, err)
			return
		}
		raw[n.id] = n
	}
	rows.Close()

	type rawLink struct {
		a, b int64
		kind *string
	}
	var links []rawLink
	rows, err = s.st.Pool.Query(ctx, `SELECT node_a, node_b, kind FROM map_links`)
	if err != nil {
		s.internal(w, err)
		return
	}
	for rows.Next() {
		var l rawLink
		if err := rows.Scan(&l.a, &l.b, &l.kind); err != nil {
			rows.Close()
			s.internal(w, err)
			return
		}
		links = append(links, l)
	}
	rows.Close()

	// Etichette collegate tra loro: un solo punto di giunzione.
	parent := map[int64]int64{}
	var find func(int64) int64
	find = func(x int64) int64 {
		if p, ok := parent[x]; ok && p != x {
			r := find(p)
			parent[x] = r
			return r
		}
		return x
	}
	for _, l := range links {
		a, b := raw[l.a], raw[l.b]
		if a != nil && b != nil && a.kind == "label" && b.kind == "label" {
			parent[find(l.a)] = find(l.b)
		}
	}

	keyOf := func(n *rawNode) string {
		switch n.kind {
		case "device":
			if n.device != nil && devs[*n.device] != nil {
				return devs[*n.device].ID
			}
		case "submap":
			if n.target != nil {
				return "m" + strconv.FormatInt(*n.target, 10)
			}
		case "cloud":
			if n.label != "" {
				return "c:" + strings.ToLower(strings.TrimSpace(n.label))
			}
			return "c" + strconv.FormatInt(n.id, 10)
		case "label":
			return "j" + strconv.FormatInt(find(n.id), 10)
		}
		return ""
	}
	use := func(key string, n *rawNode) {
		if nodes[key] != nil {
			return
		}
		switch {
		case key[0] == 'd':
			nodes[key] = devs[*n.device]
		case key[0] == 'm':
			id := *n.target
			nodes[key] = &topoNode{ID: key, Kind: "site", MapID: &id, Name: n.targetName, Status: "unknown"}
		case key[0] == 'c':
			nodes[key] = &topoNode{ID: key, Kind: "cloud", Name: n.label, Status: "unknown"}
		default:
			nodes[key] = &topoNode{ID: key, Kind: "junction", Name: n.label, Status: "unknown"}
		}
	}

	edges := map[edgeKey]edgeVal{}
	addEdge := func(a, b string, kind *string, hub bool) {
		if a == "" || b == "" || a == b {
			return
		}
		k := ordered(a, b)
		old, ok := edges[k]
		switch {
		case !ok, old.hub && !hub:
			edges[k] = edgeVal{kind, hub}
		case old.kind == nil && kind != nil:
			old.kind = kind
			edges[k] = old
		}
	}
	for _, l := range links {
		a, b := raw[l.a], raw[l.b]
		if a == nil || b == nil {
			continue
		}
		ka, kb := keyOf(a), keyOf(b)
		if ka == "" || kb == "" {
			continue
		}
		use(ka, a)
		use(kb, b)
		addEdge(ka, kb, l.kind, false)
	}

	// Giunzioni con due sole estremità: collegamento diretto.
	adj := map[string][]string{}
	for e := range edges {
		adj[e.a] = append(adj[e.a], e.b)
		adj[e.b] = append(adj[e.b], e.a)
	}
	for key, n := range nodes {
		if n.Kind != "junction" {
			continue
		}
		nb := adj[key]
		if len(nb) == 2 {
			k1 := edges[ordered(key, nb[0])]
			k2 := edges[ordered(key, nb[1])]
			kind := k1.kind
			if kind == nil {
				kind = k2.kind
			}
			delete(edges, ordered(key, nb[0]))
			delete(edges, ordered(key, nb[1]))
			addEdge(nb[0], nb[1], kind, k1.hub && k2.hub)
			delete(nodes, key)
		} else if len(nb) < 2 {
			for _, o := range nb {
				delete(edges, ordered(key, o))
			}
			delete(nodes, key)
		}
	}

	// Collegamenti tra un dispositivo e un sito: il dispositivo esce dalla
	// sua mappa verso un'altra.
	devMaps := map[string]map[int64]bool{}
	for _, n := range raw {
		if n.kind == "device" {
			if k := keyOf(n); k != "" {
				if devMaps[k] == nil {
					devMaps[k] = map[int64]bool{}
				}
				devMaps[k][n.mapID] = true
			}
		}
	}
	type portal struct {
		dev, site string
		from, to  int64
		kind      *string
	}
	var portals []portal
	border := map[int64]map[string]bool{}
	for k, v := range edges {
		if v.hub {
			continue
		}
		for _, p := range [][2]string{{k.a, k.b}, {k.b, k.a}} {
			dev, site := nodes[p[0]], nodes[p[1]]
			if dev == nil || site == nil || dev.Kind != "device" || site.Kind != "site" {
				continue
			}
			for from := range devMaps[p[0]] {
				if from == *site.MapID {
					continue
				}
				portals = append(portals, portal{p[0], p[1], from, *site.MapID, v.kind})
				if border[from] == nil {
					border[from] = map[string]bool{}
				}
				border[from][p[0]] = true
			}
		}
	}
	sort.Slice(portals, func(i, j int) bool { return portals[i].dev+portals[i].site < portals[j].dev+portals[j].site })

	// Le due metà di un ponte: nella mappa A il lato M va verso la sottomappa
	// B, nella mappa B il lato S va verso la sottomappa A. Si uniscono M e S
	// direttamente; il collegamento verso il sito resta solo come ripiego.
	sameKind := func(a, b *string) bool { return a == nil || b == nil || *a == *b }
	for i, p := range portals {
		for _, q := range portals[i+1:] {
			if p.from == q.to && p.to == q.from && p.dev != q.dev && sameKind(p.kind, q.kind) {
				kind := p.kind
				if kind == nil {
					kind = q.kind
				}
				addEdge(p.dev, q.dev, kind, false)
				for _, x := range []portal{p, q} {
					k := ordered(x.dev, x.site)
					if e, ok := edges[k]; ok {
						e.hub = true
						edges[k] = e
					}
				}
			}
		}
	}

	// I dispositivi di confine di una mappa richiamata come sito sono uniti al sito.
	for mapID, devKeys := range border {
		site := "m" + strconv.FormatInt(mapID, 10)
		if nodes[site] == nil {
			continue
		}
		for k := range devKeys {
			addEdge(site, k, nil, true)
		}
	}

	// Anche i dispositivi che non sono su nessuna mappa, così si possono cercare.
	for _, d := range devs {
		if nodes[d.ID] == nil {
			nodes[d.ID] = d
		}
	}

	outN := make([]*topoNode, 0, len(nodes))
	for _, n := range nodes {
		outN = append(outN, n)
	}
	sort.Slice(outN, func(i, j int) bool { return outN[i].ID < outN[j].ID })
	outE := make([]topoEdge, 0, len(edges))
	for e, k := range edges {
		if nodes[e.a] == nil || nodes[e.b] == nil {
			continue
		}
		outE = append(outE, topoEdge{A: e.a, B: e.b, Kind: k.kind, Hub: k.hub})
	}
	sort.Slice(outE, func(i, j int) bool {
		if outE[i].A != outE[j].A {
			return outE[i].A < outE[j].A
		}
		return outE[i].B < outE[j].B
	})
	reply(w, map[string]any{"nodes": outN, "edges": outE})
}

type edgeKey struct{ a, b string }

func ordered(a, b string) edgeKey {
	if a > b {
		a, b = b, a
	}
	return edgeKey{a, b}
}

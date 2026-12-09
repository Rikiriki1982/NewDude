package api

import (
	"net/http"
	"sort"
	"strconv"
)

// Punti singoli di guasto: dispositivi che, se cadono, isolano dal gateway
// principale una parte della rete (nodi di articolazione del grafo, algoritmo
// di Tarjan). Per ognuno: quanti dispositivi e quanti client restano isolati.

type spofRow struct {
	DeviceID int64  `json:"device_id"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Status   string `json:"status"`
	Devices  int    `json:"devices"` // dispositivi isolati se cade
	Clients  int    `json:"clients"` // client degli AP isolati (+ sessioni PPP)
}

type cutInfo struct{ devices, clients int }

// articulation restituisce, per ogni nodo che separa qualcosa dalla radice,
// quanti dispositivi e client resterebbero isolati.
func articulation(root string, nodes []*topoNode, edges []topoEdge) map[string]cutInfo {
	byID := map[string]*topoNode{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	adj := map[string][]string{}
	for _, e := range edges {
		adj[e.A] = append(adj[e.A], e.B)
		adj[e.B] = append(adj[e.B], e.A)
	}
	for k := range adj {
		sort.Strings(adj[k])
	}
	weight := func(id string) cutInfo {
		n := byID[id]
		if n == nil || n.Kind != "device" {
			return cutInfo{}
		}
		c := cutInfo{devices: 1}
		if v, ok := n.Metrics["wireless.clients"]; ok && v > 1 {
			c.clients += int(v)
		}
		if v, ok := n.Metrics["ppp.active"]; ok {
			c.clients += int(v)
		}
		return c
	}

	disc, low := map[string]int{}, map[string]int{}
	sub := map[string]cutInfo{}
	out := map[string]cutInfo{}
	t := 0
	type frame struct {
		v, parent string
		i         int
	}
	if _, ok := byID[root]; !ok {
		return out
	}
	disc[root], low[root] = t, t
	sub[root] = weight(root)
	stack := []frame{{v: root}}
	for len(stack) > 0 {
		f := &stack[len(stack)-1]
		if f.i < len(adj[f.v]) {
			w := adj[f.v][f.i]
			f.i++
			if w == f.parent {
				continue
			}
			if _, seen := disc[w]; seen {
				if disc[w] < low[f.v] {
					low[f.v] = disc[w]
				}
				continue
			}
			t++
			disc[w], low[w] = t, t
			sub[w] = weight(w)
			stack = append(stack, frame{v: w, parent: f.v})
			continue
		}
		// Chiusura di v: aggiorna il padre.
		v, p := f.v, f.parent
		stack = stack[:len(stack)-1]
		if p == "" {
			continue
		}
		if low[v] < low[p] {
			low[p] = low[v]
		}
		s := sub[p]
		s.devices += sub[v].devices
		s.clients += sub[v].clients
		sub[p] = s
		if p != root && low[v] >= disc[p] {
			c := out[p]
			c.devices += sub[v].devices
			c.clients += sub[v].clients
			out[p] = c
		}
	}
	return out
}

// GET /api/topology/spof
func (s *Server) topologySpof(w http.ResponseWriter, r *http.Request) {
	root, err := s.rootDevice(r.Context())
	if err != nil {
		s.internal(w, err)
		return
	}
	if root == 0 {
		reply(w, map[string]any{"root": 0, "items": []spofRow{}})
		return
	}
	nodes, edges, err := s.buildTopology(r.Context())
	if err != nil {
		s.internal(w, err)
		return
	}
	// I collegamenti "di comodo" tra un dispositivo e la sede della sua mappa
	// non sono cavi o ponti veri: farebbero da scorciatoia attraverso la sede.
	real := edges[:0:0]
	for _, e := range edges {
		if !e.Hub {
			real = append(real, e)
		}
	}
	cuts := articulation("d"+strconv.FormatInt(root, 10), nodes, real)
	items := []spofRow{}
	for _, n := range nodes {
		c, ok := cuts[n.ID]
		if !ok || n.Kind != "device" || c.devices == 0 {
			continue
		}
		items = append(items, spofRow{DeviceID: *n.DeviceID, Name: n.Name, Address: n.Address, Status: n.Status,
			Devices: c.devices, Clients: c.clients})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Devices != items[j].Devices {
			return items[i].Devices > items[j].Devices
		}
		return items[i].Name < items[j].Name
	})
	reply(w, map[string]any{"root": root, "items": items})
}

package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Confronto tra le mappe (disegnate, anche importate dal Dude) e la rete reale
// vista dagli apparati: vicini MNDP/LLDP/CDP letti via API RouterOS.
//
//   - confermati: collegamento sulla mappa e i due apparati si vedono;
//   - non confermati: sulla mappa c'è, ma chi ha i dati dei vicini non vede l'altro;
//   - mancanti: due apparati si vedono come vicini ma sulla mappa non sono collegati;
//   - sconosciuti: vicini che non corrispondono a nessun dispositivo di NewDude.

type diffLink struct {
	A     string `json:"a"`
	AID   int64  `json:"a_id"`
	B     string `json:"b"`
	BID   int64  `json:"b_id"`
	Iface string `json:"iface,omitempty"`
}

type diffUnknown struct {
	Seen     string `json:"seen_by"`
	SeenID   int64  `json:"seen_by_id"`
	Iface    string `json:"iface"`
	Identity string `json:"identity"`
	Address  string `json:"address"`
	MAC      string `json:"mac"`
	Platform string `json:"platform"`
	Board    string `json:"board"`
}

// GET /api/topology/diff
func (s *Server) topologyDiff(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	type dv struct {
		id         int64
		name, addr string
		mac        string
	}
	devs := map[int64]dv{}
	byAddr, byMAC, byName := map[string]int64{}, map[string]int64{}, map[string]int64{}
	rows, err := s.st.Pool.Query(ctx, `SELECT id, name, lower(address), upper(COALESCE(mac,'')) FROM devices`)
	if err != nil {
		s.internal(w, err)
		return
	}
	for rows.Next() {
		var d dv
		if err := rows.Scan(&d.id, &d.name, &d.addr, &d.mac); err != nil {
			rows.Close()
			s.internal(w, err)
			return
		}
		devs[d.id] = d
		byAddr[d.addr] = d.id
		if d.mac != "" {
			byMAC[d.mac] = d.id
		}
		byName[strings.ToLower(d.name)] = d.id
	}
	rows.Close()

	type nb struct {
		dev                                      int64
		iface, mac, addr, identity, platf, board string
	}
	var nbs []nb
	rows, err = s.st.Pool.Query(ctx, `SELECT device_id, iface, mac, COALESCE(address,''), COALESCE(identity,''),
		COALESCE(platform,''), COALESCE(board,'') FROM neighbors WHERE seen_at > now() - interval '1 day'`)
	if err != nil {
		s.internal(w, err)
		return
	}
	for rows.Next() {
		var n nb
		if err := rows.Scan(&n.dev, &n.iface, &n.mac, &n.addr, &n.identity, &n.platf, &n.board); err != nil {
			rows.Close()
			s.internal(w, err)
			return
		}
		nbs = append(nbs, n)
	}
	rows.Close()

	withData := map[int64]bool{}
	sees := map[[2]int64]string{} // (chi vede, chi è visto) -> interfaccia
	var unknown []diffUnknown
	for _, n := range nbs {
		withData[n.dev] = true
		other, ok := byAddr[strings.ToLower(n.addr)]
		if !ok || n.addr == "" {
			other, ok = byMAC[strings.ToUpper(n.mac)]
		}
		if !ok && n.identity != "" {
			other, ok = byName[strings.ToLower(n.identity)]
		}
		if !ok {
			unknown = append(unknown, diffUnknown{Seen: devs[n.dev].name, SeenID: n.dev, Iface: n.iface, Identity: n.identity,
				Address: n.addr, MAC: n.mac, Platform: n.platf, Board: n.board})
			continue
		}
		if other != n.dev {
			sees[[2]int64{n.dev, other}] = n.iface
		}
	}

	_, edges, err := s.buildTopology(ctx)
	if err != nil {
		s.internal(w, err)
		return
	}
	devOf := func(key string) (int64, bool) {
		if !strings.HasPrefix(key, "d") {
			return 0, false
		}
		id, err := strconv.ParseInt(key[1:], 10, 64)
		return id, err == nil
	}
	onMap := map[[2]int64]bool{}
	var confirmed, unconfirmed []diffLink
	for _, e := range edges {
		if e.Hub {
			continue
		}
		a, okA := devOf(e.A)
		b, okB := devOf(e.B)
		if !okA || !okB {
			continue
		}
		onMap[[2]int64{a, b}], onMap[[2]int64{b, a}] = true, true
		if !withData[a] && !withData[b] {
			continue // nessuno dei due ci dice chi vede: non si può verificare
		}
		l := diffLink{A: devs[a].name, AID: a, B: devs[b].name, BID: b}
		if iface, ok := sees[[2]int64{a, b}]; ok {
			l.Iface = iface
			confirmed = append(confirmed, l)
		} else if iface, ok := sees[[2]int64{b, a}]; ok {
			l.Iface = iface
			confirmed = append(confirmed, l)
		} else {
			unconfirmed = append(unconfirmed, l)
		}
	}
	var missing []diffLink
	done := map[[2]int64]bool{}
	for k, iface := range sees {
		if onMap[k] || done[k] || done[[2]int64{k[1], k[0]}] {
			continue
		}
		done[k] = true
		missing = append(missing, diffLink{A: devs[k[0]].name, AID: k[0], B: devs[k[1]].name, BID: k[1], Iface: iface})
	}
	byName2 := func(l []diffLink) {
		sort.Slice(l, func(i, j int) bool { return l[i].A+l[i].B < l[j].A+l[j].B })
	}
	byName2(confirmed)
	byName2(unconfirmed)
	byName2(missing)
	sort.Slice(unknown, func(i, j int) bool { return unknown[i].Seen+unknown[i].Identity < unknown[j].Seen+unknown[j].Identity })
	nz := func(l []diffLink) []diffLink {
		if l == nil {
			return []diffLink{}
		}
		return l
	}
	if unknown == nil {
		unknown = []diffUnknown{}
	}
	reply(w, map[string]any{
		"devices_with_data": len(withData), "devices": len(devs),
		"confirmed": nz(confirmed), "unconfirmed": nz(unconfirmed), "missing": nz(missing), "unknown": unknown,
	})
}

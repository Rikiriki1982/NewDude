package uisp

import (
	"context"
	"math"
	"sort"

	"github.com/jackc/pgx/v5"
)

// Mappe automatiche AP -> client.
//
// UISP indica per ogni client (station) l'AP a cui è agganciato
// (attributes.apDevice). Da qui NewDude genera una mappa per ogni sito UISP
// degli AP: ogni AP con i suoi client disposti in cerchio e un collegamento
// AP -> client. A ogni sincronizzazione i collegamenti vengono ricalcolati
// (un client che cambia AP si sposta), mentre le posizioni dei nodi già sulla
// mappa non vengono toccate: se l'utente li sposta a mano, restano lì.

type cluster struct {
	ap      Device
	clients []Device
}

type site struct {
	key, name string
	aps       []*cluster
}

// groupTopology raggruppa AP e client per sito dell'AP. Considera solo
// dispositivi già importati (presenti in ids).
func groupTopology(devs []Device, ids map[string]int64) []*site {
	byID := map[string]Device{}
	for _, d := range devs {
		if _, ok := ids[d.Identification.ID]; ok {
			byID[d.Identification.ID] = d
		}
	}
	clusters := map[string]*cluster{}
	get := func(ap Device) *cluster {
		c := clusters[ap.Identification.ID]
		if c == nil {
			c = &cluster{ap: ap}
			clusters[ap.Identification.ID] = c
		}
		return c
	}
	for _, d := range byID {
		if d.IsAP() {
			get(d)
		}
		if apID := d.APID(); apID != "" {
			if ap, ok := byID[apID]; ok {
				c := get(ap)
				c.clients = append(c.clients, d)
			}
		}
	}
	sites := map[string]*site{}
	for _, c := range clusters {
		sort.Slice(c.clients, func(i, j int) bool { return c.clients[i].Name() < c.clients[j].Name() })
		k := c.ap.SiteKey()
		s := sites[k]
		if s == nil {
			s = &site{key: k, name: c.ap.SiteName()}
			sites[k] = s
		}
		s.aps = append(s.aps, c)
	}
	out := make([]*site, 0, len(sites))
	for _, s := range sites {
		sort.Slice(s.aps, func(i, j int) bool { return s.aps[i].ap.Name() < s.aps[j].ap.Name() })
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// ringRadius sceglie il raggio del cerchio dei client in modo che i nodi
// non si sovrappongano (circa 170 px di arco per client).
func ringRadius(n int) float64 {
	return math.Max(260, float64(n)*170/(2*math.Pi))
}

type node struct {
	id   int64
	x, y float64
}

func buildMaps(ctx context.Context, tx pgx.Tx, integ int64, devs []Device, ids map[string]int64, gone map[string]bool) (maps, links int, err error) {
	for _, s := range groupTopology(devs, ids) {
		key := s.key
		if key == "" {
			key = "-"
		}
		if gone["map:"+key] { // eliminata a mano in NewDude
			continue
		}
		var mapID int64
		err = tx.QueryRow(ctx, `
			INSERT INTO maps(name,integration_id,external_key) VALUES($1,$2,$3)
			ON CONFLICT (integration_id, external_key) WHERE integration_id IS NOT NULL
			DO UPDATE SET name=EXCLUDED.name RETURNING id`,
			"UISP · "+s.name, integ, key).Scan(&mapID)
		if err != nil {
			return
		}
		maps++

		// Nodi già presenti: le loro posizioni non si toccano.
		have := map[int64]node{}
		rows, qerr := tx.Query(ctx, `SELECT device_id,id,x,y FROM map_nodes WHERE map_id=$1 AND device_id IS NOT NULL`, mapID)
		if qerr != nil {
			return maps, links, qerr
		}
		maxX := math.Inf(-1)
		for rows.Next() {
			var dev int64
			var n node
			if err = rows.Scan(&dev, &n.id, &n.x, &n.y); err != nil {
				rows.Close()
				return
			}
			have[dev] = n
			maxX = math.Max(maxX, n.x)
		}
		rows.Close()
		cursor := 0.0
		if len(have) > 0 {
			cursor = maxX + 300
		}

		add := func(dev int64, x, y float64) (node, error) {
			if n, ok := have[dev]; ok {
				return n, nil
			}
			n := node{x: math.Round(x), y: math.Round(y)}
			err := tx.QueryRow(ctx, `INSERT INTO map_nodes(map_id,device_id,x,y) VALUES($1,$2,$3,$4) RETURNING id`,
				mapID, dev, n.x, n.y).Scan(&n.id)
			have[dev] = n
			return n, err
		}

		members := []int64{}
		type pair struct{ a, b int64 }
		var pairs []pair
		for _, c := range s.aps {
			r := ringRadius(len(c.clients))
			apDev := ids[c.ap.Identification.ID]
			_, existed := have[apDev]
			apNode, aerr := add(apDev, cursor+r, r+80)
			if aerr != nil {
				return maps, links, aerr
			}
			if !existed {
				cursor += 2*r + 200
			}
			members = append(members, apDev)
			for i, cl := range c.clients {
				a := 2*math.Pi*float64(i)/float64(len(c.clients)) - math.Pi/2
				clDev := ids[cl.Identification.ID]
				cn, cerr := add(clDev, apNode.x+r*math.Cos(a), apNode.y+r*math.Sin(a))
				if cerr != nil {
					return maps, links, cerr
				}
				members = append(members, clDev)
				pairs = append(pairs, pair{apNode.id, cn.id})
			}
		}

		// Collegamenti automatici: si ricalcolano da zero.
		if _, err = tx.Exec(ctx, `DELETE FROM map_links WHERE map_id=$1 AND auto`, mapID); err != nil {
			return
		}
		for _, p := range pairs {
			if _, err = tx.Exec(ctx, `INSERT INTO map_links(map_id,node_a,node_b,auto,type_id) VALUES($1,$2,$3,true,(SELECT id FROM link_types WHERE key='wireless'))`, mapID, p.a, p.b); err != nil {
				return
			}
			links++
		}
		// Toglie dalla mappa i dispositivi UISP che non appartengono più a
		// questo sito (es. client passato a un AP di un altro sito). I
		// dispositivi aggiunti a mano da altre fonti restano.
		if _, err = tx.Exec(ctx, `DELETE FROM map_nodes n USING devices d
			WHERE n.map_id=$1 AND d.id=n.device_id AND d.integration_id=$2 AND NOT (n.device_id = ANY($3))`,
			mapID, integ, members); err != nil {
			return
		}
	}
	return
}

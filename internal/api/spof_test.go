package api

import "testing"

func TestArticulation(t *testing.T) {
	dev := func(id string, clients float64) *topoNode {
		n := &topoNode{ID: id, Kind: "device"}
		if clients > 0 {
			n.Metrics = map[string]float64{"wireless.clients": clients}
		}
		return n
	}
	// 1(gw) - 2 - 3(ptp) - 4(ap, 20 client) - 5 ; 1 - 6 - 2 (anello: 2 non e' critico per 6)
	nodes := []*topoNode{dev("d1", 0), dev("d2", 0), dev("d3", 0), dev("d4", 20), dev("d5", 0), dev("d6", 0)}
	edges := []topoEdge{{A: "d1", B: "d2"}, {A: "d2", B: "d3"}, {A: "d3", B: "d4"}, {A: "d4", B: "d5"}, {A: "d1", B: "d6"}, {A: "d6", B: "d2"}}
	got := articulation("d1", nodes, edges)
	want := map[string]cutInfo{"d2": {3, 20}, "d3": {2, 20}, "d4": {1, 0}}
	if len(got) != len(want) {
		t.Fatalf("punti critici %v, attesi %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %v, atteso %v", k, got[k], v)
		}
	}
}
package probe

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"
)

func TestParseUptime(t *testing.T) {
	cases := map[string]time.Duration{
		"2w1d5h44m12s": 15*24*time.Hour + 5*time.Hour + 44*time.Minute + 12*time.Second,
		"45s":          45 * time.Second,
		"3d":           72 * time.Hour,
	}
	for in, want := range cases {
		got, ok := ParseUptime(in)
		if !ok || got != want {
			t.Errorf("ParseUptime(%q) = %v,%v; want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "12", "1x"} {
		if _, ok := ParseUptime(bad); ok {
			t.Errorf("ParseUptime(%q) avrebbe dovuto fallire", bad)
		}
	}
}

func fakeRouter(t *testing.T, status int) (store.ProbeSpec, func()) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "u" || p != "p" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		switch r.URL.Path {
		case "/rest/system/resource":
			json.NewEncoder(w).Encode(map[string]string{"cpu-load": "12", "free-memory": "25", "total-memory": "100", "uptime": "1h", "version": "7.16", "board-name": "hAP"})
		case "/rest/interface":
			json.NewEncoder(w).Encode([]map[string]string{
				{"name": "ether1", "rx-byte": "1000", "tx-byte": "2000", "running": "true", "disabled": "false"},
				{"name": "ether2", "rx-byte": "1", "tx-byte": "1", "running": "false", "disabled": "true"},
			})
		}
	}))
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	pn, _ := strconv.Atoi(port)
	return store.ProbeSpec{Address: host, APIPort: pn, APIScheme: "http", APIUser: "u", APIPass: "p", Timeout: 2 * time.Second}, srv.Close
}

func TestRouterOSUp(t *testing.T) {
	spec, done := fakeRouter(t, 200)
	defer done()
	res := NewRouterOS().Probe(context.Background(), spec)
	if res.Status != StatusUp {
		t.Fatalf("status %s: %s", res.Status, res.Message)
	}
	got := map[string]float64{}
	for _, s := range res.Samples {
		got[s.Name] = s.Value
	}
	want := map[string]float64{"cpu.load_pct": 12, "mem.used_pct": 75, "uptime_s": 3600, "if.ether1.rx_bytes": 1000, "if.ether1.tx_bytes": 2000, "if.ether1.running": 1}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, atteso %v", k, got[k], v)
		}
	}
	if _, ok := got["if.ether2.rx_bytes"]; ok {
		t.Error("le interfacce disabilitate non vanno raccolte")
	}
	if res.Message != "hAP 7.16" {
		t.Errorf("messaggio %q", res.Message)
	}
}

func TestRouterOSDown(t *testing.T) {
	spec, done := fakeRouter(t, 503)
	defer done()
	if res := NewRouterOS().Probe(context.Background(), spec); res.Status != StatusDown {
		t.Fatalf("atteso down, ottenuto %s", res.Status)
	}
}

func TestTCP(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	spec := store.ProbeSpec{Address: "127.0.0.1", Port: port, Timeout: time.Second}
	if r := (TCP{}).Probe(context.Background(), spec); r.Status != StatusUp {
		t.Fatalf("porta aperta: %s %s", r.Status, r.Message)
	}
	ln.Close()
	if r := (TCP{}).Probe(context.Background(), spec); r.Status != StatusDown {
		t.Fatalf("porta chiusa: %s", r.Status)
	}
}

func TestUISP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"ipAddress":"10.0.0.2","identification":{"id":"a1","name":"AP","modelName":"LiteAP GPS","firmwareVersion":"8.7.11"},"overview":{"status":"active","cpu":12,"ram":40,"signal":-60}},
			{"ipAddress":"10.0.0.3","identification":{"id":"b2","name":"CPE"},"overview":{"status":"disconnected"}}]`))
	}))
	defer srv.Close()
	u := NewUISP()
	spec := store.ProbeSpec{ExternalID: "a1", UISPURL: srv.URL, UISPToken: "t", Timeout: time.Second}
	r := u.Probe(context.Background(), spec)
	if r.Status != StatusUp || len(r.Samples) != 3 || r.Message != "LiteAP GPS 8.7.11" {
		t.Fatalf("%+v", r)
	}
	spec.ExternalID = "b2"
	if r := u.Probe(context.Background(), spec); r.Status != StatusDown || r.Message != "stato UISP: disconnected" {
		t.Fatalf("%+v", r)
	}
	spec.ExternalID = "zz"
	if r := u.Probe(context.Background(), spec); r.Status != StatusUnknown {
		t.Fatalf("%+v", r)
	}
}

package uisp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Risposta ridotta nel formato di /nms/api/v2.1/devices.
const sample = `[
 {"enabled":true,"ipAddress":"10.10.0.2/24",
  "identification":{"id":"a1","name":"Torre Nord AP","mac":"fc:ec:da:11:22:33","model":"LAP-GPS","modelName":"LiteAP GPS","firmwareVersion":"8.7.11","type":"airMax","site":{"name":"Torre Nord"}},
  "overview":{"status":"active","cpu":12,"ram":48.5,"uptime":86400,"signal":-58,"temperature":41},
  "interfaces":[{"identification":{"name":"eth0","type":"eth"},"statistics":{"rxrate":902360,"txrate":5064}},
   {"identification":{"name":"main","type":"wlan"},"statistics":{"rxrate":10928,"txrate":986360},"wireless":{"key":"segreta"}}]},
 {"enabled":true,"ipAddress":"10.10.0.3",
  "identification":{"id":"b2","hostname":"cliente-rossi","modelName":"NanoStation 5AC"},
  "overview":{"status":"disconnected"}}
]`

func fake(t *testing.T, hits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/nms/api/v2.1/devices" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-auth-token") != "tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if hits != nil {
			hits.Add(1)
		}
		w.Write([]byte(sample))
	}))
}

func TestDevices(t *testing.T) {
	srv := fake(t, nil)
	defer srv.Close()
	devs, err := Devices(context.Background(), Config{URL: srv.URL + "/", Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 {
		t.Fatalf("attesi 2 dispositivi, %d", len(devs))
	}
	d := devs[0]
	if d.Name() != "Torre Nord AP" || d.Address() != "10.10.0.2" || d.Model() != "LiteAP GPS" || *d.Overview.Signal != -58 {
		t.Fatalf("decodifica errata: %+v", d)
	}
	if rx, tx := d.Traffic(); rx == nil || *rx != 10928 || *tx != 986360 {
		t.Fatalf("traffico della radio errato: %v %v", rx, tx)
	}
	if rx, _ := devs[1].Traffic(); rx != nil {
		t.Fatal("senza interfacce non c'è traffico")
	}
	if devs[1].Name() != "cliente-rossi" || devs[1].Overview.CPU != nil {
		t.Fatalf("secondo dispositivo errato: %+v", devs[1])
	}
	if _, err := Devices(context.Background(), Config{URL: srv.URL, Token: "sbagliato"}); err == nil {
		t.Fatal("un token sbagliato deve dare errore")
	}
}

func TestCacheSharesRequests(t *testing.T) {
	var hits atomic.Int32
	srv := fake(t, &hits)
	defer srv.Close()
	c := NewCache(time.Minute)
	cfg := Config{URL: srv.URL, Token: "tok"}
	for i := 0; i < 50; i++ {
		id := "a1"
		if i%2 == 1 {
			id = "b2"
		}
		if _, ok, err := c.Get(context.Background(), cfg, id); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("attesa 1 richiesta a UISP, fatte %d", hits.Load())
	}
	if _, ok, _ := c.Get(context.Background(), cfg, "zzz"); ok {
		t.Fatal("id inesistente trovato")
	}
}

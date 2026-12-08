// Il simulatore avvia N finti router RouterOS (API REST via HTTP) su porte
// consecutive di 127.0.0.1, per provare il poller con molti dispositivi.
//
//	simulator -n 500 -seed   # avvia 500 dispositivi e li registra nel DB
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"
)

func main() {
	n := flag.Int("n", 100, "numero di dispositivi simulati")
	base := flag.Int("port", 20000, "prima porta")
	failPct := flag.Float64("fail", 2, "percentuale di dispositivi che vanno giù a turno")
	latency := flag.Int("latency", 0, "latenza massima di risposta in ms (casuale)")
	hang := flag.Bool("hang", false, "i dispositivi guasti non rispondono invece di dare errore")
	seed := flag.Bool("seed", false, "registra dispositivi e sonde nel database")
	interval := flag.Int("interval", 30, "intervallo delle sonde in secondi (con -seed)")
	dsn := flag.String("db", envOr("DATABASE_URL", "postgres://dude:dude@localhost:5432/dude?sslmode=disable"), "database")
	flag.Parse()

	start := time.Now()
	for i := 0; i < *n; i++ {
		port := *base + i
		dev := &device{id: i, start: start, failPct: *failPct, latency: *latency, hang: *hang}
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			log.Fatalf("porta %d: %v", port, err)
		}
		go http.Serve(ln, dev)
	}
	log.Printf("%d dispositivi simulati su 127.0.0.1:%d-%d", *n, *base, *base+*n-1)

	if *seed {
		if err := seedDB(*dsn, *n, *base, *interval); err != nil {
			log.Fatalf("seed: %v", err)
		}
		log.Printf("registrati %d dispositivi con 2 sonde ciascuno", *n)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	<-ctx.Done()
}

type device struct {
	id      int
	start   time.Time
	failPct float64
	latency int
	hang    bool
}

// Un dispositivo "guasto" risponde 503 per un minuto ogni tanto.
func (d *device) broken() bool {
	minute := int(time.Since(d.start).Minutes())
	r := rand.New(rand.NewPCG(uint64(d.id), uint64(minute)))
	return r.Float64()*100 < d.failPct
}

func (d *device) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if u, p, ok := r.BasicAuth(); !ok || u != "monitor" || p != "monitor" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if d.latency > 0 {
		time.Sleep(time.Duration(rand.IntN(d.latency)) * time.Millisecond)
	}
	if d.broken() {
		if d.hang { // simula un router irraggiungibile: il poller va in timeout
			<-r.Context().Done()
			return
		}
		http.Error(w, "simulated failure", http.StatusServiceUnavailable)
		return
	}
	up := time.Since(d.start)
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/rest/system/resource":
		total := 268435456
		json.NewEncoder(w).Encode(map[string]string{
			"cpu-load":     strconv.Itoa(rand.IntN(40)),
			"free-memory":  strconv.Itoa(total/2 + rand.IntN(total/4)),
			"total-memory": strconv.Itoa(total),
			"uptime":       fmt.Sprintf("%dh%dm%ds", int(up.Hours()), int(up.Minutes())%60, int(up.Seconds())%60),
			"version":      "7.16.1 (stable)",
			"board-name":   "SIM-RB" + strconv.Itoa(d.id),
		})
	case "/rest/interface":
		secs := up.Seconds()
		var out []map[string]string
		for i := 1; i <= 5; i++ {
			out = append(out, map[string]string{
				".id": "*" + strconv.Itoa(i), "name": "ether" + strconv.Itoa(i), "type": "ether",
				"rx-byte": strconv.FormatInt(int64(secs*float64(1000*i*(d.id+1))), 10),
				"tx-byte": strconv.FormatInt(int64(secs*float64(500*i*(d.id+1))), 10),
				"running": strconv.FormatBool(i != 5), "disabled": "false",
			})
		}
		json.NewEncoder(w).Encode(out)
	default:
		http.NotFound(w, r)
	}
}

func seedDB(dsn string, n, base, interval int) error {
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return err
	}
	// Riparte da zero: rimuove i dispositivi simulati precedenti.
	if _, err := st.Pool.Exec(ctx, `DELETE FROM devices WHERE name LIKE 'sim-%'`); err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		port := base + i
		var id int64
		err := st.Pool.QueryRow(ctx, `
			INSERT INTO devices(name,address,kind,api_user,api_pass,api_scheme,api_port)
			VALUES($1,'127.0.0.1','mikrotik','monitor','monitor','http',$2)
			RETURNING id`, fmt.Sprintf("sim-%04d", i), port).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := st.Pool.Exec(ctx, `
			INSERT INTO probes(device_id,kind,port,interval_s,timeout_ms) VALUES
			($1,'routeros',NULL,$2,5000), ($1,'tcp',$3,$2,3000)`, id, interval, port); err != nil {
			return err
		}
	}
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

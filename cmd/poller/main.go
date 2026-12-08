// Il poller interroga i dispositivi e salva metriche e stati nel database.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/Rikiriki1982/newdude/internal/config"
	"github.com/Rikiriki1982/newdude/internal/discovery"
	"github.com/Rikiriki1982/newdude/internal/probe"
	"github.com/Rikiriki1982/newdude/internal/scheduler"
	"github.com/Rikiriki1982/newdude/internal/secret"
	"github.com/Rikiriki1982/newdude/internal/store"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg := config.FromEnv()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer st.Close()
	if st.Secrets, err = secret.New(cfg.SecretKey); err != nil {
		log.Error("SECRET_KEY", "err", err)
		os.Exit(1)
	}
	if err := st.Migrate(ctx); err != nil {
		log.Error("migrazioni", "err", err)
		os.Exit(1)
	}

	scfg := scheduler.DefaultConfig()
	scfg.Workers = cfg.Workers
	sch := scheduler.New(scfg, st, probe.NewRegistry(cfg.PrivilegedPing), log)

	if cfg.StatusAddr != "" {
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(sch.Stats())
		})
		srv := &http.Server{Addr: cfg.StatusAddr, Handler: mux}
		go func() {
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Error("endpoint di stato", "err", err)
			}
		}()
		go func() { <-ctx.Done(); srv.Close() }()
	}

	if cfg.MNDPAddr != "" {
		go func() {
			if err := discovery.ListenMNDP(ctx, cfg.MNDPAddr, st, log); err != nil {
				log.Warn("scoperta MNDP non attiva", "err", err)
			}
		}()
	}

	log.Info("poller avviato", "workers", cfg.Workers)
	if err := sch.Run(ctx); err != nil {
		log.Error("scheduler", "err", err)
		os.Exit(1)
	}
	log.Info("poller fermato", "stats", sch.Stats())
}

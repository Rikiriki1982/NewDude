// Il server web espone l'API e l'interfaccia di NewDude.
package main

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Rikiriki1982/newdude/internal/api"
	"github.com/Rikiriki1982/newdude/internal/config"
	"github.com/Rikiriki1982/newdude/internal/notify"
	"github.com/Rikiriki1982/newdude/internal/secret"
	"github.com/Rikiriki1982/newdude/internal/store"
	"github.com/Rikiriki1982/newdude/internal/uisp"
	"github.com/Rikiriki1982/newdude/web"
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
	if st.Secrets == nil {
		log.Warn("SECRET_KEY non impostata: le credenziali dei dispositivi restano in chiaro nel database")
	}
	if err := st.Migrate(ctx); err != nil {
		log.Error("migrazioni", "err", err)
		os.Exit(1)
	}
	if created, err := api.EnsureAdmin(ctx, st, cfg.AdminEmail, cfg.AdminPassword); err != nil {
		log.Error("creazione amministratore", "err", err)
		os.Exit(1)
	} else if created {
		log.Info("amministratore creato", "email", cfg.AdminEmail)
	}

	static, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		log.Error("interfaccia", "err", err)
		os.Exit(1)
	}
	srv := api.New(st, log, cfg.SecureCookies, static)
	go srv.Run(ctx)
	go notify.NewNotifier(st, log).Run(ctx)
	go uisp.RunSyncer(ctx, st, log, 5*time.Minute)

	httpSrv := &http.Server{Addr: cfg.HTTPAddr, Handler: srv, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpSrv.Shutdown(sctx)
	}()
	log.Info("server web avviato", "addr", cfg.HTTPAddr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Error("server", "err", err)
		os.Exit(1)
	}
}
